package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const metricsStateVersion = 1

type PersistedMetricsState struct {
	Version          int                          `json:"version"`
	SavedAt          int64                        `json:"savedAt"`
	WanHours         map[int64]*HourSlot          `json:"wanHours,omitempty"`
	WanRates         []RatePoint                  `json:"wanRates,omitempty"`
	ProxyRates       []RatePoint                  `json:"proxyRates,omitempty"`
	LiveSamples      []LiveRateSample             `json:"liveSamples,omitempty"`
	RadioHist        []RadioHistoryPoint          `json:"radioHist,omitempty"`
	ClientHistRx     map[string][]float64         `json:"clientHistRx,omitempty"`
	ClientHistTx     map[string][]float64         `json:"clientHistTx,omitempty"`
	NodeDelays       map[string]int               `json:"nodeDelays,omitempty"`
	NodeDelayDetails map[string]PolicyDelayDetail `json:"nodeDelayDetails,omitempty"`
	LastDelayTestAt  int64                        `json:"lastDelayTestAt,omitempty"`
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *AgentState) metricsStatePath() string {
	return filepath.Join(s.dataDir, "metrics-state.json")
}

func (s *AgentState) loadMetricsState() {
	b, err := os.ReadFile(s.metricsStatePath())
	if err != nil {
		return
	}
	var snap PersistedMetricsState
	if err := json.Unmarshal(b, &snap); err != nil {
		return
	}

	now := time.Now()
	nowHour := now.Unix() / 3600
	rateCutoffMs := now.Add(-6 * time.Hour).UnixMilli()
	radioCutoffSec := now.Add(-48 * time.Hour).Unix()

	if snap.WanHours != nil {
		for hk, slot := range snap.WanHours {
			if slot != nil && hk >= nowHour-48 {
				s.wanHours[hk] = slot
			}
		}
	}

	for _, pt := range snap.WanRates {
		if pt.At >= rateCutoffMs {
			s.wanRates = append(s.wanRates, pt)
		}
	}
	if len(s.wanRates) > 1200 {
		s.wanRates = s.wanRates[len(s.wanRates)-1200:]
	}

	for _, pt := range snap.ProxyRates {
		if pt.At >= rateCutoffMs {
			s.proxyRates = append(s.proxyRates, pt)
		}
	}
	if len(s.proxyRates) > 1200 {
		s.proxyRates = s.proxyRates[len(s.proxyRates)-1200:]
	}

	for _, sm := range snap.LiveSamples {
		if sm.Ts >= rateCutoffMs {
			s.liveSamples = append(s.liveSamples, sm)
		}
	}
	if len(s.liveSamples) > 1800 {
		s.liveSamples = s.liveSamples[len(s.liveSamples)-1800:]
	}

	for _, rh := range snap.RadioHist {
		if rh.Ts >= radioCutoffSec {
			s.radioHist = append(s.radioHist, rh)
		}
	}
	if len(s.radioHist) > 288 {
		s.radioHist = s.radioHist[len(s.radioHist)-288:]
	}

	for mac, arr := range snap.ClientHistRx {
		if len(arr) > 60 {
			arr = arr[len(arr)-60:]
		}
		if len(arr) > 0 {
			s.clientHistRx[mac] = arr
		}
	}
	for mac, arr := range snap.ClientHistTx {
		if len(arr) > 60 {
			arr = arr[len(arr)-60:]
		}
		if len(arr) > 0 {
			s.clientHistTx[mac] = arr
		}
	}

	for name, ms := range snap.NodeDelays {
		s.nodeDelays[name] = ms
	}
	for name, det := range snap.NodeDelayDetails {
		s.nodeDelayDetails[name] = det
	}
	if snap.LastDelayTestAt > 0 {
		s.lastDelayTestAt = time.UnixMilli(snap.LastDelayTestAt)
	}
}

func (s *AgentState) saveMetricsStateLocked() {
	now := time.Now()
	nowHour := now.Unix() / 3600

	wanHours := make(map[int64]*HourSlot, len(s.wanHours))
	for hk, slot := range s.wanHours {
		if slot != nil && hk >= nowHour-48 {
			cp := *slot
			wanHours[hk] = &cp
		}
	}

	wanRates := s.wanRates
	if len(wanRates) > 1200 {
		wanRates = wanRates[len(wanRates)-1200:]
	}
	proxyRates := s.proxyRates
	if len(proxyRates) > 1200 {
		proxyRates = proxyRates[len(proxyRates)-1200:]
	}
	liveSamples := s.liveSamples
	if len(liveSamples) > 1800 {
		liveSamples = liveSamples[len(liveSamples)-1800:]
	}
	radioHist := s.radioHist
	if len(radioHist) > 288 {
		radioHist = radioHist[len(radioHist)-288:]
	}

	lastTestMs := int64(0)
	if !s.lastDelayTestAt.IsZero() {
		lastTestMs = s.lastDelayTestAt.UnixMilli()
	}

	snap := PersistedMetricsState{
		Version:          metricsStateVersion,
		SavedAt:          now.Unix(),
		WanHours:         wanHours,
		WanRates:         wanRates,
		ProxyRates:       proxyRates,
		LiveSamples:      liveSamples,
		RadioHist:        radioHist,
		ClientHistRx:     s.clientHistRx,
		ClientHistTx:     s.clientHistTx,
		NodeDelays:       s.nodeDelays,
		NodeDelayDetails: s.nodeDelayDetails,
		LastDelayTestAt:  lastTestMs,
	}

	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	_ = writeFileAtomic(s.metricsStatePath(), b)
}

// FlushAllPersisted saves all in-memory state files atomically to local dataDir.
func (s *AgentState) FlushAllPersisted() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveMetricsStateLocked()
	s.savePresenceStateLocked()
	s.saveSpeedHistoryLocked()
	if s.appTracker != nil {
		s.appTracker.Save()
	}
	if s.clientDomains != nil {
		s.clientDomains.SaveDirty()
	}
}
