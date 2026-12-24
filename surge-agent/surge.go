package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type SurgeClient struct {
	BaseURL   string
	APIKey    string
	ProxyAddr string
	CLIPath   string
	HTTP      *http.Client
}

type SurgeOutbound struct {
	Mode string `json:"mode"`
}

type SurgeEnvironment struct {
	DeviceName string `json:"deviceName"`
}

type SurgeInterfaceTraffic struct {
	In              float64 `json:"in"`
	Out             float64 `json:"out"`
	InCurrentSpeed  float64 `json:"inCurrentSpeed"`
	OutCurrentSpeed float64 `json:"outCurrentSpeed"`
	InMaxSpeed      float64 `json:"inMaxSpeed"`
	OutMaxSpeed     float64 `json:"outMaxSpeed"`
}

type SurgeConnectorTraffic struct {
	In              float64 `json:"in"`
	Out             float64 `json:"out"`
	InCurrentSpeed  float64 `json:"inCurrentSpeed"`
	OutCurrentSpeed float64 `json:"outCurrentSpeed"`
	InMaxSpeed      float64 `json:"inMaxSpeed"`
	OutMaxSpeed     float64 `json:"outMaxSpeed"`
	TestBytes       float64 `json:"testBytes"`
}

type SurgeTraffic struct {
	StartTime float64                          `json:"startTime"`
	Interface map[string]SurgeInterfaceTraffic `json:"interface"`
	Connector map[string]SurgeConnectorTraffic `json:"connector"`
}

type SurgeTrafficSpeed struct {
	In                   float64   `json:"in"`
	Out                  float64   `json:"out"`
	DownloadSpeedHistory []float64 `json:"downloadSpeedHistory"`
	UploadSpeedHistory   []float64 `json:"uploadSpeedHistory"`
}

type SurgeDHCPDevice struct {
	ShouldHandledBySurge bool   `json:"shouldHandledBySurge"`
	HandledBySurge       bool   `json:"handledBySurge"`
	DHCPHostname         string `json:"dhcpHostname"`
	DHCPLastSeen         string `json:"dhcpLastSeen"`
	CurrentIP            string `json:"currentIP"`
	AssignedIP           string `json:"assignedIP"`
	PhysicalAddress      string `json:"physicalAddress"`
	WaitingToReconnect   bool   `json:"waitingToReconnect"`
	DNSName              string `json:"dnsName"`
	Address              string `json:"address"`
}

type SurgeDevice struct {
	Identifier           string             `json:"identifier"`
	Name                 string             `json:"name"`
	Vendor               string             `json:"vendor"`
	PhysicalAddress      string             `json:"physicalAddress"`
	DisplayIPAddress     string             `json:"displayIPAddress"`
	DHCPLastIP           string             `json:"dhcpLastIP"`
	DHCPAssignedIP       string             `json:"dhcpAssignedIP"`
	DHCPHostname         string             `json:"dhcpHostname"`
	DNSName              string             `json:"dnsName"`
	DHCPGatewayEnabled   bool               `json:"dhcpGatewayEnabled"`
	DHCPLastSeenTS       int64              `json:"dhcpLastSeenTimestamp"`
	CurrentInSpeed       float64            `json:"currentInSpeed"`
	CurrentOutSpeed      float64            `json:"currentOutSpeed"`
	CurrentSpeed         float64            `json:"currentSpeed"`
	InBytes              float64            `json:"inBytes"`
	OutBytes             float64            `json:"outBytes"`
	TotalBytes           float64            `json:"totalBytes"`
	ActiveConnections    int                `json:"activeConnections"`
	TotalConnections     int                `json:"totalConnections"`
	HasTCPConnection     bool               `json:"hasTCPConnection"`
	HasProxyConnection   bool               `json:"hasProxyConnection"`
	TopHost              string             `json:"topHostBySingleConnectionTraffic"`
	InBytesStat          map[string]float64 `json:"inBytesStat"`
	OutBytesStat         map[string]float64 `json:"outBytesStat"`
	DHCPDevice           *SurgeDHCPDevice   `json:"dhcpDevice"`
}

type SurgeDevicesResp struct {
	Devices               []SurgeDevice `json:"devices"`
	APControllerAvailable any           `json:"apControllerAvailable"`
}

type SurgePolicyMember struct {
	Name            string `json:"name"`
	TypeDescription string `json:"typeDescription"`
	IsGroup         bool   `json:"isGroup"`
	Enabled         bool   `json:"enabled"`
}

type SurgeTimingRecord struct {
	Name       string  `json:"name"`
	DurationIn float64 `json:"durationInMillisecond"`
}

type SurgeRequest struct {
	ID                 int64               `json:"id"`
	RemoteAddress      string              `json:"remoteAddress"`
	RemoteHost         string              `json:"remoteHost"`
	URL                string              `json:"URL"`
	Method             string              `json:"method"`
	Interface          string              `json:"interface"`
	SourceAddress      string              `json:"sourceAddress"`
	SourcePort         int                 `json:"sourcePort"`
	LocalAddress       string              `json:"localAddress"`
	PolicyName         string              `json:"policyName"`
	OriginalPolicyName string              `json:"originalPolicyName"`
	Rule               string              `json:"rule"`
	DeviceName         string              `json:"deviceName"`
	Status             string              `json:"status"`
	InBytes            float64             `json:"inBytes"`
	OutBytes           float64             `json:"outBytes"`
	InCurrentSpeed     float64             `json:"inCurrentSpeed"`
	OutCurrentSpeed    float64             `json:"outCurrentSpeed"`
	InMaxSpeed         float64             `json:"inMaxSpeed"`
	OutMaxSpeed        float64             `json:"outMaxSpeed"`
	StartDate          float64             `json:"startDate"`
	SetupCompletedDate float64             `json:"setupCompletedDate"`
	CompletedDate      float64             `json:"completedDate"`
	Completed          bool                `json:"completed"`
	Failed             bool                `json:"failed"`
	Rejected           bool                `json:"rejected"`
	Local              bool                `json:"local"`
	PID                int                 `json:"pid"`
	ProcessPath        string              `json:"processPath"`
	TakeoverMode       any                 `json:"takeoverMode"`
	Notes              []string            `json:"notes"`
	TimingRecords      []SurgeTimingRecord `json:"timingRecords"`
}

type PolicyDelayDetail struct {
	AvailableMs int    `json:"availableMs"`
	TCPMs       int    `json:"tcpMs"`
	Error       string `json:"error,omitempty"`
}

type SurgeGroupDetail struct {
	Name     string              `json:"name"`
	Type     string              `json:"type"`
	Selected string              `json:"selected"`
	Avoided  []string            `json:"avoided"`
	Options  []SurgePolicyMember `json:"options"`
}

type SurgeRuleExplainStep struct {
	Group    string `json:"group"`
	Reason   string `json:"reason"`
	Type     string `json:"type"`
	Selected string `json:"selected"`
}

type SurgeRuleSource struct {
	Type string `json:"type"`
	File string `json:"file"`
	Line int    `json:"line"`
}

type SurgeRuleExplainResp struct {
	Rule            string                 `json:"rule"`
	RulePolicy      string                 `json:"rule-policy"`
	Final           string                 `json:"final"`
	FinalType       string                 `json:"final-type"`
	Steps           []SurgeRuleExplainStep `json:"steps"`
	Notes           []string               `json:"notes"`
	RuleSource      *SurgeRuleSource       `json:"rule-source,omitempty"`
	MatchedSubRules []string               `json:"matched-sub-rules"`
	DurationMs      float64                `json:"duration-ms"`
}

type SurgeRequestsResp struct {
	Requests []SurgeRequest `json:"requests"`
}

type SurgeModulesResp struct {
	Enabled   []string `json:"enabled"`
	Available []string `json:"available"`
}

type SurgeFeatureResp struct {
	Enabled bool `json:"enabled"`
}

type SurgeMetricsParsed struct {
	Version         string
	Build           string
	UptimeSec       float64
	MemoryBytes     float64
	ActiveRequests  int
	DNSCacheEntries int
}

type SurgeProfileParsed struct {
	TailscalePolicies []string
	HostRewrites      []DNSRewriteEntry
	Rules             []string
}

type DNSRewriteEntry struct {
	Domain string `json:"domain"`
	A      string `json:"a"`
}

type SurgeTailscaleStatus struct {
	Online       bool
	PolicyName   string
	Version      string
	SelfIPv4     string
	Subnet       string
	PeersOnline  int
	DirectPeers  int
	RelayPeers   int
	TotalPeers   int
	RxMbps       float64
	TxMbps       float64
	PublicIP     string
}

func NewSurgeClient() (*SurgeClient, error) {
	baseURL := strings.TrimRight(os.Getenv("SURGE_API_URL"), "/")
	apiKey := os.Getenv("SURGE_API_KEY")
	proxyAddr := os.Getenv("SURGE_HTTP_PROXY")
	if proxyAddr == "" {
		proxyAddr = "http://127.0.0.1:6152"
	}
	cliPath := "/Applications/Surge.app/Contents/Applications/surge-cli"
	if _, err := os.Stat(cliPath); err != nil {
		cliPath = ""
	}

	if baseURL != "" && apiKey != "" {
		return &SurgeClient{
			BaseURL:   baseURL,
			APIKey:    apiKey,
			ProxyAddr: proxyAddr,
			CLIPath:   cliPath,
			HTTP:      &http.Client{Timeout: 8 * time.Second},
		}, nil
	}

	home, _ := os.UserHomeDir()
	patterns := []string{
		filepath.Join(home, "Library/Application Support/com.nssurge.surge-mac/Profiles/*.conf"),
		filepath.Join(home, "Library/Mobile Documents/iCloud~com~nssurge~inc/Documents/*.conf"),
		filepath.Join(home, ".config/surge/*.conf"),
	}
	reAPI := regexp.MustCompile(`(?m)^\s*http-api\s*=\s*([^@\s]+)@([^\s#]+)`)
	type cand struct {
		url string
		key string
	}
	var cands []cand
	seen := map[string]bool{}
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		for _, p := range matches {
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			if m := reAPI.FindSubmatch(data); len(m) == 3 {
				k := strings.TrimSpace(string(m[1]))
				addr := strings.TrimSpace(string(m[2]))
				addr = strings.Replace(addr, "0.0.0.0:", "127.0.0.1:", 1)
				if !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
					addr = "http://" + addr
				}
				sig := addr + "|" + k
				if !seen[sig] {
					seen[sig] = true
					cands = append(cands, cand{url: addr, key: k})
				}
			}
		}
	}

	if baseURL != "" {
		for i := range cands {
			cands[i].url = baseURL
		}
	}

	hc := &http.Client{Timeout: 3 * time.Second}
	for _, c := range cands {
		sc := &SurgeClient{BaseURL: c.url, APIKey: c.key, ProxyAddr: proxyAddr, CLIPath: cliPath, HTTP: hc}
		var out SurgeOutbound
		if err := sc.GetJSON(context.Background(), "/v1/outbound", &out); err == nil && out.Mode != "" {
			sc.HTTP = &http.Client{Timeout: 10 * time.Second}
			return sc, nil
		}
	}
	if len(cands) > 0 {
		return &SurgeClient{
			BaseURL:   cands[0].url,
			APIKey:    cands[0].key,
			ProxyAddr: proxyAddr,
			CLIPath:   cliPath,
			HTTP:      &http.Client{Timeout: 10 * time.Second},
		}, nil
	}
	return nil, errors.New("未找到可用的 Surge HTTP API 配置，请设置 SURGE_API_URL 和 SURGE_API_KEY")
}

func (s *SurgeClient) do(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("X-Key", s.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("surge %s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (s *SurgeClient) GetJSON(ctx context.Context, path string, out any) error {
	return s.do(ctx, http.MethodGet, path, nil, out)
}

func (s *SurgeClient) GetText(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.BaseURL+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Key", s.APIKey)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("surge GET %s: status %d", path, resp.StatusCode)
	}
	return string(raw), nil
}

func (s *SurgeClient) PostJSON(ctx context.Context, path string, body any, out any) error {
	return s.do(ctx, http.MethodPost, path, body, out)
}

func (s *SurgeClient) GetMetrics(ctx context.Context) (SurgeMetricsParsed, error) {
	txt, err := s.GetText(ctx, "/v1/metrics")
	if err != nil {
		return SurgeMetricsParsed{}, err
	}
	var m SurgeMetricsParsed
	reBuild := regexp.MustCompile(`surge_build_info\{[^}]*version="([^"]+)"[^}]*build="([^"]+)"`)
	for _, line := range strings.Split(txt, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if sm := reBuild.FindStringSubmatch(line); len(sm) == 3 {
			m.Version = sm[1]
			m.Build = sm[2]
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		val, err := strconv.ParseFloat(f[1], 64)
		if err != nil {
			continue
		}
		switch f[0] {
		case "surge_uptime_seconds":
			m.UptimeSec = val
		case "surge_memory_bytes":
			m.MemoryBytes = val
		case "surge_active_requests":
			m.ActiveRequests = int(val)
		case "surge_dns_cache_entries":
			m.DNSCacheEntries = int(val)
		}
	}
	return m, nil
}

func (s *SurgeClient) GetParsedCurrentProfile(ctx context.Context) (SurgeProfileParsed, error) {
	var resp struct {
		Profile string `json:"profile"`
	}
	if err := s.GetJSON(ctx, "/v1/profiles/current", &resp); err != nil {
		return SurgeProfileParsed{}, err
	}
	var parsed SurgeProfileParsed
	curSec := ""
	for _, rawLine := range strings.Split(resp.Profile, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			curSec = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		switch {
		case curSec == "proxy":
			if parts := strings.SplitN(line, "=", 2); len(parts) == 2 {
				name := strings.TrimSpace(parts[0])
				val := strings.ToLower(strings.TrimSpace(parts[1]))
				if strings.HasPrefix(val, "tailscale") {
					parsed.TailscalePolicies = append(parsed.TailscalePolicies, name)
				}
			}
		case curSec == "host":
			if parts := strings.SplitN(line, "=", 2); len(parts) == 2 {
				dom := strings.TrimSpace(parts[0])
				val := strings.TrimSpace(parts[1])
				// Skip DoH server overrides that contain long tokens/URLs
				if strings.HasPrefix(val, "server:http") {
					continue
				}
				parsed.HostRewrites = append(parsed.HostRewrites, DNSRewriteEntry{Domain: dom, A: val})
			}
		case curSec == "rule":
			parsed.Rules = append(parsed.Rules, line)
		}
	}
	return parsed, nil
}

// GetTailscaleRuntime queries Surge's built-in Tailscale runtime via local surge-cli.
func (s *SurgeClient) GetTailscaleRuntime(ctx context.Context, policyName, surgeVersion string) (SurgeTailscaleStatus, error) {
	if s.CLIPath == "" || policyName == "" {
		return SurgeTailscaleStatus{}, errors.New("surge-cli or tailscale policy unavailable")
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, s.CLIPath, "proxy-runtime-status", policyName, "--raw").Output()
	if err != nil {
		return SurgeTailscaleStatus{}, err
	}
	var raw struct {
		Traffic struct {
			InCurrentSpeed  float64 `json:"inCurrentSpeed"`
			OutCurrentSpeed float64 `json:"outCurrentSpeed"`
		} `json:"traffic"`
		Tailscale struct {
			State             string   `json:"state"`
			SelfIPv4          string   `json:"selfIPv4"`
			ReportedEndpoints []string `json:"reportedEndpoints"`
			DNS               struct {
				AutomaticRouteSuffix string `json:"automaticRouteSuffix"`
			} `json:"dns"`
			Peers []struct {
				Name           string `json:"name"`
				Online         bool   `json:"online"`
				Status         string `json:"status"`
				ConnectionType string `json:"connectionType"`
			} `json:"peers"`
		} `json:"tailscale"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return SurgeTailscaleStatus{}, err
	}

	st := SurgeTailscaleStatus{
		Online:     raw.Tailscale.State == "ready" || raw.Tailscale.SelfIPv4 != "",
		PolicyName: policyName,
		Version:    "Surge " + surgeVersion,
		SelfIPv4:   raw.Tailscale.SelfIPv4,
		TotalPeers: len(raw.Tailscale.Peers),
		RxMbps:     roundTo((raw.Traffic.InCurrentSpeed*8)/1e6, 3),
		TxMbps:     roundTo((raw.Traffic.OutCurrentSpeed*8)/1e6, 3),
	}
	if st.SelfIPv4 != "" && raw.Tailscale.DNS.AutomaticRouteSuffix != "" {
		st.Subnet = st.SelfIPv4 + " · " + raw.Tailscale.DNS.AutomaticRouteSuffix
	} else if st.SelfIPv4 != "" {
		st.Subnet = st.SelfIPv4
	}
	for _, p := range raw.Tailscale.Peers {
		if !p.Online {
			continue
		}
		st.PeersOnline++
		if strings.EqualFold(p.Status, "direct") || strings.EqualFold(p.ConnectionType, "direct") {
			st.DirectPeers++
		} else {
			st.RelayPeers++
		}
	}
	for _, ep := range raw.Tailscale.ReportedEndpoints {
		host := ep
		if h, _, err := net.SplitHostPort(ep); err == nil {
			host = h
		}
		if host != "" && !strings.HasPrefix(host, "10.") && !strings.HasPrefix(host, "192.168.") && !strings.HasPrefix(host, "172.") {
			st.PublicIP = host
			break
		}
	}
	return st, nil
}

func (s *SurgeClient) GetGroupSelection(ctx context.Context, group string) (string, error) {
	var resp struct {
		Policy string `json:"policy"`
	}
	err := s.GetJSON(ctx, "/v1/policy_groups/select?group_name="+url.QueryEscape(group), &resp)
	return resp.Policy, err
}

func (s *SurgeClient) SelectGroupPolicy(ctx context.Context, group, policy string) error {
	return s.PostJSON(ctx, "/v1/policy_groups/select", map[string]string{
		"group_name": group,
		"policy":     policy,
	}, nil)
}

func (s *SurgeClient) TestPolicyGroup(ctx context.Context, group string) ([]string, error) {
	var resp struct {
		Available []string `json:"available"`
	}
	err := s.PostJSON(ctx, "/v1/policy_groups/test", map[string]string{
		"group_name": group,
	}, &resp)
	return resp.Available, err
}

// TestAllPoliciesDetailed invokes `surge-cli test-all-policies --raw` to measure real RTT (ms)
// and TCP handshake ms for every policy node in Surge.
func (s *SurgeClient) TestAllPoliciesDetailed(ctx context.Context) (map[string]PolicyDelayDetail, error) {
	if s.CLIPath == "" {
		return nil, errors.New("未找到 surge-cli，无法测量节点真实延迟")
	}
	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, s.CLIPath, "test-all-policies", "--raw").Output()
	if err != nil {
		return nil, fmt.Errorf("surge-cli test-all-policies 失败: %w", err)
	}
	var raw map[string]struct {
		Available     float64 `json:"available"`
		Receive       float64 `json:"receive"`
		TCP           float64 `json:"tcp"`
		RoundOneTotal float64 `json:"round-one-total"`
		Error         string  `json:"error"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("解析测速结果失败: %w", err)
	}
	res := make(map[string]PolicyDelayDetail, len(raw))
	for name, item := range raw {
		if item.Error != "" {
			res[name] = PolicyDelayDetail{AvailableMs: 0, TCPMs: 0, Error: item.Error}
			continue
		}
		ms := item.Available
		if ms <= 0 {
			ms = item.Receive
		}
		if ms <= 0 {
			ms = item.TCP
		}
		if ms <= 0 {
			ms = item.RoundOneTotal
		}
		avail := 0
		if ms > 0 {
			avail = int(ms + 0.5)
			if avail < 1 {
				avail = 1
			}
		}
		tcp := 0
		if item.TCP > 0 {
			tcp = int(item.TCP + 0.5)
			if tcp < 1 {
				tcp = 1
			}
		}
		res[name] = PolicyDelayDetail{AvailableMs: avail, TCPMs: tcp}
	}
	return res, nil
}

func (s *SurgeClient) GetPolicyGroupsDetailed(ctx context.Context) ([]SurgeGroupDetail, error) {
	if s.CLIPath == "" {
		return nil, errors.New("surge-cli 不可用")
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, s.CLIPath, "policy-group", "list", "--raw").Output()
	if err != nil {
		return nil, err
	}
	var resp struct {
		Groups []SurgeGroupDetail `json:"groups"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, err
	}
	return resp.Groups, nil
}

func (s *SurgeClient) GetAvoidedPolicies(ctx context.Context) ([]string, error) {
	if s.CLIPath == "" {
		return nil, errors.New("surge-cli 不可用")
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, s.CLIPath, "policy-avoid", "list", "--raw").Output()
	if err != nil {
		return nil, err
	}
	var resp struct {
		Avoided []string `json:"avoided"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, err
	}
	return resp.Avoided, nil
}

func (s *SurgeClient) SetPolicyAvoid(ctx context.Context, policy string, avoided bool) error {
	if s.CLIPath == "" {
		return errors.New("surge-cli 不可用")
	}
	sub := "remove"
	if avoided {
		sub = "add"
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, s.CLIPath, "policy-avoid", sub, policy).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return nil
}

func (s *SurgeClient) ResetGroupAuto(ctx context.Context, group string) error {
	if s.CLIPath == "" {
		return errors.New("surge-cli 不可用")
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, s.CLIPath, "policy-group", "set", group, "auto").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return nil
}

func (s *SurgeClient) GetRuleUsage(ctx context.Context) (map[string]int, error) {
	if s.CLIPath == "" {
		return nil, errors.New("surge-cli 不可用")
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, s.CLIPath, "dump", "rule-usage", "--raw").Output()
	if err != nil {
		return nil, err
	}
	var resp struct {
		Rules map[string]int `json:"rules"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, err
	}
	return resp.Rules, nil
}

func (s *SurgeClient) ExplainRule(ctx context.Context, target, sourceIP, processPath string) (*SurgeRuleExplainResp, error) {
	if s.CLIPath == "" {
		return nil, errors.New("surge-cli 不可用")
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, errors.New("请输入要测试的域名或 URL")
	}
	args := []string{"rule", "explain", target}
	if ip := strings.TrimSpace(sourceIP); ip != "" {
		args = append(args, "source-address="+ip)
	}
	if pp := strings.TrimSpace(processPath); pp != "" {
		args = append(args, "process-path="+pp)
	}
	args = append(args, "--raw")
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, s.CLIPath, args...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	var resp SurgeRuleExplainResp
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, fmt.Errorf("解析规则诊断结果失败: %w", err)
	}
	return &resp, nil
}

func (s *SurgeClient) SetOutboundMode(ctx context.Context, mode string) error {
	switch strings.ToLower(mode) {
	case "global", "global-proxy":
		mode = "global-proxy"
	case "direct":
		mode = "direct"
	default:
		mode = "rule"
	}
	return s.PostJSON(ctx, "/v1/outbound", map[string]string{"mode": mode}, nil)
}

func (s *SurgeClient) KillRequest(ctx context.Context, id int64) error {
	return s.PostJSON(ctx, "/v1/requests/kill", map[string]int64{"id": id}, nil)
}

func (s *SurgeClient) UpdateExternalResources(ctx context.Context) error {
	return s.PostJSON(ctx, "/v1/external_resources/update", map[string]any{}, nil)
}

func (s *SurgeClient) FlushDNS(ctx context.Context) error {
	return s.PostJSON(ctx, "/v1/dns/flush", map[string]any{}, nil)
}

func (s *SurgeClient) SetFeature(ctx context.Context, name string, enabled bool) error {
	return s.PostJSON(ctx, "/v1/features/"+name, map[string]bool{"enabled": enabled}, nil)
}

func (s *SurgeClient) ReloadProfile(ctx context.Context) error {
	return s.PostJSON(ctx, "/v1/profiles/reload", map[string]any{}, nil)
}

func (s *SurgeClient) UpdateDevice(ctx context.Context, mac string, fields map[string]any) error {
	body := map[string]any{"physicalAddress": mac}
	for k, v := range fields {
		body[k] = v
	}
	return s.PostJSON(ctx, "/v1/devices", body, nil)
}

func (s *SurgeClient) DNSLookup(ctx context.Context, domain string) (map[string]any, error) {
	var resp map[string]any
	err := s.GetJSON(ctx, "/v1/dns/lookup?q="+url.QueryEscape(domain), &resp)
	return resp, err
}
