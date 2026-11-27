package main

import (
	"net"
	"testing"
	"time"
)

func TestRemoteAllowed(t *testing.T) {
	_, lan6, _ := net.ParseCIDR("2804:14c:1234:5678::/64") // the home's public IPv6 prefix (example)
	_, lan4, _ := net.ParseCIDR("192.168.1.0/24")
	nets := []*net.IPNet{lan4, lan6}

	cases := []struct {
		ip   string
		want bool
	}{
		{"127.0.0.1", true},
		{"::1", true},
		{"192.168.1.40", true},
		{"10.0.0.5", true},
		{"172.20.1.1", true},
		{"fd12:3456::1", true},                // ULA (private IPv6)
		{"fe80::1234", true},                  // link-local
		{"2804:14c:1234:5678:abcd::99", true}, // same IPv6 subnet as the PC
		{"8.8.8.8", false},                    // internet, IPv4
		{"2001:4860:4860::8888", false},       // internet, IPv6
		{"2804:14c:1234:9999::1", false},      // same ISP, different home
		{"100.64.0.1", false},                 // ISP carrier-grade NAT
	}
	for _, c := range cases {
		if got := remoteAllowed(net.ParseIP(c.ip), nets); got != c.want {
			t.Errorf("remoteAllowed(%s) = %v, want %v", c.ip, got, c.want)
		}
	}

	// A "0.0.0.0/0" route must never let the whole internet in
	_, all, _ := net.ParseCIDR("0.0.0.0/0")
	if remoteAllowed(net.ParseIP("8.8.8.8"), []*net.IPNet{all}) {
		t.Error("a /0 mask allowed the internet")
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

func TestLimiterPerDevice(t *testing.T) {
	l := newLimiter()
	for range 4 {
		l.fail("a")
	}
	if l.blocked("a") > 0 {
		t.Fatal("blocked before the 5th wrong password")
	}
	l.fail("a")
	if d := l.blocked("a"); d < 50*time.Second {
		t.Fatalf("5th wrong password should block for ~1 min, blocked for %v", d)
	}
	if l.blocked("b") > 0 {
		t.Fatal("one device's lockout affected another")
	}
}

func TestLimiterGlobal(t *testing.T) {
	l := newLimiter()
	// 20 different addresses, 1 failure each: none reaches the per-device limit…
	for i := range globalMaxFails {
		l.fail(net.IPv4(192, 168, 1, byte(i+1)).String())
	}
	// …but the total locks pairing for everyone
	if d := l.blocked("192.168.1.200"); d < 9*time.Minute {
		t.Fatalf("global lock should last ~10 min for anyone, got %v", d)
	}
}

func TestClassifyTailscale(t *testing.T) {
	_, lan, _ := net.ParseCIDR("192.168.1.0/24")
	tsIP := net.ParseIP("100.101.102.103") // the PC's address on the Tailscale adapter
	snap := netSnapshot{nets: []*net.IPNet{lan}, tsIPs: []net.IP{tsIP}}
	noTS := netSnapshot{nets: []*net.IPNet{lan}}

	cases := []struct {
		name          string
		remote, local string
		snap          netSnapshot
		tsOnly        bool
		want          access
	}{
		{"phone over the tunnel", "100.80.1.2", "100.101.102.103", snap, false, accessTailscale},
		{"phone over the tunnel, tailscale-only", "100.80.1.2", "100.101.102.103", snap, true, accessTailscale},
		{"phone on Wi-Fi", "192.168.1.40", "192.168.1.10", snap, false, accessLocal},
		{"phone on Wi-Fi, tailscale-only", "192.168.1.40", "192.168.1.10", snap, true, accessDenied},
		// ISP carrier-grade NAT reuses 100.64/10: a 100.x sender that did NOT arrive on the
		// Tailscale adapter must be refused.
		{"CGNAT neighbour hitting the Wi-Fi address", "100.80.1.2", "192.168.1.10", snap, false, accessDenied},
		{"100.x sender with no Tailscale on the PC", "100.80.1.2", "100.101.102.103", noTS, false, accessDenied},
		{"internet", "8.8.8.8", "192.168.1.10", snap, false, accessDenied},
		{"the PC itself, tailscale-only", "127.0.0.1", "127.0.0.1", snap, true, accessLocal},
	}
	for _, c := range cases {
		got := classify(net.ParseIP(c.remote), net.ParseIP(c.local), c.snap, c.tsOnly)
		if got != c.want {
			t.Errorf("%s: classify = %v, want %v", c.name, got, c.want)
		}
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
