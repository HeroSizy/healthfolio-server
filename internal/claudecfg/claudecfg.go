// Package claudecfg adds Healthfolio to Claude Desktop's list of MCP servers, which is a
// JSON file the user would otherwise have to find and edit by hand.
//
// It is careful with a file that is not ours: the file is copied aside first, every
// other key is kept as it is, nothing is written when the entry is already there, and a
// file that cannot be read as JSON is left alone with an error that says so.
package claudecfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ServerKey is the name of the entry, which the AI client shows for the server.
const ServerKey = "healthsync"

// FileName is Claude Desktop's configuration file.
const FileName = "claude_desktop_config.json"

// ErrNotInstalled: Claude Desktop's folder is not there, so it has most likely never run
// on this computer.
var ErrNotInstalled = errors.New("Claude Desktop's settings folder was not found")

// ParseError: the file is there but is not a JSON object this package can add to.
type ParseError struct {
	Path string
	Err  error
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("%s is not valid JSON, so it was left as it is: %v", e.Path, e.Err)
}

func (e *ParseError) Unwrap() error { return e.Err }

// Path is where Claude Desktop keeps its configuration on goos, for a user with that home
// folder; appData is %APPDATA% on Windows and xdgConfig $XDG_CONFIG_HOME on Linux (either
// may be "").
func Path(goos, home, appData, xdgConfig string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude", FileName)
	case "windows":
		if appData == "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "Claude", FileName)
	}
	if xdgConfig == "" {
		xdgConfig = filepath.Join(home, ".config")
	}
	return filepath.Join(xdgConfig, "Claude", FileName)
}

// Result is what Add did.
type Result struct {
	Path string
	// Changed is false when the entry was already there, the same: nothing was written.
	Changed bool
	// Backup is the copy of the file as it was, "" when there was no file or no change.
	Backup string
}

// Add puts the entry {"command": command, "args": args} under mcpServers.healthsync in the
// file at path. The folder of the file must exist (else ErrNotInstalled); the file need
// not. now names the backup.
func Add(path, command string, args []string, now time.Time) (Result, error) {
	res := Result{Path: path}
	if fi, err := os.Stat(filepath.Dir(path)); err != nil || !fi.IsDir() {
		return res, ErrNotInstalled
	}
	mode := os.FileMode(0o600)
	old, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return res, err
	}
	if exists {
		if fi, err := os.Stat(path); err == nil {
			mode = fi.Mode().Perm()
		}
	}
	out, changed, err := Merge(old, command, args)
	if err != nil {
		return res, &ParseError{Path: path, Err: err}
	}
	if !changed {
		return res, nil
	}
	if exists {
		res.Backup = path + ".backup-" + now.Format("20060102-150405")
		if err := os.WriteFile(res.Backup, old, mode); err != nil {
			return res, fmt.Errorf("could not back the file up, so it was left as it is: %w", err)
		}
	}
	tmp := path + ".healthfolio-tmp"
	if err := os.WriteFile(tmp, out, mode); err != nil {
		return res, err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return res, err
	}
	res.Changed = true
	return res, nil
}

// Merge returns the configuration old with the healthsync entry set to command and args,
// and whether that changed anything. Other keys, of the file and of the entry (an "env"
// someone added), are kept. An empty file counts as {}.
func Merge(old []byte, command string, args []string) (out []byte, changed bool, err error) {
	top := map[string]json.RawMessage{}
	if s := bytes.TrimSpace(bytes.TrimPrefix(old, []byte("\xef\xbb\xbf"))); len(s) > 0 {
		if err := json.Unmarshal(s, &top); err != nil {
			return nil, false, err
		}
		if top == nil { // the file is "null"
			return nil, false, errors.New("the file holds null, not an object")
		}
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := top["mcpServers"]; ok && strings.TrimSpace(string(raw)) != "null" {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return nil, false, fmt.Errorf("mcpServers is not an object: %w", err)
		}
	}
	entry := map[string]json.RawMessage{}
	if raw, ok := servers[ServerKey]; ok {
		// an entry that is not an object is replaced whole
		_ = json.Unmarshal(raw, &entry)
		if entry == nil {
			entry = map[string]json.RawMessage{}
		}
		var have struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}
		if json.Unmarshal(raw, &have) == nil && have.Command == command && slices.Equal(have.Args, args) {
			return old, false, nil
		}
	}
	entry["command"], _ = json.Marshal(command)
	entry["args"], _ = json.Marshal(args)
	// an entry that was for the network (mcp-remote, a URL) is now the local program
	delete(entry, "url")
	delete(entry, "type")
	delete(entry, "headers")
	if servers[ServerKey], err = marshal(entry, false); err != nil {
		return nil, false, err
	}
	if top["mcpServers"], err = marshal(servers, false); err != nil {
		return nil, false, err
	}
	out, err = marshal(top, true)
	return out, err == nil, err
}

// marshal writes v without turning <, > and & into \u escapes, which Claude's file has
// no need for; indented for the whole file.
func marshal(v any, indent bool) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if indent {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if !indent {
		return bytes.TrimSpace(b.Bytes()), nil
	}
	return b.Bytes(), nil
}
