package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const minPasswordLen = 6

// ---------- HTTP protections ----------

// hostOK blocks DNS rebinding: a malicious site open on the PC can only reach the server with its
// own domain in the Host header. Only IPs, "localhost" and the PC's own name are accepted.
func (s *Server) hostOK(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if net.ParseIP(host) != nil || host == "localhost" {
		return true
	}
	name := strings.ToLower(strings.TrimSuffix(s.host, ".local"))
	return name != "" && (host == name || host == name+".local")
}

// sameOrigin: if the browser sent an Origin, it must be the remote's own page.
// Stops other sites from using the victim's browser to send commands (CSRF / cross-site WebSocket).
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // non-browser clients; the token/password is still required
	}
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

func isLoopback(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ---------- Local network only ----------

// netSnapshot caches the PC's adapter subnets and its Tailscale addresses
// (refreshed every 30 s, because networks change and Tailscale can be turned on later).
type netSnapshot struct {
	nets  []*net.IPNet // every subnet of every adapter
	tsIPs []net.IP     // addresses of the Tailscale adapter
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
		ifaces, _ := net.Interfaces()
		for _, iface := range ifaces {
			isTailscale := strings.Contains(strings.ToLower(iface.Name), "tailscale")
			addrs, _ := iface.Addrs()
			for _, a := range addrs {
				n, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				snap.nets = append(snap.nets, n)
				if isTailscale && inTailscaleRange(n.IP) {
					snap.tsIPs = append(snap.tsIPs, n.IP)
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

// remoteAllowed only accepts clients on the home network. This keeps the internet out even if
// the router lets IPv6 through (every device may have a public IPv6 address).
// Allowed: the PC itself, private IPs (192.168.x, 10.x, 172.16-31.x, fc00::/7), link-local,
// and addresses inside the same subnet as one of the PC's adapters.
func remoteAllowed(ip net.IP, nets []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	for _, n := range nets {
		if ones, _ := n.Mask.Size(); ones == 0 {
			continue // never treat "the whole internet" as the local network
		}
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

type access int

const (
	accessDenied    access = iota
	accessLocal            // home network (or the PC itself)
	accessTailscale        // arrived through the encrypted Tailscale tunnel
)

// classify decides how a connection got here. "Via Tailscale" is judged by the PC address the
// connection arrived on (the Tailscale adapter), never by the sender's address: ISPs reuse the
// 100.64.0.0/10 range for carrier-grade NAT, so a 100.x sender alone proves nothing.
func classify(remote, local net.IP, snap netSnapshot, tailscaleOnly bool) access {
	if remote == nil {
		return accessDenied
	}
	if remote.IsLoopback() {
		return accessLocal // the PC itself is always allowed (management page)
	}
	for _, ts := range snap.tsIPs {
		if ts.Equal(local) {
			return accessTailscale
		}
	}
	if tailscaleOnly || !remoteAllowed(remote, snap.nets) {
		return accessDenied
	}
	return accessLocal
}

func remoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(strings.Trim(host, "[]"))
}

func localIP(r *http.Request) net.IP {
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
		return a.IP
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
<title>Controle Remoto</title><body style="margin:0;min-height:100vh;display:grid;place-items:center;background:#09090e;color:#fff;font-family:system-ui,sans-serif;text-align:center;padding:24px">
<div style="max-width:22rem"><div style="font-size:48px">🔒</div><h1 style="font-size:1.4rem">Só pelo Tailscale</h1>
<p style="color:#a0a0b8;line-height:1.5">Este PC só aceita conexões criptografadas. Ligue o Tailscale no celular (mesma conta do PC) e abra o endereço do Tailscale que aparece no QR code do PC.</p></div></body></html>`

func (s *Server) guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remote := remoteIP(r)
		snap := currentNet()
		tsOnly := s.tailscaleOnly()
		acc := classify(remote, localIP(r), snap, tsOnly)
		if acc == accessDenied {
			if tsOnly && remoteAllowed(remote, snap.nets) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, tailscaleOnlyPage)
				return
			}
			log.Printf("rejected: %s is not on the local network", r.RemoteAddr)
			http.Error(w, "só a rede local", http.StatusForbidden)
			return
		}
		if !s.hostOK(r) {
			http.Error(w, "host não permitido", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accessKey{}, acc)))
	})
}

func (s *Server) tailscaleOnly() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.TailscaleOnly
}

// setTailscaleOnly turns plain Wi-Fi access off/on. Turning it on requires Tailscale to be running
// (otherwise every phone would be locked out) and drops connections that aren't encrypted.
func (s *Server) setTailscaleOnly(on bool) error {
	if on && len(currentNet().tsIPs) == 0 {
		return fmt.Errorf("Tailscale não encontrado neste PC")
	}
	s.mu.Lock()
	s.cfg.TailscaleOnly = on
	err := saveConfig(s.cfg)
	var plain []*client
	if on {
		for c := range s.clients {
			if !c.viaTailscale {
				plain = append(plain, c)
			}
		}
	}
	s.mu.Unlock()
	for _, c := range plain {
		c.write(map[string]string{"t": "error", "code": "tailscale-only", "msg": "Este PC agora só aceita conexões pelo Tailscale"})
		c.conn.Close()
	}
	return err
}

// localOnly: the PC itself only. Writes also require same origin and JSON
// (JSON forces a CORS preflight, which is never approved, so other sites can't send it).
func localOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r) {
			http.Error(w, "abra esta página no próprio PC", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			if !sameOrigin(r) || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "requisição recusada", http.StatusForbidden)
				return
			}
		}
		h(w, r)
	}
}

// ---------- Password and devices ----------

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Server) passwordSet() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.PasswordHash != ""
}

func (s *Server) checkPassword(pw string) bool {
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
	s.mu.Lock()
	s.cfg.PasswordHash = string(hash)
	var kicked []string
	if logoutAll {
		for _, d := range s.cfg.Devices {
			kicked = append(kicked, d.ID)
		}
		s.cfg.Devices = []Device{}
	}
	err = saveConfig(s.cfg)
	s.mu.Unlock()
	for _, id := range kicked {
		s.kickDevice(id)
	}
	return err
}

// addDevice registers a new phone and returns its token (handed to the phone once, never stored).
func (s *Server) addDevice(name string) (token string, dev Device, err error) {
	token = newToken()
	now := time.Now()
	dev = Device{ID: newToken()[:12], Name: name, TokenHash: hashToken(token), Created: now, LastSeen: now}
	s.mu.Lock()
	s.cfg.Devices = append(s.cfg.Devices, dev)
	err = saveConfig(s.cfg)
	s.mu.Unlock()
	return token, dev, err
}

// deviceForToken finds the phone that owns the token and updates its "last seen".
func (s *Server) deviceForToken(token string) (Device, bool) {
	if token == "" {
		return Device{}, false
	}
	h := []byte(hashToken(token))
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.cfg.Devices {
		if subtle.ConstantTimeCompare(h, []byte(s.cfg.Devices[i].TokenHash)) == 1 {
			s.cfg.Devices[i].LastSeen = time.Now()
			saveConfig(s.cfg)
			return s.cfg.Devices[i], true
		}
	}
	return Device{}, false
}

func (s *Server) removeDevice(id string) bool {
	s.mu.Lock()
	found := false
	kept := s.cfg.Devices[:0]
	for _, d := range s.cfg.Devices {
		if d.ID == id {
			found = true
			continue
		}
		kept = append(kept, d)
	}
	s.cfg.Devices = kept
	saveConfig(s.cfg)
	s.mu.Unlock()
	if found {
		s.kickDevice(id)
	}
	return found
}

// kickDevice drops the open connections of a removed phone.
func (s *Server) kickDevice(id string) {
	s.mu.Lock()
	var victims []*client
	for c := range s.clients {
		if c.deviceID == id {
			victims = append(victims, c)
		}
	}
	s.mu.Unlock()
	for _, c := range victims {
		c.write(map[string]string{"t": "error", "code": "auth", "msg": "celular removido"})
		c.conn.Close()
	}
}

// ---------- Password attempt limits ----------

// Per device: after 5 wrong passwords, block for 1 min; each further round of 5 doubles it (max 30 min).
// Global: 20 failures in 10 min (from anyone) lock pairing for 10 min, so switching addresses doesn't
// help a guesser. Phones that are already paired keep working.
const (
	globalMaxFails = 20
	globalWindow   = 10 * time.Minute
	globalLock     = 10 * time.Minute
)

type limiter struct {
	mu          sync.Mutex
	state       map[string]*failState
	recent      []time.Time // recent failures from any source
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

func (l *limiter) blocked(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	wait := time.Until(l.globalUntil)
	if st := l.state[key]; st != nil {
		wait = max(wait, time.Until(st.until))
	}
	return max(wait, 0)
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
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
		log.Printf("too many wrong passwords overall: pairing locked for %v", globalLock)
	}
}

func (l *limiter) success(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.state, key)
}
