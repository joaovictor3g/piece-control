package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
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

// ---------- Proteções HTTP ----------

// hostOK barra DNS rebinding: um site malicioso aberto no PC só alcança o servidor usando o
// próprio domínio dele no Host. Aceitamos apenas IPs, "localhost" e o nome do PC.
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

// sameOrigin: se o navegador mandou Origin, ele tem que ser a própria página do controle.
// Impede que outro site use o navegador da vítima para mandar comandos (CSRF / WebSocket cross-site).
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // clientes que não são navegador; o token/senha continuam obrigatórios
	}
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

func isLoopback(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ---------- Só a rede local ----------

// localNets guarda as sub-redes das placas de rede do PC (atualizado a cada 30 s, a rede pode mudar).
var localNets struct {
	sync.Mutex
	nets    []*net.IPNet
	fetched time.Time
}

func currentLocalNets() []*net.IPNet {
	localNets.Lock()
	defer localNets.Unlock()
	if time.Since(localNets.fetched) > 30*time.Second {
		localNets.nets = nil
		addrs, _ := net.InterfaceAddrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				localNets.nets = append(localNets.nets, n)
			}
		}
		localNets.fetched = time.Now()
	}
	return localNets.nets
}

// remoteAllowed: só aceita quem está na rede de casa. Isso fecha a porta para a internet mesmo que
// o roteador deixe passar IPv6 (cada aparelho pode ter um IPv6 público).
// Vale: o próprio PC, IPs privados (192.168.x, 10.x, 172.16-31.x, fc00::/7), link-local
// e endereços dentro da mesma sub-rede de alguma placa do PC.
func remoteAllowed(ip net.IP, nets []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	for _, n := range nets {
		if ones, _ := n.Mask.Size(); ones == 0 {
			continue // nunca tratar "a internet inteira" como rede local
		}
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func remoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(strings.Trim(host, "[]"))
}

func (s *Server) guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ip := remoteIP(r); !remoteAllowed(ip, currentLocalNets()) {
			log.Printf("recusado: %s não é da rede local", r.RemoteAddr)
			http.Error(w, "só a rede local", http.StatusForbidden)
			return
		}
		if !s.hostOK(r) {
			http.Error(w, "host não permitido", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// localOnly: só o próprio PC. Para escrita, exige ainda mesma origem e JSON
// (JSON força preflight de CORS, que nunca autorizamos, então outro site não consegue enviar).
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

// ---------- Senha e dispositivos ----------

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

// addDevice cria um celular novo e devolve o token (mostrado uma única vez, ao celular).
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

// deviceForToken acha o celular dono do token e atualiza o "visto por último".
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

// kickDevice derruba as conexões abertas de um celular removido.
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

// ---------- Limite de tentativas de senha ----------

// Por aparelho: depois de 5 senhas erradas, bloqueia 1 min; cada nova rodada de 5 dobra (até 30 min).
// Global: 20 erros em 10 min (somando todo mundo) travam o pareamento por 10 min, então trocar de
// endereço não ajuda a chutar senha. Celulares já pareados continuam funcionando normalmente.
const (
	globalMaxFails = 20
	globalWindow   = 10 * time.Minute
	globalLock     = 10 * time.Minute
)

type limiter struct {
	mu          sync.Mutex
	state       map[string]*failState
	recent      []time.Time // erros recentes de qualquer origem
	globalUntil time.Time
}

type failState struct {
	fails int
	until time.Time
}

func newLimiter() *limiter { return &limiter{state: map[string]*failState{}} }

// limiterKey agrupa IPv6 por /64: um aparelho pode gerar quantos endereços quiser dentro da própria rede.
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
		log.Printf("muitas senhas erradas no total: pareamento travado por %v", globalLock)
	}
}

func (l *limiter) success(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.state, key)
}
