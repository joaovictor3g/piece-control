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

// adapterKind is what the OS says about an adapter (Windows: interface type and description).
type adapterKind struct {
	physical     bool // real Ethernet/Wi-Fi hardware
	hyperVSwitch bool // Hyper-V virtual switch, which can BE the real LAN when bridged
}

var virtualDescriptionHints = []string{
	"virtual", "tap-windows", "wintun", "wireguard", "vpn", "tunnel", "hyper-v", "vmware", "virtualbox",
	"loopback", "tailscale", "zerotier", "npcap", "bluetooth", "miniport", "hamachi", "radmin", "teredo",
}

func describesVirtual(description string) bool {
	d := strings.ToLower(description)
	for _, h := range virtualDescriptionHints {
		if strings.Contains(d, h) {
			return true
		}
	}
	return false
}

// lanAdapter reports whether an adapter counts as the home network: real Ethernet/Wi-Fi hardware.
// The only virtual exception is a Hyper-V external switch carrying the default route (it bridges
// the real network card). VPN adapters never count, even when they carry the default route.
func lanAdapter(iface net.Interface, addrs []net.Addr, primary string, kinds map[string]adapterKind) bool {
	if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
		return false
	}
	carriesPrimary := false
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.String() == primary {
			carriesPrimary = true
		}
	}
	if k, ok := kinds[iface.Name]; ok { // the OS told us what it is
		return (k.physical && !isVirtualAdapter(iface.Name)) || (k.hyperVSwitch && carriesPrimary)
	}
	// No OS details (non-Windows): go by name
	if !isVirtualAdapter(iface.Name) {
		return true
	}
	return strings.Contains(strings.ToLower(iface.Name), "vethernet") && carriesPrimary
}

// lanIPs returns the PC's private IPv4 addresses on home-network adapters, the default route first.
func lanIPs() []string {
	primary := primaryIPv4()
	kinds := platformAdapterKinds()
	seen := map[string]bool{}
	var ips []string
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		addrs, _ := iface.Addrs()
		if !lanAdapter(iface, addrs, primary, kinds) {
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
