package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var lanPayloadChunk = bytes.Repeat([]byte{0x5A}, 64*1024)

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

func (s *AgentState) handleSpeedtestStream(w http.ResponseWriter, r *http.Request, useProxy bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}

	ctx := r.Context()
	tr := &http.Transport{Proxy: nil}
	label := "Cloudflare (直连)"
	node := r.URL.Query().Get("node")
	if useProxy {
		pURL, err := url.Parse(s.surge.ProxyAddr)
		if err == nil {
			tr.Proxy = http.ProxyURL(pURL)
		}
		if node != "" {
			label = "Surge 代理 (" + node + ")"
		} else {
			label = "Surge 代理"
		}
	}
	hc := &http.Client{Transport: tr, Timeout: 20 * time.Second}

	// 1. Ping phase (3 HTTP probes)
	send(map[string]any{"phase": "ping", "message": "正在探测延迟…"})
	var rtts []float64
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://speed.cloudflare.com/__down?bytes=0", nil)
		resp, err := hc.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			ms := float64(time.Since(t0).Microseconds()) / 1000.0
			rtts = append(rtts, ms)
			send(map[string]any{"phase": "ping", "ms": roundTo(ms, 1)})
		}
	}
	if len(rtts) == 0 {
		send(map[string]any{"phase": "error", "error": "测速节点连接失败"})
		return
	}
	var sumRtt, minRtt, maxRtt float64
	minRtt = rtts[0]
	for _, v := range rtts {
		sumRtt += v
		if v < minRtt {
			minRtt = v
		}
		if v > maxRtt {
			maxRtt = v
		}
	}
	avgPing := roundTo(sumRtt/float64(len(rtts)), 1)
	jitter := roundTo(maxRtt-minRtt, 1)

	// 2. Download phase (25MB stream, sampled every 250ms)
	dlStart := time.Now()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://speed.cloudflare.com/__down?bytes=25000000", nil)
	resp, err := hc.Do(req)
	if err != nil {
		send(map[string]any{"phase": "error", "error": "下载测速失败: " + err.Error()})
		return
	}
	buf := make([]byte, 64*1024)
	var dlBytes int64
	lastTick := time.Now()
	var tickBytes int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			dlBytes += int64(n)
			tickBytes += int64(n)
			if dt := time.Since(lastTick); dt >= 250*time.Millisecond {
				mbps := roundTo((float64(tickBytes)*8)/(dt.Seconds()*1e6), 2)
				send(map[string]any{
					"phase": "down",
					"ms":    time.Since(dlStart).Milliseconds(),
					"mbps":  mbps,
				})
				lastTick = time.Now()
				tickBytes = 0
			}
		}
		if rerr != nil {
			break
		}
	}
	resp.Body.Close()
	dlDur := math.Max(0.1, time.Since(dlStart).Seconds())
	downMbps := roundTo((float64(dlBytes)*8)/(dlDur*1e6), 2)

	// 3. Upload phase (8MB)
	upStart := time.Now()
	payload := bytes.Repeat([]byte("A"), 8*1024*1024)
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		const step = 256 * 1024
		for off := 0; off < len(payload); off += step {
			end := off + step
			if end > len(payload) {
				end = len(payload)
			}
			if _, err := pw.Write(payload[off:end]); err != nil {
				return
			}
			dt := math.Max(0.05, time.Since(upStart).Seconds())
			mbps := roundTo((float64(end)*8)/(dt*1e6), 2)
			send(map[string]any{
				"phase": "up",
				"ms":    time.Since(upStart).Milliseconds(),
				"mbps":  mbps,
			})
		}
	}()
	upReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://speed.cloudflare.com/__up", pr)
	upReq.ContentLength = int64(len(payload))
	upResp, uerr := hc.Do(upReq)
	var upMbps float64
	if uerr == nil {
		_, _ = io.Copy(io.Discard, upResp.Body)
		upResp.Body.Close()
		upDur := math.Max(0.1, time.Since(upStart).Seconds())
		upMbps = roundTo((float64(len(payload))*8)/(upDur*1e6), 2)
	}

	mode := "wan"
	if useProxy {
		mode = "proxy"
	}
	s.AddSpeedRun(SpeedRunRecord{
		Mode:      mode,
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
