// Package desktop is the native window of the Healthfolio desktop app, drawn with MyGo's
// package ui. It knows nothing about SQLite or HTTP: it reads everything through Backend,
// so the same views run in the app and, with sample data, in a browser preview.
package desktop

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/herosizy/healthsync-server/model"
)

// Backend is the running server.
//
// The calls about health data take person: whose data, by person id ("" for the server's
// owner).
type Backend interface {
	Overview(person string) model.Overview
	Logs(limit int, before int64, kind string) ([]model.LogEntry, error)
	Devices() ([]model.Device, error)
	RevokeDevice(id int64) error
	DeleteDevice(id int64) error
	RenameDevice(id int64, name string) error
	SetMCPEnabled(on bool) error
	SkillMD() string
	Reports(person string) ([]model.ReportRow, error)
	ReportDetail(person, id string) (model.ReportDetail, error)
	// ReportPage is page n (from 0) of an original of a report as an image, at most width
	// pixels wide: the server draws PDF pages, so the window needs no PDF viewer.
	ReportPage(person, id, file string, n, width int) (model.PageImage, error)
	Daily(person, typ string, days int) ([]model.DailyPoint, error)
	// SetDevicePerson moves a phone (or an AI token) to another person; SetDeviceFamily
	// lets a phone manage every person or only its own.
	SetDevicePerson(id int64, person string) error
	SetDeviceFamily(id int64, on bool) error
	// MergePeople moves everything of one person into another and removes the first.
	MergePeople(from, into string) error
	NewPairCode() (model.PairInfo, error)
	CurrentPair() (model.PairInfo, bool)
	CancelPair()
	Pending() []model.PendingPair
	AnswerPending(id string, allow bool) bool
	NewMCPToken(name string) (model.MCPConnect, error)
	DashboardURL() string
}

// Host is what the app around the window provides.
type Host interface {
	Settings() model.Settings
	// SaveSettings stores the settings and restarts the server with them.
	SaveSettings(model.Settings) error
	// Backend is the running server, or nil with the reason it isn't running.
	Backend() (Backend, string)
	DefaultDataDir() string
	// StdioCommand is the executable an AI assistant runs with "mcp" for stdio.
	StdioCommand() string
	Copy(text string)
	OpenURL(url string)
	// ChooseFolder asks for a folder and calls done with it ("" if cancelled), on any goroutine.
	ChooseFolder(title, start string, done func(path string))
	// Update runs fn on the main thread and redraws the window.
	Update(fn func())
	// Updates is the state of the app's self-updates; CheckForUpdates checks as the user
	// asked, in the update window; SetAutomaticUpdates turns background checks on or off.
	Updates() model.Updates
	CheckForUpdates()
	SetAutomaticUpdates(on bool)
}

// App is the window's state. The view and Update callbacks run on the main thread.
type App struct {
	host Host
	zh   bool
	page string
	web  bool // the web dashboard: no settings, no onboarding (SetWeb)
	// narrow is a window under narrowWidth (a phone's browser): a top bar instead of the
	// sidebar, and sections stacked instead of side by side
	narrow bool

	// person is whose data the overview and the checkups show, by id ("" for the owner);
	// merging is a person whose "merge into…" waits for a second click on mergeInto
	person    string
	merging   string
	mergeInto string

	// loaded data
	ov         model.Overview
	logs       []model.LogEntry
	logKind    int
	moreLogs   bool
	devices    []model.Device
	renaming   int64 // the device whose name is being edited, or 0
	renameText string
	reports    []model.ReportRow
	pair       *model.PairInfo
	pairQR     *ui.Bitmap
	// pairing help (pairhelp.go): since when the current code waits, the last attempt
	// turned away, the computer's addresses, and whether the checklist was opened by hand
	pairSince    time.Time
	pairFail     *model.LogEntry
	addrs        []model.Address
	pairHelpOpen bool
	pending      []model.PendingPair
	// the AI assistants page (mcppage.go): which client's steps show, the tokens made in
	// this session by client id (a token cannot be read back later), the client whose
	// "new token" waits for a second click, and how adding to Claude Desktop went
	mcpClient   int
	mcpTokens   map[string]*model.MCPConnect
	mcpReplace  string
	mcpBusy     bool
	mcpManual   bool
	mcpAdvanced bool
	claudeAdd   *model.ClaudeAdd
	selType     string
	daily       []model.DailyPoint
	dayRange    int // index into dayRanges
	typeFilter  string

	logList  ui.ListState
	devList  ui.ListState
	typeList ui.ListState
	repList  ui.ListState

	// settings form
	form      model.Settings
	formPort  string
	formDirty bool
	saveErr   string
	// changing the data folder (datafolder.go): what is in the two folders, asked before
	// saving; and the copy under way ("" when none)
	dataAsk  *model.DataFolders
	dataBusy string
	// loginItem is whether the app starts at login, read when the settings open
	loginItem bool

	ob      onboarding
	rv      reportView // the checkup report open, if any (report.go)
	repPick int        // the row of the reports list just clicked, or -1

	// the overview's checkups (home.go): what shows, whether the person's reports have
	// loaded, the item whose trend is open ("" for none), and a click on the line about
	// syncing that asks for the phones further down
	home         homeModel
	homeReady    bool
	trendKey     string
	revealPhones bool
	demoTrend    bool
	// the items of the latest reports as last read, for which list of reports, and when;
	// only load touches these (loadHome)
	homeSig      string
	homeDetails  []model.Report
	homeComplete bool
	homeRead     time.Time

	toast   string
	loading sync.Mutex

	// what changed since the last load (noticeChanges)
	loaded   bool
	syncKey  string    // the last sync seen
	pulse    string    // the sync the status light pulses for
	paired   string    // a phone that just paired
	pairedAt time.Time // when it did
}

var dayRanges = []int{7, 30, 365}

func New(host Host, zh bool) *App {
	a := &App{host: host, zh: zh, page: "overview", dayRange: 1}
	a.logList.RoundRows, a.repList.RoundRows = true, true
	a.repPick = -1
	a.repList.Selected = &a.repPick
	a.resetForm()
	return a
}

// SetWeb makes the window the web dashboard: the server's settings and the first-launch
// guide are the desktop app's, so they are left out.
func (a *App) SetWeb() { a.web = true }

// t picks the Chinese or the English string.
func (a *App) t(zh, en string) string {
	if a.zh {
		return zh
	}
	return en
}

// ShowPage switches to a page (used by the tray menu).
func (a *App) ShowPage(p string) {
	a.page = p
	a.Refresh()
}

// Refresh reloads what the current page shows, off the main thread.
func (a *App) Refresh() {
	go a.load()
}

func (a *App) load() {
	if !a.loading.TryLock() {
		return
	}
	defer a.loading.Unlock()
	b, _ := a.host.Backend()
	if b == nil {
		a.host.Update(func() {})
		return
	}
	person := a.person
	ov := b.Overview(person)
	kinds := []string{"", "ingest", "report", "pair", "auth", "hook"}
	logs, _ := b.Logs(200, 0, kinds[a.logKind])
	devs, _ := b.Devices()
	reps, _ := b.Reports(person)
	details := a.loadHome(b, person, reps)
	pend := b.Pending()
	var pair *model.PairInfo
	if p, ok := b.CurrentPair(); ok {
		pair = &p
	}
	var daily []model.DailyPoint
	if a.selType != "" {
		daily, _ = b.Daily(person, a.selType, dayRanges[a.dayRange])
	}
	// what the pairing help shows, while someone is pairing
	var addrs []model.Address
	var pairFail *model.LogEntry
	if a.page == "pair" || a.ob.show {
		if ac, ok := b.(AddressChooser); ok {
			addrs = ac.Addresses()
		}
		pairLogs, _ := b.Logs(20, 0, "pair")
		pairFail = lastPairFailure(pairLogs, time.Now())
	}
	a.host.Update(func() {
		if a.person != person {
			return // another person was chosen meanwhile; their load follows
		}
		a.noticeChanges(ov, devs)
		a.ov, a.logs, a.devices, a.reports, a.pending, a.daily = ov, logs, devs, reps, pend, daily
		a.home, a.homeReady = buildHome(reps, details), true
		if a.demoTrend && len(a.home.Attention) > 0 {
			a.demoTrend, a.trendKey = false, a.home.Attention[0].Key
		}
		a.addrs, a.pairFail = addrs, pairFail
		a.moreLogs = len(logs) == 200
		a.setPair(pair)
		a.decideOnboarding()
		if a.selType == "" && len(ov.Stats.Types) > 0 {
			a.selType = ov.Stats.Types[0].Type
			go a.loadDaily()
		}
	})
}

// noticeChanges compares what just loaded with what showed: a new sync makes the status
// light pulse once and says so; a phone that paired gets a confirmation on the pairing
// page. The first load only takes note.
func (a *App) noticeChanges(ov model.Overview, devs []model.Device) {
	sync := ""
	if s := ov.LastSync; s != nil {
		sync = s.Time + "/" + itoa(s.Received) + "/" + itoa(s.Added)
	}
	if a.loaded && sync != "" && sync != a.syncKey && recent(ov.LastSync.Time) {
		a.pulse = sync
		if s := ov.LastSync; s.Added > 0 {
			a.toast = a.t(
				"收到 "+devLabel(s.Device)+" 的 "+itoa(s.Added)+" 条新数据",
				itoa(s.Added)+" new records from "+devLabel(s.Device))
		}
	}
	a.syncKey = sync
	if a.loaded {
		known := map[int64]bool{}
		for _, d := range a.devices {
			known[d.ID] = true
		}
		for _, d := range devs {
			if !known[d.ID] && d.Scope != "mcp" {
				a.paired, a.pairedAt = d.Name, time.Now()
			}
		}
	}
	a.loaded = true
}

// recent is a time in the last two minutes: news worth a toast, not a sync from hours ago
// found when the window opens again.
func recent(iso string) bool {
	t, err := time.Parse(time.RFC3339, iso)
	return err == nil && time.Since(t) < 2*time.Minute
}

func devLabel(name string) string {
	if name == "" {
		return "iPhone"
	}
	return name
}

func (a *App) loadDaily() {
	b, _ := a.host.Backend()
	if b == nil || a.selType == "" {
		return
	}
	typ, days, person := a.selType, dayRanges[a.dayRange], a.person
	d, _ := b.Daily(person, typ, days)
	a.host.Update(func() {
		if a.selType == typ && a.person == person {
			a.daily = d
		}
	})
}

func (a *App) setPair(p *model.PairInfo) {
	if p == nil {
		a.pair, a.pairQR = nil, nil
		return
	}
	if a.pair == nil || a.pair.Link != p.Link || a.pairQR == nil {
		a.pairQR = qrBitmap(p.Link)
	}
	if a.pair == nil || a.pair.Code != p.Code {
		// a new code: the 20 seconds before the checklist opens start again
		a.pairSince = time.Now()
	}
	a.pair = p
}

// Tick is called every few seconds while the window shows, to pick up new syncs.
func (a *App) Tick() { a.Refresh() }

// View draws the window.
func (a *App) View(c *ui.Context) {
	pal := paletteFor(c)
	c.SetTheme(themed(c, pal))
	if a.toast != "" {
		c.Toast(a.toast)
		a.toast = ""
	}
	bar := c.TitleBar()
	w, _ := c.Size()
	a.narrow = w < narrowWidth
	row := ui.Row(c).Fill().AlignItems(ui.Stretch)
	backdrop(c, row, pal)
	if a.ob.show {
		row.Children(func() { a.onboardingView(c, pal) })
		return
	}
	page := func() {
		// each page rises into place as it opens
		ui.Column(c.Key("page-" + a.page)).Grow(1).MinHeight(0).Transition(ui.ElementTransition{
			Enter:     &ui.Motion{Y: 10, Opacity: 0},
			Animation: &ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut},
		}).Children(func() { a.content(c, pal) })
	}
	if a.narrow {
		// a phone's browser: the pages as tabs along the top, the page under them
		row.Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				a.topBar(c, pal)
				card := raised(ui.Column(c).Grow(1).MinHeight(0).Radius(14).Margin(0, 8, 8, 8), pal).Clip()
				card.Children(page)
			})
		})
		return
	}
	row.Children(func() {
		a.sidebar(c, pal, bar)
		ui.Column(c).Grow(1).MinWidth(0).Padding(10, 10, 10, 0).DragWindow().Children(func() {
			card := raised(ui.Column(c).Grow(1).MinHeight(0).Radius(14), pal).Clip()
			card.Children(page)
		})
	})
}

// stack is a centered row, or a column in a narrow window.
func (a *App) stack(c *ui.Context, gap float32) ui.Element {
	if a.narrow {
		return ui.Column(c).Gap(gap).AlignItems(ui.Stretch)
	}
	return ui.Row(c).Gap(gap).AlignItems(ui.Center)
}

// tileBasis lets four overview tiles share a row, or two in a narrow window.
func (a *App) tileBasis() float32 {
	if a.narrow {
		return 120
	}
	return 170
}

// gutter is the space at the sides of a page.
func (a *App) gutter() float32 {
	if a.narrow {
		return 14
	}
	return 22
}

// narrowWidth is the window width under which the sidebar becomes a bar on top: the web
// dashboard on a phone.
const narrowWidth = 640

func (a *App) content(c *ui.Context, pal *palette) {
	b, why := a.host.Backend()
	if b == nil && a.page != "settings" {
		a.stopped(c, pal, why)
		return
	}
	switch a.page {
	case "history":
		a.historyPage(c, pal)
	case "pair":
		a.pairPage(c, pal)
	case "mcp":
		a.mcpPage(c, pal)
	case "reports":
		a.reportsPage(c, pal)
	case "settings":
		a.settingsPage(c, pal)
	default:
		a.overviewPage(c, pal)
	}
}

func (a *App) stopped(c *ui.Context, pal *palette, why string) {
	ui.Column(c).Fill().Center().Gap(10).Padding(40).Children(func() {
		ui.Text(c, a.t("服务器没有运行", "The server isn't running")).FontSize(18).FontWeight(600)
		ui.Text(c, a.explainText(why)).TextColor(pal.textMuted).TextAlign(ui.Center).MaxWidth(480).Selectable()
		if !a.web && ui.PrimaryButton(c, a.t("打开设置", "Open Settings")).Clicked() {
			a.page = "settings"
		}
	})
}

// header is a page's title row inside the card.
func (a *App) header(c *ui.Context, pal *palette, title, sub string, trailing func()) {
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(12).Padding(18, a.gutter(), 10, a.gutter()).DragWindow().Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(20).FontWeight(650).TextColor(pal.text).SingleLine()
			if sub != "" {
				ui.Text(c, sub).FontSize(12).TextColor(pal.textMuted).SingleLine()
			}
		})
		if trailing != nil {
			trailing()
		}
	})
}

func ago(zh bool, iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		if zh {
			return "从未"
		}
		return "never"
	}
	d := time.Since(t)
	pick := func(z, e string) string {
		if zh {
			return z
		}
		return e
	}
	switch {
	case d < time.Minute:
		return pick("刚刚", "just now")
	case d < time.Hour:
		return itoa(int(d.Minutes())) + pick(" 分钟前", " min ago")
	case d < 24*time.Hour:
		return itoa(int(d.Hours())) + pick(" 小时前", " h ago")
	}
	return itoa(int(d.Hours()/24)) + pick(" 天前", " d ago")
}

func when(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	t = t.Local()
	if t.YearDay() == time.Now().YearDay() && t.Year() == time.Now().Year() {
		return t.Format("15:04")
	}
	return t.Format("01-02 15:04")
}

// DemoPairHelp opens the pairing checklist without the 20 seconds of waiting (preview only).
func (a *App) DemoPairHelp() { a.pairHelpOpen = true }

// DemoMCP shows the AI assistants page for one client (by id, such as "claude_code"), as
// if its token had just been made when token is set (preview only).
func (a *App) DemoMCP(client string, token bool) {
	for i, cl := range mcpClients {
		if cl.id != client {
			continue
		}
		a.mcpClient = i
		if token {
			go func() {
				b, _ := a.host.Backend()
				m, _ := b.NewMCPToken(cl.token)
				a.host.Update(func() { a.mcpTokens = map[string]*model.MCPConnect{cl.id: &m} })
			}()
		}
	}
}
