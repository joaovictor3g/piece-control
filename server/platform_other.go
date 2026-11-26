//go:build !windows

// Fake implementation for running/testing the UI on macOS or Linux: actions are only logged.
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
	fmt.Printf("\nControle Remoto (modo simulação) — página do QR: %s\n", app.PairURL)
	for _, u := range app.Server.pairURLs() {
		fmt.Println("  celular:", u.URL)
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	<-ch
}
