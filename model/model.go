// Package model holds the plain data types shared by the server, the desktop app and its
// browser preview. It has no dependencies, so it builds for every platform, WebAssembly too.
package model

type TypeStat struct {
	Type   string `json:"type"`
	Count  int    `json:"count"`
	Latest string `json:"latest"`
}

type Stats struct {
	Total        int        `json:"total"`
	LastReceived *string    `json:"last_received"`
	Types        []TypeStat `json:"types"`
}

type LogEntry struct {
	ID         int64    `json:"id"`
	Time       string   `json:"time"`
	Kind       string   `json:"kind"` // ingest | report | pair | auth
	Device     string   `json:"device"`
	IP         string   `json:"ip"`
	Received   int      `json:"received"`
	Added      int      `json:"added"`
	Bytes      int      `json:"bytes"`
	DurationMS int      `json:"duration_ms"`
	OK         bool     `json:"ok"`
	Message    string   `json:"message"`
	Types      []string `json:"types"`
	// Person is the name of whose data it was, when it was not the owner's.
	Person    string `json:"person,omitempty"`
	PersonNum int64  `json:"-"`
}

type DayCount struct {
	Day string `json:"day"`
	// Records is how many samples were taken that day (by their own date).
	Records int `json:"records"`
	// Added is how many new samples arrived that day.
	Added int `json:"added"`
	Syncs int `json:"syncs"`
	Fails int `json:"fails"`
}

type Device struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Created  string `json:"created"`
	LastSeen string `json:"last_seen"`
	LastIP   string `json:"last_ip"`
	Revoked  bool   `json:"revoked"`
	// Scope is "device" for a paired phone (may send data) and "mcp" for an AI assistant
	// (read-only).
	Scope string `json:"scope"`
	// DeviceID is the phone's own stable id, when it sent one; pairing again with the same
	// id updates this device instead of adding another.
	DeviceID string `json:"device_id,omitempty"`
	// Person is the id of the person the device belongs to and PersonName their name. An AI
	// token that sees everyone has neither.
	Person     string `json:"person,omitempty"`
	PersonName string `json:"person_name,omitempty"`
	// Family: this phone may read and write every person, and add people.
	Family bool `json:"family"`
	// PersonNum is the person's number inside the server; 0 for an AI token that sees
	// everyone.
	PersonNum int64 `json:"-"`
}

// Person is one human whose health data the server keeps, each in their own database.
type Person struct {
	// ID is the person's id: the app's person id (a UUID), or "me" for the server's owner
	// until a phone takes it.
	ID       string `json:"id"`
	Name     string `json:"name"`
	Relation string `json:"relation"`
	Birth    string `json:"birth"`
	Sex      string `json:"sex"`
	// Owner is the server's owner, whose data was there before people existed.
	Owner bool `json:"owner"`
	// Me is the person the asking phone belongs to (in the app's API only).
	Me           bool    `json:"me,omitempty"`
	Records      int     `json:"records"`
	Reports      int     `json:"reports"`
	Flagged      int     `json:"flagged"` // items flagged high or low in the latest report
	LatestReport string  `json:"latest_report,omitempty"`
	LastReceived *string `json:"last_received"`
	Devices      int     `json:"devices"`
	Num          int64   `json:"-"`
}

type ReportRow struct {
	ID          string `json:"id"`
	Date        string `json:"date"`
	Institution string `json:"institution"`
	Items       int    `json:"items"`
	Flagged     int    `json:"flagged"`
	Received    string `json:"received"`
	Title       string `json:"title,omitempty"`
	Files       int    `json:"files"` // original files kept
}

type DailyPoint struct {
	Day   string  `json:"day"`
	Total float64 `json:"total"`
	Mean  float64 `json:"mean"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	N     int     `json:"n"`
	Unit  string  `json:"unit"`
}

type MCPConnect struct {
	Name       string            `json:"name"`
	Token      string            `json:"token"`
	URL        string            `json:"url"`
	Transport  string            `json:"transport"`
	Configs    map[string]string `json:"configs"`
	ConfigList []MCPConfig       `json:"config_list"`
}

type MCPConfig struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// MCPUse is an AI assistant that connected over stdio: Client is the name it gave itself
// (such as "claude-ai" for Claude Desktop), LastUsed when it last asked for something.
type MCPUse struct {
	Client   string `json:"client"`
	LastUsed string `json:"last_used"`
}

// ClaudeAdd is how adding the server to Claude Desktop's configuration went. Problem is ""
// when it worked, "not_installed" when Claude Desktop's folder is not on this computer,
// "unreadable" when its configuration is not JSON (nothing is written then), or "failed";
// Detail is the error's text.
type ClaudeAdd struct {
	Path    string // the configuration file
	Changed bool   // false: the entry was there already
	Backup  string // the copy of the file as it was, when it was changed
	Problem string
	Detail  string
}

// DataFolders is the data folder in use and the one about to be chosen.
type DataFolders struct {
	From, To string
	Same     bool // one folder, or one inside the other
	FromData bool // the folder in use has a health.db
	ToData   bool // the new folder already has a health.db
}

// Output is one place received data is written to.
type Output struct {
	Kind  string `json:"kind"` // sqlite | csv | hook
	Where string `json:"where"`
}

// Overview is the dashboard's summary.
type Overview struct {
	Name         string     `json:"name"`
	Version      string     `json:"version"`
	Protocol     int        `json:"protocol"`
	OS           string     `json:"os"`
	Started      string     `json:"started"`
	BaseURL      string     `json:"base_url"`
	TailscaleURL string     `json:"tailscale_url,omitempty"`
	MCPURL       string     `json:"mcp_url"`
	DataDir      string     `json:"data_dir"`
	Outputs      []Output   `json:"outputs"`
	Stats        Stats      `json:"stats"`
	Activity     []DayCount `json:"activity"`
	Devices      int        `json:"devices"`
	Reports      int        `json:"reports"`
	LastSync     *LogEntry  `json:"last_sync"`
	PairModes    []string   `json:"pair_modes"`
	Password     bool       `json:"password"`
	MCPEnabled   bool       `json:"mcp_enabled"`
	Storage      Storage    `json:"storage"`
	// MCPLocal is the AI assistants on this computer that used the data over stdio (which
	// needs no token), with when each last did.
	MCPLocal []MCPUse `json:"mcp_local,omitempty"`
	// Person is whose data Stats, Activity, Reports and LastSync are; People is everyone.
	Person Person   `json:"person"`
	People []Person `json:"people"`
}

// Storage is how much room the data takes, by kind, and how much the disk has left.
type Storage struct {
	Total int64         `json:"total"` // bytes, all parts
	Parts []StoragePart `json:"parts"`
	// DiskFree and DiskSize are of the disk holding the data folder; 0 when unknown.
	DiskFree int64 `json:"disk_free"`
	DiskSize int64 `json:"disk_size"`
}

type StoragePart struct {
	// Kind is "database" (health.db with its -wal and -shm), "reports", "chats",
	// "settings", "csv", "people" (everyone but the owner: their databases and files) or
	// "other".
	Kind  string `json:"kind"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
	Path  string `json:"path"`
}

// PairInfo is an active one-time pairing code and the link its QR code encodes.
type PairInfo struct {
	Code    string `json:"code"`
	Expires int64  `json:"expires"` // unix seconds
	Link    string `json:"link"`
	URL     string `json:"url"`
	AltURL  string `json:"alt_url,omitempty"` // the Tailscale address, when there is one
}

// Address is one of the computer's addresses a phone might reach it at, for the pairing QR
// code. Kind is "lan" (the home network), "vpn" (a tunnel), "tailscale", "virtual" (Docker
// and virtual machine bridges) or "other"; Selected marks the one the QR code holds.
type Address struct {
	IP        string `json:"ip"`
	Interface string `json:"interface"`
	Kind      string `json:"kind"`
	Selected  bool   `json:"selected"`
}

// PendingPair is a device waiting for someone to allow it to pair without a code.
type PendingPair struct {
	ID     string `json:"id"`
	Device string `json:"device"`
	// For is the person the phone says it is for, by name ("" when it did not say).
	For     string `json:"for,omitempty"`
	IP      string `json:"ip"`
	Created string `json:"created"`
	// Confirm is the short code the phone shows too; compare them before allowing.
	Confirm string `json:"confirm,omitempty"`
	Expires string `json:"expires,omitempty"`
}

// Settings is what the desktop app lets people change; it's saved as settings.json.
// Empty values mean the default.
type Settings struct {
	Port          int    `json:"port,omitempty"`
	DataDir       string `json:"data_dir,omitempty"`
	Name          string `json:"name,omitempty"`
	PublicURL     string `json:"public_url,omitempty"`
	CSVEnabled    bool   `json:"csv_enabled,omitempty"`
	CSVDir        string `json:"csv_dir,omitempty"`
	HookEnabled   bool   `json:"hook_enabled,omitempty"`
	Hook          string `json:"hook,omitempty"`
	AdminPassword string `json:"admin_password,omitempty"`
	NoBonjour     bool   `json:"no_bonjour,omitempty"`
	Notify        bool   `json:"notify,omitempty"` // desktop notification after each sync
	// NoCrashReports stops sending crash reports (errors and stack traces, never health data).
	NoCrashReports bool `json:"no_crash_reports,omitempty"`
	// Onboarded is set once the first-launch steps were finished or skipped.
	Onboarded bool `json:"onboarded,omitempty"`
}

// Updates is the state of the desktop app's self-updates, for the settings page.
type Updates struct {
	Version   string // the running version
	Supported bool   // this build can update itself (not a development build or a package)
	Automatic bool   // checks in the background and installs
	Available string // a newer version found, or ""
}

// Report is what the database keeps of a checkup report. report.json in its folder keeps
// everything the app sent, including fields this server does not know.
type Report struct {
	ID          string       `json:"id"`
	Date        string       `json:"date"`
	Institution string       `json:"institution"`
	Title       string       `json:"title,omitempty"`
	Items       []ReportItem `json:"items"`
	// Originals lists the report's original files (PDFs, photos), when the app sent it.
	Originals []OriginalFile `json:"originals,omitempty"`
}

type ReportItem struct {
	Name  string `json:"name"`
	Key   string `json:"key"`
	Value any    `json:"value"`
	Unit  string `json:"unit"`
	Range string `json:"range"`
	Flag  string `json:"flag"`
	// OriginalName is the name as printed in the report, when it differs from Name.
	OriginalName string `json:"originalName,omitempty"`
	// Location is where the item is in the original files.
	Location *ItemLocation `json:"location,omitempty"`
}

// ItemLocation is a box on a page of one of the original files: File is its name, Page
// counts from 0, and X, Y, W, H are fractions of the page, from its top left corner.
type ItemLocation struct {
	File string  `json:"file"`
	Page int     `json:"page"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

type OriginalFile struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// ReportFile is an original file kept on the server, as GET /api/reports/{id} lists it.
type ReportFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"`
}

// ReportDetail is one report with its items and the original files kept with it.
type ReportDetail struct {
	Report Report       `json:"report"`
	Files  []ReportFile `json:"files"`
}

// PageImage is a page of an original as an image: a PDF's page rendered, or a photo
// as it is. Pages is how many pages the file has.
type PageImage struct {
	Data  []byte // PNG for a PDF page, else the photo as it is (JPEG or PNG)
	Type  string // its media type
	Pages int
}
