// Controle Remoto: transforma o celular em mouse, teclado e controle de mídia/energia do PC.
// O servidor serve uma página web (embutida no .exe) e recebe comandos por WebSocket na rede local.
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

// version é preenchida no build de release (-ldflags "-X main.version=v1.0.N").
var version = "dev"

type App struct {
	Cfg     *Config
	Server  *Server
	PairURL string
}

func main() {
	pair := flag.Bool("pair", false, "abre a página do QR code ao iniciar")
	writeIcon := flag.String("write-icon", "", "só grava o ícone .ico nesse caminho (usado pelo build)")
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
		// Já tem um Controle Remoto rodando? Então só mostra o QR code dele.
		if alreadyRunning(cfg.Port) {
			openTarget(pairURL, "")
			return
		}
		fatal(fmt.Sprintf("A porta %d está ocupada por outro programa.\nMude \"port\" em %s.", cfg.Port, configPath()))
	}

	srv := NewServer(cfg)
	go func() {
		log.Printf("Controle Remoto %s ouvindo na porta %d — %v", version, cfg.Port, lanIPs())
		if err := http.Serve(ln, srv.Routes()); err != nil {
			fatal(err.Error())
		}
	}()

	if firstRun {
		onFirstRun()
	}
	// Sem senha definida nenhum celular consegue parear: abre a página para criar a senha.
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
