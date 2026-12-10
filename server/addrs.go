package server

import (
	"net"
	"sort"
	"strings"
	"sync"

	"github.com/herosizy/healthsync-server/model"
)

// Which address goes in the pairing QR code.
//
// The server used to take "the interface of the default route". With a VPN or a TUN proxy
// on, that is the VPN's address, which the phone cannot reach, and the QR code was wrong
// without a word. Now every IPv4 address of the computer is a candidate with a kind, an
// address of the home network goes before a VPN's, and the pairing page lists them when
// there is more than one, so the user can pick.

// Kinds of address, best first.
const (
	addrLAN       = "lan"       // a private address on a real interface: Wi-Fi, Ethernet
	addrOther     = "other"     // not private, not a VPN: a routed address
	addrVPN       = "vpn"       // a tunnel: utun, tun, wg, ppp, ipsec…
	addrTailscale = "tailscale" // the tailnet address (the QR code carries it apart, as alt)
	addrVirtual   = "virtual"   // bridges of Docker and virtual machines
)

// iface is what candidateAddrs needs of a network interface.
type iface struct {
	Name         string
	Index        int
	Up           bool
	Loopback     bool
	PointToPoint bool
	IPs          []net.IP
}

// systemIfaces reads the computer's interfaces.
func systemIfaces() []iface {
	list, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []iface
	for _, in := range list {
		it := iface{Name: in.Name, Index: in.Index, Up: in.Flags&net.FlagUp != 0, Loopback: in.Flags&net.FlagLoopback != 0,
			PointToPoint: in.Flags&net.FlagPointToPoint != 0}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				it.IPs = append(it.IPs, n.IP)
			}
		}
		out = append(out, it)
	}
	return out
}

// vpnNames and virtualNames are how tunnel and virtual interfaces are named, by prefix.
var (
	vpnNames     = []string{"utun", "tun", "tap", "wg", "ppp", "ipsec", "tailscale", "zt", "nordlynx", "gpd", "wireguard", "openvpn"}
	virtualNames = []string{"docker", "br-", "veth", "vmnet", "vboxnet", "virbr", "bridge", "vnic", "lxc", "cni", "flannel", "podman", "vethernet"}
)

func hasAnyPrefix(s string, prefixes []string) bool {
	s = strings.ToLower(s)
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func addrKind(in iface, ip net.IP) string {
	switch {
	case isTailscale(ip):
		return addrTailscale
	case in.PointToPoint || hasAnyPrefix(in.Name, vpnNames):
		return addrVPN
	case hasAnyPrefix(in.Name, virtualNames):
		return addrVirtual
	case ip.IsPrivate():
		return addrLAN
	}
	return addrOther
}

var kindRank = map[string]int{addrLAN: 0, addrOther: 1, addrVPN: 2, addrTailscale: 3, addrVirtual: 4}

// candidateAddrs is the IPv4 addresses a phone might reach this computer at, best first:
// the home network before anything else, and among equals the one the default route uses
// (routeIP, "" when unknown), then the lower interface number. Loopback, link-local
// (169.254) and interfaces that are down are left out.
func candidateAddrs(ifaces []iface, routeIP string) []model.Address {
	var out []model.Address
	idx := map[string]int{}
	for _, in := range ifaces {
		if !in.Up || in.Loopback {
			continue
		}
		for _, ip := range in.IPs {
			v4 := ip.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsUnspecified() {
				continue
			}
			s := v4.String()
			if _, dup := idx[s]; dup {
				continue
			}
			idx[s] = in.Index
			out = append(out, model.Address{IP: s, Interface: in.Name, Kind: addrKind(in, v4)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if kindRank[a.Kind] != kindRank[b.Kind] {
			return kindRank[a.Kind] < kindRank[b.Kind]
		}
		if (a.IP == routeIP) != (b.IP == routeIP) {
			return a.IP == routeIP
		}
		return idx[a.IP] < idx[b.IP]
	})
	return out
}

// chooseAddr is the address for the QR code: the user's pick while the computer still has
// it, else the best candidate, else what the default route says, else loopback.
func chooseAddr(cands []model.Address, picked, routeIP string) string {
	if picked != "" {
		for _, c := range cands {
			if c.IP == picked {
				return picked
			}
		}
	}
	if len(cands) > 0 {
		return cands[0].IP
	}
	if routeIP != "" {
		return routeIP
	}
	return "127.0.0.1"
}

// addrPick is the address the user picked on the pairing page ("" for automatic). A
// Config and its copies share one.
type addrPick struct {
	mu sync.Mutex
	ip string
}

func (p *addrPick) get() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ip
}

func (p *addrPick) set(ip string) {
	p.mu.Lock()
	p.ip = ip
	p.mu.Unlock()
}

// routeIP is the address of the interface the default route leaves through, or "". No
// packet is sent: this just asks the OS which interface it would route through.
func routeIP() string {
	conn, err := net.Dial("udp4", "10.255.255.255:1")
	if err != nil {
		return ""
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}

// Addresses is the candidates for the QR code's address, best first, with the one in use
// marked. With a public URL set (a reverse proxy), the QR code holds that and there is
// nothing to choose.
func (c *Config) Addresses() []model.Address {
	if c.PublicURL != "" {
		return nil
	}
	route := routeIP()
	cands := candidateAddrs(systemIfaces(), route)
	use := chooseAddr(cands, c.pick.get(), route)
	for i := range cands {
		cands[i].Selected = cands[i].IP == use
	}
	return cands
}

// lanIP is the address phones on the home network reach this computer at.
func (c *Config) lanIP() string {
	route := routeIP()
	return chooseAddr(candidateAddrs(systemIfaces(), route), c.pick.get(), route)
}

// prefLanIP is where the picked address is kept, in the prefs table.
const prefLanIP = "lan_ip"

// Addresses lists the addresses the QR code could hold (see Config.Addresses).
func (in *Instance) Addresses() []model.Address { return in.Cfg.Addresses() }

// SetAddress picks the address the QR code holds, "" for automatic again. The choice is
// kept across restarts, and dropped by itself once the computer no longer has that address.
func (in *Instance) SetAddress(ip string) error {
	if ip != "" && net.ParseIP(ip) == nil {
		return errBadAddress
	}
	in.Cfg.pick.set(ip)
	return in.db.setPref(prefLanIP, ip)
}
