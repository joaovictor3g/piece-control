// Controle Remoto turns a phone into a mouse, keyboard and media/power remote for a Windows PC.
// The server hosts a web page (embedded in the .exe) and receives commands over WebSocket on the LAN.
package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed all:webdist
var webdist embed.FS

// version is set by release builds (-ldflags "-X main.version=v1.0.N").
var version = "dev"

type App struct {
	Cfg     *Config
	Server  *Server
	PairURL string
}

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

	setupLogging()

	cfg, firstRun, err := loadConfig()
	if err != nil {
		fatal(fmt.Sprintf("Não consegui ler a configuração em %s:\n%v", configPath(), err))
	}
	pairURL := fmt.Sprintf("http://localhost:%d/pair", cfg.Port)

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		// Another instance already running? Just show its QR code page.
		if alreadyRunning(cfg.Port) {
			openTarget(pairURL, "")
			return
		}
		fatal(fmt.Sprintf("A porta %d está ocupada por outro programa.\nMude \"port\" em %s.", cfg.Port, configPath()))
	}

	srv := NewServer(cfg)
	go func() {
		log.Printf("Controle Remoto %s listening on port %d — %v", version, cfg.Port, lanIPs())
		if err := http.Serve(ln, srv.Routes()); err != nil {
			fatal(err.Error())
		}
	}()

	if firstRun {
		onFirstRun()
	}
	// Without a password no phone can pair: open the page to create one.
	if firstRun || *pair || cfg.PasswordHash == "" {
		openTarget(pairURL, "")
	}

	runUI(&App{Cfg: cfg, Server: srv, PairURL: pairURL})
}

func alreadyRunning(port int) bool {
	c := http.Client{Timeout: time.Second}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
	if err != nil {
		return false
	}
	defer res.Body.Close()
	buf := make([]byte, 32)
	n, _ := res.Body.Read(buf)
	return string(buf[:n]) == "controle-remoto"
}
