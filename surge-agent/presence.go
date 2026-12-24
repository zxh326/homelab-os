package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	presenceRetentionDays = 90
	maxClientEventsStored = 4000
	maxAuditsStored       = 1000
	wifiOfflineDebounceS  = 90 // 90s debounce filters 5G<->2.4G steering and brief RF blips
)

type DeviceTrack struct {
	MAC                 string `json:"mac"`
	IP                  string `json:"ip"`
	Name                string `json:"name"`
	Vendor              string `json:"vendor,omitempty"`
	IsWiFi              bool   `json:"isWifi"`
	LastBand            string `json:"lastBand,omitempty"`
	LastSSID            string `json:"lastSsid,omitempty"`
	LastRSSI            int    `json:"lastRssi,omitempty"`
	Online              bool   `json:"online"`
	FirstSeen           int64  `json:"firstSeen"`
	LastSeen            int64  `json:"lastSeen"`
	OnlineSince         int64  `json:"onlineSince"`
	OfflineSince        int64  `json:"offlineSince,omitempty"`
	PendingOfflineSince int64  `json:"pendingOfflineSince,omitempty"`
}

type PersistedPresence struct {
	Version      int                     `json:"version"`
	SavedAt      int64                   `json:"savedAt"`
	Tracks       map[string]*DeviceTrack `json:"tracks"`
	ClientEvents []ClientEventRecord     `json:"clientEvents"`
	Audits       []AuditRecord           `json:"audits"`
	NextAuditSeq int                     `json:"nextAuditSeq"`
}

// readMacARPTable reads current valid MAC -> IP entries from macOS ARP cache (purely passive, zero packets sent).
func readMacARPTable() map[string]string {
	out, err := exec.Command("arp", "-an").Output()
	if err != nil {
		return nil
	}
	re := regexp.MustCompile(`\((\d+\.\d+\.\d+\.\d+)\)\s+at\s+([0-9a-fA-F:]+)\s+on\s+en`)
	res := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		m := re.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		ip := m[1]
		mac := normalizeMAC(m[2])
		if mac == "" || mac == "FF:FF:FF:FF:FF:FF" {
			continue
		}
		res[mac] = ip
	}
	return res
}

func normalizeMAC(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "incomplete") {
		return ""
	}
	parts := strings.Split(raw, ":")
	if len(parts) != 6 {
		return strings.ToUpper(raw)
	}
	for i, p := range parts {
		if len(p) == 1 {
			parts[i] = "0" + p
		}
		parts[i] = strings.ToUpper(parts[i])
	}
	return strings.Join(parts, ":")
}

func (s *AgentState) presenceFilePath() string {
	return filepath.Join(s.dataDir, "presence-state.json")
}

func (s *AgentState) loadPresenceState() {
	b, err := os.ReadFile(s.presenceFilePath())
	if err != nil {
		return
	}
	var p PersistedPresence
	if err := json.Unmarshal(b, &p); err != nil {
		return
	}
	cutoff := time.Now().Add(-presenceRetentionDays * 24 * time.Hour).Unix()
	cutoffMs := cutoff * 1000

	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Tracks != nil {
		for mac, tr := range p.Tracks {
			if tr != nil && tr.IsWiFi && tr.LastSeen >= cutoff {
				s.tracks[mac] = tr
			}
		}
	}
	for _, ev := range p.ClientEvents {
		if ev.Ts >= cutoff {
			if s.apCfg.Enabled && s.apCfg.ID != "" && ev.Uplink == "ap-ax86u" {
				ev.Uplink = s.apCfg.ID
			}
			s.clientEvents = append(s.clientEvents, ev)
		}
	}
	for _, a := range p.Audits {
		if a.Ts >= cutoffMs {
			s.audits = append(s.audits, a)
		}
	}
	if p.NextAuditSeq > s.nextAuditSeq {
		s.nextAuditSeq = p.NextAuditSeq
	}
}

func (s *AgentState) savePresenceStateLocked() {
	cutoff := time.Now().Add(-presenceRetentionDays * 24 * time.Hour).Unix()
	cutoffMs := cutoff * 1000

	evts := s.clientEvents
	if len(evts) > maxClientEventsStored {
		evts = evts[len(evts)-maxClientEventsStored:]
	}
	prunedEvts := make([]ClientEventRecord, 0, len(evts))
	for _, e := range evts {
		if e.Ts >= cutoff {
			prunedEvts = append(prunedEvts, e)
		}
	}
	s.clientEvents = prunedEvts

	auds := s.audits
	if len(auds) > maxAuditsStored {
		auds = auds[len(auds)-maxAuditsStored:]
	}
	prunedAuds := make([]AuditRecord, 0, len(auds))
	for _, a := range auds {
		if a.Ts >= cutoffMs {
			prunedAuds = append(prunedAuds, a)
		}
	}
	s.audits = prunedAuds

	snap := PersistedPresence{
		Version:      2,
		SavedAt:      time.Now().Unix(),
		Tracks:       s.tracks,
		ClientEvents: prunedEvts,
		Audits:       prunedAuds,
		NextAuditSeq: s.nextAuditSeq,
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	target := s.presenceFilePath()
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, target)
	}
	s.lastPresenceSave = time.Now()
}

// observeWiFiPresenceLocked tracks online / offline / band-roam events purely from
// the authoritative AX86U wl assoclist. Zero active probe packets are ever sent to devices,
// wired devices do not generate timeline noise, and state freezes safely if the AP is unreachable.
func (s *AgentState) observeWiFiPresenceLocked(devs []SurgeDevice, arpMap map[string]string, ap APSnapshot, now time.Time) {
	// Freeze all presence transitions if AX86U data is unavailable or stale (e.g. AP rebooting)
	if !ap.Online || ap.UpdatedAt.IsZero() || now.Sub(ap.UpdatedAt) > 2*time.Minute {
		return
	}

	nowSec := now.Unix()
	isInitialSeed := len(s.tracks) == 0
	dirty := false

	// Build Surge device metadata lookup (friendly name, IP, vendor) by MAC
	devByMAC := make(map[string]SurgeDevice, len(devs))
	for _, d := range devs {
		if m := normalizeMAC(d.PhysicalAddress); m != "" {
			devByMAC[m] = d
		}
	}

	resolveMeta := func(mac string) (ip, name, vendor string) {
		if d, ok := devByMAC[mac]; ok {
			ip = bestDeviceIP(d)
			name = d.Name
			if name == "" {
				name = d.DHCPHostname
			}
			vendor = d.Vendor
		}
		if ip == "" && arpMap != nil {
			ip = arpMap[mac]
		}
		if name == "" {
			name = ip
		}
		if name == "" {
			name = mac
		}
		return ip, name, vendor
	}

	uplink := ap.ID
	if uplink == "" {
		uplink = s.apCfg.ID
	}
	if uplink == "" {
		uplink = "ap-main"
	}

	// 1. Mark every station currently in AX86U assoclist as online
	for mac, st := range ap.Stations {
		ip, name, vendor := resolveMeta(mac)
		tr, exists := s.tracks[mac]
		if !exists {
			onlineSince := nowSec
			if st.InNetworkSec > 0 {
				onlineSince = nowSec - st.InNetworkSec
			}
			tr = &DeviceTrack{
				MAC:         mac,
				IP:          ip,
				Name:        name,
				Vendor:      vendor,
				IsWiFi:      true,
				LastBand:    st.Band,
				LastSSID:    st.SSID,
				LastRSSI:    st.RSSI,
				Online:      true,
				FirstSeen:   nowSec,
				LastSeen:    nowSec,
				OnlineSince: onlineSince,
			}
			s.tracks[mac] = tr
			if !isInitialSeed {
				s.clientEvents = append(s.clientEvents, ClientEventRecord{
					Ts:      nowSec,
					Time:    now.Format("01-02 15:04:05"),
					MAC:     mac,
					IP:      ip,
					Name:    name,
					Kind:    "online",
					Detail:  fmt.Sprintf("首次接入 Wi-Fi %s (%s)", st.SSID, strings.ToUpper(st.Band)),
					Uplink:  uplink,
					SSID:    st.SSID,
					Band:    st.Band,
					RssiDbm: st.RSSI,
				})
				dirty = true
			}
			continue
		}

		if ip != "" {
			tr.IP = ip
		}
		if name != "" && name != mac {
			tr.Name = name
		}
		if vendor != "" {
			tr.Vendor = vendor
		}
		tr.IsWiFi = true

		prevBand := tr.LastBand
		prevSSID := tr.LastSSID
		wasOnline := tr.Online
		awaySec := int64(0)
		if !wasOnline && tr.OfflineSince > 0 && nowSec >= tr.OfflineSince {
			awaySec = nowSec - tr.OfflineSince
		}

		tr.LastBand = st.Band
		tr.LastSSID = st.SSID
		tr.LastRSSI = st.RSSI
		tr.LastSeen = nowSec
		tr.PendingOfflineSince = 0
		tr.Online = true

		if !wasOnline {
			tr.OnlineSince = nowSec
			detail := fmt.Sprintf("连入 Wi-Fi %s (%s)", st.SSID, strings.ToUpper(st.Band))
			if awaySec >= 60 {
				detail = fmt.Sprintf("离开 %s 后连入 %s (%s)", formatShortDuration(awaySec), st.SSID, strings.ToUpper(st.Band))
			}
			s.clientEvents = append(s.clientEvents, ClientEventRecord{
				Ts:      nowSec,
				Time:    now.Format("01-02 15:04:05"),
				MAC:     mac,
				IP:      tr.IP,
				Name:    tr.Name,
				Kind:    "online",
				Detail:  detail,
				Uplink:  uplink,
				SSID:    st.SSID,
				Band:    st.Band,
				RssiDbm: st.RSSI,
			})
			dirty = true
		} else if !isInitialSeed && prevBand != "" && prevBand != st.Band {
			s.clientEvents = append(s.clientEvents, ClientEventRecord{
				Ts:      nowSec,
				Time:    now.Format("01-02 15:04:05"),
				MAC:     mac,
				IP:      tr.IP,
				Name:    tr.Name,
				Kind:    "roam",
				Detail:  fmt.Sprintf("频段切换：%s (%s) → %s (%s)", strings.ToUpper(prevBand), prevSSID, strings.ToUpper(st.Band), st.SSID),
				Uplink:  uplink,
				SSID:    st.SSID,
				Band:    st.Band,
				RssiDbm: st.RSSI,
			})
			dirty = true
		}
	}

	// 2. Check previously online Wi-Fi tracks that are no longer in AX86U assoclist
	for mac, tr := range s.tracks {
		if !tr.IsWiFi || !tr.Online {
			continue
		}
		if _, stillAssociated := ap.Stations[mac]; stillAssociated {
			continue
		}
		// Refresh name/ip from Surge if available
		if ip, name, _ := resolveMeta(mac); ip != "" {
			tr.IP = ip
			if name != "" && name != mac {
				tr.Name = name
			}
		}
		if tr.PendingOfflineSince == 0 {
			tr.PendingOfflineSince = nowSec
		}
		if nowSec-tr.LastSeen >= wifiOfflineDebounceS {
			offlineAt := tr.LastSeen
			if offlineAt <= 0 {
				offlineAt = nowSec
			}
			durSec := int64(0)
			if tr.OnlineSince > 0 && offlineAt >= tr.OnlineSince {
				durSec = offlineAt - tr.OnlineSince
			}
			tr.Online = false
			tr.OfflineSince = offlineAt
			tr.PendingOfflineSince = 0
			s.clientEvents = append(s.clientEvents, ClientEventRecord{
				Ts:          offlineAt,
				Time:        time.Unix(offlineAt, 0).Format("01-02 15:04:05"),
				MAC:         mac,
				IP:          tr.IP,
				Name:        tr.Name,
				Kind:        "offline",
				Detail:      fmt.Sprintf("断开 Wi-Fi（本次在线 %s）", formatShortDuration(durSec)),
				Uplink:      uplink,
				SSID:        tr.LastSSID,
				Band:        tr.LastBand,
				RssiDbm:     tr.LastRSSI,
				DurationSec: durSec,
			})
			dirty = true
		}
	}

	if dirty || isInitialSeed {
		sort.SliceStable(s.clientEvents, func(i, j int) bool {
			return s.clientEvents[i].Ts < s.clientEvents[j].Ts
		})
		s.savePresenceStateLocked()
	} else if time.Since(s.lastPresenceSave) >= 15*time.Minute {
		s.savePresenceStateLocked()
	}
}

func formatShortDuration(sec int64) string {
	if sec < 60 {
		return fmt.Sprintf("%d 秒", sec)
	}
	if sec < 3600 {
		return fmt.Sprintf("%d 分钟", sec/60)
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	if h < 24 {
		if m == 0 {
			return fmt.Sprintf("%d 小时", h)
		}
		return fmt.Sprintf("%d 小时 %d 分钟", h, m)
	}
	return fmt.Sprintf("%d 天 %d 小时", h/24, h%24)
}
