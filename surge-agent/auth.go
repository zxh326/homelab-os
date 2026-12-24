package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	authCookieName = "hl_session"
	authHashRounds = 120000
	sessionTTL     = 30 * 24 * time.Hour
)

type PersistedAuthConfig struct {
	Version       int    `json:"version"`
	SaltHex       string `json:"saltHex"`
	HashHex       string `json:"hashHex"`
	SessionSecret string `json:"sessionSecret"`
	UpdatedAt     int64  `json:"updatedAt"`
}

type failRecord struct {
	count       int
	lockedUntil time.Time
}

type PublicAuthManager struct {
	mu           sync.Mutex
	enabled      bool
	filePath     string
	lastModTime  time.Time
	cfg          *PersistedAuthConfig
	fails        map[string]*failRecord
}

func NewPublicAuthManager(dataDir string, enabled bool) *PublicAuthManager {
	m := &PublicAuthManager{
		enabled:  enabled,
		filePath: filepath.Join(dataDir, "auth.json"),
		fails:    map[string]*failRecord{},
	}
	m.reloadLocked()
	return m
}

func derivePasswordHash(password string, salt []byte) []byte {
	h := sha256.New()
	h.Write(salt)
	h.Write([]byte(password))
	cur := h.Sum(nil)
	for i := 0; i < authHashRounds; i++ {
		h.Reset()
		h.Write(cur)
		h.Write(salt)
		cur = h.Sum(cur[:0])
	}
	return cur
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func SaveAuthPassword(dataDir, password string) error {
	if len(password) < 6 {
		return errors.New("密码长度至少需要 6 位")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	secret, err := randomHex(32)
	if err != nil {
		return err
	}
	hash := derivePasswordHash(password, salt)
	cfg := PersistedAuthConfig{
		Version:       1,
		SaltHex:       hex.EncodeToString(salt),
		HashHex:       hex.EncodeToString(hash),
		SessionSecret: secret,
		UpdatedAt:     time.Now().Unix(),
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, "auth.json"), b)
}

func RunInteractiveSetPassword(dataDir string) error {
	readHidden := func(prompt string) (string, error) {
		fmt.Print(prompt)
		_ = exec.Command("stty", "-echo").Run()
		defer func() {
			_ = exec.Command("stty", "echo").Run()
			fmt.Println()
		}()
		rdr := bufio.NewReader(os.Stdin)
		line, err := rdr.ReadString('\n')
		if err != nil && len(line) == 0 {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}

	p1, err := readHidden("请输入公网访问密码（至少 6 位，输入不回显）: ")
	if err != nil {
		return err
	}
	p2, err := readHidden("请再次确认密码: ")
	if err != nil {
		return err
	}
	if p1 != p2 {
		return errors.New("两次输入的密码不一致")
	}
	if err := SaveAuthPassword(dataDir, p1); err != nil {
		return err
	}
	fmt.Printf("公网访问密码已加密保存到 %s（无需重启服务，立即生效）。\n", filepath.Join(dataDir, "auth.json"))
	return nil
}

func (m *PublicAuthManager) reloadLocked() {
	info, err := os.Stat(m.filePath)
	if err != nil {
		if m.cfg != nil && os.IsNotExist(err) {
			m.cfg = nil
			m.lastModTime = time.Time{}
		}
		return
	}
	if !info.ModTime().After(m.lastModTime) && m.cfg != nil {
		return
	}
	b, err := os.ReadFile(m.filePath)
	if err != nil {
		return
	}
	var cfg PersistedAuthConfig
	if err := json.Unmarshal(b, &cfg); err != nil || cfg.SaltHex == "" || cfg.HashHex == "" || cfg.SessionSecret == "" {
		return
	}
	m.cfg = &cfg
	m.lastModTime = info.ModTime()
}

func parseHostIP(addr string) net.IP {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	if h, _, err := net.SplitHostPort(addr); err == nil {
		addr = h
	}
	addr = strings.Trim(addr, "[]")
	return net.ParseIP(addr)
}

var (
	_, cidrCGNAT, _ = net.ParseCIDR("100.64.0.0/10")
	_, cidr10, _    = net.ParseCIDR("10.0.0.0/8")
	_, cidr172, _   = net.ParseCIDR("172.16.0.0/12")
	_, cidr192, _   = net.ParseCIDR("192.168.0.0/16")
	_, cidrULA, _   = net.ParseCIDR("fc00::/7")
)

func isPrivateOrTailscaleIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		return cidr10.Contains(ip4) || cidr172.Contains(ip4) || cidr192.Contains(ip4) || cidrCGNAT.Contains(ip4)
	}
	return cidrULA.Contains(ip)
}

func isTrustedProxyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		return cidr10.Contains(ip4)
	}
	return false
}

// ResolveClientIP returns the real client IP, honoring Envoy's X-Envoy-External-Address /
// X-Forwarded-For only when the direct TCP peer is a trusted local/LAN Envoy proxy.
func ResolveClientIP(r *http.Request) net.IP {
	peerIP := parseHostIP(r.RemoteAddr)
	if !isTrustedProxyIP(peerIP) {
		return peerIP
	}
	if ext := strings.TrimSpace(r.Header.Get("X-Envoy-External-Address")); ext != "" {
		if ip := parseHostIP(ext); ip != nil {
			return ip
		}
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			ip := parseHostIP(parts[i])
			if ip == nil {
				continue
			}
			// Skip internal K8s pod/service hops if any; stop at first non-cluster peer.
			if ip4 := ip.To4(); ip4 != nil && (ip4[0] == 10 && (ip4[1] == 244 || ip4[1] == 96)) {
				continue
			}
			return ip
		}
	}
	return peerIP
}

func isPublicPortRequest(r *http.Request) bool {
	if p := strings.TrimSpace(r.Header.Get("X-Forwarded-Port")); p == "8443" {
		return true
	}
	if _, port, err := net.SplitHostPort(r.Host); err == nil && port == "8443" {
		return true
	}
	return false
}

// RequiresAuth returns true only for public-internet (or :8443 public listener) requests.
// LAN (10.x / 192.168.x / 172.16-31.x / loopback) and Tailscale (100.64.0.0/10) stay passwordless.
func (m *PublicAuthManager) RequiresAuth(r *http.Request) bool {
	if !m.enabled {
		return false
	}
	if isPublicPortRequest(r) {
		return true
	}
	clientIP := ResolveClientIP(r)
	return !isPrivateOrTailscaleIP(clientIP)
}

func (m *PublicAuthManager) signToken(expUnix int64, secret string) string {
	payload := strconv.FormatInt(expUnix, 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func (m *PublicAuthManager) verifyToken(tok, secret string) bool {
	parts := strings.SplitN(tok, ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	expected := m.signToken(exp, secret)
	return subtle.ConstantTimeCompare([]byte(tok), []byte(expected)) == 1
}

func (m *PublicAuthManager) IsAuthenticated(r *http.Request) bool {
	if !m.RequiresAuth(r) {
		return true
	}
	m.mu.Lock()
	m.reloadLocked()
	cfg := m.cfg
	m.mu.Unlock()
	if cfg == nil {
		// Fail closed on public internet if password hasn't been set yet
		return false
	}
	c, err := r.Cookie(authCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	return m.verifyToken(c.Value, cfg.SessionSecret)
}

func (m *PublicAuthManager) HandleStatus(w http.ResponseWriter, r *http.Request) {
	reqAuth := m.RequiresAuth(r)
	authed := m.IsAuthenticated(r)
	method := "lan"
	if reqAuth {
		method = "public"
	}
	m.mu.Lock()
	m.reloadLocked()
	configured := m.cfg != nil
	m.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"authEnabled":        reqAuth,
		"authenticated":      authed,
		"passwordConfigured": configured,
		"label":              "Mac mini (Surge)",
		"method":             method,
	})
}

func (m *PublicAuthManager) HandleLogin(w http.ResponseWriter, r *http.Request) {
	clientIP := ResolveClientIP(r)
	ipKey := "unknown"
	if clientIP != nil {
		ipKey = clientIP.String()
	}

	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "authenticated": false, "error": "参数无效"})
		return
	}

	m.mu.Lock()
	m.reloadLocked()
	cfg := m.cfg
	fr := m.fails[ipKey]
	if fr != nil && time.Now().Before(fr.lockedUntil) {
		waitSec := int(time.Until(fr.lockedUntil).Seconds()) + 1
		m.mu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"ok":            false,
			"authenticated": false,
			"error":         fmt.Sprintf("尝试次数过多，请 %d 秒后重试", waitSec),
		})
		return
	}
	m.mu.Unlock()

	if cfg == nil {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"ok":            false,
			"authenticated": false,
			"error":         "尚未设置公网访问密码，请在 Mac mini 终端运行 homelab-surge-agent -set-password",
		})
		return
	}

	salt, err1 := hex.DecodeString(cfg.SaltHex)
	wantHash, err2 := hex.DecodeString(cfg.HashHex)
	if err1 != nil || err2 != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "authenticated": false, "error": "密码配置异常"})
		return
	}
	gotHash := derivePasswordHash(body.Password, salt)
	if subtle.ConstantTimeCompare(gotHash, wantHash) != 1 {
		m.mu.Lock()
		fr = m.fails[ipKey]
		if fr == nil {
			fr = &failRecord{}
			m.fails[ipKey] = fr
		}
		fr.count++
		if fr.count >= 5 {
			fr.lockedUntil = time.Now().Add(60 * time.Second)
			fr.count = 0
		}
		m.mu.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "authenticated": false, "error": "密码错误"})
		return
	}

	m.mu.Lock()
	delete(m.fails, ipKey)
	m.mu.Unlock()

	exp := time.Now().Add(sessionTTL)
	tok := m.signToken(exp.Unix(), cfg.SessionSecret)
	isHTTPS := strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") || r.TLS != nil
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    tok,
		Path:     "/",
		Expires:  exp,
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "authenticated": true})
}

func (m *PublicAuthManager) HandleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "authenticated": false})
}
