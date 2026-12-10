// Healthfolio is the desktop app: the Healthfolio server with a menu bar icon and a native
// window (drawn by MyGo, no webview). It receives Apple Health data from the iPhone app and
// keeps it in SQLite, like the headless healthsync-server.
//
//	go run ./cmd/healthsync              the app
//	go run ./cmd/healthsync --headless   just the server, as healthsync-server does
//	healthsync pair|token|stats|mcp      the same commands as healthsync-server
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
	"github.com/herosizy/healthsync-server/desktop"
	"github.com/herosizy/healthsync-server/internal/claudecfg"
	"github.com/herosizy/healthsync-server/internal/cli"
	"github.com/herosizy/healthsync-server/internal/datamove"
	"github.com/herosizy/healthsync-server/internal/explain"
	"github.com/herosizy/healthsync-server/internal/telemetry"
	"github.com/herosizy/healthsync-server/model"
	"github.com/herosizy/healthsync-server/server"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch strings.TrimLeft(args[0], "-") {
		case "headless":
			cli.Main(args[1:])
			return
		case "pair", "token", "stats", "mcp":
			// read the database in the data folder chosen in Settings, unless -data is given
			if dir := loadSettings().DataDir; dir != "" && !hasFlag(args[1:], "data") && os.Getenv("HEALTHSYNC_DATA") == "" {
				args = append([]string{args[0], "-data", dir}, args[1:]...)
			}
			cli.Main(args)
			return
		case "serve", "version", "help", "h":
			cli.Main(args)
			return
		}
	}
	h := &host{}
	h.settings = loadSettings()
	flush := telemetry.Init("desktop", mygo.App.Version(), h.settings.NoCrashReports)
	defer flush()
	defer telemetry.Recover()
	h.app = desktop.New(h, isChinese())
	// Self-updates from the GitHub releases (mygo.json "updates"), in a native window.
	mygo.Use(native.Plugin)
	updater.OnChange(h.app.Refresh)
	mygo.App.SetName("Healthfolio")
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { h.quitting = true })
	mygo.App.WhenReady(h.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	h.stopServer()
}

type host struct {
	app      *desktop.App
	win      *mygo.Window
	tray     *mygo.Tray
	quitting bool

	mu       sync.Mutex
	settings model.Settings
	inst     *server.Instance
	err      string
	synced   time.Time
}

// ---------------------------------------------------------------- desktop.Host

func (h *host) Settings() model.Settings {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.settings
}

func (h *host) SaveSettings(s model.Settings) error {
	if err := saveSettings(s); err != nil {
		return err
	}
	h.mu.Lock()
	h.settings = s
	h.mu.Unlock()
	h.stopServer()
	h.startServer()
	if _, why := h.Backend(); why != "" {
		return fmt.Errorf("%s", why)
	}
	return nil
}

func (h *host) Backend() (desktop.Backend, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.inst == nil {
		if h.err == "" {
			return nil, "starting…"
		}
		return nil, h.err
	}
	return h.inst, ""
}

func (h *host) DefaultDataDir() string { return server.DefaultDataDir() }
func (h *host) Copy(text string)       { mygo.Clipboard.WriteText(text) }
func (h *host) OpenURL(url string)     { _ = mygo.Shell.OpenExternal(url) }

func (h *host) ChooseFolder(title, start string, done func(string)) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: h.win, Title: title, DefaultPath: start,
			Directory: true, CreateDirectories: true})
		if err != nil || len(paths) == 0 {
			done("")
			return
		}
		done(paths[0])
	}()
}

func (h *host) Updates() model.Updates {
	return model.Updates{Version: mygo.App.Version(), Supported: mygo.Updater.Enabled(),
		Automatic: updater.AutomaticChecks(), Available: updater.AvailableVersion()}
}

func (h *host) CheckForUpdates() { updater.CheckForUpdates() }

// OpenAtLogin and SetOpenAtLogin are the system's own login item for this app (macOS:
// System Settings › General › Login Items; Windows: the user's Run entry; Linux: an XDG
// autostart entry), which MyGo adds and removes. A login launch starts without the window
// (see ready).
func (h *host) OpenAtLogin() bool { return mygo.App.OpenAtLogin() }

func (h *host) SetOpenAtLogin(on bool) error {
	err := mygo.App.SetOpenAtLogin(on)
	if err != nil && on && !mygo.Updater.Enabled() && runtime.GOOS == "darwin" {
		// a development build is a bare program, and macOS only takes an app as a login item
		if isChinese() {
			return fmt.Errorf("开发版不能加入登录项，请用安装好的 Healthfolio（%v）", err)
		}
		return fmt.Errorf("a development build can't be a login item; use the installed Healthfolio (%v)", err)
	}
	return err
}

// SetAutomaticUpdates checks in the background and installs what it finds, or neither.
func (h *host) SetAutomaticUpdates(on bool) {
	updater.SetAutomaticChecks(on)
	updater.SetAutomaticDownloads(on)
}

func (h *host) Update(fn func()) {
	if h.win == nil {
		mygo.RunOnMain(fn)
		return
	}
	h.win.Update(fn)
}

// AddToClaudeDesktop adds this program, run with "mcp", to the MCP servers of the Claude
// Desktop on this computer (internal/claudecfg: the file is backed up first, other keys
// are kept, and nothing is written to a file that is not JSON).
func (h *host) AddToClaudeDesktop() model.ClaudeAdd {
	home, err := os.UserHomeDir()
	if err != nil {
		return model.ClaudeAdd{Problem: "failed", Detail: err.Error()}
	}
	path := claudecfg.Path(runtime.GOOS, home, os.Getenv("APPDATA"), os.Getenv("XDG_CONFIG_HOME"))
	res, err := claudecfg.Add(path, h.StdioCommand(), []string{"mcp"}, time.Now())
	out := model.ClaudeAdd{Path: res.Path, Changed: res.Changed, Backup: res.Backup}
	var pe *claudecfg.ParseError
	switch {
	case err == nil:
	case errors.Is(err, claudecfg.ErrNotInstalled):
		out.Problem = "not_installed"
	case errors.As(err, &pe):
		out.Problem, out.Detail = "unreadable", pe.Err.Error()
	default:
		out.Problem, out.Detail = "failed", err.Error()
	}
	return out
}

// DataFolders looks at the data folder in use and at the one s names.
func (h *host) DataFolders(s model.Settings) model.DataFolders {
	from := server.ConfigFromSettings(h.Settings()).DataDir
	to := server.ConfigFromSettings(s).DataDir
	return model.DataFolders{From: from, To: to, Same: datamove.Overlap(from, to),
		FromData: datamove.Inspect(from).HasData, ToData: datamove.Inspect(to).HasData}
}

// MoveData stops the server (so that the database is at rest), copies the data folder to
// the one in s and checks the copy, and only then saves s and starts the server there.
// The old folder is never changed. When the copy fails, what it wrote is removed, the
// settings stay, and the server starts again where it was.
func (h *host) MoveData(s model.Settings, progress func(done, total int64)) error {
	from := server.ConfigFromSettings(h.Settings()).DataDir
	to := server.ConfigFromSettings(s).DataDir
	h.stopServer()
	if _, err := datamove.Copy(from, to, progress); err != nil {
		h.startServer()
		return err
	}
	return h.SaveSettings(s)
}

// ---------------------------------------------------------------- server

func (h *host) startServer() {
	cfg := server.ConfigFromSettings(h.Settings())
	in, err := server.Start(cfg, h.onEvent)
	h.mu.Lock()
	h.inst, h.err = in, ""
	if err != nil {
		h.err = err.Error()
		log.Printf("server: %v", err)
		telemetry.Error("start server", err)
	}
	h.mu.Unlock()
	h.app.Refresh()
	h.updateTray()
}

func (h *host) stopServer() {
	h.mu.Lock()
	in := h.inst
	h.inst = nil
	h.mu.Unlock()
	if in != nil {
		in.Stop()
	}
}

// onEvent runs after every sync, pairing or rejected request.
func (h *host) onEvent(e model.LogEntry) {
	h.app.Refresh()
	if e.Kind == "ingest" && e.OK {
		h.mu.Lock()
		h.synced = time.Now()
		notify := h.settings.Notify
		h.mu.Unlock()
		h.updateTray()
		if notify && e.Added > 0 {
			zh := isChinese()
			title := "Healthfolio"
			body := fmt.Sprintf("Received %d new records from %s", e.Added, e.Device)
			if zh {
				body = fmt.Sprintf("收到 %s 的 %d 条新记录", e.Device, e.Added)
			}
			_ = mygo.NewNotification(mygo.NotificationOptions{ID: "sync", Title: title, Body: body, Silent: true}).Show()
		}
	}
}

// ---------------------------------------------------------------- window and tray

func (h *host) ready() {
	if runtime.GOOS == "darwin" {
		// The Healthfolio menu in the menu bar, with "Check for Updates…" after About.
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Label: "Healthfolio", Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				updater.MenuItem(),
				mygo.Separator(),
				{Role: mygo.RoleServices},
				mygo.Separator(),
				{Role: mygo.RoleHide},
				{Role: mygo.RoleHideOthers},
				{Role: mygo.RoleUnhide},
				mygo.Separator(),
				{Role: mygo.RoleQuit},
			}},
			{Role: mygo.RoleEditMenu},
			{Role: mygo.RoleWindowMenu},
		}))
	}
	// Started by the system at login: only the menu bar (tray) icon, no window in the way.
	atLogin := mygo.App.WasOpenedAtLogin()
	h.win = mygo.NewWindow(mygo.WindowOptions{
		Title: "Healthfolio", Width: 1040, Height: 700, MinWidth: 760, MinHeight: 520,
		TitleBarStyle: mygo.TitleBarHidden, Content: ui.View(h.app.View), Hidden: atLogin,
	})
	h.win.OnClose(func(e *mygo.CloseEvent) {
		// Closing the window keeps the server running in the menu bar.
		if !h.quitting {
			e.PreventDefault()
			h.hide()
		}
	})
	var err error
	h.tray, err = mygo.NewTray(mygo.TrayOptions{ID: "healthsync", Icon: trayIcon(), IconIsTemplate: runtime.GOOS == "darwin", ToolTip: "Healthfolio"})
	if err != nil {
		log.Printf("tray: %v", err)
	} else {
		if runtime.GOOS == "linux" {
			h.tray.SetMenu(h.trayMenu())
		} else {
			h.tray.OnClick(h.show)
			h.tray.OnRightClick(func() {
				h.tray.SetMenu(h.trayMenu())
				defer h.tray.SetMenu(nil)
				h.tray.PopUpMenu()
			})
		}
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { h.tray.Destroy() })
	}
	go h.startServer()
	go h.ticker()
	if atLogin && h.tray != nil {
		h.hide()
		return
	}
	h.show()
}

func (h *host) trayMenu() *mygo.Menu {
	zh := isChinese()
	t := func(z, e string) string {
		if zh {
			return z
		}
		return e
	}
	status := t("服务器已停止", "Server stopped")
	// read once under the lock: saving the settings sets h.inst to nil for a moment
	h.mu.Lock()
	inst, synced := h.inst, h.synced
	h.mu.Unlock()
	if inst != nil {
		status = t("运行中", "Running") + " · " + strings.TrimPrefix(inst.Cfg.BaseURL(), "http://")
	}
	last := t("本次运行还没有同步", "No sync since launch")
	if !synced.IsZero() {
		last = t("最近同步 ", "Last sync ") + synced.Format("15:04")
	}
	open := func(page string) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { h.app.ShowPage(page); h.show() }
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: status, Disabled: true},
		{Label: last, Disabled: true},
		mygo.Separator(),
		{Label: t("打开 Healthfolio", "Open Healthfolio"), Click: open("overview")},
		{Label: t("配对新的 iPhone…", "Pair a New iPhone…"), Click: open("pair")},
		{Label: t("连接 AI 助手…", "Connect an AI Assistant…"), Click: open("mcp")},
		{Label: t("在浏览器打开控制面板", "Open Web Dashboard"), Click: func(*mygo.MenuItem, *mygo.Window) {
			if b, _ := h.Backend(); b != nil {
				h.OpenURL(b.DashboardURL())
			}
		}},
		mygo.Separator(),
		{Label: t("设置…", "Settings…"), Click: open("settings")},
		updater.MenuItem(),
		{Role: mygo.RoleQuit},
	})
}

func (h *host) show() {
	if runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	}
	h.win.Show()
	h.win.Focus()
	h.app.Refresh()
}

func (h *host) hide() {
	h.win.Hide()
	if runtime.GOOS == "darwin" {
		// Only the menu bar icon stays, as the server keeps running.
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
}

func (h *host) updateTray() {
	if h.tray == nil {
		return
	}
	tip := "Healthfolio"
	if b, why := h.Backend(); b == nil {
		tip += " — " + explain.Short(isChinese(), why)
	}
	h.tray.SetToolTip(tip)
}

// ticker refreshes the window every few seconds while it shows, for the pairing countdown
// and for anything the event hook missed.
func (h *host) ticker() {
	for range time.Tick(5 * time.Second) {
		visible := false
		mygo.RunOnMain(func() { visible = h.win.IsVisible() })
		if visible {
			h.app.Tick()
		}
	}
}

// trayIcon draws a heart, black on transparent for macOS to tint; pink elsewhere.
func trayIcon() []byte {
	const n = 36
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	ink := color.NRGBA{R: 255, G: 45, B: 85, A: 255}
	if runtime.GOOS == "darwin" {
		ink = color.NRGBA{A: 255}
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			// the heart curve (x²+y²-1)³ - x²y³ <= 0, scaled into the square
			fx := (float64(x) + 0.5 - n/2) / (n * 0.36)
			fy := -(float64(y) + 0.5 - n*0.47) / (n * 0.36)
			v := fx*fx + fy*fy - 1
			if v*v*v-fx*fx*fy*fy*fy <= 0 {
				img.SetNRGBA(x, y, ink)
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// ---------------------------------------------------------------- settings.json

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "HealthSync", "settings.json")
}

// hasFlag reports whether args set -name or --name.
func hasFlag(args []string, name string) bool {
	for _, a := range args {
		a = strings.TrimLeft(a, "-")
		if a == name || strings.HasPrefix(a, name+"=") {
			return true
		}
	}
	return false
}

// StdioCommand is how an AI assistant on this computer starts MCP over stdio: this app's
// own executable with "mcp".
func (h *host) StdioCommand() string {
	exe, err := os.Executable()
	if err != nil {
		return "healthsync-server"
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return exe
}

func loadSettings() model.Settings {
	var s model.Settings
	if b, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func saveSettings(s model.Settings) error {
	p := settingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func isChinese() bool {
	for _, l := range mygo.App.PreferredLanguages() {
		return strings.HasPrefix(strings.ToLower(l), "zh")
	}
	return strings.HasPrefix(strings.ToLower(os.Getenv("LANG")), "zh")
}
