package server

// Model-based and property tests for samples: /ingest in every format, deletions, the
// statistics cache, the activity chart and the sync history.
//
// The model is "what should be live": a map from a sample to (has a uuid, deleted). The
// generators stay clear of the inputs that are known to break it today, each behind a
// switch named after its counterexample in known_counterexamples_test.go. To see the
// property fail with a shrunk example, run for instance
//
//	HEALTHFOLIO_UNRESTRICTED=C2 go test ./server -run TestPropRecordsMatchModel
//
// and once the bug is fixed, make the switch true for good.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

var (
	// C2: a deletion may arrive before the sample it deletes (or before the sample got its
	// uuid). Off: deletions are only generated for samples the server has with a uuid.
	genDeletionBeforeSample = unrestricted("C2")
	// C1: two different uuids may carry the same content. Off: one uuid per content.
	genEqualContentTwoUUIDs = unrestricted("C1")
	// C11: the same number may be written "72" and "72.0". Off: whole numbers only.
	genTwoSpellingsOfANumber = unrestricted("C11")
)

const recUniverse = 6 // distinct samples in a test case

// recSample is sample i of the universe: the content is a function of i, so two samples
// never have the same content, and the uuid is a function of i (and alt, for C1).
func recSample(i int) Record {
	day := time.Now().AddDate(0, 0, -(i % 4)).Format("2006-01-02")
	at := fmt.Sprintf("%sT%02d:00:00+08:00", day, 6+i)
	return Record{Type: []string{"StepCount", "HeartRate", "BodyMass"}[i%3], Start: at, End: at,
		Value: strconv.Itoa(60 + i), Unit: "u", Source: "Zen's iPhone"}
}

type recOp struct {
	del      bool
	i        int
	withUUID bool
	alt      bool // C1: a second uuid for the same content
	numJSON  bool // the value as a JSON number rather than a string
	delStamp bool // "deleted": "<time>" rather than true
}

func (o recOp) uuid() string {
	if o.alt {
		return "ALT-" + strconv.Itoa(o.i)
	}
	return "UUID-" + strconv.Itoa(o.i)
}

type recEntry struct {
	i       int // which content
	uuid    string
	deleted bool
}

// recModel is what the server should hold after the operations so far: a sample is known
// by its uuid, and one that came without a uuid by its content.
type recModel struct {
	rows       []*recEntry
	tombstones map[string]bool // deletions of samples not seen yet (only with C2 on)
}

func (m *recModel) byUUID(u string) *recEntry {
	for _, e := range m.rows {
		if e.uuid == u {
			return e
		}
	}
	return nil
}

// apply returns how many samples the operation adds and how many it deletes.
func (m *recModel) apply(o recOp) (added, deleted int) {
	if o.del {
		e := m.byUUID(o.uuid())
		if e == nil {
			m.tombstones[o.uuid()] = true
			return 0, 0
		}
		if e.deleted {
			return 0, 0
		}
		e.deleted = true
		return 0, 1
	}
	if o.withUUID {
		if m.byUUID(o.uuid()) != nil {
			return 0, 0 // sent before
		}
		for _, e := range m.rows {
			if e.i == o.i && e.uuid == "" {
				// the row from the pipe format gets its uuid; a deletion that came first sticks
				e.uuid, e.deleted = o.uuid(), m.tombstones[o.uuid()]
				return 0, 0
			}
		}
		m.rows = append(m.rows, &recEntry{i: o.i, uuid: o.uuid(), deleted: m.tombstones[o.uuid()]})
		return 1, 0
	}
	for _, e := range m.rows {
		if e.i == o.i {
			return 0, 0 // without a uuid the content is all there is to compare
		}
	}
	m.rows = append(m.rows, &recEntry{i: o.i})
	return 1, 0
}

func genRecOp(rt *rapid.T, m *recModel) recOp {
	o := recOp{i: rapid.IntRange(0, recUniverse-1).Draw(rt, "sample")}
	o.withUUID = rapid.Bool().Draw(rt, "with uuid")
	if genEqualContentTwoUUIDs && o.withUUID {
		o.alt = rapid.Bool().Draw(rt, "second uuid")
	}
	canDelete := o.withUUID && (genDeletionBeforeSample || m.byUUID(o.uuid()) != nil)
	if canDelete && rapid.IntRange(0, 2).Draw(rt, "kind") == 0 {
		o.del = true
		o.delStamp = rapid.Bool().Draw(rt, "deleted as a time")
	} else {
		o.numJSON = rapid.Bool().Draw(rt, "number")
	}
	return o
}

// encodeBatch writes ops as an /ingest body in one of the formats the server reads.
func encodeBatch(rt *rapid.T, ops []recOp) string {
	plain, noDel := true, true
	for _, o := range ops {
		if o.del {
			plain, noDel = false, false
		} else if o.withUUID {
			plain = false
		}
	}
	formats := []string{"jsonl", "array", "object"}
	if noDel {
		formats = append(formats, "csv", "tsv")
	}
	if plain {
		formats = append(formats, "pipe")
	}
	// text is the value in the text formats: with C11 on, sometimes with a decimal point
	text := func(o recOp, r Record) string {
		if genTwoSpellingsOfANumber && o.numJSON {
			return r.Value + ".0"
		}
		return r.Value
	}
	value := func(o recOp, r Record) any {
		if o.numJSON {
			n, _ := strconv.Atoi(r.Value)
			return n
		}
		return r.Value
	}
	obj := func(o recOp) map[string]any {
		if o.del {
			if o.delStamp {
				return map[string]any{"uuid": o.uuid(), "deleted": "2026-12-01T00:00:00Z"}
			}
			return map[string]any{"uuid": o.uuid(), "deleted": true}
		}
		r := recSample(o.i)
		m := map[string]any{"type": r.Type, "start": r.Start, "end": r.End, "value": value(o, r), "unit": r.Unit, "source": r.Source}
		if o.withUUID {
			m["uuid"] = o.uuid()
		}
		return m
	}
	switch f := rapid.SampledFrom(formats).Draw(rt, "format"); f {
	case "jsonl":
		lines := []string{}
		for _, o := range ops {
			lines = append(lines, mustJSON(obj(o)))
		}
		return strings.Join(lines, "\n")
	case "array":
		all := []any{}
		for _, o := range ops {
			all = append(all, obj(o))
		}
		return mustJSON(all)
	case "object":
		recs, dels := []any{}, []any{}
		for _, o := range ops {
			if o.del {
				dels = append(dels, o.uuid())
			} else {
				recs = append(recs, obj(o))
			}
		}
		return mustJSON(map[string]any{"records": recs, "deleted": dels})
	case "csv", "tsv":
		sep := ","
		if f == "tsv" {
			sep = "\t"
		}
		lines := []string{strings.Join([]string{"uuid", "type", "start", "end", "value", "unit", "source"}, sep)}
		for _, o := range ops {
			r := recSample(o.i)
			u := ""
			if o.withUUID {
				u = o.uuid()
			}
			lines = append(lines, strings.Join([]string{u, r.Type, r.Start, r.End, text(o, r), r.Unit, r.Source}, sep))
		}
		return strings.Join(lines, "\n") + "\n"
	default:
		lines := []string{}
		for _, o := range ops {
			r := recSample(o.i)
			r.Value = text(o, r)
			lines = append(lines, r.Pipe())
		}
		return strings.Join(lines, "\n") + "\n"
	}
}

// storedRecords reads the records table as "content#uuid" -> deleted.
func storedRecords(rt *rapid.T, db *DB) map[string]bool {
	rows, err := db.sql.Query(`SELECT type, start, "end", value, COALESCE(unit,''), source, COALESCE(uuid,''), deleted_at IS NOT NULL FROM records`)
	if err != nil {
		rt.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var r Record
		var uuid string
		var deleted bool
		if err := rows.Scan(&r.Type, &r.Start, &r.End, &r.Value, &r.Unit, &r.Source, &uuid, &deleted); err != nil {
			rt.Fatal(err)
		}
		key := r.Pipe() + "#" + uuid
		if _, twice := out[key]; twice {
			rt.Fatalf("stored twice: %s", key)
		}
		out[key] = deleted
	}
	return out
}

// Fixes 13 (0.0.3 duplicates), 16, 17, 36 and invariants I1, I2, I11, I13, I15, I26, I27:
// whatever the order, the batches and the formats, the server holds exactly the model.
func TestPropRecordsMatchModel(t *testing.T) {
	base := t.TempDir()
	checkN(t, 12, func(rt *rapid.T) {
		h := iterHarness(rt, base)
		m := &recModel{tombstones: map[string]bool{}}
		var lastBody string
		var sent, sumReceived, sumAdded, sumBytes int

		send := func(body string, wantReceived, wantAdded, wantDeleted int) {
			r := h.call("POST", "/ingest", sharedTok, body)
			if r.code != 200 {
				rt.Fatalf("ingest: %d %s\n%s", r.code, r.raw, body)
			}
			if num(r.obj["received"]) != wantReceived || added(r) != wantAdded || num(r.obj["deleted"]) != wantDeleted {
				rt.Fatalf("answer %s, want received %d added %d deleted %d\nbody: %s", r.raw, wantReceived, wantAdded, wantDeleted, body)
			}
			sent++
			sumReceived += wantReceived
			sumAdded += wantAdded
			sumBytes += len(body)
		}
		check := func() {
			stored := storedRecords(rt, h.s.db)
			if len(stored) != len(m.rows) {
				rt.Fatalf("%d rows stored, the model has %d", len(stored), len(m.rows))
			}
			live := 0
			perType, perDay := map[string]int{}, map[string]int{}
			for _, e := range m.rows {
				r := recSample(e.i)
				got, ok := stored[r.Pipe()+"#"+e.uuid]
				if !ok || got != e.deleted {
					rt.Fatalf("sample %s uuid %q: stored deleted=%v (there: %v), model deleted=%v\nall stored: %v", r.Pipe(), e.uuid, got, ok, e.deleted, stored)
				}
				if !e.deleted {
					live++
					perType[r.Type]++
					perDay[r.Start[:10]]++
				}
			}
			// the statistics (kept in a cache) are a fresh count: fix 36, I26
			st := h.call("GET", "/stats", sharedTok, "")
			if st.code != 200 || num(st.obj["total"]) != live {
				rt.Fatalf("/stats says %v, %d samples are live", st.obj["total"], live)
			}
			types, _ := st.obj["types"].([]any)
			if types == nil {
				rt.Fatalf("/stats types is not an array: %s", st.raw)
			}
			for _, x := range types {
				ts := x.(map[string]any)
				if num(ts["count"]) != perType[ts["type"].(string)] {
					rt.Fatalf("/stats %v, model %v", ts, perType)
				}
			}
			// the chart counts the live samples by the day they were taken: fix 16
			act, err := h.s.db.Activity(30)
			if err != nil {
				rt.Fatal(err)
			}
			seen := 0
			for _, d := range act {
				if d.Records != perDay[d.Day] {
					rt.Fatalf("activity %s: %d records, model %d", d.Day, d.Records, perDay[d.Day])
				}
				seen += d.Records
			}
			if seen != live {
				rt.Fatalf("activity shows %d records in 30 days, %d are live", seen, live)
			}
		}

		rt.Repeat(map[string]func(*rapid.T){
			"ingest": func(rt *rapid.T) {
				n := rapid.IntRange(1, 5).Draw(rt, "rows")
				ops := make([]recOp, 0, n)
				wantAdded, wantDeleted := 0, 0
				for len(ops) < n {
					o := genRecOp(rt, m)
					a, d := m.apply(o)
					wantAdded, wantDeleted = wantAdded+a, wantDeleted+d
					ops = append(ops, o)
				}
				lastBody = encodeBatch(rt, ops)
				send(lastBody, n, wantAdded, wantDeleted)
			},
			// a retry: the same body again adds and deletes nothing
			"resend": func(rt *rapid.T) {
				if lastBody == "" {
					rt.Skip("nothing sent yet")
				}
				r := h.call("POST", "/ingest", sharedTok, lastBody)
				if r.code != 200 || added(r) != 0 || num(r.obj["deleted"]) != 0 {
					rt.Fatalf("resend: %d %s\n%s", r.code, r.raw, lastBody)
				}
				sent++
				sumReceived += num(r.obj["received"])
				sumBytes += len(lastBody)
			},
			"": func(rt *rapid.T) { check() },
		})
		check()

		// one sync in many batches is one history row, and nothing is lost in adding up:
		// fix 17, I27 (every batch here comes from one device within two minutes)
		logs, err := h.s.db.Logs(100, 0, "ingest")
		if err != nil {
			rt.Fatal(err)
		}
		if sent == 0 {
			if len(logs) != 0 {
				rt.Fatalf("history rows without a sync: %+v", logs)
			}
			return
		}
		if len(logs) != 1 || logs[0].Received != sumReceived || logs[0].Added != sumAdded || logs[0].Bytes != sumBytes || !logs[0].OK {
			rt.Fatalf("history after %d batches (received %d, added %d, bytes %d): %+v", sent, sumReceived, sumAdded, sumBytes, logs)
		}
		// MCP sees the same live samples
		txt, isErr, _ := h.mcpTool(sharedTok, "query_sql", map[string]any{"sql": "SELECT COUNT(*) AS n FROM records WHERE deleted_at IS NULL"})
		var rows []map[string]any
		_ = json.Unmarshal([]byte(txt), &rows)
		st := h.call("GET", "/stats", sharedTok, "")
		if isErr || len(rows) != 1 || num(rows[0]["n"]) != num(st.obj["total"]) {
			rt.Fatalf("query_sql counts %s, /stats %v", txt, st.obj["total"])
		}
	})
}

// safeField is text that the six-column formats can carry: no separator, quote or line
// break, no blanks at the ends.
func safeField() *rapid.Generator[string] {
	return rapid.StringMatching(`[A-Za-z0-9:+.\-]{1,12}( [A-Za-z0-9]{1,5})?`)
}

func genPlainRecord() *rapid.Generator[Record] {
	return rapid.Custom(func(rt *rapid.T) Record {
		return Record{Type: safeField().Draw(rt, "type"), Start: safeField().Draw(rt, "start"), End: safeField().Draw(rt, "end"),
			Value: safeField().Draw(rt, "value"), Unit: safeField().Draw(rt, "unit"), Source: safeField().Draw(rt, "source")}
	})
}

// I13/I14 within bounds: the five formats of ParseBody agree on records made of plain
// text, and Pipe() is the inverse of ParseBody for them. (With "|", line breaks or outer
// blanks in a field it is not: C14.)
func TestPropParseBodyFormatsAgree(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		recs := rapid.SliceOfN(genPlainRecord(), 1, 6).Draw(rt, "records")
		if recs[0].Type == "type" {
			recs[0].Type = "Type" // a pipe body whose first field is "type" is still not CSV, but keep it apart
		}
		var pipe, jsonl, csvB, tsvB []string
		arr := []map[string]string{}
		csvB = append(csvB, strings.Join(recordFields, ","))
		tsvB = append(tsvB, strings.Join(recordFields, "\t"))
		for _, r := range recs {
			pipe = append(pipe, r.Pipe())
			m := map[string]string{"type": r.Type, "start": r.Start, "end": r.End, "value": r.Value, "unit": r.Unit, "source": r.Source}
			arr = append(arr, m)
			jsonl = append(jsonl, mustJSON(m))
			f := []string{r.Type, r.Start, r.End, r.Value, r.Unit, r.Source}
			csvB = append(csvB, strings.Join(f, ","))
			tsvB = append(tsvB, strings.Join(f, "\t"))
		}
		bodies := map[string]string{
			"pipe":   strings.Join(pipe, "\n") + "\n",
			"crlf":   strings.Join(pipe, "\r\n") + "\r\n",
			"bom":    "\xef\xbb\xbf" + strings.Join(pipe, "\n"),
			"array":  mustJSON(arr),
			"object": mustJSON(map[string]any{"records": arr}),
			"jsonl":  strings.Join(jsonl, "\n"),
			"csv":    strings.Join(csvB, "\n") + "\n",
			"tsv":    strings.Join(tsvB, "\n") + "\n",
		}
		for name, body := range bodies {
			got, err := ParseBody([]byte(body))
			if err != nil || len(got) != len(recs) {
				rt.Fatalf("%s: %d records, %v\n%q", name, len(got), err, body)
			}
			for i := range recs {
				if got[i] != recs[i] {
					rt.Fatalf("%s: record %d is %+v, want %+v", name, i, got[i], recs[i])
				}
			}
		}
	})
}

// What ParseBody gives is always usable: a JSON sample has a type, a deletion has a uuid,
// and metadata is JSON text with sorted keys (the same object always gives the same text).
func TestPropParseBodyJSONRows(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		val := rapid.OneOf(
			rapid.Map(rapid.String(), func(s string) any { return s }),
			rapid.Map(rapid.Float64Range(-1e9, 1e9), func(f float64) any { return f }),
			rapid.Map(rapid.Bool(), func(b bool) any { return b }),
			rapid.Just[any](nil),
			rapid.Just[any](map[string]any{"k": "v", "a": 1.5}),
			rapid.Just[any]([]any{"x"}),
		)
		keys := []string{"type", "start", "end", "value", "unit", "source", "uuid", "deleted", "deleted_at", "metadata", "user_entered", "tz", "other"}
		rows := rapid.SliceOfN(rapid.MapOfN(rapid.SampledFrom(keys), val, 0, 8), 1, 5).Draw(rt, "rows")
		body := mustJSON(rows)
		got, err := ParseBody([]byte(body))
		if err != nil {
			rt.Fatalf("a JSON array was refused: %v\n%s", err, body)
		}
		if len(got) > len(rows) {
			rt.Fatalf("%d records from %d rows", len(got), len(rows))
		}
		for _, r := range got {
			if r.Deleted && r.UUID == "" {
				rt.Fatalf("a deletion without uuid: %+v", r)
			}
			if !r.Deleted && r.Type == "" {
				rt.Fatalf("a sample without type: %+v", r)
			}
			if r.Metadata != "" {
				var m map[string]string
				if json.Unmarshal([]byte(r.Metadata), &m) != nil {
					rt.Fatalf("metadata is not an object of strings: %q", r.Metadata)
				}
				again := mustJSON(m)
				if again != r.Metadata {
					rt.Fatalf("metadata is not in its one spelling: %q vs %q", r.Metadata, again)
				}
			}
		}
		// the same rows as JSON Lines are the same records
		lines := []string{}
		for _, row := range rows {
			lines = append(lines, mustJSON(row))
		}
		if len(rows) > 1 { // one line alone may be read as {"records": …}, see below
			viaLines, err := ParseBody([]byte(strings.Join(lines, "\n")))
			if err != nil || fmt.Sprint(viaLines) != fmt.Sprint(got) {
				rt.Fatalf("JSON Lines %v (%v), array %v", viaLines, err, got)
			}
		}
	})
}

// I27, fix 17: batches of one device (and person) less than two minutes apart are one
// history row whose numbers are the sums; anything else starts a new row.
func TestPropHistoryMergeConservesTotals(t *testing.T) {
	base := t.TempDir()
	checkN(t, 12, func(rt *rapid.T) {
		h := iterHarness(rt, base)
		type row struct {
			device          string
			person          int64
			kind            string
			ok              bool
			recv, add, size int
			at              time.Time
		}
		var model []row
		at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		steps := rapid.IntRange(1, 12).Draw(rt, "entries")
		for i := 0; i < steps; i++ {
			at = at.Add(rapid.SampledFrom([]time.Duration{0, time.Second, syncGap, syncGap + time.Second, 10 * time.Minute}).Draw(rt, "gap"))
			e := LogEntry{
				Kind:      rapid.SampledFrom([]string{"ingest", "ingest", "ingest", "report", "auth"}).Draw(rt, "kind"),
				Device:    rapid.SampledFrom([]string{"phone", "watch"}).Draw(rt, "device"),
				PersonNum: int64(rapid.IntRange(0, 2).Draw(rt, "person")),
				OK:        rapid.IntRange(0, 4).Draw(rt, "ok") > 0,
				Received:  rapid.IntRange(0, 500).Draw(rt, "received"),
				Added:     rapid.IntRange(0, 500).Draw(rt, "added"),
				Bytes:     rapid.IntRange(0, 9000).Draw(rt, "bytes"),
				Time:      at.Format(time.RFC3339),
				Types:     []string{rapid.SampledFrom([]string{"A", "B", "C"}).Draw(rt, "type")},
			}
			h.s.db.Log(e)
			p := max(e.PersonNum, 1)
			last := len(model) - 1
			if e.Kind == "ingest" && e.OK && last >= 0 && model[last].kind == "ingest" && model[last].ok &&
				model[last].device == e.Device && model[last].person == p && at.Sub(model[last].at) <= syncGap {
				model[last].recv += e.Received
				model[last].add += e.Added
				model[last].size += e.Bytes
				model[last].at = at
				continue
			}
			model = append(model, row{e.Device, p, e.Kind, e.OK, e.Received, e.Added, e.Bytes, at})
		}
		logs, err := h.s.db.Logs(500, 0, "")
		if err != nil || len(logs) != len(model) {
			rt.Fatalf("%d history rows (%v), the model has %d", len(logs), err, len(model))
		}
		sort.Slice(logs, func(i, j int) bool { return logs[i].ID < logs[j].ID })
		for i, want := range model {
			got := logs[i]
			if got.Device != want.device || got.Kind != want.kind || got.OK != want.ok || got.Received != want.recv ||
				got.Added != want.add || got.Bytes != want.size || got.Time != want.at.Format(time.RFC3339) {
				rt.Fatalf("row %d is %+v, want %+v", i, got, want)
			}
			if want.kind == "ingest" && got.Types == nil {
				rt.Fatalf("row %d: types of a sync is null", i)
			}
		}
	})
}
