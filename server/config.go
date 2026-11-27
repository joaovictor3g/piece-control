package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Shortcut is a tile shown in the phone's Apps tab.
// Target can be a website (https://...), a protocol (spotify:) or a program (notepad.exe, C:\...\app.exe).
type Shortcut struct {
	Name   string `json:"name"`
	Target string `json:"target"`
	Args   string `json:"args,omitempty"`
	Icon   string `json:"icon,omitempty"` // optional: forces a brand icon (e.g. "youtube", "netflix")
}

// Device is a paired phone. Only the hash of its token is stored, never the token itself.
type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TokenHash string    `json:"tokenHash"`
	Created   time.Time `json:"created"`
	LastSeen  time.Time `json:"lastSeen"`
}

type Config struct {
	Port          int        `json:"port"`
	PasswordHash  string     `json:"passwordHash,omitempty"`  // bcrypt hash of the remote password
	TailscaleOnly bool       `json:"tailscaleOnly,omitempty"` // refuse plain Wi-Fi connections
	Devices       []Device   `json:"devices"`
	Shortcuts     []Shortcut `json:"shortcuts"`
}

func defaultShortcuts() []Shortcut {
	return []Shortcut{
		{Name: "YouTube", Target: "https://www.youtube.com"},
		{Name: "Netflix", Target: "https://www.netflix.com"},
		{Name: "Prime Video", Target: "https://www.primevideo.com"},
		{Name: "Disney+", Target: "https://www.disneyplus.com"},
		{Name: "Max", Target: "https://play.max.com"},
		{Name: "Globoplay", Target: "https://globoplay.globo.com"},
		{Name: "Twitch", Target: "https://www.twitch.tv"},
		{Name: "Spotify", Target: "spotify:"},
		{Name: "Explorador", Target: "explorer.exe"},
	}
}

func configDir() string {
	base, err := os.UserConfigDir() // %APPDATA% on Windows
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "ControleRemoto")
}

func configPath() string { return filepath.Join(configDir(), "config.json") }

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// loadConfig reads config.json, creating it if missing. created=true on the first run.
func loadConfig() (cfg *Config, created bool, err error) {
	cfg = &Config{Port: 8765}
	data, err := os.ReadFile(configPath())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		created = true
	case err != nil:
		return nil, false, err
	default:
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, false, err
		}
	}

	dirty := created
	if cfg.Port == 0 {
		cfg.Port, dirty = 8765, true
	}
	if cfg.Devices == nil {
		cfg.Devices, dirty = []Device{}, true
	}
	if cfg.Shortcuts == nil {
		cfg.Shortcuts, dirty = defaultShortcuts(), true
	}
	if dirty {
		err = saveConfig(cfg)
	}
	return cfg, created, err
}

func saveConfig(cfg *Config) error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(cfg, "", "  ")
	return os.WriteFile(configPath(), data, 0o600)
}
