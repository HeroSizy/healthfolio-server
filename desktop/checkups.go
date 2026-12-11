package desktop

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/herosizy/healthsync-server/model"
)

// What the overview says about checkups, worked out from the reports as the server gives
// them (Reports and ReportDetail): which items of the latest report are outside their
// reference range, how each item moved from report to report, and which of those lines
// are worth showing first. Nothing here draws or asks the server; home.go does.

const (
	homeReports   = 5 // reports listed on the overview
	homeDetails   = 8 // latest reports read for the trends
	homeAttention = 8 // out-of-range items listed before "and N more"
	homeTrends    = 4 // trend cards
)

// direction is which way an item is outside its reference range.
type direction int

const (
	dirNone direction = iota // inside the range, or not flagged
	dirHigh
	dirLow
	dirOut // flagged, without saying which way
)

// itemDirection reads an item's flag. "abnormal" says no direction, so the value is
// compared with the range when both can be read.
func itemDirection(it model.ReportItem) direction {
	if !flagged.MatchString(it.Flag) {
		return dirNone
	}
	switch strings.ToLower(it.Flag) {
	case "high", "h", "↑":
		return dirHigh
	case "low", "l", "↓":
		return dirLow
	}
	if v, ok := itemNumber(it.Value); ok {
		if r, ok := parseRange(it.Range); ok {
			switch {
			case r.hasHi && v > r.hi:
				return dirHigh
			case r.hasLo && v < r.lo:
				return dirLow
			}
		}
	}
	return dirOut
}

// itemNumber is an item's value as a number, when it is one ("5.9", 5.9; not "negative").
func itemNumber(v any) (float64, bool) {
	var f float64
	switch x := v.(type) {
	case nil:
		return 0, false
	case float64:
		f = x
	default:
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(valueText(v)), 64); err != nil {
			return 0, false
		}
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// refRange is a reference range: from lo to hi, or only one of them ("<5.2", ">1.0").
type refRange struct {
	lo, hi       float64
	hasLo, hasHi bool
}

var (
	rangeBetween = regexp.MustCompile(`^(-?\d+(?:\.\d+)?)\s*-\s*(-?\d+(?:\.\d+)?)`)
	rangeOneSide = regexp.MustCompile(`^([<>])\s*=?\s*(-?\d+(?:\.\d+)?)`)
	rangeMarks   = strings.NewReplacer("～", "-", "~", "-", "–", "-", "—", "-", "－", "-", "至", "-",
		"≤", "<", "≦", "<", "＜", "<", "≥", ">", "≧", ">", "＞", ">")
)

// parseRange reads the ranges reports print: "3.9-6.1", "3.9～6.1", "<5.2", "≤5.2", ">1.0".
// Anything else ("negative", "") is not a range of numbers.
func parseRange(s string) (refRange, bool) {
	s = rangeMarks.Replace(strings.TrimSpace(s))
	if m := rangeBetween.FindStringSubmatch(s); m != nil {
		lo, _ := strconv.ParseFloat(m[1], 64)
		hi, _ := strconv.ParseFloat(m[2], 64)
		if lo > hi {
			return refRange{}, false
		}
		return refRange{lo: lo, hi: hi, hasLo: true, hasHi: true}, true
	}
	if m := rangeOneSide.FindStringSubmatch(s); m != nil {
		v, _ := strconv.ParseFloat(m[2], 64)
		if m[1] == "<" {
			return refRange{hi: v, hasHi: true}, true
		}
		return refRange{lo: v, hasLo: true}, true
	}
	return refRange{}, false
}

// itemKey is what makes an item the same item in another report: the key the app gave
// it, or its name. The iPhone app has a key of its own only for the few items it can write
// to Apple Health (height, glucose, …) and sends "other" for every other one, which is
// most of a lab report: those are told apart by name.
func itemKey(it model.ReportItem) string {
	key := strings.ToLower(strings.TrimSpace(it.Key))
	if key == "" || key == "other" {
		key = strings.ToLower(strings.TrimSpace(it.Name))
	}
	return key
}

// reading is one item as one report has it.
type reading struct {
	ReportID string
	Date     string
	Item     model.ReportItem
	Num      float64
	HasNum   bool
	Dir      direction
}

// attention is an out-of-range item of the latest report.
type attention struct {
	Key  string
	Item model.ReportItem
	Dir  direction
}

// trendCard is an item with at least two values to draw, oldest first.
type trendCard struct {
	Key    string
	Name   string
	Unit   string
	Points []reading
}

// last is the newest value.
func (t trendCard) last() reading { return t.Points[len(t.Points)-1] }

// homeModel is what the overview shows of a person's checkups.
type homeModel struct {
	// Reports are the latest few, newest first; Total is how many there are in all.
	Reports []model.ReportRow
	Total   int
	// Latest is the newest report, or nil when there is none. LatestRead says its items
	// were read, so that Attention being empty means "nothing out of range".
	Latest     *model.ReportRow
	LatestRead bool
	// Attention is every out-of-range item of the latest report, in the report's order.
	Attention []attention
	Trends    []trendCard
	// history is every reading of every item, by itemKey, oldest first.
	history map[string][]reading
}

// newestFirst is the reports by their date, the latest first (a copy).
func newestFirst(rows []model.ReportRow) []model.ReportRow {
	rows = append([]model.ReportRow(nil), rows...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Date > rows[j].Date })
	return rows
}

// buildHome works out the overview's checkups from the list of reports and the details of
// those that were read (any order; reports without details only show in the list).
func buildHome(rows []model.ReportRow, details []model.Report) homeModel {
	rows = newestFirst(rows)
	h := homeModel{Total: len(rows), Reports: rows[:min(len(rows), homeReports)], history: map[string][]reading{}}
	if len(rows) == 0 {
		return h
	}
	h.Latest = &rows[0]
	byID := map[string]model.Report{}
	for _, d := range details {
		byID[d.ID] = d
	}
	// every item's readings, newest report first; order is the keys as first met, so the
	// latest report's items come first, in its own order
	var order []string
	for _, row := range rows {
		d, ok := byID[row.ID]
		if !ok {
			continue
		}
		seen := map[string]bool{}
		for _, it := range d.Items {
			k := itemKey(it)
			if k == "" || seen[k] {
				continue // a report that prints an item twice: the first one counts
			}
			seen[k] = true
			r := reading{ReportID: row.ID, Date: firstNonEmpty(d.Date, row.Date), Item: it, Dir: itemDirection(it)}
			r.Num, r.HasNum = itemNumber(it.Value)
			if _, known := h.history[k]; !known {
				order = append(order, k)
			}
			h.history[k] = append(h.history[k], r)
		}
	}
	for k, rs := range h.history {
		for i, j := 0, len(rs)-1; i < j; i, j = i+1, j-1 {
			rs[i], rs[j] = rs[j], rs[i]
		}
		h.history[k] = rs
	}
	if d, ok := byID[rows[0].ID]; ok {
		h.LatestRead = true
		seen := map[string]bool{}
		for _, it := range d.Items {
			k := itemKey(it)
			if dir := itemDirection(it); dir != dirNone && k != "" && !seen[k] {
				seen[k] = true
				h.Attention = append(h.Attention, attention{Key: k, Item: it, Dir: dir})
			}
		}
	}
	// trends: out of range now, then out of range before, then the rest
	rank := func(t trendCard) int {
		if t.last().Dir != dirNone {
			return 0
		}
		for _, p := range t.Points {
			if p.Dir != dirNone {
				return 1
			}
		}
		return 2
	}
	var cards []trendCard
	for _, k := range order {
		if pts := chartPoints(h.history[k]); len(pts) >= 2 {
			last := pts[len(pts)-1].Item
			cards = append(cards, trendCard{Key: k, Name: last.Name, Unit: last.Unit, Points: pts})
		}
	}
	sort.SliceStable(cards, func(i, j int) bool { return rank(cards[i]) < rank(cards[j]) })
	h.Trends = cards[:min(len(cards), homeTrends)]
	return h
}

// chartPoints are the readings a line can be drawn through: the numbers, in the unit of
// the newest one (a lab that changed units would bend the line for no reason).
func chartPoints(rs []reading) []reading {
	unit, found := "", false
	for i := len(rs) - 1; i >= 0 && !found; i-- {
		if rs[i].HasNum {
			unit, found = sameUnit(rs[i].Item.Unit), true
		}
	}
	var out []reading
	for _, r := range rs {
		if r.HasNum && sameUnit(r.Item.Unit) == unit {
			out = append(out, r)
		}
	}
	return out
}

func sameUnit(u string) string { return strings.ToLower(strings.TrimSpace(u)) }

// homeSignature changes when the reports the overview reads change: another person, a new
// report, or a report sent again.
func homeSignature(person string, rows []model.ReportRow) string {
	var b strings.Builder
	b.WriteString(person)
	for _, r := range rows[:min(len(rows), homeDetails)] {
		fmt.Fprintf(&b, "\x00%s\x00%s\x00%d", r.ID, r.Received, r.Items)
	}
	return b.String()
}

// emptyKind is why the overview has no checkups to show.
type emptyKind int

const (
	emptyNone    emptyKind = iota // there are checkups
	emptyNoPhone                  // no reports, and no iPhone paired to send any
	emptyNoReports
)

// homeEmpty says which explanation the overview needs: phones is how many iPhones are
// paired (not revoked, not AI assistants).
func homeEmpty(reports, phones int) emptyKind {
	switch {
	case reports > 0:
		return emptyNone
	case phones == 0:
		return emptyNoPhone
	}
	return emptyNoReports
}

// syncKind is the state of syncing in one word.
type syncKind int

const (
	syncNoPhone syncKind = iota // nothing paired, nothing ever received
	syncNever                   // paired, nothing received yet
	syncStale                   // a phone has been away for more than staleAfter
	syncFailed                  // the last sync failed
	syncOK
)

// syncStatus is the overview's one line about syncing.
type syncStatus struct {
	Kind syncKind
	// Phone and Days are the phone longest away, when Kind is syncStale; More is how
	// many other phones are late too.
	Phone string
	Days  int
	More  int
}

// syncSummary picks what the line says: a phone that stays away matters more than a
// sync that went well.
func syncSummary(phones []phoneStatus, last *model.LogEntry) syncStatus {
	var s syncStatus
	for _, p := range phones {
		if !p.Stale {
			continue
		}
		if s.Kind != syncStale {
			s = syncStatus{Kind: syncStale, Phone: p.Device.Name, Days: p.Days}
		} else {
			s.More++
		}
	}
	switch {
	case s.Kind == syncStale:
		return s
	case last == nil && len(phones) == 0:
		return syncStatus{Kind: syncNoPhone}
	case last == nil:
		return syncStatus{Kind: syncNever}
	case !last.OK:
		return syncStatus{Kind: syncFailed}
	}
	return syncStatus{Kind: syncOK}
}
