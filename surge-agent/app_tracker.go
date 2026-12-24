package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type AppDef struct {
	ID    string
	Label string
	Color string
}

var concreteApps = []AppDef{
	{"wechat", "微信", "#07C160"},
	{"douyin", "抖音", "#111827"},
	{"bilibili", "Bilibili", "#FB7299"},
	{"xiaohongshu", "小红书", "#FF2442"},
	{"youtube", "YouTube", "#FF0000"},
	{"feishu", "飞书", "#3370FF"},
	{"qq", "QQ / 腾讯", "#12B7F5"},
	{"bytedance", "字节 / 豆包", "#3C8CFF"},
	{"apple", "Apple / iCloud", "#64748B"},
	{"openai", "OpenAI", "#10A37F"},
	{"claude", "Claude", "#D97757"},
	{"google", "Google / Gemini", "#4285F4"},
	{"github", "GitHub", "#24292F"},
	{"telegram", "Telegram", "#26A5E4"},
	{"x", "X / Twitter", "#111827"},
	{"netflix", "Netflix", "#E50914"},
	{"spotify", "Spotify", "#1DB954"},
	{"taobao", "淘宝 / 阿里", "#FF5000"},
	{"jd", "京东", "#E1251B"},
	{"pdd", "拼多多", "#E02E24"},
	{"weibo", "微博", "#E6162D"},
	{"zhihu", "知乎", "#0066FF"},
	{"xiaomi", "小米 / 米家", "#FF6900"},
	{"microsoft", "Microsoft", "#00A4EF"},
	{"steam", "Steam / 游戏", "#1B2838"},
	{"cloudflare", "Cloudflare", "#F38020"},
	{"homelab", "自建 / 内网", "#006FFF"},
	{"other", "其他应用", "#94A3B8"},
}

var appDefByID = func() map[string]AppDef {
	m := make(map[string]AppDef, len(concreteApps))
	for _, a := range concreteApps {
		m[a.ID] = a
	}
	return m
}()

var hostSuffixToApp = map[string]string{
	// 微信
	"weixin.qq.com": "wechat", "wechat.com": "wechat", "servicewechat.com": "wechat",
	"wx.qq.com": "wechat", "wx2.qq.com": "wechat", "weixinbridge.com": "wechat",
	"tenpay.com": "wechat", "wx.qlogo.cn": "wechat", "mmbiz.qpic.cn": "wechat",
	"res.wx.qq.com": "wechat", "mp.weixin.qq.com": "wechat", "weixin110.qq.com": "wechat",
	// 抖音 / TikTok
	"douyin.com": "douyin", "douyinvod.com": "douyin", "douyinpic.com": "douyin",
	"douyincdn.com": "douyin", "douyinliving.com": "douyin", "iesdouyin.com": "douyin",
	"amemv.com": "douyin", "zjcdn.com": "douyin", "bytevcloudapi.com": "douyin",
	"tiktok.com": "douyin", "tiktokv.com": "douyin", "tiktokcdn.com": "douyin",
	// Bilibili
	"bilibili.com": "bilibili", "bilivideo.com": "bilibili", "bilivideo.cn": "bilibili",
	"hdslb.com": "bilibili", "biliapi.net": "bilibili", "biliapi.com": "bilibili",
	"acgvideo.com": "bilibili", "biligame.com": "bilibili", "b23.tv": "bilibili",
	// 小红书
	"xiaohongshu.com": "xiaohongshu", "xhscdn.com": "xiaohongshu", "xhscdn.net": "xiaohongshu",
	"fengkongcloud.com": "xiaohongshu",
	// YouTube
	"youtube.com": "youtube", "googlevideo.com": "youtube", "ytimg.com": "youtube",
	"youtu.be": "youtube", "ggpht.com": "youtube",
	// 飞书
	"feishu.cn": "feishu", "feishucdn.com": "feishu", "larksuite.com": "feishu",
	"larkoffice.com": "feishu", "larkcdn.com": "feishu", "bytetos.com": "feishu",
	// QQ / 腾讯
	"qq.com": "qq", "qpic.cn": "qq", "qlogo.cn": "qq", "gtimg.cn": "qq",
	"gtimg.com": "qq", "tencent.com": "qq", "myqcloud.com": "qq", "tencent-cloud.net": "qq",
	"qcloud.com": "qq", "v.qq.com": "qq", "weiyun.com": "qq",
	// 字节系 / 豆包 / 头条
	"bytedance.com": "bytedance", "byteimg.com": "bytedance", "bytedns.com": "bytedance",
	"snssdk.com": "bytedance", "pstatp.com": "bytedance", "toutiao.com": "bytedance",
	"ixigua.com": "bytedance", "doubao.com": "bytedance", "zijieapi.com": "bytedance",
	"volces.com": "bytedance", "bytegoofy.com": "bytedance", "bdstatic.com": "bytedance",
	// Apple / iCloud
	"apple.com": "apple", "icloud.com": "apple", "icloud-content.com": "apple",
	"mzstatic.com": "apple", "cdn-apple.com": "apple", "aaplimg.com": "apple",
	"apple-dns.net": "apple", "apple-dns.cn": "apple", "apple-cloudkit.com": "apple",
	"apple.news": "apple", "me.com": "apple", "mac.com": "apple",
	"itunes-apple.com.akadns.net": "apple", "icloud.com.cn": "apple",
	// OpenAI / ChatGPT
	"openai.com": "openai", "chatgpt.com": "openai", "oaiusercontent.com": "openai",
	"oaistatic.com": "openai", "sora.com": "openai",
	// Claude / Anthropic
	"anthropic.com": "claude", "claude.ai": "claude", "claude.com": "claude",
	// Google / Gemini
	"google.com": "google", "googleapis.com": "google", "gstatic.com": "google",
	"googleusercontent.com": "google", "gvt1.com": "google", "gvt2.com": "google",
	"1e100.net": "google", "android.com": "google", "firebaseio.com": "google",
	"withgoogle.com": "google", "g.co": "google", "deepmind.com": "google", "gmail.com": "google",
	// GitHub
	"github.com": "github", "githubusercontent.com": "github", "githubassets.com": "github",
	"githubcopilot.com": "github", "ghcr.io": "github", "github.io": "github",
	// Telegram
	"telegram.org": "telegram", "t.me": "telegram", "tdesktop.com": "telegram", "telegra.ph": "telegram",
	// X / Twitter
	"x.com": "x", "twitter.com": "x", "twimg.com": "x", "t.co": "x",
	// Netflix
	"netflix.com": "netflix", "nflxvideo.net": "netflix", "nflxso.net": "netflix", "nflximg.net": "netflix",
	// Spotify
	"spotify.com": "spotify", "scdn.co": "spotify",
	// 淘宝 / 阿里
	"taobao.com": "taobao", "tmall.com": "taobao", "alicdn.com": "taobao",
	"alipay.com": "taobao", "alipayobjects.com": "taobao", "alibaba.com": "taobao",
	"aliyun.com": "taobao", "aliyuncs.com": "taobao", "dingtalk.com": "taobao",
	"amap.com": "taobao", "youku.com": "taobao", "aliyundrive.com": "taobao", "quark.cn": "taobao",
	// 京东
	"jd.com": "jd", "360buyimg.com": "jd", "jdcloud.com": "jd", "jcloudcs.com": "jd",
	// 拼多多
	"pinduoduo.com": "pdd", "yangkeduo.com": "pdd", "pddpic.com": "pdd",
	// 微博
	"weibo.com": "weibo", "weibo.cn": "weibo", "sinaimg.cn": "weibo", "sinajs.cn": "weibo",
	// 知乎
	"zhihu.com": "zhihu", "zhimg.com": "zhihu",
	// 小米 / 米家
	"xiaomi.com": "xiaomi", "xiaomi.net": "xiaomi", "xiaomi.io": "xiaomi",
	"mi.com": "xiaomi", "miui.com": "xiaomi", "miwifi.com": "xiaomi",
	"mijia.tech": "xiaomi", "miot-spec.org": "xiaomi", "roborock.com": "xiaomi",
	"aqara.com": "xiaomi", "yeelight.com": "xiaomi", "midea.com": "xiaomi",
	// Microsoft
	"microsoft.com": "microsoft", "microsoftonline.com": "microsoft", "office.com": "microsoft",
	"office365.com": "microsoft", "live.com": "microsoft", "onedrive.com": "microsoft",
	"azure.com": "microsoft", "windowsupdate.com": "microsoft", "visualstudio.com": "microsoft",
	"bing.com": "microsoft", "msedge.net": "microsoft",
	// Steam / 游戏
	"steampowered.com": "steam", "steamcontent.com": "steam", "steamstatic.com": "steam",
	"steamcommunity.com": "steam", "epicgames.com": "steam", "nintendo.com": "steam",
	"nintendo.net": "steam", "playstation.net": "steam", "xboxlive.com": "steam",
	"mihoyo.com": "steam", "hoyoverse.com": "steam",
	// Cloudflare
	"cloudflare.com": "cloudflare", "cloudflare-dns.com": "cloudflare", "workers.dev": "cloudflare",
	"cloudflareinsights.com": "cloudflare",
	// 自建 / 内网（额外个人域名通过环境变量 HOMELAB_DOMAINS=example.com,foo.bar 注入）
	"tailscale.com": "homelab", "tailscale.io": "homelab", "ts.net": "homelab",
}

func init() {
	for _, raw := range strings.Split(os.Getenv("HOMELAB_DOMAINS"), ",") {
		d := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), "."), ".")
		if d != "" {
			hostSuffixToApp[d] = "homelab"
		}
	}
}

type ipDomainEntry struct {
	domain   string
	knownApp bool
	seenAt   int64
}

type IPDomainCache struct {
	mu      sync.RWMutex
	entries map[string]ipDomainEntry
}

var globalIPDomainCache = &IPDomainCache{
	entries: map[string]ipDomainEntry{},
}

func isBareIP(s string) bool {
	s = strings.TrimSpace(strings.Trim(s, "[]"))
	if s == "" {
		return false
	}
	return net.ParseIP(s) != nil
}

func (c *IPDomainCache) Put(ipStr, domain string) {
	ipStr = strings.TrimSpace(strings.Trim(ipStr, "[]"))
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if ipStr == "" || domain == "" || !isBareIP(ipStr) || isBareIP(domain) || !strings.Contains(domain, ".") {
		return
	}
	if strings.HasPrefix(ipStr, "10.") || strings.HasPrefix(ipStr, "192.168.") || strings.HasPrefix(ipStr, "127.") || strings.HasPrefix(ipStr, "198.18.") {
		return
	}
	known := classifyHost(domain) != "other"
	now := time.Now().Unix()

	c.mu.Lock()
	if prev, ok := c.entries[ipStr]; ok {
		// Never let an unrecognized random CDN/node domain clobber a fresh known-app domain.
		if prev.knownApp && !known && now-prev.seenAt < 1800 {
			c.mu.Unlock()
			return
		}
	}
	c.entries[ipStr] = ipDomainEntry{domain: domain, knownApp: known, seenAt: now}
	if len(c.entries) > 8000 {
		cutoff := now - 1800
		for k, v := range c.entries {
			if v.seenAt < cutoff {
				delete(c.entries, k)
			}
		}
	}
	c.mu.Unlock()
}

func (c *IPDomainCache) Lookup(ipStr string) string {
	ipStr = strings.TrimSpace(strings.Trim(ipStr, "[]"))
	if ipStr == "" {
		return ""
	}
	now := time.Now().Unix()
	c.mu.RLock()
	e, ok := c.entries[ipStr]
	c.mu.RUnlock()
	if !ok || now-e.seenAt > 1800 {
		return ""
	}
	return e.domain
}

func extractSNIFromNotes(notes []string) string {
	prefixes := []string{
		"TLS Client Hello SNI:",
		"QUIC TLS SNI:",
		"SNI:",
	}
	for _, line := range notes {
		for _, pfx := range prefixes {
			if idx := strings.Index(line, pfx); idx >= 0 {
				cand := strings.TrimSpace(line[idx+len(pfx):])
				if sp := strings.IndexAny(cand, " ,;)\t"); sp > 0 {
					cand = cand[:sp]
				}
				cand = strings.TrimSuffix(strings.TrimSpace(cand), ".")
				if cand != "" && strings.Contains(cand, ".") && !isBareIP(cand) {
					return cand
				}
			}
		}
	}
	return ""
}

func classifyHost(host string) string {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" {
		return "other"
	}
	if strings.HasPrefix(h, "10.") || strings.HasPrefix(h, "192.168.") || strings.HasPrefix(h, "100.") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".lan") {
		return "homelab"
	}
	// Apple dedicated 17.0.0.0/8 APNs / iCloud block
	if strings.HasPrefix(h, "17.") && isBareIP(h) {
		return "apple"
	}
	// Telegram official DC IPv4 ranges
	if strings.HasPrefix(h, "149.154.") || strings.HasPrefix(h, "91.108.") || strings.HasPrefix(h, "95.161.") {
		return "telegram"
	}
	// Tailscale controlplane / log / DERP blocks
	if strings.HasPrefix(h, "199.165.136.") || strings.HasPrefix(h, "192.200.0.") || strings.HasPrefix(h, "192.73.252.") {
		return "homelab"
	}
	if strings.Contains(h, "antigravity") {
		return "google"
	}
	if strings.Contains(h, "weixin") || strings.Contains(h, "wechat") {
		return "wechat"
	}
	if strings.Contains(h, "douyin") || strings.Contains(h, "tiktok") {
		return "douyin"
	}
	if strings.Contains(h, "feishu") || strings.Contains(h, "lark") {
		return "feishu"
	}
	if strings.Contains(h, "xiaohongshu") || strings.Contains(h, "xhscdn") {
		return "xiaohongshu"
	}
	if strings.Contains(h, "tailscale") {
		return "homelab"
	}

	cur := h
	for cur != "" {
		if id, ok := hostSuffixToApp[cur]; ok {
			return id
		}
		idx := strings.IndexByte(cur, '.')
		if idx < 0 {
			break
		}
		cur = cur[idx+1:]
	}
	return "other"
}

// classifyRequest resolves the concrete app using:
// 1) domain/SNI/reverse-DNS host classification
// 2) local macOS process path (for Mac mini requests)
// 3) known self-hosted/K8s/Tailscale routing & port signals
func classifyRequest(r SurgeRequest, host string, port int) string {
	if id := classifyHost(host); id != "other" {
		return id
	}
	if p := strings.ToLower(r.ProcessPath); p != "" {
		switch {
		case strings.Contains(p, "rex-net-tailscale") || strings.Contains(p, "homelab-surge-agent"):
			return "homelab"
		case strings.Contains(p, "wechat") || strings.Contains(p, "wetype"):
			return "wechat"
		case strings.Contains(p, "doubao"):
			return "bytedance"
		case strings.Contains(p, "feishu") || strings.Contains(p, "lark"):
			return "feishu"
		case strings.Contains(p, "telegram"):
			return "telegram"
		case strings.Contains(p, "/.local/bin/agy") || strings.Contains(p, "antigravity"):
			return "google"
		case strings.Contains(p, "applepushservice") || strings.Contains(p, "apsd") || strings.Contains(p, "/mail.app") || strings.Contains(p, "cloudd"):
			return "apple"
		}
	}
	pol := strings.ToLower(r.PolicyName)
	orig := strings.ToLower(r.OriginalPolicyName)
	if strings.Contains(pol, "tailscale") || strings.Contains(pol, "k8s") || orig == "k8s" {
		return "homelab"
	}
	dev := strings.ToLower(strings.TrimSpace(r.DeviceName))
	if port == 6443 || strings.HasPrefix(dev, "k8s-") || dev == "nas" {
		if isBareIP(host) {
			return "homelab"
		}
	}
	return "other"
}

type AppBucketStat struct {
	Down   int64 `json:"d"`
	Up     int64 `json:"u"`
	Proxy  int64 `json:"p"`
	Direct int64 `json:"r"`
	Conns  int   `json:"c"`
}

type PersistedAppTraffic struct {
	Version int                                   `json:"version"`
	SavedAt int64                                 `json:"savedAt"`
	Hours   map[int64]map[string]*AppBucketStat   `json:"hours"` // hourUnix -> appID -> stat
}

type reqWatermark struct {
	in  float64
	out float64
}

type AppTrafficTracker struct {
	filePath  string
	hours     map[int64]map[string]*AppBucketStat
	seenReqs  map[int64]reqWatermark
	lastSaved time.Time
}

func NewAppTrafficTracker(dataDir string) *AppTrafficTracker {
	t := &AppTrafficTracker{
		filePath: filepath.Join(dataDir, "app-traffic.json"),
		hours:    map[int64]map[string]*AppBucketStat{},
		seenReqs: map[int64]reqWatermark{},
	}
	t.load()
	return t
}

func (t *AppTrafficTracker) load() {
	b, err := os.ReadFile(t.filePath)
	if err != nil {
		return
	}
	var p PersistedAppTraffic
	if err := json.Unmarshal(b, &p); err != nil || p.Hours == nil {
		return
	}
	cutoffHour := (time.Now().Unix() / 3600) - 24*7
	for hk, m := range p.Hours {
		if hk >= cutoffHour && m != nil {
			t.hours[hk] = m
		}
	}
}

func (t *AppTrafficTracker) Save() {
	cutoffHour := (time.Now().Unix() / 3600) - 24*7
	for hk := range t.hours {
		if hk < cutoffHour {
			delete(t.hours, hk)
		}
	}
	snap := PersistedAppTraffic{
		Version: 1,
		SavedAt: time.Now().Unix(),
		Hours:   t.hours,
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	tmp := t.filePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, t.filePath)
	}
	t.lastSaved = time.Now()
}

// Observe ingests Surge active + recent requests and records only incremental byte deltas per request ID.
func (t *AppTrafficTracker) Observe(active, recent []SurgeRequest, now time.Time) {
	nowHour := now.Unix() / 3600
	curSet := make(map[int64]bool, len(active)+len(recent))

	process := func(r SurgeRequest) {
		if r.ID == 0 {
			return
		}
		curSet[r.ID] = true
		prev, existed := t.seenReqs[r.ID]
		dIn := r.InBytes - prev.in
		dOut := r.OutBytes - prev.out
		if dIn < 0 {
			dIn = 0
		}
		if dOut < 0 {
			dOut = 0
		}
		t.seenReqs[r.ID] = reqWatermark{in: r.InBytes, out: r.OutBytes}

		if dIn == 0 && dOut == 0 && existed {
			return
		}

		host, port := parseReqHostPort(r)
		appID := classifyRequest(r, host, port)
		egress := r.PolicyName
		if egress == "" {
			egress = r.OriginalPolicyName
		}
		isP := !isDirectOrReject(egress)

		hk := nowHour
		if r.StartDate > 0 {
			rh := int64(r.StartDate) / 3600
			if rh >= nowHour-24 && rh <= nowHour {
				hk = rh
			}
		}

		hm, ok := t.hours[hk]
		if !ok {
			hm = map[string]*AppBucketStat{}
			t.hours[hk] = hm
		}
		st, ok := hm[appID]
		if !ok {
			st = &AppBucketStat{}
			hm[appID] = st
		}
		st.Down += int64(dIn)
		st.Up += int64(dOut)
		if isP {
			st.Proxy += int64(dIn + dOut)
		} else {
			st.Direct += int64(dIn + dOut)
		}
		if !existed {
			st.Conns++
		}
	}

	for _, r := range recent {
		process(r)
	}
	for _, r := range active {
		process(r)
	}

	// Prune old request watermarks to keep RAM tiny
	if len(t.seenReqs) > 4000 {
		for id := range t.seenReqs {
			if !curSet[id] {
				delete(t.seenReqs, id)
			}
		}
	}

	if time.Since(t.lastSaved) >= 15*time.Minute {
		t.Save()
	}
}

// Aggregate returns sorted, non-zero concrete app traffic stats for the requested window.
func (t *AppTrafficTracker) Aggregate(windowHours int) []map[string]any {
	if windowHours <= 0 {
		windowHours = 24
	}
	minHour := (time.Now().Unix() / 3600) - int64(windowHours)
	sums := map[string]*AppBucketStat{}
	for hk, hm := range t.hours {
		if hk < minHour {
			continue
		}
		for appID, st := range hm {
			dst, ok := sums[appID]
			if !ok {
				dst = &AppBucketStat{}
				sums[appID] = dst
			}
			dst.Down += st.Down
			dst.Up += st.Up
			dst.Proxy += st.Proxy
			dst.Direct += st.Direct
			dst.Conns += st.Conns
		}
	}

	rows := make([]map[string]any, 0, len(sums))
	for appID, st := range sums {
		total := st.Down + st.Up
		if total <= 0 {
			continue
		}
		def, ok := appDefByID[appID]
		if !ok {
			def = AppDef{ID: appID, Label: appID, Color: "#94A3B8"}
		}
		rows = append(rows, map[string]any{
			"id":          def.ID,
			"label":       def.Label,
			"color":       def.Color,
			"key":         def.ID,
			"down":        st.Down,
			"up":          st.Up,
			"total":       total,
			"conns":       st.Conns,
			"proxyBytes":  st.Proxy,
			"directBytes": st.Direct,
			"topDomains":  []any{},
			"topClients":  []any{},
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		// Always rank concrete recognized apps ahead of "other" (raw IPs / unrecognized hosts)
		if rows[i]["id"] == "other" && rows[j]["id"] != "other" {
			return false
		}
		if rows[j]["id"] == "other" && rows[i]["id"] != "other" {
			return true
		}
		return rows[i]["total"].(int64) > rows[j]["total"].(int64)
	})
	return rows
}
