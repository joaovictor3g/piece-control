// Piece Control turns a phone into a mouse, keyboard and media/power remote for a Windows PC.
// The server hosts a web page (embedded in the .exe) and receives commands over WebSocket on the LAN.
package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

//go:embed all:webdist
var webdist embed.FS

// version is set by release builds (-ldflags "-X main.version=v1.0.N").
var version = "dev"

type App struct {
	Cfg    *Config
	Server *Server
	// OpenPage opens the PC management page (fragment e.g. "#devices") with a fresh one-time ticket.
	OpenPage func(fragment string)
}

const (
	maxConnsPerIP = 32
	maxConnsTotal = 256
)

func main() {
	pair := flag.Bool("pair", false, "open the QR code page on startup")
	writeIcon := flag.String("write-icon", "", "only write the .ico icon to this path (used by the build)")
	flag.Parse()
	if *writeIcon != "" {
		if err := os.WriteFile(*writeIcon, iconICO(), 0o644); err != nil {
			log.Fatal(err)
		}
		return
	}

	migrateConfigDir()
	setupLogging()

	cfg, firstRun, err := loadConfig()
	if err != nil {
		fatal(fmt.Sprintf("Não consegui ler a configuração em %s:\n%v", configPath(), err))
	}
	// Running from a folder other users can write to? Offer to move to a safe place (Windows).
	if relocated := maybeRelocate(cfg); relocated {
		return
	}

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		// Our own instance already running? It must prove it knows this user's key (another user's
		// program could be squatting the port).
		if openRunningInstance(cfg.Port) {
			return
		}
		fatal(fmt.Sprintf("A porta %d está ocupada por outro programa (ou pelo Piece Control de outro usuário).\nMude \"port\" em %s.", cfg.Port, configPath()))
	}

	// Per-launch secret for the management page, saved where only this Windows user can read it.
	adminKey := randomString(24)
	if err := os.WriteFile(adminKeyPath(), []byte(adminKey), 0o600); err != nil {
		log.Printf("admin key: %v", err)
	}

	srv := NewServer(cfg, adminKey)
	openPage := func(fragment string) {
		openTarget(fmt.Sprintf("http://localhost:%d/pair?t=%s%s", cfg.Port, srv.tickets.issue(), fragment), "")
	}
	handler := srv.Routes()
	newHTTPServer := func() *http.Server {
		return &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second, // WebSockets manage their own deadlines after the upgrade
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    16 << 10,
		}
	}
	go func() {
		log.Printf("Piece Control %s listening on port %d — %v", version, cfg.Port, lanIPs())
		if err := newHTTPServer().Serve(newLimitListener(ln, maxConnsPerIP, maxConnsTotal)); err != nil {
			fatal(err.Error())
		}
	}()

	// HTTPS over Tailscale on port+1 (only works once Tailscale hands us a certificate).
	if tlsLn, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port+1)); err == nil {
		go tailscaleTLS.keepFresh()
		go func() {
			l := tls.NewListener(newLimitListener(tlsLn, maxConnsPerIP, maxConnsTotal), tailscaleTLS.tlsConfig())
			if err := newHTTPServer().Serve(l); err != nil {
				log.Printf("https: %v", err)
			}
		}()
	} else {
		log.Printf("https port %d unavailable: %v", cfg.Port+1, err)
	}

	if firstRun {
		onFirstRun()
	}
	// Without a password no phone can pair: open the page to create one.
	if firstRun || *pair || cfg.PasswordHash == "" {
		openPage("")
	}

	runUI(&App{Cfg: cfg, Server: srv, OpenPage: openPage})
}

func adminKeyPath() string { return filepath.Join(configDir(), "admin.key") }

// openRunningInstance checks that the program on our port is OUR instance (it must answer an HMAC
// challenge with this user's admin key), then asks it for a one-time ticket and opens its page.
func openRunningInstance(port int) bool {
	keyBytes, err := os.ReadFile(adminKeyPath())
	if err != nil {
		return false
	}
	key := string(keyBytes)
	nonce := make([]byte, 16)
	rand.Read(nonce)
	n := hex.EncodeToString(nonce)

	c := http.Client{Timeout: 2 * time.Second}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping?n=%s", port, n))
	if err != nil {
		return false
	}
	var ping struct{ App, Proof string }
	json.NewDecoder(res.Body).Decode(&ping)
	res.Body.Close()
	if ping.App != "piece-control" || !hmac.Equal([]byte(ping.Proof), []byte(pingProof(key, n))) {
		return false
	}

	req, _ := http.NewRequest("GET", fmt.Sprintf("http://localhost:%d/api/admin/ticket", port), nil)
	req.Header.Set("X-Admin-Key", key)
	res, err = c.Do(req)
	if err != nil {
		return true // it's ours, just couldn't open the page
	}
	var t struct{ Ticket string }
	json.NewDecoder(res.Body).Decode(&t)
	res.Body.Close()
	if t.Ticket != "" {
		openTarget(fmt.Sprintf("http://localhost:%d/pair?t=%s", port, t.Ticket), "")
	}
	return true
}

func pingProof(adminKey, nonce string) string {
	m := hmac.New(sha256.New, []byte(adminKey))
	m.Write([]byte("piece-control/ping:" + nonce))
	return hex.EncodeToString(m.Sum(nil))
}
