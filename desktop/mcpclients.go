package desktop

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/herosizy/healthsync-server/model"
)

// The AI assistants the page knows how to set up. The page asks which one first and then
// shows only that one's steps, the simplest way first.

type mcpClient struct {
	id     string
	zh, en string
	// token is the name of this client's token in the list of devices: one per client, so
	// a second click finds the first instead of making another "AI assistant".
	token string
	// configs are the ids, in the server's list, of the network configurations to show.
	configs []string
}

var mcpClients = []mcpClient{
	{"claude_desktop", "Claude 桌面版", "Claude Desktop", "Claude Desktop", []string{"stdio_bridge"}},
	{"claude_code", "Claude Code", "Claude Code", "Claude Code", []string{"claude_code"}},
	{"cursor", "Cursor", "Cursor", "Cursor", []string{"json"}},
	{"vscode", "VS Code", "VS Code", "VS Code", []string{"vscode"}},
	{"other", "其它", "Other", "AI assistant", []string{"json", "stdio_bridge", "agent_prompt"}},
}

// mcpServerKey is the server's name in every client's configuration. Clients show it, and
// existing setups use it, so it stays.
const mcpServerKey = "healthsync"

// stdioJSON is the configuration of the local server for clients that keep a JSON list:
// under "mcpServers" for Claude Desktop, Cursor and most others, under "servers" for VS Code.
func stdioJSON(listKey, exe string) string {
	entry := map[string]any{"command": exe, "args": []string{"mcp"}}
	if listKey == "servers" {
		entry["type"] = "stdio"
	}
	b, _ := json.MarshalIndent(map[string]any{listKey: map[string]any{mcpServerKey: entry}}, "", "  ")
	return string(b)
}

// claudeCodeStdio is the one line that adds the local server to Claude Code, for every
// project of the user.
func claudeCodeStdio(exe string) string {
	return "claude mcp add --scope user " + mcpServerKey + " -- " + shellQuote(exe) + " mcp"
}

// shellQuote quotes a program's path for a command line: a Windows path in double quotes
// as it is, any other path with the characters a POSIX shell reads inside double quotes
// escaped. A path of plain characters is left bare.
func shellQuote(p string) string {
	plain := p != ""
	for _, r := range p {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+:@%", r)) {
			plain = false
			break
		}
	}
	if plain {
		return p
	}
	if len(p) > 2 && p[1] == ':' && strings.Contains(p, `\`) { // C:\Program Files\…
		return `"` + p + `"`
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(p) + `"`
}

// clientToken is the token a client already has: the newest device of scope "mcp" with the
// client's name that is not revoked, or nil.
func clientToken(devs []model.Device, name string) *model.Device {
	var best *model.Device
	for i, d := range devs {
		if d.Scope == "mcp" && !d.Revoked && d.Name == name && (best == nil || d.ID > best.ID) {
			best = &devs[i]
		}
	}
	return best
}

// neverUsed reports whether a token was not used since it was made: making it sets its
// "last seen" too, within the same second or two.
func neverUsed(d model.Device) bool {
	seen, err1 := time.Parse(time.RFC3339, d.LastSeen)
	made, err2 := time.Parse(time.RFC3339, d.Created)
	return err1 != nil || (err2 == nil && seen.Sub(made) < 5*time.Second)
}

// stdioClientName is a readable name for what an assistant calls itself in MCP.
func stdioClientName(client string) string {
	c := strings.ToLower(client)
	switch {
	case c == "claude-ai" || strings.Contains(c, "claude desktop"):
		return "Claude Desktop"
	case strings.Contains(c, "claude-code") || strings.Contains(c, "claude code"):
		return "Claude Code"
	case strings.Contains(c, "cursor"):
		return "Cursor"
	case strings.Contains(c, "visual studio code") || strings.Contains(c, "vscode"):
		return "VS Code"
	case strings.Contains(c, "windsurf"):
		return "Windsurf"
	case c == "" || c == "unknown":
		return ""
	}
	return client
}
