package server

// People, phones and tokens: a state machine over the HTTP API, and the route x token
// matrix with canary values. See docs/INVARIANTS.md.

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// peopleMachine drives pairing, revoking, deleting, moving, adding, deleting and merging.
// Who a pairing phone becomes is specified case by case in TestExhaustivePairPerson; here
// the database says who is who, and the model keeps what must not change by accident:
// which samples each person has, and which token of each phone is the live one.
type peopleMachine struct {
	rt      *rapid.T
	h       *harness
	data    map[int64]map[string]bool // person number -> samples
	live    map[string]string         // device id -> its newest token
	dead    []string                  // tokens that were replaced, revoked or deleted
	maxRow  int64                     // largest devices.id seen
	samples int
}

var (
	pmPhones = []string{"PHONE-A", "PHONE-B", "PHONE-C"}
	pmKeys   = []string{"key-a", "key-b", "key-c"}
)

func (m *peopleMachine) num(key string) (int64, bool) {
	p, ok := m.h.s.db.personByKey(key)
	return p.Num, ok
}

func (m *peopleMachine) pair() {
	dev := rapid.SampledFrom(pmPhones).Draw(m.rt, "phone")
	key := rapid.SampledFrom(append([]string{""}, pmKeys...)).Draw(m.rt, "person id")
	r := m.h.pairWith("iPhone "+dev, dev, key, "")
	if r.code != 200 || r.str("token") == "" {
		m.rt.Fatalf("pair %s as %q: %d %s", dev, key, r.code, r.raw)
	}
	if old := m.live[dev]; old != "" {
		m.dead = append(m.dead, old)
	}
	m.live[dev] = r.str("token")
	d, ok := m.h.s.db.DeviceByDeviceID(dev)
	if !ok {
		m.rt.Fatalf("no row for %s after pairing", dev)
	}
	// I36: a row number is never given to another phone
	if d.ID > m.maxRow {
		m.maxRow = d.ID
	}
}

func (m *peopleMachine) pickPhone() (Device, string, bool) {
	dev := rapid.SampledFrom(pmPhones).Draw(m.rt, "phone")
	d, ok := m.h.s.db.DeviceByDeviceID(dev)
	return d, dev, ok
}

func (m *peopleMachine) revoke() {
	d, dev, ok := m.pickPhone()
	if !ok {
		m.rt.Skip("not paired")
	}
	if r := m.h.call("POST", "/api/devices/"+itoa(d.ID)+"/revoke", "", "", local()); r.code != 200 {
		m.rt.Fatalf("revoke: %d %s", r.code, r.raw)
	}
	if tok := m.live[dev]; tok != "" {
		m.dead = append(m.dead, tok)
		delete(m.live, dev)
	}
}

func (m *peopleMachine) deletePhone() {
	d, dev, ok := m.pickPhone()
	if !ok {
		m.rt.Skip("not paired")
	}
	if r := m.h.call("DELETE", "/api/devices/"+itoa(d.ID), "", "", local()); r.code != 200 {
		m.rt.Fatalf("delete phone: %d %s", r.code, r.raw)
	}
	// only a revoked phone is deleted; for any other the call answers ok and does nothing
	if _, still := m.h.s.db.DeviceByDeviceID(dev); still != !d.Revoked {
		m.rt.Fatalf("delete of %s (revoked %v): row still there = %v", dev, d.Revoked, still)
	}
}

func (m *peopleMachine) movePhone() {
	d, _, ok := m.pickPhone()
	key := rapid.SampledFrom(pmKeys).Draw(m.rt, "to")
	if _, there := m.num(key); !ok || !there {
		m.rt.Skip("nothing to move")
	}
	if r := m.h.call("PATCH", "/api/devices/"+itoa(d.ID), "", mustJSON(map[string]string{"person": key}), local()); r.code != 200 {
		m.rt.Fatalf("move: %d %s", r.code, r.raw)
	}
}

func (m *peopleMachine) addPerson() {
	key := rapid.SampledFrom(pmKeys).Draw(m.rt, "person id")
	if r := m.h.call("PUT", "/people/"+key, sharedTok, `{"name":"N"}`); r.code != 200 {
		m.rt.Fatalf("add person: %d %s", r.code, r.raw)
	}
}

func (m *peopleMachine) ingest() {
	key := rapid.SampledFrom(append([]string{""}, pmKeys...)).Draw(m.rt, "person id")
	n := int64(ownerNum)
	target := "/ingest"
	if key != "" {
		var ok bool
		if n, ok = m.num(key); !ok {
			m.rt.Skip("no such person")
		}
		target += "?person=" + key
	}
	// a sample other people may have too (so that a merge meets equal rows) or a new one
	s := rapid.IntRange(0, 3).Draw(m.rt, "sample")
	if s == 3 {
		m.samples++
		s = 100 + m.samples
	}
	line := fmt.Sprintf("T%d|2026-12-01T00:00:00Z|2026-12-01T00:00:00Z|1||H", s)
	if r := m.h.call("POST", target, sharedTok, line+"\n"); r.code != 200 {
		m.rt.Fatalf("ingest: %d %s", r.code, r.raw)
	}
	if m.data[n] == nil {
		m.data[n] = map[string]bool{}
	}
	m.data[n][line] = true
}

func (m *peopleMachine) deletePerson() {
	key := rapid.SampledFrom(pmKeys).Draw(m.rt, "person id")
	n, ok := m.num(key)
	if !ok {
		m.rt.Skip("no such person")
	}
	phones := m.h.s.db.phonesOf(n)
	r := m.h.call("DELETE", "/api/people/"+key, "", "", local())
	if n == ownerNum {
		if r.code == 200 {
			m.rt.Fatalf("the owner was deleted: %s", r.raw)
		}
		return
	}
	if phones > 0 {
		// a person with a phone that is not revoked is not deleted
		if _, still := m.num(key); r.code != 409 || !still {
			m.rt.Fatalf("delete of a person with %d phones: %d %s", phones, r.code, r.raw)
		}
		return
	}
	if r.code != 200 {
		m.rt.Fatalf("delete person: %d %s", r.code, r.raw)
	}
	delete(m.data, n)
	// its phones are signed out
	for dev, tok := range m.live {
		if d, ok := m.h.s.db.DeviceByDeviceID(dev); !ok || d.Revoked || d.PersonNum == 0 {
			m.dead = append(m.dead, tok)
			delete(m.live, dev)
		}
	}
}

func (m *peopleMachine) merge() {
	p := rapid.Permutation(pmKeys).Draw(m.rt, "from, into")
	from, okA := m.num(p[0])
	into, okB := m.num(p[1])
	if !okA || !okB || from == into || from == ownerNum {
		m.rt.Skip("nothing to merge")
	}
	if r := m.h.call("POST", "/api/people/"+p[0]+"/merge", "", mustJSON(map[string]string{"into": p[1]}), local()); r.code != 200 {
		m.rt.Fatalf("merge: %d %s", r.code, r.raw)
	}
	if m.data[into] == nil {
		m.data[into] = map[string]bool{}
	}
	for s := range m.data[from] {
		m.data[into][s] = true
	}
	delete(m.data, from)
	// the id of the merged person now means the person it was merged into
	if n, ok := m.num(p[0]); !ok || n != into {
		m.rt.Fatalf("after the merge id %s is person %d (found %v), want %d", p[0], n, ok, into)
	}
}

func (m *peopleMachine) check() {
	db := m.h.s.db
	people, err := db.PeopleList()
	if err != nil {
		m.rt.Fatal(err)
	}
	exists := map[int64]bool{}
	for _, p := range people {
		exists[p.Num] = true
		// what each person has is what was sent for them (and merged into them)
		pdb, err := m.h.s.personDB(p.Num)
		if err != nil {
			m.rt.Fatal(err)
		}
		rows, err := pdb.sql.Query(`SELECT type || '|' || start || '|' || "end" || '|' || value || '||' || source FROM records WHERE deleted_at IS NULL`)
		if err != nil {
			m.rt.Fatal(err)
		}
		got := []string{}
		for rows.Next() {
			var s string
			rows.Scan(&s)
			got = append(got, s)
		}
		rows.Close()
		want := []string{}
		for s := range m.data[p.Num] {
			want = append(want, s)
		}
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			m.rt.Fatalf("person %d has %v, the model %v", p.Num, got, want)
		}
	}
	for n := range m.data {
		if !exists[n] && len(m.data[n]) > 0 {
			m.rt.Fatalf("person %d is gone with its %d samples", n, len(m.data[n]))
		}
	}
	// I5: a phone that is not revoked belongs to a person who exists; one row per device id
	devs, err := db.Devices()
	if err != nil {
		m.rt.Fatal(err)
	}
	seen := map[string]bool{}
	for _, d := range devs {
		if d.DeviceID != "" {
			if seen[d.DeviceID] {
				m.rt.Fatalf("two rows for device id %s", d.DeviceID)
			}
			seen[d.DeviceID] = true
		}
		if d.Scope == scopeDevice && !d.Revoked && !exists[d.PersonNum] {
			m.rt.Fatalf("phone %+v belongs to nobody", d)
		}
		if d.ID > m.maxRow {
			m.rt.Fatalf("row %d appeared without a pairing (largest was %d)", d.ID, m.maxRow)
		}
	}
	// fix 13: the newest token of a phone works, every older one is dead
	for dev, tok := range m.live {
		if r := m.h.call("GET", "/auth", tok, ""); r.code != 200 {
			m.rt.Fatalf("the token of %s answers %d %s", dev, r.code, r.raw)
		}
		d, _ := db.DeviceByDeviceID(dev)
		// a phone without family rights reads its own person and nobody else
		if !d.Family {
			for _, p := range people {
				keys := personKeys(m.rt, db, p.Num)
				if len(keys) == 0 || p.Num == d.PersonNum {
					continue
				}
				if r := m.h.call("GET", "/stats?person="+keys[0], tok, ""); r.code != 403 {
					m.rt.Fatalf("%s (person %d, no family rights) reads person %d: %d %s", dev, d.PersonNum, p.Num, r.code, r.raw)
				}
			}
			st := m.h.call("GET", "/stats", tok, "")
			if st.code != 200 || num(st.obj["total"]) != len(m.data[d.PersonNum]) {
				m.rt.Fatalf("%s reads %s, its person %d has %d samples", dev, st.raw, d.PersonNum, len(m.data[d.PersonNum]))
			}
		}
	}
	for _, tok := range m.dead {
		if r := m.h.call("GET", "/auth", tok, ""); r.code != 401 {
			m.rt.Fatalf("an old token answers %d %s", r.code, r.raw)
		}
	}
}

func personKeys(rt *rapid.T, db *DB, n int64) []string {
	rows, err := db.sql.Query(`SELECT key FROM person_keys WHERE person = ? ORDER BY key`, n)
	if err != nil {
		rt.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		rows.Scan(&k)
		out = append(out, k)
	}
	return out
}

// Invariants I5, I8 (samples), I22, I36, fixes 13, 37 (with TestExhaustivePairPerson).
// Not generated: reports and uuids across a merge (C8), which person a history row is
// shown under after a delete (C4).
func TestPropPeopleAndPhones(t *testing.T) {
	base := t.TempDir()
	checkN(t, 40, func(rt *rapid.T) {
		m := &peopleMachine{rt: rt, h: iterHarness(rt, base), data: map[int64]map[string]bool{}, live: map[string]string{}}
		rt.Repeat(map[string]func(*rapid.T){
			"pair":          func(rt *rapid.T) { m.rt = rt; m.pair() },
			"revoke":        func(rt *rapid.T) { m.rt = rt; m.revoke() },
			"delete phone":  func(rt *rapid.T) { m.rt = rt; m.deletePhone() },
			"move phone":    func(rt *rapid.T) { m.rt = rt; m.movePhone() },
			"add person":    func(rt *rapid.T) { m.rt = rt; m.addPerson() },
			"ingest":        func(rt *rapid.T) { m.rt = rt; m.ingest() },
			"delete person": func(rt *rapid.T) { m.rt = rt; m.deletePerson() },
			"merge":         func(rt *rapid.T) { m.rt = rt; m.merge() },
			"":              func(rt *rapid.T) { m.rt = rt; m.check() },
		})
	})
}

// ---------------------------------------------------------------- route x token matrix (I21, I22, fixes 14, 15)

// Bounds: 9 kinds of token x every route of the server (GET and the writes below), asked
// from another computer on the local network, no dashboard password set. Each person's
// data carries a canary; an answer must never hold the canary of a person the token may
// not read.
func TestRouteTokenMatrix(t *testing.T) {
	h := newHarness(t)
	owner := h.pairWith("Owner iPhone", "DEV-OWNER", "owner-key", "Zen")
	kid := h.pairWith("Kid iPhone", "DEV-KID", "kid-key", "Kid")
	gone := h.pairWith("Old iPhone", "DEV-OLD", "old-key", "Old")
	if owner.obj["family"] != true || kid.obj["family"] == true {
		t.Fatalf("setup: owner %s kid %s", owner.raw, kid.raw)
	}
	d, _ := h.s.db.DeviceByDeviceID("DEV-OLD")
	h.call("POST", "/api/devices/"+itoa(d.ID)+"/revoke", "", "", local())
	fill := func(tok, canary string) {
		for _, r := range []reply{
			h.call("POST", "/ingest", tok, canary+"TYPE|2026-12-01T00:00:00Z|2026-12-01T00:00:00Z|1||"+canary+"SRC\n"),
			h.call("POST", "/report", tok, reportBody(canary+"REP", canary+"F", canary+"ITEM", canary+".txt", canary+"FILE")),
			h.call("POST", "/backup/chats", tok, `{"id":"`+canary+`CHAT","title":"`+canary+`TITLE"}`),
			h.call("POST", "/backup/settings", tok, `{"note":"`+canary+`SET"}`),
		} {
			if r.code != 200 {
				t.Fatalf("setup %s: %d %s", canary, r.code, r.raw)
			}
		}
	}
	fill(owner.str("token"), "CANARYOWNER")
	fill(kid.str("token"), "CANARYKID")
	aiOwner, aiKid, aiAll := h.newMCPToken("owner-key"), h.newMCPToken("kid-key"), h.newMCPToken("")
	if aiOwner == "" || aiKid == "" || aiAll == "" {
		t.Fatal("no AI tokens")
	}

	type tok struct {
		name, token string
		device      bool // a phone (or the shared token) that is signed in
		ai          bool
		sees        []string // canaries it may read
	}
	both := []string{"CANARYOWNER", "CANARYKID"}
	toks := []tok{
		{"no token", "", false, false, nil},
		{"unknown token", "nope-nope-nope-nope-nope", false, false, nil},
		{"revoked phone", gone.str("token"), false, false, nil},
		{"shared token", sharedTok, true, false, both},
		{"owner's phone", owner.str("token"), true, false, both},
		{"kid's phone", kid.str("token"), true, false, []string{"CANARYKID"}},
		{"AI, owner only", aiOwner, false, true, []string{"CANARYOWNER"}},
		{"AI, kid only", aiKid, false, true, []string{"CANARYKID"}},
		{"AI, everyone", aiAll, false, true, both},
	}
	leak := func(k tok, where, body string) {
		t.Helper()
		for _, c := range both {
			allowed := false
			for _, s := range k.sees {
				allowed = allowed || s == c
			}
			if !allowed && strings.Contains(body, c) {
				t.Errorf("%s: %s shows %s: %.300s", k.name, where, c, body)
			}
		}
	}
	deviceGets := []string{"/stats", "/auth", "/people", "/backup/chats", "/backup/settings", "/backup/reports",
		"/backup/chats/CANARYOWNERCHAT", "/backup/chats/CANARYKIDCHAT", "/backup/reports/CANARYOWNERREP", "/backup/reports/CANARYKIDREP",
		"/backup/reports/CANARYOWNERREP/files/CANARYOWNER.txt", "/backup/reports/CANARYKIDREP/files/CANARYKID.txt"}
	adminGets := []string{"/api/overview", "/api/logs", "/api/devices", "/api/pair", "/api/reports", "/api/reports/CANARYOWNERREP",
		"/api/reports/CANARYOWNERREP/files/CANARYOWNER.txt", "/api/daily", "/api/token", "/api/people"}
	people := []string{"", "?person=owner-key", "?person=kid-key", "?person=nobody"}
	for _, k := range toks {
		for _, path := range deviceGets {
			for _, q := range people {
				r := h.call("GET", path+q, k.token, "")
				leak(k, "GET "+path+q, string(r.raw))
				switch {
				case !k.device && !k.ai && r.code != 401:
					t.Errorf("%s: GET %s%s = %d, want 401", k.name, path, q, r.code)
				case k.ai && r.code/100 == 2 && strings.HasPrefix(path, "/backup/chats"), k.ai && r.code/100 == 2 && path == "/backup/settings":
					// an AI token reads samples and reports over HTTP too (the canaries
					// above say whose); chats and settings it gets through MCP only
					t.Errorf("%s: GET %s%s = %d", k.name, path, q, r.code)
				case k.name == "kid's phone" && q == "?person=owner-key" && path != "/auth" && path != "/people" && path != "/backup/settings" && r.code != 403:
					// (settings belong to the phone, not to a person: ?person is not looked at)
					t.Errorf("%s: GET %s%s = %d, want 403", k.name, path, q, r.code)
				case k.device && r.code >= 500:
					t.Errorf("%s: GET %s%s = %d %s", k.name, path, q, r.code, r.raw)
				}
			}
		}
		// fix 15: no token opens the dashboard's data from another computer
		for _, path := range adminGets {
			r := h.call("GET", path, k.token, "")
			if r.code/100 == 2 || strings.Contains(string(r.raw), "CANARY") || strings.Contains(string(r.raw), sharedTok+`"`) {
				t.Errorf("%s: GET %s from another computer = %d %.200s", k.name, path, r.code, r.raw)
			}
		}
		// writes
		writes := []struct{ method, path, body string }{
			{"POST", "/ingest", "W|S|S|1||H\n"},
			{"POST", "/ingest?person=owner-key", "W|S|S|1||H\n"},
			{"POST", "/report?person=owner-key", reportBody("W", "W", "w")},
			{"POST", "/backup/chats?person=owner-key", `{"id":"w"}`},
			{"DELETE", "/backup/chats/CANARYOWNERCHAT?person=owner-key", ""},
			{"PUT", "/people/owner-key", `{"name":"renamed"}`},
			{"PUT", "/people/new-person", `{"name":"new"}`},
			{"DELETE", "/people/owner-key", ""},
			{"POST", "/people/owner-key/claims", ""},
			{"POST", "/api/devices", `{"name":"x"}`},
			{"POST", "/api/people", `{"name":"x"}`},
			{"DELETE", "/api/people/kid-key", ""},
			{"POST", "/api/mcp", `{"enabled":false}`},
			{"POST", "/api/pair", ""},
		}
		if k.name == "kid's phone" || k.ai || !k.device {
			for _, w := range writes {
				if k.name == "kid's phone" && w.path == "/ingest" {
					continue // its own data
				}
				r := h.call(w.method, w.path, k.token, w.body)
				if r.code/100 == 2 {
					t.Errorf("%s: %s %s = %d %.200s", k.name, w.method, w.path, r.code, r.raw)
				}
			}
			// only a phone that manages the family (or the shared token) makes AI tokens
			if k.name != "kid's phone" {
				if r := h.call("POST", "/mcp/tokens", k.token, `{}`); r.code/100 == 2 {
					t.Errorf("%s: POST /mcp/tokens = %d %s", k.name, r.code, r.raw)
				}
			}
		}
		// MCP: every tool, for each person
		for _, tool := range []string{"list_people", "list_data_types", "daily_summary", "get_records", "get_checkups", "list_checkup_reports", "list_ai_chats", "get_app_settings"} {
			for _, person := range []string{"", "owner-key", "kid-key"} {
				args := map[string]any{}
				if person != "" {
					args["person"] = person
				}
				if tool == "get_records" || tool == "daily_summary" {
					args["type"] = "TYPE" // part of both canary types; the answer repeats it
				}
				txt, isErr, status := h.mcpTool(k.token, tool, args)
				leak(k, "MCP "+tool+" person="+person, txt)
				if !k.device && !k.ai && status != 401 {
					t.Errorf("%s: MCP %s = %d, want 401", k.name, tool, status)
				}
				if k.name == "AI, everyone" && person != "" && isErr {
					t.Errorf("%s: MCP %s person=%s is refused: %s", k.name, tool, person, txt)
				}
			}
		}
		for _, sql := range []string{"SELECT * FROM records", "SELECT * FROM checkup", "SELECT * FROM reports", "SELECT type FROM daily"} {
			for _, person := range []string{"", "owner-key", "kid-key"} {
				args := map[string]any{"sql": sql}
				if person != "" {
					args["person"] = person
				}
				txt, _, _ := h.mcpTool(k.token, "query_sql", args)
				leak(k, "MCP query_sql "+sql+" person="+person, txt)
			}
		}
	}
	// nothing above changed the owner's data
	if st := h.call("GET", "/stats", owner.str("token"), ""); num(st.obj["total"]) != 1 {
		t.Errorf("the owner has %v samples after the refused writes", st.obj["total"])
	}
	if p, ok := h.s.db.personByKey("owner-key"); !ok || p.Name != "Zen" {
		t.Errorf("the owner is now %+v (found %v)", p, ok)
	}
}
