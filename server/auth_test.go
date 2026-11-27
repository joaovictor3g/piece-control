package main

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// iface returns an adapter address as net.InterfaceAddrs reports it: the PC's IP plus the subnet mask.
func iface(cidr string) *net.IPNet {
	ip, n, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	return &net.IPNet{IP: ip, Mask: n.Mask}
}

func TestClassify(t *testing.T) {
	snap := netSnapshot{
		lan: []*net.IPNet{
			iface("192.168.1.10/24"),
			iface("2804:14c:1234:5678::10/64"), // the home's public IPv6 prefix (example)
			iface("fd00:1:2:3::10/64"),         // home ULA prefix
			iface("10.0.0.10/8"),               // implausibly large "home" subnet
			iface("fe80::10/64"),
		},
		tsIPs: []net.IP{net.ParseIP("100.101.102.103")},
	}
	noTS := netSnapshot{lan: snap.lan}

	cases := []struct {
		name          string
		remote, local string
		snap          netSnapshot
		tsOnly        bool
		want          access
	}{
		{"phone on Wi-Fi", "192.168.1.40", "192.168.1.10", snap, false, accessLocal},
		{"phone on Wi-Fi, tailscale-only", "192.168.1.40", "192.168.1.10", snap, true, accessDenied},
		// Public addresses are refused even inside the adapter's subnet (PC plugged into an ISP modem)
		{"public IPv6 in the home /64", "2804:14c:1234:5678:abcd::99", "2804:14c:1234:5678::10", snap, false, accessDenied},
		{"phone on the home ULA", "fd00:1:2:3::99", "fd00:1:2:3::10", snap, false, accessLocal},
		{"private sender in a /8 subnet", "10.200.0.5", "10.0.0.10", snap, false, accessDenied},
		{"link-local IPv6", "fe80::99", "fe80::10", snap, false, accessLocal},
		{"private sender from another subnet (VPN/VM peer)", "10.8.0.6", "192.168.1.10", snap, false, accessDenied},
		{"internet, IPv4", "8.8.8.8", "192.168.1.10", snap, false, accessDenied},
		{"internet, IPv6", "2001:4860:4860::8888", "2804:14c:1234:5678::10", snap, false, accessDenied},
		{"same ISP, different home", "2804:14c:1234:9999::1", "2804:14c:1234:5678::10", snap, false, accessDenied},
		{"connection on an adapter that isn't the LAN", "172.20.0.2", "172.20.0.1", snap, false, accessDenied},
		{"phone over the tunnel", "100.80.1.2", "100.101.102.103", snap, false, accessTailscale},
		{"phone over the tunnel, tailscale-only", "100.80.1.2", "100.101.102.103", snap, true, accessTailscale},
		// ISP carrier-grade NAT reuses 100.64/10: a 100.x sender NOT on the Tailscale address is refused.
		{"CGNAT neighbour hitting the Wi-Fi address", "100.80.1.2", "192.168.1.10", snap, false, accessDenied},
		// A LAN host routed to the PC's Tailscale address must not count as Tailscale.
		{"LAN host reaching the Tailscale address", "192.168.1.40", "100.101.102.103", snap, true, accessDenied},
		{"100.x sender with no Tailscale on the PC", "100.80.1.2", "100.101.102.103", noTS, false, accessDenied},
		{"the PC itself, tailscale-only", "127.0.0.1", "127.0.0.1", snap, true, accessLocal},
	}
	for _, c := range cases {
		if got := classify(net.ParseIP(c.remote), net.ParseIP(c.local), c.snap, c.tsOnly); got != c.want {
			t.Errorf("%s: classify = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestIPFromHostPortDropsZone(t *testing.T) {
	if ip := ipFromHostPort("[fe80::1%12]:8765"); !ip.Equal(net.ParseIP("fe80::1")) {
		t.Errorf("got %v", ip)
	}
	if ip := ipFromHostPort("192.168.1.5:1234"); !ip.Equal(net.ParseIP("192.168.1.5")) {
		t.Errorf("got %v", ip)
	}
}

func TestTailscaleRange(t *testing.T) {
	for ip, want := range map[string]bool{
		"100.64.0.1": true, "100.127.255.254": true, "100.128.0.1": false,
		"fd7a:115c:a1e0::1": true, "fd00::1": false, "192.168.1.1": false,
	} {
		if got := inTailscaleRange(net.ParseIP(ip)); got != want {
			t.Errorf("inTailscaleRange(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestLimiterKeyGroupsIPv6By64(t *testing.T) {
	a := limiterKey(net.ParseIP("2804:14c:1234:5678::1"))
	b := limiterKey(net.ParseIP("2804:14c:1234:5678:ffff:ffff:ffff:ffff"))
	if a != b {
		t.Errorf("same /64 produced different keys: %s vs %s", a, b)
	}
	if limiterKey(net.ParseIP("192.168.1.5")) == limiterKey(net.ParseIP("192.168.1.6")) {
		t.Error("different IPv4 addresses must not share a key")
	}
}

// The reviewer's attack: many attempts released at the same moment. Counting happens up front,
// so no more than 5 get through for one device, however many arrive concurrently.
func TestLimiterConcurrentAttemptsPerDevice(t *testing.T) {
	l := newLimiter()
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 300 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.begin("192.168.1.66") == 0 {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := allowed.Load(); n != 5 {
		t.Fatalf("%d attempts got through, want exactly 5", n)
	}
}

func TestLimiterConcurrentAttemptsGlobal(t *testing.T) {
	l := newLimiter()
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := range 500 { // 500 different addresses
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.begin(net.IPv4(10, 0, byte(i/250), byte(i%250)).String()) == 0 {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := allowed.Load(); n != globalMaxFails {
		t.Fatalf("%d attempts got through overall, want %d", n, globalMaxFails)
	}
	if d := l.blocked("192.168.1.200"); d < 9*time.Minute {
		t.Fatalf("global lock should last ~10 min for anyone, got %v", d)
	}
}

func TestLimiterSuccessRefunds(t *testing.T) {
	l := newLimiter()
	for range 4 {
		l.begin("a")
	}
	l.success("a") // the 4th was the right password
	for range 4 {
		if l.begin("a") > 0 {
			t.Fatal("a correct password should reset the device's counter")
		}
	}
}

func TestValidatePassword(t *testing.T) {
	bad := []string{"curta", "123456789", "1234567890", "Senha12345", "aaaaaaaaaaaa", "ababababab", "abcdefghijk", "0987654321"}
	for _, pw := range bad {
		if validatePassword(pw) == nil {
			t.Errorf("%q should be rejected", pw)
		}
	}
	good := []string{"sofa-azul-2026", "minha tv do quarto", "Gato&Lua!77"}
	for _, pw := range good {
		if err := validatePassword(pw); err != nil {
			t.Errorf("%q should be accepted: %v", pw, err)
		}
	}
}

func TestCleanNameStripsBidiAndControls(t *testing.T) {
	if got := cleanName("iPhone‮gnp.exe\u0007"); got != "iPhonegnp.exe" {
		t.Errorf("got %q", got)
	}
	if got := cleanName("   "); got != "Celular" {
		t.Errorf("empty name should become Celular, got %q", got)
	}
}

// ---------- Device auth and config storage (use a temporary config folder) ----------

func testServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
	cfg, _, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(cfg, "test-admin-key")
}

func pairTestPhone(t *testing.T, s *Server, path string) (Device, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	dev, err := s.addDevice("Teste", keyEd25519, base64.StdEncoding.EncodeToString(pub), path)
	if err != nil {
		t.Fatal(err)
	}
	return dev, priv
}

func sign(priv ed25519.PrivateKey, challenge string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(authDomain+challenge)))
}

func TestAuthenticateSignature(t *testing.T) {
	s := testServer(t)
	dev, priv := pairTestPhone(t, s, "lan")

	if _, ok := s.authenticate(dev.ID, sign(priv, "nonce-1"), "nonce-1", "lan"); !ok {
		t.Fatal("valid signature rejected")
	}
	// A signature captured from one connection is useless on the next (different challenge).
	if _, ok := s.authenticate(dev.ID, sign(priv, "nonce-1"), "nonce-2", "lan"); ok {
		t.Fatal("replayed signature accepted")
	}
	// The key only works over the path it was paired on.
	if _, ok := s.authenticate(dev.ID, sign(priv, "nonce-3"), "nonce-3", "tailscale"); ok {
		t.Fatal("Wi-Fi key accepted over Tailscale")
	}
	// Another phone's key can't sign for this device.
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	if _, ok := s.authenticate(dev.ID, sign(other, "nonce-4"), "nonce-4", "lan"); ok {
		t.Fatal("signature from another key accepted")
	}
}

func TestDevicesExpire(t *testing.T) {
	s := testServer(t)
	dev, priv := pairTestPhone(t, s, "lan")
	s.mutate(func(cfg *Config) bool {
		cfg.Devices[0].LastSeen = time.Now().Add(-deviceExpiry - time.Hour)
		return true
	})
	if _, ok := s.authenticate(dev.ID, sign(priv, "n"), "n", "lan"); ok {
		t.Fatal("expired device accepted")
	}
}

func TestTailscaleOnlyRemovesWiFiPhones(t *testing.T) {
	s := testServer(t)
	lanDev, _ := pairTestPhone(t, s, "lan")
	tsDev, _ := pairTestPhone(t, s, "tailscale")
	netCache.Lock()
	netCache.snap, netCache.fetched = netSnapshot{tsIPs: []net.IP{net.ParseIP("100.101.102.103")}}, time.Now()
	netCache.Unlock()
	t.Cleanup(func() { netCache.Lock(); netCache.fetched = time.Time{}; netCache.Unlock() })

	if err := s.setTailscaleOnly(true); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, d := range s.devicesView() {
		ids[d.ID] = true
	}
	if ids[lanDev.ID] || !ids[tsDev.ID] {
		t.Fatalf("after tailscale-only: wifi kept=%v, tailscale kept=%v", ids[lanDev.ID], ids[tsDev.ID])
	}
}

// Hand edits to config.json (shortcuts, removing a phone) must survive the app's own writes.
func TestManualConfigEditsSurvive(t *testing.T) {
	s := testServer(t)
	dev, priv := pairTestPhone(t, s, "lan")

	edit := func(fn func(c *Config)) {
		cfg, err := readConfigFile()
		if err != nil {
			t.Fatal(err)
		}
		fn(cfg)
		data, _ := json.MarshalIndent(cfg, "", "  ")
		if err := os.WriteFile(configPath(), data, 0o600); err != nil {
			t.Fatal(err)
		}
		// make sure the stamp differs even on filesystems with coarse timestamps
		future := time.Now().Add(2 * time.Second)
		os.Chtimes(configPath(), future, future)
	}

	edit(func(c *Config) { c.Shortcuts = append(c.Shortcuts, Shortcut{Name: "Meu app", Target: "notepad.exe"}) })
	pairTestPhone(t, s, "lan") // the app writes the file
	found := false
	for _, sc := range s.shortcuts() {
		found = found || sc.Name == "Meu app"
	}
	if !found {
		t.Fatal("hand-added shortcut was overwritten")
	}

	edit(func(c *Config) {
		kept := c.Devices[:0]
		for _, d := range c.Devices {
			if d.ID != dev.ID {
				kept = append(kept, d)
			}
		}
		c.Devices = kept
	})
	if _, ok := s.authenticate(dev.ID, sign(priv, "n"), "n", "lan"); ok {
		t.Fatal("phone removed by hand can still connect")
	}
}

func TestDecoratedCommonPasswords(t *testing.T) {
	for _, pw := range []string{"password!!", "Senha2026#", "qwerty-1234", "12345678!@", "Flamengo2026"} {
		if validatePassword(pw) == nil {
			t.Errorf("%q should be rejected", pw)
		}
	}
	if err := validatePassword("password do sofá azul"); err != nil {
		t.Errorf("long phrase containing a common word should pass: %v", err)
	}
}

func TestPairingCodes(t *testing.T) {
	b := &codeBook{}
	code, _ := b.current()
	if again, _ := b.current(); again != code {
		t.Fatal("the PC page should keep showing the same code until it's used")
	}
	typed := strings.ToLower(formatCode(code)) // people type "k7q2-m9xd"
	if !b.valid(typed) {
		t.Fatal("typed code (lower case, dash) not accepted")
	}
	// wrong password: uses an attempt, code still valid until 3 failures
	b.redeem(code, false)
	b.redeem(code, false)
	if !b.valid(code) {
		t.Fatal("code died before 3 wrong passwords")
	}
	b.redeem(code, false)
	if b.valid(code) {
		t.Fatal("code still valid after 3 wrong passwords")
	}
	// success consumes it
	code2, _ := b.current()
	if code2 == code {
		t.Fatal("a spent code was handed out again")
	}
	if !b.redeem(code2, true) || b.valid(code2) {
		t.Fatal("a code must work exactly once")
	}
	if b.valid("AAAAAAAA") {
		t.Fatal("random code accepted")
	}
}

func TestTickets(t *testing.T) {
	tb := newTicketBook()
	tk := tb.issue()
	if !tb.redeem(tk) {
		t.Fatal("fresh ticket refused")
	}
	if tb.redeem(tk) {
		t.Fatal("ticket worked twice")
	}
}

func TestP256DeviceSignature(t *testing.T) {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pubRaw, _ := priv.PublicKey.Bytes() // uncompressed point, like WebCrypto's "raw" export
	pubB64 := base64.StdEncoding.EncodeToString(pubRaw)
	if !validPublicKey(keyP256, pubB64) {
		t.Fatal("valid P-256 key rejected")
	}
	d := Device{KeyType: keyP256, PublicKey: pubB64}
	msg := []byte(authDomain + "nonce")
	digest := sha256.Sum256(msg)
	r, sv, _ := ecdsa.Sign(rand.Reader, priv, digest[:])
	sig := make([]byte, 64) // WebCrypto format: r||s, 32 bytes each
	r.FillBytes(sig[:32])
	sv.FillBytes(sig[32:])
	if !verifyDeviceSignature(d, msg, sig) {
		t.Fatal("valid P-256 signature rejected")
	}
	if verifyDeviceSignature(d, []byte(authDomain+"other"), sig) {
		t.Fatal("signature accepted for a different challenge")
	}
}

func TestHostAcceptsOnlyThisPCsTailscaleName(t *testing.T) {
	s := &Server{host: "DESKTOP-ABC"}
	req := func(host string) *http.Request {
		r, _ := http.NewRequest("GET", "https://"+host+"/", nil)
		r.Host = host
		return r
	}
	if s.hostOK(req("desktop-abc.tail1234.ts.net:8766")) {
		t.Fatal("ts.net name accepted before a certificate exists")
	}
	tailscaleTLS.mu.Lock()
	tailscaleTLS.dnsName, tailscaleTLS.cert = "desktop-abc.tail1234.ts.net", &tls.Certificate{}
	tailscaleTLS.mu.Unlock()
	t.Cleanup(func() {
		tailscaleTLS.mu.Lock()
		tailscaleTLS.dnsName, tailscaleTLS.cert = "", nil
		tailscaleTLS.mu.Unlock()
	})
	if !s.hostOK(req("desktop-abc.tail1234.ts.net:8766")) {
		t.Fatal("this PC's HTTPS name refused")
	}
	if s.hostOK(req("evil.tail9999.ts.net:8766")) {
		t.Fatal("another *.ts.net name accepted")
	}
}

func TestIconICO(t *testing.T) {
	ico := iconICO()
	if len(ico) < 6 || ico[2] != 1 {
		t.Fatal("not an .ico")
	}
	if n := int(ico[4]) | int(ico[5])<<8; n != len(iconSizes) {
		t.Fatalf("%d sizes in the .ico, want %d", n, len(iconSizes))
	}
}
