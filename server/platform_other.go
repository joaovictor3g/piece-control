//go:build !windows

// Fake implementation for running/testing the UI on macOS or Linux: actions are only logged.
package main

import (
	"context"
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

func inputMove(dx, dy int)            { log.Printf("[sim] move %d,%d", dx, dy) }
func inputScroll(x, y int)            { log.Printf("[sim] scroll x=%d y=%d", x, y) }
func inputButton(b string, down bool) { log.Printf("[sim] button %s down=%v", b, down) }
func inputText(s string)              { log.Printf("[sim] text %q", s) }
func inputCombo(keys []string) error {
	log.Printf("[sim] keys %s", strings.Join(keys, "+"))
	return nil
}
func powerAction(a string) error { log.Printf("[sim] power: %s", a); return nil }

func openTarget(target, args string) error {
	log.Printf("[sim] open %s %s", target, args)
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
	fmt.Printf("\nPiece Control (modo simulação). Página do PC: aberta no navegador (ou rode com -pair)\n")
	for _, u := range app.Server.pairURLs() {
		fmt.Println("  celular:", u.URL)
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	<-ch
}

// No adapter details outside Windows: LAN detection falls back to adapter names.
func platformAdapterKinds() map[string]adapterKind { return nil }

// maybeRelocate only matters on Windows (moving the .exe out of folders other users can write to).
func maybeRelocate(*Config) bool { return false }

func runTailscale(ctx context.Context, args ...string) ([]byte, error) {
	bin, err := exec.LookPath("tailscale")
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, bin, args...).Output()
}
