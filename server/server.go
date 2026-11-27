package main

import (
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
	cfg     *Config
	host    string
	limiter *limiter

	mu       sync.Mutex // guards cfg, clients and the timer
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

func NewServer(cfg *Config) *Server {
	host, _ := os.Hostname()
	return &Server{cfg: cfg, host: host, clients: map[*client]bool{}, limiter: newLimiter()}
}

func (s *Server) Routes() http.Handler {
	sub, err := fs.Sub(webdist, "webdist")
	if err != nil {
		panic(err)
	}
	files := noCacheHTML(http.FileServerFS(sub))

	mux := http.NewServeMux()
	mux.Handle("/", files)
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "controle-remoto") })

	// Phone
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("POST /api/devices/pair", s.handlePairDevice)
	mux.HandleFunc("GET /ws", s.handleWS)

	// PC page (only on the PC itself)
	mux.HandleFunc("GET /pair", localOnly(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/pair.html"
		files.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /api/pair", localOnly(s.handlePairInfo))
	mux.HandleFunc("GET /api/pair/qr", localOnly(s.handlePairQR))
	mux.HandleFunc("GET /api/pair/status", localOnly(s.handlePairStatus))
	mux.HandleFunc("POST /api/password", localOnly(s.handleSetPassword))
	mux.HandleFunc("POST /api/settings", localOnly(s.handleSettings))
	mux.HandleFunc("DELETE /api/devices/{id}", localOnly(s.handleRemoveDevice))
	return s.guard(mux)
}

func noCacheHTML(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8*1024)).Decode(v)
}

// shortcuts re-reads config.json on every connection, so editing shortcuts needs no restart.
func (s *Server) shortcuts() []Shortcut {
	if data, err := os.ReadFile(configPath()); err == nil {
		var fresh Config
		if json.Unmarshal(data, &fresh) == nil && fresh.Shortcuts != nil {
			return fresh.Shortcuts
		}
	}
	return s.cfg.Shortcuts
}

// ---------- Phone pairing ----------

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"host": s.host, "passwordSet": s.passwordSet()})
}

func (s *Server) handlePairDevice(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeJSON(w, 403, map[string]string{"error": "origem"})
		return
	}
	ip := limiterKey(remoteIP(r))
	if wait := s.limiter.blocked(ip); wait > 0 {
		writeJSON(w, 429, map[string]any{"error": "tentativas", "retryAfter": int(wait.Seconds()) + 1})
		return
	}
	var body struct{ Name, Password string }
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "pedido inválido"})
		return
	}
	if !s.passwordSet() {
		writeJSON(w, 409, map[string]string{"error": "sem-senha"})
		return
	}
	if !s.checkPassword(body.Password) {
		s.limiter.fail(ip)
		log.Printf("wrong password from %s", ip)
		resp := map[string]any{"error": "senha"}
		if wait := s.limiter.blocked(ip); wait > 0 {
			resp["retryAfter"] = int(wait.Seconds()) + 1
		}
		writeJSON(w, 401, resp)
		return
	}
	s.limiter.success(ip)

	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = "Celular"
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}
	// The phone stores its key per address, so pairing over Tailscale is a separate entry: label it.
	if accessOf(r) == accessTailscale && !strings.Contains(strings.ToLower(name), "tailscale") {
		name += " · Tailscale"
	}
	token, dev, err := s.addDevice(name)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	s.pairings.Add(1)
	log.Printf("phone paired: %q (%s)", dev.Name, ip)
	writeJSON(w, 200, map[string]string{"token": token, "id": dev.ID})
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
	for _, ip := range currentNet().tsIPs {
		if v4 := ip.To4(); v4 != nil {
			out = append(out, pairURL{IP: v4.String(), URL: fmt.Sprintf("http://%s:%d/", v4, s.cfg.Port), Kind: "tailscale"})
		}
	}
	if !s.tailscaleOnly() {
		for _, ip := range lanIPs() {
			out = append(out, pairURL{IP: ip, URL: fmt.Sprintf("http://%s:%d/", ip, s.cfg.Port), Kind: "lan"})
		}
	}
	return out
}

type deviceView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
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
		out = append(out, deviceView{ID: d.ID, Name: d.Name, Created: d.Created, LastSeen: d.LastSeen, Online: online[d.ID]})
	}
	return out
}

func (s *Server) handlePairInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"host":        s.host,
		"version":     version,
		"port":        s.cfg.Port,
		"urls":        s.pairURLs(),
		"passwordSet": s.passwordSet(),
		"devices":     s.devicesView(),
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
	if err := readJSON(r, &body); err != nil {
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

func (s *Server) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password  string `json:"password"`
		LogoutAll bool   `json:"logoutAll"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "pedido inválido"})
		return
	}
	if len([]rune(body.Password)) < minPasswordLen {
		writeJSON(w, 400, map[string]string{"error": fmt.Sprintf("a senha precisa ter pelo menos %d caracteres", minPasswordLen)})
		return
	}
	if len(body.Password) > 72 { // bcrypt's limit
		writeJSON(w, 400, map[string]string{"error": "senha longa demais"})
		return
	}
	if err := s.setPassword(body.Password, body.LogoutAll); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("remote password changed (disconnect all: %v)", body.LogoutAll)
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
	CheckOrigin: sameOrigin,
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	c := &client{conn: conn, shortcuts: s.shortcuts()}

	dev, ok := s.deviceForToken(r.URL.Query().Get("token"))
	if !ok {
		log.Printf("connection refused from %s: phone not paired", r.RemoteAddr)
		c.write(map[string]string{"t": "error", "code": "auth", "msg": "celular não pareado"})
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "auth"), time.Now().Add(time.Second))
		return
	}
	c.deviceID = dev.ID
	c.viaTailscale = accessOf(r) == accessTailscale

	log.Printf("connected: %q (%s, tailscale: %v)", dev.Name, r.RemoteAddr, c.viaTailscale)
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

	conn.SetReadLimit(64 * 1024)
	for {
		var m inMsg
		if err := conn.ReadJSON(&m); err != nil {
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
