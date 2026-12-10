package claudecfg

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const exe = "/Applications/Healthfolio.app/Contents/MacOS/HealthSync"

var args = []string{"mcp"}

func parse(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, b)
	}
	return m
}

func TestMergeKeepsEverythingElse(t *testing.T) {
	old := `{
  "globalShortcut": "Alt+Space",
  "mcpServers": {
    "filesystem": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "/Users/me/<docs> & more"], "env": {"A": "1"}},
    "weather": {"url": "https://example.com/mcp"}
  },
  "preferences": {"nested": {"deep": [1, 2.5, null, true]}, "big": 12345678901234567890}
}`
	out, changed, err := Merge([]byte(old), exe, args)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	got, was := parse(t, out), parse(t, []byte(old))
	servers := got["mcpServers"].(map[string]any)
	if !reflect.DeepEqual(servers["healthsync"], map[string]any{"command": exe, "args": []any{"mcp"}}) {
		t.Errorf("entry = %v", servers["healthsync"])
	}
	// take our entry out again: everything else must be what it was
	delete(servers, "healthsync")
	if !reflect.DeepEqual(got, was) {
		t.Errorf("other keys changed:\n got %v\nwant %v", got, was)
	}
	// numbers and characters are kept as written, not passed through float64 or escaped
	for _, s := range []string{"12345678901234567890", "<docs> & more", "2.5"} {
		if !strings.Contains(string(out), s) {
			t.Errorf("%q was not kept as written in:\n%s", s, out)
		}
	}
}

func TestMergeIsIdempotent(t *testing.T) {
	first, changed, err := Merge(nil, exe, args)
	if err != nil || !changed {
		t.Fatalf("an empty file: changed=%v err=%v", changed, err)
	}
	second, changed, err := Merge(first, exe, args)
	if err != nil || changed {
		t.Errorf("the second time must change nothing: changed=%v err=%v", changed, err)
	}
	if string(second) != string(first) {
		t.Error("an unchanged merge must return the file as it was")
	}
	// the app moved: the entry follows, and an env someone added stays
	moved := `{"mcpServers":{"healthsync":{"command":"/old/HealthSync","args":["mcp"],"env":{"HEALTHSYNC_DATA":"/data"}}}}`
	out, changed, err := Merge([]byte(moved), exe, args)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	e := parse(t, out)["mcpServers"].(map[string]any)["healthsync"].(map[string]any)
	if e["command"] != exe || !reflect.DeepEqual(e["env"], map[string]any{"HEALTHSYNC_DATA": "/data"}) {
		t.Errorf("entry = %v", e)
	}
	// an entry for the network becomes the local one
	bridge := `{"mcpServers":{"healthsync":{"type":"http","url":"http://192.168.1.10:8787/mcp","headers":{"Authorization":"Bearer x"}}}}`
	out, _, err = Merge([]byte(bridge), exe, args)
	if err != nil {
		t.Fatal(err)
	}
	e = parse(t, out)["mcpServers"].(map[string]any)["healthsync"].(map[string]any)
	if !reflect.DeepEqual(e, map[string]any{"command": exe, "args": []any{"mcp"}}) {
		t.Errorf("entry = %v", e)
	}
}

func TestMergeRefusesWhatItCannotRead(t *testing.T) {
	for name, old := range map[string]string{
		"a comment":            "{\n  // my servers\n  \"mcpServers\": {}\n}",
		"a trailing comma":     `{"mcpServers": {"a": {"command": "x"},}}`,
		"cut short":            `{"mcpServers": {"a": {"command": "x"}`,
		"an array":             `[1, 2]`,
		"null":                 `null`,
		"mcpServers as a list": `{"mcpServers": ["x"]}`,
		"mcpServers as text":   `{"mcpServers": "x"}`,
	} {
		if out, changed, err := Merge([]byte(old), exe, args); err == nil || changed || out != nil {
			t.Errorf("%s: want an error and no output, got changed=%v err=%v out=%s", name, changed, err, out)
		}
	}
	// these are fine: empty, blank, a byte order mark, mcpServers null
	for name, old := range map[string]string{"empty": "", "blank": " \n", "BOM": "\xef\xbb\xbf{}", "null servers": `{"mcpServers": null, "a": 1}`} {
		if _, changed, err := Merge([]byte(old), exe, args); err != nil || !changed {
			t.Errorf("%s: changed=%v err=%v", name, changed, err)
		}
	}
}

func TestAdd(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 4, 5, 0, time.UTC)
	home := t.TempDir()
	path := Path("darwin", home, "", "")
	if want := filepath.Join(home, "Library", "Application Support", "Claude", FileName); path != want {
		t.Fatalf("path = %s, want %s", path, want)
	}

	// Claude Desktop is not installed: nothing is made
	if _, err := Add(path, exe, args, now); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("want ErrNotInstalled, got %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("the folder must not be made")
	}

	// installed, never configured: the file is made, with nothing to back up
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	res, err := Add(path, exe, args, now)
	if err != nil || !res.Changed || res.Backup != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}

	// again: nothing written, no backup
	before, _ := os.ReadFile(path)
	res, err = Add(path, exe, args, now)
	if err != nil || res.Changed || res.Backup != "" {
		t.Fatalf("second time: res=%+v err=%v", res, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the file changed the second time")
	}
	if n, _ := filepath.Glob(path + ".backup-*"); len(n) != 0 {
		t.Errorf("no backup expected yet, got %v", n)
	}

	// a file with other servers: backed up as it was, then added to, mode kept
	old := `{"mcpServers":{"other":{"command":"x"}},"theme":"dark"}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Add(path, exe, args, now)
	if err != nil || !res.Changed {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if want := path + ".backup-20261210-150405"; res.Backup != want {
		t.Errorf("backup = %s, want %s", res.Backup, want)
	}
	if b, _ := os.ReadFile(res.Backup); string(b) != old {
		t.Errorf("the backup is not the file as it was: %s", b)
	}
	b, _ := os.ReadFile(path)
	got := parse(t, b)
	if got["theme"] != "dark" || got["mcpServers"].(map[string]any)["other"] == nil || got["mcpServers"].(map[string]any)["healthsync"] == nil {
		t.Errorf("file = %s", b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", fi.Mode().Perm())
	}
	if _, err := os.Stat(path + ".healthfolio-tmp"); !os.IsNotExist(err) {
		t.Error("the temporary file was left behind")
	}

	// a file that is not JSON: an error naming it, the file untouched, no new backup
	broken := "{ // hand-edited\n \"mcpServers\": {} }"
	if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Add(path, exe, args, now.Add(time.Hour))
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Path != path {
		t.Fatalf("want a ParseError for %s, got %v", path, err)
	}
	if b, _ := os.ReadFile(path); string(b) != broken {
		t.Error("a file that cannot be read must be left as it is")
	}
	if n, _ := filepath.Glob(path + ".backup-*"); len(n) != 1 {
		t.Errorf("want only the earlier backup, got %v", n)
	}
}

func TestPath(t *testing.T) {
	for _, c := range []struct{ goos, home, appData, xdg, want string }{
		{"windows", `C:\Users\me`, `C:\Users\me\AppData\Roaming`, "", filepath.Join(`C:\Users\me\AppData\Roaming`, "Claude", FileName)},
		{"windows", "/home/me", "", "", filepath.Join("/home/me", "AppData", "Roaming", "Claude", FileName)},
		{"linux", "/home/me", "", "", filepath.Join("/home/me", ".config", "Claude", FileName)},
		{"linux", "/home/me", "", "/cfg", filepath.Join("/cfg", "Claude", FileName)},
	} {
		if got := Path(c.goos, c.home, c.appData, c.xdg); got != c.want {
			t.Errorf("Path(%s) = %s, want %s", c.goos, got, c.want)
		}
	}
}
