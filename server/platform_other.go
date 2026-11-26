//go:build !windows

// Implementação de mentira para rodar/testar a interface no Mac ou Linux: só registra no log.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
)

func setupLogging() { log.SetFlags(log.Ltime) }

func fatal(msg string) {
	log.Fatal(msg)
}

func onFirstRun() {}

func inputMove(dx, dy int)            { log.Printf("[sim] mover %d,%d", dx, dy) }
func inputScroll(x, y int)            { log.Printf("[sim] rolar x=%d y=%d", x, y) }
func inputButton(b string, down bool) { log.Printf("[sim] botão %s down=%v", b, down) }
func inputText(s string)              { log.Printf("[sim] texto %q", s) }
func inputCombo(keys []string) error {
	log.Printf("[sim] teclas %s", strings.Join(keys, "+"))
	return nil
}
func powerAction(a string) error { log.Printf("[sim] energia: %s", a); return nil }

func openTarget(target, args string) error {
	log.Printf("[sim] abrir %s %s", target, args)
	if strings.HasPrefix(target, "http") {
		cmd := "xdg-open"
		if runtime.GOOS == "darwin" {
			cmd = "open"
		}
		return exec.Command(cmd, target).Start()
	}
	return nil
}

func runUI(app *App) {
	fmt.Printf("\nControle Remoto (modo simulação) — página do QR: %s\n", app.PairURL)
	for _, u := range app.Server.pairURLs() {
		fmt.Println("  celular:", u.URL)
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	<-ch
}
