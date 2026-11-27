package main

import (
	"crypto/rand"
	"crypto/subtle"
	"strings"
	"sync"
	"time"
)

// ---------- Single-use pairing codes ----------
//
// A new phone needs BOTH the remote password and a pairing code shown on the PC screen (inside the QR
// code, or typed by hand). A password sniffed on the network is useless without a fresh code from the
// screen, and a code is spent once used, so watching a pairing gives nothing reusable. Without a valid
// code no password is even checked, so people on the network can't start guessing.

const (
	codeAlphabet    = "23456789ABCDEFGHJKMNPQRSTUVWXYZ" // no 0/O, 1/I/L
	codeLength      = 8                                 // ~40 bits
	codeLifetime    = 10 * time.Minute
	codeMaxAttempts = 3 // wrong passwords allowed per code
	maxActiveCodes  = 4
)

type pairCode struct {
	code     string
	expires  time.Time
	attempts int
}

type codeBook struct {
	mu    sync.Mutex
	codes []*pairCode
}

func randomCode() string {
	out := make([]byte, 0, codeLength)
	limit := 256 - 256%len(codeAlphabet) // rejection sampling: no modulo bias
	buf := make([]byte, 1)
	for len(out) < codeLength {
		rand.Read(buf)
		if int(buf[0]) < limit {
			out = append(out, codeAlphabet[int(buf[0])%len(codeAlphabet)])
		}
	}
	return string(out)
}

// normalizeCode accepts what people type: lower case, spaces, dashes.
func normalizeCode(s string) string {
	s = strings.ToUpper(s)
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, s)
}

func formatCode(c string) string { return c[:4] + "-" + c[4:] }

func (b *codeBook) pruneLocked() {
	kept := b.codes[:0]
	for _, c := range b.codes {
		if time.Now().Before(c.expires) && c.attempts < codeMaxAttempts {
			kept = append(kept, c)
		}
	}
	b.codes = kept
}

// current returns a valid code for the PC page, creating one if needed (same code until it's used/expires).
func (b *codeBook) current() (string, time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneLocked()
	if n := len(b.codes); n > 0 && time.Until(b.codes[n-1].expires) > time.Minute {
		c := b.codes[n-1]
		return c.code, c.expires
	}
	c := &pairCode{code: randomCode(), expires: time.Now().Add(codeLifetime)}
	b.codes = append(b.codes, c)
	if len(b.codes) > maxActiveCodes {
		b.codes = b.codes[len(b.codes)-maxActiveCodes:]
	}
	return c.code, c.expires
}

func (b *codeBook) findLocked(code string) *pairCode {
	code = normalizeCode(code)
	var hit *pairCode
	for _, c := range b.codes {
		if subtle.ConstantTimeCompare([]byte(c.code), []byte(code)) == 1 {
			hit = c
		}
	}
	return hit
}

// valid reports whether a code is currently usable (doesn't consume it).
func (b *codeBook) valid(code string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneLocked()
	return b.findLocked(code) != nil
}

// redeem is called after the password check: success consumes the code, failure uses up one attempt.
func (b *codeBook) redeem(code string, passwordOK bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneLocked()
	c := b.findLocked(code)
	if c == nil {
		return false
	}
	if !passwordOK {
		c.attempts++
		return false
	}
	c.attempts = codeMaxAttempts // spent
	b.pruneLocked()
	return true
}

// ---------- One-time launch tickets for the PC page ----------
//
// The tray opens the management page with a short-lived, single-use ticket in the URL. The page trades it
// for the session key (kept only in that browser tab), so browser history only ever holds dead tickets.

const ticketLifetime = 2 * time.Minute

type ticketBook struct {
	mu      sync.Mutex
	tickets map[string]time.Time
}

func newTicketBook() *ticketBook { return &ticketBook{tickets: map[string]time.Time{}} }

func (t *ticketBook) issue() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, exp := range t.tickets {
		if time.Now().After(exp) {
			delete(t.tickets, k)
		}
	}
	tk := randomString(18)
	t.tickets[tk] = time.Now().Add(ticketLifetime)
	return tk
}

func (t *ticketBook) redeem(tk string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	exp, ok := t.tickets[tk]
	delete(t.tickets, tk)
	return ok && time.Now().Before(exp)
}

// ---------- Failed pairing attempts (shown on the PC page) ----------

type failureLog struct {
	mu      sync.Mutex
	entries []failure
}

type failure struct {
	At     time.Time `json:"at"`
	From   string    `json:"from"`
	Reason string    `json:"reason"` // "senha" or "código"
}

func (f *failureLog) add(from, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries = append(f.entries, failure{At: time.Now(), From: from, Reason: reason})
	if len(f.entries) > 200 {
		f.entries = f.entries[len(f.entries)-200:]
	}
}

// recent returns the last 24 h of failures, newest first (at most 20).
func (f *failureLog) recent() []failure {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []failure{}
	for i := len(f.entries) - 1; i >= 0 && len(out) < 20; i-- {
		if time.Since(f.entries[i].At) < 24*time.Hour {
			out = append(out, f.entries[i])
		}
	}
	return out
}
