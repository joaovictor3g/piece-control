package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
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

// Device is a paired phone. Only its Ed25519 public key is stored: the phone proves it holds the
// private key by signing a fresh challenge on every connection, so no secret ever crosses the network
// after pairing, and a copy of this file can't be used to log in.
type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	KeyType   string    `json:"keyType,omitempty"` // "ed25519" (default) or "p256"
	PublicKey string    `json:"publicKey"`         // base64: Ed25519 key or uncompressed P-256 point
	Path      string    `json:"path"`              // "lan" or "tailscale": the key only works over the path it was paired on
	Created   time.Time `json:"created"`
	LastSeen  time.Time `json:"lastSeen"`
}

// Phones unused for this long are forgotten and must pair again.
const deviceExpiry = 90 * 24 * time.Hour

func (d Device) keyType() string {
	if d.KeyType == "" {
		return keyEd25519
	}
	return d.KeyType
}

// passwordPolicyVersion is bumped when password rules get stricter, so the PC page can ask
// users with an older password to choose a new one.
const passwordPolicyVersion = 2

type Config struct {
	Port           int        `json:"port"`
	PasswordHash   string     `json:"passwordHash,omitempty"`   // bcrypt hash of the remote password
	PasswordPolicy int        `json:"passwordPolicy,omitempty"` // rules the password was created under
	TailscaleOnly  bool       `json:"tailscaleOnly,omitempty"`  // refuse plain Wi-Fi connections
	MoveDeclined   bool       `json:"moveDeclined,omitempty"`   // user said no to moving the .exe to a safe folder
	Devices        []Device   `json:"devices"`
	Shortcuts      []Shortcut `json:"shortcuts"`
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
	return filepath.Join(base, "PieceControl")
}

// migrateConfigDir moves settings from the app's previous name ("ControleRemoto"), keeping the
// password and paired phones.
func migrateConfigDir() {
	base, err := os.UserConfigDir()
	if err != nil {
		return
	}
	old := filepath.Join(base, "ControleRemoto")
	if _, err := os.Stat(configDir()); err == nil {
		return
	}
	if _, err := os.Stat(old); err == nil {
		os.Rename(old, configDir())
	}
}

func configPath() string { return filepath.Join(configDir(), "config.json") }

func randomString(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// normalize fills defaults and drops entries this version can't use. Returns true if it changed anything.
func (cfg *Config) normalize() bool {
	changed := false
	if cfg.Port == 0 {
		cfg.Port, changed = 8765, true
	}
	if cfg.Shortcuts == nil {
		cfg.Shortcuts, changed = defaultShortcuts(), true
	}
	kept := make([]Device, 0, len(cfg.Devices))
	for _, d := range cfg.Devices {
		switch {
		case d.PublicKey == "":
			log.Printf("forgetting %q: paired by an older version (must pair again)", d.Name)
		case time.Since(d.LastSeen) > deviceExpiry:
			log.Printf("forgetting %q: unused for more than %v", d.Name, deviceExpiry)
		default:
			kept = append(kept, d)
			continue
		}
		changed = true
	}
	if cfg.Devices == nil || len(kept) != len(cfg.Devices) {
		changed = true
	}
	cfg.Devices = kept
	return changed
}

// readConfigFile parses config.json. A missing file returns (nil, nil).
func readConfigFile() (*Config, error) {
	data, err := os.ReadFile(configPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cfg := &Config{}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// loadConfig reads config.json, creating it if missing. created=true on the first run.
func loadConfig() (cfg *Config, created bool, err error) {
	cfg, err = readConfigFile()
	if err != nil {
		return nil, false, err
	}
	if cfg == nil {
		cfg, created = &Config{}, true
	}
	if cfg.normalize() || created {
		err = writeConfigFile(cfg)
	}
	return cfg, created, err
}

func writeConfigFile(cfg *Config) error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(cfg, "", "  ")
	// Write to a temp file and rename, so a crash never leaves a half-written config.
	tmp := configPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, configPath())
}
