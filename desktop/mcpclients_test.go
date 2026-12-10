package desktop

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/herosizy/healthsync-server/model"
)

func TestStdioJSON(t *testing.T) {
	exe := `/Users/me/Apps "x"/Healthfolio.app/Contents/MacOS/HealthSync`
	var got map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(stdioJSON("mcpServers", exe)), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"command": exe, "args": []any{"mcp"}}
	if !reflect.DeepEqual(got["mcpServers"]["healthsync"], want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// VS Code: "servers", and it wants the type
	got = nil
	if err := json.Unmarshal([]byte(stdioJSON("servers", exe)), &got); err != nil {
		t.Fatal(err)
	}
	want["type"] = "stdio"
	if !reflect.DeepEqual(got["servers"]["healthsync"], want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestClaudeCodeStdio(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/Healthfolio.app/Contents/MacOS/HealthSync": `claude mcp add --scope user healthsync -- /Applications/Healthfolio.app/Contents/MacOS/HealthSync mcp`,
		"/Users/me/My Apps/HealthSync":                            `claude mcp add --scope user healthsync -- "/Users/me/My Apps/HealthSync" mcp`,
		"/tmp/a$b`c\"d\\e/HealthSync":                             "claude mcp add --scope user healthsync -- \"/tmp/a\\$b\\`c\\\"d\\\\e/HealthSync\" mcp",
		`C:\Program Files\Healthfolio\HealthSync.exe`:             `claude mcp add --scope user healthsync -- "C:\Program Files\Healthfolio\HealthSync.exe" mcp`,
	} {
		if got := claudeCodeStdio(exe); got != want {
			t.Errorf("%s:\n got %s\nwant %s", exe, got, want)
		}
	}
}

func TestClientToken(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	devs := []model.Device{
		{ID: 1, Name: "Claude Code", Scope: "mcp", Revoked: true},
		{ID: 2, Name: "Claude Code", Scope: "mcp", Created: ts(-time.Hour), LastSeen: ts(-time.Minute)},
		{ID: 3, Name: "Claude Code", Scope: "device"}, // a phone someone named so
		{ID: 4, Name: "Cursor", Scope: "mcp", Created: ts(-time.Hour), LastSeen: ts(-time.Hour + time.Second)},
		{ID: 5, Name: "Claude Code", Scope: "mcp", Created: ts(-time.Minute), LastSeen: ts(-time.Minute)},
	}
	if d := clientToken(devs, "Claude Code"); d == nil || d.ID != 5 {
		t.Errorf("want the newest live token (5), got %+v", d)
	}
	if d := clientToken(devs, "VS Code"); d != nil {
		t.Errorf("no token for VS Code, got %+v", d)
	}
	if !neverUsed(devs[3]) || neverUsed(devs[1]) || !neverUsed(model.Device{}) {
		t.Error("neverUsed: a token seen only as it was made is unused; one seen an hour later is used")
	}
}

func TestStdioClientName(t *testing.T) {
	for in, want := range map[string]string{
		"claude-ai": "Claude Desktop", "claude-code": "Claude Code", "cursor-vscode": "Cursor",
		"Visual Studio Code": "VS Code", "unknown": "", "": "", "my-agent": "my-agent",
	} {
		if got := stdioClientName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
