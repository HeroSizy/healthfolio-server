package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/herosizy/healthsync-server/model"
)

func item(name, value, unit, rng, flag string) model.ReportItem {
	return model.ReportItem{Name: name, Value: value, Unit: unit, Range: rng, Flag: flag}
}

func TestParseRange(t *testing.T) {
	for _, tc := range []struct {
		in           string
		lo, hi       float64
		hasLo, hasHi bool
		ok           bool
	}{
		{"3.9-6.1", 3.9, 6.1, true, true, true},
		{" 3.9 - 6.1 mmol/L", 3.9, 6.1, true, true, true},
		{"3.9～6.1", 3.9, 6.1, true, true, true},
		{"3.9–6.1", 3.9, 6.1, true, true, true},
		{"-2-2", -2, 2, true, true, true},
		{"<5.2", 0, 5.2, false, true, true},
		{"≤ 5.2", 0, 5.2, false, true, true},
		{"<=5.2", 0, 5.2, false, true, true},
		{">1.0", 1, 0, true, false, true},
		{"≥1.0", 1, 0, true, false, true},
		{"6.1-3.9", 0, 0, false, false, false}, // upside down: not trusted
		{"negative", 0, 0, false, false, false},
		{"阴性", 0, 0, false, false, false},
		{"", 0, 0, false, false, false},
	} {
		r, ok := parseRange(tc.in)
		if ok != tc.ok || r.lo != tc.lo || r.hi != tc.hi || r.hasLo != tc.hasLo || r.hasHi != tc.hasHi {
			t.Errorf("parseRange(%q) = %+v, %v; want lo %v hi %v (%v, %v), %v", tc.in, r, ok, tc.lo, tc.hi, tc.hasLo, tc.hasHi, tc.ok)
		}
	}
}

func TestItemNumber(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want float64
		ok   bool
	}{
		{"5.9", 5.9, true}, {" 28 ", 28, true}, {6.1, 6.1, true}, {"-0.5", -0.5, true},
		{"negative", 0, false}, {"", 0, false}, {nil, 0, false}, {"NaN", 0, false}, {"<0.1", 0, false},
	} {
		if got, ok := itemNumber(tc.in); ok != tc.ok || got != tc.want {
			t.Errorf("itemNumber(%#v) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestItemDirection(t *testing.T) {
	for _, tc := range []struct {
		it   model.ReportItem
		want direction
	}{
		{item("a", "6.1", "%", "4.0-6.0", "H"), dirHigh},
		{item("a", "6.1", "%", "4.0-6.0", "high"), dirHigh},
		{item("a", "6.1", "%", "", "↑"), dirHigh},
		{item("a", "3", "%", "4.0-6.0", "L"), dirLow},
		{item("a", "3", "%", "4.0-6.0", "low"), dirLow},
		{item("a", "6.1", "%", "4.0-6.0", ""), dirNone}, // the report's flag decides, not our reading of the range
		{item("a", "6.1", "%", "4.0-6.0", "normal"), dirNone},
		{item("a", "6.1", "%", "4.0-6.0", "abnormal"), dirHigh},
		{item("a", "3.1", "%", "4.0-6.0", "abnormal"), dirLow},
		{item("a", "0.8", "mmol/L", ">1.0", "abnormal"), dirLow},
		{item("a", "positive", "", "negative", "abnormal"), dirOut},
		{item("a", "5", "%", "4.0-6.0", "abnormal"), dirOut}, // flagged, though inside the printed range
	} {
		if got := itemDirection(tc.it); got != tc.want {
			t.Errorf("itemDirection(%+v) = %v, want %v", tc.it, got, tc.want)
		}
	}
}

// three yearly reports: LDL high in the last two, triglycerides high only in the first,
// glucose never flagged, a result in words, and an item whose unit changed
func sampleCheckups() ([]model.ReportRow, []model.Report) {
	rows := []model.ReportRow{
		{ID: "r24", Date: "2024-09-27", Items: 5, Flagged: 1},
		{ID: "r26", Date: "2026-10-18", Items: 6, Flagged: 3},
		{ID: "r25", Date: "2025-10-11", Items: 5, Flagged: 1},
	}
	details := []model.Report{
		{ID: "r25", Date: "2025-10-11", Items: []model.ReportItem{
			item("Glucose", "5.6", "mmol/L", "3.9-6.1", ""),
			item("LDL", "3.5", "mmol/L", "<3.4", "H"),
			item("Triglycerides", "1.6", "mmol/L", "<1.7", ""),
			item("Urine protein", "negative", "", "negative", ""),
			item("Vitamin D", "30", "ng/mL", "30-100", ""),
		}},
		{ID: "r26", Date: "2026-10-18", Items: []model.ReportItem{
			item("Glucose", "5.9", "mmol/L", "3.9-6.1", ""),
			item("LDL", "3.7", "mmol/L", "<3.4", "H"),
			item("Triglycerides", "1.4", "mmol/L", "<1.7", ""),
			item("Urine protein", "positive", "", "negative", "abnormal"),
			item("Vitamin D", "60", "nmol/L", "75-250", "L"),
			item("LDL", "9.9", "mmol/L", "<3.4", "H"), // printed twice: the first counts
		}},
		{ID: "r24", Date: "2024-09-27", Items: []model.ReportItem{
			item("Glucose", "5.3", "mmol/L", "3.9-6.1", ""),
			item("LDL", "3.2", "mmol/L", "<3.4", ""),
			item("Triglycerides", "1.9", "mmol/L", "<1.7", "H"),
			item("Urine protein", "negative", "", "negative", ""),
			item("Vitamin D", "28", "ng/mL", "30-100", "L"),
		}},
	}
	return rows, details
}

func TestBuildHome(t *testing.T) {
	rows, details := sampleCheckups()
	h := buildHome(rows, details)

	if h.Total != 3 || h.Latest == nil || h.Latest.ID != "r26" || !h.LatestRead {
		t.Fatalf("latest = %+v (read %v), total %d; want r26 of 3", h.Latest, h.LatestRead, h.Total)
	}
	if got := fmt.Sprint(ids(h.Reports)); got != "[r26 r25 r24]" {
		t.Errorf("reports = %s, want newest first", got)
	}
	if rows[0].ID != "r24" {
		t.Error("buildHome reordered the caller's rows")
	}

	// what needs attention: the latest report's flagged items, in its order, each once
	var att []string
	for _, a := range h.Attention {
		att = append(att, fmt.Sprintf("%s:%d", a.Item.Name, a.Dir))
	}
	if got, want := fmt.Sprint(att), fmt.Sprintf("[LDL:%d Urine protein:%d Vitamin D:%d]", dirHigh, dirOut, dirLow); got != want {
		t.Errorf("attention = %s, want %s", got, want)
	}

	// trends: flagged now (LDL), flagged before (Triglycerides), then the rest (Glucose).
	// Urine protein has no numbers; Vitamin D has one value in its current unit.
	var tr []string
	for _, c := range h.Trends {
		tr = append(tr, fmt.Sprintf("%s:%d", c.Name, len(c.Points)))
	}
	if got := fmt.Sprint(tr); got != "[LDL:3 Triglycerides:3 Glucose:3]" {
		t.Errorf("trends = %s", got)
	}
	ldl := h.Trends[0]
	if ldl.Points[0].Date != "2024-09-27" || ldl.last().Num != 3.7 || ldl.last().ReportID != "r26" {
		t.Errorf("LDL points = %+v, want oldest first and 3.7 from r26 last", ldl.Points)
	}

	// every reading is kept for the item's own page, numbers or not
	if rs := h.history[itemKey(item("urine protein", "", "", "", ""))]; len(rs) != 3 || rs[2].HasNum || rs[2].Dir != dirOut {
		t.Errorf("urine protein history = %+v", rs)
	}
	if rs := h.history["vitamin d"]; len(rs) != 3 || len(chartPoints(rs)) != 1 {
		t.Errorf("vitamin D: %d readings, %d to draw; want 3 and 1", len(rs), len(chartPoints(rs)))
	}
}

// The iPhone app sends key "other" for every item it cannot write to Apple Health: those
// are different items, not one item called "other".
func TestBuildHomeOtherKey(t *testing.T) {
	app := func(name, key, value, rng, flag string) model.ReportItem {
		it := item(name, value, "mmol/L", rng, flag)
		it.Key = key
		return it
	}
	rows := []model.ReportRow{{ID: "a", Date: "2025-01-01"}, {ID: "b", Date: "2026-01-01"}}
	details := []model.Report{
		{ID: "a", Date: "2025-01-01", Items: []model.ReportItem{
			app("Glucose", "glucose", "5.0", "3.9-6.1", "normal"),
			app("Total cholesterol", "other", "5.0", "<5.2", "normal"),
			app("LDL", "other", "3.0", "<3.4", "normal"),
		}},
		{ID: "b", Date: "2026-01-01", Items: []model.ReportItem{
			app("Fasting glucose", "glucose", "5.4", "3.9-6.1", "normal"),
			app("Total cholesterol", "other", "5.9", "<5.2", "high"),
			app("LDL", " Other ", "3.6", "<3.4", "high"),
			app("HDL", "other", "0.8", ">1.0", "low"),
		}},
	}
	h := buildHome(rows, details)
	var att []string
	for _, a := range h.Attention {
		att = append(att, a.Item.Name)
	}
	if got := fmt.Sprint(att); got != "[Total cholesterol LDL HDL]" {
		t.Errorf("attention = %s, want every out-of-range item", got)
	}
	var tr []string
	for _, c := range h.Trends {
		tr = append(tr, fmt.Sprintf("%s:%d", c.Name, len(c.Points)))
	}
	// a key of the app's own still joins an item across reports, whatever it is called
	if got := fmt.Sprint(tr); got != "[Total cholesterol:2 LDL:2 Fasting glucose:2]" {
		t.Errorf("trends = %s", got)
	}
	if _, ok := h.history["other"]; ok {
		t.Error(`items with key "other" were joined into one item`)
	}
}

func TestBuildHomeLimits(t *testing.T) {
	var rows []model.ReportRow
	var details []model.Report
	for y := 2015; y < 2015+homeReports+3; y++ {
		id, date := fmt.Sprint("r", y), fmt.Sprint(y, "-05-01")
		rows = append(rows, model.ReportRow{ID: id, Date: date})
		var items []model.ReportItem
		for i := 0; i < homeAttention+homeTrends+2; i++ {
			items = append(items, item(fmt.Sprint("item ", i), fmt.Sprint(y-2000+i), "U/L", "<5", "H"))
		}
		details = append(details, model.Report{ID: id, Date: date, Items: items})
	}
	h := buildHome(rows, details)
	if len(h.Reports) != homeReports || h.Total != homeReports+3 {
		t.Errorf("%d reports listed of %d, want %d of %d", len(h.Reports), h.Total, homeReports, homeReports+3)
	}
	if len(h.Trends) != homeTrends {
		t.Errorf("%d trends, want %d", len(h.Trends), homeTrends)
	}
	// the attention list is whole: the page cuts it and says how many more
	if len(h.Attention) != homeAttention+homeTrends+2 {
		t.Errorf("%d attention items", len(h.Attention))
	}
}

func TestBuildHomeEmptyAndUnread(t *testing.T) {
	if h := buildHome(nil, nil); h.Latest != nil || h.Total != 0 || len(h.Attention)+len(h.Trends)+len(h.Reports) != 0 {
		t.Errorf("no reports: %+v", h)
	}
	// the list is there but no report could be read: the list shows, nothing is claimed
	rows, _ := sampleCheckups()
	h := buildHome(rows, nil)
	if h.Latest == nil || h.Latest.ID != "r26" || h.LatestRead || len(h.Attention) != 0 || len(h.Trends) != 0 || len(h.Reports) != 3 {
		t.Errorf("unread: %+v", h)
	}
	// one report: things to look at, but no trend yet
	_, details := sampleCheckups()
	h = buildHome(rows[1:2], details[1:2])
	if len(h.Attention) != 3 || len(h.Trends) != 0 {
		t.Errorf("one report: %d attention, %d trends; want 3 and 0", len(h.Attention), len(h.Trends))
	}
	// only an older report could be read: its items are not the latest's
	h = buildHome(rows, details[:1])
	if h.LatestRead || len(h.Attention) != 0 {
		t.Errorf("latest unread, older read: read %v, attention %d", h.LatestRead, len(h.Attention))
	}
}

func TestHomeSignature(t *testing.T) {
	rows := []model.ReportRow{{ID: "a", Received: "t1", Items: 3}, {ID: "b", Received: "t0", Items: 2}}
	base := homeSignature("", rows)
	again := []model.ReportRow{{ID: "a", Received: "t2", Items: 3}, rows[1]}
	for name, sig := range map[string]string{
		"another person":  homeSignature("lin", rows),
		"a new report":    homeSignature("", append([]model.ReportRow{{ID: "c"}}, rows...)),
		"sent again":      homeSignature("", again),
		"a report fewer":  homeSignature("", rows[:1]),
		"items corrected": homeSignature("", []model.ReportRow{{ID: "a", Received: "t1", Items: 4}, rows[1]}),
	} {
		if sig == base {
			t.Errorf("%s: the signature did not change", name)
		}
	}
	if homeSignature("", append([]model.ReportRow(nil), rows...)) != base {
		t.Error("the same reports gave another signature")
	}
}

func TestHomeEmpty(t *testing.T) {
	for _, tc := range []struct {
		reports, phones int
		want            emptyKind
	}{
		{0, 0, emptyNoPhone}, {0, 2, emptyNoReports}, {1, 0, emptyNone}, {3, 1, emptyNone},
	} {
		if got := homeEmpty(tc.reports, tc.phones); got != tc.want {
			t.Errorf("homeEmpty(%d, %d) = %v, want %v", tc.reports, tc.phones, got, tc.want)
		}
	}
}

func TestSyncSummary(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	fresh := model.Device{ID: 1, Name: "fresh", Scope: "device", LastSeen: at(time.Hour)}
	gone := model.Device{ID: 2, Name: "gone", Scope: "device", LastSeen: at(6 * 24 * time.Hour)}
	longGone := model.Device{ID: 3, Name: "long gone", Scope: "device", LastSeen: at(20 * 24 * time.Hour)}
	ai := model.Device{ID: 4, Name: "ai", Scope: "mcp", LastSeen: at(90 * 24 * time.Hour)}
	ok, failed := &model.LogEntry{OK: true}, &model.LogEntry{}

	for _, tc := range []struct {
		name string
		devs []model.Device
		last *model.LogEntry
		want syncStatus
	}{
		{"nothing paired", nil, nil, syncStatus{Kind: syncNoPhone}},
		{"only an AI token", []model.Device{ai}, nil, syncStatus{Kind: syncNoPhone}},
		{"paired, nothing yet", []model.Device{fresh}, nil, syncStatus{Kind: syncNever}},
		{"all well", []model.Device{fresh, ai}, ok, syncStatus{Kind: syncOK}},
		{"shared token, no devices", nil, ok, syncStatus{Kind: syncOK}},
		{"last sync failed", []model.Device{fresh}, failed, syncStatus{Kind: syncFailed}},
		{"a phone away", []model.Device{fresh, gone}, ok, syncStatus{Kind: syncStale, Phone: "gone", Days: 6}},
		{"away matters more than a failure", []model.Device{gone}, failed, syncStatus{Kind: syncStale, Phone: "gone", Days: 6}},
		{"two away: the longest first", []model.Device{gone, fresh, longGone}, ok, syncStatus{Kind: syncStale, Phone: "long gone", Days: 20, More: 1}},
	} {
		if got := syncSummary(phoneStatuses(tc.devs, now), tc.last); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// The preview's made-up data must give the overview something of every kind to show.
func TestSampleHome(t *testing.T) {
	s := NewSample(func(fn func()) { fn() })
	rows, _ := s.Reports("")
	var details []model.Report
	for _, r := range rows {
		d, err := s.ReportDetail("", r.ID)
		if err != nil {
			t.Fatal(err)
		}
		details = append(details, d.Report)
	}
	h := buildHome(rows, details)
	if len(h.Attention) != rows[0].Flagged {
		t.Errorf("%d items out of range, the list says %d", len(h.Attention), rows[0].Flagged)
	}
	if len(h.Trends) != homeTrends || h.Trends[0].last().Dir == dirNone {
		t.Errorf("trends = %+v", h.Trends)
	}
}

func ids(rows []model.ReportRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}
