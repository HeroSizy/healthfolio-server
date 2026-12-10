package server

// Properties for reports, names, settings, files on disk and the dashboard's headers.
// See docs/INVARIANTS.md for which historical fix each one guards.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"unicode"

	"pgregory.net/rapid"
)

// ---------------------------------------------------------------- reports (I9, I24, fixes 3, 4, 18, 22)

// The model: report id -> its latest items and its files. The generators stay clear of
// C9a (a report sent again always carries the same files), C9b/C9c (every report has an
// id and a folder name of its own) and C9d (at least one item).
//
// Property: after any sequence of sends and re-sends, and again after the server was
// stopped and started on the same folder (the start runs every migration again), the
// database, the folders and /backup/reports are exactly the model.
func TestPropReportsMatchModel(t *testing.T) {
	base := t.TempDir()
	type rep struct {
		items []string
		files []string
	}
	checkN(t, 12, func(rt *rapid.T) {
		dir, err := os.MkdirTemp(base, "it")
		if err != nil {
			rt.Fatal(err)
		}
		h, closeIt, err := openHarness(dir, nil)
		if err != nil {
			rt.Fatal(err)
		}
		defer func() { closeIt() }()
		model := map[string]*rep{}
		n := rapid.IntRange(1, 8).Draw(rt, "sends")
		for i := 0; i < n; i++ {
			k := rapid.IntRange(0, 3).Draw(rt, "report")
			id := fmt.Sprintf("REP-%d", k)
			// two items may have the same name: both are kept
			items := rapid.SliceOfN(rapid.SampledFrom([]string{"ALT", "AST", "HDL", "LDL"}), 1, 4).Draw(rt, "items")
			its := []any{}
			for j, name := range items {
				its = append(its, map[string]any{"name": name, "value": fmt.Sprint(i*10 + j)})
			}
			files := []map[string]string{}
			names := []string{}
			for f := 0; f <= k%2; f++ {
				names = append(names, fmt.Sprintf("scan-%d-%d.pdf", k, f))
				files = append(files, map[string]string{"name": names[f], "data": "QUJD"})
			}
			body := mustJSON(map[string]any{"folder": fmt.Sprintf("2026-0%d Checkup", k+1),
				"report": map[string]any{"id": id, "date": "2026-01-01", "items": its}, "files": files})
			if r := h.call("POST", "/report", sharedTok, body); r.code != 200 {
				rt.Fatalf("report: %d %s", r.code, r.raw)
			}
			want := []string{}
			for j, name := range items {
				want = append(want, fmt.Sprintf("%s=%d", name, i*10+j))
			}
			model[id] = &rep{items: want, files: names}
		}
		check := func(when string) {
			rows, err := h.s.db.sql.Query(`SELECT report_id, name || '=' || value FROM checkup ORDER BY rowid`)
			if err != nil {
				rt.Fatal(err)
			}
			got := map[string][]string{}
			for rows.Next() {
				var id, item string
				rows.Scan(&id, &item)
				got[id] = append(got[id], item)
			}
			rows.Close()
			if len(got) != len(model) {
				rt.Fatalf("%s: %d reports have items, the model has %d", when, len(got), len(model))
			}
			var listed struct {
				Reports []struct {
					ID    string `json:"id"`
					Files []struct {
						Name string `json:"name"`
					} `json:"files"`
				} `json:"reports"`
			}
			r := h.call("GET", "/backup/reports", sharedTok, "")
			if r.code != 200 || json.Unmarshal(r.raw, &listed) != nil || len(listed.Reports) != len(model) {
				rt.Fatalf("%s: /backup/reports %d %s, the model has %d reports", when, r.code, r.raw, len(model))
			}
			folders := map[string]bool{}
			for _, lr := range listed.Reports {
				m := model[lr.ID]
				if m == nil {
					rt.Fatalf("%s: unknown report %q", when, lr.ID)
				}
				if strings.Join(got[lr.ID], ",") != strings.Join(m.items, ",") {
					rt.Fatalf("%s: report %s has items %v, the model %v", when, lr.ID, got[lr.ID], m.items)
				}
				names := []string{}
				for _, f := range lr.Files {
					names = append(names, f.Name)
				}
				sort.Strings(names)
				if strings.Join(names, ",") != strings.Join(m.files, ",") {
					rt.Fatalf("%s: report %s has files %v, the model %v", when, lr.ID, names, m.files)
				}
				folder := reportFolderOf(h.s.db, lr.ID)
				if folders[folder] || filepath.Dir(folder) != filepath.Join(dir, "reports") {
					rt.Fatalf("%s: report %s is in %q (shared: %v)", when, lr.ID, folder, folders[folder])
				}
				folders[folder] = true
				one := h.call("GET", "/backup/reports/"+lr.ID, sharedTok, "")
				if one.code != 200 || !strings.Contains(string(one.raw), `"`+lr.ID+`"`) {
					rt.Fatalf("%s: GET /backup/reports/%s: %d %.200s", when, lr.ID, one.code, one.raw)
				}
			}
			// nothing else in the reports folder, and no half-written file anywhere
			entries, _ := os.ReadDir(filepath.Join(dir, "reports"))
			if len(entries) != len(model) {
				rt.Fatalf("%s: %d folders for %d reports", when, len(entries), len(model))
			}
			noTempFiles(rt, dir)
		}
		check("before the restart")
		closeIt()
		h, closeIt, err = openHarness(dir, nil)
		if err != nil {
			rt.Fatal(err)
		}
		check("after the restart")
	})
}

func noTempFiles(rt *rapid.T, dir string) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), ".tmp-") {
			rt.Fatalf("a temporary file was left: %s", path)
		}
		return nil
	})
}

// Fix 18: a report the database could not take is not answered with "ok".
func TestReportThatCannotBeStoredIsAnError(t *testing.T) {
	h := newHarness(t)
	if _, err := h.s.db.sql.Exec(`DROP TABLE checkup`); err != nil {
		t.Fatal(err)
	}
	r := h.call("POST", "/report", sharedTok, reportBody("R", "F", "x", "a.pdf", "A"))
	if r.code < 500 || r.obj["ok"] == true {
		t.Fatalf("the items were not stored, the answer is %d %s", r.code, r.raw)
	}
}

// ---------------------------------------------------------------- names shown to the owner (I31, fix 31)

// For every string: cleaning twice changes nothing; the result has no control character,
// no line break, no format character of any kind (direction, zero-width, tags, …) and no
// letter that draws nothing, single spaces only and none at the ends; a zero-width joiner
// is left only between two emoji; and visible text is kept as it is.
func TestPropCleanName(t *testing.T) {
	special := []rune{'\n', '\r', '\t', 0, 0x1b, 0x7f, 0x85, 0x9f, 0x200b, 0x200d, 0x200e, 0x200f, 0x202a, 0x202e, 0x2066, 0x2069, 0xfeff, ' ', 0xa0, 0x3000,
		0x061c, 0xad, 0x2060, 0x2064, 0x206a, 0x180e, 0x034f, 0x115f, 0x1160, 0x3164, 0xffa0, 0x2800, 0xfff9, 0xe0001, 0xe0041, 0xfe0f, 0x2028, 0x2029}
	blank := map[rune]bool{0x034f: true, 0x115f: true, 0x1160: true, 0x17b4: true, 0x17b5: true, 0x3164: true, 0xffa0: true, 0x2800: true}
	emoji := []rune("👍👩🏽⚕❤🏳🌈👧")
	isEmoji := func(r rune) bool { return r == 0xfe0f || strings.ContainsRune(string(emoji), r) }
	gen := rapid.OneOf(rapid.String(), rapid.StringOfN(rapid.OneOf(rapid.SampledFrom(special), rapid.SampledFrom(emoji), rapid.RuneFrom([]rune("aZ9é漢 "))), 0, 40, -1))
	rapid.Check(t, func(rt *rapid.T) {
		s := gen.Draw(rt, "name")
		c := cleanName(s)
		if cleanName(c) != c {
			rt.Fatalf("cleanName is not stable: %q -> %q -> %q", s, c, cleanName(c))
		}
		if strings.TrimSpace(c) != c || strings.Contains(c, "  ") {
			rt.Fatalf("cleanName(%q) = %q has outer or double spaces", s, c)
		}
		rs := []rune(c)
		for i, r := range rs {
			if r == 0x200d {
				// only where it joins two emoji; the generated ones are enough to see a wrong keep
				if i == 0 || i == len(rs)-1 || unicode.IsLetter(rs[i-1]) || unicode.IsLetter(rs[i+1]) || rs[i-1] == ' ' || rs[i+1] == ' ' || rs[i-1] == 0x200d || rs[i+1] == 0x200d {
					rt.Fatalf("cleanName(%q) = %q keeps a joiner that joins nothing", s, c)
				}
				continue
			}
			if unicode.IsControl(r) || (unicode.IsSpace(r) && r != ' ') || unicode.Is(unicode.Cf, r) || blank[r] {
				rt.Fatalf("cleanName(%q) = %q keeps U+%04X", s, c, r)
			}
		}
		// what is visible stays, in order: letters, digits and emoji
		visible := func(x string) string {
			return strings.Map(func(r rune) rune {
				if (unicode.IsLetter(r) || unicode.IsDigit(r) || isEmoji(r)) && !blank[r] {
					return r
				}
				return -1
			}, x)
		}
		if visible(strings.ToValidUTF8(s, "�")) != visible(c) {
			rt.Fatalf("cleanName(%q) = %q changed the letters", s, c)
		}
	})
}

// The same through pairing: whatever name a phone sends, the name stored and shown in the
// dashboard is the cleaned one.
func TestPropPairedNamesAreClean(t *testing.T) {
	h := newHarness(t)
	i := 0
	checkN(t, 30, func(rt *rapid.T) {
		i++
		name := rapid.StringOfN(rapid.OneOf(rapid.SampledFrom([]rune{'\n', 0x202e, 0x200b, 0x1b, ' '}), rapid.RuneFrom([]rune("abc"))), 1, 20, -1).Draw(rt, "name")
		id := fmt.Sprintf("DEV-%d", i)
		r := h.pairWith(name, id, "", "")
		if r.code != 200 {
			if cleanName(name) == "" {
				return // a name with nothing visible may be refused
			}
			rt.Fatalf("pair %q: %d %s", name, r.code, r.raw)
		}
		d, ok := h.s.db.DeviceByDeviceID(id)
		if !ok || d.Name != cleanName(d.Name) || (cleanName(name) != "" && d.Name != cleanName(name)) {
			rt.Fatalf("phone named %q is stored as %q", name, d.Name)
		}
	})
}

// ---------------------------------------------------------------- settings without secrets (I16)

// For JSON of any shape and depth: after dropSecrets no key that looks like a secret is
// left, whatever kind of value it had (text, number, list, object, null); every dropped
// path is reported, and nothing else changed. The one thing kept under such a name is a
// count of tokens: a number or true/false under a name with "tokens" and no other secret word.
func TestPropDropSecrets(t *testing.T) {
	keys := []string{"api_key", "apiKey", "API-KEY", "password", "Token", "authorization", "client_secret", "name", "model", "theme", "keyboard", "tokens_used", "maxTokens", "secret_tokens"}
	secret := func(key string, x any) bool {
		low := strings.ToLower(key)
		if !secretKey.MatchString(key) {
			return false
		}
		switch x.(type) {
		case float64, bool:
			if strings.Contains(low, "tokens") && !strings.Contains(low, "secret") && !strings.Contains(low, "key") && !strings.Contains(low, "password") {
				return false
			}
		}
		return true
	}
	var value *rapid.Generator[any]
	value = rapid.Deferred(func() *rapid.Generator[any] {
		return rapid.OneOf(
			rapid.Map(rapid.StringN(0, 6, -1), func(s string) any { return s }),
			rapid.Just[any](nil), rapid.Just[any](1.5), rapid.Just[any](true),
			rapid.Map(rapid.MapOfN(rapid.SampledFrom(keys), value, 0, 4), func(m map[string]any) any { return m }),
			rapid.Map(rapid.SliceOfN(value, 0, 3), func(s []any) any { return s }),
		)
	})
	// walk visits every key; visit says whether to look inside its value
	var walk func(v any, path string, visit func(path, key string, x any) bool)
	walk = func(v any, path string, visit func(path, key string, x any) bool) {
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				p := k
				if path != "" {
					p = path + "." + k
				}
				if visit(p, k, x) {
					walk(x, p, visit)
				}
			}
		case []any:
			for i, x := range t {
				walk(x, fmt.Sprintf("%s[%d]", path, i), visit)
			}
		}
	}
	rapid.Check(t, func(rt *rapid.T) {
		v := rapid.MapOfN(rapid.SampledFrom(keys), value, 0, 5).Draw(rt, "settings")
		var before any
		_ = json.Unmarshal([]byte(mustJSON(v)), &before)
		want := []string{}
		// the same document without its secrets, built here and not by dropSecrets
		var strip func(v any) any
		strip = func(v any) any {
			switch t := v.(type) {
			case map[string]any:
				out := map[string]any{}
				for k, x := range t {
					if !secret(k, x) {
						out[k] = strip(x)
					}
				}
				return out
			case []any:
				out := make([]any, len(t))
				for i, x := range t {
					out[i] = strip(x)
				}
				return out
			}
			return v
		}
		walk(before, "", func(path, key string, x any) bool {
			if secret(key, x) {
				want = append(want, path)
				return false
			}
			return true
		})
		sort.Strings(want)
		var doc any
		_ = json.Unmarshal([]byte(mustJSON(v)), &doc)
		dropped := dropSecrets(doc, "")
		if strings.Join(dropped, "\n") != strings.Join(want, "\n") {
			rt.Fatalf("dropped %v, want %v", dropped, want)
		}
		walk(doc, "", func(path, key string, x any) bool {
			if secret(key, x) {
				rt.Fatalf("%s is still there", path)
			}
			return true
		})
		if got, wantDoc := mustJSON(doc), mustJSON(strip(before)); got != wantDoc {
			rt.Fatalf("something else changed:\n got %s\nwant %s", got, wantDoc)
		}
		if again := dropSecrets(doc, ""); len(again) != 0 {
			rt.Fatalf("a second pass dropped more: %v", again)
		}
	})
}

// ---------------------------------------------------------------- files written whole (fix 9, fix 25)

// Many writers of one file at once: the file is always one of the contents written, whole,
// with owner-only permissions, and no temporary file stays.
func TestPropWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "settings.json")
	contents := []string{}
	for i := 0; i < 8; i++ {
		contents = append(contents, strings.Repeat(fmt.Sprintf("%d", i), 1000*(i+1)))
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	bad := make(chan string, 1)
	wg.Add(1)
	go func() { // a reader, all the time
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			b, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			ok := false
			for _, c := range contents {
				ok = ok || string(b) == c
			}
			if !ok {
				select {
				case bad <- fmt.Sprintf("read %d bytes that no writer wrote", len(b)):
				default:
				}
			}
		}
	}()
	var writers sync.WaitGroup
	for _, c := range contents {
		writers.Add(1)
		go func(c string) {
			defer writers.Done()
			for i := 0; i < 20; i++ {
				if err := writeFileAtomic(path, []byte(c)); err != nil {
					select {
					case bad <- err.Error():
					default:
					}
				}
			}
		}(c)
	}
	writers.Wait()
	close(stop)
	wg.Wait()
	select {
	case msg := <-bad:
		t.Fatal(msg)
	default:
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("%d files left, want only settings.json", len(entries))
	}
	if fi, err := os.Stat(path); runtime.GOOS != "windows" && (err != nil || fi.Mode().Perm() != 0o600) {
		t.Fatalf("permissions %v (%v), want 0600", fi.Mode().Perm(), err)
	}
}

// Fix 25: after real use, nothing in the data folder can be read by other users of the
// computer. (Unix only.)
func TestDataFolderIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are a Unix thing")
	}
	h := newHarness(t)
	kid := h.pairWith("Kid iPhone", "DEV-KID", "kid-key", "Kid")
	h.pairWith("Owner", "DEV-O", "owner-key", "Zen")
	for _, tok := range []string{sharedTok, kid.str("token")} {
		h.call("POST", "/ingest", tok, "T|S|S|1||H\n")
		h.call("POST", "/report", tok, reportBody("R", "F", "x", "a.pdf", "A"))
		h.call("POST", "/backup/chats", tok, `{"id":"c","title":"t"}`)
		h.call("POST", "/backup/settings", tok, `{"a":1}`)
	}
	h.call("POST", "/api/pair", "", "", local())
	// A folder the user chose is left as it is (it may be shared on purpose), so the
	// folder's own mode protects nothing here: each file must be private by itself or
	// through a folder below the data folder. SQLite makes its files with the umask's
	// mode, so the owner's health.db* in the data folder itself are the exception until
	// tightenPermissions (run at start for the default folder) has seen them.
	if err := os.Chmod(h.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	walk := func(skipRootDB bool) int {
		seen := 0
		err := filepath.WalkDir(h.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || path == h.dir {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return nil // a WAL file that went away
			}
			seen++
			rel, _ := filepath.Rel(h.dir, path)
			if fi.Mode().Perm()&0o077 == 0 {
				if d.IsDir() {
					return filepath.SkipDir // nobody else gets below this folder
				}
				return nil
			}
			if skipRootDB && strings.HasPrefix(rel, "health.db") {
				return nil
			}
			t.Errorf("%s can be read by other users: %v", rel, fi.Mode().Perm())
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return seen
	}
	if seen := walk(true); seen < 5 {
		t.Fatalf("walked only %d entries", seen)
	}
	tightenPermissions(h.dir)
	walk(false)
	if fi, _ := os.Stat(h.dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("the data folder is %v after tightenPermissions", fi.Mode().Perm())
	}
}

// Fix 23: a database opened and closed at once, many times and at the same time as it is
// used, neither fails nor hangs (the test's own timeout is the judge of "hangs").
func TestOpenCloseRightAway(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 15; i++ {
		db, err := OpenDB(filepath.Join(dir, "health.db"))
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		if i%2 == 0 {
			go func() { db.Stats(); close(done) }()
		} else {
			close(done)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("close %d: %v", i, err)
		}
		<-done // a reader still at work would leave files behind while the folder is removed
	}
}

// ---------------------------------------------------------------- the dashboard's headers (fix 32)

// Every page and file of the dashboard, asked for with GET and with HEAD, from this
// computer: the same status and headers, and the security headers on every HTML answer.
// (Without the built web app, as in `go test`, the pages are the fallback page.)
func TestDashboardHeaders(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/", "/index.html", "/devices", "/reports", "/no/such/page", "/assets/none.js", "/favicon.ico"} {
		get := h.call("GET", path, "", "", local(), header("Accept", "text/html"))
		head := h.call("HEAD", path, "", "", local(), header("Accept", "text/html"))
		if get.code != head.code {
			t.Errorf("%s: GET %d, HEAD %d", path, get.code, head.code)
		}
		// (net/http itself leaves the body out of a HEAD answer; the recorder used here does not)
		for _, k := range []string{"Content-Type", "Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy", "Cache-Control"} {
			if get.hdr.Get(k) != head.hdr.Get(k) {
				t.Errorf("%s: %s is %q for GET and %q for HEAD", path, k, get.hdr.Get(k), head.hdr.Get(k))
			}
		}
		if strings.HasPrefix(get.hdr.Get("Content-Type"), "text/html") {
			if get.hdr.Get("Content-Security-Policy") != dashboardCSP || get.hdr.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%s: an HTML answer (%d) without the security headers: %v", path, get.code, get.hdr)
			}
		}
	}
	// what a browser on another computer gets is never a page with data
	far := h.call("GET", "/", "", "", header("Accept", "text/html"))
	if far.code == 200 {
		t.Errorf("GET / from another computer without a password: %d", far.code)
	}
}

// ---------------------------------------------------------------- the config an AI client pastes (fix 24)

// For any server name, address and token: every snippet that claims to be JSON is JSON,
// and the token appears in the snippets as it was given (a quote or backslash in it must
// not break out of a string).
func TestPropMCPConnect(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		name := rapid.OneOf(rapid.String(), rapid.SampledFrom([]string{"", "Zen's Mac", `a"b`, `a\b`, "名字", "a b/c"})).Draw(rt, "name")
		token := rapid.StringMatching(`[A-Za-z0-9_\-]{8,40}`).Draw(rt, "token")
		url := rapid.SampledFrom([]string{"http://192.168.1.2:8787/mcp", "https://mac.tail1234.ts.net/mcp", "http://[fe80::1]:8787/mcp"}).Draw(rt, "url")
		c := mcpConnect(name, url, token)
		b, err := json.Marshal(c)
		if err != nil {
			rt.Fatal(err)
		}
		var fields map[string]any
		if json.Unmarshal(b, &fields) != nil {
			rt.Fatalf("not an object: %s", b)
		}
		found := false
		for k, v := range fields {
			s, ok := v.(string)
			if !ok || s == name {
				continue
			}
			found = found || strings.Contains(s, token)
			trim := strings.TrimSpace(s)
			if strings.HasPrefix(trim, "{") {
				var x any
				if err := json.Unmarshal([]byte(trim), &x); err != nil {
					rt.Fatalf("%s is not JSON for name %q: %v\n%s", k, name, err, s)
				}
				if !strings.Contains(mustJSON(x), token) || !strings.Contains(mustJSON(x), url) {
					rt.Fatalf("%s has no token or address: %s", k, s)
				}
			}
		}
		if !found {
			rt.Fatalf("the token is in no snippet: %s", b)
		}
	})
}

// ---------------------------------------------------------------- answers a client can rely on (fixes 12, 21, 22)

// Fix 12: every refusal of a pairing call says why, with a reason from a fixed set.
func TestPairingRefusalsHaveAReason(t *testing.T) {
	// the reasons the pairing calls give at this commit; a new one is added here on purpose
	// (the app has a text for each)
	reasons := map[string]bool{"bad_request": true, "wrong_code": true, "needs_code": true, "unknown_request": true, "rate_limited": true,
		"denied": true, "expired": true}
	h := newHarness(t)
	h.call("POST", "/api/pair", "", "", local())
	calls := []struct{ method, path, body string }{
		{"POST", "/pair", `{"code":"000000","device":"x"}`}, {"POST", "/pair", `{"device":"x"}`}, {"POST", "/pair", `not json`}, {"POST", "/pair", `{"code":"","device":""}`},
		{"POST", "/pair/requests", `not json`}, {"POST", "/pair/requests", `{"device":"x"}`},
		{"GET", "/pair/requests/nope", ""}, {"DELETE", "/pair/requests/nope", ""},
	}
	seen := map[string]bool{}
	for round := 0; round < 3; round++ { // the same again: wrong codes run into the limit
		for _, c := range calls {
			r := h.call(c.method, c.path, "", c.body)
			if r.code/100 == 2 {
				continue
			}
			reason := r.str("reason")
			seen[reason] = true
			if reason == "" || r.str("error") == "" {
				t.Errorf("%s %s %s = %d %s: no reason or no message", c.method, c.path, c.body, r.code, r.raw)
			}
		}
	}
	for r := range seen {
		if r != "" && !reasons[r] {
			t.Errorf("reason %q is not one of the fixed set %v", r, reasons)
		}
	}
	if len(seen) < 2 {
		t.Fatalf("only %v was seen", seen)
	}
}

// Fix 21: a list in a JSON answer is [] when it is empty, never null. Checked on a new
// server and after one sync, for every list the phone and the dashboard read.
// (History rows that are not syncs do have "types": null: C28.)
func TestListsAreNeverNull(t *testing.T) {
	h := newHarness(t)
	lists := map[string]bool{"types": true, "dropped": true, "reports": true, "files": true, "items": true, "devices": true, "people": true,
		"pending": true, "chats": true, "logs": true, "days": true, "activity": true, "daily": true, "records": true, "entries": true}
	var walk func(where string, v any)
	walk = func(where string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				if k == "types" && where == "GET /api/logs" {
					continue // C28
				}
				if y == nil && lists[k] {
					t.Errorf("%s: %q is null", where, k)
				}
				walk(where, y)
			}
		case []any:
			for _, y := range x {
				walk(where, y)
			}
		}
	}
	for round := 0; round < 2; round++ {
		for _, path := range []string{"/stats", "/people", "/backup/chats", "/backup/reports", "/auth"} {
			r := h.call("GET", path, sharedTok, "")
			if r.code == 200 {
				walk("GET "+path, r.obj)
			}
		}
		for _, path := range []string{"/api/overview", "/api/logs", "/api/devices", "/api/pair", "/api/reports", "/api/people", "/api/daily"} {
			r := h.call("GET", path, "", "", local())
			if r.code != 200 {
				t.Errorf("GET %s = %d", path, r.code)
			}
			var v any
			_ = json.Unmarshal(r.raw, &v)
			if v == nil && strings.TrimSpace(string(r.raw)) == "null" {
				t.Errorf("GET %s answers null", path)
			}
			walk("GET "+path, v)
		}
		r := h.call("POST", "/backup/settings", sharedTok, `{"theme":"dark"}`)
		walk("POST /backup/settings", r.obj)
		r = h.call("POST", "/ingest", sharedTok, "T|2026-01-01T00:00:00Z|2026-01-01T00:00:00Z|1||H\n")
		walk("POST /ingest", r.obj)
	}
}

// Fix 22: the index that only duplicated another one is gone, also after a restart, and
// every index that exists is on a table that exists.
func TestNoRedundantIndex(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		h, closeIt, err := openHarness(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		h.s.db.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'records_type_start'`).Scan(&n)
		if n != 0 {
			t.Errorf("start %d: records_type_start exists", i)
		}
		h.s.db.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master i WHERE i.type = 'index' AND NOT EXISTS (SELECT 1 FROM sqlite_master t WHERE t.name = i.tbl_name AND t.type = 'table')`).Scan(&n)
		if n != 0 {
			t.Errorf("start %d: %d indexes without a table", i, n)
		}
		closeIt()
	}
}
