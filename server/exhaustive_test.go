package server

// Exhaustive tests: where the state space is small, every case is tried against a
// specification written out here, instead of a sample of cases. Each test states its
// bounds. See docs/INVARIANTS.md.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modernc.org/sqlite"
	"pgregory.net/rapid"
)

// ---------------------------------------------------------------- pairing requests (I19, fix 11)

// Bounds: one phone (one device id, one address); every sequence of up to 6 events out of
// {request, allow, deny, withdraw, claim, poll, 61 seconds pass}: 7 + 7^2 + … + 7^6 =
// 137,256 sequences, each replayed on a fresh Pairing with its clock replaced.
//
// Specification: a small model of the request (below). Every return value must equal the
// model's, and on top of that: a request hands out its token at most once, only after an
// "allow" that was accepted, never after a "deny", never when it expired unanswered.
func TestExhaustivePairingRequests(t *testing.T) {
	const depth = 6
	events := []string{"request", "allow", "deny", "withdraw", "claim", "poll", "tick"}
	type modelReq struct {
		id       string
		status   string // pending, approved, denied
		expires  time.Time
		inMap    bool
		allowed  bool // an allow was accepted
		refused  bool // a deny was accepted
		tokens   int
		answered int
	}
	seqs := 0
	dir := t.TempDir() // requests live in memory only; one folder for all
	var run func(seq []int)
	replay := func(seq []int) {
		seqs++
		now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		p := NewPairing(dir)
		p.rq.popup = nil
		p.rq.now = func() time.Time { return now }
		var cur *modelReq
		var all []*modelReq
		var hits []time.Time
		status := func(m *modelReq) string {
			if m.status == reqPending && !now.Before(m.expires) {
				return reqExpired
			}
			return m.status
		}
		fail := func(i int, format string, a ...any) {
			names := []string{}
			for _, e := range seq[:i+1] {
				names = append(names, events[e])
			}
			t.Fatalf("after %v: %s", names, fmt.Sprintf(format, a...))
		}
		for i, e := range seq {
			switch events[e] {
			case "request":
				// the model of Request: forget what is long over, return the open request
				// of this phone, else limit, else open a new one
				for _, m := range all {
					if now.After(m.expires.Add(requestKeep)) {
						m.inMap = false
					}
				}
				keep := hits[:0]
				for _, h := range hits {
					if now.Sub(h) < rateWindow {
						keep = append(keep, h)
					}
				}
				hits = keep
				pp, _, err := p.Request(pairRequest{Device: "iPhone", DeviceID: "PHONE"}, "", "192.168.1.9", false)
				switch {
				case cur != nil && cur.inMap && status(cur) == reqPending:
					if err != nil || pp.ID != cur.id {
						fail(i, "asking again did not return the open request: %v", err)
					}
				case len(hits) >= rateMax:
					if err != errRateLimited {
						fail(i, "request %d in ten minutes: %v", len(hits)+1, err)
					}
				default:
					if err != nil {
						fail(i, "request refused: %v", err)
					}
					for _, m := range all {
						if m.id == pp.ID {
							fail(i, "a request id was used again")
						}
					}
					hits = append(hits, now)
					cur = &modelReq{id: pp.ID, status: reqPending, expires: now.Add(requestTTL), inMap: true}
					all = append(all, cur)
				}
			case "allow", "deny":
				if cur == nil {
					if p.Answer("nope", events[e] == "allow") {
						fail(i, "an unknown request was answered")
					}
					continue
				}
				want := cur.inMap && status(cur) == reqPending
				if got := p.Answer(cur.id, events[e] == "allow"); got != want {
					fail(i, "Answer = %v, want %v", got, want)
				}
				if want {
					cur.answered++
					if events[e] == "allow" {
						cur.status, cur.allowed = reqApproved, true
					} else {
						cur.status, cur.refused = reqDenied, true
					}
				}
			case "withdraw":
				if cur == nil {
					continue
				}
				if got := p.Withdraw(cur.id); got != cur.inMap {
					fail(i, "Withdraw = %v, want %v", got, cur.inMap)
				}
				cur.inMap = false
			case "claim":
				if cur == nil {
					continue
				}
				want := cur.inMap && cur.status == reqApproved
				got := p.Claim(cur.id)
				if got != want {
					fail(i, "Claim = %v, want %v", got, want)
				}
				if got {
					cur.tokens++
					cur.inMap = false
				}
			case "poll":
				if cur == nil {
					continue
				}
				_, st, found := p.Wait(context.Background(), cur.id, 0)
				if found != cur.inMap || (found && st != status(cur)) {
					fail(i, "poll = %q found %v, want %q found %v", st, found, status(cur), cur.inMap)
				}
			case "tick":
				now = now.Add(61 * time.Second)
			}
			// the safety properties, whatever the model says
			for _, m := range all {
				if m.tokens > 1 || m.answered > 1 || (m.tokens == 1 && !m.allowed) || (m.tokens > 0 && m.refused) {
					fail(i, "request %+v", *m)
				}
			}
			if n := len(p.Pending()); n > 1 {
				fail(i, "%d requests of one phone are waiting", n)
			}
		}
	}
	run = func(seq []int) {
		if len(seq) > 0 {
			replay(seq)
		}
		if len(seq) == depth {
			return
		}
		for e := range events {
			run(append(seq, e))
		}
	}
	run(nil)
	t.Logf("%d event sequences of up to %d events", seqs, depth)
}

// Fix 11: a dialog that could not be shown (answered = false) never changes a request. The
// dialog only exists on macOS, so the rest of this test is skipped elsewhere.
func TestPopupThatWasNotAnsweredChangesNothing(t *testing.T) {
	if osTag() != "mac" {
		t.Skip("the native dialog is macOS only")
	}
	for _, allowed := range []bool{false, true} {
		p := NewPairing(t.TempDir())
		shown := make(chan struct{})
		p.rq.popup = func(ctx context.Context, pp *PendingPair) (bool, bool) {
			defer close(shown)
			return allowed, false // nobody clicked
		}
		pp, _, err := p.Request(pairRequest{Device: "iPhone"}, "", "192.168.1.9", true)
		if err != nil {
			t.Fatal(err)
		}
		<-shown
		time.Sleep(10 * time.Millisecond)
		if _, st, found := p.Wait(context.Background(), pp.ID, 0); !found || st != reqPending {
			t.Fatalf("allowed=%v answered=false changed the request to %q (found %v)", allowed, st, found)
		}
		if p.Claim(pp.ID) {
			t.Fatal("a token for a request nobody allowed")
		}
	}
}

// ---------------------------------------------------------------- pairing code (I20)

// Bounds: every sequence of up to 8 guesses, each right or wrong, on a fresh code (2 + 4 +
// … + 2^8 = 510 sequences), and the same on a code that has expired.
//
// Specification: a guess succeeds if and only if it is right, the code has not expired, no
// right guess came before, and fewer than 5 wrong guesses came before.
func TestExhaustivePairingCode(t *testing.T) {
	dir := t.TempDir()
	for _, expired := range []bool{false, true} {
		for n := 1; n <= 8; n++ {
			for bits := 0; bits < 1<<n; bits++ {
				p := NewPairing(dir)
				c, err := p.New()
				if err != nil {
					t.Fatal(err)
				}
				if expired {
					// the file is shared with `healthsync-server pair`: write one that is past its time
					b, _ := json.Marshal(PairCode{Code: c.Code, Expires: float64(time.Now().Add(-time.Second).Unix())})
					if err := os.WriteFile(p.file, b, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				wrong := "000000"
				if c.Code == wrong {
					wrong = "111111"
				}
				used, wrongs := false, 0
				for i := 0; i < n; i++ {
					right := bits>>i&1 == 1
					guess := wrong
					if right {
						guess = c.Code[:3] + " " + c.Code[3:] // as people type it
					}
					want := right && !expired && !used && wrongs < pairMaxTries
					if got := p.Check(guess); got != want {
						t.Fatalf("expired=%v guesses=%0*b, guess %d (right=%v): Check = %v, want %v", expired, n, bits, i, right, got, want)
					}
					if want {
						used = true
					}
					if !right {
						wrongs++
					}
					_, live := p.Current()
					if wantLive := !expired && !used && wrongs < pairMaxTries; live != wantLive {
						t.Fatalf("expired=%v guesses=%0*b after guess %d: code live = %v, want %v", expired, n, bits, i, live, wantLive)
					}
				}
			}
		}
	}
}

// ---------------------------------------------------------------- who a pairing phone becomes (I7, I23, fix 37)

// Bounds: owner claimed by a phone or not (2) x owner has a phone that is not revoked or
// not (2) x the phone asking (9: no device id, unknown id, known as the owner's with and
// without family rights, known as another person's with and without, known but its
// person was deleted, revoked as the owner's or as another person's with family rights)
// x the person id it sends (4: none, the owner's, another person's, unknown) = 144 cases,
// less the 18 where "the owner's id" does not exist yet.
//
// Specification: docs/people-api.md, restated below. On top: family rights are only
// given when the owner was free, or the id sent is the owner's, or the phone keeps what
// it had (fix 37); and a phone that was revoked gets them only when the owner was free.
func TestExhaustivePairPerson(t *testing.T) {
	h := newHarness(t)
	devices := []string{"none", "unknown", "owner+family", "owner", "other", "other+family", "orphan", "owner+family revoked", "other+family revoked"}
	ids := []string{"", "owner-key", "other-key", "new-key"}
	cases := 0
	for _, claimed := range []bool{false, true} {
		for _, ownerPhone := range []bool{false, true} {
			for _, dev := range devices {
				for _, id := range ids {
					if id == "owner-key" && !claimed {
						continue
					}
					cases++
					name := fmt.Sprintf("claimed=%v ownerPhone=%v device=%q id=%q", claimed, ownerPhone, dev, id)
					// one server for all cases (opening one per case takes a minute with
					// -race): the tables a case touches are emptied first
					db := h.s.db
					if _, err := db.sql.Exec(`DELETE FROM devices; DELETE FROM person_keys WHERE key != ?1; DELETE FROM person_claims; DELETE FROM people WHERE id > 1;
						INSERT OR IGNORE INTO person_keys (key, person) VALUES (?1, 1); UPDATE people SET key = ?1 WHERE id = 1`, ownerKey); err != nil {
						t.Fatal(err)
					}
					if db.ownerClaimed() || db.phonesOf(ownerNum) != 0 {
						t.Fatal("the reset between cases did not free the owner")
					}
					other, err := db.addPerson("other-key", personFields{})
					if err != nil || other.Num != 2 {
						t.Fatal(err, other)
					}
					if claimed {
						if err := db.addPersonKey("owner-key", ownerNum); err != nil {
							t.Fatal(err)
						}
					}
					if ownerPhone {
						db.AddDevice("the owner's phone", newToken(), "", "OWNER-PHONE", scopeDevice, ownerNum, true)
					}
					req := pairRequest{Device: "iPhone", DeviceID: "PHONE", PersonID: id}
					// what the phone asking was before: (known, person, family, revoked)
					var known, hadFamily, wasRevoked bool
					var hadPerson int64
					add := func(person int64, family bool) {
						if _, _, err := db.AddDevice("iPhone", newToken(), "", "PHONE", scopeDevice, person, family); err != nil {
							t.Fatal(err)
						}
						known, hadPerson, hadFamily = true, person, family
					}
					switch dev {
					case "none":
						req.DeviceID = ""
					case "owner+family":
						add(ownerNum, true)
					case "owner":
						add(ownerNum, false)
					case "other":
						add(other.Num, false)
					case "other+family":
						add(other.Num, true)
					case "orphan": // what forgetPerson leaves of a deleted person's revoked phone
						add(other.Num, false)
						if _, err := db.sql.Exec(`UPDATE devices SET person = NULL, family = 0, revoked = 1 WHERE device_id = 'PHONE'`); err != nil {
							t.Fatal(err)
						}
						known = false
					case "owner+family revoked":
						add(ownerNum, true)
						d, _ := db.DeviceByDeviceID("PHONE")
						db.RevokeDevice(d.ID)
						wasRevoked = true
					case "other+family revoked":
						add(other.Num, true)
						d, _ := db.DeviceByDeviceID("PHONE")
						db.RevokeDevice(d.ID)
						wasRevoked = true
					}
					ownerFree := !claimed && db.phonesOf(ownerNum) == 0
					before, _ := db.PeopleList()

					// the specification
					var wantPerson int64 // 0: a new person
					var wantFamily bool
					idOwner := map[string]int64{"owner-key": ownerNum, "other-key": other.Num}[id]
					switch {
					case idOwner != 0:
						wantPerson, wantFamily = idOwner, idOwner == ownerNum
						if known && hadPerson == idOwner {
							wantFamily = hadFamily
						}
					case known:
						wantPerson, wantFamily = hadPerson, hadFamily
					case ownerFree:
						wantPerson, wantFamily = ownerNum, true
					}
					// a phone that was revoked keeps its person, not its rights: it has them
					// only as the first phone of an owner nobody has taken
					if wasRevoked {
						wantFamily = wantPerson == ownerNum && ownerFree
					}

					n, family, err := h.s.pairPerson(req)
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					after, _ := db.PeopleList()
					if wantPerson == 0 {
						if len(after) != len(before)+1 || n != after[len(after)-1].Num || n == ownerNum || n == other.Num || family {
							t.Fatalf("%s: got person %d family %v, want a new person without family rights", name, n, family)
						}
					} else if n != wantPerson || family != wantFamily || len(after) != len(before) {
						t.Fatalf("%s: got person %d family %v (%d people), want person %d family %v (%d people)", name, n, family, len(after), wantPerson, wantFamily, len(before))
					}
					// fix 37
					if family && !(ownerFree || idOwner == ownerNum || (known && hadFamily && hadPerson == n)) {
						t.Fatalf("%s: family rights out of nowhere", name)
					}
					if family && wasRevoked && !ownerFree {
						t.Fatalf("%s: a revoked phone has its family rights back", name)
					}
					// the id sent is now an id of the person the phone belongs to
					if id != "" {
						if p, ok := db.personByKey(id); !ok || p.Num != n {
							t.Fatalf("%s: id %q is person %d (found %v), the phone is person %d", name, id, p.Num, ok, n)
						}
					}
					if _, ok := db.personByNum(n); !ok {
						t.Fatalf("%s: person %d does not exist", name, n)
					}
				}
			}
		}
	}
	if cases != 126 {
		t.Fatalf("%d cases, expected 126", cases)
	}
}

// ---------------------------------------------------------------- who may see whom (I22)

// Bounds: scope {device, mcp} x family {no, yes} x the token's person {none, 1, 2, 3} x
// the person asked for {1, 2, 3}: 48 cases, each with its expected answer written out as
// a rule, not taken from the code.
func TestExhaustiveCanAccess(t *testing.T) {
	for _, scope := range []string{scopeDevice, scopeMCP} {
		for _, family := range []bool{false, true} {
			for own := int64(0); own <= 3; own++ {
				dev := Device{Scope: scope, Family: family, PersonNum: own}
				everyone := true
				for target := int64(1); target <= 3; target++ {
					var want bool
					switch {
					case scope == scopeMCP: // an AI token: its person, or everyone when it has none; "family" means nothing
						want = own == 0 || own == target
					case family: // a phone that manages the family
						want = true
					default: // any other phone: its own person, and nobody when it has none
						want = own != 0 && own == target
					}
					if got := canAccess(dev, target); got != want {
						t.Errorf("canAccess(%+v, %d) = %v, want %v", dev, target, got, want)
					}
					everyone = everyone && canAccess(dev, target)
				}
				if seesEveryone(dev) != everyone {
					t.Errorf("seesEveryone(%+v) = %v, but canAccess says %v", dev, seesEveryone(dev), everyone)
				}
			}
		}
	}
}

// ---------------------------------------------------------------- query_sql policy (I3, fix 29)

// Bounds: every authorizer action code 0..40 (SQLite defines 0..33) x 138 first arguments
// (46 table, view and pragma names in three spellings) x 26 second arguments x 4 database
// names x 2 kinds of caller (sees everyone; one person, with 4 "inside which view"
// values): 41 x 138 x 26 x 4 x 5 = 2,942,160 calls.
//
// Specification, written out here and not taken from the code: only reading and
// computing is ever allowed (select, recursive select, read, function, pragma). What may
// be read is a fixed list: records, checkup, reports, sync_log, the views daily and v_*,
// sqlite_master (definitions, no data), json_each/json_tree and the pragma functions.
// Anything else is refused whatever it is called: the server's own tables, sqlite_dbpage,
// dbstat, sqlite_sequence and the like. Of the pragmas only those that describe a
// readable table or one of its indexes. Functions that touch files are refused. A caller
// for one person reads sync_log only through the view with its own rows.
func TestExhaustiveSQLPolicy(t *testing.T) {
	hidden := []string{"devices", "prefs", "people", "person_keys", "person_claims", "checkup_rebuild",
		"sqlite_dbpage", "dbstat", "sqlite_sequence", "sqlite_temp_master", "sqlite_stat1", "sqlite_stmt", "sqlite_dbdata", "sqlite_dbptr",
		"fsdir", "generate_series", "own_other", "", "x"}
	readable := []string{"records", "checkup", "reports", "daily", "v_steps", "v_workouts", "sqlite_master", "json_each", "json_tree",
		"pragma_table_info", "pragma_database_list"}
	pragmas := []string{"table_info", "table_xinfo", "table_list", "index_list", "index_info", "index_xinfo", "foreign_key_list",
		"database_list", "function_list", "compile_options", "journal_mode", "writable_schema", "query_only", "wal_checkpoint", "data_version"}
	spell := func(s string) []string { return []string{s, strings.ToUpper(s), strings.Title(s)} } //nolint:staticcheck
	var arg1 []string
	for _, s := range append(append(append([]string{"sync_log"}, hidden...), readable...), pragmas...) {
		arg1 = append(arg1, spell(s)...)
	}
	arg2 := []string{"", "ip", "IP", "Ip", "name", "token_hash", "load_extension", "READFILE", "writefile", "edit", "fts3_tokenizer", "sqlite_offset",
		"lower", "json_extract", "devices", "DEVICES", "Prefs", "people", "records", "Sync_Log", "v_sleep",
		"records_uuid", "sync_log_time", "devices_device_id", "sqlite_autoindex_devices_1", "sqlite_autoindex_reports_1"}
	in := func(list []string, s string) bool {
		for _, x := range list {
			if strings.EqualFold(s, x) {
				return true
			}
		}
		return false
	}
	// names that are no stored table: a query may call a CTE so
	madeUp := append([]string{"x", "own_other", "generate_series"}, pragmas...)
	describable := []string{"records", "checkup", "reports", "sync_log", "daily", "v_sleep", "v_steps", "v_workouts"}
	readableIndexes := []string{"records_uuid", "sync_log_time", "sqlite_autoindex_reports_1"}
	badFunc := map[string]bool{"load_extension": true, "readfile": true, "writefile": true, "edit": true, "fts3_tokenizer": true, "sqlite_offset": true}
	const own = "own_abc"
	type caller struct{ ownRows, view string }
	callers := []caller{{"", ""}, {own, ""}, {own, "sync_log"}, {own, own}, {own, "v_steps"}}
	calls := 0
	for _, c := range callers {
		policy := sqlPolicy
		if c.ownRows != "" {
			policy = sqlPolicyFor(c.ownRows, nil)
		}
		for _, dbName := range []string{"main", "", "temp", "other"} {
			for action := sqlite.AuthorizerActionCode(0); action <= 40; action++ {
				for _, a1 := range arg1 {
					for _, a2 := range arg2 {
						calls++
						got := policy(action, a1, a2, dbName, c.view)
						want := sqlite.AuthorizerDeny
						switch action {
						case sqlite.AuthSelect, sqlite.AuthRecursive:
							want = sqlite.AuthorizerOK
						case sqlite.AuthRead:
							switch {
							case dbName == "" && a2 == "" && !strings.EqualFold(a1, "sync_log") && !in(readable, a1):
								// "is there a row" of a name without a database: a CTE
								// of the query's own, unless a stored table has the name
								if in(madeUp, a1) {
									want = sqlite.AuthorizerOK
								}
							case dbName == "other":
							case dbName == "temp":
								// nothing temporary, but the caller's own view of sync_log
								if c.ownRows != "" && strings.EqualFold(a1, "sync_log") {
									want = sqlite.AuthorizerOK
								}
							case strings.EqualFold(a1, "sync_log"):
								if c.ownRows != "" && c.view != c.ownRows {
									break // one person's caller, not through its own rows
								}
								want = sqlite.AuthorizerOK
								if strings.EqualFold(a2, "ip") {
									want = sqlite.AuthorizerIgnore
								}
							case in(readable, a1):
								want = sqlite.AuthorizerOK
							}
						case sqlite.AuthFunction:
							if !badFunc[strings.ToLower(a2)] {
								want = sqlite.AuthorizerOK
							}
						case sqlite.AuthPragma:
							switch strings.ToLower(a1) {
							case "table_list":
								if a2 == "" || in(describable, a2) {
									want = sqlite.AuthorizerOK
								}
							case "table_info", "table_xinfo", "index_list", "foreign_key_list":
								if in(describable, a2) {
									want = sqlite.AuthorizerOK
								}
							case "index_info", "index_xinfo":
								if in(readableIndexes, a2) {
									want = sqlite.AuthorizerOK
								}
							}
						}
						if got != want {
							t.Fatalf("policy(own rows %q)(%d, %q, %q, db %q, view %q) = %d, want %d", c.ownRows, action, a1, a2, dbName, c.view, got, want)
						}
					}
				}
			}
		}
	}
	t.Logf("%d calls", calls)
}

// ---------------------------------------------------------------- "this computer" (I6, fixes 5, 15)

var (
	// peer address -> is it this computer's loopback
	peerCases = map[string]bool{
		"127.0.0.1:5000": true, "127.9.9.9:5000": true, "[::1]:5000": true, "[::ffff:127.0.0.1]:5000": true, "[::1%lo0]:5000": true,
		"192.168.1.5:5000": false, "10.0.0.1:5000": false, "100.64.0.1:5000": false, "8.8.8.8:5000": false, "[fe80::1%en0]:5000": false,
		"[::ffff:192.168.1.5]:5000": false, "[2001:db8::1]:5000": false, "0.0.0.0:5000": false, "garbage": false, "": false,
	}
	// Host header -> does it name this computer by an address or by localhost. An address
	// that is not loopback still counts (192.168.1.10): with a loopback peer and no proxy
	// header the server cannot tell a browser here from a forwarder that adds no header
	// (rootless Docker, ssh -L): I6, not testable.
	hostCases = map[string]bool{
		"127.0.0.1:8787": true, "127.0.0.1": true, "[::1]:8787": true, "[::1]": true, "::1": true, "localhost:8787": true, "LOCALHOST": true,
		"localhost.": true, "localhost.:8787": true, "app.localhost:8787": true, "192.168.1.10:8787": true, "100.100.1.1": true,
		"example.com": false, "example.com:8787": false, "evil.localhost.example.com": false, "localhost.evil.com": false, "": false,
		"127.0.0.1.nip.io": false, "2130706433": false, "0x7f.0.0.1": false, "notlocalhost": false, "localhost@evil.com": false,
		"my-mac.local:8787": false, "evil.com:127.0.0.1": false,
		// only what stands before the last colon is looked at. No browser sends a port
		// that is not a number, so a web page cannot use these two; listed so that a
		// change shows up here.
		"localhost:evil.com": true, "127.0.0.1:8787.evil.com": true,
	}
)

// Bounds: 15 peer addresses x all 64 subsets of the 6 proxy headers x 26 Host values =
// 24,960 requests. Specification: this computer if and only if the peer is a loopback
// address, no proxy header is there, and Host is an IP address or localhost (hostCases
// says which, by hand). Fix 5.
func TestExhaustiveThisComputer(t *testing.T) {
	n := 0
	for peer, loop := range peerCases {
		for set := 0; set < 1<<len(proxyHeaders); set++ {
			for hostName, hostOK := range hostCases {
				n++
				r := &http.Request{RemoteAddr: peer, Host: hostName, Header: http.Header{}}
				for i, hname := range proxyHeaders {
					if set>>i&1 == 1 {
						r.Header.Set(hname, "203.0.113.9")
					}
				}
				want := loop && set == 0 && hostOK
				if got := thisComputer(r); got != want {
					t.Fatalf("thisComputer(peer %q, host %q, headers %06b) = %v, want %v", peer, hostName, set, got, want)
				}
			}
		}
	}
	t.Logf("%d requests", n)
}

// Fix 15 at the HTTP level, same cases without the header subsets (one header or none):
// without a password set, only this computer gets dashboard data, and the shared token is
// shown to this computer only, with a password too. Bounds: 15 peers x 26 hosts x 7 header
// choices x 3 configurations (no password; password given; no password, dashboard not
// limited to the LAN). Over HTTP only (2 peers x 26 hosts + 13 peers x 2 hosts) of the
// pairs are sent: 78 x 7 x 3 = 1,638 pairs of requests.
func TestExhaustiveDashboardOnlyForThisComputer(t *testing.T) {
	type conf struct {
		name     string
		password string
		lan      bool
	}
	for _, c := range []conf{{"no password", "", true}, {"password", "pw", true}, {"no password, any address", "", false}} {
		h := newHarness(t, func(cfg *Config) { cfg.AdminPassword, cfg.DashboardLAN = c.password, c.lan })
		for peer, loop := range peerCases {
			if peer == "" || peer == "garbage" {
				continue // not something net/http produces
			}
			for hostName, hostOK := range hostCases {
				// every pair is covered by TestExhaustiveThisComputer; over HTTP, all
				// hosts for two peers and two hosts for all peers keep the time down
				if peer != "127.0.0.1:5000" && peer != "192.168.1.5:5000" && hostName != "127.0.0.1:8787" && hostName != "example.com" {
					continue
				}
				for hi := -1; hi < len(proxyHeaders); hi++ {
					opts := []reqOpt{from(peer), host(hostName)}
					if hi >= 0 {
						opts = append(opts, header(proxyHeaders[hi], "203.0.113.9"))
					}
					if c.password != "" {
						opts = append(opts, basicAuth(c.password))
					}
					isLocal := loop && hi < 0 && hostOK
					what := fmt.Sprintf("%s: peer %q host %q header %d", c.name, peer, hostName, hi)
					tok := h.call("GET", "/api/token", "", "", opts...)
					if (tok.code == 200) != isLocal || (!isLocal && strings.Contains(string(tok.raw), sharedTok)) {
						t.Fatalf("%s: GET /api/token = %d %s", what, tok.code, tok.raw)
					}
					ov := h.call("GET", "/api/overview", "", "", opts...)
					wantData := isLocal || (c.password != "" && (!c.lan || isLANAddr(clientIPOf(peer))))
					if (ov.code == 200) != wantData {
						t.Fatalf("%s: GET /api/overview = %d, want data %v", what, ov.code, wantData)
					}
				}
			}
		}
	}
}

func clientIPOf(remote string) string {
	return clientIP(&http.Request{RemoteAddr: remote})
}

// ---------------------------------------------------------------- local addresses (I30, fix 10)

// lanPrefixes is the specification of "the local network": private, loopback and
// link-local addresses, and Tailscale's.
var lanPrefixes = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "169.254.0.0/16", "100.64.0.0/10",
	"::1/128", "fc00::/7", "fe80::/10"}

func specLAN(a netip.Addr) bool {
	a = a.WithZone("").Unmap()
	for _, p := range lanPrefixes {
		if netip.MustParsePrefix(p).Contains(a) {
			return true
		}
	}
	return false
}

// Bounds: for each of the 9 prefixes its first and last address and the addresses just
// before and after, each also written with a zone (IPv6) and as an IPv4-mapped IPv6
// address (IPv4); then 2,000 random addresses of each family. Fix 10: the answer does not
// depend on the spelling.
func TestExhaustiveLANAddresses(t *testing.T) {
	check := func(a netip.Addr) {
		want := specLAN(a)
		spellings := []string{a.String()}
		if a.Is4() {
			spellings = append(spellings, netip.AddrFrom16(a.As16()).String(), "::ffff:"+a.String())
		} else {
			spellings = append(spellings, a.WithZone("en0").String(), a.WithZone("12").String())
		}
		for _, s := range spellings {
			if got := isLANAddr(s); got != want {
				t.Fatalf("isLANAddr(%q) = %v, want %v", s, got, want)
			}
		}
	}
	for _, ps := range lanPrefixes {
		p := netip.MustParsePrefix(ps)
		first := p.Masked().Addr()
		last := first
		// the last address of the prefix: set every host bit
		b := first.AsSlice()
		for i := p.Bits(); i < len(b)*8; i++ {
			b[i/8] |= 1 << (7 - i%8)
		}
		last, _ = netip.AddrFromSlice(b)
		for _, a := range []netip.Addr{first, last, first.Prev(), last.Next(), first.Next(), last.Prev()} {
			if a.IsValid() {
				check(a)
			}
		}
	}
	for _, s := range []string{"", "localhost", "192.168.1", "192.168.1.5:80", "[::1]", "fe80::1%", "1.2.3.4.5", " 10.0.0.1"} {
		if isLANAddr(s) {
			t.Errorf("isLANAddr(%q) is true for something that is not an address", s)
		}
	}
	rapid.Check(t, func(rt *rapid.T) {
		var a netip.Addr
		if rapid.Bool().Draw(rt, "v4") {
			a = netip.AddrFrom4([4]byte(rapid.SliceOfN(rapid.Byte(), 4, 4).Draw(rt, "addr")))
		} else {
			a = netip.AddrFrom16([16]byte(rapid.SliceOfN(rapid.Byte(), 16, 16).Draw(rt, "addr")))
			if a.Is4In6() {
				a = a.Unmap()
			}
		}
		check(a)
	})
}

// ---------------------------------------------------------------- names of files and folders (I17, I18, fixes 4, 8)

var nameAlphabet = []string{"a", "A", ".", "_", "-", "/", `\`, " ", ":", "é"}

// boundedNames is every string of up to n letters of nameAlphabet.
func boundedNames(n int) []string {
	out := []string{""}
	level := []string{""}
	for i := 0; i < n; i++ {
		var next []string
		for _, s := range level {
			for _, c := range nameAlphabet {
				next = append(next, s+c)
			}
		}
		out = append(out, next...)
		level = next
	}
	return out
}

func singleElement(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && name == filepath.Base(name)
}

// Bounds: every string of up to 5 characters over {a A . _ - / \ space : é}: 111,111 ids.
//
// chatFile: the file name is one path element ending in .json, never starting with a dot
// (except for the empty id, which no handler lets through), and no two ids of the set
// share a file. (Two ids outside these bounds do: C17a.)
// safeName: no separator, no reserved character, no dot or blank at either end, at most
// 80 characters, and cleaning twice changes nothing.
func TestExhaustiveNames(t *testing.T) {
	names := boundedNames(5)
	files := map[string]string{}
	folded := 0
	lower := map[string]bool{}
	for _, id := range names {
		f := chatFile(id)
		if !singleElement(f) || !strings.HasSuffix(f, ".json") || (strings.HasPrefix(f, ".") && id != "") {
			t.Fatalf("chatFile(%q) = %q", id, f)
		}
		if other, taken := files[f]; taken {
			t.Fatalf("chatFile(%q) == chatFile(%q) == %q", id, other, f)
		}
		files[f] = id
		if lower[strings.ToLower(f)] {
			folded++
		}
		lower[strings.ToLower(f)] = true

		s := safeName(id)
		if s != "" && (!singleElement(s) || strings.ContainsAny(s, `:*?"<>|`) || strings.Trim(s, ". ") != s) {
			t.Fatalf("safeName(%q) = %q", id, s)
		}
		if safeName(s) != s {
			t.Fatalf("safeName is not stable: %q -> %q -> %q", id, s, safeName(s))
		}
	}
	t.Logf("%d names; %d chat files differ from another only by upper/lower case (one file on macOS and Windows, see C17a)", len(names), folded)
}

// The same two functions on long and arbitrary text (rapid): the bounds above stop at 5
// characters, and safeName cuts at 80.
func TestPropNamesStayInsideTheirFolder(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		id := rapid.OneOf(rapid.String(), rapid.StringOfN(rapid.SampledFrom([]rune("aA._-/\\ :é\x00")), 0, 200, -1)).Draw(rt, "id")
		f := chatFile(id)
		if !singleElement(f) || !strings.HasSuffix(f, ".json") || len(f) > 120 || (strings.HasPrefix(f, ".") && id != "") {
			rt.Fatalf("chatFile(%q) = %q", id, f)
		}
		s := safeName(id)
		if s != "" && (!singleElement(s) || strings.ContainsAny(s, `:*?"<>|`) || len([]rune(s)) > 80) {
			rt.Fatalf("safeName(%q) = %q", id, s)
		}
		for _, r := range s {
			if r < 32 {
				rt.Fatalf("safeName(%q) keeps a control character: %q", id, s)
			}
		}
	})
}

// Fix 8, I18. Bounds: every name of up to 3 characters of the alphabet (1,111 names), each
// sent as a file of one report, plus the names an attacker would try.
// Property: whatever the names, every file written is directly in that report's folder, is
// not hidden, and report.json is the report; the names the server answers with are the
// names on disk.
func TestExhaustiveReportFileNames(t *testing.T) {
	h := newHarness(t)
	names := append(boundedNames(3), "../../health.db", `..\..\health.db`, "/etc/passwd", "report.json", "x/report.json", ".hidden", "..", ".",
		"a/../../b", "reports/../../token", ".tmp-1", "C:\\x", "a.pdf")
	files := []map[string]string{}
	for i, n := range names {
		files = append(files, map[string]string{"name": n, "data": base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("file %d", i)))})
	}
	body := mustJSON(map[string]any{"folder": "F", "report": map[string]any{"id": "R", "date": "2026-01-01", "items": []any{map[string]any{"name": "x", "value": "1"}}}, "files": files})
	r := h.call("POST", "/report", sharedTok, body)
	if r.code != 200 {
		t.Fatalf("report: %d %s", r.code, r.raw)
	}
	folder := filepath.Join(h.dir, "reports", "F")
	answered := map[string]bool{}
	for _, f := range r.obj["files"].([]any) {
		answered[f.(map[string]any)["name"].(string)] = true
	}
	onDisk := 0
	err := filepath.WalkDir(h.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(h.dir, path)
		if filepath.Dir(path) == h.dir && (strings.HasPrefix(rel, "health.db") || rel == "pair-code.json") {
			return nil
		}
		if filepath.Dir(path) != folder {
			t.Errorf("a file outside the report's folder: %s", rel)
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			t.Errorf("a hidden file was kept: %q", name)
		}
		if name != "report.json" {
			onDisk++
			if !answered[name] {
				t.Errorf("%q is on disk but not in the answer", name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if onDisk == 0 || onDisk > len(answered) {
		t.Fatalf("%d files on disk, %d in the answer", onDisk, len(answered))
	}
	b, _ := os.ReadFile(filepath.Join(folder, "report.json"))
	if !strings.Contains(string(b), `"id": "R"`) {
		t.Fatalf("report.json is not the report: %.80s", b)
	}

	// Reading back. Bounds: the same names of up to 3 characters, percent-encoded, and the
	// attack names, on each of the three routes that serve a file of a report. Property:
	// the answer is 404, or exactly the bytes of the file of that name in the folder.
	if err := os.WriteFile(filepath.Join(h.dir, "reports", "outside.txt"), []byte("CANARY-OUTSIDE"), 0o600); err != nil {
		t.Fatal(err)
	}
	served := 0
	for _, n := range names {
		enc := url.PathEscape(n)
		if n == "" || n == "." || n == ".." {
			continue // the router itself cleans these paths
		}
		for _, route := range []string{"/backup/reports/R/files/", "/api/reports/R/files/"} {
			var got reply
			if strings.HasPrefix(route, "/api") {
				got = h.call("GET", route+enc, "", "", local())
			} else {
				got = h.call("GET", route+enc, sharedTok, "")
			}
			want, rerr := os.ReadFile(filepath.Join(folder, n))
			inside := rerr == nil && singleElement(n) && n != "report.json" && !strings.HasPrefix(n, ".")
			switch {
			case got.code == 200 && inside && string(got.raw) == string(want):
				served++
			case got.code == 200:
				t.Fatalf("GET %s%s served %q", route, enc, got.raw)
			case inside:
				t.Fatalf("GET %s%s = %d: the file is there but was not served", route, enc, got.code)
			case got.code >= 500 || strings.Contains(string(got.raw), "CANARY"):
				// a name with an encoded separator does not match the route at all and
				// gets what any unknown path gets (404, or 403 from the dashboard)
				t.Fatalf("GET %s%s = %d %s", route, enc, got.code, got.raw)
			}
		}
		txt, isErr, _ := h.mcpTool(sharedTok, "get_report_file", map[string]any{"report_id": "R", "name": n})
		if strings.Contains(txt, "CANARY") || (!isErr && !singleElement(n)) {
			t.Fatalf("MCP get_report_file %q: %s", n, txt)
		}
	}
	if served == 0 {
		t.Fatal("no file was served at all")
	}
}

// Fix 4, I39. Bounds: folder paths made of every name of up to 3 characters as the last
// element, under a POSIX and a Windows style prefix that does not exist here.
// Property: a report whose stored folder is gone is found in reports/<last element> next
// to the database when that exists, and what is returned is never anywhere else.
func TestExhaustiveMovedReportFolder(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "reports"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range boundedNames(3) {
		for _, prefix := range []string{"/gone/data/reports/", `C:\Users\zen\HealthSync\reports\`, ""} {
			stored := prefix + name
			got := localReportFolder(dataDir, stored)
			last := stored[strings.LastIndexAny(stored, `/\`)+1:]
			moved := filepath.Join(dataDir, "reports", last)
			if got != stored && (got != moved || !singleElement(last)) {
				t.Fatalf("localReportFolder(%q) = %q", stored, got)
			}
			if !singleElement(last) || strings.ContainsAny(last, ":") {
				continue
			}
			if _, err := os.Stat(stored); err == nil {
				continue // the stored path happens to exist (a relative name): it wins
			}
			if err := os.Mkdir(moved, 0o700); err != nil {
				continue // a name this file system does not take
			}
			if got := localReportFolder(dataDir, stored); got != moved {
				t.Fatalf("localReportFolder(%q) = %q with %q there", stored, got, moved)
			}
			os.Remove(moved)
		}
	}
}

// ---------------------------------------------------------------- wrong dashboard passwords (I10, fix 26)

// Bounds: 0..12 wrong passwords x the age of the first one {now, just inside the 15
// minutes, just outside}. The limiter has no clock to replace, so the test writes the
// time of the first failure into its table (a clock hook in failures would make this a
// test through the API). Specification: blocked if and only if 10 or more failures are
// younger than 15 minutes; after that time counting starts again.
func TestExhaustivePasswordLimiter(t *testing.T) {
	for n := 0; n <= 12; n++ {
		for _, age := range []time.Duration{0, failWindow - 2*time.Second, failWindow + 2*time.Second} {
			var f failures
			for i := 0; i < n; i++ {
				f.add("ip")
			}
			if n > 0 {
				c := f.m["ip"]
				c.since = time.Now().Add(-age)
				f.m["ip"] = c
			}
			wait := f.blocked("ip")
			want := n >= maxPasswordFails && age < failWindow
			if (wait > 0) != want || wait > failWindow {
				t.Fatalf("%d failures, first %s ago: blocked for %s, want blocked = %v", n, age, wait, want)
			}
			if f.blocked("another address") != 0 {
				t.Fatal("an address that never failed is blocked")
			}
			f.add("ip")
			if got := f.m["ip"].n; age > failWindow && got != 1 {
				t.Fatalf("after the window the count starts again, got %d", got)
			}
		}
	}
	// asking without a password is not an attempt (a browser does it first)
	h := newHarness(t, func(c *Config) { c.AdminPassword = "right" })
	for i := 0; i < 3*maxPasswordFails; i++ {
		if r := h.call("GET", "/api/devices", "", "", from("192.168.1.77:1")); r.code != 401 {
			t.Fatalf("no password: %d", r.code)
		}
	}
	if r := h.call("GET", "/api/devices", "", "", from("192.168.1.77:1"), basicAuth("right")); r.code != 200 {
		t.Fatalf("the right password after asking without one %d times: %d", 3*maxPasswordFails, r.code)
	}
}
