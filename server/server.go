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
	host     string
	limiter  *limiter
	adminKey string        // per-launch secret for the PC management page
	pwCheck  chan struct{} // allows one bcrypt check at a time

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
		clients: map[*client]bool{}, limiter: newLimiter(), pwCheck: make(chan struct{}, 1),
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
func (s *Server) refreshLocked() {
	st := statConfig()
	if st == s.cfgStat {
		return
	}
	fresh, err := readConfigFile()
	if err != nil || fresh == nil {
		if err != nil {
			log.Printf("config.json has an error, keeping the previous settings: %v", err)
		}
		s.cfgStat = st
		return
	}
	port := s.cfg.Port
	changed := fresh.normalize()
	fresh.Port = port
	s.cfg, s.cfgStat = fresh, st
	if changed {
		s.saveLocked()
	}
}

func (s *Server) refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked()
}

func (s *Server) saveLocked() error {
	err := writeConfigFile(s.cfg)
	s.cfgStat = statConfig()
	return err
}

// mutate applies a change on top of the latest file contents and saves it if fn reports a change.
func (s *Server) mutate(fn func(cfg *Config) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked()
	if !fn(s.cfg) {
		return nil
	}
	return s.saveLocked()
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
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "controle-remoto") })

	// Phone
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("POST /api/devices/pair", s.handlePairDevice)
	mux.HandleFunc("GET /ws", s.handleWS)

	// PC page: the HTML itself is static; every API call needs the per-launch admin key
	mux.HandleFunc("GET /pair", func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/pair.html"
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /api/pair", s.adminOnly(s.handlePairInfo))
	mux.HandleFunc("GET /api/pair/qr", s.adminOnly(s.handlePairQR))
	mux.HandleFunc("GET /api/pair/status", s.adminOnly(s.handlePairStatus))
	mux.HandleFunc("POST /api/password", s.adminOnly(s.handleSetPassword))
	mux.HandleFunc("POST /api/settings", s.adminOnly(s.handleSettings))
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

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"host": s.host, "passwordSet": s.passwordSet()})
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
	var body struct{ Name, Password, PublicKey string }
	if err := readJSON(w, r, &body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "pedido inválido"})
		return
	}
	if _, ok := parsePublicKey(body.PublicKey); !ok {
		writeJSON(w, 400, map[string]string{"error": "chave do celular inválida"})
		return
	}
	if !s.passwordSet() {
		writeJSON(w, 409, map[string]string{"error": "sem-senha"})
		return
	}
	// Count the attempt before checking the password, atomically: requests held open and released
	// together can't get more guesses than the limit.
	if wait := s.limiter.begin(key); wait > 0 {
		writeJSON(w, 429, map[string]any{"error": "tentativas", "retryAfter": int(wait.Seconds()) + 1})
		return
	}
	if !s.checkPassword(r.Context(), body.Password) {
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
	dev, err := s.addDevice(name, body.PublicKey, path)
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
	Kind string `json:"kind"` // "tailscale" (encrypted) or "lan"
}

// The QR only carries the PC's address; whoever scans it still needs the password.
// Tailscale addresses come first (encrypted); Wi-Fi ones are left out in "Tailscale only" mode.
func (s *Server) pairURLs() []pairURL {
	out := []pairURL{}
	port := s.port()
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
		},
	})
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
	if i < 0 || i >= len(urls) {
		http.NotFound(w, r)
		return
	}
	q, err := qrcode.New(urls[i].URL, qrcode.High)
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
	writeJSON(w, 200, map[string]any{"clients": n, "pairings": s.pairings.Load(), "devices": s.devicesView()})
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
		if wait := s.limiter.begin(key); wait > 0 {
			writeJSON(w, 429, map[string]any{"error": fmt.Sprintf("muitas tentativas, espere %d s", int(wait.Seconds())+1)})
			return
		}
		if !s.checkPassword(r.Context(), body.Current) {
			writeJSON(w, 400, map[string]string{"error": "a senha atual está errada"})
			return
		}
		s.limiter.success(key)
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

	log.Printf("connected: %q (%s, %s)", dev.Name, r.RemoteAddr, path)
	s.mu.Lock()
	s.clients[c] = true
	s.mu.Unlock()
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
