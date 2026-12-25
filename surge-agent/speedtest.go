package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/showwin/speedtest-go/speedtest"
)

func init() {
	// speedtest-go v1.7.10 installs its own default transport at init; restore clean default.
	if _, ok := http.DefaultClient.Transport.(*speedtest.Speedtest); ok {
		http.DefaultClient.Transport = nil
	}
}

var (
	lanPayloadChunk   = bytes.Repeat([]byte{0x5A}, 64*1024)
	proxyUploadChunk1 = bytes.Repeat([]byte{0x41}, 1024*1024) // 1 MiB confirmed-delivery chunk
)

func (s *AgentState) handleLanSpeedDown(w http.ResponseWriter, r *http.Request) {
	total := int64(64 * 1024 * 1024)
	if q := r.URL.Query().Get("bytes"); q != "" {
		if n, err := strconv.ParseInt(q, 10, 64); err == nil && n > 0 && n <= 256*1024*1024 {
			total = n
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(total, 10))
	var sent int64
	for sent < total {
		select {
		case <-r.Context().Done():
			return
		default:
		}
		rem := total - sent
		chunk := lanPayloadChunk
		if rem < int64(len(chunk)) {
			chunk = chunk[:rem]
		}
		n, err := w.Write(chunk)
		if err != nil {
			return
		}
		sent += int64(n)
	}
}

func (s *AgentState) handleLanSpeedUp(w http.ResponseWriter, r *http.Request) {
	n, _ := io.Copy(io.Discard, io.LimitReader(r.Body, 256*1024*1024))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": n})
}

// --- Sliding-window byte-delta sampler (avoids buffer-burst spikes) ---

type speedByteMark struct {
	t     time.Time
	total int64
}

func newSlidingSpeedSampler(start time.Time, window, warmup time.Duration, emit func(ms int64, mbps float64)) func(now time.Time, total int64, final bool) {
	marks := []speedByteMark{{t: start, total: 0}}
	lastEmit := start
	warmed := warmup <= 0
	emitted := false
	return func(now time.Time, total int64, final bool) {
		prev := marks[len(marks)-1]
		if total < prev.total || now.Sub(prev.t) < time.Millisecond {
			return
		}
		if !final && now.Sub(lastEmit) < 180*time.Millisecond {
			return
		}
		if !warmed && !final {
			if now.Sub(start) >= warmup {
				marks = []speedByteMark{{t: now, total: total}}
				lastEmit = now
				warmed = true
			}
			return
		}
		if final && emitted && now.Sub(lastEmit) < 25*time.Millisecond && total == prev.total {
			return
		}
		marks = append(marks, speedByteMark{t: now, total: total})
		anchor := marks[0]
		if window > 0 {
			cutoff := now.Add(-window)
			keepFrom := 0
			for i := 0; i < len(marks)-1; i++ {
				if !marks[i].t.After(cutoff) {
					anchor = marks[i]
					keepFrom = i
				} else {
					break
				}
			}
			if keepFrom > 0 {
				marks = append([]speedByteMark(nil), marks[keepFrom:]...)
			}
		}
		dt := now.Sub(anchor.t).Seconds()
		if dt <= 0 {
			return
		}
		delta := total - anchor.total
		if delta < 0 {
			delta = 0
		}
		mbps := roundTo(float64(delta)*8/1e6/dt, 2)
		emit(now.Sub(start).Milliseconds(), mbps)
		lastEmit = now
		emitted = true
	}
}

// --- Carrier-aware Ookla server selection ---

var cnCarrierGroups = [][]string{
	{"china telecom", "chinanet", "ctcc", "电信"},
	{"china unicom", "cncgroup", "联通"},
	{"china mobile", "cmcc", "移动"},
}

func isCampusSpeedServer(sv *speedtest.Server) bool {
	if sv == nil {
		return false
	}
	text := strings.ToLower(sv.Sponsor + " " + sv.Name)
	for _, kw := range []string{"university", "college", "school", "campus", "edu", "大学", "学院", "校园"} {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

func containsAnyWord(text string, words []string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(words, func(w string) bool {
		w = strings.ToLower(strings.TrimSpace(w))
		return w != "" && strings.Contains(text, w)
	})
}

func selectSameCarrierServers(servers speedtest.Servers, isp string) speedtest.Servers {
	var own []string
	for _, grp := range cnCarrierGroups {
		if containsAnyWord(isp, grp) {
			own = grp
			break
		}
	}
	var tiers [4]speedtest.Servers
	for _, sv := range servers {
		if sv == nil {
			continue
		}
		tiers[3] = append(tiers[3], sv)
		if isCampusSpeedServer(sv) {
			continue
		}
		tiers[2] = append(tiers[2], sv)
		if own == nil {
			continue
		}
		text := sv.Sponsor + " " + sv.Name
		if slices.ContainsFunc(cnCarrierGroups, func(grp []string) bool { return containsAnyWord(text, grp) }) {
			tiers[1] = append(tiers[1], sv)
		}
		if containsAnyWord(text, own) {
			tiers[0] = append(tiers[0], sv)
		}
	}
	for _, t := range tiers {
		if len(t) > 0 {
			return t
		}
	}
	return servers
}

// --- SSE Dispatcher ---

func (s *AgentState) handleSpeedtestStream(w http.ResponseWriter, r *http.Request, useProxy bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	var sendMu sync.Mutex
	send := func(v any) {
		sendMu.Lock()
		defer sendMu.Unlock()
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}

	if useProxy {
		s.runProxySpeedtestStream(r.Context(), r.URL.Query().Get("node"), send)
	} else {
		s.runWANSpeedtestStream(r.Context(), send)
	}
}

// --- True WAN Speedtest via Ookla speedtest-go (same-carrier domestic broadband) ---

func (s *AgentState) runWANSpeedtestStream(ctx context.Context, send func(any)) {
	send(map[string]any{"phase": "ping", "message": "正在匹配本省同运营商测速节点…"})

	client := &speedtest.Speedtest{Manager: speedtest.NewDataManager()}
	speedtest.WithDoer(&http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   15 * time.Second,
	})(client)
	cfg := &speedtest.UserConfig{
		PingMode:       speedtest.HTTP,
		MaxConnections: 8,
	}
	client.NewUserConfig(cfg)

	s.mu.RLock()
	knownISP := s.host.WanISP
	s.mu.RUnlock()

	userCtx, userCancel := context.WithTimeout(ctx, 5*time.Second)
	user, _ := client.FetchUserInfoContext(userCtx)
	userCancel()
	isp := knownISP
	if user != nil && strings.TrimSpace(user.Isp) != "" {
		isp = strings.TrimSpace(user.Isp)
	}

	listCtx, listCancel := context.WithTimeout(ctx, 12*time.Second)
	defer listCancel()

	var server *speedtest.Server
	if prefID := strings.TrimSpace(os.Getenv("SPEEDTEST_SERVER_ID")); prefID != "" {
		if sv, err := client.FetchServerByIDContext(listCtx, prefID); err == nil && sv != nil {
			server = sv
		}
	}
	if server == nil {
		servers, err := client.FetchServerListContext(listCtx)
		if err != nil || len(servers) == 0 {
			send(map[string]any{"phase": "error", "error": "获取 Ookla 测速节点列表失败: " + errString(err)})
			return
		}
		candidates := selectSameCarrierServers(servers, isp)
		targets, err := candidates.FindServer(nil)
		if err != nil || len(targets) == 0 {
			targets, err = servers.FindServer(nil)
		}
		if err != nil || len(targets) == 0 {
			send(map[string]any{"phase": "error", "error": "未找到可用的测速节点"})
			return
		}
		server = targets[0]
	}

	// Ping & Jitter
	pingCtx, pingCancel := context.WithTimeout(ctx, 8*time.Second)
	err := server.PingTestContext(pingCtx, nil)
	pingCancel()
	if err != nil {
		send(map[string]any{"phase": "error", "error": "节点延迟探测失败: " + err.Error()})
		return
	}
	label := strings.TrimSpace(server.Name)
	if server.Sponsor != "" {
		label = label + " / " + strings.TrimSpace(server.Sponsor)
	}
	latencyMs := roundTo(float64(server.Latency)/1e6, 1)
	jitterMs := roundTo(float64(server.Jitter)/1e6, 1)
	send(map[string]any{
		"phase":   "ping",
		"ms":      latencyMs,
		"message": "已连接 " + label + "，准备开始下载测速…",
	})

	// Download (multi-connection, sliding window)
	dlStart := time.Now()
	dlSampler := newSlidingSpeedSampler(dlStart, 500*time.Millisecond, 150*time.Millisecond, func(ms int64, mbps float64) {
		send(map[string]any{"phase": "down", "ms": ms, "mbps": mbps})
	})
	client.SetCallbackDownload(func(_ speedtest.ByteRate) {
		dlSampler(time.Now(), client.GetTotalDownload(), false)
	})
	dlCtx, dlCancel := context.WithTimeout(ctx, 22*time.Second)
	dlErr := server.DownloadTestContext(dlCtx)
	dlCancel()
	dlSampler(time.Now(), client.GetTotalDownload(), true)
	if dlErr != nil || server.DLSpeed <= 0 {
		send(map[string]any{"phase": "error", "error": "下载测速失败: " + errString(dlErr)})
		return
	}

	// Upload (multi-connection, 250ms warmup to discard SO_SNDBUF prefill)
	upStart := time.Now()
	upSampler := newSlidingSpeedSampler(upStart, 1400*time.Millisecond, 250*time.Millisecond, func(ms int64, mbps float64) {
		send(map[string]any{"phase": "up", "ms": ms, "mbps": mbps})
	})
	client.SetCallbackUpload(func(_ speedtest.ByteRate) {
		upSampler(time.Now(), client.GetTotalUpload(), false)
	})
	upCtx, upCancel := context.WithTimeout(ctx, 22*time.Second)
	upErr := server.UploadTestContext(upCtx)
	upCancel()
	upSampler(time.Now(), client.GetTotalUpload(), true)
	if upErr != nil && server.ULSpeed <= 0 {
		send(map[string]any{"phase": "error", "error": "上传测速失败: " + errString(upErr)})
		return
	}

	downMbps := roundTo(float64(server.DLSpeed)*8/1e6, 2)
	upMbps := roundTo(float64(server.ULSpeed)*8/1e6, 2)

	s.AddSpeedRun(SpeedRunRecord{
		Mode:      "wan",
		DownMbps:  downMbps,
		UpMbps:    upMbps,
		LatencyMs: latencyMs,
		JitterMs:  jitterMs,
		Server:    label,
	})

	send(map[string]any{
		"phase": "done",
		"result": map[string]any{
			"downMbps":  downMbps,
			"upMbps":    upMbps,
			"latencyMs": latencyMs,
			"jitterMs":  jitterMs,
			"server":    label,
		},
	})
}

// --- Realistic Proxy Speedtest (warmed RTT + multi-stream duration + server-confirmed upload) ---

func (s *AgentState) runProxySpeedtestStream(ctx context.Context, node string, send func(any)) {
	pURL, err := url.Parse(s.surge.ProxyAddr)
	if err != nil {
		send(map[string]any{"phase": "error", "error": "Surge 代理地址无效"})
		return
	}
	tr := &http.Transport{
		Proxy:               http.ProxyURL(pURL),
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     30 * time.Second,
	}
	defer tr.CloseIdleConnections()
	hc := &http.Client{Transport: tr, Timeout: 12 * time.Second}

	label := "Surge 代理 · Cloudflare"
	if strings.TrimSpace(node) != "" {
		label = "Surge 代理 (" + strings.TrimSpace(node) + ")"
	}

	// 1. Warmup + 5 HTTP RTT probes (eliminates first-connection TLS handshake skew)
	send(map[string]any{"phase": "ping", "message": "正在预热连接并探测代理延迟…"})
	warmReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://speed.cloudflare.com/__down?bytes=0", nil)
	if wr, werr := hc.Do(warmReq); werr == nil {
		_, _ = io.Copy(io.Discard, wr.Body)
		wr.Body.Close()
	} else {
		send(map[string]any{"phase": "error", "error": "代理测速节点连接失败: " + werr.Error()})
		return
	}

	var rtts []float64
	for i := 0; i < 5; i++ {
		t0 := time.Now()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://speed.cloudflare.com/__down?bytes=0", nil)
		resp, rerr := hc.Do(req)
		if rerr == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			ms := float64(time.Since(t0).Microseconds()) / 1000.0
			rtts = append(rtts, ms)
			send(map[string]any{"phase": "ping", "ms": roundTo(ms, 1)})
		}
	}
	if len(rtts) == 0 {
		send(map[string]any{"phase": "error", "error": "代理延迟探测失败"})
		return
	}
	var sumRtt, diffSum float64
	for i, v := range rtts {
		sumRtt += v
		if i > 0 {
			diffSum += math.Abs(v - rtts[i-1])
		}
	}
	avgPing := roundTo(sumRtt/float64(len(rtts)), 1)
	jitter := 0.0
	if len(rtts) > 1 {
		jitter = roundTo(diffSum/float64(len(rtts)-1), 1)
	}

	// 2. Multi-stream Download (4 workers, 6.5s duration, 800ms warmup)
	const dlStreams = 4
	const dlDuration = 6500 * time.Millisecond
	const dlWarmup = 800 * time.Millisecond
	dlCtx, dlCancel := context.WithTimeout(ctx, dlDuration)
	defer dlCancel()

	var dlTotal atomic.Int64
	dlStart := time.Now()
	var dlWarmAt time.Time
	var dlWarmBytes int64
	var dlWarmOnce sync.Once

	dlSampler := newSlidingSpeedSampler(dlStart, 1200*time.Millisecond, dlWarmup, func(ms int64, mbps float64) {
		send(map[string]any{"phase": "down", "ms": ms, "mbps": mbps})
	})

	var dlWG sync.WaitGroup
	for i := 0; i < dlStreams; i++ {
		dlWG.Add(1)
		go func() {
			defer dlWG.Done()
			buf := make([]byte, 64*1024)
			for dlCtx.Err() == nil {
				req, _ := http.NewRequestWithContext(dlCtx, http.MethodGet, "https://speed.cloudflare.com/__down?bytes=25000000", nil)
				resp, rerr := hc.Do(req)
				if rerr != nil {
					return
				}
				for {
					n, readErr := resp.Body.Read(buf)
					if n > 0 {
						dlTotal.Add(int64(n))
					}
					if readErr != nil {
						break
					}
				}
				resp.Body.Close()
			}
		}()
	}

	dlTicker := time.NewTicker(200 * time.Millisecond)
	dlDoneCh := make(chan struct{})
	go func() {
		dlWG.Wait()
		close(dlDoneCh)
	}()
dlLoop:
	for {
		select {
		case <-dlDoneCh:
			break dlLoop
		case now := <-dlTicker.C:
			cur := dlTotal.Load()
			if now.Sub(dlStart) >= dlWarmup {
				dlWarmOnce.Do(func() {
					dlWarmAt = now
					dlWarmBytes = cur
				})
			}
			dlSampler(now, cur, false)
		}
	}
	dlTicker.Stop()
	dlEnd := time.Now()
	finalDLTotal := dlTotal.Load()
	dlSampler(dlEnd, finalDLTotal, true)

	var downMbps float64
	if !dlWarmAt.IsZero() && dlEnd.Sub(dlWarmAt) >= 500*time.Millisecond && finalDLTotal > dlWarmBytes {
		downMbps = roundTo(float64(finalDLTotal-dlWarmBytes)*8/1e6/dlEnd.Sub(dlWarmAt).Seconds(), 2)
	} else {
		downMbps = roundTo(float64(finalDLTotal)*8/1e6/math.Max(0.2, dlEnd.Sub(dlStart).Seconds()), 2)
	}
	if downMbps <= 0 {
		send(map[string]any{"phase": "error", "error": "代理下载测速失败"})
		return
	}

	// 3. Multi-stream Upload (3 workers, 6.5s duration; counts ONLY server-confirmed 200 OK chunks!)
	const upStreams = 3
	const upDuration = 6500 * time.Millisecond
	const upWarmup = 600 * time.Millisecond
	upCtx, upCancel := context.WithTimeout(ctx, upDuration)
	defer upCancel()

	var upConfirmed atomic.Int64
	upStart := time.Now()
	var upWarmAt time.Time
	var upWarmBytes int64
	var upWarmOnce sync.Once

	upSampler := newSlidingSpeedSampler(upStart, 1600*time.Millisecond, upWarmup, func(ms int64, mbps float64) {
		send(map[string]any{"phase": "up", "ms": ms, "mbps": mbps})
	})

	var upWG sync.WaitGroup
	for i := 0; i < upStreams; i++ {
		upWG.Add(1)
		go func() {
			defer upWG.Done()
			for upCtx.Err() == nil {
				req, _ := http.NewRequestWithContext(upCtx, http.MethodPost, "https://speed.cloudflare.com/__up", bytes.NewReader(proxyUploadChunk1))
				req.ContentLength = int64(len(proxyUploadChunk1))
				resp, uerr := hc.Do(req)
				if uerr != nil {
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					upConfirmed.Add(int64(len(proxyUploadChunk1)))
				}
			}
		}()
	}

	upTicker := time.NewTicker(220 * time.Millisecond)
	upDoneCh := make(chan struct{})
	go func() {
		upWG.Wait()
		close(upDoneCh)
	}()
upLoop:
	for {
		select {
		case <-upDoneCh:
			break upLoop
		case now := <-upTicker.C:
			cur := upConfirmed.Load()
			if now.Sub(upStart) >= upWarmup {
				upWarmOnce.Do(func() {
					upWarmAt = now
					upWarmBytes = cur
				})
			}
			upSampler(now, cur, false)
		}
	}
	upTicker.Stop()
	upEnd := time.Now()
	finalUPTotal := upConfirmed.Load()
	upSampler(upEnd, finalUPTotal, true)

	var upMbps float64
	if !upWarmAt.IsZero() && upEnd.Sub(upWarmAt) >= 500*time.Millisecond && finalUPTotal > upWarmBytes {
		upMbps = roundTo(float64(finalUPTotal-upWarmBytes)*8/1e6/upEnd.Sub(upWarmAt).Seconds(), 2)
	} else {
		upMbps = roundTo(float64(finalUPTotal)*8/1e6/math.Max(0.2, upEnd.Sub(upStart).Seconds()), 2)
	}

	s.AddSpeedRun(SpeedRunRecord{
		Mode:      "proxy",
		DownMbps:  downMbps,
		UpMbps:    upMbps,
		LatencyMs: avgPing,
		JitterMs:  jitter,
		Server:    label,
		Node:      node,
	})

	send(map[string]any{
		"phase": "done",
		"result": map[string]any{
			"downMbps":  downMbps,
			"upMbps":    upMbps,
			"latencyMs": avgPing,
			"jitterMs":  jitter,
			"server":    label,
		},
	})
}

func errString(err error) string {
	if err == nil {
		return "未知错误"
	}
	return err.Error()
}

func (s *AgentState) handlePing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Host   string `json:"host"`
		Target string `json:"target"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	target := strings.TrimSpace(body.Host)
	if target == "" {
		target = strings.TrimSpace(body.Target)
	}
	if target == "" {
		target = "223.5.5.5"
	}
	ms, ok := pingOnce(r.Context(), target)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sent": 1, "received": 0, "lossPct": 100, "samples": []float64{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sent": 1, "received": 1, "lossPct": 0, "samples": []float64{roundTo(ms, 2)}})
}
