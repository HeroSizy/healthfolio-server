package server

// Known counterexamples: invariants one would expect of the server that the code at this
// commit does not keep. Each test replays the smallest input found (by the model-based
// tests in prop_*_test.go, or by reading the code) and asserts that the violation STILL
// happens, so `go test` stays green while the bug is there and fails the day it is fixed.
// Whoever fixes one: delete or flip its test here, lift the matching restriction in the
// property test named in the comment, and update docs/INVARIANTS.md.
//
// Every test logs a line "KNOWN-COUNTEREXAMPLE <id>: <minimal input>" (go test -v).
// The ids follow the invariant numbers of docs/INVARIANTS.md (C1a is invariant I1, case a).
// The ones that were fixed since stay here as ordinary tests ("Was Cn, fixed").

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func liveCount(t *testing.T, db *DB, where string, args ...any) int {
	t.Helper()
	var n int
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM records WHERE deleted_at IS NULL AND `+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func num(v any) int {
	f, _ := v.(float64)
	return int(f)
}

func added(r reply) int {
	m, _ := r.obj["added"].(map[string]any)
	return num(m["sqlite"])
}

// I1: every distinct live sample the phone sends ends up as a live row.
func TestKnownCounterexample_C1a_ReenteredSampleStaysDeleted(t *testing.T) {
	h := newHarness(t)
	ing := func(body string) reply { return h.call("POST", "/ingest", sharedTok, body) }
	ing(`{"uuid":"U1","type":"BodyMass","start":"S","end":"S","source":"Health","value":70}`)
	ing(`{"uuid":"U1","deleted":true}`)
	r := ing(`{"uuid":"U2","type":"BodyMass","start":"S","end":"S","source":"Health","value":70}`)
	live := liveCount(t, h.s.db, `type = 'BodyMass'`)
	stillBroken(t, "C1a", r.code == 200 && added(r) == 0 && live == 0, "a sample entered again after its deletion is stored live")
	known(t, "C1a", `ingest {uuid:U1,BodyMass,S,S,Health,70}; ingest {uuid:U1,deleted:true}; ingest {uuid:U2, same type/start/end/source/value} -> answer added=0, no live row (store.go:54 UNIQUE content key + store.go:364 INSERT OR IGNORE + store.go:379 "uuid IS NULL")`)
}

func TestKnownCounterexample_C1b_TwoSamplesWithEqualContentAreOne(t *testing.T) {
	h := newHarness(t)
	ing := func(body string) reply { return h.call("POST", "/ingest", sharedTok, body) }
	r := ing(`[{"uuid":"W1","type":"Y","start":"S","end":"S","source":"H","value":1},{"uuid":"W2","type":"Y","start":"S","end":"S","source":"H","value":1}]`)
	stored := liveCount(t, h.s.db, `type = 'Y'`)
	d2 := ing(`{"uuid":"W2","deleted":true}`) // deleting the second does nothing
	d1 := ing(`{"uuid":"W1","deleted":true}`) // deleting the first hides the value W2 still has
	after := liveCount(t, h.s.db, `type = 'Y'`)
	stillBroken(t, "C1b", added(r) == 1 && stored == 1 && num(d2.obj["deleted"]) == 0 && num(d1.obj["deleted"]) == 1 && after == 0,
		"two samples with different uuids and equal content are both stored")
	known(t, "C1b", `one batch [{uuid:W1,Y,S,S,H,1},{uuid:W2, same content}] -> 1 row (received 2, added 1); delete W2 -> deleted 0; delete W1 -> no live row although W2 exists on the phone (store.go:54)`)
}

// I2: deletions do not depend on arrival order.
func TestKnownCounterexample_C2_DeletionBeforeSampleIsLost(t *testing.T) {
	h := newHarness(t)
	r := h.call("POST", "/ingest", sharedTok, `{"uuid":"V","deleted":true}`+"\n"+`{"uuid":"V","type":"X","start":"S","end":"S","source":"H","value":1}`)
	live := liveCount(t, h.s.db, `uuid = 'V'`)
	stillBroken(t, "C2", r.code == 200 && num(r.obj["deleted"]) == 0 && live == 1, "a deletion that arrives before its sample is remembered")
	known(t, "C2", `one JSON Lines body: {uuid:V,deleted:true} then {uuid:V,type:X,...} (or the two in separate requests) -> deleted=0 and V stays live for ever (store.go:385-400: the deletion is an UPDATE of rows that exist)`)
}

// (I3, query_sql and the hidden tables: fixed, see TestQuerySQL* in prop_sql_test.go.)

// I4: a person number is never used again for someone else.
func TestKnownCounterexample_C4_NewPersonInheritsDeletedPersonsHistory(t *testing.T) {
	h := newHarness(t)
	h.call("PUT", "/people/old-kid", sharedTok, `{"name":"OLDKID"}`)
	h.call("POST", "/ingest?person=old-kid", sharedTok, "T|2026-12-10T00:00:00Z|2026-12-10T00:00:00Z|1||H\n")
	if r := h.call("DELETE", "/people/old-kid", sharedTok, ""); r.code != 200 {
		t.Fatalf("delete: %d %s", r.code, r.raw)
	}
	h.call("PUT", "/people/new-kid", sharedTok, `{"name":"NEWKID"}`)
	logs := h.call("GET", "/api/logs?person=new-kid&kind=ingest", "", "", local())
	stillBroken(t, "C4", logs.code == 200 && strings.Contains(string(logs.raw), "OLDKID"), "the history of a new person is empty")
	known(t, "C4", `add person A; A syncs once; delete A; add person B -> GET /api/logs?person=B (and B's activity chart) show A's syncs: B got A's number 2 (store.go:78 people.id without AUTOINCREMENT; people.go:812 forgetPerson keeps sync_log rows)`)
}

// (Six more items, S1 to S6, are tracked privately and have no test here.)

// Was C7c, fixed: a phone the owner revoked keeps its person when it pairs again, but
// does not get the right to manage the family back by itself, whatever ids it sends.
func TestRevokedPhonePairsAgainWithoutFamilyRights(t *testing.T) {
	for _, sends := range []string{"", "owner-uuid", "another-uuid"} {
		h := newHarness(t)
		h.pairWith("Owner iPhone", "DEV-OWNER", "owner-uuid", "Zen")
		second := h.pairWith("Second iPhone", "DEV-2", "owner-uuid", "")
		d, _ := h.s.db.DeviceByDeviceID("DEV-2")
		if second.obj["family"] != true || d.PersonNum != ownerNum {
			t.Fatalf("setup: %s", second.raw)
		}
		if r := h.call("POST", "/api/devices/"+itoa(d.ID)+"/revoke", "", "", local()); r.code != 200 {
			t.Fatalf("revoke: %d", r.code)
		}
		again := h.pairWith("Second iPhone", "DEV-2", sends, "")
		d, _ = h.s.db.DeviceByDeviceID("DEV-2")
		if again.code != 200 || again.obj["family"] != false || d.Family || d.Revoked || d.PersonNum != ownerNum {
			t.Fatalf("revoked phone pairs again sending %q: %s, row %+v", sends, again.raw, d)
		}
		if r := h.call("PUT", "/people/someone-new", again.str("token"), `{"name":"x"}`); r.code != 403 {
			t.Fatalf("sending %q: it can add people: %d %s", sends, r.code, r.raw)
		}
		// the owner can give it back in the dashboard
		if r := h.call("PATCH", "/api/devices/"+itoa(d.ID), "", `{"family":true}`, local()); r.code != 200 {
			t.Fatalf("turning the switch on: %d %s", r.code, r.raw)
		}
		if r := h.call("GET", "/auth", again.str("token"), ""); r.obj["family"] != true {
			t.Fatalf("after the switch: %s", r.raw)
		}
		// a phone that was not revoked still keeps what it had
		h.pairWith("Owner iPhone", "DEV-OWNER", "", "")
		if o, _ := h.s.db.DeviceByDeviceID("DEV-OWNER"); !o.Family {
			t.Fatal("the owner's phone lost its family rights by pairing again")
		}
	}
}

func reportBody(id, folder, item string, files ...string) string {
	fs := []map[string]string{}
	for i := 0; i+1 < len(files); i += 2 {
		fs = append(fs, map[string]string{"name": files[i], "data": base64.StdEncoding.EncodeToString([]byte(files[i+1]))})
	}
	rep := map[string]any{"date": "2026-01-01", "items": []any{}}
	if id != "" {
		rep["id"] = id
	}
	if item != "" {
		rep["items"] = []any{map[string]any{"name": item, "value": "1"}}
	}
	return mustJSON(map[string]any{"folder": folder, "report": rep, "files": fs})
}

// backupReports is GET /backup/reports as id -> file names.
func backupReports(t *testing.T, h *harness, person string) map[string][]string {
	t.Helper()
	target := "/backup/reports"
	if person != "" {
		target += "?person=" + person
	}
	r := h.call("GET", target, sharedTok, "")
	var out struct {
		Reports []struct {
			ID    string `json:"id"`
			Files []struct {
				Name string `json:"name"`
			} `json:"files"`
		} `json:"reports"`
	}
	if r.code != 200 || json.Unmarshal(r.raw, &out) != nil {
		t.Fatalf("/backup/reports: %d %s", r.code, r.raw)
	}
	m := map[string][]string{}
	for _, rep := range out.Reports {
		names := []string{}
		for _, f := range rep.Files {
			names = append(names, f.Name)
		}
		m[rep.ID] = names
	}
	return m
}

// I8: merging two people loses nothing and mixes nothing up.
func TestKnownCounterexample_C8_Merge(t *testing.T) {
	h := newHarness(t)
	h.call("PUT", "/people/a", sharedTok, `{"name":"A"}`)
	h.call("PUT", "/people/b", sharedTok, `{"name":"B"}`)
	post := func(person, body string) {
		if r := h.call("POST", "/report?person="+person, sharedTok, body); r.code != 200 {
			t.Fatalf("report: %d %s", r.code, r.raw)
		}
	}
	post("a", reportBody("RA", "F", "itemA", "a.pdf", "AAAA"))
	post("b", reportBody("RB", "F", "itemB", "b.pdf", "BBBB"))
	post("a", reportBody("SAME", "S", "sameA", "sa.pdf", "SA"))
	post("b", reportBody("SAME", "S", "sameB", "sb.pdf", "SB"))
	h.call("POST", "/ingest?person=b", sharedTok, "T|S|S|1||H\n")
	h.call("POST", "/ingest?person=a", sharedTok, `{"uuid":"UA","type":"T","start":"S","end":"S","source":"H","value":"1"}`+"\n"+`{"uuid":"UA","deleted":true}`)
	// The data folder was moved at some time: the path kept for A's report is not there any
	// more (the server finds the folder by its name, as TestReportsFoundAfterTheDataFolderMoved shows).
	pa, _ := h.s.db.personByKey("a")
	dba, _ := h.s.personDB(pa.Num)
	if _, err := dba.sql.Exec(`UPDATE reports SET folder = '/old/place/people/2/reports/F' WHERE id = 'RA'`); err != nil {
		t.Fatal(err)
	}
	if got := backupReports(t, h, "a")["RA"]; len(got) != 1 || got[0] != "a.pdf" {
		t.Fatalf("before the merge RA has %v", got)
	}
	if r := h.call("POST", "/api/people/a/merge", "", `{"into":"b"}`, local()); r.code != 200 {
		t.Fatalf("merge: %d %s", r.code, r.raw)
	}
	after := backupReports(t, h, "b")
	stillBroken(t, "C8a", len(after["RA"]) == 1 && after["RA"][0] == "b.pdf", "after the merge report RA still has its own original a.pdf")
	known(t, "C8a", `A and B each have a report in a folder named F; A's stored folder path is stale (data folder moved once); merge A into B -> report RA is served with B's b.pdf: its folder went to F-2 but the row still says .../F (people.go:856-867 keys the moved folders by the resolved path, absorb's UPDATE at people.go:952 compares with the stored one; store.go:577 then finds B's reports/F)`)

	pb, _ := h.s.db.personByKey("b")
	orphan := filepath.Join(personDir(h.dir, pb.Num), "reports", "S-"+itoa(pa.Num))
	_, statErr := os.Stat(filepath.Join(orphan, "sa.pdf"))
	dbb, _ := h.s.personDB(pb.Num)
	var refs int
	dbb.sql.QueryRow(`SELECT COUNT(*) FROM reports WHERE folder = ?`, orphan).Scan(&refs)
	stillBroken(t, "C8b", statErr == nil && refs == 0, "the folder of a report both people had is not left behind")
	known(t, "C8b", `A and B both have report id SAME: after merging A into B, B's row and items win and A's folder (S-2 with sa.pdf and report.json) stays on disk with no row pointing at it (people.go:855-868 moves every folder, people.go:941-943 keeps B's rows)`)

	var uuid sql.NullString
	var deletedAt sql.NullString
	dbb.sql.QueryRow(`SELECT uuid, deleted_at FROM records WHERE type = 'T'`).Scan(&uuid, &deletedAt)
	stillBroken(t, "C8c", !uuid.Valid && !deletedAt.Valid, "the merged sample has A's uuid and deletion")
	known(t, "C8c", `B has sample T|S|S|1||H from the pipe format; A has the same sample with uuid UA, deleted. Merge A into B -> B's row stays live and without uuid (people.go:940 INSERT OR IGNORE, not InsertRecords): a later {uuid:UA,deleted:true} finds nothing`)
}

// I9: a report's folder holds exactly the files of its latest version; one folder per
// report; every stored report is listed.
func TestKnownCounterexample_C9_ReportFolders(t *testing.T) {
	h := newHarness(t)
	post := func(body string) {
		if r := h.call("POST", "/report", sharedTok, body); r.code != 200 {
			t.Fatalf("report: %d %s", r.code, r.raw)
		}
	}
	// (a)
	post(reportBody("R", "F", "x", "a.pdf", "A"))
	post(reportBody("R", "F", "x", "b.pdf", "B"))
	got := backupReports(t, h, "")["R"]
	stillBroken(t, "C9a", len(got) == 2, "a report sent again keeps only the files of the new version")
	known(t, "C9a", `POST /report id R with a.pdf, then id R again with b.pdf -> the folder and /backup/reports have a.pdf and b.pdf (server.go:686-710 only adds files)`)

	// (b)
	post(reportBody("abcdefgh-2", "F", "two", "two.pdf", "2"))
	post(reportBody("abcdefgh-3", "F", "three", "three.pdf", "3"))
	two := h.call("GET", "/backup/reports/abcdefgh-2", sharedTok, "")
	stillBroken(t, "C9b", strings.Contains(string(two.raw), `"abcdefgh-3"`) && len(backupReports(t, h, "")["abcdefgh-2"]) == 2,
		"a third report with the same folder name gets a folder of its own")
	known(t, "C9b", `folder name F is taken by report R; reports abcdefgh-2 and abcdefgh-3 (same first 8 characters) also ask for F -> both get F-abcdefgh: GET /backup/reports/abcdefgh-2 returns the report.json of abcdefgh-3 and the files of both (server.go:666-674)`)

	// (c)
	post(reportBody("", "G", "noid", "noid.pdf", "N"))
	post(reportBody("r2", "G", "withid", "withid.pdf", "W"))
	g := h.call("GET", "/backup/reports/G", sharedTok, "")
	stillBroken(t, "C9c", strings.Contains(string(g.raw), `"r2"`), "a report with an id does not take the folder of a report without one")
	known(t, "C9c", `report without id in folder G (its id becomes "G"), then report r2 asking for folder G -> no suffix because the old report.json has no id (server.go:666): G/report.json is overwritten, two rows share one folder`)

	// (d)
	post(reportBody("empty", "E", "", "e.pdf", "E"))
	list := h.call("GET", "/api/reports", "", "", local())
	inBackup := backupReports(t, h, "")["empty"]
	stillBroken(t, "C9d", list.code == 200 && !strings.Contains(string(list.raw), `"empty"`) && len(inBackup) == 1, "a report without items is listed in the dashboard")
	known(t, "C9d", `POST /report with "items": [] and one file -> kept on disk and in /backup/reports, but not in GET /api/reports, the app window or the people counts (store.go:964 Reports() groups the checkup table; MCP list_people counts the reports table: two different numbers)`)
}

// I11: the same sample is one row whatever format it came in.
func TestKnownCounterexample_C11_NumberFormatting(t *testing.T) {
	h := newHarness(t)
	h.call("POST", "/ingest", sharedTok, `{"type":"Z","start":"S","end":"S","source":"H","value":72.0}`)
	r := h.call("POST", "/ingest", sharedTok, "Z|S|S|72.0||H\n")
	stillBroken(t, "C11", added(r) == 1 && liveCount(t, h.s.db, `type = 'Z'`) == 2, "72.0 in JSON and 72.0 in the pipe format are one sample")
	known(t, "C11", `{"value":72.0} (JSON number, stored as "72") then the pipe line Z|S|S|72.0||H (stored as "72.0") -> two live rows (parse.go:211 str(float64); store.go:54 compares the text)`)
}

// I12: start and end are instants.
func TestKnownCounterexample_C12_SameInstantTwoSpellings(t *testing.T) {
	h := newHarness(t)
	h.call("POST", "/ingest", sharedTok, "Z|2026-11-01T00:00:00Z|2026-11-01T00:00:00Z|1||H\n")
	r := h.call("POST", "/ingest", sharedTok, "Z|2026-11-01T08:00:00+08:00|2026-11-01T08:00:00+08:00|1||H\n")
	var days int
	h.s.db.sql.QueryRow(`SELECT COUNT(DISTINCT day) FROM daily WHERE type = 'Z'`).Scan(&days)
	stillBroken(t, "C12", added(r) == 1 && days == 1, "one instant written in two time zones is one sample")
	known(t, "C12", `Z|2026-11-01T00:00:00Z|... then Z|2026-11-01T08:00:00+08:00|... (the same instant) -> two rows; start/end are compared, grouped by day (substr 1..10) and ordered as plain text (store.go:54, 172; mcp.go:479)`)
}

// I13: received counts every row sent, and a row is stored, a duplicate or refused.
func TestKnownCounterexample_C13_RowsVanishOrArriveEmpty(t *testing.T) {
	h := newHarness(t)
	ing := func(body string) reply { return h.call("POST", "/ingest", sharedTok, body) }
	ing(`{"uuid":"U","type":"Q","start":"S","end":"S","source":"H","value":1}`)
	a := ing("only|three|fields\nQ2|S|S|1||H\n")
	b := ing(`[{"start":"S","value":1},{"uuid":"U","deleted":1},7]`)
	c := ing("type,start,end,value,unit,source\n,S,S,1,,H\n")
	stillBroken(t, "C13", num(a.obj["received"]) == 1 && b.code == 200 && num(b.obj["received"]) == 0 && num(b.obj["deleted"]) == 0 &&
		liveCount(t, h.s.db, `uuid = 'U'`) == 1 && added(c) == 1 && liveCount(t, h.s.db, `type = ''`) == 1,
		"rows the server cannot use are counted or refused, and a row without a type is not stored")
	known(t, "C13", `(1) pipe line with 3 fields: dropped, received counts 1 of 2 (parse.go:77). (2) [{"start":"S"}, {"uuid":"U","deleted":1}, 7]: 200 with received 0; the deletion written with the number 1 is ignored and U stays live (parse.go:154-169, 198). (3) CSV row with an empty type is stored with type '' (parse.go:247)`)
}

// I14: the pipe format written to the hook inbox reads back as the same record.
func TestKnownCounterexample_C14_PipeRoundTrip(t *testing.T) {
	r := Record{Type: "T", Start: "S", End: "E", Value: "a|b", Unit: "u", Source: "src"}
	back, err := ParseBody([]byte(r.Pipe()))
	stillBroken(t, "C14", err == nil && len(back) == 1 && back[0] != r && back[0].Value == "a" && back[0].Unit == "b",
		"a value with | survives Pipe() and ParseBody")
	known(t, "C14", `Record{Value:"a|b", Unit:"u", Source:"src"} (JSON input) -> Pipe() "T|S|E|a|b|u|src" -> read back as value "a", unit "b", source "u|src" (parse.go:38, 76-80; outputs.go:99 writes the hook inbox with Pipe()). Same for a newline in any field`)
}

// Was C16, fixed: the settings kept on disk hold no secret, whatever kind of value it is.
func TestSettingsBackupDropsSecretsOfAnyType(t *testing.T) {
	h := newHarness(t)
	r := h.call("POST", "/backup/settings", sharedTok, `{"api_key":["sk-CANARY1"],"password":1234567,"token":{"value":"CANARY2"},"apiKey":"CANARY3",
		"nested":[{"client_secret":true,"keep":"KEPT1"},{"deep":{"Authorization":["Bearer CANARY4"]}}],"maxTokens":4096,"theme":"KEPT2","tokens_used":{"x":"CANARY5"}}`)
	if r.code != 200 {
		t.Fatalf("%d %s", r.code, r.raw)
	}
	back := h.call("GET", "/backup/settings", sharedTok, "")
	ai, _, _ := h.mcpTool(sharedTok, "get_app_settings", nil)
	disk := ""
	_ = filepath.WalkDir(filepath.Join(h.dir, "settings"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			disk += string(b)
		}
		return nil
	})
	for where, s := range map[string]string{"GET /backup/settings": string(back.raw), "MCP get_app_settings": ai, "the file": disk} {
		for _, secret := range []string{"CANARY1", "1234567", "CANARY2", "CANARY3", "CANARY4", "CANARY5", "client_secret"} {
			if strings.Contains(s, secret) {
				t.Errorf("%s still has %s: %.300s", where, secret, s)
			}
		}
		for _, kept := range []string{"KEPT1", "KEPT2", "4096"} {
			if !strings.Contains(s, kept) {
				t.Errorf("%s lost %s: %.300s", where, kept, s)
			}
		}
	}
	if n := len(r.obj["dropped"].([]any)); n != 7 {
		t.Errorf("dropped %v, want 7 paths", r.obj["dropped"])
	}
}

// I17: a chat id names one file, and what the list shows can be fetched.
func TestKnownCounterexample_C17_ChatIDs(t *testing.T) {
	hashed := chatFile("a/b")
	plain := strings.TrimSuffix(hashed, ".json")
	stillBroken(t, "C17a", chatFile(plain) == hashed, "a plain id cannot equal the file name made for another id")
	known(t, "C17a", `chat ids "a/b" and "`+plain+`" are the same file `+hashed+`: the second replaces the first (backup.go:40-50); ids "A" and "a" are A.json and a.json, one file on a case-insensitive disk (macOS, Windows)`)

	h := newHarness(t)
	h.call("POST", "/backup/chats", sharedTok, `{"id":" x ","title":"t"}`)
	list := h.call("GET", "/backup/chats", sharedTok, "")
	get := h.call("GET", "/backup/chats/%20x%20", sharedTok, "")
	stillBroken(t, "C17b", strings.Contains(string(list.raw), `"id":" x "`) && get.code == 404, "an id from the list can be fetched")
	known(t, "C17b", `POST /backup/chats {"id":" x "} is saved as x.json but listed as " x "; GET /backup/chats/%20x%20 -> 404 (backup.go:158 trims, :210 lists the id in the file, :226 hashes the untrimmed one)`)
}

// I28: no array in a JSON answer is null.
func TestKnownCounterexample_C28_TypesNullInHistory(t *testing.T) {
	h := newHarness(t)
	h.s.db.Log(LogEntry{Kind: "pair", OK: true, Message: "x"})
	logs := h.call("GET", "/api/logs", "", "", local())
	stillBroken(t, "C28", strings.Contains(string(logs.raw), `"types":null`), "types is [] for history rows that are not syncs")
	known(t, "C28", `any history row that is not an ingest (pairing, backup, auth) -> GET /api/logs has "types": null (store.go:654 stores the text null, :756 reads it back as a nil slice)`)
}

// I29: the daily CSV files mirror the database.
func TestKnownCounterexample_C29_CSVKeepsDuplicates(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CSVDir = filepath.Join(c.DataDir, "csv") })
	line := "T|2026-01-01T00:00:00Z|2026-01-01T00:00:00Z|1||H\n"
	h.call("POST", "/ingest", sharedTok, line)
	r := h.call("POST", "/ingest", sharedTok, line)
	b, err := os.ReadFile(filepath.Join(h.dir, "csv", "2026-01-01.csv"))
	stillBroken(t, "C29", err == nil && added(r) == 0 && strings.Count(string(b), "T,2026-01-01") == 2, "a batch sent twice is once in the CSV file")
	known(t, "C29", `the same batch sent twice (a retry) -> SQLite adds 0, the day's CSV file has the row twice and the answer says "csv": 1 (outputs.go:25-57 appends; server.go:565 writes every sample received, not the new ones). The hook inbox is the same`)
}

// Was C31, fixed: cleanName removes every invisible and direction character, and keeps
// what people really put in names.
func TestCleanNameInvisibleCharacters(t *testing.T) {
	for _, c := range []rune{0x061c, 0x00ad, 0x2060, 0x2061, 0x2064, 0x206a, 0x206f, 0x180e, 0x034f, 0x115f, 0x1160, 0x3164, 0xffa0, 0xfff9, 0xfffb,
		0xe0001, 0xe0041, 0xe007f, 0x200b, 0x200c, 0x200d, 0x200e, 0x200f, 0x202a, 0x202e, 0x2066, 0x2069, 0xfeff, 0x1d173, 0x110bd} {
		if got := cleanName("a" + string(c) + "b"); got != "ab" {
			t.Errorf("U+%04X: cleanName gives %q, want \"ab\"", c, got)
		}
	}
	for _, name := range []string{
		"Zen's iPhone", "张伟的 iPhone", "田中さんのiPad", "김민준의 iPhone", "Müller – Büro", "هاتف أحمد", "טלפון של דוד", "Ελένη", "आरव का फ़ोन", "ไอโฟนของสมชาย",
		"Mum ❤️", "👨‍👩‍👧‍👦 Family", "Dr 👩🏽‍⚕️", "🏳️‍🌈 phone", "👍🏿", "Zoë 🇭🇰", "é", "क्ष",
	} {
		if got := cleanName(name); got != name {
			t.Errorf("cleanName(%q) = %q: a normal name was changed", name, got)
		}
	}
	// a joiner that joins no two emoji goes; the flags written with tag characters lose them
	zwj, thumb := string(rune(0x200d)), string(rune(0x1f44d))
	for in, want := range map[string]string{"a" + zwj + "b": "ab", zwj + thumb: thumb, thumb + zwj: thumb, thumb + zwj + "b": thumb + "b",
		thumb + zwj + string(rune(0x2800)):                    thumb,
		string([]rune{0x1f3f4, 0xe0067, 0xe0062, 0xe007f}):    string(rune(0x1f3f4)),
		"Allow" + string(rune(0x202e)) + "?wollA":             "Allow?wollA",
		"line1\nline2\tx":                                     "line1 line2 x",
		"  a " + string(rune(0xa0)) + " b  ":                  "a b",
		"a" + string(rune(0x2028)) + "b":                      "a b",
		"e" + string(rune(0x301)):                             "e" + string(rune(0x301)),
		string([]rune{0x1f3f3, 0xfe0f, 0x200d, 0x1f308}):      string([]rune{0x1f3f3, 0xfe0f, 0x200d, 0x1f308}),
		string([]rune{0x1f469, 0x1f3fd, 0x200d, 0x2695}):      string([]rune{0x1f469, 0x1f3fd, 0x200d, 0x2695}),
		string([]rune{0x1f468, 0x200d, 0x1f469, 0x200d, 'a'}): string([]rune{0x1f468, 0x200d, 0x1f469, 'a'}),
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

// I37: a phone moved to another person keeps its settings backup.
func TestKnownCounterexample_C37_MovedPhoneLosesItsSettings(t *testing.T) {
	h := newHarness(t)
	h.pairWith("Owner iPhone", "DEV-OWNER", "owner-uuid", "Zen")
	kid := h.pairWith("Kid iPhone", "DEV-KID", "kid-uuid", "Kid")
	tok := kid.str("token")
	if r := h.call("POST", "/backup/settings", tok, `{"mine":"KIDSETTINGS"}`); r.code != 200 {
		t.Fatalf("settings: %d", r.code)
	}
	d, _ := h.s.db.DeviceByDeviceID("DEV-KID")
	if r := h.call("PATCH", "/api/devices/"+itoa(d.ID), "", `{"person":"owner-uuid"}`, local()); r.code != 200 {
		t.Fatalf("move: %d %s", r.code, r.raw)
	}
	back := h.call("GET", "/backup/settings", tok, "")
	stillBroken(t, "C37", back.code == 404, "a moved phone still gets its own settings")
	known(t, "C37", `phone saves its settings, the owner moves it to another person in the dashboard -> GET /backup/settings 404 (or the newest settings of another phone of the new person): the file stays in the old person's settings folder (backup.go:339-345, 387)`)
}
