package server

import (
	"net"
	"path/filepath"
	"testing"

	"github.com/herosizy/healthsync-server/model"
)

func ips(s ...string) []net.IP {
	var out []net.IP
	for _, a := range s {
		out = append(out, net.ParseIP(a))
	}
	return out
}

func addrList(c []model.Address) []string {
	var out []string
	for _, a := range c {
		out = append(out, a.IP+" "+a.Interface+" "+a.Kind)
	}
	return out
}

func TestCandidateAddrs(t *testing.T) {
	// a Mac on Wi-Fi with Ethernet too, a corporate VPN that took the default route,
	// Tailscale, and Docker's bridge
	ifaces := []iface{
		{Name: "lo0", Index: 1, Up: true, Loopback: true, IPs: ips("127.0.0.1", "::1")},
		{Name: "utun4", Index: 20, Up: true, PointToPoint: true, IPs: ips("10.8.0.6")},
		{Name: "utun5", Index: 21, Up: true, PointToPoint: true, IPs: ips("100.101.102.103", "fd7a:115c:a1e0::1")},
		{Name: "en1", Index: 7, Up: true, IPs: ips("192.168.1.23", "fe80::1c2:3")},
		{Name: "en0", Index: 6, Up: true, IPs: ips("192.168.1.10", "192.168.1.10")},
		{Name: "en5", Index: 9, Up: false, IPs: ips("192.168.9.9")},
		{Name: "bridge100", Index: 30, Up: true, IPs: ips("192.168.64.1")},
		{Name: "awdl0", Index: 12, Up: true, IPs: ips("169.254.10.1")},
	}
	got := addrList(candidateAddrs(ifaces, "10.8.0.6"))
	want := []string{
		"192.168.1.10 en0 lan", // the home network first, though the VPN has the default route
		"192.168.1.23 en1 lan",
		"10.8.0.6 utun4 vpn",
		"100.101.102.103 utun5 tailscale",
		"192.168.64.1 bridge100 virtual",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("candidate %d: got %q, want %q", i, got[i], want[i])
		}
	}
	// among two home addresses, the default route's goes first
	if c := candidateAddrs(ifaces, "192.168.1.23"); c[0].IP != "192.168.1.23" {
		t.Errorf("the default route's address should lead its kind, got %v", addrList(c))
	}
	// Linux names
	linux := []iface{
		{Name: "docker0", Index: 3, Up: true, IPs: ips("172.17.0.1")},
		{Name: "wg0", Index: 4, Up: true, IPs: ips("10.0.0.2")},
		{Name: "tun0", Index: 5, Up: true, IPs: ips("10.9.0.2")},
		{Name: "eth0", Index: 2, Up: true, IPs: ips("203.0.113.5")},
		{Name: "wlan0", Index: 6, Up: true, IPs: ips("192.168.0.8")},
	}
	got = addrList(candidateAddrs(linux, ""))
	want = []string{"192.168.0.8 wlan0 lan", "203.0.113.5 eth0 other", "10.0.0.2 wg0 vpn", "10.9.0.2 tun0 vpn", "172.17.0.1 docker0 virtual"}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("linux: got %v, want %v", got, want)
		}
	}
}

func TestChooseAddr(t *testing.T) {
	cands := []model.Address{{IP: "192.168.1.10", Kind: "lan"}, {IP: "10.8.0.6", Kind: "vpn"}}
	for _, c := range []struct {
		name          string
		cands         []model.Address
		picked, route string
		want          string
	}{
		{"automatic: the home network, not the VPN with the default route", cands, "", "10.8.0.6", "192.168.1.10"},
		{"the user's pick", cands, "10.8.0.6", "192.168.1.10", "10.8.0.6"},
		{"a pick the computer no longer has is dropped", cands, "192.168.7.7", "", "192.168.1.10"},
		{"only a VPN: use it", cands[1:], "", "10.8.0.6", "10.8.0.6"},
		{"no interfaces: the default route", nil, "", "192.168.5.5", "192.168.5.5"},
		{"nothing at all", nil, "192.168.1.10", "", "127.0.0.1"},
	} {
		if got := chooseAddr(c.cands, c.picked, c.route); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

// The pick is kept in the database and read again when the server starts.
func TestAddressPickIsKept(t *testing.T) {
	db, err := OpenDB(filepath.Join(t.TempDir(), "health.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := &Config{DataDir: t.TempDir(), Port: 8799}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}
	in := &Instance{Cfg: cfg, db: db}
	if err := in.SetAddress("not an address"); err == nil {
		t.Error("a bad address must be refused")
	}
	if err := in.SetAddress("192.168.1.10"); err != nil {
		t.Fatal(err)
	}
	if got := db.pref(prefLanIP); got != "192.168.1.10" || cfg.pick.get() != "192.168.1.10" {
		t.Errorf("pick not kept: pref %q, config %q", got, cfg.pick.get())
	}
	if err := in.SetAddress(""); err != nil {
		t.Fatal(err)
	}
	if got := db.pref(prefLanIP); got != "" {
		t.Errorf("automatic should clear the pref, got %q", got)
	}
	// with a public URL there is nothing to choose
	cfg.PublicURL = "https://health.example.com"
	if a := cfg.Addresses(); a != nil {
		t.Errorf("a public URL leaves no candidates, got %v", a)
	}
	if got := cfg.BaseURL(); got != "https://health.example.com" {
		t.Errorf("BaseURL = %s", got)
	}
}
