package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	clientDomainRetentionDays = 30
	maxDomainsPerClientHour   = 40
)

type ClientDomainEntry struct {
	H string `json:"h"`
	D int64  `json:"d"`
	U int64  `json:"u"`
	C int    `json:"c"`
	E string `json:"e"`
	P bool   `json:"p"`
}

type ClientHourBucket struct {
	DownBytes   int64                         `json:"d"`
	UpBytes     int64                         `json:"u"`
	ProxyBytes  int64                         `json:"p"`
	DirectBytes int64                         `json:"dir"`
	Conns       int                           `json:"c"`
	Domains     map[string]*ClientDomainEntry `json:"doms"`
}

type PersistedDayDomains struct {
	Version int                                     `json:"v"`
	Date    string                                  `json:"date"`
	SavedAt int64                                   `json:"savedAt"`
	Clients map[string]map[string]*ClientHourBucket `json:"clients"` // clientKey -> hourUnixStr -> bucket
}

type ClientDomainArchive struct {
	mu        sync.Mutex
	dir       string
	days      map[string]*PersistedDayDomains // "YYYY-MM-DD" -> day data
	dirtyDays map[string]bool
	seenReqs  map[int64]reqWatermark
}

func NewClientDomainArchive(dataDir string) *ClientDomainArchive {
	dir := filepath.Join(dataDir, "client-domains")
	_ = os.MkdirAll(dir, 0o700)
	a := &ClientDomainArchive{
		dir:       dir,
		days:      map[string]*PersistedDayDomains{},
		dirtyDays: map[string]bool{},
		seenReqs:  map[int64]reqWatermark{},
	}
	a.loadAll()
	return a
}

func (a *ClientDomainArchive) loadAll() {
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return
	}
	cutoffDate := time.Now().AddDate(0, 0, -clientDomainRetentionDays).Format("2006-01-02")
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		dateStr := strings.TrimSuffix(ent.Name(), ".json")
		full := filepath.Join(a.dir, ent.Name())
		if dateStr < cutoffDate {
			_ = os.Remove(full)
			continue
		}
		b, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		var day PersistedDayDomains
		if err := json.Unmarshal(b, &day); err != nil || day.Clients == nil {
			continue
		}
		if day.Date == "" {
			day.Date = dateStr
		}
		a.days[day.Date] = &day
	}
}

// Observe ingests Surge active & recent requests incrementally (delta-only per request ID).
func (a *ClientDomainArchive) Observe(
	active, recent []SurgeRequest,
	now time.Time,
	resolveClient func(SurgeRequest) (clientKey string),
) {
	a.mu.Lock()
	defer a.mu.Unlock()

	nowSec := now.Unix()
	curSet := make(map[int64]bool, len(active)+len(recent))

	process := func(r SurgeRequest) {
		if r.ID == 0 {
			return
		}
		curSet[r.ID] = true
		prev, existed := a.seenReqs[r.ID]
		dIn := r.InBytes - prev.in
		dOut := r.OutBytes - prev.out
		if dIn < 0 {
			dIn = 0
		}
		if dOut < 0 {
			dOut = 0
		}
		a.seenReqs[r.ID] = reqWatermark{in: r.InBytes, out: r.OutBytes}
		if existed && dIn == 0 && dOut == 0 {
			return
		}

		clientKey := resolveClient(r)
		if clientKey == "" {
			return
		}
		host, _ := parseReqHostPort(r)
		if host == "" {
			return
		}

		reqSec := int64(r.StartDate)
		if reqSec <= 0 || reqSec > nowSec+300 || reqSec < nowSec-48*3600 {
			reqSec = nowSec
		}
		hourTs := (reqSec / 3600) * 3600
		dayKey := time.Unix(hourTs, 0).Format("2006-01-02")
		hourKey := strconv.FormatInt(hourTs, 10)

		day, ok := a.days[dayKey]
		if !ok {
			day = &PersistedDayDomains{
				Version: 1,
				Date:    dayKey,
				Clients: map[string]map[string]*ClientHourBucket{},
			}
			a.days[dayKey] = day
		}
		cMap, ok := day.Clients[clientKey]
		if !ok {
			cMap = map[string]*ClientHourBucket{}
			day.Clients[clientKey] = cMap
		}
		hb, ok := cMap[hourKey]
		if !ok {
			hb = &ClientHourBucket{Domains: map[string]*ClientDomainEntry{}}
			cMap[hourKey] = hb
		}

		eg := r.PolicyName
		if eg == "" {
			eg = r.OriginalPolicyName
		}
		isProxy := !isDirectOrReject(eg)

		inI := int64(dIn)
		outI := int64(dOut)
		hb.DownBytes += inI
		hb.UpBytes += outI
		if isProxy {
			hb.ProxyBytes += inI + outI
		} else {
			hb.DirectBytes += inI + outI
		}
		if !existed {
			hb.Conns++
		}

		de, ok := hb.Domains[host]
		if !ok {
			de = &ClientDomainEntry{H: host, E: eg, P: isProxy}
			hb.Domains[host] = de
		}
		de.D += inI
		de.U += outI
		if !existed {
			de.C++
		}
		if eg != "" {
			de.E = eg
			de.P = isProxy
		}
		a.dirtyDays[dayKey] = true
	}

	for _, r := range recent {
		process(r)
	}
	for _, r := range active {
		process(r)
	}

	if len(a.seenReqs) > 5000 {
		for id := range a.seenReqs {
			if !curSet[id] {
				delete(a.seenReqs, id)
			}
		}
	}
}

// SaveDirty writes only modified day shards (typically just today's ~100KB file) and prunes expired days.
func (a *ClientDomainArchive) SaveDirty() {
	a.mu.Lock()
	defer a.mu.Unlock()

	cutoffDate := time.Now().AddDate(0, 0, -clientDomainRetentionDays).Format("2006-01-02")
	for dayKey := range a.days {
		if dayKey < cutoffDate {
			delete(a.days, dayKey)
			delete(a.dirtyDays, dayKey)
			_ = os.Remove(filepath.Join(a.dir, dayKey+".json"))
		}
	}

	for dayKey := range a.dirtyDays {
		day, ok := a.days[dayKey]
		if !ok {
			delete(a.dirtyDays, dayKey)
			continue
		}
		// Cap per-client-hour domain maps to top N by traffic to keep disk footprint tiny.
		for _, cMap := range day.Clients {
			for _, hb := range cMap {
				trimDomainMapLocked(hb.Domains, maxDomainsPerClientHour)
			}
		}
		day.SavedAt = time.Now().Unix()
		b, err := json.Marshal(day)
		if err != nil {
			continue
		}
		path := filepath.Join(a.dir, dayKey+".json")
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err == nil {
			_ = os.Rename(tmp, path)
			delete(a.dirtyDays, dayKey)
		}
	}
}

func trimDomainMapLocked(m map[string]*ClientDomainEntry, maxKeep int) {
	if len(m) <= maxKeep {
		return
	}
	list := make([]*ClientDomainEntry, 0, len(m))
	for _, v := range m {
		list = append(list, v)
	}
	sort.Slice(list, func(i, j int) bool {
		ti := list[i].D + list[i].U
		tj := list[j].D + list[j].U
		if ti != tj {
			return ti > tj
		}
		return list[i].C > list[j].C
	})
	for _, drop := range list[maxKeep:] {
		delete(m, drop.H)
	}
}

type ArchivedHourSlice struct {
	Ts          int64
	DownBytes   int64
	UpBytes     int64
	ProxyBytes  int64
	DirectBytes int64
	Conns       int
	Domains     []ClientDomainEntry
}

// Query returns archived hourly slices matching any of the given client keys (MAC and/or IP) since cutoffSec.
func (a *ClientDomainArchive) Query(keys []string, cutoffSec int64, domainFilter string) []ArchivedHourSlice {
	a.mu.Lock()
	defer a.mu.Unlock()

	keySet := map[string]bool{}
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k != "" {
			keySet[k] = true
		}
	}
	if len(keySet) == 0 {
		return nil
	}

	cutoffDate := time.Unix(cutoffSec, 0).Format("2006-01-02")
	qLower := strings.ToLower(strings.TrimSpace(domainFilter))

	type mergedHour struct {
		ts          int64
		downBytes   int64
		upBytes     int64
		proxyBytes  int64
		directBytes int64
		conns       int
		doms        map[string]*ClientDomainEntry
	}
	byHour := map[int64]*mergedHour{}

	for dayKey, day := range a.days {
		if dayKey < cutoffDate {
			continue
		}
		for ck := range keySet {
			cMap, ok := day.Clients[ck]
			if !ok {
				continue
			}
			for hStr, hb := range cMap {
				hTs, err := strconv.ParseInt(hStr, 10, 64)
				if err != nil || hTs+3600 < cutoffSec {
					continue
				}
				mh, ok := byHour[hTs]
				if !ok {
					mh = &mergedHour{ts: hTs, doms: map[string]*ClientDomainEntry{}}
					byHour[hTs] = mh
				}
				if qLower == "" {
					mh.downBytes += hb.DownBytes
					mh.upBytes += hb.UpBytes
					mh.proxyBytes += hb.ProxyBytes
					mh.directBytes += hb.DirectBytes
					mh.conns += hb.Conns
				}
				for _, de := range hb.Domains {
					if qLower != "" && !strings.Contains(strings.ToLower(de.H), qLower) {
						continue
					}
					if qLower != "" {
						mh.downBytes += de.D
						mh.upBytes += de.U
						if de.P {
							mh.proxyBytes += de.D + de.U
						} else {
							mh.directBytes += de.D + de.U
						}
						mh.conns += de.C
					}
					cur, exists := mh.doms[de.H]
					if !exists {
						cp := *de
						mh.doms[de.H] = &cp
					} else {
						cur.D += de.D
						cur.U += de.U
						cur.C += de.C
					}
				}
			}
		}
	}

	out := make([]ArchivedHourSlice, 0, len(byHour))
	for _, mh := range byHour {
		if len(mh.doms) == 0 && mh.downBytes == 0 && mh.upBytes == 0 {
			continue
		}
		doms := make([]ClientDomainEntry, 0, len(mh.doms))
		for _, d := range mh.doms {
			doms = append(doms, *d)
		}
		sort.Slice(doms, func(i, j int) bool {
			ti := doms[i].D + doms[i].U
			tj := doms[j].D + doms[j].U
			if ti != tj {
				return ti > tj
			}
			return doms[i].C > doms[j].C
		})
		if len(doms) > 30 {
			doms = doms[:30]
		}
		out = append(out, ArchivedHourSlice{
			Ts:          mh.ts,
			DownBytes:   mh.downBytes,
			UpBytes:     mh.upBytes,
			ProxyBytes:  mh.proxyBytes,
			DirectBytes: mh.directBytes,
			Conns:       mh.conns,
			Domains:     doms,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ts > out[j].Ts })
	return out
}

// resolveReqClientKeyLocked maps a SurgeRequest to a canonical client key (MAC preferred, fallback IP).
func (s *AgentState) resolveReqClientKeyLocked(r SurgeRequest) string {
	ip := strings.TrimSpace(s.normalizeRequestSrcIPLocked(r))
	if ip == "" {
		return ""
	}
	if s.host.LanIP != "" && ip == s.host.LanIP {
		if mac := normalizeMAC(s.host.LanMAC); mac != "" {
			return mac
		}
		return ip
	}
	for i := range s.devices {
		if bestDeviceIP(s.devices[i]) == ip {
			if mac := normalizeMAC(s.devices[i].PhysicalAddress); mac != "" {
				return mac
			}
			break
		}
	}
	for mac, aip := range s.arpMap {
		if aip == ip && mac != "" {
			return normalizeMAC(mac)
		}
	}
	return ip
}

// pollIdleRequests runs every 30s when no browser is open to keep per-client domain archives
// and global app traffic continuous over loopback with negligible overhead.
func (s *AgentState) pollIdleRequests(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	var actReqs, recReqs SurgeRequestsResp
	var errAct, errRec error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); errAct = s.surge.GetJSON(cctx, "/v1/requests/active", &actReqs) }()
	go func() { defer wg.Done(); errRec = s.surge.GetJSON(cctx, "/v1/requests/recent", &recReqs) }()
	wg.Wait()

	if errAct != nil && errRec != nil {
		return
	}
	now := time.Now()
	s.mu.Lock()
	if errAct == nil {
		s.activeReqs = actReqs.Requests
	}
	if errRec == nil {
		s.recentReqs = recReqs.Requests
	}
	if s.appTracker != nil {
		s.appTracker.Observe(s.activeReqs, s.recentReqs, now)
	}
	if s.clientDomains != nil {
		s.clientDomains.Observe(s.activeReqs, s.recentReqs, now, s.resolveReqClientKeyLocked)
	}
	s.mu.Unlock()
}

