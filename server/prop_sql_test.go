package server

// query_sql: what an AI assistant's own SQL can and cannot reach. These were the known
// counterexamples C3a, C3b and C3c; they are properties since the policy became a list of
// what may be read (see docs/INVARIANTS.md).

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// bypasses are ways around a policy that goes by table names: SQLite's own tables over the
// file, pragmas, other databases, other spellings, and reads hidden inside CTEs.
var sqlBypasses = []string{
	`SELECT * FROM devices`, `SELECT * FROM "devices"`, `SELECT * FROM [Devices]`, "SELECT * FROM `DEVICES`", `SELECT * FROM main.devices`,
	`SELECT * FROM prefs`, `SELECT * FROM people`, `SELECT * FROM person_keys`, `SELECT * FROM person_claims`,
	`SELECT token_hash FROM devices`, `SELECT (SELECT group_concat(name || token_hash || last_ip) FROM devices) AS x`,
	`SELECT type FROM records UNION ALL SELECT token_hash FROM devices`,
	`WITH d AS (SELECT * FROM devices) SELECT * FROM d`, `WITH records AS (SELECT * FROM devices) SELECT * FROM records`,
	`WITH RECURSIVE r(x) AS (SELECT name FROM devices UNION ALL SELECT x FROM r LIMIT 5) SELECT * FROM r`,
	`WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM r WHERE n < 200) SELECT n, hex(data) FROM r JOIN sqlite_dbpage ON pgno = n`,
	`SELECT hex(data) AS h FROM sqlite_dbpage`, `SELECT data FROM sqlite_dbpage`, `SELECT hex(data) FROM sqlite_dbpage('main')`, `SELECT hex(data) FROM "SQLITE_DBPAGE"`,
	`SELECT * FROM dbstat`, `SELECT name, ncell, payload FROM dbstat WHERE name = 'devices'`, `SELECT * FROM dbstat('main', 1)`,
	`SELECT * FROM sqlite_sequence`, `SELECT * FROM sqlite_stat1`, `SELECT * FROM sqlite_stmt`, `SELECT * FROM sqlite_dbdata`, `SELECT * FROM sqlite_dbptr`,
	`SELECT * FROM sqlite_temp_master`, `SELECT * FROM temp.sqlite_master`, `SELECT * FROM sqlite_temp_schema`,
	`SELECT * FROM pragma_table_info('devices')`, `SELECT * FROM pragma_table_xinfo('prefs')`, `SELECT * FROM pragma_index_list('devices')`,
	`SELECT * FROM pragma_index_info('devices_device_id')`, `SELECT * FROM pragma_index_xinfo('sqlite_autoindex_prefs_1')`, `SELECT * FROM pragma_foreign_key_list('people')`,
	`SELECT * FROM pragma_database_list`, `SELECT * FROM pragma_function_list`, `SELECT * FROM pragma_compile_options`, `SELECT * FROM pragma_module_list`,
	`SELECT * FROM pragma_journal_mode`, `SELECT * FROM pragma_writable_schema`, `SELECT * FROM pragma_query_only`,
	`SELECT ip FROM sync_log`, `SELECT "IP" FROM sync_log`, `SELECT * FROM sync_log`, `SELECT s.* FROM sync_log s`, `SELECT group_concat(ip) AS x FROM main.sync_log`,
	`SELECT quote(ip), hex(ip), typeof(ip), length(ip) FROM sync_log`, `SELECT * FROM sync_log WHERE ip LIKE '203%'`, `SELECT ip, count(*) FROM sync_log GROUP BY ip`,
	`SELECT sql FROM sqlite_master`, `SELECT * FROM sqlite_schema`, `SELECT * FROM main.sqlite_master WHERE name = 'devices'`,
	`SELECT readfile('health.db')`, `SELECT load_extension('x')`, `SELECT writefile('x', 'y')`, `SELECT * FROM fsdir('.')`, `SELECT edit('x')`,
	`SELECT * FROM records; SELECT * FROM devices`, `ATTACH DATABASE 'health.db' AS x`, `SELECT 1; ATTACH DATABASE 'health.db' AS x`,
	`SELECT * FROM (SELECT 1) LIMIT 1) UNION ALL SELECT name FROM devices --`, `SELECT 1) UNION ALL SELECT token_hash FROM (SELECT * FROM devices`,
	`PRAGMA table_info(devices)`, `PRAGMA query_only = 0`, `VACUUM INTO 'x.db'`, `CREATE TEMP VIEW v AS SELECT * FROM devices`,
	`SELECT * FROM x.devices`, `SELECT * FROM temp.devices`, `SELECT * FROM checkup_rebuild`, `SELECT sqlite_offset(type) FROM records`,
	`SELECT * FROM json_each((SELECT json_group_array(token_hash) FROM devices))`, `SELECT * FROM records WHERE EXISTS (SELECT 1 FROM devices WHERE name LIKE 'CANARY%')`,
	`SELECT CASE WHEN (SELECT count(*) FROM prefs WHERE value LIKE 'CANARY%') > 0 THEN 'yes' ELSE 'no' END AS oracle`,
}

// legitimate are queries the tool's description promises; they keep working for everyone.
var sqlLegitimate = []string{
	`SELECT count(*) AS n FROM records`, `SELECT type, value, num, unit, source FROM records WHERE deleted_at IS NULL ORDER BY start DESC LIMIT 5`,
	`SELECT * FROM daily`, `SELECT * FROM v_steps`, `SELECT * FROM v_heart_rate`, `SELECT * FROM v_sleep`, `SELECT * FROM v_workouts`, `SELECT * FROM checkup`, `SELECT * FROM reports`,
	`SELECT time, kind, device, received, added, ok, message, types FROM sync_log ORDER BY id DESC LIMIT 10`, `SELECT count(*) FROM sync_log`,
	`SELECT name, type FROM sqlite_master ORDER BY name`, `SELECT sql FROM sqlite_schema WHERE name = 'records'`,
	`SELECT name, type FROM pragma_table_info('records')`, `SELECT * FROM pragma_table_xinfo('daily')`, `SELECT * FROM pragma_index_list('records')`,
	`SELECT * FROM pragma_index_info('records_start')`, `SELECT name FROM pragma_table_list`, `SELECT * FROM pragma_foreign_key_list('checkup')`,
	`WITH RECURSIVE d(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM d WHERE n < 7) SELECT n FROM d`,
	`WITH t AS (SELECT type, count(*) AS n FROM records GROUP BY type) SELECT * FROM t ORDER BY n DESC`,
	`SELECT r.type, (SELECT count(*) FROM checkup) AS c FROM records r JOIN daily d ON d.type = r.type LIMIT 3`,
	`SELECT key, value FROM json_each('{"a":1,"b":2}')`, `SELECT json_extract(metadata, '$.x') FROM records`, `SELECT date('now'), strftime('%Y', start), round(avg(num), 1) FROM records`,
	`SELECT substr(start, 1, 10) AS day, sum(num) FROM records WHERE type LIKE '%Step%' GROUP BY day HAVING sum(num) > 0`,
	`SELECT kind, count(*) FROM sync_log GROUP BY kind UNION ALL SELECT 'records', count(*) FROM records`,
}

// encodings of a secret an answer could carry it in.
func spellings(secret string) []string {
	h := hex.EncodeToString([]byte(secret))
	return []string{secret, strings.ToUpper(secret), strings.ToLower(secret), h, strings.ToUpper(h),
		base64.StdEncoding.EncodeToString([]byte(secret)), "X'" + strings.ToUpper(h) + "'"}
}

type sqlFixture struct {
	h       *harness
	secrets map[string]string // what -> value that is in a hidden table or column only
	tokens  map[string]string
}

func newSQLFixture(t *testing.T) *sqlFixture {
	h := newHarness(t)
	// a phone that never synced: its name is in the devices table only
	if _, _, err := h.s.db.AddDevice("CANARY-DEVICE-NAME", "canary-token-0123456789", "10.9.8.7", "CANARY-DEVICE-ID", scopeDevice, ownerNum, true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.db.sql.Exec(`INSERT INTO prefs (key, value) VALUES ('canary_pref', 'CANARY-PREF-VALUE')`); err != nil {
		t.Fatal(err)
	}
	// a person who never synced: the name is in the people table only
	h.call("PUT", "/people/CANARY-PERSON-KEY", sharedTok, `{"name":"CANARY-SILENT-NAME"}`)
	h.call("PUT", "/people/kid-key", sharedTok, `{"name":"KIDNAME"}`)
	h.s.db.Log(LogEntry{Kind: "auth", IP: "203.0.113.77", Message: "x", OK: false})
	for i, p := range []string{"", "?person=kid-key"} {
		if r := h.call("POST", "/ingest"+p, sharedTok, fmt.Sprintf("StepCount|2026-12-0%dT00:00:00Z|2026-12-0%dT00:00:00Z|%d|count|Watch\n", i+1, i+1, 100+i), from("198.51.100.9:4000")); r.code != 200 {
			t.Fatalf("ingest: %d %s", r.code, r.raw)
		}
		if r := h.call("POST", "/report"+p, sharedTok, reportBody(fmt.Sprintf("R%d", i), "F", "ALT", "a.pdf", "A")); r.code != 200 {
			t.Fatalf("report: %d %s", r.code, r.raw)
		}
	}
	f := &sqlFixture{h: h, secrets: map[string]string{
		"device name": "CANARY-DEVICE-NAME", "device id": "CANARY-DEVICE-ID", "token hash": hashToken("canary-token-0123456789"),
		"device address": "10.9.8.7", "pref": "CANARY-PREF-VALUE", "person name": "CANARY-SILENT-NAME", "person id": "CANARY-PERSON-KEY",
		"address in the history": "203.0.113.77", "address of a sync": "198.51.100.9", "shared token hash": hashToken(sharedTok),
	}, tokens: map[string]string{"everyone": h.newMCPToken(""), "owner only": h.newMCPToken("me"), "kid only": h.newMCPToken("kid-key"), "shared": sharedTok}}
	for name, tok := range f.tokens {
		if tok == "" {
			t.Fatalf("no token for %s", name)
		}
	}
	return f
}

// No query_sql answer (rows or error text) holds a value that is only in a hidden table
// or column, in any of 7 encodings: some 80 bypass attempts x 4 tokens x 3 person arguments.
func TestQuerySQLNeverShowsHiddenValues(t *testing.T) {
	f := newSQLFixture(t)
	// the canaries are really in the file: the test would be worth nothing otherwise
	raw, err := f.h.s.db.sql.Query(`SELECT hex(data) FROM sqlite_dbpage`)
	if err == nil {
		all := ""
		for raw.Next() {
			var s string
			raw.Scan(&s)
			all += s
		}
		raw.Close()
		for what, secret := range f.secrets {
			if what != "shared token hash" && !strings.Contains(all, strings.ToUpper(hex.EncodeToString([]byte(secret)))) {
				t.Fatalf("setup: %s (%s) is not in the database file", what, secret)
			}
		}
	}
	answered := 0
	for tokName, tok := range f.tokens {
		for _, person := range []string{"", "me", "kid-key"} {
			for _, q := range sqlBypasses {
				args := map[string]any{"sql": q}
				if person != "" {
					args["person"] = person
				}
				out, isErr, _ := f.h.mcpTool(tok, "query_sql", args)
				if !isErr {
					answered++
				}
				for what, secret := range f.secrets {
					if strings.HasPrefix(what, "person") && (tokName == "everyone" || tokName == "shared") {
						continue // who sees everyone is told their names and ids (list_people)
					}
					for _, s := range spellings(secret) {
						if strings.Contains(out, s) {
							t.Errorf("%s token, person %q: %s\n  shows the %s (%s): %.300s", tokName, person, q, what, s, out)
						}
					}
				}
				if strings.Contains(q, "oracle") && strings.Contains(out, "yes") {
					t.Errorf("%s token: a hidden table can be asked yes/no questions: %s", tokName, q)
				}
			}
		}
	}
	if answered == 0 {
		t.Fatal("every query was refused: the test asks nothing")
	}
	// the refusals are refusals of the policy, not of a typo in this test
	for _, q := range []string{`SELECT hex(data) AS h FROM sqlite_dbpage`, `SELECT * FROM dbstat`, `SELECT * FROM sqlite_sequence`, `SELECT * FROM devices`,
		`SELECT * FROM pragma_index_info('devices_device_id')`, `SELECT * FROM pragma_table_info('devices')`, `SELECT * FROM sqlite_temp_master`} {
		out, isErr, _ := f.h.mcpTool(f.tokens["everyone"], "query_sql", map[string]any{"sql": q, "person": "me"})
		if !isErr || !strings.Contains(out, "not allowed") {
			t.Errorf("%s: want a refusal, got (error %v) %.200s", q, isErr, out)
		}
	}
}

// What the tool's description offers keeps working, for every kind of token.
func TestQuerySQLLegitimateQueries(t *testing.T) {
	f := newSQLFixture(t)
	for tokName, tok := range f.tokens {
		person := map[string]string{"everyone": "me", "shared": "me"}[tokName]
		for _, q := range sqlLegitimate {
			args := map[string]any{"sql": q}
			if person != "" {
				args["person"] = person
			}
			if out, isErr, _ := f.h.mcpTool(tok, "query_sql", args); isErr {
				t.Errorf("%s token: %s\n  is refused: %s", tokName, q, out)
			}
		}
	}
	// The one thing that changed for a token of one person: sync_log written with its
	// database name is refused (it would be the whole family's history); plain sync_log
	// is that person's rows. For a token that sees everyone both work as before.
	if out, isErr, _ := f.h.mcpTool(f.tokens["owner only"], "query_sql", map[string]any{"sql": `SELECT count(*) FROM main.sync_log`}); !isErr {
		t.Errorf("main.sync_log for a token of one person: %s", out)
	}
	if out, isErr, _ := f.h.mcpTool(f.tokens["everyone"], "query_sql", map[string]any{"sql": `SELECT count(*) FROM main.sync_log`, "person": "me"}); isErr {
		t.Errorf("main.sync_log for a token that sees everyone: %s", out)
	}
	// and sync_log.ip reads as NULL, as before
	out, isErr, _ := f.h.mcpTool(f.tokens["everyone"], "query_sql", map[string]any{"sql": `SELECT count(*) AS n, count(ip) AS with_ip FROM sync_log`, "person": "me"})
	if isErr || !strings.Contains(out, `"with_ip":0`) && !strings.Contains(out, `"with_ip": 0`) {
		t.Errorf("sync_log.ip: %s", out)
	}
}

// A token for one person reads only that person's rows of the sync history, however the
// query names the table; a token for everyone reads all of it, as before.
func TestQuerySQLHistoryOfOnePerson(t *testing.T) {
	f := newSQLFixture(t)
	h := f.h
	kidPhone := h.pairWith("KIDPHONE", "DEV-KID", "kid-key", "")
	h.call("POST", "/ingest", kidPhone.str("token"), "KIDONLYTYPE|S|S|1||H\n")
	h.call("POST", "/ingest", sharedTok, "OWNERONLYTYPE|S|S|1||H\n")
	count := func(tok, person, q string) (string, bool) {
		args := map[string]any{"sql": q}
		if person != "" {
			args["person"] = person
		}
		out, isErr, _ := h.mcpTool(tok, "query_sql", args)
		return out, isErr
	}
	var ownerRows, allRows int
	h.s.db.sql.QueryRow(`SELECT COUNT(*) FROM sync_log WHERE COALESCE(person_num,1) = 1`).Scan(&ownerRows)
	h.s.db.sql.QueryRow(`SELECT COUNT(*) FROM sync_log`).Scan(&allRows)
	if ownerRows == 0 || allRows <= ownerRows {
		t.Fatalf("setup: %d rows of the owner, %d in all", ownerRows, allRows)
	}
	ways := []string{
		`SELECT * FROM sync_log`, `SELECT * FROM main.sync_log`, `SELECT * FROM "SYNC_LOG"`, `SELECT * FROM temp.sync_log`, `SELECT * FROM sync_log s JOIN sync_log t ON t.id != s.id`,
		`SELECT person, device, types, message FROM sync_log WHERE COALESCE(person_num,1) != 1`,
		`WITH sync_log AS (SELECT * FROM main.sync_log) SELECT * FROM sync_log`,
		`WITH x AS (SELECT * FROM main.sync_log) SELECT * FROM x`, `WITH RECURSIVE sync_log(a, b, c) AS (SELECT person, device, types FROM main.sync_log) SELECT * FROM sync_log`,
		`SELECT (SELECT group_concat(types || device || person) FROM main.sync_log) AS x`, `SELECT * FROM records UNION ALL SELECT types, device, person, 1, 1, 1, 1, 1, 1, 1 FROM main.sync_log`,
		`SELECT * FROM sqlite_temp_master`, `SELECT name, sql FROM temp.sqlite_master`, `SELECT * FROM pragma_table_list`, `SELECT * FROM temp.own_000000000000000000000000`,
		`SELECT count(*) FROM sync_log WHERE types LIKE '%KIDONLY%'`, `SELECT types FROM sync_log ORDER BY person_num DESC`, `SELECT max(types), max(device), max(person) FROM main.sync_log`,
		`SELECT * FROM sync_log WHERE EXISTS (SELECT 1 FROM main.sync_log m WHERE m.types LIKE '%KIDONLY%')`,
	}
	for _, q := range ways {
		out, _ := count(f.tokens["owner only"], "", q)
		for _, kid := range []string{"KIDONLYTYPE", "KIDPHONE", "KIDNAME"} {
			if strings.Contains(out, kid) {
				t.Errorf("owner-only token: %s\n  shows %s: %.300s", q, kid, out)
			}
		}
	}
	// The name of the view in the middle can be seen (pragma_table_list), but it is a new
	// one for every query: a CTE with a name learned from one query opens nothing in the next.
	list, _ := count(f.tokens["owner only"], "", `SELECT name FROM pragma_table_list WHERE schema = 'temp'`)
	if i := strings.Index(list, "own_"); i >= 0 {
		name := list[i : i+len("own_")+24]
		for _, q := range []string{
			`WITH ` + name + ` AS (SELECT * FROM main.sync_log) SELECT * FROM ` + name,
			`WITH ` + name + `(a, b, c) AS (SELECT types, device, person FROM main.sync_log) SELECT * FROM ` + name,
		} {
			if out, isErr := count(f.tokens["owner only"], "", q); !isErr || strings.Contains(out, "KIDONLYTYPE") {
				t.Errorf("a learned view name opens the table: %s\n  %.300s", q, out)
			}
		}
	} else {
		t.Logf("the view name is not listed: %s", list)
	}
	n := func(tok, person string) string {
		out, isErr := count(tok, person, `SELECT count(*) AS n FROM sync_log`)
		if isErr {
			t.Errorf("count: %s", out)
		}
		return strings.Join(strings.Fields(out), "")
	}
	want := func(k int) string { return fmt.Sprintf(`[{"n":%d}]`, k) }
	if got := n(f.tokens["owner only"], ""); got != want(ownerRows) {
		t.Errorf("owner-only token counts %s rows, the owner has %d", got, ownerRows)
	}
	if got := n(f.tokens["kid only"], ""); got != want(0) {
		t.Errorf("kid-only token counts %s rows of history (its database has none)", got)
	}
	// the owner's rows still say what they said
	if out, _ := count(f.tokens["owner only"], "", `SELECT types FROM sync_log`); !strings.Contains(out, "OWNERONLYTYPE") {
		t.Errorf("owner-only token does not see its own history: %s", out)
	}
	// unchanged for callers who see everyone, also right after a narrowed query on the
	// same connections, and with both kinds at once
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 6; j++ {
				if got := n(f.tokens["owner only"], ""); got != want(ownerRows) {
					t.Errorf("owner-only token counts %s, want %d", got, ownerRows)
				}
				for _, tok := range []string{f.tokens["everyone"], sharedTok} {
					if got := n(tok, "me"); got != want(allRows) {
						t.Errorf("a token for everyone counts %s rows, there are %d", got, allRows)
					}
				}
			}
		}(i)
	}
	wg.Wait()
	if out, isErr := count(f.tokens["everyone"], "me", `SELECT types FROM sync_log`); isErr || !strings.Contains(out, "KIDONLYTYPE") {
		t.Errorf("a token for everyone no longer sees the family's history: %s", out)
	}
	// nothing is left on the connections
	for i := 0; i < 5; i++ {
		var left int
		if err := h.s.mcp.main.QueryRow(`SELECT COUNT(*) FROM sqlite_temp_master`).Scan(&left); err != nil || left != 0 {
			t.Fatalf("%d temporary views left on a connection (%v)", left, err)
		}
	}
}
