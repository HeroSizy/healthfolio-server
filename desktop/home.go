package desktop

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/herosizy/healthsync-server/model"
)

// The overview leads with what the checkups say: the items of the latest report that are
// outside their reference range, the latest reports, and how a few items moved from
// report to report. Syncing is one line; the phones, the records per day and the storage
// follow further down, as before. checkups.go picks what shows; this file draws it.

// loadHome reads the items of the latest reports, for the overview's out-of-range list and
// its trends. It runs in load, off the main thread and one at a time; what it read is kept
// until the list of reports changes, so the ticks every few seconds read nothing.
func (a *App) loadHome(b Backend, person string, rows []model.ReportRow) []model.Report {
	rows = newestFirst(rows)
	sig := homeSignature(person, rows)
	if sig == a.homeSig && (a.homeComplete || time.Since(a.homeRead) < time.Minute) {
		return a.homeDetails
	}
	var details []model.Report
	complete := true
	for _, r := range rows[:min(len(rows), homeDetails)] {
		d, err := b.ReportDetail(person, r.ID)
		if err != nil {
			complete = false // tried again in a minute
			continue
		}
		details = append(details, d.Report)
	}
	a.homeSig, a.homeDetails, a.homeComplete, a.homeRead = sig, details, complete, time.Now()
	return details
}

// openTrend shows how one checkup item changed across the reports.
func (a *App) openTrend(key string) { a.trendKey = key }

// DemoTrend opens the trend of the first out-of-range item once the data is there, and
// DemoPerson shows another person's data (preview only).
func (a *App) DemoTrend() { a.demoTrend = true }

func (a *App) DemoPerson(id string) {
	a.person = id
	a.Refresh()
}

func (a *App) overviewPage(c *ui.Context, pal *palette) {
	if a.trendKey != "" {
		if len(a.home.history[a.trendKey]) > 0 {
			a.trendPage(c, pal)
			return
		}
		a.trendKey = ""
	}
	o := a.ov
	a.header(c, pal, a.t("概览", "Overview"), a.t("体检报告、变化趋势，和 iPhone 同步来的健康数据", "Your checkups, how they change, and the health data your iPhone syncs"), func() {
		if !a.narrow {
			a.syncLine(c, pal)
		}
	})
	a.personBar(c, pal)
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(4, a.gutter(), 22, a.gutter()).Gap(18).Children(func() {
			if a.narrow {
				// no room beside the title: the line about syncing comes first
				ui.Row(c).Children(func() { a.syncLine(c, pal) })
			}
			switch kind := homeEmpty(len(a.reports), len(phoneStatuses(a.devices, time.Now()))); {
			case !a.homeReady:
				a.empty(c, pal, a.t("正在读取…", "Loading…"), 90)
			case kind != emptyNone:
				a.checkupsEmpty(c, pal, kind)
			default:
				a.attentionSection(c, pal)
				a.latestReportsSection(c, pal)
				a.trendsSection(c, pal)
			}
			a.healthDataSection(c, pal)
			a.familySection(c, pal)
			// syncing in detail
			a.phonesSection(c, pal)
			a.section(c, pal, a.t("每天的记录", "Records per day"), a.t("最近 30 天，按数据本身的日期", "Last 30 days, by the day they were taken"), nil, func() {
				a.activityChart(c, pal, o.Activity)
			})
			a.storageSection(c, pal, o.Storage)
		})
	})
}

// healthDataSection is the health data from the iPhone: the types, and one of them day by
// day.
func (a *App) healthDataSection(c *ui.Context, pal *palette) {
	o := a.ov
	if len(o.Stats.Types) == 0 {
		// nothing to pick a type from: one line instead of two empty boxes
		a.section(c, pal, a.t("健康数据", "Health data"), "", nil, func() {
			a.empty(c, pal, a.t("还没有 iPhone 同步来的健康数据", "No health data from an iPhone yet"), 90)
		})
		return
	}
	// side by side, or one above the other in a narrow window
	pair := ui.Row(c).Gap(16).AlignItems(ui.Stretch)
	half := func(grow float32) ui.Element { return ui.Column(c).Grow(grow).Basis(0).MinWidth(0) }
	if a.narrow {
		pair = ui.Column(c).Gap(16)
		half = func(float32) ui.Element { return ui.Column(c).MinWidth(0) }
	}
	pair.Children(func() {
		half(1).Children(func() {
			a.section(c, pal, a.t("健康数据", "Health data"), plural(o.Stats.Total, a.zh, "条记录", "record"), nil, func() { a.typesList(c, pal) })
		})
		half(1.4).Children(func() {
			title := a.t("选择一个类型", "Pick a type")
			unit := ""
			if a.selType != "" {
				title = a.typeLabel(a.selType)
				if len(a.daily) > 0 && a.daily[0].Unit != "" {
					unit = a.daily[0].Unit
				}
			}
			a.section(c, pal, title, unit, func() {
				if ui.Segmented(c, &a.dayRange, "7d", "30d", "1y").Changed() {
					go a.loadDaily()
				}
			}, func() { a.dailyChart(c, pal) })
		})
	})
}

// syncLine is syncing in one quiet line: up to date, or what is in the way. A click goes
// to the details: the phones further down this page, the sync history, or pairing.
func (a *App) syncLine(c *ui.Context, pal *palette) {
	s := syncSummary(phoneStatuses(a.devices, time.Now()), a.ov.LastSync)
	dot, text, more := pal.ok, "", a.t("同步记录", "Sync history")
	open := func() { a.page = "history"; a.Refresh() }
	dev := ""
	if l := a.ov.LastSync; l != nil {
		dev = devLabel(l.Device)
		if dev == "shared token" {
			dev = a.t("共享令牌", "shared token")
		}
	}
	switch s.Kind {
	case syncNoPhone:
		dot, text, more = pal.textFaint, a.t("还没有配对 iPhone", "No iPhone paired yet"), a.t("去配对", "Pair one")
		open = func() { a.page = "pair"; a.Refresh() }
	case syncNever:
		dot, text = pal.textFaint, a.t("已配对，还没有收到数据", "Paired, nothing received yet")
	case syncStale:
		dot, more = pal.warn, a.t("看看原因", "See why")
		text = a.t("「"+s.Phone+"」已经 "+itoa(s.Days)+" 天没有同步了", s.Phone+" hasn't synced for "+itoa(s.Days)+" days")
		if s.More > 0 {
			text += a.t("，另有 "+itoa(s.More)+" 台也是", ", and "+itoa(s.More)+" more")
		}
		open = func() { a.revealPhones = true }
	case syncFailed:
		dot = pal.danger
		text = a.t("上一次同步失败 · "+dev+" · "+ago(true, a.ov.LastSync.Time), "The last sync failed · "+dev+" · "+ago(false, a.ov.LastSync.Time))
	default:
		text = a.t("已同步 · "+dev+" "+ago(true, a.ov.LastSync.Time), "Up to date · "+dev+" synced "+ago(false, a.ov.LastSync.Time))
	}
	r := ui.ButtonBase(c.Key("sync-line")).Padding(5, 10).Radius(10).AlignItems(ui.Center).Gap(7).MinWidth(0).MaxWidth(460).
		Label(text + " · " + more)
	if r.Hovered() {
		r.Background(pal.rowHover)
	}
	r.Children(func() {
		ui.Box(c).Size(7, 7).Radius(4).Background(dot).Shrink(0)
		ui.Text(c, text).FontSize(12).TextColor(pal.textMuted).MinWidth(0).SingleLine().Ellipsis("…")
		ui.Text(c, more+" ›").FontSize(12).TextColor(pal.textFaint).NoWrap().Shrink(0)
	})
	if r.Clicked() {
		open()
	}
}

// checkupsEmpty says how checkup reports get here, when there are none: they are imported
// on the phone, so with no phone paired the first step is pairing.
func (a *App) checkupsEmpty(c *ui.Context, pal *palette, kind emptyKind) {
	ui.Column(c.Key("no-checkups")).Gap(8).Padding(16, 18).Radius(12).Background(pal.inset).AlignItems(ui.Start).Children(func() {
		ui.Text(c, a.t("还没有体检报告", "No checkups yet")).FontSize(14).FontWeight(650).TextColor(pal.text)
		if kind == emptyNoPhone {
			ui.Text(c, a.t(
				"体检报告是从 iPhone 来的：先把 iPhone 和这台电脑配对，再在「健康册」App 里导入报告（PDF 或照片），同步后它就会出现在这里。",
				"Checkups come from your iPhone: pair it with this computer first, then import a report (a PDF or photos) in the Healthfolio app. It shows up here after the next sync.",
			)).FontSize(13).TextColor(pal.textMuted).MaxWidth(620)
			if ui.PrimaryButton(c, a.t("配对 iPhone", "Pair an iPhone")).Margin(4, 0, 0, 0).Clicked() {
				a.page = "pair"
				a.Refresh()
			}
			return
		}
		ui.Text(c, a.t(
			"在 iPhone 的「健康册」App 里导入体检报告（PDF 或照片），下一次同步后它就会出现在这里：哪些项目超出了参考范围、每一项这几年怎么变，还有报告原件。",
			"Import a checkup report (a PDF or photos) in the Healthfolio app on your iPhone. After the next sync it shows up here: what is outside its reference range, how each item changes over the years, and the original pages.",
		)).FontSize(13).TextColor(pal.textMuted).MaxWidth(620)
	})
}

// dirLabel says which way a value is off, in a word or two.
func (a *App) dirLabel(d direction) string {
	switch d {
	case dirHigh:
		return a.t("偏高 ↑", "High ↑")
	case dirLow:
		return a.t("偏低 ↓", "Low ↓")
	case dirOut:
		return a.t("超出范围", "Out of range")
	}
	return ""
}

func (a *App) dirChip(c *ui.Context, pal *palette, d direction) {
	if d == dirNone {
		return
	}
	ui.Text(c, a.dirLabel(d)).FontSize(11).FontWeight(600).TextColor(pal.danger).Padding(2, 8).Radius(10).
		Background(pal.dangerSoft).NoWrap().Shrink(0)
}

// valueUnit is an item's result as the report has it: "6.1 %".
func valueUnit(it model.ReportItem) string {
	s := valueText(it.Value)
	if it.Unit != "" {
		s += " " + it.Unit
	}
	return s
}

// attentionSection lists the items of the latest checkup that are outside their reference
// range: the name, which way, the value and the range. A click shows the item's trend.
func (a *App) attentionSection(c *ui.Context, pal *palette) {
	h := a.home
	if h.Latest == nil {
		return
	}
	latest := *h.Latest
	calm := func(msg string) {
		ui.Row(c.Key("calm")).AlignItems(ui.Center).Gap(10).Padding(12, 14).Radius(10).Background(pal.inset).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(pal.ok).Shrink(0)
			ui.Text(c, msg).FontSize(13).TextColor(pal.text).Grow(1).MinWidth(0)
			if ui.Button(c, a.t("查看报告", "Open report")).Clicked() {
				a.OpenReport(latest.ID)
			}
		})
	}
	switch {
	case !h.LatestRead && latest.Flagged == 0, h.LatestRead && len(h.Attention) == 0:
		a.section(c, pal, a.t("最近一次体检", "Latest checkup"), latest.Date, nil, func() {
			calm(a.t(itoa(latest.Items)+" 项结果都在参考范围内", "All "+plural(latest.Items, false, "", "result")+" are within their reference ranges"))
		})
		return
	case !h.LatestRead:
		// the items could not be read: say how many, and offer the report
		a.section(c, pal, a.t("需要留意", "Worth a look"), latest.Date, nil, func() {
			ui.Row(c.Key("unread")).AlignItems(ui.Center).Gap(10).Padding(12, 14).Radius(10).Background(pal.inset).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(pal.danger).Shrink(0)
				ui.Text(c, a.outOfRange(latest)).FontSize(13).TextColor(pal.text).Grow(1).MinWidth(0)
				if ui.Button(c, a.t("查看报告", "Open report")).Clicked() {
					a.OpenReport(latest.ID)
				}
			})
		})
		return
	}
	n := len(h.Attention)
	sub := a.t(latest.Date+" 体检 · ", "Checkup of "+latest.Date+" · ") + a.outOfRange(latest)
	if a.narrow {
		sub = latest.Date
	}
	a.section(c, pal, a.t("需要留意", "Worth a look"), sub, nil, func() {
		ui.Column(c).Radius(10).Background(pal.inset).Padding(4).Gap(1).Children(func() {
			for _, at := range h.Attention[:min(n, homeAttention)] {
				it := at.Item
				row := ui.ButtonBase(c.Key("att-"+at.Key)).Padding(9, 10).Radius(8).AlignItems(ui.Center).Gap(10).
					Label(it.Name + " " + valueUnit(it) + " " + a.dirLabel(at.Dir)).
					Tooltip(a.t("看这一项历次体检的变化", "See how this item changed across checkups"))
				if row.Hovered() {
					row.Background(pal.rowHover)
				}
				row.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, it.Name).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine()
						if it.Range != "" {
							ui.Text(c, a.t("参考范围 ", "Reference range ")+it.Range).FontSize(11).TextColor(pal.textFaint).SingleLine()
						}
					})
					ui.Text(c, valueUnit(it)).FontSize(13).FontWeight(650).TextColor(pal.danger).NoWrap()
					a.dirChip(c, pal, at.Dir)
					ui.Text(c, "›").FontSize(15).TextColor(pal.textFaint)
				})
				if row.Clicked() {
					a.openTrend(at.Key)
				}
			}
			if rest := n - homeAttention; rest > 0 {
				more := ui.ButtonBase(c.Key("att-more")).Padding(9, 10).Radius(8)
				if more.Hovered() {
					more.Background(pal.rowHover)
				}
				more.Children(func() {
					ui.Text(c, a.t("另外 "+itoa(rest)+" 项，在报告里看 ›", plural(rest, false, "", "more item")+" in the report ›")).FontSize(12).TextColor(pal.textMuted)
				})
				if more.Clicked() {
					a.OpenReport(latest.ID)
				}
			}
		})
	})
}

// outOfRange is a report in a few words: "3 of 46 items outside their reference range".
func (a *App) outOfRange(r model.ReportRow) string {
	if r.Flagged == 0 {
		return a.t(itoa(r.Items)+" 项都在范围内", "all "+itoa(r.Items)+" within range")
	}
	return a.t(
		fmt.Sprintf("%d 项里有 %d 项超出参考范围", r.Items, r.Flagged),
		fmt.Sprintf("%d of %d items outside their reference range", r.Flagged, r.Items))
}

// latestReportsSection lists the latest reports: date, where, and how many items are out
// of range. A click opens the report.
func (a *App) latestReportsSection(c *ui.Context, pal *palette) {
	h := a.home
	a.section(c, pal, a.t("最近的体检报告", "Latest checkups"), a.t("共 "+itoa(h.Total)+" 份", itoa(h.Total)+" in all"), func() {
		if ui.Button(c, a.t("全部报告 ›", "All checkups ›")).Clicked() {
			a.rv = reportView{}
			a.page = "reports"
			a.Refresh()
		}
	}, func() {
		ui.Column(c).Radius(10).Background(pal.inset).Padding(4).Gap(1).Children(func() {
			for _, r := range h.Reports {
				name := firstNonEmpty(r.Title, r.Institution)
				row := ui.ButtonBase(c.Key("rep-"+r.ID)).Padding(9, 10).Radius(8).AlignItems(ui.Center).Gap(12).
					Label(r.Date + " " + name + " " + a.outOfRange(r))
				if row.Hovered() {
					row.Background(pal.rowHover)
				}
				row.Children(func() {
					ui.Text(c, r.Date).FontSize(13).FontWeight(600).TextColor(pal.text).NoWrap().Shrink(0)
					ui.Text(c, name).FontSize(13).TextColor(pal.textMuted).Grow(1).MinWidth(0).SingleLine()
					short := a.t(itoa(r.Items)+" 项都在范围内", "All "+itoa(r.Items)+" in range")
					if r.Flagged > 0 {
						short = a.t(fmt.Sprintf("%d 项里 %d 项超出范围", r.Items, r.Flagged), fmt.Sprintf("%d of %d out of range", r.Flagged, r.Items))
					}
					res := ui.Text(c, short).FontSize(12).NoWrap()
					if r.Flagged > 0 {
						res.TextColor(pal.danger).FontWeight(600)
					} else {
						res.TextColor(pal.textMuted)
					}
					ui.Text(c, "›").FontSize(15).TextColor(pal.textFaint)
				})
				if row.Clicked() {
					a.OpenReport(r.ID)
				}
			}
		})
	})
}

// month is a date's year and month, for the ends of a small trend.
func month(date string) string {
	if len(date) >= 7 {
		return date[:7]
	}
	return date
}

// trendsSection shows a few items as small lines across the reports, the ones out of
// range first. A click shows the item's whole trend.
func (a *App) trendsSection(c *ui.Context, pal *palette) {
	h := a.home
	if len(h.Trends) == 0 {
		if h.Total == 1 {
			ui.Text(c, a.t("有了第二份体检报告，这里会画出每一项的变化。", "With a second checkup, this page shows how each item changed.")).
				FontSize(12).TextColor(pal.textFaint)
		}
		return
	}
	a.section(c, pal, a.t("变化趋势", "Trends"), a.t("同一个项目在历次体检里的数值", "The same item from checkup to checkup"), nil, func() {
		ui.Row(c).Gap(12).Wrap().AlignItems(ui.Stretch).Children(func() {
			for _, t := range h.Trends {
				last := t.last()
				card := ui.ButtonBase(c.Key("tr-"+t.Key)).Grow(1).Basis(a.tileBasis()).MinWidth(0).Padding(12, 14).Radius(12).
					Background(pal.inset).AlignItems(ui.Stretch).Label(t.Name + " " + valueUnit(last.Item)).
					Transition(ui.ElementTransition{Colors: true, Duration: 140 * time.Millisecond})
				if card.Hovered() {
					card.Background(pal.inset.Mix(pal.text, 0.04))
				}
				card.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, t.Name).FontSize(12).TextColor(pal.textMuted).SingleLine()
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							v := ui.Text(c, valueText(last.Item.Value)).FontSize(20).FontWeight(650).NoWrap()
							if last.Dir != dirNone {
								v.TextColor(pal.danger)
							} else {
								v.TextColor(pal.text)
							}
							ui.Text(c, t.Unit).FontSize(11).TextColor(pal.textFaint).MinWidth(0).SingleLine()
							ui.Spacer(c)
							a.dirChip(c, pal, last.Dir)
						})
						a.sparkline(c, pal, t)
						ui.Text(c, month(t.Points[0].Date)+" → "+month(last.Date)+" · "+a.t(itoa(len(t.Points))+" 次", itoa(len(t.Points))+" values")).
							FontSize(11).TextColor(pal.textFaint).SingleLine()
					})
				})
				if card.Clicked() {
					a.openTrend(t.Key)
				}
			}
		})
	})
}

// sparkline is a trend without axes: the line, and a dot for each value, red where the
// report flagged it.
func (a *App) sparkline(c *ui.Context, pal *palette, t trendCard) {
	vals := make([]float64, len(t.Points))
	for i, p := range t.Points {
		vals[i] = p.Num
	}
	lo, hi := chart.Extent(vals...)
	if hi == lo {
		lo, hi = lo-1, hi+1
	}
	y := chart.NewLinear(lo, hi)
	xs, ys := make([]float32, len(vals)), make([]float32, len(vals))
	for i, v := range vals {
		xs[i] = float32(i) / float32(len(vals)-1)
		ys[i] = y.At(v)
	}
	ui.Box(c.Key("spark-" + t.Key)).Height(40).Draw(func(p *ui.Painter, r ui.Rect) {
		in := ui.Rect{X: r.X + 5, Y: r.Y + 6, W: r.W - 10, H: r.H - 12}
		p.StrokePath(chart.Line(in, xs, ys, chart.CurveMonotone), 2, pal.accent.Alpha(0.75))
		for i := range xs {
			col := pal.accent
			if t.Points[i].Dir != dirNone {
				col = pal.danger
			}
			x, yy := chart.X(in, xs[i]), chart.Y(in, ys[i])
			p.Fill(ui.Rect{X: x - 4, Y: yy - 4, W: 8, H: 8}, pal.inset, 4)
			p.Fill(ui.Rect{X: x - 3, Y: yy - 3, W: 6, H: 6}, col, 3)
		}
	})
}

// ---------------------------------------------------------------- one item's trend

// trendPage is one checkup item across the reports: the latest value, the line with the
// reference range behind it, and every result with its report.
func (a *App) trendPage(c *ui.Context, pal *palette) {
	rs := a.home.history[a.trendKey] // oldest first
	newest := rs[len(rs)-1]
	sub := a.t("出现在 "+itoa(len(rs))+" 份体检报告里", "In "+plural(len(rs), false, "", "checkup"))
	a.header(c, pal, newest.Item.Name, sub, func() {
		if ui.Button(c, a.t("‹ 概览", "‹ Overview")).Clicked() {
			a.trendKey = ""
		}
	})
	pts := chartPoints(rs)
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(4, a.gutter(), 22, a.gutter()).Gap(18).Children(func() {
			// the latest result in plain words
			ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(14, 16).Radius(12).Background(pal.inset).Wrap().Children(func() {
				v := ui.Text(c, valueText(newest.Item.Value)).FontSize(24).FontWeight(650).NoWrap()
				if newest.Dir != dirNone {
					v.TextColor(pal.danger)
				} else {
					v.TextColor(pal.text)
				}
				ui.Text(c, newest.Item.Unit).FontSize(12).TextColor(pal.textMuted).NoWrap()
				a.dirChip(c, pal, newest.Dir)
				ui.Spacer(c)
				ui.Column(c).Gap(2).AlignItems(ui.End).Children(func() {
					ui.Text(c, a.t("最近一次："+newest.Date, "Latest: "+newest.Date)).FontSize(12).TextColor(pal.textMuted).SingleLine()
					if newest.Item.Range != "" {
						ui.Text(c, a.t("参考范围 ", "Reference range ")+newest.Item.Range).FontSize(12).TextColor(pal.textMuted).SingleLine()
					}
				})
			})
			switch {
			case len(pts) >= 2:
				unit := pts[len(pts)-1].Item.Unit
				a.section(c, pal, a.t("变化", "Over time"), unit, nil, func() { a.trendChart(c, pal, pts) })
			case newest.HasNum:
				a.empty(c, pal, a.t("目前只有一次数值，下一次体检有这一项时这里会画出变化。", "One value so far. A line shows here once another checkup has this item."), 90)
			default:
				a.empty(c, pal, a.t("这一项的结果不是数字，没有曲线可画。", "This result isn't a number, so there is no line to draw."), 90)
			}
			a.section(c, pal, a.t("每一次的结果", "Every result"), "", nil, func() {
				ui.Column(c).Radius(10).Background(pal.inset).Padding(4).Gap(1).Children(func() {
					for i := len(rs) - 1; i >= 0; i-- {
						r := rs[i]
						row := ui.ButtonBase(c.Key("rd-"+r.ReportID)).Padding(9, 10).Radius(8).AlignItems(ui.Center).Gap(12).
							Label(r.Date + " " + valueUnit(r.Item) + " " + a.dirLabel(r.Dir)).
							Tooltip(a.t("打开这份报告", "Open this report"))
						if row.Hovered() {
							row.Background(pal.rowHover)
						}
						row.Children(func() {
							ui.Text(c, r.Date).FontSize(13).FontWeight(600).TextColor(pal.text).NoWrap().Shrink(0)
							ui.Text(c, a.reportName(r.ReportID)).FontSize(13).TextColor(pal.textMuted).Grow(1).MinWidth(0).SingleLine()
							if r.Item.Range != "" && !a.narrow {
								ui.Text(c, r.Item.Range).FontSize(12).TextColor(pal.textFaint).NoWrap()
							}
							v := ui.Text(c, valueUnit(r.Item)).FontSize(13).NoWrap()
							if r.Dir != dirNone {
								v.TextColor(pal.danger).FontWeight(650)
							} else {
								v.TextColor(pal.text).FontWeight(550)
							}
							a.dirChip(c, pal, r.Dir)
							ui.Text(c, "›").FontSize(15).TextColor(pal.textFaint)
						})
						if row.Clicked() {
							a.OpenReport(r.ReportID)
						}
					}
				})
			})
		})
	})
}

// reportName is a report's title or institution, by its id.
func (a *App) reportName(id string) string {
	for _, r := range a.reports {
		if r.ID == id {
			return firstNonEmpty(r.Title, r.Institution)
		}
	}
	return ""
}

// trendChart draws an item's values across the reports, with the reference range of the
// latest one as a band behind the line. Values the report flagged are red.
func (a *App) trendChart(c *ui.Context, pal *palette, pts []reading) {
	vals := make([]float64, len(pts))
	labels := make([]string, len(pts))
	for i, p := range pts {
		vals[i] = p.Num
		labels[i] = p.Date
	}
	lo, hi := chart.Extent(vals...)
	nonNegative := lo >= 0
	last := pts[len(pts)-1].Item
	rng, ranged := parseRange(last.Range)
	if ranged {
		if rng.hasLo {
			lo, hi = min(lo, rng.lo), max(hi, rng.lo)
		}
		if rng.hasHi {
			lo, hi = min(lo, rng.hi), max(hi, rng.hi)
		}
	}
	pad := (hi - lo) * 0.15
	if pad == 0 {
		pad = max(math.Abs(hi)*0.1, 1)
	}
	y := chart.NewLinear(lo-pad, hi+pad).Nice(4)
	if nonNegative && y.Lo < 0 {
		y.Lo = 0
	}
	yt := y.Ticks(4)
	for i := range yt {
		yt[i].Label = num(yt[i].Value)
	}
	x := chart.NewBand(labels...)
	xt := x.Ticks()
	if len(xt) > 6 {
		for i := range xt {
			xt[i].Label = month(xt[i].Label)
		}
	}
	xs, ys := make([]float32, len(vals)), make([]float32, len(vals))
	for i, v := range vals {
		xs[i], ys[i] = x.At(i), y.At(v)
	}
	label := func(side chart.Side, tick chart.Tick) {
		ui.Text(c, tick.Label).NoWrap().FontSize(10).TextColor(pal.textFaint)
	}
	plot := chart.Plot(c.Key("trend-"+a.trendKey), chart.Axes{Left: yt, Bottom: xt, Label: label}, func(area ui.Element) {
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, t := range yt {
				p.Line(r.X, chart.Y(r, t.At), r.X+r.W, chart.Y(r, t.At), 1, pal.divider)
			}
			p.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 2, pal.accent)
		})
		if ranged {
			bandLo, bandHi := y.Lo, y.Hi
			if rng.hasLo {
				bandLo = rng.lo
			}
			if rng.hasHi {
				bandHi = rng.hi
			}
			chart.Rect(c.Key("range"), chart.Span{Lo: 0, Hi: 1}, y.Span(bandLo, bandHi)).Background(pal.ok.Alpha(0.10))
		}
		for i, pt := range pts {
			col := pal.accent
			if pt.Dir != dirNone {
				col = pal.danger
			}
			tip := pt.Date + "  " + valueUnit(pt.Item)
			if l := a.dirLabel(pt.Dir); l != "" {
				tip += "  " + l
			}
			chart.Point(c.Key("pt-"+itoa(i)), xs[i], ys[i], 12, 12).Radius(6).Background(col).Border(2, pal.card).Tooltip(tip)
		}
	})
	plot.Height(230).Gap(6)
	if ranged {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Box(c).Size(14, 8).Radius(2).Background(pal.ok.Alpha(0.25)).Shrink(0)
			ui.Text(c, a.t("参考范围 "+last.Range+"（按最近一次报告）", "Reference range "+last.Range+" (as the latest report has it)")).
				FontSize(11).TextColor(pal.textFaint)
			ui.Box(c).Size(8, 8).Radius(4).Background(pal.danger).Margin(0, 0, 0, 10).Shrink(0)
			ui.Text(c, a.t("报告标为异常的数值", "Values the report flagged")).FontSize(11).TextColor(pal.textFaint)
		})
	}
}
