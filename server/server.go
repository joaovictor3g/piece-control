package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	qrcode "github.com/skip2/go-qrcode"
)

type Server struct {
	host         string
	limiter      *limiter      // phone pairing attempts
	adminLimiter *limiter      // current-password checks on the PC page (separate: a LAN attacker can't lock it)
	adminKey     string        // per-launch secret for the PC management page
	pwCheck      chan struct{} // allows one bcrypt check at a time
	codes        *codeBook     // single-use pairing codes shown on the PC
	tickets      *ticketBook   // one-time tickets that open the PC page
	failures     failureLog    // recent failed pairing attempts, shown on the PC page

	mu       sync.Mutex // guards cfg, cfgStat, clients and the timer
	cfg      *Config
	cfgStat  fileStamp
	clients  map[*client]bool
	timer    *time.Timer
	timerAt  time.Time
	timerOp  string
	timerDur time.Duration

	pairings atomic.Int64 // phones paired since startup (the PC page celebrates new ones)
}

type client struct {
	conn         *websocket.Conn
	wmu          sync.Mutex
	deviceID     string
	viaTailscale bool
	shortcuts    []Shortcut // snapshot of shortcuts at connect time (indexes match the phone)
}

func (c *client) write(v any) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	c.conn.WriteJSON(v)
}

// Message from the phone. Short field names because the touchpad sends dozens per second.
type inMsg struct {
	T string          `json:"t"`
	X int             `json:"x"`
	Y int             `json:"y"`
	B string          `json:"b"`
	D bool            `json:"d"`
	K json.RawMessage `json:"k"` // string (key) or []string (combo)
	N int             `json:"n"`
	S string          `json:"s"`
	A string          `json:"a"`
}

func NewServer(cfg *Config, adminKey string) *Server {
	host, _ := os.Hostname()
	s := &Server{
		cfg: cfg, host: host, adminKey: adminKey,
		clients: map[*client]bool{}, limiter: newLimiter(), adminLimiter: newLimiter(),
		pwCheck: make(chan struct{}, 1), codes: &codeBook{}, tickets: newTicketBook(),
	}
	s.cfgStat = statConfig()
	return s
}

// ---------- Config: the file on disk is the source of truth ----------

type fileStamp struct {
	mod  time.Time
	size int64
}

func statConfig() fileStamp {
	st, err := os.Stat(configPath())
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{st.ModTime(), st.Size()}
}

// refreshLocked reloads config.json if it was edited by hand, so manual changes (shortcuts,
// removing a phone, tailscaleOnly…) take effect and are never overwritten by stale memory.
// The listening port only changes on restart.
// It returns the open sessions the new file no longer allows (phone removed, Tailscale-only turned
// on…); the caller drops them after releasing the lock.
func (s *Server) refreshLocked() (revoked []*client) {
	st := statConfig()
	if st == s.cfgStat {
		return nil
	}
	fresh, err := readConfigFile()
	if err != nil || fresh == nil {
		if err != nil {
			log.Printf("config.json has an error, keeping the previous settings: %v", err)
		}
		s.cfgStat = st
		return nil
	}
	port := s.cfg.Port
	changed := fresh.normalize()
	fresh.Port = port
	s.cfg, s.cfgStat = fresh, st
	if changed {
		s.saveLocked()
	}
	for c := range s.clients {
		if !s.sessionAllowedLocked(c.deviceID, c.viaTailscale) {
			revoked = append(revoked, c)
		}
	}
	return revoked
}

// sessionAllowedLocked: the device still exists and the current mode still allows its path.
func (s *Server) sessionAllowedLocked(deviceID string, viaTailscale bool) bool {
	if s.cfg.TailscaleOnly && !viaTailscale {
		return false
	}
	for _, d := range s.cfg.Devices {
		if d.ID == deviceID {
			return true
		}
	}
	return false
}

func dropClients(list []*client, code, msg string) {
	for _, c := range list {
		c.write(map[string]string{"t": "error", "code": code, "msg": msg})
		c.conn.Close()
	}
}

func (s *Server) refresh() {
	s.mu.Lock()
	revoked := s.refreshLocked()
	s.mu.Unlock()
	dropClients(revoked, "auth", "celular removido")
}

func (s *Server) saveLocked() error {
	err := writeConfigFile(s.cfg)
	s.cfgStat = statConfig()
	return err
}

// mutate applies a change on top of the latest file contents and saves it if fn reports a change.
func (s *Server) mutate(fn func(cfg *Config) bool) error {
	s.mu.Lock()
	revoked := s.refreshLocked()
	var err error
	if fn(s.cfg) {
		err = s.saveLocked()
	}
	s.mu.Unlock()
	dropClients(revoked, "auth", "celular removido")
	return err
}

func (s *Server) shortcuts() []Shortcut {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Shortcut(nil), s.cfg.Shortcuts...)
}

// ---------- Routes ----------

func (s *Server) Routes() http.Handler {
	sub, err := fs.Sub(webdist, "webdist")
	if err != nil {
		panic(err)
	}
	files := staticFiles(http.FileServerFS(sub))

	mux := http.NewServeMux()
	mux.Handle("/", files)
	mux.HandleFunc("GET /api/ping", s.handlePing)

	// Phone
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("POST /api/devices/pair", s.handlePairDevice)
	mux.HandleFunc("GET /ws", s.handleWS)

	// PC page: the HTML itself is static; every API call needs the per-launch admin key
	mux.HandleFunc("GET /pair", func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/pair.html"
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("POST /api/admin/session", s.handleAdminSession)
	mux.HandleFunc("GET /api/admin/ticket", s.adminOnly(s.handleAdminTicket))
	mux.HandleFunc("GET /api/pair/code", s.adminOnly(s.handlePairCode))
	mux.HandleFunc("GET /api/pair", s.adminOnly(s.handlePairInfo))
	mux.HandleFunc("GET /api/pair/qr", s.adminOnly(s.handlePairQR))
	mux.HandleFunc("GET /api/pair/status", s.adminOnly(s.handlePairStatus))
	mux.HandleFunc("POST /api/password", s.adminOnly(s.handleSetPassword))
	mux.HandleFunc("POST /api/settings", s.adminOnly(s.handleSettings))
	mux.HandleFunc("POST /api/tailscale/refresh", s.adminOnly(func(w http.ResponseWriter, r *http.Request) {
		tailscaleTLS.refresh()
		writeJSON(w, 200, tailscaleTLS.status())
	}))
	mux.HandleFunc("DELETE /api/devices/{id}", s.adminOnly(s.handleRemoveDevice))
	return securityHeaders(s.guard(mux))
}

// staticFiles serves the embedded UI: no directory listings, and HTML is never cached.
func staticFiles(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(v)
}

// ---------- Phone pairing ----------

// handleInfo is public, so the PC's name (often the owner's name) is only revealed to someone holding a
// valid pairing code, i.e. who can see the PC screen.
func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	resp := map[string]any{"passwordSet": s.passwordSet(), "codeValid": false}
	if c := r.URL.Query().Get("c"); c != "" && s.codes.valid(c) {
		resp["host"], resp["codeValid"] = s.host, true
	}
	writeJSON(w, 200, resp)
}

// handlePing identifies this app; with ?n=<nonce> it proves knowledge of this user's admin key, so a
// second launch can tell our own instance from a program squatting the port.
func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	resp := map[string]string{"app": "piece-control"}
	if n := r.URL.Query().Get("n"); n != "" && len(n) <= 64 {
		resp["proof"] = pingProof(s.adminKey, n)
	}
	writeJSON(w, 200, resp)
}

func pathOf(r *http.Request) string {
	if accessOf(r) == accessTailscale {
		return "tailscale"
	}
	return "lan"
}

func (s *Server) handlePairDevice(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeJSON(w, 403, map[string]string{"error": "origem"})
		return
	}
	key := limiterKey(remoteIP(r))
	if wait := s.limiter.blocked(key); wait > 0 { // cheap early exit before reading the body
		writeJSON(w, 429, map[string]any{"error": "tentativas", "retryAfter": int(wait.Seconds()) + 1})
		return
	}
	var body struct{ Name, Password, PublicKey, KeyType, Code string }
	if err := readJSON(w, r, &body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "pedido inválido"})
		return
	}
	if body.KeyType == "" {
		body.KeyType = keyEd25519
	}
	if !validPublicKey(body.KeyType, body.PublicKey) {
		writeJSON(w, 400, map[string]string{"error": "chave do celular inválida"})
		return
	}
	if !s.passwordSet() {
		writeJSON(w, 409, map[string]string{"error": "sem-senha"})
		return
	}
	// Count the attempt before checking anything, atomically: requests held open and released
	// together can't get more guesses than the limit.
	if wait := s.limiter.begin(key); wait > 0 {
		writeJSON(w, 429, map[string]any{"error": "tentativas", "retryAfter": int(wait.Seconds()) + 1})
		return
	}
	// A valid code from the PC screen comes first: without it no password is even checked.
	if !s.codes.valid(body.Code) {
		s.failures.add(key, "código")
		logLimited("invalid pairing code from %s", key)
		writeJSON(w, 403, map[string]string{"error": "codigo"})
		return
	}
	passwordOK := s.checkPassword(r.Context(), body.Password)
	if !s.codes.redeem(body.Code, passwordOK) && passwordOK {
		// the code expired or was used while we were checking the password
		writeJSON(w, 403, map[string]string{"error": "codigo"})
		return
	}
	if !passwordOK {
		s.failures.add(key, "senha")
		logLimited("wrong password from %s", key)
		resp := map[string]any{"error": "senha"}
		if wait := s.limiter.blocked(key); wait > 0 {
			resp["retryAfter"] = int(wait.Seconds()) + 1
		}
		writeJSON(w, 401, resp)
		return
	}
	s.limiter.success(key)

	path := pathOf(r)
	name := cleanName(body.Name)
	// The phone stores its key per address, so pairing over Tailscale is a separate entry: label it.
	if path == "tailscale" && !strings.Contains(strings.ToLower(name), "tailscale") {
		name += " · Tailscale"
	}
	dev, err := s.addDevice(name, body.KeyType, body.PublicKey, path)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	s.pairings.Add(1)
	log.Printf("phone paired: %q (%s, %s)", dev.Name, key, path)
	writeJSON(w, 200, map[string]string{"id": dev.ID})
}

// ---------- PC page ----------

type pairURL struct {
	IP   string `json:"ip"`
	URL  string `json:"url"`
	Kind string `json:"kind"` // "tailscale-https", "tailscale" (encrypted tunnel) or "lan"
}

// The QR only carries the PC's address; whoever scans it still needs the password.
// Tailscale addresses come first (encrypted); Wi-Fi ones are left out in "Tailscale only" mode.
func (s *Server) pairURLs() []pairURL {
	out := []pairURL{}
	port := s.port()
	if name := tailscaleTLS.host(); name != "" && len(currentNet().tsIPs) > 0 {
		out = append(out, pairURL{IP: name, URL: fmt.Sprintf("https://%s:%d/", name, port+1), Kind: "tailscale-https"})
	}
	for _, ip := range currentNet().tsIPs {
		if v4 := ip.To4(); v4 != nil {
			out = append(out, pairURL{IP: v4.String(), URL: fmt.Sprintf("http://%s:%d/", v4, port), Kind: "tailscale"})
		}
	}
	if !s.tailscaleOnly() {
		for _, ip := range lanIPs() {
			out = append(out, pairURL{IP: ip, URL: fmt.Sprintf("http://%s:%d/", ip, port), Kind: "lan"})
		}
	}
	return out
}

func (s *Server) port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Port
}

type deviceView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen"`
	Online   bool      `json:"online"`
}

func (s *Server) devicesView() []deviceView {
	s.mu.Lock()
	defer s.mu.Unlock()
	online := map[string]bool{}
	for c := range s.clients {
		online[c.deviceID] = true
	}
	out := make([]deviceView, 0, len(s.cfg.Devices))
	for _, d := range s.cfg.Devices {
		out = append(out, deviceView{ID: d.ID, Name: d.Name, Path: d.Path, Created: d.Created, LastSeen: d.LastSeen, Online: online[d.ID]})
	}
	return out
}

func (s *Server) handlePairInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"host":             s.host,
		"version":          version,
		"port":             s.port(),
		"urls":             s.pairURLs(),
		"passwordSet":      s.passwordSet(),
		"passwordOutdated": s.passwordOutdated(),
		"minPasswordLen":   minPasswordLen,
		"devices":          s.devicesView(),
		"tailscale": map[string]any{
			"detected": len(currentNet().tsIPs) > 0,
			"only":     s.tailscaleOnly(),
			"https":    tailscaleTLS.status(),
		},
		"failures": s.failures.recent(),
	})
}

// handleAdminSession trades a one-time ticket (from the tray) for this launch's admin key.
// Only from the PC itself, on localhost, from the page's own origin.
func (s *Server) handleAdminSession(w http.ResponseWriter, r *http.Request) {
	host := hostOnly(r.Host)
	if !remoteIP(r).IsLoopback() || (host != "localhost" && host != "127.0.0.1" && host != "::1") ||
		r.Header.Get("Origin") == "" || !sameOrigin(r) || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeJSON(w, 403, map[string]string{"error": "requisição recusada"})
		return
	}
	var body struct{ Ticket string }
	if readJSON(w, r, &body) != nil || !s.tickets.redeem(body.Ticket) {
		writeJSON(w, 401, map[string]string{"error": "admin"})
		return
	}
	writeJSON(w, 200, map[string]string{"key": s.adminKey})
}

func (s *Server) handleAdminTicket(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"ticket": s.tickets.issue()})
}

func (s *Server) handlePairCode(w http.ResponseWriter, r *http.Request) {
	code, expires := s.codes.current()
	writeJSON(w, 200, map[string]any{"code": code, "display": formatCode(code), "expires": expires})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TailscaleOnly bool `json:"tailscaleOnly"`
	}
	if err := readJSON(w, r, &body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "pedido inválido"})
		return
	}
	if err := s.setTailscaleOnly(body.TailscaleOnly); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("tailscale-only mode: %v", body.TailscaleOnly)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handlePairQR returns the QR code matrix; the page draws it as SVG (rounded dots + logo in the middle).
// High error correction so the center logo doesn't hurt scanning.
func (s *Server) handlePairQR(w http.ResponseWriter, r *http.Request) {
	urls := s.pairURLs()
	i, _ := strconv.Atoi(r.URL.Query().Get("i"))
	code := normalizeCode(r.URL.Query().Get("c"))
	if i < 0 || i >= len(urls) || !s.codes.valid(code) {
		http.NotFound(w, r)
		return
	}
	q, err := qrcode.New(urls[i].URL+"#c="+code, qrcode.High)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	q.DisableBorder = true
	bitmap := q.Bitmap()
	rows := make([]string, len(bitmap))
	for y, row := range bitmap {
		b := make([]byte, len(row))
		for x, on := range row {
			b[x] = '0'
			if on {
				b[x] = '1'
			}
		}
		rows[y] = string(b)
	}
	writeJSON(w, 200, map[string]any{"rows": rows, "url": urls[i].URL})
}

func (s *Server) handlePairStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	n := len(s.clients)
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"clients": n, "pairings": s.pairings.Load(), "devices": s.devicesView(), "failures": s.failures.recent()})
}

// handleSetPassword creates the password (first run) or changes it, which requires the current one.
func (s *Server) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Current   string `json:"current"`
		Password  string `json:"password"`
		LogoutAll bool   `json:"logoutAll"`
	}
	if err := readJSON(w, r, &body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "pedido inválido"})
		return
	}
	if s.passwordSet() {
		key := "admin"
		if wait := s.adminLimiter.begin(key); wait > 0 {
			writeJSON(w, 429, map[string]any{"error": fmt.Sprintf("muitas tentativas, espere %d s", int(wait.Seconds())+1)})
			return
		}
		if !s.checkPassword(r.Context(), body.Current) {
			writeJSON(w, 400, map[string]string{"error": "a senha atual está errada"})
			return
		}
		s.adminLimiter.success(key)
	}
	if err := validatePassword(body.Password); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if err := s.setPassword(body.Password, body.LogoutAll); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("remote password set (disconnect all: %v)", body.LogoutAll)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleRemoveDevice(w http.ResponseWriter, r *http.Request) {
	if !s.removeDevice(r.PathValue("id")) {
		writeJSON(w, 404, map[string]string{"error": "celular não encontrado"})
		return
	}
	log.Printf("phone removed: %s", r.PathValue("id"))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- WebSocket ----------

var upgrader = websocket.Upgrader{
	// Only the remote's own page may open the WebSocket (blocks third-party sites).
	CheckOrigin:      sameOrigin,
	HandshakeTimeout: 10 * time.Second,
}

const (
	authTimeout = 10 * time.Second
	idleTimeout = 60 * time.Second // phones ping every 15 s
)

// handleWS authenticates with a challenge: the server sends a random nonce, the phone signs it with
// its private key. Nothing reusable crosses the network, so sniffing the Wi-Fi doesn't help.
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(64 * 1024)
	c := &client{conn: conn}
	path := pathOf(r)

	nonce := make([]byte, 32)
	rand.Read(nonce)
	challenge := base64.StdEncoding.EncodeToString(nonce)
	c.write(map[string]string{"t": "challenge", "nonce": challenge})

	conn.SetReadDeadline(time.Now().Add(authTimeout))
	var auth struct{ T, ID, Sig string }
	if err := conn.ReadJSON(&auth); err != nil || auth.T != "auth" {
		return
	}
	dev, ok := s.authenticate(auth.ID, auth.Sig, challenge, path)
	if !ok {
		logLimited("connection refused from %s: phone not paired (or paired over another path)", r.RemoteAddr)
		c.write(map[string]string{"t": "error", "code": "auth", "msg": "celular não pareado"})
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "auth"), time.Now().Add(time.Second))
		return
	}
	c.deviceID = dev.ID
	c.viaTailscale = path == "tailscale"
	c.shortcuts = s.shortcuts()

	// Register under the lock and re-check: a removal that happened after authenticate() but before
	// registration would otherwise miss this session.
	s.mu.Lock()
	if !s.sessionAllowedLocked(dev.ID, c.viaTailscale) {
		s.mu.Unlock()
		c.write(map[string]string{"t": "error", "code": "auth", "msg": "celular removido"})
		return
	}
	s.clients[c] = true
	s.mu.Unlock()
	log.Printf("connected: %q (%s, %s)", dev.Name, r.RemoteAddr, path)
	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		s.mu.Unlock()
		log.Printf("disconnected: %q", dev.Name)
	}()

	apps := make([]map[string]string, len(c.shortcuts))
	for i, sc := range c.shortcuts {
		apps[i] = map[string]string{"name": sc.Name, "target": sc.Target, "icon": sc.Icon}
	}
	c.write(map[string]any{"t": "hello", "host": s.host, "device": dev.Name, "encrypted": c.viaTailscale, "apps": apps, "timer": s.timerState()})

	for {
		conn.SetReadDeadline(time.Now().Add(idleTimeout))
		var m inMsg
		if err := conn.ReadJSON(&m); err != nil {
			return
		}
		if m.T == "forget" { // "Esquecer este PC" on the phone revokes its key here too
			log.Printf("phone forgot this PC: %q", dev.Name)
			s.removeDevice(dev.ID)
			return
		}
		if err := s.handle(c, m); err != nil {
			log.Printf("error in %q: %v", m.T, err)
			c.write(map[string]string{"t": "error", "code": "action", "msg": err.Error()})
		}
	}
}

func (s *Server) handle(c *client, m inMsg) error {
	switch m.T {
	case "move":
		inputMove(m.X, m.Y)
	case "scroll":
		inputScroll(m.X, m.Y)
	case "btn":
		inputButton(m.B, m.D)
	case "click":
		inputButton(m.B, true)
		inputButton(m.B, false)
	case "text":
		inputText(m.S)
	case "key":
		var k string
		if err := json.Unmarshal(m.K, &k); err != nil {
			return err
		}
		for range max(1, min(m.N, 500)) {
			if err := inputCombo([]string{k}); err != nil {
				return err
			}
		}
	case "combo":
		var keys []string
		if err := json.Unmarshal(m.K, &keys); err != nil {
			return err
		}
		return inputCombo(keys)
	case "open":
		u, err := url.Parse(m.S)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("endereço inválido")
		}
		return openTarget(u.String(), "")
	case "app":
		if m.N < 0 || m.N >= len(c.shortcuts) {
			return fmt.Errorf("atalho inexistente")
		}
		sc := c.shortcuts[m.N]
		return openTarget(sc.Target, sc.Args)
	case "power":
		log.Printf("power: %s", m.A)
		return powerAction(m.A)
	case "timer":
		return s.setTimer(m.A, m.N)
	case "ping":
		c.write(map[string]string{"t": "pong"})
	default:
		return fmt.Errorf("comando desconhecido: %s", m.T)
	}
	return nil
}

// ---------- Sleep timer ----------

func (s *Server) timerState() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil {
		return nil
	}
	return map[string]any{"action": s.timerOp, "remainingMs": time.Until(s.timerAt).Milliseconds(), "totalMs": s.timerDur.Milliseconds()}
}

func (s *Server) setTimer(action string, minutes int) error {
	if minutes > 0 && action != "shutdown" && action != "sleep" {
		return fmt.Errorf("ação de timer inválida")
	}
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if minutes > 0 {
		d := time.Duration(min(minutes, 24*60)) * time.Minute
		s.timerOp, s.timerAt, s.timerDur = action, time.Now().Add(d), d
		var t *time.Timer
		t = time.AfterFunc(d, func() {
			s.mu.Lock()
			if s.timer != t { // cancelled or replaced in the meantime
				s.mu.Unlock()
				return
			}
			s.timer = nil
			s.mu.Unlock()
			s.broadcastTimer()
			log.Printf("timer fired: %s", action)
			if err := powerAction(action); err != nil {
				log.Printf("timer: %v", err)
			}
		})
		s.timer = t
		log.Printf("timer: %s in %d min", action, minutes)
	} else {
		log.Printf("timer cancelled")
	}
	s.mu.Unlock()
	s.broadcastTimer()
	return nil
}

func (s *Server) broadcastTimer() {
	msg := map[string]any{"t": "timer", "timer": s.timerState()}
	s.mu.Lock()
	clients := make([]*client, 0, len(s.clients))
	for c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.Unlock()
	for _, c := range clients {
		c.write(msg)
	}
}
