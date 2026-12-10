package desktop

import (
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/herosizy/healthsync-server/model"
)

// staleAfter is how long a paired phone may stay away before the overview says so. A
// phone at home syncs several times a day; a weekend away is not worth a warning.
const staleAfter = 3 * 24 * time.Hour

// phoneStatus is when a paired phone was last in touch with the server.
type phoneStatus struct {
	Device model.Device
	// Last is when the phone last reached the server (its pairing, if never since).
	Last time.Time
	// Stale: nothing for longer than staleAfter; Days is for how many whole days.
	Stale bool
	Days  int
}

// phoneStatuses is the paired phones (no AI tokens, no revoked devices) with when each was
// last in touch, the ones longest away first.
func phoneStatuses(devs []model.Device, now time.Time) []phoneStatus {
	var out []phoneStatus
	for _, d := range devs {
		if d.Revoked || d.Scope == "mcp" {
			continue
		}
		p := phoneStatus{Device: d}
		for _, s := range []string{d.LastSeen, d.Created} {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				p.Last = t
				break
			}
		}
		if !p.Last.IsZero() {
			if away := now.Sub(p.Last); away > staleAfter {
				p.Stale, p.Days = true, int(away.Hours()/24)
			}
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.Before(out[j].Last) })
	return out
}

// phonesSection lists the paired phones with when each last connected. A phone away for
// more than three days gets a plain warning with the usual causes: a server that is off
// or unreachable fails without a sound on the phone, so this is where it shows.
func (a *App) phonesSection(c *ui.Context, pal *palette) {
	phones := phoneStatuses(a.devices, time.Now())
	if len(phones) == 0 {
		return
	}
	var stale []phoneStatus
	for _, p := range phones {
		if p.Stale {
			stale = append(stale, p)
		}
	}
	a.section(c, pal, a.t("手机", "Phones"), a.t("每台配对的 iPhone 最近一次连上这台电脑", "When each paired iPhone last reached this computer"), nil, func() {
		ui.Column(c).Radius(10).Background(pal.inset).Padding(4).Children(func() {
			for i, p := range phones {
				if i > 0 {
					ui.Box(c).Height(1).Background(pal.divider).Margin(0, 10)
				}
				ui.Row(c.Key("ph-"+itoa(int(p.Device.ID)))).AlignItems(ui.Center).Gap(10).Padding(9, 12).Children(func() {
					dot := pal.ok
					if p.Stale {
						dot = pal.warn
					}
					ui.Box(c).Size(8, 8).Radius(4).Background(dot).Shrink(0)
					ui.Text(c, p.Device.Name).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine()
					if p.Device.PersonName != "" && len(a.ov.People) > 1 {
						ui.Text(c, p.Device.PersonName).FontSize(12).TextColor(pal.textFaint).SingleLine()
					}
					ui.Spacer(c)
					last, tip := "–", ""
					if !p.Last.IsZero() {
						last, tip = ago(a.zh, p.Last.Format(time.RFC3339)), p.Last.Local().Format("2006-01-02 15:04")
					}
					t := ui.Text(c, last).FontSize(12).TextColor(pal.textMuted).SingleLine().Tooltip(tip)
					if p.Stale {
						t.TextColor(pal.warn).FontWeight(600)
					}
				})
			}
		})
		if len(stale) == 0 {
			return
		}
		why := ui.Column(c.Key("stale")).Gap(6).Padding(12, 14).Radius(10).Background(pal.warnSoft).Border(1, pal.warn.Alpha(0.35))
		if a.revealPhones {
			// the line about syncing at the top of the overview was clicked
			why.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
			a.revealPhones = false
		}
		why.Children(func() {
			for _, p := range stale {
				ui.Text(c, a.t(
					"「"+p.Device.Name+"」已经 "+itoa(p.Days)+" 天没有同步了",
					p.Device.Name+" hasn't synced for "+itoa(p.Days)+" days")).FontSize(13).FontWeight(650).TextColor(pal.text)
			}
			ui.Text(c, a.t("常见原因：", "The usual causes:")).FontSize(12).TextColor(pal.textMuted)
			for _, why := range [][2]string{
				{"这台电脑关机或睡眠了，或者 Healthfolio 没在运行（可以在「设置」里打开「登录时自动启动」）。", "This computer was off or asleep, or Healthfolio wasn't running (turn on “Start at login” in Settings)."},
				{"手机连的是别的 Wi-Fi，或在用蜂窝数据：回到和这台电脑同一个网络就会补上。", "The phone was on another Wi-Fi or on cellular: it catches up once it is back on this computer's network."},
				{"很久没打开「健康册」App：在 iPhone 上打开它一次，它会把这几天的数据一起发过来。", "The Healthfolio app hasn't been opened for a while: open it once on the iPhone and it sends the missing days."},
			} {
				ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
					ui.Box(c).Size(4, 4).Radius(2).Background(pal.textMuted).Margin(7, 0, 0, 2).Shrink(0)
					ui.Text(c, a.t(why[0], why[1])).FontSize(12).TextColor(pal.textMuted).Grow(1).MinWidth(0)
				})
			}
		})
	})
}
