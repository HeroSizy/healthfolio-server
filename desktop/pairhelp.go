package desktop

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/herosizy/healthsync-server/model"
)

// Pairing fails without a sound when the phone cannot reach the computer: the window only
// ever said "Waiting for the iPhone…". This file is what it says instead: which address
// the QR code holds (and a choice when the computer has several), the last attempt that
// was turned away and why, and after pairHelpAfter of waiting a list of things to check.

// AddressChooser is a Backend on the computer itself, which knows the computer's
// addresses. The web dashboard's backend does not have it: its QR code holds the address
// the browser reached the server at.
type AddressChooser interface {
	Addresses() []model.Address
	// SetAddress picks the address the QR code holds; "" is automatic again.
	SetAddress(ip string) error
}

// pairHelpAfter is how long the code may wait before the checklist opens by itself.
const pairHelpAfter = 20 * time.Second

// pairFailWindow is how long a failed attempt stays next to the QR code.
const pairFailWindow = 30 * time.Minute

// lastPairFailure is the newest pairing attempt that was turned away in the last half
// hour, from the pairing log (newest first), or nil. An attempt followed by a pairing
// that worked from the same address is over and not shown.
func lastPairFailure(logs []model.LogEntry, now time.Time) *model.LogEntry {
	okFrom := map[string]bool{}
	for i := range logs {
		e := logs[i]
		if e.Kind != "pair" {
			continue
		}
		if e.OK {
			if e.IP != "" {
				okFrom[e.IP] = true
			}
			continue
		}
		t, err := time.Parse(time.RFC3339, e.Time)
		if err != nil || now.Sub(t) > pairFailWindow {
			return nil // older ones are older still
		}
		if okFrom[e.IP] {
			continue
		}
		return &e
	}
	return nil
}

// pairFailAdvice is what to do about a failed attempt, by the server's message.
func (a *App) pairFailAdvice(msg string) string {
	switch {
	case strings.HasPrefix(msg, "wrong or expired code"):
		return a.t("手机发来的配对码不对或已过期。请扫现在显示的这个二维码（旧的截图不能用）。", "The phone sent a wrong or expired code. Scan the code shown now (an old screenshot won't work).")
	case strings.HasPrefix(msg, "refused: not from the local network"):
		return a.t("手机不是从家里的网络连过来的。让 iPhone 连上和这台电脑同一个 Wi-Fi，关掉蜂窝数据和 VPN 再试。", "The phone did not come from your home network. Put the iPhone on the same Wi-Fi as this computer, with cellular and VPN off, and try again.")
	case strings.HasPrefix(msg, "denied on the computer"):
		return a.t("刚才在这台电脑上点了「拒绝」。如果是点错了，在手机上再试一次。", "Someone clicked Deny on this computer. If that was a mistake, try again on the phone.")
	case strings.HasPrefix(msg, "too many"):
		return a.t("失败次数太多，暂时不接受这个地址的请求。等几分钟再试。", "Too many failed attempts from that address. Wait a few minutes and try again.")
	}
	return ""
}

var addrKinds = map[string][2]string{
	"lan": {"家里的网络", "home network"}, "vpn": {"VPN", "VPN"}, "tailscale": {"Tailscale", "Tailscale"},
	"virtual": {"虚拟网卡", "virtual"}, "other": {"其它", "other"},
}

// pickable is the addresses worth offering: the ones a phone at home could use, and
// whichever is selected.
func pickable(addrs []model.Address) []model.Address {
	var out []model.Address
	for _, ad := range addrs {
		if ad.Selected || ad.Kind == "lan" || ad.Kind == "vpn" || ad.Kind == "other" {
			out = append(out, ad)
		}
	}
	return out
}

// pairHelp goes under the QR code, on the pairing page and in the first-launch steps.
func (a *App) pairHelp(c *ui.Context, pal *palette, b Backend) {
	ui.Column(c).Gap(10).Children(func() {
		a.pairAddress(c, pal, b)
		if f := a.pairFail; f != nil {
			ui.Column(c.Key("pair-fail")).Gap(4).Padding(10, 12).Radius(10).Background(pal.dangerSoft).Border(1, pal.danger.Alpha(0.3)).Children(func() {
				who := firstNonEmpty(f.Device, a.t("一台设备", "A device"))
				if f.IP != "" {
					who += " (" + f.IP + ")"
				}
				ui.Text(c, a.t("刚才有一次配对没成功 · ", "A pairing attempt just failed · ")+ago(a.zh, f.Time)).FontSize(13).FontWeight(650).TextColor(pal.text)
				ui.Text(c, who+a.t("：", ": ")+a.logMessage(f.Message)).FontSize(12).TextColor(pal.text)
				if tip := a.pairFailAdvice(f.Message); tip != "" {
					ui.Text(c, tip).FontSize(12).TextColor(pal.textMuted)
				}
			})
		}
		// where to get the app: the camera shows nothing useful for the code without it
		ui.Text(c, a.t("iPhone 上还没有 App？在 App Store 搜索「健康册」或 Healthfolio 安装（healthfolio.herosizy.dev）。",
			"No app on the iPhone yet? Search the App Store for “Healthfolio” (健康册) and install it (healthfolio.herosizy.dev).")).
			FontSize(12).TextColor(pal.textMuted)
		waiting := a.pair != nil && time.Since(a.pairSince) > pairHelpAfter
		if a.pair != nil && !waiting && !a.pairHelpOpen {
			c.After(time.Until(a.pairSince.Add(pairHelpAfter)) + 50*time.Millisecond)
		}
		if !waiting && !a.pairHelpOpen {
			if ui.Button(c.Key("pair-help-open"), a.t("连不上？", "Not connecting?")).AlignSelf(ui.Start).Clicked() {
				a.pairHelpOpen = true
			}
			return
		}
		a.pairChecklist(c, pal)
	})
}

// pairChecklist is what to check when the phone does not get through.
func (a *App) pairChecklist(c *ui.Context, pal *palette) {
	url := firstNonEmpty(a.ov.BaseURL, "http://…:8787")
	if a.pair != nil && a.pair.URL != "" {
		url = a.pair.URL
	}
	port := url[strings.LastIndex(url, ":")+1:]
	box := ui.Column(c.Key("pair-help")).Gap(7).Padding(12, 14).Radius(10).Background(pal.warnSoft).Border(1, pal.warn.Alpha(0.3)).
		Transition(ui.ElementTransition{Enter: &ui.Motion{Y: 6, Opacity: 0}, Animation: &ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}})
	box.Children(func() {
		ui.Text(c, a.t("连不上？按顺序看这几样", "Not connecting? Check these, in order")).FontSize(13).FontWeight(650).TextColor(pal.text)
		for i, s := range [][2]string{
			{"同一个 Wi-Fi：iPhone 和这台电脑要连着同一个路由器。访客网络、手机热点、蜂窝数据都不行。",
				"Same Wi-Fi: the iPhone and this computer must be on the same router. A guest network, a hotspot or cellular won't work."},
			{"关掉 VPN 和代理：两边都先关掉再试。电脑有好几个地址时，在上面选「家里的网络」那个。",
				"VPN and proxies off, on both, then try again. If this computer has several addresses, pick the “home network” one above."},
			{"防火墙：电脑问「是否允许 Healthfolio 接受传入连接 / 查找本地网络上的设备」时要点允许；装了别的防火墙就放行 Healthfolio（端口 " + port + "）。",
				"Firewall: when the computer asks whether Healthfolio may accept incoming connections or find devices on the local network, allow it; in any other firewall, let Healthfolio through (port " + port + ")."},
			{"试一下通不通：在 iPhone 的 Safari 里打开 " + url + "/health 。能看到一行文字说明网络是通的，重新扫码；打不开就是上面三样之一。",
				"Test the path: open " + url + "/health in Safari on the iPhone. A line of text means the network is fine, so scan again; nothing means one of the three above."},
			{"iPhone 上：设置 › 隐私与安全性 › 本地网络，确认「健康册」开着。",
				"On the iPhone: Settings › Privacy & Security › Local Network, and make sure Healthfolio is on."},
		} {
			ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Text(c, itoa(i+1)).FontSize(11).FontWeight(700).TextColor(pal.warn).Width(14).Shrink(0)
				ui.Text(c, a.t(s[0], s[1])).FontSize(12).TextColor(pal.text).Grow(1).MinWidth(0).Selectable()
			})
		}
	})
}

// pairAddress says which address the QR code holds, and offers the others when the
// computer has more than one a phone could use.
func (a *App) pairAddress(c *ui.Context, pal *palette, b Backend) {
	ac, _ := b.(AddressChooser)
	list := pickable(a.addrs)
	if ac == nil || len(list) == 0 {
		return
	}
	var cur model.Address
	for _, ad := range list {
		if ad.Selected {
			cur = ad
		}
	}
	label := func(ad model.Address) string {
		k := addrKinds[ad.Kind]
		return ad.IP + " · " + a.t(k[0], k[1]) + " · " + ad.Interface
	}
	ui.Column(c.Key("pair-addr")).Gap(6).Children(func() {
		if len(list) == 1 {
			ui.Text(c, a.t("二维码里是这台电脑的地址 ", "The code holds this computer's address, ")+label(cur)).FontSize(12).TextColor(pal.textMuted)
		} else {
			ui.Text(c, a.t("这台电脑有好几个地址，二维码里用的是选中的这个。手机连不上时换一个试试：",
				"This computer has several addresses; the code holds the selected one. If the phone can't connect, try another:")).FontSize(12).TextColor(pal.textMuted)
			ui.Row(c).Gap(6).Wrap().Children(func() {
				for _, ad := range list {
					r := ui.ButtonBase(c.Key("addr-"+ad.IP)).Height(28).Padding(0, 10).Radius(14).AlignItems(ui.Center).Label(label(ad))
					fg := pal.text
					switch {
					case ad.Selected:
						r.Background(pal.accentSoft).Border(1, pal.accent.Alpha(0.45))
						fg = pal.accent
					case r.Hovered():
						r.Background(pal.rowHover)
					default:
						r.Background(pal.chip)
					}
					r.Children(func() {
						ui.Text(c, label(ad)).FontSize(12).FontWeight(map[bool]int{true: 650, false: 500}[ad.Selected]).TextColor(fg).SingleLine()
					})
					if r.Clicked() && !ad.Selected {
						a.pickAddress(ac, ad.IP)
					}
				}
			})
		}
		if cur.Kind == "vpn" {
			ui.Text(c, a.t("现在用的是 VPN 的地址，iPhone 多半连不上。先关掉 VPN，或者选「家里的网络」的地址。",
				"This is a VPN's address, which the iPhone most likely can't reach. Turn the VPN off, or pick a “home network” address.")).
				FontSize(12).FontWeight(600).TextColor(pal.warn)
		}
	})
}

// pickAddress changes the QR code's address; the code stays, the QR is drawn again.
func (a *App) pickAddress(ac AddressChooser, ip string) {
	for i := range a.addrs {
		a.addrs[i].Selected = a.addrs[i].IP == ip
	}
	go func() {
		err := ac.SetAddress(ip)
		a.host.Update(func() {
			if err != nil {
				a.toast = a.explain(err)
			}
		})
		a.Refresh()
	}()
}
