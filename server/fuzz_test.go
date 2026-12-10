package server

// Native fuzz targets. `go test` runs only their seeds; to fuzz one:
//
//	go test ./server -run '^$' -fuzz FuzzParseBody -fuzztime 30s
//
// A crasher is written to testdata/fuzz/<target>/ and is then part of the seeds.

import (
	"encoding/json"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// ParseBody never panics, gives the same answer twice, and a deletion always has a uuid.
func FuzzParseBody(f *testing.F) {
	for _, s := range []string{
		"", "\n", "StepCount|2026-01-01T00:00:00Z|2026-01-01T00:01:00Z|12|count|iPhone\n", "a|b|c\n", "a|b|c|d|e|f|g|h\n",
		"\xef\xbb\xbfT|S|E|1||H\r\nT|S|E|2||H\r\n",
		`[{"type":"T","start":"S","end":"E","value":72.5,"unit":"kg","source":"H","uuid":"U","metadata":{"b":"1","a":"2"}}]`,
		`{"records":[{"type":"T","start":"S","value":"1"}],"deleted":["U1","U2"]}`,
		`{"uuid":"U","deleted":true}` + "\n" + `{"uuid":"V","deleted":"2026-01-01T00:00:00Z"}`,
		`[{"start":"S","value":1},{"uuid":"U","deleted":1},7,null,"x",[],{}]`,
		"type,start,end,value,unit,source\nT,S,E,1,u,H\n,S,E,1,,H\n", "uuid\ttype\tstart\tend\tvalue\tunit\tsource\nU\tT\tS\tE\t1\t\tH\n",
		`type,start` + "\n" + `"unclosed,S`, `{"records":`, `[`, `{"records":{"a":1},"deleted":7}`, `[{"type":{"a":1},"value":[1,2],"metadata":"x","user_entered":"yes"}]`,
		`{"type":"T","value":1e400}`, `{"type":"T","value":-0.0}`, "\x00|\x00|\x00|\x00|\x00|\x00",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		recs, err := ParseBody(body)
		again, err2 := ParseBody(body)
		if (err == nil) != (err2 == nil) || len(recs) != len(again) {
			t.Fatalf("two answers for one body: %d records (%v), then %d (%v)", len(recs), err, len(again), err2)
		}
		for i, r := range recs {
			if r != again[i] {
				t.Fatalf("record %d differs between two calls: %+v / %+v", i, r, again[i])
			}
			if r.Deleted && r.UUID == "" {
				t.Fatalf("a deletion without a uuid: %+v", r)
			}
			if r.Metadata != "" && !json.Valid([]byte(r.Metadata)) {
				t.Fatalf("metadata is not JSON: %q", r.Metadata)
			}
			_ = r.Pipe()
		}
	})
}

// POST /report with any body: never a 5xx for something the client sent wrong, never a
// file outside the reports folder, and the server still answers afterwards.
func FuzzReportBody(f *testing.F) {
	for _, s := range []string{
		reportBody("R", "F", "x", "a.pdf", "A"), reportBody("", "", "", "../../x", "A"), reportBody("R", "../..", "x", ".hidden", "A"),
		`{}`, `[]`, `null`, `{"report":null}`, `{"report":{"id":"R","items":[{"name":"x"}]},"folder":"F","files":[{"name":"a","data":"!!!not base64"}]}`,
		`{"folder":"C:\\x","report":{"id":"../R","date":"x","items":[{"name":"","value":null,"num":"NaN"}]},"files":[{"name":"report.json","data":"e30="}]}`,
		`{"report":{"id":"R","items":"none"}}`, `{"report":{"id":["R"]}}`, `{"folder":7,"report":{"id":"R","items":[]},"files":{}}`, `{"report":{"id":"` + strings.Repeat("a", 300) + `","items":[{"name":"x"}]}}`,
	} {
		f.Add([]byte(s))
	}
	h := newFuzzHarness(f)
	f.Fuzz(func(t *testing.T, body []byte) {
		r := h.call("POST", "/report", sharedTok, string(body))
		if r.code >= 500 {
			t.Fatalf("POST /report = %d %s", r.code, r.raw)
		}
		if r.code == 200 && r.obj["ok"] != true {
			t.Fatalf("200 without ok: %s", r.raw)
		}
		_ = filepath.WalkDir(h.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(h.dir, path)
			if !strings.HasPrefix(rel, "health.db") && !strings.HasPrefix(rel, "reports"+string(filepath.Separator)) {
				t.Fatalf("a file outside reports/: %s", rel)
			}
			if strings.Count(rel, string(filepath.Separator)) > 2 {
				t.Fatalf("a file deeper than reports/<folder>/: %s", rel)
			}
			return nil
		})
		if st := h.call("GET", "/stats", sharedTok, ""); st.code != 200 {
			t.Fatalf("the server stopped answering: %d %s", st.code, st.raw)
		}
	})
}

// The MCP endpoint with any body: no panic, an answer that is JSON-RPC, and a tool never
// answers with data for someone who sees nobody.
func FuzzMCP(f *testing.F) {
	for _, s := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, `{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"query_sql","arguments":{"sql":"SELECT 1"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"query_sql","arguments":{"sql":"SELECT * FROM devices; DROP TABLE records","person":"x"}}}`,
		`{"jsonrpc":"2.0","id":"4","method":"tools/call","params":{"name":"get_records","arguments":{"type":"T","limit":-1,"start":7}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_report_file","arguments":{"report_id":"../x","name":"../../health.db","page":1e9}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"daily_summary","arguments":null}}`, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":"x"}`,
		`[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","id":2,"method":"ping"}]`, `[]`, `{}`, `null`, `7`, `{"id":{},"method":7}`, `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`, "",
	} {
		f.Add([]byte(s))
	}
	h := newFuzzHarness(f)
	h.call("POST", "/ingest", sharedTok, "T|2026-01-01T00:00:00Z|2026-01-01T00:00:00Z|1||H\n")
	f.Fuzz(func(t *testing.T, body []byte) {
		resp := h.s.mcp.Handle(body)
		if resp != nil {
			if _, err := json.Marshal(resp); err != nil {
				t.Fatalf("the answer cannot be written: %v", err)
			}
		}
		r := h.call("POST", "/mcp", sharedTok, string(body), header("Content-Type", "application/json"), header("Accept", "application/json, text/event-stream"))
		if r.code >= 500 {
			t.Fatalf("POST /mcp = %d %s", r.code, r.raw)
		}
		if far := h.call("POST", "/mcp", "", string(body), header("Content-Type", "application/json")); far.code != 401 {
			t.Fatalf("POST /mcp without a token = %d %s", far.code, far.raw)
		}
	})
}

// cleanName on anything: valid text out, stable, no control or line characters.
func FuzzCleanName(f *testing.F) {
	for _, s := range []string{"", "Zen's iPhone", " a \n b\t", "a\u202eb", "\u200b\u200b", "\xff\xfe", "a\x00b", "\u2066x\u2069", "a\u00a0\u3000b", "\ufeff", strings.Repeat(" ", 100),
		string([]rune{'a', 0x061c, 'b'}), string([]rune{'a', 0xad, 'b'}), string([]rune{0x3164}),
		string([]rune{0x1f468, 0x200d, 0x1f469, 0x200d, 0x1f467}), string([]rune{0x1f44d, 0x200d, 0x2800}),
		string([]rune{0x200d, 0x200d, 0x1f44d, 0x200d, 0x200d, 0x1f44d}), string([]rune{0x1f3f4, 0xe0067, 0xe0062, 0xe007f})} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c := cleanName(s)
		if cleanName(c) != c {
			t.Fatalf("not stable: %q -> %q -> %q", s, c, cleanName(c))
		}
		if utf8.ValidString(s) && !utf8.ValidString(c) {
			t.Fatalf("valid text became invalid: %q -> %q", s, c)
		}
		if utf8.RuneCountInString(c) > utf8.RuneCountInString(s) {
			t.Fatalf("longer than the input: %q -> %q", s, c)
		}
		for _, r := range c {
			if unicode.IsControl(r) || (unicode.IsSpace(r) && r != ' ') || (unicode.Is(unicode.Cf, r) && r != 0x200d) || r == 0x3164 || r == 0x115f {
				t.Fatalf("cleanName(%q) = %q keeps U+%04X", s, c, r)
			}
		}
		if strings.TrimSpace(c) != c || strings.Contains(c, "  ") {
			t.Fatalf("cleanName(%q) = %q has outer or double spaces", s, c)
		}
	})
}

func newFuzzHarness(f *testing.F) *harness {
	f.Helper()
	h, closeIt, err := openHarness(f.TempDir(), nil)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(closeIt)
	return h
}
