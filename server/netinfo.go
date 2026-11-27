package main

import (
	"net"
	"sort"
	"strings"
)

// virtualAdapterHints matches adapters that aren't the home network: VMs, WSL, containers and VPNs.
// Phones are only accepted on real LAN adapters (plus Tailscale, which is handled separately).
var virtualAdapterHints = []string{
	"vethernet", "virtualbox", "vmware", "hyper-v", "wsl", "loopback", "bluetooth", "docker",
	"zerotier", "tailscale", "vpn", "tap-", "tap ", "tun", "wireguard", "nordlynx", "openvpn",
	"proton", "mullvad", "anyconnect", "cisco", "forti", "globalprotect", "pangp", "teredo",
	"isatap", "6to4", "miniport", "npcap", "hamachi", "radmin",
}

func isVirtualAdapter(name string) bool {
	name = strings.ToLower(name)
	for _, h := range virtualAdapterHints {
		if strings.Contains(name, h) {
			return true
		}
	}
	return false
}

// primaryIPv4 is the address on the default route (sends nothing, only looks up the route).
func primaryIPv4() string {
	c, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// lanAdapter reports whether an adapter counts as the home network: not virtual, or virtual but
// carrying the default route (e.g. a Hyper-V external switch "vEthernet" that IS the real LAN).
func lanAdapter(iface net.Interface, addrs []net.Addr, primary string) bool {
	if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
		return false
	}
	if !isVirtualAdapter(iface.Name) {
		return true
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.String() == primary {
			return true
		}
	}
	return false
}

// lanIPs returns the PC's private IPv4 addresses on home-network adapters, the default route first.
func lanIPs() []string {
	primary := primaryIPv4()
	seen := map[string]bool{}
	var ips []string
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		addrs, _ := iface.Addrs()
		if !lanAdapter(iface, addrs, primary) {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || !ip.IsPrivate() || seen[ip.String()] {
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
