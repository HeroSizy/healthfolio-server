package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"time"

	"github.com/herosizy/healthsync-server/model"
)

// Sample is a Backend and Host with made-up data, for the browser preview and screenshots.
type Sample struct {
	settings model.Settings
	pair     *model.PairInfo
	update   func(func())
	devices  []model.Device

	manualUpdates bool
	mcpOff        bool
	loginItem     bool

	// PairTrouble shows the pairing page as when a phone cannot get through: a VPN's
	// address beside the home one, and an attempt that was turned away (#pair-trouble).
	PairTrouble bool
	addr        string // the address picked for the QR code

	// Empty shows the window as on a computer that was set up but has no phone paired and
	// no data yet (#empty).
	Empty bool

	lastSync *model.LogEntry // set by SimulateSync
	extra    int             // records added by SimulateSync
	merged   []string        // people merged away
}

// SimulateSync makes a sync arrive, for checking the animations in the preview.
func (s *Sample) SimulateSync(added int) {
	s.lastSync = &model.LogEntry{Time: time.Now().Format(time.RFC3339), Kind: "ingest", Device: "iPhone", OK: true, Received: added + 12, Added: added}
	s.extra += added
}

// SimulatePair makes a phone pair (preview only).
func (s *Sample) SimulatePair(name string) {
	now := time.Now().Format(time.RFC3339)
	s.devices = append([]model.Device{{ID: int64(len(s.devices) + 10), Name: name, Created: now, LastSeen: now, LastIP: "192.168.1.55", Scope: "device"}}, s.devices...)
	s.pair = nil
}

func NewSample(update func(func())) *Sample {
	now := time.Now()
	return &Sample{update: update, devices: []model.Device{
		{ID: 4, Name: "Lin's iPhone", Created: now.AddDate(0, 0, -3).Format(time.RFC3339), LastSeen: now.Add(-5*24*time.Hour - 3*time.Hour).Format(time.RFC3339), LastIP: "192.168.1.51",
			Scope: "device", Person: "lin", PersonName: "Lin"},
		{ID: 3, Name: "Cursor", Created: now.Add(-2 * time.Hour).Format(time.RFC3339), LastSeen: now.Add(-20 * time.Minute).Format(time.RFC3339), LastIP: "192.168.1.20", Scope: "mcp"},
		{ID: 2, Name: "iPhone", Created: now.AddDate(0, 0, -12).Format(time.RFC3339), LastSeen: now.Add(-3 * time.Minute).Format(time.RFC3339), LastIP: "192.168.1.42",
			Scope: "device", Person: "me", PersonName: "Zen", Family: true},
		{ID: 1, Name: "Old iPhone", Created: now.AddDate(0, -2, 0).Format(time.RFC3339), LastSeen: now.AddDate(0, 0, -40).Format(time.RFC3339), LastIP: "192.168.1.37", Revoked: true, Scope: "device"},
	}}
}

func wave(i int, base, amp float64) float64 {
	return base + amp*math.Sin(float64(i)*0.7) + amp*0.4*math.Cos(float64(i)*1.9)
}

func (s *Sample) Overview(person string) model.Overview {
	o := s.overview()
	if s.Empty {
		o.Stats, o.Activity, o.Devices, o.Reports, o.LastSync, o.MCPLocal = model.Stats{}, nil, 0, 0, nil, nil
		o.Storage = model.Storage{}
		o.Person = model.Person{ID: "me", Owner: true}
		o.People = []model.Person{o.Person}
		return o
	}
	o.People = s.people()
	o.Person = o.People[0]
	for _, p := range o.People {
		if p.ID == person {
			o.Person = p
		}
	}
	if !o.Person.Owner {
		o.Stats.Total, o.Reports = o.Person.Records, o.Person.Reports
		if o.Person.Records == 0 {
			o.Stats.Types = nil
		}
	}
	return o
}

func (s *Sample) overview() model.Overview {
	now := time.Now()
	act := make([]model.DayCount, 30)
	for i := range act {
		act[i] = model.DayCount{Day: now.AddDate(0, 0, i-29).Format("2006-01-02"), Records: int(wave(i, 900, 380)), Added: int(wave(i, 900, 380)), Syncs: 6}
	}
	act[11].Added, act[11].Fails = 0, 2
	last := model.LogEntry{Time: now.Add(-3 * time.Minute).Format(time.RFC3339), Kind: "ingest", Device: "iPhone", OK: true, Received: 412, Added: 388}
	if s.lastSync != nil {
		last = *s.lastSync
		act[29].Records += s.extra
	}
	return model.Overview{
		Name: "Home server", Version: "0.0.15", Protocol: 2, OS: "mac", BaseURL: "http://192.168.1.10:8787", TailscaleURL: "http://100.101.102.103:8787", MCPURL: "http://192.168.1.10:8787/mcp",
		DataDir: "~/Library/Application Support/HealthSync", Outputs: []model.Output{{Kind: "sqlite", Where: "health.db"}},
		Stats: model.Stats{Total: 184_327 + s.extra, Types: []model.TypeStat{
			{Type: "HKQuantityTypeIdentifierHeartRate", Count: 96_210}, {Type: "HKQuantityTypeIdentifierActiveEnergyBurned", Count: 41_088},
			{Type: "HKQuantityTypeIdentifierStepCount", Count: 22_431}, {Type: "HKQuantityTypeIdentifierDistanceWalkingRunning", Count: 18_920},
			{Type: "HKCategoryTypeIdentifierSleepAnalysis", Count: 3_102}, {Type: "HKQuantityTypeIdentifierRestingHeartRate", Count: 812},
			{Type: "HKQuantityTypeIdentifierOxygenSaturation", Count: 640}, {Type: "HKQuantityTypeIdentifierBodyMass", Count: 88},
		}},
		Activity: act, Devices: 2, Reports: 3, LastSync: &last, PairModes: []string{"dialog", "code"}, MCPEnabled: !s.mcpOff,
		MCPLocal: []model.MCPUse{{Client: "claude-ai", LastUsed: now.Add(-2 * time.Minute).Format(time.RFC3339)}},
		Storage: model.Storage{Total: 542_410_000, DiskFree: 187_300_000_000, DiskSize: 494_380_000_000, Parts: []model.StoragePart{
			{Kind: "database", Bytes: 534_800_000, Files: 3, Path: "~/Library/Application Support/HealthSync/health.db"},
			{Kind: "reports", Bytes: 7_350_000, Files: 9, Path: "~/Library/Application Support/HealthSync/reports"},
			{Kind: "chats", Bytes: 246_000, Files: 14, Path: "~/Library/Application Support/HealthSync/chats"},
			{Kind: "settings", Bytes: 3_100, Files: 1, Path: "~/Library/Application Support/HealthSync/settings"},
			{Kind: "other", Bytes: 11_000, Files: 3, Path: "~/Library/Application Support/HealthSync"},
		}},
	}
}

// Addresses and SetAddress make Sample an AddressChooser.
func (s *Sample) Addresses() []model.Address {
	out := []model.Address{{IP: "192.168.1.10", Interface: "en0", Kind: "lan"}}
	if s.PairTrouble {
		out = append(out, model.Address{IP: "10.8.0.6", Interface: "utun4", Kind: "vpn"})
	}
	for i := range out {
		out[i].Selected = out[i].IP == firstNonEmpty(s.addr, "192.168.1.10")
	}
	return out
}

func (s *Sample) SetAddress(ip string) error {
	s.addr = ip
	if s.pair != nil {
		s.pair.URL = "http://" + ip + ":8787"
		s.pair.Link = "healthsync://pair?code=" + s.pair.Code + "&name=Mac+mini&url=http%3A%2F%2F" + ip + "%3A8787"
	}
	return nil
}

func (s *Sample) Logs(limit int, before int64, kind string) ([]model.LogEntry, error) {
	now := time.Now()
	var out []model.LogEntry
	if s.PairTrouble && (kind == "" || kind == "pair") {
		out = append(out, model.LogEntry{ID: 101, Time: now.Add(-2 * time.Minute).Format(time.RFC3339), Kind: "pair", Device: "iPhone",
			IP: "10.8.0.14", Message: "refused: not from the local network or Tailscale"})
	}
	for i := 0; i < 40; i++ {
		e := model.LogEntry{ID: int64(100 - i), Time: now.Add(-time.Duration(i*47+3) * time.Minute).Format(time.RFC3339), Kind: "ingest", Device: "iPhone",
			IP: "192.168.1.42", Received: 300 + i*7, Added: 280 + i*5, Bytes: 24_000 + i*900, DurationMS: 4 + i%5, OK: true,
			Types: []string{"HKQuantityTypeIdentifierHeartRate", "HKQuantityTypeIdentifierStepCount", "HKQuantityTypeIdentifierActiveEnergyBurned"}}
		switch i {
		case 4:
			e = model.LogEntry{ID: e.ID, Time: e.Time, Kind: "report", Device: "iPhone", IP: e.IP, Received: 46, Added: 46, OK: true, Message: "2026-10 体检"}
		case 7:
			e = model.LogEntry{ID: e.ID, Time: e.Time, Kind: "auth", IP: "192.168.1.77", Message: "bad token on /ingest"}
		case 9:
			e = model.LogEntry{ID: e.ID, Time: e.Time, Kind: "pair", Device: "AI assistant", OK: true, Message: "MCP token created in the app"}
		}
		if kind == "" || kind == e.Kind {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Sample) Devices() ([]model.Device, error) {
	if s.Empty {
		return nil, nil
	}
	return s.devices, nil
}
func (s *Sample) RevokeDevice(id int64) error {
	for i := range s.devices {
		if s.devices[i].ID == id {
			s.devices[i].Revoked = true
		}
	}
	return nil
}
func (s *Sample) DeleteDevice(id int64) error { return nil }
func (s *Sample) SetMCPEnabled(on bool) error { s.mcpOff = !on; return nil }
func (s *Sample) SkillMD() string             { return "---\nname: healthsync\n---\n" }
func (s *Sample) RenameDevice(id int64, name string) error {
	for i := range s.devices {
		if s.devices[i].ID == id {
			s.devices[i].Name = name
		}
	}
	return nil
}
func (s *Sample) Reports(person string) ([]model.ReportRow, error) {
	if person == "mum" {
		return []model.ReportRow{{ID: "m", Date: "2026-09-02", Institution: "City hospital", Items: 38, Flagged: 3, Received: time.Now().AddDate(0, 0, -5).Format(time.RFC3339)}}, nil
	}
	if person == "lin" || s.Empty {
		return []model.ReportRow{}, nil
	}
	return []model.ReportRow{
		{ID: "a", Date: "2026-10-18", Institution: "Annual checkup", Items: 46, Flagged: 3, Received: time.Now().Add(-3 * time.Hour).Format(time.RFC3339)},
		{ID: "b", Date: "2025-10-11", Institution: "Annual checkup", Items: 44, Flagged: 2, Received: time.Now().AddDate(0, 0, -20).Format(time.RFC3339)},
		{ID: "c", Date: "2024-09-27", Institution: "Annual checkup", Items: 41, Flagged: 1, Received: time.Now().AddDate(0, 0, -20).Format(time.RFC3339)},
	}, nil
}

// sampleItems are the lines of the made-up checkup, top to bottom on its one page: name,
// unit and range, then the value in the 2026, 2025 and 2024 reports ("H" after a value the
// report flags as high).
var sampleItems = [][6]string{
	{"Glucose (fasting)", "mmol/L", "3.9-6.1", "5.9", "5.6", "5.3"},
	{"HbA1c", "%", "4.0-6.0", "6.1 H", "5.9", "5.7"},
	{"Total cholesterol", "mmol/L", "<5.2", "5.6 H", "5.4 H", "5.1"},
	{"LDL cholesterol", "mmol/L", "<3.4", "3.7 H", "3.5 H", "3.2"},
	{"HDL cholesterol", "mmol/L", ">1.0", "1.3", "1.2", "1.3"},
	{"Triglycerides", "mmol/L", "<1.7", "1.4", "1.6", "1.9 H"},
	{"ALT", "U/L", "7-40", "28", "31", "35"},
	{"Creatinine", "µmol/L", "59-104", "82", "80", "79"},
}

// sampleReports are the made-up reports by id: the date, and which column of sampleItems
// has the values.
var sampleReports = map[string]struct {
	date string
	col  int
}{"a": {"2026-10-18", 3}, "b": {"2025-10-11", 4}, "c": {"2024-09-27", 5}, "m": {"2026-09-02", 3}}

func (s *Sample) ReportDetail(_, id string) (model.ReportDetail, error) {
	r, ok := sampleReports[id]
	if !ok {
		return model.ReportDetail{}, fmt.Errorf("no report %q", id)
	}
	rep := model.Report{ID: id, Date: r.date, Institution: "Annual checkup"}
	for i, it := range sampleItems {
		value, flag, _ := strings.Cut(it[r.col], " ")
		rep.Items = append(rep.Items, model.ReportItem{Name: it[0], Value: value, Unit: it[1], Range: it[2], Flag: flag,
			Location: &model.ItemLocation{File: "report.pdf", Page: 0, X: 0.08, Y: 0.2 + 0.07*float64(i), W: 0.84, H: 0.05}})
	}
	return model.ReportDetail{Report: rep, Files: []model.ReportFile{{Name: "report.pdf", Size: 412_000, Type: "application/pdf"}}}, nil
}

// ReportPage draws a plain page with a row for each item where its location says.
func (s *Sample) ReportPage(_, id, file string, n, width int) (model.PageImage, error) {
	w, h := width, width*1414/1000
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.NRGBA{255, 255, 255, 255}}, image.Point{}, draw.Src)
	bar := func(x0, y0, x1, y1 float64, c color.NRGBA) {
		draw.Draw(img, image.Rect(int(x0*float64(w)), int(y0*float64(h)), int(x1*float64(w)), int(y1*float64(h))), &image.Uniform{c}, image.Point{}, draw.Src)
	}
	bar(0.08, 0.06, 0.5, 0.09, color.NRGBA{40, 40, 46, 255})
	bar(0.08, 0.11, 0.35, 0.125, color.NRGBA{150, 150, 160, 255})
	for i := range sampleItems {
		y := 0.2 + 0.07*float64(i)
		bar(0.1, y+0.018, 0.42, y+0.032, color.NRGBA{90, 90, 100, 255})
		bar(0.55, y+0.018, 0.65, y+0.032, color.NRGBA{30, 30, 36, 255})
		bar(0.72, y+0.018, 0.88, y+0.032, color.NRGBA{170, 170, 180, 255})
		bar(0.08, y+0.058, 0.92, y+0.06, color.NRGBA{225, 225, 230, 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return model.PageImage{Data: b.Bytes(), Type: "image/png", Pages: 1}, nil
}

func (s *Sample) SetDevicePerson(id int64, person string) error {
	for i := range s.devices {
		if s.devices[i].ID == id {
			for _, p := range s.people() {
				if p.ID == person {
					s.devices[i].Person, s.devices[i].PersonName = p.ID, p.Name
				}
			}
		}
	}
	return nil
}
func (s *Sample) SetDeviceFamily(id int64, on bool) error {
	for i := range s.devices {
		if s.devices[i].ID == id {
			s.devices[i].Family = on
		}
	}
	return nil
}
func (s *Sample) MergePeople(from, into string) error { s.merged = append(s.merged, from); return nil }

// people are the made-up family: the owner, a spouse with her own iPhone, and a mother
// whose reports the owner keeps.
func (s *Sample) people() []model.Person {
	ago := func(d time.Duration) *string { t := time.Now().Add(-d).Format(time.RFC3339); return &t }
	all := []model.Person{
		{ID: "me", Name: "Zen", Owner: true, Records: 184_327 + s.extra, Reports: 3, Flagged: 3, LatestReport: "2026-10-18", LastReceived: ago(3 * time.Minute), Devices: 1},
		{ID: "lin", Name: "Lin", Relation: "spouse", Records: 96_402, LastReceived: ago(40 * time.Minute), Devices: 1},
		{ID: "mum", Name: "Mum", Relation: "mother", Birth: "1962-03-14", Sex: "female", Reports: 1, Flagged: 3, LatestReport: "2026-09-02"},
	}
	out := []model.Person{}
	for _, p := range all {
		merged := false
		for _, m := range s.merged {
			merged = merged || m == p.ID
		}
		if !merged {
			out = append(out, p)
		}
	}
	return out
}

func (s *Sample) Daily(_, typ string, days int) ([]model.DailyPoint, error) {
	out := make([]model.DailyPoint, days)
	for i := range out {
		v := wave(i, 72, 9)
		out[i] = model.DailyPoint{Day: time.Now().AddDate(0, 0, i-days+1).Format("2006-01-02"), Total: v * 120, Mean: v, Min: v - 15, Max: v + 40, N: 120, Unit: "count/min"}
	}
	return out, nil
}
func (s *Sample) NewPairCode() (model.PairInfo, error) {
	p := model.PairInfo{Code: "327152", Expires: time.Now().Add(9*time.Minute + 41*time.Second).Unix(), URL: "http://192.168.1.10:8787"}
	p.Link = "healthsync://pair?code=327152&name=Mac+mini&url=http%3A%2F%2F192.168.1.10%3A8787"
	s.pair = &p
	return p, nil
}
func (s *Sample) CurrentPair() (model.PairInfo, bool) {
	if s.pair == nil {
		return model.PairInfo{}, false
	}
	return *s.pair, true
}
func (s *Sample) CancelPair()                  { s.pair = nil }
func (s *Sample) Pending() []model.PendingPair { return nil }
func (s *Sample) AnswerPending(string, bool) bool {
	return true
}
func (s *Sample) NewMCPToken(name string) (model.MCPConnect, error) {
	tok := "hS3x9Qm2LkP0vT7wYc4RzA8n"
	http := func(list string) string {
		return `{
  "` + list + `": {
    "healthsync": {
      "type": "http",
      "url": "http://192.168.1.10:8787/mcp",
      "headers": { "Authorization": "Bearer ` + tok + `" }
    }
  }
}`
	}
	cfgs := []model.MCPConfig{
		{ID: "claude_code", Title: "Claude Code", Text: fmt.Sprintf(`claude mcp add --transport http healthsync http://192.168.1.10:8787/mcp --header "Authorization: Bearer %s"`, tok)},
		{ID: "json", Title: "JSON", Text: http("mcpServers")},
		{ID: "vscode", Title: "VS Code", Text: http("servers")},
		{ID: "stdio_bridge", Title: "Claude Desktop", Text: `{
  "mcpServers": {
    "healthsync": {
      "command": "npx",
      "args": ["-y", "mcp-remote", "http://192.168.1.10:8787/mcp", "--allow-http", "--header", "Authorization:${AUTH_HEADER}"],
      "env": { "AUTH_HEADER": "Bearer ` + tok + `" }
    }
  }
}`},
		{ID: "agent_prompt", Title: "Instructions for any AI agent", Text: "Connect to my personal health data through MCP (read-only).\n\n- Transport: Streamable HTTP, POST http://192.168.1.10:8787/mcp\n- Auth header: Authorization: Bearer " + tok},
	}
	now := time.Now().Format(time.RFC3339)
	s.devices = append([]model.Device{{ID: int64(len(s.devices) + 20), Name: name, Created: now, LastSeen: now, LastIP: "127.0.0.1", Scope: "mcp"}}, s.devices...)
	return model.MCPConnect{Name: "Home server", Token: tok, URL: "http://192.168.1.10:8787/mcp", ConfigList: cfgs}, nil
}

// DataFolders and MoveData pretend there is data to move (preview only).
func (s *Sample) DataFolders(v model.Settings) model.DataFolders {
	to := v.DataDir
	if to == "" {
		to = s.DefaultDataDir()
	}
	return model.DataFolders{From: s.DefaultDataDir(), To: to, Same: to == s.DefaultDataDir(), FromData: true}
}
func (s *Sample) MoveData(v model.Settings, progress func(done, total int64)) error {
	progress(1, 1)
	return s.SaveSettings(v)
}

// AddToClaudeDesktop pretends the entry was written (preview only).
func (s *Sample) AddToClaudeDesktop() model.ClaudeAdd {
	p := "~/Library/Application Support/Claude/claude_desktop_config.json"
	return model.ClaudeAdd{Path: p, Changed: true, Backup: p + ".backup-20261210-150405"}
}
func (s *Sample) DashboardURL() string { return "http://127.0.0.1:8787/" }

// Host
func (s *Sample) Settings() model.Settings {
	v := s.settings
	v.Onboarded = v.Onboarded || s.Empty // the first-launch guide is #welcome
	return v
}
func (s *Sample) SaveSettings(v model.Settings) error { s.settings = v; return nil }
func (s *Sample) Backend() (Backend, string)          { return s, "" }
func (s *Sample) DefaultDataDir() string              { return "~/Library/Application Support/HealthSync" }
func (s *Sample) StdioCommand() string {
	return "/Applications/HealthSync.app/Contents/MacOS/HealthSync"
}
func (s *Sample) Copy(string)                                 {}
func (s *Sample) OpenURL(string)                              {}
func (s *Sample) ChooseFolder(_, _ string, done func(string)) { done("/Volumes/T7/HealthSync") }
func (s *Sample) Update(fn func())                            { s.update(fn) }
func (s *Sample) Updates() model.Updates {
	return model.Updates{Version: "0.0.1", Supported: true, Automatic: !s.manualUpdates}
}
func (s *Sample) OpenAtLogin() bool            { return s.loginItem }
func (s *Sample) SetOpenAtLogin(on bool) error { s.loginItem = on; return nil }
func (s *Sample) CheckForUpdates()             {}
func (s *Sample) SetAutomaticUpdates(on bool)  { s.manualUpdates = !on }
