package main

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func classifySurgeGroupKind(typeDesc, groupName string) (kind string, label string) {
	lt := strings.ToLower(strings.TrimSpace(typeDesc))
	switch {
	case strings.Contains(lt, "smart"):
		return "smart", "Smart 智能"
	case strings.Contains(lt, "fallback") || strings.Contains(lt, "故障转移"):
		return "fallback", "Fallback 故障转移"
	case strings.Contains(lt, "load") || strings.Contains(lt, "负载"):
		return "load-balance", "负载均衡"
	case strings.Contains(lt, "url") || strings.Contains(lt, "自动测试"):
		return "url-test", "URL-Test 自动"
	case strings.Contains(lt, "subnet") || strings.Contains(lt, "子网"):
		return "subnet", "Subnet 子网"
	case strings.Contains(lt, "select") || strings.Contains(lt, "手动"):
		return "select", "手动选择"
	}
	ln := strings.ToLower(groupName)
	if strings.Contains(ln, "lb") || strings.Contains(ln, "load") {
		return "load-balance", "负载均衡"
	}
	if strings.Contains(ln, "smart") {
		return "smart", "Smart 智能"
	}
	return "select", "手动选择"
}

func (s *AgentState) resolveGroupLeafLocked(start string) ([]string, string) {
	path := []string{}
	seen := map[string]bool{}
	cur := start
	for depth := 0; depth < 6 && cur != ""; depth++ {
		if seen[cur] {
			break
		}
		seen[cur] = true
		path = append(path, cur)
		next, ok := s.selections[cur]
		if !ok || next == "" || next == cur {
			break
		}
		cur = next
	}
	leaf := start
	if len(path) > 0 {
		leaf = path[len(path)-1]
	}
	return path, leaf
}

func (s *AgentState) lookupNodeDelayLocked(name string) (availMs int, tcpMs int, errStr string, tested bool) {
	if det, ok := s.nodeDelayDetails[name]; ok {
		return det.AvailableMs, det.TCPMs, det.Error, true
	}
	if ms, ok := s.nodeDelays[name]; ok {
		return ms, 0, "", true
	}
	// If it's a group, resolve down to leaf
	_, leaf := s.resolveGroupLeafLocked(name)
	if leaf != "" && leaf != name {
		if det, ok := s.nodeDelayDetails[leaf]; ok {
			return det.AvailableMs, det.TCPMs, det.Error, true
		}
		if ms, ok := s.nodeDelays[leaf]; ok {
			return ms, 0, "", true
		}
	}
	return 0, 0, "", false
}

func (s *AgentState) BuildSurgePolicies() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	avoidGlobal := map[string]bool{}
	for _, a := range s.avoidedPolicies {
		avoidGlobal[a] = true
	}

	details := s.groupDetails
	if len(details) == 0 && len(s.groups) > 0 {
		names := make([]string, 0, len(s.groups))
		for n := range s.groups {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			details = append(details, SurgeGroupDetail{
				Name:     n,
				Type:     "",
				Selected: s.selections[n],
				Options:  s.groups[n],
			})
		}
	}

	kindOrder := map[string]int{
		"select":       0,
		"smart":        1,
		"fallback":     2,
		"url-test":     3,
		"load-balance": 4,
		"subnet":       5,
	}

	groupsOut := make([]map[string]any, 0, len(details))
	for _, gd := range details {
		kind, typeLabel := classifySurgeGroupKind(gd.Type, gd.Name)
		sel := gd.Selected
		if sel == "" {
			sel = s.selections[gd.Name]
		}
		if sel == "" && len(gd.Options) > 0 {
			sel = gd.Options[0].Name
		}
		chain, leaf := s.resolveGroupLeafLocked(sel)
		gAvail, gTCP, gErr, gTested := s.lookupNodeDelayLocked(leaf)

		groupAvoidSet := map[string]bool{}
		for _, a := range gd.Avoided {
			groupAvoidSet[a] = true
		}

		opts := make([]map[string]any, 0, len(gd.Options))
		availCount := 0
		for _, opt := range gd.Options {
			_, optLeaf := s.resolveGroupLeafLocked(opt.Name)
			availMs, tcpMs, errStr, tested := s.lookupNodeDelayLocked(opt.Name)
			if isDirectOrReject(opt.Name) || !tested || availMs > 0 {
				availCount++
			}
			isAvoided := groupAvoidSet[opt.Name] || avoidGlobal[opt.Name]
			opts = append(opts, map[string]any{
				"name":         opt.Name,
				"type":         opt.TypeDescription,
				"isGroup":      opt.IsGroup,
				"active":       opt.Name == sel,
				"resolvedLeaf": optLeaf,
				"latencyMs":    availMs,
				"tcpMs":        tcpMs,
				"tested":       tested,
				"error":        errStr,
				"avoided":      isAvoided,
			})
		}

		groupsOut = append(groupsOut, map[string]any{
			"name":           gd.Name,
			"kind":           kind,
			"typeLabel":      typeLabel,
			"selected":       sel,
			"chain":          chain,
			"resolvedLeaf":   leaf,
			"latencyMs":      gAvail,
			"tcpMs":          gTCP,
			"tested":         gTested,
			"error":          gErr,
			"avoided":        gd.Avoided,
			"availableCount": availCount,
			"totalCount":     len(opts),
			"options":        opts,
			"kindOrder":      kindOrder[kind],
		})
	}

	// Stable ergonomic ordering: primary select groups first, then Smart, Fallback, LB
	priorityNames := map[string]int{
		"Proxy": 0, "OpenAI": 1, "Antigravity": 2, "Streaming": 3, "Apple": 4, "Slack": 5, "Amy": 6, "k8s": 7,
		"smart": 10, "HK": 11, "JP": 12, "SG": 13, "TW": 14, "US": 15, "cf": 16,
	}
	sort.Slice(groupsOut, func(i, j int) bool {
		ki := groupsOut[i]["kindOrder"].(int)
		kj := groupsOut[j]["kindOrder"].(int)
		if ki != kj {
			return ki < kj
		}
		ni := groupsOut[i]["name"].(string)
		nj := groupsOut[j]["name"].(string)
		pi, okI := priorityNames[ni]
		pj, okJ := priorityNames[nj]
		if okI && okJ && pi != pj {
			return pi < pj
		}
		if okI != okJ {
			return okI
		}
		return ni < nj
	})

	// Build rule list merged with real Surge rule-usage hit counts
	seenRules := map[string]bool{}
	rulesOut := make([]map[string]any, 0, len(s.profile.Rules)+len(s.ruleUsage))
	totalHits := 0

	lookupRuleHits := func(ruleLine string) int {
		if c, ok := s.ruleUsage[ruleLine]; ok {
			return c
		}
		// Surge dump rule-usage omits the trailing policy & options, e.g. "DOMAIN-SUFFIX,google.com"
		parts := strings.Split(ruleLine, ",")
		if len(parts) >= 2 {
			key2 := strings.TrimSpace(parts[0]) + "," + strings.TrimSpace(parts[1])
			if c, ok := s.ruleUsage[key2]; ok {
				return c
			}
		}
		if len(parts) == 1 {
			if c, ok := s.ruleUsage[strings.TrimSpace(parts[0])]; ok {
				return c
			}
		}
		return 0
	}

	for idx, raw := range s.profile.Rules {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		rType := strings.TrimSpace(parts[0])
		pattern := ""
		policy := ""
		if len(parts) >= 3 {
			pattern = strings.TrimSpace(parts[1])
			policy = strings.TrimSpace(parts[2])
		} else if len(parts) == 2 {
			policy = strings.TrimSpace(parts[1])
		}
		hits := lookupRuleHits(line)
		totalHits += hits
		key2 := rType
		if pattern != "" {
			key2 = rType + "," + pattern
		}
		seenRules[key2] = true
		seenRules[line] = true
		rulesOut = append(rulesOut, map[string]any{
			"order":   idx + 1,
			"rule":    line,
			"type":    rType,
			"pattern": pattern,
			"policy":  policy,
			"hits":    hits,
		})
	}
	// Include any rule-usage entries from sub-profiles / modules not directly in top [Rule]
	for rKey, hits := range s.ruleUsage {
		if seenRules[rKey] || hits <= 0 {
			continue
		}
		parts := strings.SplitN(rKey, ",", 2)
		rType := strings.TrimSpace(parts[0])
		pattern := ""
		if len(parts) == 2 {
			pattern = strings.TrimSpace(parts[1])
		}
		totalHits += hits
		rulesOut = append(rulesOut, map[string]any{
			"order":   len(rulesOut) + 1,
			"rule":    rKey,
			"type":    rType,
			"pattern": pattern,
			"policy":  "",
			"hits":    hits,
		})
	}

	surgeVer := "Surge Mac"
	if s.metrics.Version != "" {
		surgeVer = "Surge " + s.metrics.Version
	}
	lastTestMs := int64(0)
	if !s.lastDelayTestAt.IsZero() {
		lastTestMs = s.lastDelayTestAt.UnixMilli()
	}

	avoidedOut := append([]string(nil), s.avoidedPolicies...)
	if avoidedOut == nil {
		avoidedOut = []string{}
	}

	return map[string]any{
		"ok":            true,
		"version":       surgeVer,
		"mode":          mapSurgeModeToMihomo(s.outboundMode),
		"lastTestAt":    lastTestMs,
		"avoided":       avoidedOut,
		"groups":        groupsOut,
		"rules":         rulesOut,
		"totalRuleHits": totalHits,
	}
}

func formatTakeoverMode(v any, isLocal bool) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		switch int(x) {
		case 40:
			return "VIF"
		case 41:
			return "Gateway VIF"
		case 20, 21:
			return "Proxy"
		}
	}
	if isLocal {
		return "VIF"
	}
	return "Gateway"
}

func extractProcessName(path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return ""
	}
	lp := strings.ToLower(p)
	switch {
	case strings.Contains(lp, "google chrome"):
		return "Chrome"
	case strings.Contains(lp, "slack.app"):
		return "Slack"
	case strings.Contains(lp, "visual studio code"):
		return "VS Code"
	case strings.Contains(lp, "cursor.app"):
		return "Cursor"
	case strings.Contains(lp, "safari.app"):
		return "Safari"
	case strings.Contains(lp, "wechat.app"):
		return "微信"
	case strings.Contains(lp, "wetype.app"):
		return "微信输入法"
	case strings.Contains(lp, "doubaoime.app"):
		return "豆包输入法"
	case strings.Contains(lp, "lark.app") || strings.Contains(lp, "feishu.app"):
		return "飞书"
	case strings.Contains(lp, "telegram.app"):
		return "Telegram"
	case strings.Contains(lp, "mail.app"):
		return "Mail"
	case strings.Contains(lp, "rex-net-tailscale"):
		return "Rex Tailscale"
	case strings.Contains(lp, "/.local/bin/agy") || strings.Contains(lp, "antigravity"):
		return "Antigravity"
	case strings.Contains(lp, "homelab-surge-agent"):
		return "HomeLab Agent"
	}
	// Try extracting *.app bundle name
	if idx := strings.Index(p, ".app/"); idx > 0 {
		appPath := p[:idx]
		if base := filepath.Base(appPath); base != "" {
			return base
		}
	}
	base := filepath.Base(p)
	if strings.HasPrefix(base, "agy.") {
		return "Antigravity"
	}
	return base
}

func (s *AgentState) buildPolicyChainLocked(orig, final string) []string {
	orig = strings.TrimSpace(orig)
	final = strings.TrimSpace(final)
	if orig == "" && final == "" {
		return []string{}
	}
	if orig == "" || orig == final {
		return []string{final}
	}
	chain := []string{orig}
	seen := map[string]bool{orig: true}
	cur := orig
	for depth := 0; depth < 5; depth++ {
		next, ok := s.selections[cur]
		if !ok || next == "" || seen[next] || next == final {
			break
		}
		// Only walk intermediate policy groups; never inject another leaf node from a Smart/LB group.
		if _, isGroup := s.groups[next]; !isGroup {
			break
		}
		seen[next] = true
		chain = append(chain, next)
		cur = next
	}
	if final != "" && chain[len(chain)-1] != final {
		chain = append(chain, final)
	}
	return chain
}

func (s *AgentState) BuildSurgeRequests(scope string) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if scope != "recent" {
		scope = "active"
	}

	// Build client IP -> display name map
	nameByIP := map[string]string{}
	for _, d := range s.devices {
		ip := bestDeviceIP(d)
		if ip == "" {
			continue
		}
		name := strings.TrimSpace(d.Name)
		if name == "" {
			name = strings.TrimSpace(d.DHCPHostname)
		}
		if name != "" {
			nameByIP[ip] = name
		}
	}
	hostName := strings.TrimSpace(s.deviceName)
	if hostName == "" {
		hostName = s.host.Hostname
	}
	if s.host.LanIP != "" && hostName != "" {
		nameByIP[s.host.LanIP] = hostName
	}

	failedCnt := 0
	rejectedCnt := 0
	for _, r := range s.recentReqs {
		if r.Failed {
			failedCnt++
		}
		if r.Rejected || strings.Contains(strings.ToUpper(r.PolicyName), "REJECT") || strings.Contains(strings.ToUpper(r.PolicyName), "BLOCK") {
			rejectedCnt++
		}
	}

	srcList := s.activeReqs
	if scope == "recent" {
		srcList = s.recentReqs
	}
	reqs := append([]SurgeRequest(nil), srcList...)

	if scope == "active" {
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
	} else {
		sort.Slice(reqs, func(i, j int) bool {
			return reqs[i].StartDate > reqs[j].StartDate
		})
	}

	items := make([]map[string]any, 0, len(reqs))
	for _, r := range reqs {
		host, port := parseReqHostPort(r)
		egress := strings.TrimSpace(r.PolicyName)
		orig := strings.TrimSpace(r.OriginalPolicyName)
		if egress == "" {
			egress = orig
		}
		action := "proxy"
		upperEgress := strings.ToUpper(egress)
		if r.Rejected || upperEgress == "REJECT" || upperEgress == "REJECT-TINYGIF" || strings.Contains(upperEgress, "BLOCK") {
			action = "reject"
		} else if isDirectOrReject(egress) {
			action = "direct"
		}

		status := "active"
		if action == "reject" || r.Rejected {
			status = "rejected"
		} else if r.Failed {
			status = "failed"
		} else if r.Completed {
			status = "completed"
		}

		srcIP := s.normalizeRequestSrcIPLocked(r)
		clientName := nameByIP[srcIP]
		if clientName == "" {
			clientName = strings.TrimSpace(r.DeviceName)
		}
		if clientName == "" {
			clientName = srcIP
		}

		tStr := ""
		startTs := int64(0)
		if r.StartDate > 0 {
			startTs = int64(r.StartDate)
			tStr = time.Unix(startTs, 0).Format("15:04:05")
		}
		durMs := int64(0)
		if r.CompletedDate > r.StartDate && r.StartDate > 0 {
			durMs = int64((r.CompletedDate - r.StartDate) * 1000)
		} else if r.SetupCompletedDate > r.StartDate && r.StartDate > 0 {
			durMs = int64((r.SetupCompletedDate - r.StartDate) * 1000)
		}

		timings := make([]map[string]any, 0, len(r.TimingRecords))
		for _, tr := range r.TimingRecords {
			timings = append(timings, map[string]any{
				"name": tr.Name,
				"ms":   roundTo(tr.DurationIn, 1),
			})
		}

		notes := r.Notes
		if notes == nil {
			notes = []string{}
		}

		method := strings.TrimSpace(r.Method)
		if method == "" {
			method = "TCP"
		}

		downRateMbps := roundTo((r.InCurrentSpeed*8)/1e6, 4)
		upRateMbps := roundTo((r.OutCurrentSpeed*8)/1e6, 4)
		rateMbps := roundTo(((r.InCurrentSpeed+r.OutCurrentSpeed)*8)/1e6, 4)

		items = append(items, map[string]any{
			"id":              strconv.FormatInt(r.ID, 10),
			"time":            tStr,
			"startTs":         startTs,
			"durationMs":      durMs,
			"clientIp":        srcIP,
			"clientName":      clientName,
			"processName":     extractProcessName(r.ProcessPath),
			"processPath":     r.ProcessPath,
			"host":            host,
			"port":            port,
			"url":             r.URL,
			"method":          method,
			"rule":            strings.TrimSpace(r.Rule),
			"originalPolicy":  orig,
			"policy":          egress,
			"policyChain":     s.buildPolicyChainLocked(orig, egress),
			"action":          action,
			"status":          status,
			"statusText":      r.Status,
			"completed":       r.Completed,
			"failed":          r.Failed,
			"rejected":        r.Rejected,
			"downRateMbps":    downRateMbps,
			"upRateMbps":      upRateMbps,
			"rateMbps":        rateMbps,
			"maxDownRateMbps": roundTo((r.InMaxSpeed*8)/1e6, 3),
			"maxUpRateMbps":   roundTo((r.OutMaxSpeed*8)/1e6, 3),
			"downBytes":       int64(r.InBytes),
			"upBytes":         int64(r.OutBytes),
			"totalBytes":      int64(r.InBytes + r.OutBytes),
			"remoteAddress":   r.RemoteAddress,
			"takeoverMode":    formatTakeoverMode(r.TakeoverMode, r.Local),
			"timingRecords":   timings,
			"notes":           notes,
		})
	}

	return map[string]any{
		"ok":            true,
		"scope":         scope,
		"ts":            time.Now().UnixMilli(),
		"activeCount":   len(s.activeReqs),
		"recentCount":   len(s.recentReqs),
		"failedCount":   failedCnt,
		"rejectedCount": rejectedCnt,
		"items":         items,
	}
}
