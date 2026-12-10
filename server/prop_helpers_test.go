package server

// Helpers for the property, model-based and exhaustive tests (prop_*_test.go,
// exhaustive_*_test.go, known_counterexamples_test.go, fuzz_test.go). See docs/INVARIANTS.md
// for what each test stands for.

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"
)

var (
	rapidOnce     sync.Once
	rapidExplicit bool // the person running the tests chose the number of checks
)

// checkN is rapid.Check with n test cases instead of rapid's 100, for properties that need
// a database or a server for each case. -rapid.checks or RAPID_CHECKS, when given, win.
// It also turns rapid's fail files off: nothing may be written into the source tree.
func checkN(t *testing.T, n int, prop func(*rapid.T)) {
	t.Helper()
	rapidOnce.Do(func() {
		rapidExplicit = os.Getenv("RAPID_CHECKS") != ""
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "rapid.checks" {
				rapidExplicit = true
			}
		})
		_ = flag.Set("rapid.nofailfile", "true")
	})
	if !rapidExplicit {
		old := flag.Lookup("rapid.checks").Value.String()
		_ = flag.Set("rapid.checks", strconv.Itoa(n))
		defer func() { _ = flag.Set("rapid.checks", old) }()
	}
	rapid.Check(t, prop)
}

// unrestricted reports whether the generators should also produce the inputs of known
// counterexample id (C1, C2, …), which the property tests leave out so that they pass:
// HEALTHFOLIO_UNRESTRICTED=C1,C2 or =all. Used to rediscover a counterexample, and to
// check a fix.
func unrestricted(id string) bool {
	for _, x := range strings.Split(os.Getenv("HEALTHFOLIO_UNRESTRICTED"), ",") {
		if x = strings.TrimSpace(x); x == id || x == "all" {
			return true
		}
	}
	return false
}

// known logs a confirmed counterexample in the form docs/INVARIANTS.md and CI logs are
// searched for. The test that calls it asserts that the violation still reproduces: once
// the bug is fixed that test fails, and whoever fixed it turns it into a real property.
func known(t *testing.T, id, minimal string) {
	t.Helper()
	t.Logf("KNOWN-COUNTEREXAMPLE %s: %s", id, minimal)
}

// stillBroken fails the test when a known counterexample no longer reproduces.
func stillBroken(t *testing.T, id string, reproduces bool, what string) {
	t.Helper()
	if !reproduces {
		t.Fatalf("%s no longer reproduces (%s): the bug seems fixed. Turn this test into a real property and update docs/INVARIANTS.md", id, what)
	}
}

// harness is a server in a temporary folder, called without sockets, so that a test
// chooses the address a request comes from.
type harness struct {
	s   *Server
	dir string
}

const (
	lanPeer   = "192.168.1.50:50000" // a phone on the home network
	localPeer = "127.0.0.1:50000"    // a browser on the computer itself
	sharedTok = "master"
)

// openHarness starts a server in dir. close it when done.
func openHarness(dir string, cfg func(*Config)) (*harness, func(), error) {
	c := &Config{DataDir: dir, Name: "test", PublicURL: "http://192.168.1.2:8787", DashboardLAN: true, NoDialog: true}
	if cfg != nil {
		cfg(c)
	}
	db, err := OpenDB(filepath.Join(dir, "health.db"))
	if err != nil {
		return nil, nil, err
	}
	s, err := NewServer(c, db, sharedTok)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	s.pair.rq.popup = nil // never a real dialog
	return &harness{s: s, dir: dir}, func() { s.mcp.Close(); s.closePeople(); db.Close() }, nil
}

func newHarness(t *testing.T, cfg ...func(*Config)) *harness {
	t.Helper()
	var c func(*Config)
	if len(cfg) > 0 {
		c = cfg[0]
	}
	h, closeIt, err := openHarness(t.TempDir(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeIt)
	return h
}

// iterHarness is a fresh server for one rapid test case, under base (a t.TempDir()).
func iterHarness(rt *rapid.T, base string) *harness {
	dir, err := os.MkdirTemp(base, "case")
	if err != nil {
		rt.Fatal(err)
	}
	h, closeIt, err := openHarness(dir, nil)
	if err != nil {
		rt.Fatal(err)
	}
	rt.Cleanup(func() { closeIt(); os.RemoveAll(dir) })
	return h
}

type reply struct {
	code int
	raw  []byte
	obj  map[string]any // the body when it is a JSON object
	hdr  http.Header
}

func (r reply) str(key string) string {
	s, _ := r.obj[key].(string)
	return s
}

type reqOpt func(*http.Request)

func from(remote string) reqOpt { return func(r *http.Request) { r.RemoteAddr = remote } }
func host(h string) reqOpt      { return func(r *http.Request) { r.Host = h } }
func header(k, v string) reqOpt { return func(r *http.Request) { r.Header.Set(k, v) } }

func basicAuth(pw string) reqOpt { return func(r *http.Request) { r.SetBasicAuth("x", pw) } }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// local makes the request a dashboard call from the computer itself.
func local() reqOpt {
	return func(r *http.Request) {
		r.RemoteAddr = localPeer
		r.Host = "127.0.0.1:8787"
		r.Header.Set("X-HealthSync", "1")
	}
}

// call sends one request to the server: from a phone on the LAN unless an option says
// otherwise.
func (h *harness) call(method, target, token, body string, opts ...reqOpt) reply {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.RemoteAddr = lanPeer
	req.Host = "192.168.1.2:8787"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, o := range opts {
		o(req)
	}
	rec := httptest.NewRecorder()
	h.s.ServeHTTP(rec, req)
	out := reply{code: rec.Code, raw: rec.Body.Bytes(), hdr: rec.Header()}
	_ = json.Unmarshal(out.raw, &out.obj)
	return out
}

// pairWith pairs a phone with a fresh pairing code and returns the server's answer.
func (h *harness) pairWith(device, deviceID, personID, personName string) reply {
	c, err := h.s.pair.New()
	if err != nil {
		panic(err)
	}
	b, _ := json.Marshal(map[string]string{"device": device, "device_id": deviceID, "person_id": personID,
		"person_name": personName, "code": c.Code})
	return h.call("POST", "/pair", "", string(b))
}

// mcpTool calls an MCP tool over HTTP with token and returns the text of the answer and
// whether the tool reported an error.
func (h *harness) mcpTool(token, name string, args map[string]any) (text string, isErr bool, status int) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	r := h.call("POST", "/mcp", token, string(b))
	if r.code != 200 {
		return string(r.raw), true, r.code
	}
	res, _ := r.obj["result"].(map[string]any)
	if res == nil {
		return string(r.raw), true, r.code
	}
	isErr, _ = res["isError"].(bool)
	if c, ok := res["content"].([]any); ok && len(c) > 0 {
		if m, ok := c[0].(map[string]any); ok {
			text, _ = m["text"].(string)
		}
	}
	return text, isErr, r.code
}

// newMCPToken makes an AI token in the dashboard, for one person (by id) or, with "",
// for everyone.
func (h *harness) newMCPToken(person string) string {
	b, _ := json.Marshal(map[string]string{"name": "AI", "person": person})
	r := h.call("POST", "/api/devices", "", string(b), local())
	return r.str("token")
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
