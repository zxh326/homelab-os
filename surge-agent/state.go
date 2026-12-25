package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type RatePoint struct {
	At   int64 `json:"at"`
	Down int64 `json:"down"`
	Up   int64 `json:"up"`
}

type LiveRateSample struct {
	Ts            int64   `json:"ts"`
	Time          string  `json:"time"`
	ProxyDownBps  float64 `json:"proxyDownBps"`
	ProxyUpBps    float64 `json:"proxyUpBps"`
	DirectDownBps float64 `json:"directDownBps"`
	DirectUpBps   float64 `json:"directUpBps"`
	ActiveConns   int     `json:"activeConns"`
	LatencyMs     float64 `json:"-"`
}

type HourSlot struct {
	Hour       int64   `json:"hour"`
	Samples    int     `json:"samples"`
	Online     int     `json:"online"`
	MaxLatency float64 `json:"maxLatency"`
}

type AuditRecord struct {
	ID       string            `json:"id"`
	Ts       int64             `json:"ts"`
	Category string            `json:"category"`
	Level    string            `json:"level"`
	Summary  string            `json:"summary"`
	Fields   map[string]string `json:"fields"`
}

type ClientEventRecord struct {
	Ts          int64  `json:"ts"`
	Time        string `json:"time"`
	MAC         string `json:"mac"`
	IP          string `json:"ip"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Detail      string `json:"detail"`
	Uplink      string `json:"uplink"`
	SSID        string `json:"ssid"`
	Band        string `json:"band"`
	RssiDbm     int    `json:"rssiDbm"`
	DurationSec int64  `json:"durationSec,omitempty"`
}

type SpeedRunRecord struct {
	ID        string  `json:"id"`
	Ts        int64   `json:"ts"`
	TsMs      int64   `json:"tsMs,omitempty"`
	Time      string  `json:"time"`
	Timestamp string  `json:"timestamp,omitempty"`
	Mode      string  `json:"mode"`
	Type      string  `json:"type,omitempty"`
	DownMbps  float64 `json:"downMbps"`
	UpMbps    float64 `json:"upMbps"`
	LatencyMs float64 `json:"latencyMs"`
	JitterMs  float64 `json:"jitterMs"`
	Server    string  `json:"server,omitempty"`
	Node      string  `json:"node,omitempty"`
	Target    string  `json:"target,omitempty"`
	Device    string  `json:"device,omitempty"`
	Note      string  `json:"note,omitempty"`
	Source    string  `json:"source,omitempty"`
}

type PingProbeItem struct {
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	Host      string  `json:"host"`
	LatencyMs float64 `json:"latencyMs"`
	At        int64   `json:"at"`
}

type HostStats struct {
	Hostname   string
	OSVersion  string
	Kernel     string
	CPUPct     float64
	CPUCores   [4]float64
	MemUsedGB  float64
	MemTotalGB float64
	UptimeSec  int64
	Load1      float64
	TempC      float64
	PowerW     float64
	FanRpm     int
	FanMinRpm  int
	FanMaxRpm   int
	FanAvail    bool
	DiskTotalGB float64
	DiskUsedGB  float64
	DiskAvailGB float64
	LanIP       string
	LanMAC     string
	SurgeMemMB float64
	WanIP      string
	WanISP     string
	WanASN     string
	WanLatency float64
	WanHopMs   float64
	WanOnline  bool
}

type AgentState struct {
	mu           sync.RWMutex
	surge        *SurgeClient
	dataDir      string
	startedAt    time.Time
	surgeOnline  bool
	outboundMode string
	deviceName   string

	traffic      SurgeTraffic
	trafficSpeed SurgeTrafficSpeed
	metrics      SurgeMetricsParsed
	profile      SurgeProfileParsed
	tailscale    SurgeTailscaleStatus
	apCfg        APConfig
	apSnap       APSnapshot
	radioHist    []RadioHistoryPoint
	arpMap       map[string]string
	devices      []SurgeDevice
	activeReqs   []SurgeRequest
	recentReqs   []SurgeRequest
	groups           map[string][]SurgePolicyMember
	groupDetails     []SurgeGroupDetail
	avoidedPolicies  []string
	ruleUsage        map[string]int
	selections       map[string]string
	testResults      map[string][]string
	nodeDelays       map[string]int
	nodeDelayDetails map[string]PolicyDelayDetail
	modules          SurgeModulesResp
	features     map[string]bool
	host         HostStats

	wanRates         []RatePoint
	proxyRates       []RatePoint
	liveSamples      []LiveRateSample
	wanHours         map[int64]*HourSlot
	clientHistRx     map[string][]float64
	clientHistTx     map[string][]float64
	tracks           map[string]*DeviceTrack
	audits           []AuditRecord
	clientEvents     []ClientEventRecord
	speedHistory     []SpeedRunRecord
	pingProbes       []PingProbeItem
	nextAuditSeq     int
	lastPresenceSave time.Time
	appTracker       *AppTrafficTracker
	clientDomains    *ClientDomainArchive
	infra            *InfraManager

	lastViewerUnix  atomic.Int64
	lastIdlePoll    time.Time
	lastIdleReqPoll time.Time
	lastSlowPoll    time.Time
	lastTSPoll      time.Time
	lastAPPoll      time.Time
	lastInfraPoll   time.Time
	lastRadioHist   time.Time
	lastDelayTestAt time.Time
	delayMu         sync.Mutex
}

func NewAgentState(surge *SurgeClient, dataDir string) *AgentState {
	_ = os.MkdirAll(dataDir, 0o700)
	st := &AgentState{
		surge:        surge,
		dataDir:      dataDir,
		startedAt:    time.Now(),
		outboundMode: "rule",
		apCfg:        LoadAPConfig(),
		arpMap:       map[string]string{},
		groups:           map[string][]SurgePolicyMember{},
		ruleUsage:        map[string]int{},
		selections:       map[string]string{},
		testResults:      map[string][]string{},
		nodeDelays:       map[string]int{},
		nodeDelayDetails: map[string]PolicyDelayDetail{},
		features:     map[string]bool{},
		wanHours:     map[int64]*HourSlot{},
		clientHistRx: map[string][]float64{},
		clientHistTx: map[string][]float64{},
		tracks:        map[string]*DeviceTrack{},
		appTracker:    NewAppTrafficTracker(dataDir),
		clientDomains: NewClientDomainArchive(dataDir),
		infra:         NewInfraManager(),
	}
	st.lastViewerUnix.Store(time.Now().Unix())
	st.loadSpeedHistory()
	st.loadPresenceState()
	st.loadMetricsState()
	st.host = collectHostStatic()
	return st
}

// TouchViewer marks that a browser UI is actively viewing the console, waking up 2s polling.
func (s *AgentState) TouchViewer() {
	s.lastViewerUnix.Store(time.Now().Unix())
}

func (s *AgentState) isViewerActive() bool {
	return time.Now().Unix()-s.lastViewerUnix.Load() <= 30
}

func (s *AgentState) Shutdown() {
	s.FlushAllPersisted()
}

func (s *AgentState) Start(ctx context.Context) {
	s.pollAP(ctx)
	s.pollFast(ctx, true)
	s.pollSlow(ctx)
	s.pollTailscaleAndProfile(ctx)
	s.pollPublicIP(ctx)
	if s.infra.Enabled() {
		go s.infra.PollAll(ctx, false)
	}
	go func() {
		_, _, _ = s.RunPolicyDelayTest(ctx, "")
		s.FlushAllPersisted()
	}()

	// Unified low-overhead scheduler:
	// - Active browser (<30s since last request): 2s full poll, 10s AP poll, 15s slow poll, 30s Tailscale poll
	// - Idle (no browser open): skips heavy requests/policy_groups/top, polls lightweight devices+traffic+AP every 15s for accurate timeline presence
	go func() {
		tk := time.NewTicker(2 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tk.C:
				active := s.isViewerActive()
				if active {
					s.pollFast(ctx, true)
					if now.Sub(s.lastAPPoll) >= 10*time.Second {
						s.lastAPPoll = now
						go s.pollAP(ctx)
					}
					if s.infra.Enabled() && now.Sub(s.lastInfraPoll) >= 10*time.Second {
						s.lastInfraPoll = now
						go s.infra.PollAll(ctx, false)
					}
					if now.Sub(s.lastSlowPoll) >= 15*time.Second {
						s.lastSlowPoll = now
						go s.pollSlow(ctx)
					}
					if now.Sub(s.lastTSPoll) >= 30*time.Second {
						s.lastTSPoll = now
						go s.pollTailscaleAndProfile(ctx)
					}
				} else if now.Sub(s.lastIdlePoll) >= 15*time.Second {
					s.lastIdlePoll = now
					if now.Sub(s.lastAPPoll) >= 15*time.Second {
						s.lastAPPoll = now
						s.pollAP(ctx)
					}
					s.pollFast(ctx, false)
					if now.Sub(s.lastSlowPoll) >= 60*time.Second {
						s.lastSlowPoll = now
						go s.pollLightLatency(ctx)
					}
					if now.Sub(s.lastIdleReqPoll) >= 30*time.Second {
						s.lastIdleReqPoll = now
						go s.pollIdleRequests(ctx)
					}
					// Intentionally pause NAS & PVE polling while idle so sleeping HDDs & PVE stay completely untouched.
				}
			}
		}
	}()

	go func() {
		tk := time.NewTicker(30 * time.Minute)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				s.pollPublicIP(ctx)
				s.FlushAllPersisted()
			}
		}
	}()
}

func (s *AgentState) addAudit(category, level, summary string, fields map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addAuditLocked(category, level, summary, fields)
	s.savePresenceStateLocked()
}

func (s *AgentState) addAuditLocked(category, level, summary string, fields map[string]string) {
	s.nextAuditSeq++
	if fields == nil {
		fields = map[string]string{}
	}
	s.audits = append(s.audits, AuditRecord{
		ID:       fmt.Sprintf("a%d", s.nextAuditSeq),
		Ts:       time.Now().UnixMilli(),
		Category: category,
		Level:    level,
		Summary:  summary,
		Fields:   fields,
	})
	if len(s.audits) > maxAuditsStored {
		s.audits = s.audits[len(s.audits)-maxAuditsStored:]
	}
}

func (s *AgentState) pollFast(ctx context.Context, full bool) {
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	var (
		wg       sync.WaitGroup
		traffic  SurgeTraffic
		speed    SurgeTrafficSpeed
		devs     SurgeDevicesResp
		actReqs  SurgeRequestsResp
		recReqs  SurgeRequestsResp
		outbound SurgeOutbound
		arpMap   map[string]string
		errTr    error
		errSp    error
		errDev   error
		errAct   error
		errRec   error
		errOut   error
	)

	wg.Add(4)
	go func() { defer wg.Done(); errTr = s.surge.GetJSON(cctx, "/v1/traffic", &traffic) }()
	go func() { defer wg.Done(); errDev = s.surge.GetJSON(cctx, "/v1/devices", &devs) }()
	go func() { defer wg.Done(); errOut = s.surge.GetJSON(cctx, "/v1/outbound", &outbound) }()
	go func() { defer wg.Done(); arpMap = readMacARPTable() }()

	if full {
		wg.Add(3)
		go func() { defer wg.Done(); errSp = s.surge.GetJSON(cctx, "/v1/traffic/speed", &speed) }()
		go func() { defer wg.Done(); errAct = s.surge.GetJSON(cctx, "/v1/requests/active", &actReqs) }()
		go func() { defer wg.Done(); errRec = s.surge.GetJSON(cctx, "/v1/requests/recent", &recReqs) }()
	}
	wg.Wait()

	now := time.Now()
	nowMs := now.UnixMilli()

	s.mu.Lock()

	s.surgeOnline = (errTr == nil || errOut == nil || errDev == nil)
	if errOut == nil && outbound.Mode != "" {
		s.outboundMode = outbound.Mode
	}
	if errTr == nil {
		s.traffic = traffic
	}
	if full && errSp == nil {
		s.trafficSpeed = speed
	}
	if full && errAct == nil {
		s.activeReqs = actReqs.Requests
	}
	if full && errRec == nil {
		s.recentReqs = recReqs.Requests
	}
	if full && s.appTracker != nil && (errAct == nil || errRec == nil) {
		s.appTracker.Observe(s.activeReqs, s.recentReqs, now)
	}
	if full && s.clientDomains != nil && (errAct == nil || errRec == nil) {
		s.clientDomains.Observe(s.activeReqs, s.recentReqs, now, s.resolveReqClientKeyLocked)
	}

	var totalDownBps, totalUpBps float64
	if full && errSp == nil {
		totalDownBps = speed.In
		totalUpBps = speed.Out
	}
	if en0, ok := s.traffic.Interface["en0"]; ok && totalDownBps == 0 && totalUpBps == 0 {
		totalDownBps = en0.InCurrentSpeed
		totalUpBps = en0.OutCurrentSpeed
	}

	var proxyDownBps, proxyUpBps float64
	for name, c := range s.traffic.Connector {
		if isDirectOrReject(name) {
			continue
		}
		proxyDownBps += c.InCurrentSpeed
		proxyUpBps += c.OutCurrentSpeed
	}
	if proxyDownBps > totalDownBps {
		totalDownBps = proxyDownBps
	}
	if proxyUpBps > totalUpBps {
		totalUpBps = proxyUpBps
	}
	directDownBps := math.Max(0, totalDownBps-proxyDownBps)
	directUpBps := math.Max(0, totalUpBps-proxyUpBps)

	if len(s.wanRates) == 0 && full && errSp == nil && len(speed.DownloadSpeedHistory) > 1 {
		n := len(speed.DownloadSpeedHistory)
		for i := 0; i < n; i++ {
			at := nowMs - int64(n-1-i)*2000
			d := int64(speed.DownloadSpeedHistory[i])
			u := int64(0)
			if i < len(speed.UploadSpeedHistory) {
				u = int64(speed.UploadSpeedHistory[i])
			}
			s.wanRates = append(s.wanRates, RatePoint{At: at, Down: d, Up: u})
			s.proxyRates = append(s.proxyRates, RatePoint{At: at, Down: 0, Up: 0})
		}
	}

	s.wanRates = append(s.wanRates, RatePoint{At: nowMs, Down: int64(totalDownBps), Up: int64(totalUpBps)})
	if len(s.wanRates) > 1200 {
		s.wanRates = s.wanRates[len(s.wanRates)-1200:]
	}
	s.proxyRates = append(s.proxyRates, RatePoint{At: nowMs, Down: int64(proxyDownBps), Up: int64(proxyUpBps)})
	if len(s.proxyRates) > 1200 {
		s.proxyRates = s.proxyRates[len(s.proxyRates)-1200:]
	}

	s.liveSamples = append(s.liveSamples, LiveRateSample{
		Ts:            nowMs,
		Time:          now.Format("15:04:05"),
		ProxyDownBps:  proxyDownBps,
		ProxyUpBps:    proxyUpBps,
		DirectDownBps: directDownBps,
		DirectUpBps:   directUpBps,
		ActiveConns:   len(s.activeReqs),
		LatencyMs:     s.host.WanLatency,
	})
	if len(s.liveSamples) > 1800 {
		s.liveSamples = s.liveSamples[len(s.liveSamples)-1800:]
	}

	if arpMap != nil {
		s.arpMap = arpMap
	}
	if errDev == nil {
		s.devices = devs.Devices
		for _, d := range devs.Devices {
			mac := normalizeMAC(d.PhysicalAddress)
			if mac == "" {
				continue
			}
			rxMbps := roundTo((d.CurrentInSpeed*8)/1e6, 3)
			txMbps := roundTo((d.CurrentOutSpeed*8)/1e6, 3)
			s.clientHistRx[mac] = appendFloat(s.clientHistRx[mac], rxMbps, 60)
			s.clientHistTx[mac] = appendFloat(s.clientHistTx[mac], txMbps, 60)
		}
	}
	if hostMAC := normalizeMAC(s.host.LanMAC); hostMAC != "" {
		ld := s.localHostDeviceLocked()
		s.clientHistRx[hostMAC] = appendFloat(s.clientHistRx[hostMAC], roundTo((ld.CurrentInSpeed*8)/1e6, 3), 60)
		s.clientHistTx[hostMAC] = appendFloat(s.clientHistTx[hostMAC], roundTo((ld.CurrentOutSpeed*8)/1e6, 3), 60)
	}
	s.observeWiFiPresenceLocked(s.devices, s.arpMap, s.apSnap, now)
	s.mu.Unlock()
}

func (s *AgentState) pollLightLatency(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	latMs, ok := pingOnce(cctx, "223.5.5.5")
	if !ok {
		latMs, ok = pingOnce(cctx, "1.1.1.1")
	}
	now := time.Now()
	hourKey := now.Unix() / 3600
	s.mu.Lock()
	s.host.WanOnline = ok
	if ok {
		s.host.WanLatency = roundTo(latMs, 1)
	}
	slot, exists := s.wanHours[hourKey]
	if !exists {
		slot = &HourSlot{Hour: hourKey}
		s.wanHours[hourKey] = slot
	}
	slot.Samples++
	if ok {
		slot.Online++
		if latMs > slot.MaxLatency {
			slot.MaxLatency = roundTo(latMs, 1)
		}
	}
	for hk := range s.wanHours {
		if hk < hourKey-48 {
			delete(s.wanHours, hk)
		}
	}
	s.mu.Unlock()
}

// RunPolicyDelayTest runs Surge's real per-node latency test (`surge-cli test-all-policies --raw`)
// and optionally triggers a policy-group test so Smart/URL-Test winners refresh immediately.
func (s *AgentState) RunPolicyDelayTest(ctx context.Context, group string) (int, int, error) {
	s.delayMu.Lock()
	defer s.delayMu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	var (
		wg        sync.WaitGroup
		delays    map[string]PolicyDelayDetail
		testErr   error
		groupAv   []string
		groupErr  error
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		delays, testErr = s.surge.TestAllPoliciesDetailed(cctx)
	}()
	if group != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			groupAv, groupErr = s.surge.TestPolicyGroup(cctx, group)
		}()
	}
	wg.Wait()

	if testErr != nil {
		return 0, 0, testErr
	}

	var testRes map[string][]string
	_ = s.surge.GetJSON(cctx, "/v1/policy_groups/test_results", &testRes)
	gdList, gdErr := s.surge.GetPolicyGroupsDetailed(cctx)

	okCount := 0
	for _, det := range delays {
		if det.AvailableMs > 0 {
			okCount++
		}
	}

	s.mu.Lock()
	for name, det := range delays {
		s.nodeDelayDetails[name] = det
		s.nodeDelays[name] = det.AvailableMs
	}
	if group != "" && groupErr == nil && len(groupAv) > 0 {
		s.testResults[group] = groupAv
	}
	if len(testRes) > 0 {
		s.testResults = testRes
	}
	if gdErr == nil && len(gdList) > 0 {
		s.groupDetails = gdList
		for _, gd := range gdList {
			if gd.Selected != "" {
				s.selections[gd.Name] = gd.Selected
			}
		}
	}
	s.lastDelayTestAt = time.Now()
	s.mu.Unlock()

	return len(delays), okCount, nil
}

func (s *AgentState) pollSlow(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var (
		groups   map[string][]SurgePolicyMember
		testRes  map[string][]string
		env      SurgeEnvironment
		mods     SurgeModulesResp
		metrics  SurgeMetricsParsed
		errMet   error
	)
	if err := s.surge.GetJSON(cctx, "/v1/policy_groups", &groups); err == nil && len(groups) > 0 {
		sels := make(map[string]string, len(groups))
		var wg sync.WaitGroup
		var smu sync.Mutex
		for g := range groups {
			gName := g
			wg.Add(1)
			go func() {
				defer wg.Done()
				if sel, err := s.surge.GetGroupSelection(cctx, gName); err == nil && sel != "" {
					smu.Lock()
					sels[gName] = sel
					smu.Unlock()
				}
			}()
		}
		wg.Wait()

		_ = s.surge.GetJSON(cctx, "/v1/policy_groups/test_results", &testRes)
		_ = s.surge.GetJSON(cctx, "/v1/environment", &env)
		_ = s.surge.GetJSON(cctx, "/v1/modules", &mods)
		metrics, errMet = s.surge.GetMetrics(cctx)

		// Seed reverse IP -> domain cache from Surge live DNS cache (read-only HTTP JSON)
		var dnsResp struct {
			DNSCache []struct {
				Domain string   `json:"domain"`
				Data   []string `json:"data"`
			} `json:"dnsCache"`
		}
		if err := s.surge.GetJSON(cctx, "/v1/dns", &dnsResp); err == nil {
			for _, item := range dnsResp.DNSCache {
				if item.Domain == "" {
					continue
				}
				for _, ip := range item.Data {
					globalIPDomainCache.Put(ip, item.Domain)
				}
			}
		}

		var (
			gdList    []SurgeGroupDetail
			gdErr     error
			avoidList []string
			avoidErr  error
			rUsage    map[string]int
			rUsageErr error
			cliWg     sync.WaitGroup
		)
		cliWg.Add(3)
		go func() { defer cliWg.Done(); gdList, gdErr = s.surge.GetPolicyGroupsDetailed(cctx) }()
		go func() { defer cliWg.Done(); avoidList, avoidErr = s.surge.GetAvoidedPolicies(cctx) }()
		go func() { defer cliWg.Done(); rUsage, rUsageErr = s.surge.GetRuleUsage(cctx) }()
		cliWg.Wait()

		feats := map[string]bool{}
		for _, fn := range []string{"mitm", "capture", "rewrite", "scripting", "enhanced_mode", "system_proxy"} {
			var fr SurgeFeatureResp
			if err := s.surge.GetJSON(cctx, "/v1/features/"+fn, &fr); err == nil {
				feats[fn] = fr.Enabled
			}
		}

		s.mu.Lock()
		s.groups = groups
		s.selections = sels
		if gdErr == nil && len(gdList) > 0 {
			s.groupDetails = gdList
			for _, gd := range gdList {
				if gd.Selected != "" {
					s.selections[gd.Name] = gd.Selected
				}
			}
		}
		if avoidErr == nil {
			s.avoidedPolicies = avoidList
		}
		if rUsageErr == nil && len(rUsage) > 0 {
			s.ruleUsage = rUsage
		}
		if len(testRes) > 0 {
			s.testResults = testRes
		}
		if env.DeviceName != "" {
			s.deviceName = env.DeviceName
		}
		s.modules = mods
		s.features = feats
		if errMet == nil && metrics.Version != "" {
			s.metrics = metrics
			if metrics.MemoryBytes > 0 {
				s.host.SurgeMemMB = roundTo(metrics.MemoryBytes/(1024*1024), 1)
			}
		}
		s.mu.Unlock()
	}

	// Host stats & multi-target latency probes
	hostDyn := collectHostDynamic(s.host)

	targets := []struct {
		id, label, host, probeURL string
	}{
		{"cn", "阿里云", "223.5.5.5", ""},
		{"apple", "Apple", "17.253.144.10", "http://captive.apple.com/hotspot-detect.html"},
		{"cloudflare", "Cloudflare", "1.1.1.1", ""},
		{"google", "Google", "8.8.8.8", ""},
		{"github", "GitHub", "github.com", "https://github.com/robots.txt"},
	}
	probes := make([]PingProbeItem, 0, len(targets))
	var pwg sync.WaitGroup
	var pmu sync.Mutex
	var cnLat float64
	var cnOk bool
	nowSec := time.Now().Unix()

	for _, tg := range targets {
		tItem := tg
		pwg.Add(1)
		go func() {
			defer pwg.Done()
			var ms float64
			var ok bool
			if tItem.probeURL != "" {
				ms, ok = httpProbeOnce(cctx, tItem.probeURL)
			} else {
				ms, ok = pingOnce(cctx, tItem.host)
			}
			if !ok {
				return
			}
			ms = roundTo(ms, 1)
			pmu.Lock()
			probes = append(probes, PingProbeItem{ID: tItem.id, Label: tItem.label, Host: tItem.host, LatencyMs: ms, At: nowSec})
			if tItem.id == "cn" {
				cnLat = ms
				cnOk = true
			}
			pmu.Unlock()
		}()
	}
	pwg.Wait()
	var modemLat float64
	if gwIP := strings.TrimSpace(os.Getenv("WAN_GATEWAY_IP")); gwIP != "" {
		modemLat, _ = pingOnce(cctx, gwIP)
	}
	sort.Slice(probes, func(i, j int) bool { return probes[i].ID < probes[j].ID })

	hourKey := nowSec / 3600

	s.mu.Lock()
	s.host.CPUPct = hostDyn.CPUPct
	s.host.CPUCores = hostDyn.CPUCores
	s.host.MemUsedGB = hostDyn.MemUsedGB
	s.host.MemTotalGB = hostDyn.MemTotalGB
	s.host.UptimeSec = hostDyn.UptimeSec
	s.host.Load1 = hostDyn.Load1
	if s.metrics.MemoryBytes == 0 && hostDyn.SurgeMemMB > 0 {
		s.host.SurgeMemMB = hostDyn.SurgeMemMB
	}
	if hostDyn.TempC > 0 {
		s.host.TempC = hostDyn.TempC
	}
	if hostDyn.PowerW > 0 {
		s.host.PowerW = hostDyn.PowerW
	}
	if hostDyn.FanAvail {
		s.host.FanAvail = true
		s.host.FanRpm = hostDyn.FanRpm
		s.host.FanMinRpm = hostDyn.FanMinRpm
		s.host.FanMaxRpm = hostDyn.FanMaxRpm
	}
	if hostDyn.DiskTotalGB > 0 {
		s.host.DiskTotalGB = hostDyn.DiskTotalGB
		s.host.DiskUsedGB = hostDyn.DiskUsedGB
		s.host.DiskAvailGB = hostDyn.DiskAvailGB
	}
	s.host.WanOnline = cnOk || len(probes) > 0
	if cnOk {
		s.host.WanLatency = cnLat
	}
	if modemLat > 0 {
		s.host.WanHopMs = modemLat
	}
	if len(probes) > 0 {
		s.pingProbes = probes
	}
	slot, exists := s.wanHours[hourKey]
	if !exists {
		slot = &HourSlot{Hour: hourKey}
		s.wanHours[hourKey] = slot
	}
	slot.Samples++
	if s.host.WanOnline {
		slot.Online++
		if s.host.WanLatency > slot.MaxLatency {
			slot.MaxLatency = s.host.WanLatency
		}
	}
	for hk := range s.wanHours {
		if hk < hourKey-48 {
			delete(s.wanHours, hk)
		}
	}
	s.mu.Unlock()
}

func (s *AgentState) pollAP(ctx context.Context) {
	if !s.apCfg.Enabled {
		return
	}
	snap, err := collectAX86U(ctx, s.apCfg, s.dataDir)
	if err != nil {
		return
	}
	now := time.Now()
	s.mu.Lock()
	s.apSnap = snap
	s.observeWiFiPresenceLocked(s.devices, s.arpMap, snap, now)
	if now.Sub(s.lastRadioHist) >= 60*time.Second || len(s.radioHist) == 0 {
		s.lastRadioHist = now
		var pt RadioHistoryPoint
		pt.Ts = now.Unix()
		pt.Label = now.Format("15:04")
		var snr5Sum, snr5Cnt, snr24Sum, snr24Cnt int
		for _, r := range snap.Radios {
			if r.BandShort == "5g" {
				pt.Noise5g = r.NoiseFloorDbm
				pt.CoChan5g = r.CoChannelExternal
				pt.Neighbors5g = r.StrongNeighbors
				pt.Clients5g = r.ClientsCount
			} else {
				pt.Noise24g = r.NoiseFloorDbm
				pt.CoChan24g = r.CoChannelExternal
				pt.Neighbors24 = r.StrongNeighbors
				pt.Clients24g = r.ClientsCount
			}
		}
		for _, st := range snap.Stations {
			if st.RSSI < 0 && st.RSSI <= -75 {
				pt.WeakClients++
			}
			if st.SNR > 0 {
				if st.Band == "5g" {
					snr5Sum += st.SNR
					snr5Cnt++
				} else {
					snr24Sum += st.SNR
					snr24Cnt++
				}
			}
		}
		if snr5Cnt > 0 {
			pt.AvgSnr5g = snr5Sum / snr5Cnt
		}
		if snr24Cnt > 0 {
			pt.AvgSnr24g = snr24Sum / snr24Cnt
		}
		s.radioHist = append(s.radioHist, pt)
		if len(s.radioHist) > 288 {
			s.radioHist = s.radioHist[len(s.radioHist)-288:]
		}
	}
	s.mu.Unlock()
}

func (s *AgentState) pollTailscaleAndProfile(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	prof, err := s.surge.GetParsedCurrentProfile(cctx)
	if err == nil {
		s.mu.Lock()
		s.profile = prof
		ver := s.metrics.Version
		s.mu.Unlock()

		if len(prof.TailscalePolicies) > 0 {
			if ver == "" {
				ver = "6"
			}
			if ts, err := s.surge.GetTailscaleRuntime(cctx, prof.TailscalePolicies[0], ver); err == nil {
				s.mu.Lock()
				s.tailscale = ts
				if s.host.WanIP == "" && ts.PublicIP != "" {
					s.host.WanIP = ts.PublicIP
				}
				s.mu.Unlock()
			}
		}
	}
}

func (s *AgentState) pollPublicIP(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// Use a domestic IP endpoint that routes DIRECT under Surge Enhanced Mode
	// so we display the real broadband WAN IP & carrier (not a proxy node's ISP).
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, "https://myip.ipip.net/json", nil)
	if err != nil {
		return
	}
	tr := &http.Transport{Proxy: nil}
	hc := &http.Client{Timeout: 5 * time.Second, Transport: tr}
	resp, err := hc.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var info struct {
		Ret  string `json:"ret"`
		Data struct {
			IP       string   `json:"ip"`
			Location []string `json:"location"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err == nil && info.Data.IP != "" {
		carrier := ""
		city := ""
		if len(info.Data.Location) >= 5 {
			carrier = strings.TrimSpace(info.Data.Location[4])
		}
		if len(info.Data.Location) >= 3 {
			prov := strings.TrimSpace(info.Data.Location[1])
			c := strings.TrimSpace(info.Data.Location[2])
			if c != "" && c != prov {
				city = prov + c
			} else {
				city = prov
			}
		}
		ispDisplay := carrier
		switch {
		case strings.Contains(carrier, "电信"):
			ispDisplay = "中国电信"
		case strings.Contains(carrier, "联通"):
			ispDisplay = "中国联通"
		case strings.Contains(carrier, "移动"):
			ispDisplay = "中国移动"
		}
		if city != "" && ispDisplay != "" {
			ispDisplay = ispDisplay + " · " + city
		}
		s.mu.Lock()
		s.host.WanIP = info.Data.IP
		s.host.WanISP = ispDisplay
		s.mu.Unlock()
	}
}

func normalizeSpeedRun(r SpeedRunRecord) SpeedRunRecord {
	kind := strings.ToLower(strings.TrimSpace(r.Type))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(r.Mode))
	}
	if kind != "wan" && kind != "proxy" && kind != "lan" {
		kind = "lan"
	}
	r.Type = kind
	r.Mode = kind
	if r.Ts == 0 && r.TsMs > 0 {
		r.Ts = r.TsMs / 1000
	}
	if r.Ts == 0 {
		r.Ts = time.Now().Unix()
	}
	if r.TsMs == 0 {
		r.TsMs = r.Ts * 1000
	}
	if r.Time == "" {
		r.Time = time.Unix(r.Ts, 0).Format("01-02 15:04")
	}
	if r.Timestamp == "" {
		r.Timestamp = r.Time
	}
	if r.Target == "" {
		switch {
		case r.Server != "":
			r.Target = r.Server
		case r.Node != "":
			r.Target = r.Node
		case kind == "lan":
			r.Target = "Mac mini 局域网"
		case kind == "proxy":
			r.Target = "Surge 代理"
		default:
			r.Target = "外网测速"
		}
	}
	return r
}

func (s *AgentState) loadSpeedHistory() {
	b, err := os.ReadFile(filepath.Join(s.dataDir, "speed-history.json"))
	if err != nil {
		return
	}
	var list []SpeedRunRecord
	if err := json.Unmarshal(b, &list); err != nil {
		return
	}
	for i := range list {
		list[i] = normalizeSpeedRun(list[i])
	}
	s.speedHistory = list
}

func (s *AgentState) saveSpeedHistoryLocked() {
	b, err := json.MarshalIndent(s.speedHistory, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(filepath.Join(s.dataDir, "speed-history.json"), b)
}

func (s *AgentState) ListSpeedHistory() []SpeedRunRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SpeedRunRecord, len(s.speedHistory))
	for i, r := range s.speedHistory {
		out[i] = normalizeSpeedRun(r)
	}
	return out
}

func (s *AgentState) DeleteSpeedHistory(id string, clearAll bool) []SpeedRunRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	if clearAll {
		s.speedHistory = nil
	} else if id != "" {
		kept := s.speedHistory[:0]
		for _, r := range s.speedHistory {
			if r.ID != id {
				kept = append(kept, r)
			}
		}
		s.speedHistory = kept
	}
	s.saveSpeedHistoryLocked()
	out := make([]SpeedRunRecord, len(s.speedHistory))
	for i, r := range s.speedHistory {
		out[i] = normalizeSpeedRun(r)
	}
	return out
}

func (s *AgentState) AddSpeedRun(run SpeedRunRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run.ID == "" {
		run.ID = fmt.Sprintf("sp-%d", time.Now().UnixMilli())
	}
	run = normalizeSpeedRun(run)
	s.speedHistory = append([]SpeedRunRecord{run}, s.speedHistory...)
	if len(s.speedHistory) > 100 {
		s.speedHistory = s.speedHistory[:100]
	}
	s.saveSpeedHistoryLocked()
	s.addAuditLocked("operation", "notice",
		fmt.Sprintf("完成 %s 测速：↓%.1f / ↑%.1f Mbps", strings.ToUpper(run.Type), run.DownMbps, run.UpMbps),
		map[string]string{"mode": run.Type})
	s.savePresenceStateLocked()
}

func collectHostStatic() HostStats {
	lanIP, lanMAC := detectLanIPAndMAC()
	h := HostStats{
		Hostname:  "Mac mini (Surge)",
		OSVersion: "macOS",
		Kernel:    "Darwin",
		LanIP:     lanIP,
		LanMAC:    lanMAC,
		WanOnline: true,
	}
	if hn, err := os.Hostname(); err == nil && hn != "" {
		h.Hostname = strings.TrimSuffix(hn, ".local")
	}
	if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
		ver := strings.TrimSpace(string(out))
		if ver != "" {
			h.OSVersion = "macOS " + ver + " · Surge Gateway"
		}
	}
	if out, err := exec.Command("uname", "-r").Output(); err == nil {
		h.Kernel = "Darwin " + strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("sysctl", "-n", "hw.memsize").Output(); err == nil {
		if b, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64); err == nil && b > 0 {
			h.MemTotalGB = roundTo(b/(1024*1024*1024), 1)
		}
	}
	return h
}

func collectHostDynamic(base HostStats) HostStats {
	h := base
	if out, err := exec.Command("sysctl", "-n", "kern.boottime").Output(); err == nil {
		re := regexp.MustCompile(`sec\s*=\s*(\d+)`)
		if m := re.FindSubmatch(out); len(m) == 2 {
			if sec, err := strconv.ParseInt(string(m[1]), 10, 64); err == nil && sec > 0 {
				h.UptimeSec = time.Now().Unix() - sec
			}
		}
	}
	if out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output(); err == nil {
		fields := strings.Fields(strings.Trim(string(out), "{ }\n"))
		if len(fields) >= 1 {
			if l1, err := strconv.ParseFloat(fields[0], 64); err == nil {
				h.Load1 = roundTo(l1, 2)
			}
		}
	}
	if out, err := exec.Command("top", "-l", "1", "-n", "0").Output(); err == nil {
		re := regexp.MustCompile(`CPU usage:\s*([\d.]+)%\s*user,\s*([\d.]+)%\s*sys`)
		if m := re.FindSubmatch(out); len(m) == 3 {
			u, _ := strconv.ParseFloat(string(m[1]), 64)
			sy, _ := strconv.ParseFloat(string(m[2]), 64)
			tot := roundTo(u+sy, 1)
			h.CPUPct = tot
			h.CPUCores = [4]float64{tot, roundTo(tot*0.9, 1), roundTo(tot*0.8, 1), roundTo(tot*1.1, 1)}
		}
	}
	if out, err := exec.Command("vm_stat").Output(); err == nil {
		pageSize := 16384.0
		rePS := regexp.MustCompile(`page size of (\d+) bytes`)
		if m := rePS.FindSubmatch(out); len(m) == 2 {
			if ps, err := strconv.ParseFloat(string(m[1]), 64); err == nil {
				pageSize = ps
			}
		}
		getPages := func(label string) float64 {
			re := regexp.MustCompile(regexp.QuoteMeta(label) + `:\s*(\d+)`)
			if m := re.FindSubmatch(out); len(m) == 2 {
				v, _ := strconv.ParseFloat(string(m[1]), 64)
				return v
			}
			return 0
		}
		usedPages := getPages("Pages active") + getPages("Pages wired down") + getPages("Pages occupied by compressor")
		if usedPages > 0 {
			h.MemUsedGB = roundTo((usedPages*pageSize)/(1024*1024*1024), 2)
		}
	}
	if smc := readMacSMCSensors(); smc.Available {
		if smc.TempC > 0 {
			h.TempC = smc.TempC
		}
		if smc.PowerW > 0 {
			h.PowerW = smc.PowerW
		}
		if smc.FanRpm > 0 || smc.FanMaxRpm > 0 {
			h.FanAvail = true
			h.FanRpm = smc.FanRpm
			h.FanMinRpm = smc.FanMinRpm
			h.FanMaxRpm = smc.FanMaxRpm
		}
	}
	var stfs syscall.Statfs_t
	if err := syscall.Statfs("/", &stfs); err == nil && stfs.Blocks > 0 {
		bsize := float64(stfs.Bsize)
		totalGB := (float64(stfs.Blocks) * bsize) / (1024 * 1024 * 1024)
		availGB := (float64(stfs.Bavail) * bsize) / (1024 * 1024 * 1024)
		usedGB := math.Max(0, totalGB-availGB)
		h.DiskTotalGB = roundTo(totalGB, 1)
		h.DiskAvailGB = roundTo(availGB, 1)
		h.DiskUsedGB = roundTo(usedGB, 1)
	}
	return h
}

func detectLanIPAndMAC() (string, string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", ""
	}
	for _, ifc := range ifaces {
		if ifc.Name != "en0" && !strings.HasPrefix(ifc.Name, "en") {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
				ip := ipn.IP.String()
				if strings.HasPrefix(ip, "10.") || strings.HasPrefix(ip, "192.168.") || strings.HasPrefix(ip, "172.") {
					return ip, normalizeMAC(ifc.HardwareAddr.String())
				}
			}
		}
	}
	return "", ""
}

func (s *AgentState) isLocalHostRequestLocked(r SurgeRequest) bool {
	src := strings.TrimSpace(r.SourceAddress)
	if src == "" || src == "198.18.0.1" || src == "127.0.0.1" || src == "::1" {
		return true
	}
	if s.host.LanIP != "" && src == s.host.LanIP {
		return true
	}
	if s.deviceName != "" && r.DeviceName == s.deviceName {
		return true
	}
	return false
}

func (s *AgentState) normalizeRequestSrcIPLocked(r SurgeRequest) string {
	if s.isLocalHostRequestLocked(r) {
		if s.host.LanIP != "" {
			return s.host.LanIP
		}
		return "127.0.0.1"
	}
	return r.SourceAddress
}

// localHostDeviceLocked synthesizes a SurgeDevice entry for the Mac mini gateway host itself
// because Surge /v1/devices only lists downstream LAN/Tailscale clients.
func (s *AgentState) localHostDeviceLocked() SurgeDevice {
	hostMAC := normalizeMAC(s.host.LanMAC)
	var sumIn, sumOut, sumInSpd, sumOutSpd float64
	for _, d := range s.devices {
		if hostMAC != "" && normalizeMAC(d.PhysicalAddress) == hostMAC {
			continue
		}
		sumIn += d.InBytes
		sumOut += d.OutBytes
		sumInSpd += d.CurrentInSpeed
		sumOutSpd += d.CurrentOutSpeed
	}

	var ifaceIn, ifaceOut, ifaceInSpd, ifaceOutSpd float64
	if en0, ok := s.traffic.Interface["en0"]; ok {
		ifaceIn = en0.In
		ifaceOut = en0.Out
		ifaceInSpd = en0.InCurrentSpeed
		ifaceOutSpd = en0.OutCurrentSpeed
	} else {
		for name, ifc := range s.traffic.Interface {
			if name == "lo0" {
				continue
			}
			ifaceIn += ifc.In
			ifaceOut += ifc.Out
			ifaceInSpd += ifc.InCurrentSpeed
			ifaceOutSpd += ifc.OutCurrentSpeed
		}
	}

	localIn := math.Max(0, ifaceIn-sumIn)
	localOut := math.Max(0, ifaceOut-sumOut)
	diffInSpd := math.Max(0, ifaceInSpd-sumInSpd)
	diffOutSpd := math.Max(0, ifaceOutSpd-sumOutSpd)

	var reqInSpd, reqOutSpd float64
	activeConns := 0
	for _, r := range s.activeReqs {
		if s.isLocalHostRequestLocked(r) {
			activeConns++
			reqInSpd += r.InCurrentSpeed
			reqOutSpd += r.OutCurrentSpeed
		}
	}
	inSpd := math.Max(reqInSpd, diffInSpd)
	outSpd := math.Max(reqOutSpd, diffOutSpd)

	name := strings.TrimSpace(s.deviceName)
	if name == "" {
		name = s.host.Hostname
	}
	if name == "" {
		name = "Mac mini"
	}

	return SurgeDevice{
		Identifier:         hostMAC,
		Name:               name,
		Vendor:             "Apple Mac mini (M4)",
		PhysicalAddress:    hostMAC,
		DisplayIPAddress:   s.host.LanIP,
		DHCPAssignedIP:     s.host.LanIP,
		DHCPHostname:       s.host.Hostname,
		DHCPGatewayEnabled: true,
		CurrentInSpeed:     inSpd,
		CurrentOutSpeed:    outSpd,
		CurrentSpeed:       inSpd + outSpd,
		InBytes:            localIn,
		OutBytes:           localOut,
		TotalBytes:         localIn + localOut,
		ActiveConnections:  activeConns,
		TotalConnections:   activeConns,
	}
}

func httpProbeOnce(ctx context.Context, targetURL string) (float64, bool) {
	cctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodHead, targetURL, nil)
	if err != nil {
		return 0, false
	}
	hc := &http.Client{Timeout: 3500 * time.Millisecond}
	t0 := time.Now()
	resp, err := hc.Do(req)
	if err != nil {
		return 0, false
	}
	resp.Body.Close()
	return float64(time.Since(t0).Microseconds()) / 1000.0, true
}

func pingOnce(ctx context.Context, target string) (float64, bool) {
	cctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(cctx, "ping", "-c", "1", "-W", "1500", target).Output()
	if err != nil {
		return 0, false
	}
	re := regexp.MustCompile(`time=([\d.]+)\s*ms`)
	if m := re.FindSubmatch(out); len(m) == 2 {
		v, err := strconv.ParseFloat(string(m[1]), 64)
		if err == nil {
			return v, true
		}
	}
	return 0, false
}

func isDirectOrReject(name string) bool {
	u := strings.ToUpper(strings.TrimSpace(name))
	return u == "" || u == "DIRECT" || u == "REJECT" || u == "REJECT-TINYGIF" || u == "REJECT-DROP" || u == "REJECT-NO-DROP"
}

func bestDeviceIP(d SurgeDevice) string {
	if d.DisplayIPAddress != "" {
		return d.DisplayIPAddress
	}
	if d.DHCPDevice != nil && d.DHCPDevice.CurrentIP != "" {
		return d.DHCPDevice.CurrentIP
	}
	return d.DHCPLastIP
}

func isDeviceOnline(d SurgeDevice, nowSec int64) bool {
	if d.ActiveConnections > 0 || d.CurrentSpeed > 0 {
		return true
	}
	if d.DHCPLastSeenTS > 0 && nowSec-d.DHCPLastSeenTS < 120 {
		return true
	}
	return false
}

func appendFloat(arr []float64, v float64, maxLen int) []float64 {
	arr = append(arr, v)
	if len(arr) > maxLen {
		arr = arr[len(arr)-maxLen:]
	}
	return arr
}

func roundTo(v float64, digits int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func mapSurgeModeToMihomo(m string) string {
	switch strings.ToLower(m) {
	case "global-proxy", "global":
		return "global"
	case "direct":
		return "direct"
	default:
		return "rule"
	}
}

func mapGroupType(members []SurgePolicyMember, groupName string) string {
	ln := strings.ToLower(groupName)
	if strings.Contains(ln, "lb") || strings.Contains(ln, "load") {
		return "LoadBalance"
	}
	if strings.Contains(ln, "smart") || strings.Contains(ln, "auto") {
		return "URLTest"
	}
	return "Selector"
}

func (s *AgentState) BuildTelemetry(compact, history bool) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	nowMs := now.UnixMilli()
	nowSec := now.Unix()

	rateLimit := 60
	if history {
		rateLimit = 1200
	}
	wanRates := s.wanRates
	if len(wanRates) > rateLimit {
		wanRates = wanRates[len(wanRates)-rateLimit:]
	}
	proxyRates := s.proxyRates
	if len(proxyRates) > rateLimit {
		proxyRates = proxyRates[len(proxyRates)-rateLimit:]
	}

	var curDownBps, curUpBps, curProxyDownBps float64
	if len(wanRates) > 0 {
		last := wanRates[len(wanRates)-1]
		curDownBps = float64(last.Down)
		curUpBps = float64(last.Up)
	}
	if len(proxyRates) > 0 {
		curProxyDownBps = float64(proxyRates[len(proxyRates)-1].Down)
	}
	curDirectDownBps := math.Max(0, curDownBps-curProxyDownBps)

	var totalBytes, proxyBytes float64
	if en0, ok := s.traffic.Interface["en0"]; ok {
		totalBytes = en0.In + en0.Out
	}
	for name, c := range s.traffic.Connector {
		if !isDirectOrReject(name) {
			proxyBytes += c.In + c.Out
		}
	}
	if proxyBytes > totalBytes {
		totalBytes = proxyBytes
	}
	directBytes := math.Max(0, totalBytes-proxyBytes)

	ports := []map[string]any{
		{
			"id":         "eth0",
			"status":     "up-1g",
			"speedMbps":  1000,
			"duplex":     "Full",
			"rxMbps":     roundTo((curDownBps*8)/1e6, 3),
			"txMbps":     roundTo((curUpBps*8)/1e6, 3),
			"crcErrors":  0,
			"ratesValid": true,
		},
	}

	clients := make([]map[string]any, 0, len(s.devices)+len(s.apSnap.Stations))
	seenMAC := map[string]bool{}
	for _, d := range s.devices {
		mac := normalizeMAC(d.PhysicalAddress)
		if mac == "" {
			continue
		}
		seenMAC[mac] = true
		ip := bestDeviceIP(d)
		tr := s.tracks[mac]
		st, onWiFi := s.apSnap.Stations[mac]

		_, inARP := s.arpMap[mac]
		var online bool
		var onlineSince int64
		if onWiFi {
			online = true
			if tr != nil {
				onlineSince = tr.OnlineSince
			}
		} else if tr != nil && tr.IsWiFi {
			online = tr.Online
			onlineSince = tr.OnlineSince
		} else {
			online = isDeviceOnline(d, nowSec) || inARP
		}

		name := d.Name
		if name == "" {
			name = d.DHCPHostname
		}
		if name == "" {
			name = ip
		}
		fixed := d.DHCPAssignedIP != "" || (d.DHCPDevice != nil && (d.DHCPDevice.AssignedIP != "" || d.DHCPDevice.Address != ""))
		band := ""
		uplink := ""
		if onWiFi {
			band = st.Band
			uplink = s.apSnap.ID
		} else if tr != nil && tr.IsWiFi && tr.LastBand != "" {
			band = tr.LastBand
			uplink = s.apSnap.ID
		} else if online {
			band = "wired"
			uplink = "router"
		}
		model := d.Vendor
		if model == "Private Address Enabled" {
			model = ""
		}
		cli := map[string]any{
			"mac":        mac,
			"ip":         ip,
			"hostname":   d.DHCPHostname,
			"alias":      name,
			"model":      model,
			"fixedIp":    fixed,
			"online":     online,
			"iface":      "en0",
			"band":       band,
			"uplinkNode": uplink,
			"rxMbps":     roundTo((d.CurrentInSpeed*8)/1e6, 4),
			"txMbps":     roundTo((d.CurrentOutSpeed*8)/1e6, 4),
			"totalRxGb":  roundTo(d.InBytes/1e9, 3),
			"totalTxGb":  roundTo(d.OutBytes/1e9, 3),
			"conns":      d.ActiveConnections,
			"historyRx":  s.clientHistRx[mac],
			"historyTx":  s.clientHistTx[mac],
		}
		if onWiFi {
			cli["ssid"] = st.SSID
			if st.RSSI < 0 {
				cli["signalDbm"] = st.RSSI
			}
			if st.SNR > 0 {
				cli["snr"] = st.SNR
			}
			if st.LinkSpeedMbps > 0 {
				cli["linkSpeedMbps"] = st.LinkSpeedMbps
			}
			if st.InNetworkSec > 0 {
				cli["uptimeSec"] = st.InNetworkSec
			}
		} else if online && onlineSince > 0 && nowSec >= onlineSince {
			cli["uptimeSec"] = nowSec - onlineSince
		}
		clients = append(clients, cli)
	}
	// Include Mac mini itself as a first-class wired endpoint (Surge /v1/devices omits the gateway host)
	if hostMAC := normalizeMAC(s.host.LanMAC); hostMAC != "" && !seenMAC[hostMAC] {
		seenMAC[hostMAC] = true
		ld := s.localHostDeviceLocked()
		cli := map[string]any{
			"mac":        hostMAC,
			"ip":         ld.DisplayIPAddress,
			"hostname":   ld.DHCPHostname,
			"alias":      ld.Name,
			"model":      ld.Vendor,
			"fixedIp":    true,
			"online":     true,
			"iface":      "en0",
			"band":       "wired",
			"uplinkNode": "router",
			"rxMbps":     roundTo((ld.CurrentInSpeed*8)/1e6, 4),
			"txMbps":     roundTo((ld.CurrentOutSpeed*8)/1e6, 4),
			"totalRxGb":  roundTo(ld.InBytes/1e9, 3),
			"totalTxGb":  roundTo(ld.OutBytes/1e9, 3),
			"conns":      ld.ActiveConnections,
			"historyRx":  s.clientHistRx[hostMAC],
			"historyTx":  s.clientHistTx[hostMAC],
		}
		if s.host.UptimeSec > 0 {
			cli["uptimeSec"] = s.host.UptimeSec
		}
		clients = append(clients, cli)
	}
	// Also include any Wi-Fi station seen on AX86U that isn't in Surge's /v1/devices list
	for mac, st := range s.apSnap.Stations {
		if seenMAC[mac] {
			continue
		}
		ip := s.arpMap[mac]
		cli := map[string]any{
			"mac":        mac,
			"ip":         ip,
			"hostname":   ip,
			"alias":      "",
			"online":     true,
			"iface":      st.Iface,
			"band":       st.Band,
			"ssid":       st.SSID,
			"uplinkNode": s.apSnap.ID,
			"rxMbps":     0.0,
			"txMbps":     0.0,
			"totalRxGb":  0.0,
			"totalTxGb":  0.0,
			"conns":      0,
		}
		if st.RSSI < 0 {
			cli["signalDbm"] = st.RSSI
		}
		if st.SNR > 0 {
			cli["snr"] = st.SNR
		}
		if st.LinkSpeedMbps > 0 {
			cli["linkSpeedMbps"] = st.LinkSpeedMbps
		}
		if st.InNetworkSec > 0 {
			cli["uptimeSec"] = st.InNetworkSec
		}
		clients = append(clients, cli)
	}
	sort.Slice(clients, func(i, j int) bool {
		oi, _ := clients[i]["online"].(bool)
		oj, _ := clients[j]["online"].(bool)
		if oi != oj {
			return oi
		}
		ri, _ := clients[i]["rxMbps"].(float64)
		rj, _ := clients[j]["rxMbps"].(float64)
		if ri != rj {
			return ri > rj
		}
		ti, _ := clients[i]["totalRxGb"].(float64)
		tj, _ := clients[j]["totalRxGb"].(float64)
		return ti > tj
	})

	var wanHours []HourSlot
	for _, slot := range s.wanHours {
		wanHours = append(wanHours, *slot)
	}
	sort.Slice(wanHours, func(i, j int) bool { return wanHours[i].Hour < wanHours[j].Hour })

	services := []map[string]any{
		{"id": "nikki", "name": "Surge Mac 网关引擎", "running": s.surgeOnline, "enabled": true},
		{"id": "dnsmasq", "name": "Surge DHCP 服务", "running": true, "enabled": true},
		{"id": "tailscale", "name": "Surge 内置 Tailscale", "running": s.tailscale.Online, "enabled": len(s.profile.TailscalePolicies) > 0},
		{"id": "ax86u", "name": "ASUS RT-AX86U AP 遥测", "running": s.apSnap.Online, "enabled": s.apCfg.Enabled},
		{"id": "enhanced_mode", "name": "Surge 增强模式 (VIF)", "running": s.features["enhanced_mode"], "enabled": s.features["enhanced_mode"]},
		{"id": "mitm", "name": "MITM 解密", "running": s.features["mitm"], "enabled": s.features["mitm"]},
		{"id": "rewrite", "name": "URL 重写 (Rewrite)", "running": s.features["rewrite"], "enabled": s.features["rewrite"]},
		{"id": "scripting", "name": "脚本引擎 (Scripting)", "running": s.features["scripting"], "enabled": s.features["scripting"]},
	}

	activeApps := buildActiveAppsSummary(s.activeReqs, nowMs)

	surgeVer := "Surge Mac Gateway"
	if s.metrics.Version != "" {
		surgeVer = "Surge " + s.metrics.Version
	}

	mihomo := map[string]any{
		"online":          s.surgeOnline,
		"version":         surgeVer,
		"mode":            mapSurgeModeToMihomo(s.outboundMode),
		"memorySource":    "rss",
		"memoryMb":        s.host.SurgeMemMB,
		"connections":     len(s.activeReqs),
		"proxyTrafficGb":  roundTo(proxyBytes/1e9, 2),
		"directTrafficGb": roundTo(directBytes/1e9, 2),
		"proxyRateMbps":   roundTo((curProxyDownBps*8)/1e6, 2),
		"directRateMbps":  roundTo((curDirectDownBps*8)/1e6, 2),
		"rates":           wanRates,
		"proxyRates":      proxyRates,
		"selections":      s.selections,
	}

	if !compact {
		mihomo["proxies"] = s.buildProxiesMapLocked()
		mihomo["flows"] = s.buildFlowsLocked()
		mihomo["domainStats"] = s.buildDomainStatsLocked()
		mihomo["ruleProviders"] = s.buildRuleProvidersLocked()
	}

	fanObj := map[string]any{"available": false}
	if s.host.FanAvail {
		pct := 0
		if s.host.FanMaxRpm > s.host.FanMinRpm && s.host.FanRpm >= s.host.FanMinRpm {
			pct = int(math.Round(float64(s.host.FanRpm-s.host.FanMinRpm) / float64(s.host.FanMaxRpm-s.host.FanMinRpm) * 100))
		}
		fanObj = map[string]any{
			"available": true,
			"rpm":       s.host.FanRpm,
			"minRpm":    s.host.FanMinRpm,
			"maxRpm":    s.host.FanMaxRpm,
			"pct":       pct,
			"mode":      "auto",
		}
	}

	sysObj := map[string]any{
		"host":           s.host.Hostname,
		"osVersion":      s.host.OSVersion,
		"kernelVersion":  s.host.Kernel,
		"cpuPct":         s.host.CPUPct,
		"cpuCores":       s.host.CPUCores,
		"memUsedGb":      s.host.MemUsedGB,
		"memTotalGb":     s.host.MemTotalGB,
		"uptimeSec":      s.host.UptimeSec,
		"load1":          s.host.Load1,
		"tempC":          s.host.TempC,
		"cpuPowerW":      s.host.PowerW,
		"fanRpm":         s.host.FanRpm,
		"lanIp":          s.host.LanIP,
		"wanIp":          s.host.WanIP,
		"wanIsp":         s.host.WanISP,
		"wanAsn":         s.host.WanASN,
		"wanCarrierId":   inferCarrier(s.host.WanISP),
		"wanOnline":      s.host.WanOnline,
		"wanLatencyMs":   s.host.WanLatency,
		"wanHopMs":       s.host.WanHopMs,
		"conntrackCount": len(s.activeReqs),
		"fan":            fanObj,
	}

	tsObj := map[string]any{
		"online":      s.tailscale.Online,
		"version":     s.tailscale.Version,
		"subnet":      s.tailscale.Subnet,
		"ip":          s.tailscale.SelfIPv4,
		"peersOnline": s.tailscale.PeersOnline,
		"directPeers": s.tailscale.DirectPeers,
		"relayPeers":  s.tailscale.RelayPeers,
		"rxMbps":      s.tailscale.RxMbps,
		"txMbps":      s.tailscale.TxMbps,
	}

	apNodes := []map[string]any{}
	if s.apSnap.Online {
		ch5, ch24 := "", ""
		c5, c24 := 0, 0
		for _, r := range s.apSnap.Radios {
			if r.BandShort == "5g" {
				ch5 = fmt.Sprintf("CH %d / %d MHz", r.Channel, r.WidthMhz)
				c5 = r.ClientsCount
			} else {
				ch24 = fmt.Sprintf("CH %d / %d MHz", r.Channel, r.WidthMhz)
				c24 = r.ClientsCount
			}
		}
		apNodes = append(apNodes, map[string]any{
			"id":                s.apSnap.ID,
			"name":              s.apSnap.Name,
			"model":             s.apSnap.Model,
			"location":          "主无线 AP",
			"ip":                s.apSnap.IP,
			"mac":               s.apSnap.MAC,
			"backhaul":          s.apSnap.Backhaul,
			"backhaulSpeedMbps": s.apSnap.BackhaulSpeedMbps,
			"channel5g":         ch5,
			"channel24g":        ch24,
			"clients5g":         c5,
			"clients24g":        c24,
			"clientsIot":        0,
			"clientsWired":      0,
			"online":            true,
		})
	}

	disks := []map[string]any{}
	if s.host.DiskTotalGB > 0 {
		disks = append(disks, map[string]any{
			"id":         "apple-ssd",
			"name":       "Apple SSD (macOS)",
			"model":      "Apple Fabric NVMe SSD",
			"device":     "disk3s1s1",
			"mount":      "/",
			"filesystem": "APFS",
			"role":       "系统与持久化存储",
			"totalGb":    s.host.DiskTotalGB,
			"usedGb":     s.host.DiskUsedGB,
			"tempC":      s.host.TempC,
		})
	}

	out := map[string]any{
		"mode":       "live",
		"timestamp":  nowMs,
		"activeApps": activeApps,
		"traffic24h": map[string]any{"total": int64(totalBytes), "proxy": int64(proxyBytes)},
		"wanRates":   wanRates,
		"wanHours":   wanHours,
		"apNodes":    apNodes,
		"system":     sysObj,
		"ports":      ports,
		"clients":    clients,
		"disks":      disks,
		"docker":     []any{},
		"services":   services,
		"mihomo":     mihomo,
		"sqm":        map[string]any{"enabled": false},
		"tailscale":  tsObj,
	}
	if compact {
		out["compact"] = true
	}
	return out
}

// BuildPortsHistory returns real en0/eth0 traffic history derived from persisted wanRates.
func (s *AgentState) BuildPortsHistory() map[string]any {
	s.mu.RLock()
	rates := append([]RatePoint(nil), s.wanRates...)
	s.mu.RUnlock()

	const stepSec = 30
	type bucket struct {
		ts     int64
		dnSum  float64
		upSum  float64
		count  int
	}
	bMap := map[int64]*bucket{}
	for _, r := range rates {
		sec := r.At / 1000
		k := (sec / stepSec) * stepSec
		b, ok := bMap[k]
		if !ok {
			b = &bucket{ts: k}
			bMap[k] = b
		}
		b.dnSum += float64(r.Down)
		b.upSum += float64(r.Up)
		b.count++
	}
	keys := make([]int64, 0, len(bMap))
	for k := range bMap {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	if len(keys) > 60 {
		keys = keys[len(keys)-60:]
	}

	points := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		b := bMap[k]
		avgDn := b.dnSum / float64(b.count)
		avgUp := b.upSum / float64(b.count)
		points = append(points, map[string]any{
			"ts":      k,
			"label":   time.Unix(k, 0).Format("15:04"),
			"rxBytes": int64(avgDn * stepSec),
			"txBytes": int64(avgUp * stepSec),
		})
	}

	return map[string]any{
		"ok":        true,
		"stepSec":   stepSec,
		"updatedAt": time.Now().Unix(),
		"ports": []map[string]any{
			{
				"id":     "eth0",
				"points": points,
			},
		},
	}
}

func (s *AgentState) buildProxiesMapLocked() map[string]any {
	proxies := map[string]any{
		"DIRECT": map[string]any{"name": "DIRECT", "type": "Direct", "alive": true, "hidden": false, "udp": true, "history": []any{}},
		"REJECT": map[string]any{"name": "REJECT", "type": "Reject", "alive": true, "hidden": false, "udp": true, "history": []any{}},
	}
	groupNames := make([]string, 0, len(s.groups))
	for g := range s.groups {
		groupNames = append(groupNames, g)
	}
	sort.Strings(groupNames)

	globalAll := []string{"DIRECT", "REJECT"}
	delayTime := time.Now()
	if !s.lastDelayTestAt.IsZero() {
		delayTime = s.lastDelayTestAt
	}
	nowISO := delayTime.Format(time.RFC3339)

	for _, g := range groupNames {
		members := s.groups[g]
		all := make([]string, 0, len(members))
		for _, m := range members {
			all = append(all, m.Name)
			if !m.IsGroup && m.Name != "DIRECT" && m.Name != "REJECT" {
				if _, exists := proxies[m.Name]; !exists {
					hist := []any{}
					alive := true
					if d, ok := s.nodeDelays[m.Name]; ok {
						hist = append(hist, map[string]any{"time": nowISO, "delay": d})
						alive = d > 0
					}
					ptype := m.TypeDescription
					if ptype == "" {
						ptype = "Proxy"
					}
					proxies[m.Name] = map[string]any{
						"name":    m.Name,
						"type":    ptype,
						"alive":   alive,
						"hidden":  false,
						"udp":     true,
						"history": hist,
					}
				}
			}
		}
		sel := s.selections[g]
		if sel == "" {
			if tr, ok := s.testResults[g]; ok && len(tr) > 0 {
				sel = tr[0]
			} else if len(all) > 0 {
				sel = all[0]
			}
		}
		proxies[g] = map[string]any{
			"name":    g,
			"type":    mapGroupType(members, g),
			"alive":   true,
			"hidden":  false,
			"udp":     true,
			"all":     all,
			"now":     sel,
			"history": []any{},
		}
		globalAll = append(globalAll, g)
	}

	globalNow := ""
	for _, preferred := range []string{"Proxy", "PROXY", "smart", "HK-LB"} {
		if _, ok := s.groups[preferred]; ok {
			globalNow = preferred
			break
		}
	}
	if globalNow == "" && len(groupNames) > 0 {
		globalNow = groupNames[0]
	}
	proxies["GLOBAL"] = map[string]any{
		"name":    "GLOBAL",
		"type":    "Selector",
		"alive":   true,
		"hidden":  false,
		"udp":     true,
		"all":     globalAll,
		"now":     globalNow,
		"history": []any{},
	}
	return proxies
}

func (s *AgentState) buildFlowsLocked() []map[string]any {
	reqs := append([]SurgeRequest(nil), s.activeReqs...)
	sort.Slice(reqs, func(i, j int) bool {
		si := reqs[i].InCurrentSpeed + reqs[i].OutCurrentSpeed
		sj := reqs[j].InCurrentSpeed + reqs[j].OutCurrentSpeed
		if si != sj {
			return si > sj
		}
		bi := reqs[i].InBytes + reqs[i].OutBytes
		bj := reqs[j].InBytes + reqs[j].OutBytes
		if bi != bj {
			return bi > bj
		}
		return reqs[i].StartDate > reqs[j].StartDate
	})

	out := make([]map[string]any, 0, len(reqs))
	for _, r := range reqs {
		host, port := parseReqHostPort(r)
		egress := r.PolicyName
		if egress == "" {
			egress = r.OriginalPolicyName
		}
		isProxy := !isDirectOrReject(egress)
		rule, payload := splitRule(r.Rule)
		netw := "TCP"
		if strings.EqualFold(r.Method, "UDP") {
			netw = "UDP"
		}
		tStr := ""
		if r.StartDate > 0 {
			tStr = time.Unix(int64(r.StartDate), 0).Format("01/02 15:04:05")
		}
		srcIP := s.normalizeRequestSrcIPLocked(r)
		downRateMbps := roundTo((r.InCurrentSpeed*8)/1e6, 4)
		upRateMbps := roundTo((r.OutCurrentSpeed*8)/1e6, 4)
		rateMbps := roundTo(((r.InCurrentSpeed+r.OutCurrentSpeed)*8)/1e6, 4)
		out = append(out, map[string]any{
			"source":       "mihomo",
			"controllable": true,
			"id":           strconv.FormatInt(r.ID, 10),
			"time":         tStr,
			"sourceIp":     srcIP,
			"host":         host,
			"port":         port,
			"network":      netw,
			"rule":         rule,
			"rulePayload":  payload,
			"egress":       egress,
			"isProxy":      isProxy,
			"rateMbps":     rateMbps,
			"downRateMbps": downRateMbps,
			"upRateMbps":   upRateMbps,
			"downloadMb":   roundTo(r.InBytes/(1024*1024), 6),
			"uploadMb":     roundTo(r.OutBytes/(1024*1024), 6),
		})
	}
	return out
}

func (s *AgentState) buildDomainStatsLocked() []map[string]any {
	type agg struct {
		domain string
		rule   string
		egress string
		proxy  bool
		down   float64
		up     float64
		conns  int
	}
	byDom := map[string]*agg{}
	for _, list := range [][]SurgeRequest{s.recentReqs, s.activeReqs} {
		for _, r := range list {
			host, _ := parseReqHostPort(r)
			if host == "" {
				continue
			}
			a, ok := byDom[host]
			if !ok {
				egress := r.PolicyName
				if egress == "" {
					egress = r.OriginalPolicyName
				}
				rule, _ := splitRule(r.Rule)
				a = &agg{domain: host, rule: rule, egress: egress, proxy: !isDirectOrReject(egress)}
				byDom[host] = a
			}
			a.down += r.InBytes
			a.up += r.OutBytes
			a.conns++
		}
	}
	list := make([]*agg, 0, len(byDom))
	for _, a := range byDom {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return (list[i].down + list[i].up) > (list[j].down + list[j].up) })
	if len(list) > 50 {
		list = list[:50]
	}
	out := make([]map[string]any, 0, len(list))
	for _, a := range list {
		out = append(out, map[string]any{
			"domain":      a.domain,
			"rule":        a.rule,
			"egress":      a.egress,
			"isProxy":     a.proxy,
			"downGb":      roundTo(a.down/1e9, 4),
			"upGb":        roundTo(a.up/1e9, 4),
			"connections": a.conns,
		})
	}
	return out
}

func (s *AgentState) buildRuleProvidersLocked() []map[string]any {
	out := make([]map[string]any, 0, len(s.modules.Available))
	enSet := map[string]bool{}
	for _, m := range s.modules.Enabled {
		enSet[m] = true
	}
	for _, name := range s.modules.Available {
		if !enSet[name] {
			continue
		}
		out = append(out, map[string]any{
			"name":      name,
			"behavior":  "classical",
			"ruleCount": 1,
			"updatedAt": "Surge Module",
		})
	}
	return out
}

func parseReqHostPort(r SurgeRequest) (string, int) {
	host := strings.TrimSpace(r.RemoteHost)
	port := 443
	portExplicit := false
	if host == "" && r.URL != "" {
		raw := r.URL
		if strings.Contains(raw, "://") {
			if idx := strings.Index(raw, "://"); idx >= 0 {
				raw = raw[idx+3:]
			}
		}
		if idx := strings.IndexByte(raw, '/'); idx >= 0 {
			raw = raw[:idx]
		}
		host = raw
	}
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		if pn, err := strconv.Atoi(p); err == nil {
			port = pn
			portExplicit = true
		}
	}
	remoteIP := strings.TrimSpace(r.RemoteAddress)
	if rh, rp, err := net.SplitHostPort(remoteIP); err == nil {
		remoteIP = rh
		if !portExplicit {
			if pn, err := strconv.Atoi(rp); err == nil {
				port = pn
				portExplicit = true
			}
		}
	}
	if host == "" {
		host = remoteIP
	}

	// Layer 1: Extract real TLS/QUIC SNI from Surge notes when RemoteHost is a raw IP
	if host == "" || isBareIP(host) {
		if sni := extractSNIFromNotes(r.Notes); sni != "" {
			host = sni
		}
	}
	// Layer 2: Reverse lookup from Surge DNS cache / observed domain->IP mappings
	if isBareIP(host) {
		if resolved := globalIPDomainCache.Lookup(host); resolved != "" {
			host = resolved
		}
	}
	// Feed observed domain -> remoteIP back into the reverse cache
	if host != "" && !isBareIP(host) && remoteIP != "" && isBareIP(remoteIP) {
		globalIPDomainCache.Put(remoteIP, host)
	}
	return host, port
}

func splitRule(r string) (string, string) {
	r = strings.TrimSpace(r)
	if r == "" {
		return "FINAL", ""
	}
	parts := strings.SplitN(r, ",", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	}
	return r, ""
}

func inferCarrier(isp string) string {
	l := strings.ToLower(isp)
	switch {
	case strings.Contains(l, "telecom") || strings.Contains(l, "chinatelecom") || strings.Contains(l, "chinanet") || strings.Contains(isp, "电信"):
		return "telecom"
	case strings.Contains(l, "unicom") || strings.Contains(isp, "联通"):
		return "unicom"
	case strings.Contains(l, "mobile") || strings.Contains(l, "cmcc") || strings.Contains(isp, "移动"):
		return "mobile"
	default:
		return "other"
	}
}
