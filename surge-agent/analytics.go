package main

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func inferCountryFromPolicy(policy, host string) string {
	p := strings.ToUpper(policy)
	switch {
	case isDirectOrReject(policy):
		return "CN"
	case strings.Contains(policy, "🇭🇰") || strings.Contains(policy, "香港") || strings.Contains(p, "HK"):
		return "HK"
	case strings.Contains(policy, "🇯🇵") || strings.Contains(policy, "日本") || strings.Contains(policy, "东京") || strings.Contains(policy, "大阪") || strings.Contains(p, "JP"):
		return "JP"
	case strings.Contains(policy, "🇸🇬") || strings.Contains(policy, "新加坡") || strings.Contains(p, "SG"):
		return "SG"
	case strings.Contains(policy, "🇹🇼") || strings.Contains(policy, "🇨🇳 台湾") || strings.Contains(policy, "台湾") || strings.Contains(p, "TW"):
		return "TW"
	case strings.Contains(policy, "🇺🇸") || strings.Contains(policy, "美国") || strings.Contains(p, "US"):
		return "US"
	case strings.Contains(policy, "🇩🇪") || strings.Contains(policy, "德国") || strings.Contains(p, "DE"):
		return "DE"
	case strings.Contains(policy, "🇬🇧") || strings.Contains(policy, "英国") || strings.Contains(p, "UK") || strings.Contains(p, "GB"):
		return "GB"
	case strings.Contains(policy, "🇰🇷") || strings.Contains(policy, "韩国") || strings.Contains(p, "KR"):
		return "KR"
	case strings.Contains(policy, "🇳🇱") || strings.Contains(policy, "荷兰") || strings.Contains(p, "NL"):
		return "NL"
	case strings.Contains(policy, "🇫🇷") || strings.Contains(policy, "法国") || strings.Contains(p, "FR"):
		return "FR"
	case strings.Contains(policy, "🇦🇺") || strings.Contains(policy, "澳洲") || strings.Contains(p, "AU"):
		return "AU"
	case strings.Contains(policy, "🇨🇦") || strings.Contains(policy, "加拿大") || strings.Contains(p, "CA"):
		return "CA"
	case strings.HasSuffix(strings.ToLower(host), ".cn"):
		return "CN"
	default:
		return "US"
	}
}

func buildActiveAppsSummary(reqs []SurgeRequest, ts int64) map[string]any {
	counts := map[string]int{}
	bytesMap := map[string]float64{}
	for _, r := range reqs {
		host, port := parseReqHostPort(r)
		cat := classifyRequest(r, host, port)
		counts[cat]++
		bytesMap[cat] += r.InBytes + r.OutBytes
	}
	apps := make([]map[string]any, 0, len(counts))
	for id, cnt := range counts {
		if cnt <= 0 || id == "other" {
			continue
		}
		def, ok := appDefByID[id]
		if !ok {
			continue
		}
		apps = append(apps, map[string]any{
			"id":    def.ID,
			"label": def.Label,
			"color": def.Color,
			"conns": cnt,
			"bytes": int64(bytesMap[id]),
		})
	}
	sort.Slice(apps, func(i, j int) bool {
		bi := apps[i]["bytes"].(int64)
		bj := apps[j]["bytes"].(int64)
		if bi != bj {
			return bi > bj
		}
		return apps[i]["conns"].(int) > apps[j]["conns"].(int)
	})
	return map[string]any{"ts": ts, "apps": apps}
}

func (s *AgentState) BuildAnalyticsTraffic(q url.Values) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	win := q.Get("window")
	if win == "" {
		win = "1h"
	}
	clientFilter := strings.TrimSpace(q.Get("client"))
	macFilter := strings.ToUpper(strings.TrimSpace(q.Get("mac")))

	// Map IP -> device info
	devByIP := map[string]SurgeDevice{}
	for _, d := range s.devices {
		ip := bestDeviceIP(d)
		if ip != "" {
			devByIP[ip] = d
		}
		if macFilter != "" && strings.EqualFold(d.PhysicalAddress, macFilter) && clientFilter == "" {
			clientFilter = ip
		}
	}
	hostMAC := normalizeMAC(s.host.LanMAC)
	if macFilter != "" && hostMAC != "" && strings.EqualFold(hostMAC, macFilter) && clientFilter == "" {
		clientFilter = s.host.LanIP
	}

	// Merge active + recent requests (deduplicate by ID)
	seenReq := map[int64]bool{}
	var allReqs []SurgeRequest
	for _, list := range [][]SurgeRequest{s.activeReqs, s.recentReqs} {
		for _, r := range list {
			if seenReq[r.ID] {
				continue
			}
			seenReq[r.ID] = true
			if clientFilter != "" && s.normalizeRequestSrcIPLocked(r) != clientFilter {
				continue
			}
			allReqs = append(allReqs, r)
		}
	}

	// Country stats & rates
	type cStat struct {
		direct, proxy, down, up float64
		conns                   int
		downBps, upBps          float64
		activeConns             int
	}
	countries := map[string]*cStat{}
	getCountry := func(cc string) *cStat {
		c, ok := countries[cc]
		if !ok {
			c = &cStat{}
			countries[cc] = c
		}
		return c
	}

	// Seed from Surge connectors for total bytes by country
	if clientFilter == "" {
		for name, conn := range s.traffic.Connector {
			cc := inferCountryFromPolicy(name, "")
			c := getCountry(cc)
			tot := conn.In + conn.Out
			if isDirectOrReject(name) {
				c.direct += tot
			} else {
				c.proxy += tot
			}
			c.down += conn.In
			c.up += conn.Out
			c.downBps += conn.InCurrentSpeed
			c.upBps += conn.OutCurrentSpeed
		}
	}

	type rankAgg struct {
		key     string
		label   string
		mac     string
		down    float64
		up      float64
		conns   int
		egress  string
		rule    string
		country string
		isProxy bool
		extra   string
		proxyB  float64
	}
	domMap := map[string]*rankAgg{}
	ruleMap := map[string]*rankAgg{}
	catBytes := map[string]*rankAgg{}
	catProxy := map[string]float64{}
	catDirect := map[string]float64{}
	var tcpConns, udpConns int

	for _, r := range allReqs {
		host, port := parseReqHostPort(r)
		egress := r.PolicyName
		if egress == "" {
			egress = r.OriginalPolicyName
		}
		isP := !isDirectOrReject(egress)
		cc := inferCountryFromPolicy(egress, host)
		cs := getCountry(cc)
		cs.conns++
		if !r.Completed {
			cs.activeConns++
			cs.downBps += r.InCurrentSpeed
			cs.upBps += r.OutCurrentSpeed
		}
		if clientFilter != "" {
			if isP {
				cs.proxy += r.InBytes + r.OutBytes
			} else {
				cs.direct += r.InBytes + r.OutBytes
			}
			cs.down += r.InBytes
			cs.up += r.OutBytes
		}

		if strings.EqualFold(r.Method, "UDP") {
			udpConns++
		} else {
			tcpConns++
		}

		if host != "" {
			da, ok := domMap[host]
			if !ok {
				rl, _ := splitRule(r.Rule)
				da = &rankAgg{key: host, egress: egress, rule: rl, country: cc, isProxy: isP}
				domMap[host] = da
			}
			da.down += r.InBytes
			da.up += r.OutBytes
			da.conns++
		}

		rKey := strings.TrimSpace(r.Rule)
		if rKey == "" {
			rKey = "FINAL"
		}
		ra, ok := ruleMap[rKey]
		if !ok {
			ra = &rankAgg{key: rKey, egress: egress, isProxy: isP}
			ruleMap[rKey] = ra
		}
		ra.down += r.InBytes
		ra.up += r.OutBytes
		ra.conns++

		catID := classifyRequest(r, host, port)
		ca, ok := catBytes[catID]
		if !ok {
			ca = &rankAgg{key: catID}
			catBytes[catID] = ca
		}
		ca.down += r.InBytes
		ca.up += r.OutBytes
		ca.conns++
		if isP {
			catProxy[catID] += r.InBytes + r.OutBytes
		} else {
			catDirect[catID] += r.InBytes + r.OutBytes
		}
	}

	// Top clients from Surge /v1/devices + Mac mini gateway host itself
	topClients := make([]map[string]any, 0, len(s.devices)+1)
	seenHostInTop := false
	for _, d := range s.devices {
		ip := bestDeviceIP(d)
		if ip == "" || (clientFilter != "" && ip != clientFilter) {
			continue
		}
		if hostMAC != "" && strings.EqualFold(d.PhysicalAddress, hostMAC) {
			seenHostInTop = true
		}
		tot := d.InBytes + d.OutBytes
		if tot <= 0 && d.ActiveConnections == 0 {
			continue
		}
		name := d.Name
		if name == "" {
			name = d.DHCPHostname
		}
		if name == "" {
			name = ip
		}
		topClients = append(topClients, map[string]any{
			"key":        ip,
			"label":      name,
			"mac":        strings.ToUpper(d.PhysicalAddress),
			"down":       int64(d.InBytes),
			"up":         int64(d.OutBytes),
			"total":      int64(tot),
			"conns":      max(d.TotalConnections, d.ActiveConnections),
			"isProxy":    d.DHCPGatewayEnabled,
			"proxyBytes": int64(0),
		})
	}
	if !seenHostInTop && hostMAC != "" && s.host.LanIP != "" && (clientFilter == "" || clientFilter == s.host.LanIP) {
		ld := s.localHostDeviceLocked()
		tot := ld.InBytes + ld.OutBytes
		if tot > 0 || ld.ActiveConnections > 0 {
			topClients = append(topClients, map[string]any{
				"key":        ld.DisplayIPAddress,
				"label":      ld.Name,
				"mac":        hostMAC,
				"down":       int64(ld.InBytes),
				"up":         int64(ld.OutBytes),
				"total":      int64(tot),
				"conns":      max(ld.TotalConnections, ld.ActiveConnections),
				"isProxy":    true,
				"proxyBytes": int64(0),
			})
		}
	}
	sort.Slice(topClients, func(i, j int) bool {
		return topClients[i]["total"].(int64) > topClients[j]["total"].(int64)
	})
	if len(topClients) > 25 {
		topClients = topClients[:25]
	}

	// Top proxies from Surge /v1/traffic connectors
	topProxies := make([]map[string]any, 0, len(s.traffic.Connector))
	for name, c := range s.traffic.Connector {
		if isDirectOrReject(name) {
			continue
		}
		tot := c.In + c.Out
		if tot <= 0 {
			continue
		}
		topProxies = append(topProxies, map[string]any{
			"key":     name,
			"down":    int64(c.In),
			"up":      int64(c.Out),
			"total":   int64(tot),
			"conns":   1,
			"isProxy": true,
			"extra":   inferCountryFromPolicy(name, ""),
		})
	}
	sort.Slice(topProxies, func(i, j int) bool {
		return topProxies[i]["total"].(int64) > topProxies[j]["total"].(int64)
	})
	if len(topProxies) > 20 {
		topProxies = topProxies[:20]
	}

	// Convert domains & rules
	toRows := func(m map[string]*rankAgg, limit int) []map[string]any {
		arr := make([]*rankAgg, 0, len(m))
		for _, v := range m {
			arr = append(arr, v)
		}
		sort.Slice(arr, func(i, j int) bool { return (arr[i].down + arr[i].up) > (arr[j].down + arr[j].up) })
		if len(arr) > limit {
			arr = arr[:limit]
		}
		res := make([]map[string]any, 0, len(arr))
		for _, a := range arr {
			res = append(res, map[string]any{
				"key":     a.key,
				"down":    int64(a.down),
				"up":      int64(a.up),
				"total":   int64(a.down + a.up),
				"conns":   a.conns,
				"egress":  a.egress,
				"rule":    a.rule,
				"country": a.country,
				"isProxy": a.isProxy,
			})
		}
		return res
	}
	topDomains := toRows(domMap, 50)
	topRules := toRows(ruleMap, 30)

	// Build timeline from liveSamples (bucketed)
	liveTail := s.liveSamples
	if len(liveTail) > 90 {
		liveTail = liveTail[len(liveTail)-90:]
	}
	timeline := buildTimelineFromSamples(s.liveSamples)

	var totalDown, totalUp, proxyDown, proxyUp float64
	if en0, ok := s.traffic.Interface["en0"]; ok && clientFilter == "" {
		totalDown = en0.In
		totalUp = en0.Out
	}
	for name, c := range s.traffic.Connector {
		if !isDirectOrReject(name) && clientFilter == "" {
			proxyDown += c.In
			proxyUp += c.Out
		}
	}
	if clientFilter != "" {
		for _, r := range allReqs {
			totalDown += r.InBytes
			totalUp += r.OutBytes
			if !isDirectOrReject(r.PolicyName) {
				proxyDown += r.InBytes
				proxyUp += r.OutBytes
			}
		}
	}
	if proxyDown > totalDown {
		totalDown = proxyDown
	}
	if proxyUp > totalUp {
		totalUp = proxyUp
	}

	var curProxyDownBps, curProxyUpBps, curDirectDownBps, curDirectUpBps float64
	if len(s.liveSamples) > 0 {
		last := s.liveSamples[len(s.liveSamples)-1]
		curProxyDownBps = last.ProxyDownBps
		curProxyUpBps = last.ProxyUpBps
		curDirectDownBps = last.DirectDownBps
		curDirectUpBps = last.DirectUpBps
	}

	countryOut := map[string]any{}
	countryRatesOut := map[string]any{}
	for cc, c := range countries {
		countryOut[cc] = map[string]any{
			"direct": int64(c.direct),
			"proxy":  int64(c.proxy),
			"down":   int64(c.down),
			"up":     int64(c.up),
			"conns":  c.conns,
		}
		countryRatesOut[cc] = map[string]any{
			"downBps":     c.downBps,
			"upBps":       c.upBps,
			"activeConns": c.activeConns,
		}
	}

	var appCatsOut []map[string]any
	if clientFilter == "" && s.appTracker != nil {
		winHours := 24
		switch win {
		case "15m", "1h":
			winHours = 1
		case "6h":
			winHours = 6
		case "7d":
			winHours = 24 * 7
		case "30d", "90d":
			winHours = 24 * 7
		}
		appCatsOut = s.appTracker.Aggregate(winHours)
	}
	if len(appCatsOut) == 0 {
		appCatsOut = make([]map[string]any, 0, len(catBytes))
		for id, ca := range catBytes {
			total := int64(ca.down + ca.up)
			if total <= 0 {
				continue
			}
			def, ok := appDefByID[id]
			if !ok {
				def = AppDef{ID: id, Label: id, Color: "#94A3B8"}
			}
			appCatsOut = append(appCatsOut, map[string]any{
				"id":          def.ID,
				"label":       def.Label,
				"color":       def.Color,
				"key":         def.ID,
				"down":        int64(ca.down),
				"up":          int64(ca.up),
				"total":       total,
				"conns":       ca.conns,
				"proxyBytes":  int64(catProxy[id]),
				"directBytes": int64(catDirect[id]),
				"topDomains":  []any{},
				"topClients":  []any{},
			})
		}
		sort.Slice(appCatsOut, func(i, j int) bool {
			return appCatsOut[i]["total"].(int64) > appCatsOut[j]["total"].(int64)
		})
	}

	onlineClients := 0
	if hostMAC != "" {
		onlineClients = 1
	}
	nowSec := time.Now().Unix()
	for _, d := range s.devices {
		if isDeviceOnline(d, nowSec) {
			onlineClients++
		}
	}

	return map[string]any{
		"ok":                  true,
		"window":              win,
		"clientFilter":        clientFilter,
		"macFilter":           macFilter,
		"matchedIps":          []string{},
		"proxyFilter":         "",
		"bucketCount":         len(timeline),
		"countries":           countryOut,
		"countryRates":        countryRatesOut,
		"countryRatesAt":      time.Now().UnixMilli(),
		"summary": map[string]any{
			"totalDown":      int64(totalDown),
			"totalUp":        int64(totalUp),
			"proxyDown":      int64(proxyDown),
			"proxyUp":        int64(proxyUp),
			"directDown":     int64(totalDown - proxyDown),
			"directUp":       int64(totalUp - proxyUp),
			"totalConns":     len(allReqs),
			"tcpConns":       tcpConns,
			"udpConns":       udpConns,
			"activeConns":    len(s.activeReqs),
			"uniqueDomains":  len(domMap),
			"uniqueClients":  onlineClients,
			"uniqueProxies":  len(topProxies),
			"uniqueRules":    len(ruleMap),
			"proxyDownBps":   curProxyDownBps,
			"proxyUpBps":     curProxyUpBps,
			"directDownBps":  curDirectDownBps,
			"directUpBps":    curDirectUpBps,
		},
		"timeline":            timeline,
		"liveRates":           liveTail,
		"topDomains":          topDomains,
		"topClients":          topClients,
		"topProxies":          topProxies,
		"topRules":            topRules,
		"topDstIps":           []any{},
		"topDomainsLimit":     50,
		"topDomainsTruncated": false,
		"appInsights": map[string]any{
			"categories": appCatsOut,
			"timeline":   []any{},
		},
	}
}

func buildTimelineFromSamples(samples []LiveRateSample) []map[string]any {
	if len(samples) == 0 {
		return []map[string]any{}
	}
	// Group into 1-minute buckets
	type bkt struct {
		ts        int64
		pDn, pUp  float64
		dDn, dUp  float64
		conns     int
		cnt       int
	}
	m := map[int64]*bkt{}
	for _, sm := range samples {
		k := (sm.Ts / 1000) / 60 * 60
		b, ok := m[k]
		if !ok {
			b = &bkt{ts: k}
			m[k] = b
		}
		// Each sample represents ~2 seconds
		b.pDn += sm.ProxyDownBps * 2
		b.pUp += sm.ProxyUpBps * 2
		b.dDn += sm.DirectDownBps * 2
		b.dUp += sm.DirectUpBps * 2
		if sm.ActiveConns > b.conns {
			b.conns = sm.ActiveConns
		}
		b.cnt++
	}
	keys := make([]int64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		b := m[k]
		out = append(out, map[string]any{
			"label":      time.Unix(k, 0).Format("15:04"),
			"ts":         k,
			"proxyDown":  int64(b.pDn),
			"proxyUp":    int64(b.pUp),
			"directDown": int64(b.dDn),
			"directUp":   int64(b.dUp),
			"conns":      b.conns,
		})
	}
	return out
}

func (s *AgentState) BuildClientThroughput(q url.Values) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	mac := strings.ToUpper(strings.TrimSpace(q.Get("mac")))
	ip := strings.TrimSpace(q.Get("ip"))
	win := q.Get("window")
	if win == "" {
		win = "1h"
	}

	var dev *SurgeDevice
	for i := range s.devices {
		d := &s.devices[i]
		if (mac != "" && strings.EqualFold(d.PhysicalAddress, mac)) || (ip != "" && bestDeviceIP(*d) == ip) {
			dev = d
			mac = strings.ToUpper(d.PhysicalAddress)
			ip = bestDeviceIP(*d)
			break
		}
	}
	if dev == nil {
		hostMAC := normalizeMAC(s.host.LanMAC)
		if (mac != "" && hostMAC != "" && strings.EqualFold(mac, hostMAC)) || (ip != "" && ip == s.host.LanIP) {
			ld := s.localHostDeviceLocked()
			dev = &ld
			mac = hostMAC
			ip = s.host.LanIP
		}
	}

	histRx := s.clientHistRx[mac]
	histTx := s.clientHistTx[mac]
	now := time.Now().Unix()
	points := make([]map[string]any, 0, len(histRx))
	var peakDn, peakUp float64
	for i := range histRx {
		dn := histRx[i]
		up := 0.0
		if i < len(histTx) {
			up = histTx[i]
		}
		if dn > peakDn {
			peakDn = dn
		}
		if up > peakUp {
			peakUp = up
		}
		ts := now - int64(len(histRx)-1-i)*2
		points = append(points, map[string]any{
			"ts":           ts,
			"label":        time.Unix(ts, 0).Format("15:04:05"),
			"downBytes":    int64(dn * 1e6 / 8 * 2),
			"upBytes":      int64(up * 1e6 / 8 * 2),
			"downMbps":     dn,
			"upMbps":       up,
			"peakDownMbps": dn,
			"peakUpMbps":   up,
			"proxyBytes":   0,
			"directBytes":  0,
			"conns":        0,
		})
	}
	var totDn, totUp int64
	if dev != nil {
		totDn = int64(dev.InBytes)
		totUp = int64(dev.OutBytes)
	}
	return map[string]any{
		"ok":             true,
		"window":         win,
		"stepSec":        2,
		"retentionDays":  1,
		"mac":            mac,
		"ip":             ip,
		"points":         points,
		"totalDownBytes": totDn,
		"totalUpBytes":   totUp,
		"peakDownMbps":   peakDn,
		"peakUpMbps":     peakUp,
	}
}

func (s *AgentState) BuildClientAudit(q url.Values) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	mac := strings.ToUpper(strings.TrimSpace(q.Get("mac")))
	ip := strings.TrimSpace(q.Get("ip"))
	domainQuery := strings.TrimSpace(q.Get("q"))
	win := q.Get("window")
	if win == "" {
		win = "24h"
	}

	var dev *SurgeDevice
	for i := range s.devices {
		d := &s.devices[i]
		if (mac != "" && strings.EqualFold(d.PhysicalAddress, mac)) || (ip != "" && bestDeviceIP(*d) == ip) {
			dev = d
			mac = strings.ToUpper(d.PhysicalAddress)
			ip = bestDeviceIP(*d)
			break
		}
	}
	if dev == nil {
		hostMAC := normalizeMAC(s.host.LanMAC)
		if (mac != "" && hostMAC != "" && strings.EqualFold(mac, hostMAC)) || (ip != "" && ip == s.host.LanIP) {
			ld := s.localHostDeviceLocked()
			dev = &ld
			mac = hostMAC
			ip = s.host.LanIP
		}
	}

	now := time.Now()
	nowSec := now.Unix()
	var winDur time.Duration
	switch win {
	case "1h":
		winDur = time.Hour
	case "6h":
		winDur = 6 * time.Hour
	case "7d":
		winDur = 7 * 24 * time.Hour
	case "30d":
		winDur = 30 * 24 * time.Hour
	case "90d":
		winDur = 90 * 24 * time.Hour
	default:
		winDur = 24 * time.Hour
	}
	cutoffSec := now.Add(-winDur).Unix()

	stepSec := int64(3600)
	granularity := "hour"
	if win == "1h" {
		stepSec = 600
		granularity = "minute"
	}

	type dAgg struct {
		h, e  string
		d, u  float64
		c     int
		proxy bool
	}
	type slotAgg struct {
		ts          int64
		downBytes   float64
		upBytes     float64
		proxyBytes  float64
		directBytes float64
		conns       int
		doms        map[string]*dAgg
	}

	seenReq := map[int64]bool{}
	slots := map[int64]*slotAgg{}

	todayStr := now.Format("2006-01-02")
	timeline := make([]map[string]any, 0)

	// Prefer persistent daily-sharded archive for >=6h (and as fallback for 1h when live Surge buffer rolled over).
	useArchive := win != "1h" && s.clientDomains != nil
	if useArchive {
		archived := s.clientDomains.Query([]string{mac, ip}, cutoffSec, domainQuery)
		for _, sl := range archived {
			doms := make([]map[string]any, 0, len(sl.Domains))
			for _, a := range sl.Domains {
				doms = append(doms, map[string]any{
					"h": a.H,
					"d": a.D,
					"u": a.U,
					"c": a.C,
					"e": a.E,
					"p": a.P,
				})
			}
			tm := time.Unix(sl.Ts, 0)
			label := tm.Format("15:04")
			if tm.Format("2006-01-02") != todayStr {
				label = tm.Format("01-02 15:04")
			}
			timeline = append(timeline, map[string]any{
				"ts":          sl.Ts,
				"label":       label,
				"granularity": "hour",
				"downBytes":   sl.DownBytes,
				"upBytes":     sl.UpBytes,
				"proxyBytes":  sl.ProxyBytes,
				"directBytes": sl.DirectBytes,
				"conns":       sl.Conns,
				"domains":     doms,
			})
		}
	}

	if len(timeline) == 0 {
		qLower := strings.ToLower(domainQuery)
		for _, list := range [][]SurgeRequest{s.activeReqs, s.recentReqs} {
			for _, r := range list {
				if seenReq[r.ID] {
					continue
				}
				seenReq[r.ID] = true
				if ip == "" || s.normalizeRequestSrcIPLocked(r) != ip {
					continue
				}
				reqSec := int64(r.StartDate)
				if reqSec <= 0 {
					reqSec = nowSec
				}
				if r.Completed && reqSec < cutoffSec {
					continue
				}
				if !r.Completed && reqSec < cutoffSec {
					reqSec = nowSec
				}
				host, _ := parseReqHostPort(r)
				if host == "" {
					continue
				}
				if qLower != "" && !strings.Contains(strings.ToLower(host), qLower) {
					continue
				}
				bucketTs := (reqSec / stepSec) * stepSec
				sl, ok := slots[bucketTs]
				if !ok {
					sl = &slotAgg{ts: bucketTs, doms: map[string]*dAgg{}}
					slots[bucketTs] = sl
				}
				eg := r.PolicyName
				if eg == "" {
					eg = r.OriginalPolicyName
				}
				isProxy := !isDirectOrReject(eg)
				sl.downBytes += r.InBytes
				sl.upBytes += r.OutBytes
				if isProxy {
					sl.proxyBytes += r.InBytes + r.OutBytes
				} else {
					sl.directBytes += r.InBytes + r.OutBytes
				}
				sl.conns++

				a, ok := sl.doms[host]
				if !ok {
					a = &dAgg{h: host, e: eg, proxy: isProxy}
					sl.doms[host] = a
				}
				a.d += r.InBytes
				a.u += r.OutBytes
				a.c++
			}
		}

		slotKeys := make([]int64, 0, len(slots))
		for k := range slots {
			slotKeys = append(slotKeys, k)
		}
		sort.Slice(slotKeys, func(i, j int) bool { return slotKeys[i] > slotKeys[j] })

		for _, k := range slotKeys {
			sl := slots[k]
			doms := make([]map[string]any, 0, len(sl.doms))
			for _, a := range sl.doms {
				doms = append(doms, map[string]any{
					"h": a.h,
					"d": int64(a.d),
					"u": int64(a.u),
					"c": a.c,
					"e": a.e,
					"p": a.proxy,
				})
			}
			sort.Slice(doms, func(i, j int) bool {
				ti := doms[i]["d"].(int64) + doms[i]["u"].(int64)
				tj := doms[j]["d"].(int64) + doms[j]["u"].(int64)
				if ti != tj {
					return ti > tj
				}
				return doms[i]["c"].(int) > doms[j]["c"].(int)
			})
			if len(doms) > 30 {
				doms = doms[:30]
			}
			tm := time.Unix(sl.ts, 0)
			label := tm.Format("15:04")
			if tm.Format("2006-01-02") != todayStr {
				label = tm.Format("01-02 15:04")
			}
			timeline = append(timeline, map[string]any{
				"ts":          sl.ts,
				"label":       label,
				"granularity": granularity,
				"downBytes":   int64(sl.downBytes),
				"upBytes":     int64(sl.upBytes),
				"proxyBytes":  int64(sl.proxyBytes),
				"directBytes": int64(sl.directBytes),
				"conns":       sl.conns,
				"domains":     doms,
			})
		}
	}

	// If 1h live buffer had nothing (device offline/idle), also fall back to archive for 1h.
	if len(timeline) == 0 && win == "1h" && s.clientDomains != nil {
		for _, sl := range s.clientDomains.Query([]string{mac, ip}, cutoffSec, domainQuery) {
			doms := make([]map[string]any, 0, len(sl.Domains))
			for _, a := range sl.Domains {
				doms = append(doms, map[string]any{
					"h": a.H,
					"d": a.D,
					"u": a.U,
					"c": a.C,
					"e": a.E,
					"p": a.P,
				})
			}
			tm := time.Unix(sl.Ts, 0)
			label := tm.Format("15:04")
			if tm.Format("2006-01-02") != todayStr {
				label = tm.Format("01-02 15:04")
			}
			timeline = append(timeline, map[string]any{
				"ts":          sl.Ts,
				"label":       label,
				"granularity": "hour",
				"downBytes":   sl.DownBytes,
				"upBytes":     sl.UpBytes,
				"proxyBytes":  sl.ProxyBytes,
				"directBytes": sl.DirectBytes,
				"conns":       sl.Conns,
				"domains":     doms,
			})
		}
	}

	evts := make([]ClientEventRecord, 0)
	for i := len(s.clientEvents) - 1; i >= 0; i-- {
		e := s.clientEvents[i]
		if mac == "" || e.MAC == mac {
			evts = append(evts, e)
		}
	}

	firstSeen := s.startedAt.Unix()
	lastSeen := nowSec
	onlineSince := lastSeen
	if tr, ok := s.tracks[mac]; ok && tr != nil {
		if tr.FirstSeen > 0 {
			firstSeen = tr.FirstSeen
		}
		if tr.LastSeen > 0 {
			lastSeen = tr.LastSeen
		}
		if tr.OnlineSince > 0 {
			onlineSince = tr.OnlineSince
		}
	} else if dev != nil && dev.DHCPLastSeenTS > 0 {
		lastSeen = dev.DHCPLastSeenTS
		onlineSince = dev.DHCPLastSeenTS
	}

	return map[string]any{
		"ok":            true,
		"window":        win,
		"mac":           mac,
		"ip":            ip,
		"retentionDays": clientDomainRetentionDays,
		"meta": map[string]any{
			"firstSeen":   firstSeen,
			"lastSeen":    lastSeen,
			"onlineSince": onlineSince,
		},
		"events":   evts,
		"timeline": timeline,
		"storage":  map[string]any{},
	}
}

func (s *AgentState) BuildTimeline(q url.Values) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	mac := strings.ToUpper(strings.TrimSpace(q.Get("mac")))
	sinceMs, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	untilMs, _ := strconv.ParseInt(q.Get("until"), 10, 64)
	inRange := func(tsMs int64) bool {
		if sinceMs > 0 && tsMs < sinceMs {
			return false
		}
		if untilMs > 0 && tsMs > untilMs {
			return false
		}
		return true
	}

	entries := make([]map[string]any, 0, len(s.audits)+len(s.clientEvents))
	for _, e := range s.clientEvents {
		if mac != "" && e.MAC != mac {
			continue
		}
		tsMs := e.Ts * 1000
		if !inRange(tsMs) {
			continue
		}
		entries = append(entries, map[string]any{
			"id":     "c" + e.MAC + strconv.FormatInt(e.Ts, 10) + e.Kind,
			"ts":     tsMs,
			"client": e,
		})
	}
	for _, a := range s.audits {
		if mac != "" && a.Fields["target"] != mac {
			continue
		}
		if !inRange(a.Ts) {
			continue
		}
		entries = append(entries, map[string]any{
			"id":    "t" + a.ID,
			"ts":    a.Ts,
			"audit": a,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i]["ts"].(int64) > entries[j]["ts"].(int64)
	})
	return map[string]any{
		"ok":           true,
		"next":         0,
		"devicesSince": s.startedAt.Unix(),
		"entries":      entries,
	}
}

func (s *AgentState) BuildAuditPage(q url.Values) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	counts := map[string]int{}
	rows := make([]AuditRecord, 0, len(s.audits))
	for i := len(s.audits) - 1; i >= 0; i-- {
		a := s.audits[i]
		counts[a.Level]++
		rows = append(rows, a)
	}
	return map[string]any{
		"events":   rows,
		"counts":   counts,
		"complete": true,
		"dropped":  0,
		"failed":   0,
	}
}

func (s *AgentState) BuildObserveOverview() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var totalDown, totalUp, proxyBytes float64
	if en0, ok := s.traffic.Interface["en0"]; ok {
		totalDown = en0.In
		totalUp = en0.Out
	}
	for name, c := range s.traffic.Connector {
		if !isDirectOrReject(name) {
			proxyBytes += c.In + c.Out
		}
	}
	since := int64(s.traffic.StartTime)
	if since == 0 {
		since = s.startedAt.Unix()
	}
	wifi := make([]map[string]any, 0, len(s.apSnap.Radios))
	for _, r := range s.apSnap.Radios {
		wifi = append(wifi, map[string]any{
			"band":     r.Band,
			"channel":  r.Channel,
			"widthMhz": r.WidthMhz,
		})
	}
	return map[string]any{
		"ok":              true,
		"cake":            map[string]any{"mode": "off"},
		"controls":        map[string]any{"active": 0},
		"month":           map[string]any{"since": since, "complete": false, "down": int64(totalDown), "up": int64(totalUp), "proxy": int64(proxyBytes)},
		"pingIntervalSec": 15,
		"pings":           s.pingProbes,
		"wifi":            wifi,
	}
}

func (s *AgentState) BuildRadios() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.apSnap.Online {
		return map[string]any{"ok": true, "source": "未接入无线 AP", "radios": []any{}, "history": []any{}}
	}
	radios := append([]APRadioInfo(nil), s.apSnap.Radios...)
	hist := append([]RadioHistoryPoint(nil), s.radioHist...)
	return map[string]any{
		"ok":        true,
		"source":    s.apSnap.Model + " / Broadcom wl",
		"updatedAt": s.apSnap.UpdatedAt.Format("15:04:05"),
		"radios":    radios,
		"history":   hist,
	}
}

func (s *AgentState) BuildObserveHealth(win string) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if win == "" {
		win = "1h"
	}
	pts := make([]map[string]any, 0, len(s.liveSamples))
	for _, sm := range s.liveSamples {
		pts = append(pts, map[string]any{
			"ts":         sm.Ts / 1000,
			"down":       int64((sm.ProxyDownBps + sm.DirectDownBps) * 2),
			"up":         int64((sm.ProxyUpBps + sm.DirectUpBps) * 2),
			"proxy":      int64((sm.ProxyDownBps + sm.ProxyUpBps) * 2),
			"newConns":   sm.ActiveConns,
			"kernel":     sm.ActiveConns,
			"kernelMax":  sm.ActiveConns,
			"mihomo":     sm.ActiveConns,
			"mihomoMax":  sm.ActiveConns,
			"probes":     1,
			"probesOk":   1,
			"latencyMs":  sm.LatencyMs,
			"latencyMax": sm.LatencyMs,
		})
	}
	return map[string]any{
		"ok":      true,
		"window":  win,
		"stepSec": 2,
		"now":     time.Now().Unix(),
		"points":  pts,
	}
}

func (s *AgentState) BuildDHCPLedger() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries := make([]map[string]any, 0, len(s.devices))
	for _, d := range s.devices {
		ip := bestDeviceIP(d)
		mac := normalizeMAC(d.PhysicalAddress)
		if mac == "" {
			continue
		}
		name := d.Name
		if name == "" {
			name = d.DHCPHostname
		}
		fixed := d.DHCPAssignedIP != "" || (d.DHCPDevice != nil && (d.DHCPDevice.AssignedIP != "" || d.DHCPDevice.Address != ""))
		kind := "dynamic"
		expires := d.DHCPLastSeenTS + 21600
		if fixed {
			kind = "static"
			expires = 0
		}
		lastSeen := d.DHCPLastSeenTS
		if tr, ok := s.tracks[mac]; ok && tr.LastSeen > lastSeen {
			lastSeen = tr.LastSeen
		}
		entries = append(entries, map[string]any{
			"ip":       ip,
			"mac":      mac,
			"name":     name,
			"kind":     kind,
			"expires":  expires,
			"lastSeen": lastSeen,
		})
	}
	return map[string]any{
		"ok":      true,
		"sources": map[string]bool{"config": true, "interfaces": true, "leases": true, "neighbors": true},
		"pools":   []map[string]any{{"interface": "en0 (Surge DHCP)", "start": "-", "end": "-", "lease": "6h"}},
		"entries": entries,
	}
}

func (s *AgentState) BuildDNSQueries(q url.Values) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	events := make([]map[string]any, 0, len(s.recentReqs))
	var maxSeq int64
	var localCnt, cachedCnt, fwdCnt int
	for _, r := range s.recentReqs {
		if r.ID > maxSeq {
			maxSeq = r.ID
		}
		if after > 0 && r.ID <= after {
			continue
		}
		host, _ := parseReqHostPort(r)
		if host == "" {
			continue
		}
		result := "forwarded"
		if strings.HasPrefix(r.RemoteAddress, "10.") || strings.HasPrefix(r.RemoteAddress, "192.168.") {
			result = "local"
			localCnt++
		} else {
			for _, note := range r.Notes {
				if strings.Contains(note, "cached DNS") {
					result = "cached"
					cachedCnt++
					break
				}
			}
			if result == "forwarded" {
				fwdCnt++
			}
		}
		src := s.normalizeRequestSrcIPLocked(r)
		events = append(events, map[string]any{
			"id":     r.ID,
			"seq":    r.ID,
			"ts":     int64(r.StartDate * 1000),
			"client": src,
			"name":   host,
			"type":   "A",
			"result": result,
			"answer": r.RemoteAddress,
		})
	}
	return map[string]any{
		"ok":      true,
		"seq":     maxSeq,
		"dropped": 0,
		"gaps":    []any{},
		"events":  events,
		"stats": map[string]any{
			"windowMin": 60,
			"queries":   max(len(s.recentReqs), s.metrics.DNSCacheEntries),
			"cached":    max(cachedCnt, s.metrics.DNSCacheEntries),
			"forwarded": fwdCnt,
			"local":     localCnt,
			"nxdomain":  0,
		},
		"log": map[string]any{"bytes": 0, "capBytes": 0, "truncations": 0, "foreignTruncations": 0},
	}
}
