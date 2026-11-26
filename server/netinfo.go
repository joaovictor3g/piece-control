package main

import (
	"net"
	"sort"
	"strings"
)

// lanIPs devolve os IPv4 privados do PC, com o da rota principal primeiro.
// Adaptadores virtuais (WSL, Hyper-V, VirtualBox, VPN…) ficam de fora.
func lanIPs() []string {
	primary := ""
	if c, err := net.Dial("udp", "8.8.8.8:80"); err == nil { // não envia nada, só consulta a rota
		primary = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}

	skip := []string{"vethernet", "virtualbox", "vmware", "hyper-v", "wsl", "loopback", "bluetooth", "tailscale", "zerotier", "docker"}
	seen := map[string]bool{}
	var ips []string
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(iface.Name)
		virtual := false
		for _, s := range skip {
			if strings.Contains(name, s) {
				virtual = true
			}
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || !ip.IsPrivate() || seen[ip.String()] {
				continue
			}
			if virtual && ip.String() != primary {
				continue
			}
			seen[ip.String()] = true
			ips = append(ips, ip.String())
		}
	}
	sort.SliceStable(ips, func(i, j int) bool {
		rank := func(ip string) int {
			switch {
			case ip == primary:
				return 0
			case strings.HasPrefix(ip, "192.168."):
				return 1
			default:
				return 2
			}
		}
		return rank(ips[i]) < rank(ips[j])
	})
	return ips
}
