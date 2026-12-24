package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:4181", "listen address")
	distDir := flag.String("dist", "", "optional built frontend dist directory")
	dataDir := flag.String("data", "", "persistent state directory")
	publicAuth := flag.Bool("public-auth", true, "require password authentication for public internet requests (LAN/Tailscale stay passwordless)")
	setPassword := flag.Bool("set-password", false, "interactively set or update the public access password and exit")
	flag.Parse()

	if *dataDir == "" {
		home, _ := os.UserHomeDir()
		*dataDir = filepath.Join(home, ".local/share/homelab-surge")
	}

	if *setPassword {
		if err := RunInteractiveSetPassword(*dataDir); err != nil {
			log.Fatalf("设置密码失败: %v", err)
		}
		return
	}

	authMgr := NewPublicAuthManager(*dataDir, *publicAuth)

	surge, err := NewSurgeClient()
	if err != nil {
		log.Fatalf("Surge HTTP API 初始化失败: %v", err)
	}
	log.Printf("Connected to Surge HTTP API at %s", surge.BaseURL)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	state := NewAgentState(surge, *dataDir)
	state.Start(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		switch {
		case path == "auth/status":
			authMgr.HandleStatus(w, r)
			return
		case path == "auth/login" && r.Method == http.MethodPost:
			authMgr.HandleLogin(w, r)
			return
		case path == "auth/logout" && r.Method == http.MethodPost:
			authMgr.HandleLogout(w, r)
			return
		case path == "health":
			handleAPI(state, authMgr, path, w, r)
			return
		}
		if !authMgr.IsAuthenticated(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"ok":            false,
				"authenticated": false,
				"error":         "需要公网访问认证",
			})
			return
		}
		state.TouchViewer()
		handleAPI(state, authMgr, path, w, r)
	})

	if *distDir != "" {
		fs := http.FileServer(http.Dir(*distDir))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			p := filepath.Join(*distDir, filepath.Clean("/"+r.URL.Path))
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				fs.ServeHTTP(w, r)
				return
			}
			http.ServeFile(w, r, filepath.Join(*distDir, "index.html"))
		})
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shCtx, shCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shCancel()
		_ = srv.Shutdown(shCtx)
		state.Shutdown()
		log.Printf("Flushed persisted state to %s", *dataDir)
	}()

	log.Printf("homelab-surge-agent listening on http://%s", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
	<-shutdownDone
}

func handleAPI(s *AgentState, authMgr *PublicAuthManager, path string, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	switch {
	// --- Health ---
	case path == "health":
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"host": s.host.Hostname,
			"mode": "live",
		})
	case path == "recovery":
		writeJSON(w, http.StatusOK, map[string]any{"guardianAlive": false, "pending": false})
	case path == "tools/confirm" && r.Method == http.MethodPost:
		writeJSON(w, http.StatusOK, map[string]any{"token": "surge-local", "notBeforeMs": 0})

	// --- Core Telemetry ---
	case path == "telemetry":
		writeJSON(w, http.StatusOK, s.BuildTelemetry(q.Get("compact") == "1", q.Get("history") == "1"))

	// --- Analytics & Observe ---
	case path == "analytics/traffic":
		writeJSON(w, http.StatusOK, s.BuildAnalyticsTraffic(q))
	case path == "clients/throughput":
		writeJSON(w, http.StatusOK, s.BuildClientThroughput(q))
	case path == "clients/audit":
		writeJSON(w, http.StatusOK, s.BuildClientAudit(q))
	case path == "timeline":
		writeJSON(w, http.StatusOK, s.BuildTimeline(q))
	case path == "audit":
		writeJSON(w, http.StatusOK, s.BuildAuditPage(q))
	case path == "observe/overview":
		writeJSON(w, http.StatusOK, s.BuildObserveOverview())
	case path == "observe/health":
		writeJSON(w, http.StatusOK, s.BuildObserveHealth(q.Get("window")))
	case path == "observe/topology/events":
		s.mu.RLock()
		evts := make([]ClientEventRecord, 0, len(s.clientEvents))
		for i := len(s.clientEvents) - 1; i >= 0; i-- {
			evts = append(evts, s.clientEvents[i])
		}
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hours": 24, "truncated": false, "events": evts})
	case path == "observe/dns/queries":
		writeJSON(w, http.StatusOK, s.BuildDNSQueries(q))
	case path == "dhcp/ledger":
		writeJSON(w, http.StatusOK, s.BuildDHCPLedger())

	// --- Live Surge Proxy Controls ---
	case path == "mihomo/select" && r.Method == http.MethodPost:
		var body struct {
			Group string `json:"group"`
			Name  string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Group == "" || body.Name == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "参数无效"})
			return
		}
		if err := s.surge.SelectGroupPolicy(r.Context(), body.Group, body.Name); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.mu.Lock()
		prev := s.selections[body.Group]
		s.selections[body.Group] = body.Name
		for i := range s.groupDetails {
			if s.groupDetails[i].Name == body.Group {
				s.groupDetails[i].Selected = body.Name
				break
			}
		}
		s.addAuditLocked("operation", "notice", fmt.Sprintf("切换 Surge 策略组 %s → %s", body.Group, body.Name), map[string]string{"from": prev, "to": body.Name})
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case path == "mihomo/mode" && r.Method == http.MethodPost:
		var body struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "参数无效"})
			return
		}
		if err := s.surge.SetOutboundMode(r.Context(), body.Mode); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.mu.Lock()
		s.outboundMode = body.Mode
		s.addAuditLocked("operation", "notice", "切换 Surge 出站模式为 "+body.Mode, nil)
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case path == "mihomo/delay" && r.Method == http.MethodPost:
		var body struct {
			Group string `json:"group"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		tested, okCount, err := s.RunPolicyDelayTest(r.Context(), body.Group)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tested": tested, "available": okCount})

	case path == "mihomo/connections/close" && r.Method == http.MethodPost:
		var body struct {
			ID  string `json:"id"`
			All bool   `json:"all"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.ID != "" {
			idNum, err := strconv.ParseInt(body.ID, 10, 64)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "连接 ID 无效"})
				return
			}
			if err := s.surge.KillRequest(r.Context(), idNum); err != nil {
				writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case path == "mihomo/rules/update" && r.Method == http.MethodPost:
		if err := s.surge.UpdateExternalResources(r.Context()); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.addAudit("operation", "notice", "已触发 Surge 外部规则与资源更新", nil)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	// --- Surge-native Policy, Rule Explain & Requests ---
	case path == "surge/policies" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, s.BuildSurgePolicies())

	case path == "surge/requests" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, s.BuildSurgeRequests(q.Get("scope")))

	case path == "surge/policy-avoid" && r.Method == http.MethodPost:
		var body struct {
			Policy  string `json:"policy"`
			Avoided bool   `json:"avoided"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Policy) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "策略名无效"})
			return
		}
		if err := s.surge.SetPolicyAvoid(r.Context(), body.Policy, body.Avoided); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		avoidList, _ := s.surge.GetAvoidedPolicies(r.Context())
		gdList, _ := s.surge.GetPolicyGroupsDetailed(r.Context())
		s.mu.Lock()
		if avoidList != nil {
			s.avoidedPolicies = avoidList
		}
		if len(gdList) > 0 {
			s.groupDetails = gdList
			for _, gd := range gdList {
				if gd.Selected != "" {
					s.selections[gd.Name] = gd.Selected
				}
			}
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "avoided": avoidList})

	case path == "surge/group-auto" && r.Method == http.MethodPost:
		var body struct {
			Group string `json:"group"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Group) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "策略组无效"})
			return
		}
		if err := s.surge.ResetGroupAuto(r.Context(), body.Group); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		gdList, _ := s.surge.GetPolicyGroupsDetailed(r.Context())
		s.mu.Lock()
		if len(gdList) > 0 {
			s.groupDetails = gdList
			for _, gd := range gdList {
				if gd.Selected != "" {
					s.selections[gd.Name] = gd.Selected
				}
			}
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case path == "surge/rule-explain" && r.Method == http.MethodPost:
		var body struct {
			Target      string `json:"target"`
			SourceIP    string `json:"sourceIp"`
			ProcessPath string `json:"processPath"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Target) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请输入要诊断的域名或 URL"})
			return
		}
		res, err := s.surge.ExplainRule(r.Context(), body.Target, body.SourceIP, body.ProcessPath)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})

	case path == "surge/settings" && r.Method == http.MethodGet:
		s.mu.RLock()
		feats := make(map[string]bool, len(s.features))
		for k, v := range s.features {
			feats[k] = v
		}
		mods := s.modules
		ver := s.metrics.Version
		mode := mapSurgeModeToMihomo(s.outboundMode)
		dataDir := s.dataDir
		s.mu.RUnlock()
		if ver == "" {
			ver = "Surge Mac"
		} else {
			ver = "Surge " + ver
		}

		files := []map[string]any{}
		if entries, err := os.ReadDir(dataDir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
					continue
				}
				if info, err := e.Info(); err == nil {
					files = append(files, map[string]any{
						"name":      e.Name(),
						"bytes":     info.Size(),
						"updatedAt": info.ModTime().Unix(),
					})
				}
			}
		}

		authMgr.mu.Lock()
		authMgr.reloadLocked()
		pwConfigured := authMgr.cfg != nil
		authEnabled := authMgr.enabled
		authMgr.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"version":        ver,
			"mode":           mode,
			"features":       feats,
			"modules":        mods,
			"dataDir":        dataDir,
			"persistedFiles": files,
			"publicAuth": map[string]any{
				"enabled":            authEnabled,
				"passwordConfigured": pwConfigured,
			},
		})

	case path == "surge/feature" && r.Method == http.MethodPost:
		var body struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		}
		allowed := map[string]bool{
			"enhanced_mode": true,
			"mitm":          true,
			"rewrite":       true,
			"scripting":     true,
			"capture":       true,
			"system_proxy":  true,
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !allowed[body.Name] {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "不支持的功能项"})
			return
		}
		if err := s.surge.SetFeature(r.Context(), body.Name, body.Enabled); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.mu.Lock()
		s.features[body.Name] = body.Enabled
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": body.Name, "enabled": body.Enabled})

	case path == "surge/reload" && r.Method == http.MethodPost:
		if err := s.surge.ReloadProfile(r.Context()); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case path == "surge/flush-dns" && r.Method == http.MethodPost:
		if err := s.surge.FlushDNS(r.Context()); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	// --- Infrastructure Nodes (NAS & PVE) ---
	case path == "infra" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, s.BuildInfraOverview())

	case path == "infra/refresh" && r.Method == http.MethodPost:
		s.infra.PollAll(r.Context(), true)
		writeJSON(w, http.StatusOK, s.BuildInfraOverview())

	case path == "surge/flush-state" && r.Method == http.MethodPost:
		s.FlushAllPersisted()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ts": time.Now().Unix()})

	// --- Client Alias (via Surge /v1/devices) ---
	case path == "clients/alias" && r.Method == http.MethodPost:
		var body struct {
			MAC   string `json:"mac"`
			Alias string `json:"alias"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.MAC == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "MAC 无效"})
			return
		}
		if err := s.surge.UpdateDevice(r.Context(), strings.ToUpper(body.MAC), map[string]any{"name": body.Alias}); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.addAudit("operation", "notice", fmt.Sprintf("修改设备 %s 别名为 %s", body.MAC, body.Alias), map[string]string{"target": strings.ToUpper(body.MAC)})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	// --- DNS & Diagnostics ---
	case path == "dns/lookup":
		dom := strings.TrimSpace(q.Get("domain"))
		if dom == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "缺少域名"})
			return
		}
		t0 := time.Now()
		res, err := s.surge.DNSLookup(r.Context(), dom)
		elapsed := time.Since(t0).Milliseconds()
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "domain": dom, "ips": []string{}, "isFakeIp": false, "elapsedMs": elapsed, "raw": err.Error()})
			return
		}
		rawBytes, _ := json.Marshal(res)
		var ips []string
		if arr, ok := res["result"].([]any); ok {
			for _, it := range arr {
				if s, ok := it.(string); ok {
					ips = append(ips, s)
				}
			}
		}
		isFake := false
		for _, ip := range ips {
			if strings.HasPrefix(ip, "198.18.") {
				isFake = true
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"domain":    dom,
			"ips":       ips,
			"isFakeIp":  isFake,
			"elapsedMs": elapsed,
			"raw":       string(rawBytes),
		})

	case path == "ping" && r.Method == http.MethodPost:
		s.handlePing(w, r)

	case path == "control/diagnose":
		ip := q.Get("ip")
		mac := strings.ToUpper(q.Get("mac"))
		s.mu.RLock()
		var found *SurgeDevice
		for i := range s.devices {
			if (mac != "" && strings.EqualFold(s.devices[i].PhysicalAddress, mac)) || (ip != "" && bestDeviceIP(s.devices[i]) == ip) {
				d := s.devices[i]
				found = &d
				break
			}
		}
		if found == nil {
			hostMAC := normalizeMAC(s.host.LanMAC)
			if (mac != "" && hostMAC != "" && strings.EqualFold(mac, hostMAC)) || (ip != "" && ip == s.host.LanIP) {
				ld := s.localHostDeviceLocked()
				found = &ld
			}
		}
		wanLat := s.host.WanLatency
		wanOn := s.host.WanOnline
		s.mu.RUnlock()

		steps := []map[string]any{}
		if found != nil {
			handled := found.DHCPGatewayEnabled || (found.DHCPDevice != nil && found.DHCPDevice.HandledBySurge)
			modeStr := "由 Surge 网关接管"
			if !handled {
				modeStr = "绕过 Surge（直连上级路由）"
			}
			steps = append(steps,
				map[string]any{"id": "link", "title": "设备状态", "status": "ok", "summary": fmt.Sprintf("%s (%s) · 活跃连接 %d", found.Name, bestDeviceIP(*found), found.ActiveConnections)},
				map[string]any{"id": "policy", "title": "网关路由", "status": "ok", "summary": modeStr},
			)
		}
		steps = append(steps, map[string]any{
			"id": "wan", "title": "外网连通",
			"status":  map[bool]string{true: "ok", false: "bad"}[wanOn],
			"summary": fmt.Sprintf("外网探测 %.1f ms", wanLat),
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"level":      map[bool]string{true: "ok", false: "bad"}[wanOn],
			"conclusion": "Surge 网关检查完成",
			"steps":      steps,
		})

	// --- Speedtest ---
	case path == "lan-speed/ping":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case path == "lan-speed/down":
		s.handleLanSpeedDown(w, r)
	case path == "lan-speed/up" && r.Method == http.MethodPost:
		s.handleLanSpeedUp(w, r)
	case path == "speedtest/stream":
		s.handleSpeedtestStream(w, r, false)
	case path == "proxy-speedtest/stream":
		s.handleSpeedtestStream(w, r, true)
	case path == "speedtest":
		s.mu.RLock()
		var last any = map[string]any{"ok": true}
		if len(s.speedHistory) > 0 {
			last = s.speedHistory[0]
		}
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, last)
	case path == "speed-history" && r.Method == http.MethodGet:
		s.mu.RLock()
		list := append([]SpeedRunRecord(nil), s.speedHistory...)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runs": list, "history": list})
	case path == "speed-history" && r.Method == http.MethodPost:
		var run SpeedRunRecord
		if err := json.NewDecoder(r.Body).Decode(&run); err == nil {
			s.AddSpeedRun(run)
		}
		s.mu.RLock()
		list := append([]SpeedRunRecord(nil), s.speedHistory...)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runs": list, "history": list})
	case path == "speed-history" && r.Method == http.MethodDelete:
		s.mu.Lock()
		s.speedHistory = nil
		s.saveSpeedHistoryLocked()
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runs": []any{}, "history": []any{}})

	// --- Honest empty/stub responses for unsupported OpenWrt-specific modules ---
	case path == "control/status":
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "armed": false, "roles": map[string]any{}, "devices": []any{}, "newDevices": []any{}})
	case path == "policy/device-control":
		writeJSON(w, http.StatusOK, map[string]any{"antiRandomMac": false, "armed": false, "checkedAt": time.Now().Unix(), "devices": []any{}, "runtime": map[string]any{}, "error": "Surge 网关模式暂未启用 nftables 设备限速"})
	case path == "policy/zones":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "zones": []any{}, "matrix": []any{}})
	case path == "autopilot/status":
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"available":       false,
			"mode":            "paused",
			"frozen":          false,
			"monthKey":        time.Now().Format("2006-01"),
			"totalMonthlyMb":  0,
			"totalCapMb":      0,
			"perHostCapMb":    0,
			"budgetExhausted": false,
			"busyWindow":      false,
			"probing":         false,
			"lastLivenessAt":  0,
			"lastWarmAt":      0,
			"hosts":           []any{},
			"lanes":           []any{},
			"events":          []any{},
		})
	case path == "radios":
		writeJSON(w, http.StatusOK, s.BuildRadios())
	case path == "ports/history":
		writeJSON(w, http.StatusOK, s.BuildPortsHistory())
	case path == "bluetooth/devices":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "available": false, "devices": []any{}})
	case path == "floorplan/config":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "available": false, "rooms": []any{}})
	case path == "floorplan/pins":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pins": map[string]any{}})
	case path == "floorplan/presence":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rooms": map[string]any{}})
	case path == "nikki/rules":
		s.mu.RLock()
		rules := append([]string(nil), s.profile.Rules...)
		ver := s.metrics.Version
		s.mu.RUnlock()
		if ver == "" {
			ver = "Surge Mac"
		} else {
			ver = "Surge " + ver
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": ver, "rules": rules})
	case path == "files/roots":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "roots": []any{}})
	case path == "files/list":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entries": []any{}})
	case path == "gateway/wan-events":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "events": []any{}})
	case path == "gateway/exposure":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []any{}})
	case path == "notify":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "configured": false})
	case path == "control/upnp":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": false, "leases": []any{}})
	case path == "security/radar":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "events": []any{}, "summary": map[string]any{}})
	case path == "system/ota":
		writeJSON(w, http.StatusOK, map[string]any{"currentVersion": s.host.OSVersion, "status": "idle"})
	case path == "system/cpufreq":
		writeJSON(w, http.StatusOK, map[string]any{"available": false})
	case path == "system/hd-idle":
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "disks": []any{}})
	case path == "system/samba-shares":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "shares": []any{}})
	case path == "system/sqm-mode":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "available": false, "mode": "off"})
	case path == "system/crontab":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entries": []any{}})
	case path == "system/port-forwards":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rules": []any{}})
	case path == "system/dns-rewrites":
		s.mu.RLock()
		entries := append([]DNSRewriteEntry(nil), s.profile.HostRewrites...)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"writable":     false,
			"max":          64,
			"protected":    []string{},
			"aaaaFiltered": false,
			"pending":      false,
			"mihomoSync":   true,
			"mihomoSynced": true,
			"entries":      entries,
		})
	case path == "tools/caddy/routes":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "routes": []any{}})
	case path == "tools/snapshots":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "snapshots": []any{}})
	case path == "tools/storage/samba":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sessions": []any{}})
	case path == "tools/storage/smart":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "available": false})
	case path == "tools/storage/wake":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "events": []any{}})
	default:
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusNotImplemented, map[string]any{"ok": false, "error": "Surge 网关版暂不支持此操作"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
