package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

// ---------- HTTP protections ----------

// hostOK blocks DNS rebinding: a malicious site open on the PC can only reach the server with its
// own domain in the Host header. Only IPs, "localhost" and the PC's own name are accepted.
func (s *Server) hostOK(r *http.Request) bool {
	host := hostOnly(r.Host)
	if net.ParseIP(host) != nil || host == "localhost" {
		return true
	}
	if ts := tailscaleTLS.host(); ts != "" && host == strings.ToLower(ts) {
		return true // this PC's MagicDNS name (HTTPS over Tailscale); only Tailscale controls *.ts.net
	}
	name := strings.ToLower(strings.TrimSuffix(s.host, ".local"))
	return name != "" && (host == name || host == name+".local")
}

func hostOnly(hostport string) string {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}

// sameOrigin: if the browser sent an Origin, it must be the remote's own page.
// Stops other sites from using the victim's browser to send commands (CSRF / cross-site WebSocket).
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // non-browser clients; authentication is still required
	}
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// securityHeaders: no framing (clickjacking), no sniffing, no referrers, and a CSP that only allows
// the app's own scripts.
func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; "+
			"form-action 'self'; frame-ancestors 'none'")
		h.ServeHTTP(w, r)
	})
}

// ---------- Who may connect ----------

// netSnapshot caches the PC's network layout (refreshed every 30 s: networks change and Tailscale
// can be turned on later).
type netSnapshot struct {
	lan   []*net.IPNet // subnets of home-network adapters (see lanAdapter)
	tsIPs []net.IP     // the PC's addresses on the Tailscale adapter
}

var netCache struct {
	sync.Mutex
	snap    netSnapshot
	fetched time.Time
}

func currentNet() netSnapshot {
	netCache.Lock()
	defer netCache.Unlock()
	if time.Since(netCache.fetched) > 30*time.Second {
		var snap netSnapshot
		primary := primaryIPv4()
		kinds := platformAdapterKinds()
		ifaces, _ := net.Interfaces()
		for _, iface := range ifaces {
			addrs, _ := iface.Addrs()
			isTailscale := strings.Contains(strings.ToLower(iface.Name), "tailscale")
			isLAN := lanAdapter(iface, addrs, primary, kinds)
			for _, a := range addrs {
				n, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				if isTailscale && inTailscaleRange(n.IP) {
					snap.tsIPs = append(snap.tsIPs, n.IP)
				}
				if isLAN {
					if ones, _ := n.Mask.Size(); ones > 0 { // never treat "the whole internet" as the LAN
						snap.lan = append(snap.lan, n)
					}
				}
			}
		}
		netCache.snap, netCache.fetched = snap, time.Now()
	}
	return netCache.snap
}

var (
	_, tailscaleV4, _ = net.ParseCIDR("100.64.0.0/10")
	_, tailscaleV6, _ = net.ParseCIDR("fd7a:115c:a1e0::/48")
)

func inTailscaleRange(ip net.IP) bool { return tailscaleV4.Contains(ip) || tailscaleV6.Contains(ip) }

type access int

const (
	accessDenied    access = iota
	accessLocal            // home network (or the PC itself)
	accessTailscale        // arrived through the encrypted Tailscale tunnel
)

// classify decides how a connection got here, using BOTH ends of the connection:
//   - Tailscale: it arrived on the PC's Tailscale address AND comes from a Tailscale address.
//     Replies to Tailscale addresses go back into the WireGuard tunnel, so a LAN host can't fake it,
//     and a 100.x sender alone proves nothing (ISPs reuse 100.64/10 for carrier-grade NAT).
//   - Home network: it arrived on a home-network adapter AND the sender is a private address inside
//     that adapter's subnet. VPNs, VMs/WSL and other adapters don't count, nor does the internet.
func classify(remote, local net.IP, snap netSnapshot, tailscaleOnly bool) access {
	if remote == nil || local == nil {
		return accessDenied
	}
	if remote.IsLoopback() {
		return accessLocal // the PC itself
	}
	if inTailscaleRange(remote) {
		for _, ts := range snap.tsIPs {
			if ts.Equal(local) {
				return accessTailscale
			}
		}
	}
	if tailscaleOnly {
		return accessDenied
	}
	// Home network: private/link-local senders only (never public addresses, even inside the
	// adapter's subnet: a PC plugged straight into an ISP modem shares a public subnet with strangers).
	if !remote.IsPrivate() && !remote.IsLinkLocalUnicast() {
		return accessDenied
	}
	for _, n := range snap.lan {
		ones, bits := n.Mask.Size()
		if (bits == 32 && ones < 16) || (bits == 128 && ones < 64) {
			continue // implausibly large "home" subnet (e.g. a provider network): don't trust it
		}
		if n.IP.Equal(local) && n.Contains(remote) {
			return accessLocal
		}
	}
	return accessDenied
}

// ipFromHostPort parses "1.2.3.4:5", "[fe80::1%12]:5" etc., dropping any IPv6 zone.
func ipFromHostPort(hostport string) net.IP {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	host = strings.Trim(host, "[]")
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	return net.ParseIP(host)
}

func remoteIP(r *http.Request) net.IP { return ipFromHostPort(r.RemoteAddr) }

func localIP(r *http.Request) net.IP {
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		return ipFromHostPort(a.String())
	}
	return nil
}

type accessKey struct{}

func accessOf(r *http.Request) access {
	a, _ := r.Context().Value(accessKey{}).(access)
	return a
}

// Shown when "Tailscale only" is on and a phone tries the plain Wi-Fi address (UI text: Portuguese).
const tailscaleOnlyPage = `<!doctype html><html lang="pt-BR"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Piece Control</title><body style="margin:0;min-height:100vh;display:grid;place-items:center;background:#09090e;color:#fff;font-family:system-ui,sans-serif;text-align:center;padding:24px">
<div style="max-width:22rem"><div style="font-size:48px">🔒</div><h1 style="font-size:1.4rem">Só pelo Tailscale</h1>
<p style="color:#a0a0b8;line-height:1.5">Este PC só aceita conexões criptografadas. Ligue o Tailscale no celular (mesma conta do PC) e abra o endereço do Tailscale que aparece no QR code do PC.</p></div></body></html>`

func (s *Server) guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.refresh()
		remote := remoteIP(r)
		snap := currentNet()
		tsOnly := s.tailscaleOnly()
		acc := classify(remote, localIP(r), snap, tsOnly)
		if acc == accessDenied {
			if tsOnly && classify(remote, localIP(r), snap, false) == accessLocal {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, tailscaleOnlyPage)
				return
			}
			logLimited("rejected: %s is not on the home network or Tailscale", r.RemoteAddr)
			http.Error(w, "só a rede local", http.StatusForbidden)
			return
		}
		if !s.hostOK(r) {
			http.Error(w, "host não permitido", http.StatusForbidden)
			return
		}
		// Traffic relayed by a forwarder on the PC (ssh -L, portproxy, reverse proxies…) looks like it
		// comes from the PC itself. Phones never come through loopback, so refuse phone endpoints from
		// loopback in Tailscale-only mode, and always refuse proxied phone requests.
		if remote.IsLoopback() && isPhoneEndpoint(r) {
			if tsOnly || proxied(r) {
				http.Error(w, "use o endereço do Tailscale", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accessKey{}, acc)))
	})
}

func isPhoneEndpoint(r *http.Request) bool {
	return r.URL.Path == "/ws" || r.URL.Path == "/api/devices/pair"
}

func proxied(r *http.Request) bool {
	for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Via"} {
		if r.Header.Get(h) != "" {
			return true
		}
	}
	return false
}

// ---------- PC management page ----------

// adminOnly protects the management API with a secret generated at each launch. The tray opens the
// page with it, so "being on this PC" is not enough: other Windows users, other programs and port
// forwarders (whose traffic also looks like it comes from 127.0.0.1) can't use these endpoints.
// Writes additionally require the browser's Origin to be the page itself, and JSON.
func (s *Server) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host := hostOnly(r.Host)
		loopbackHost := host == "localhost" || host == "127.0.0.1" || host == "::1"
		if !remoteIP(r).IsLoopback() || !loopbackHost {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "abra esta página no próprio PC"})
			return
		}
		key := r.Header.Get("X-Admin-Key")
		if subtle.ConstantTimeCompare([]byte(key), []byte(s.adminKey)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "admin"})
			return
		}
		if r.Method != http.MethodGet {
			origin := r.Header.Get("Origin")
			if origin == "" || !sameOrigin(r) || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "requisição recusada"})
				return
			}
		}
		h(w, r)
	}
}

func (s *Server) tailscaleOnly() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.TailscaleOnly
}

// setTailscaleOnly turns plain Wi-Fi access off/on. Turning it on requires Tailscale to be running
// (otherwise every phone would be locked out), removes phones paired over Wi-Fi and drops their
// connections.
func (s *Server) setTailscaleOnly(on bool) error {
	if on && len(currentNet().tsIPs) == 0 {
		return fmt.Errorf("Tailscale não encontrado neste PC")
	}
	var removed []string
	err := s.mutate(func(cfg *Config) bool {
		cfg.TailscaleOnly = on
		if !on {
			return true
		}
		kept := cfg.Devices[:0]
		for _, d := range cfg.Devices {
			if d.Path == "tailscale" {
				kept = append(kept, d)
			} else {
				removed = append(removed, d.ID)
			}
		}
		cfg.Devices = kept
		return true
	})
	for _, id := range removed {
		s.kickDevice(id, "tailscale-only", "Este PC agora só aceita conexões pelo Tailscale")
	}
	return err
}

// ---------- Password ----------

const (
	minPasswordLen = 10
	maxPasswordLen = 72 // bcrypt's limit, in bytes
)

// commonPasswords are rejected even when long enough (lower-case comparison).
var commonPasswords = map[string]bool{
	"1234567890": true, "0123456789": true, "12345678910": true, "123456789012": true, "1234567891": true,
	"0987654321": true, "1111111111": true, "1122334455": true, "1234512345": true, "1q2w3e4r5t": true,
	"qwertyuiop": true, "asdfghjkl;": true, "qwerty1234": true, "qwerty12345": true, "1qaz2wsx3edc": true,
	"password12": true, "password123": true, "password1234": true, "passw0rd123": true, "iloveyou12": true,
	"senha12345": true, "senha123456": true, "senhasenha": true, "minhasenha": true, "minhasenha123": true,
	"controleremoto": true, "controle123": true, "controle1234": true, "admin12345": true, "administrador": true,
	"brasil2025": true, "brasil2026": true, "brasil1234": true, "flamengo123": true, "corinthians": true,
	"palmeiras123": true, "abcdefghij": true, "abc1234567": true, "a1b2c3d4e5": true, "1q2w3e4r5t6y": true,
}

// validatePassword enforces the remote password rules. Messages are shown in the UI (Portuguese).
func validatePassword(pw string) error {
	runes := []rune(pw)
	switch {
	case len(runes) < minPasswordLen:
		return fmt.Errorf("a senha precisa ter pelo menos %d caracteres", minPasswordLen)
	case len(pw) > maxPasswordLen:
		return fmt.Errorf("senha longa demais")
	case commonPasswords[strings.ToLower(pw)] || decoratedCommon(pw):
		return fmt.Errorf("essa senha é comum demais, escolha outra")
	}
	distinct := map[rune]bool{}
	for _, r := range runes {
		distinct[r] = true
	}
	if len(distinct) < 4 {
		return fmt.Errorf("use mais caracteres diferentes na senha")
	}
	sequential := true
	for i := 1; i < len(runes); i++ {
		if d := runes[i] - runes[i-1]; d != 1 && d != -1 {
			sequential = false
			break
		}
	}
	if sequential {
		return fmt.Errorf("a senha não pode ser uma sequência")
	}
	return nil
}

// commonWords are refused when they're the only letters in a short password, however decorated
// ("password!!", "Senha2026#", "qwerty-1234").
var commonWords = []string{
	"password", "passwd", "senha", "minhasenha", "qwerty", "qwertyuiop", "asdfgh", "zxcvbn", "admin",
	"administrador", "controle", "remoto", "controleremoto", "brasil", "iloveyou", "teamo", "amor",
	"letmein", "welcome", "bemvindo", "dragon", "monkey", "football", "futebol", "flamengo",
	"corinthians", "palmeiras", "saopaulo", "vasco", "gremio", "cruzeiro", "santos", "abc", "abcdef",
	"abcdefgh", "abcdefghij", "windows", "computador", "teste", "test", "master", "princesa", "jesus",
	"deus", "familia", "netflix", "youtube", "gamer", "user", "usuario", "root", "default", "secret",
	"segredo", "trustno",
}

func decoratedCommon(pw string) bool {
	letters := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, pw)
	if len([]rune(pw)) >= 16 {
		return false // long enough that decoration adds real strength
	}
	if len([]rune(letters)) < 3 {
		return true // essentially only digits/symbols: easy to enumerate
	}
	for _, w := range commonWords {
		if letters == w {
			return true
		}
	}
	return false
}

func (s *Server) passwordSet() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.PasswordHash != ""
}

func (s *Server) passwordOutdated() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.PasswordHash != "" && s.cfg.PasswordPolicy < passwordPolicyVersion
}

// checkPassword runs bcrypt, one check at a time server-wide so guesses can't be parallelised.
func (s *Server) checkPassword(ctx context.Context, pw string) bool {
	select {
	case s.pwCheck <- struct{}{}:
		defer func() { <-s.pwCheck }()
	case <-ctx.Done():
		return false
	}
	s.mu.Lock()
	hash := s.cfg.PasswordHash
	s.mu.Unlock()
	return hash != "" && bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

func (s *Server) setPassword(pw string, logoutAll bool) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	var kicked []string
	err = s.mutate(func(cfg *Config) bool {
		cfg.PasswordHash = string(hash)
		cfg.PasswordPolicy = passwordPolicyVersion
		if logoutAll {
			for _, d := range cfg.Devices {
				kicked = append(kicked, d.ID)
			}
			cfg.Devices = []Device{}
		}
		return true
	})
	for _, id := range kicked {
		s.kickDevice(id, "auth", "senha trocada")
	}
	return err
}

// ---------- Devices ----------

const authDomain = "controle-remoto/ws-auth/v1:" // signed together with the challenge

// cleanName strips control and invisible formatting characters (e.g. bidi overrides that could
// disguise a name in the phone list) and limits the length.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if len([]rune(name)) > 40 {
		name = strings.TrimSpace(string([]rune(name)[:40]))
	}
	if name == "" {
		name = "Celular"
	}
	return name
}

// Phones on plain HTTP sign with Ed25519 (tweetnacl). On HTTPS the browser's WebCrypto is available and
// the phone uses a non-extractable ECDSA P-256 key, which even injected scripts can't copy.
const (
	keyEd25519 = "ed25519"
	keyP256    = "p256"
)

func validPublicKey(keyType, b64 string) bool {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return false
	}
	switch keyType {
	case keyEd25519:
		return len(raw) == ed25519.PublicKeySize
	case keyP256:
		_, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
		return err == nil
	}
	return false
}

func verifyDeviceSignature(d Device, message, sig []byte) bool {
	raw, err := base64.StdEncoding.DecodeString(d.PublicKey)
	if err != nil {
		return false
	}
	switch d.keyType() {
	case keyEd25519:
		return len(raw) == ed25519.PublicKeySize && len(sig) == ed25519.SignatureSize &&
			ed25519.Verify(ed25519.PublicKey(raw), message, sig)
	case keyP256:
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
		if err != nil || len(sig) != 64 { // WebCrypto signatures are r||s (IEEE P1363)
			return false
		}
		r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
		digest := sha256.Sum256(message)
		return ecdsa.Verify(pub, digest[:], r, s)
	}
	return false
}

func (s *Server) addDevice(name, keyType, publicKey, path string) (Device, error) {
	now := time.Now()
	dev := Device{ID: randomString(9), Name: name, KeyType: keyType, PublicKey: publicKey, Path: path, Created: now, LastSeen: now}
	err := s.mutate(func(cfg *Config) bool { cfg.Devices = append(cfg.Devices, dev); return true })
	return dev, err
}

// authenticate checks a phone's signature over the connection's challenge. The key only works over
// the path (Wi-Fi or Tailscale) it was paired on, and unused phones expire.
func (s *Server) authenticate(id, sigB64, challenge, path string) (Device, bool) {
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil || len(sig) > 128 {
		return Device{}, false
	}
	var dev Device
	found := false
	s.mutate(func(cfg *Config) bool {
		for i := range cfg.Devices {
			d := &cfg.Devices[i]
			if d.ID != id || d.Path != path || time.Since(d.LastSeen) > deviceExpiry {
				continue
			}
			if verifyDeviceSignature(*d, []byte(authDomain+challenge), sig) {
				d.LastSeen = time.Now()
				dev, found = *d, true
			}
			return found // only write the file when "last seen" changed
		}
		return false
	})
	return dev, found
}

func (s *Server) removeDevice(id string) bool {
	found := false
	s.mutate(func(cfg *Config) bool {
		kept := cfg.Devices[:0]
		for _, d := range cfg.Devices {
			if d.ID == id {
				found = true
				continue
			}
			kept = append(kept, d)
		}
		cfg.Devices = kept
		return found
	})
	if found {
		s.kickDevice(id, "auth", "celular removido")
	}
	return found
}

// kickDevice drops the open connections of a phone.
func (s *Server) kickDevice(id, code, msg string) {
	s.mu.Lock()
	var victims []*client
	for c := range s.clients {
		if c.deviceID == id {
			victims = append(victims, c)
		}
	}
	s.mu.Unlock()
	for _, c := range victims {
		c.write(map[string]string{"t": "error", "code": code, "msg": msg})
		c.conn.Close()
	}
}

// ---------- Password attempt limits ----------

// Every attempt is counted BEFORE the password is checked, under a lock, so holding many requests
// open and releasing them together doesn't get extra guesses.
// Per device: 5 attempts, then 1 min lock; each further round of 5 doubles it (max 30 min).
// Global: 20 attempts in 10 min (from anyone) lock pairing for 10 min. Paired phones keep working.
const (
	globalMaxFails = 20
	globalWindow   = 10 * time.Minute
	globalLock     = 10 * time.Minute
)

type limiter struct {
	mu          sync.Mutex
	state       map[string]*failState
	recent      []time.Time // recent counted attempts from any source
	globalUntil time.Time
}

type failState struct {
	fails int
	until time.Time
}

func newLimiter() *limiter { return &limiter{state: map[string]*failState{}} }

// limiterKey groups IPv6 by /64: a device can generate as many addresses as it likes inside its own network.
func limiterKey(ip net.IP) string {
	if ip == nil {
		return "?"
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

func (l *limiter) waitLocked(key string) time.Duration {
	wait := time.Until(l.globalUntil)
	if st := l.state[key]; st != nil {
		wait = max(wait, time.Until(st.until))
	}
	return max(wait, 0)
}

func (l *limiter) blocked(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.waitLocked(key)
}

// begin atomically checks the lock and counts this attempt as a failure up front.
// It returns >0 (how long to wait) if the attempt must be refused.
func (l *limiter) begin(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if wait := l.waitLocked(key); wait > 0 {
		return wait
	}
	now := time.Now()
	st := l.state[key]
	if st == nil {
		st = &failState{}
		l.state[key] = st
	}
	st.fails++
	if st.fails%5 == 0 {
		lock := time.Minute << min(st.fails/5-1, 5)
		st.until = now.Add(min(lock, 30*time.Minute))
	}
	kept := l.recent[:0]
	for _, t := range l.recent {
		if now.Sub(t) < globalWindow {
			kept = append(kept, t)
		}
	}
	l.recent = append(kept, now)
	if len(l.recent) >= globalMaxFails {
		l.globalUntil = now.Add(globalLock)
		l.recent = nil
		log.Printf("too many password attempts overall: pairing locked for %v", globalLock)
	}
	return 0
}

// success refunds a correct attempt: the device's counter resets and the global count drops by one.
func (l *limiter) success(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.state, key)
	if n := len(l.recent); n > 0 {
		l.recent = l.recent[:n-1]
	}
}

// ---------- Log flood protection ----------

var logLimit struct {
	sync.Mutex
	window time.Time
	count  int
}

// logLimited logs at most 20 lines per minute, so unauthenticated traffic can't flood the log.
func logLimited(format string, args ...any) {
	logLimit.Lock()
	defer logLimit.Unlock()
	if time.Since(logLimit.window) > time.Minute {
		if logLimit.count > 20 {
			log.Printf("(%d log lines suppressed)", logLimit.count-20)
		}
		logLimit.window, logLimit.count = time.Now(), 0
	}
	logLimit.count++
	if logLimit.count <= 20 {
		log.Printf(format, args...)
	}
}
