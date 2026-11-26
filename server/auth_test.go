package main

import (
	"net"
	"testing"
	"time"
)

func TestRemoteAllowed(t *testing.T) {
	_, lan6, _ := net.ParseCIDR("2804:14c:1234:5678::/64") // IPv6 público da casa (exemplo)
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
		{"fd12:3456::1", true},                // ULA (IPv6 privado)
		{"fe80::1234", true},                  // link-local
		{"2804:14c:1234:5678:abcd::99", true}, // mesma sub-rede IPv6 do PC
		{"8.8.8.8", false},                    // internet IPv4
		{"2001:4860:4860::8888", false},       // internet IPv6
		{"2804:14c:1234:9999::1", false},      // mesmo provedor, outra casa
		{"100.64.0.1", false},                 // CGNAT do provedor
	}
	for _, c := range cases {
		if got := remoteAllowed(net.ParseIP(c.ip), nets); got != c.want {
			t.Errorf("remoteAllowed(%s) = %v, quero %v", c.ip, got, c.want)
		}
	}

	// Uma rota "0.0.0.0/0" nunca pode liberar a internet
	_, all, _ := net.ParseCIDR("0.0.0.0/0")
	if remoteAllowed(net.ParseIP("8.8.8.8"), []*net.IPNet{all}) {
		t.Error("máscara /0 liberou a internet")
	}
}

func TestLimiterKeyGroupsIPv6By64(t *testing.T) {
	a := limiterKey(net.ParseIP("2804:14c:1234:5678::1"))
	b := limiterKey(net.ParseIP("2804:14c:1234:5678:ffff:ffff:ffff:ffff"))
	if a != b {
		t.Errorf("mesmo /64 virou chaves diferentes: %s vs %s", a, b)
	}
	if limiterKey(net.ParseIP("192.168.1.5")) == limiterKey(net.ParseIP("192.168.1.6")) {
		t.Error("IPv4 diferentes não podem compartilhar a chave")
	}
}

func TestLimiterPerDevice(t *testing.T) {
	l := newLimiter()
	for range 4 {
		l.fail("a")
	}
	if l.blocked("a") > 0 {
		t.Fatal("bloqueou antes da 5ª senha errada")
	}
	l.fail("a")
	if d := l.blocked("a"); d < 50*time.Second {
		t.Fatalf("5ª senha errada devia bloquear ~1 min, bloqueou %v", d)
	}
	if l.blocked("b") > 0 {
		t.Fatal("bloqueio de um aparelho afetou outro")
	}
}

func TestLimiterGlobal(t *testing.T) {
	l := newLimiter()
	// 20 endereços diferentes, 1 erro cada: nenhum chega no limite individual…
	for i := range globalMaxFails {
		l.fail(net.IPv4(192, 168, 1, byte(i+1)).String())
	}
	// …mas o total trava o pareamento para todo mundo
	if d := l.blocked("192.168.1.200"); d < 9*time.Minute {
		t.Fatalf("trava global devia valer ~10 min para qualquer um, deu %v", d)
	}
}
