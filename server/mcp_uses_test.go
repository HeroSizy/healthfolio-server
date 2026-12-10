package server

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A stdio session notes its client and when it was used, at most once a minute, and the
// overview's list reads it back.
func TestMCPStdioUseIsNoted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "health.db")
	db, err := OpenDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, err := OpenMCP(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	writes := 0
	write := stdioUseWriter(path)
	m.uses = &useNoter{now: func() time.Time { return now }, write: func(c, w string) { writes++; write(c, w) }}

	if got := db.mcpLocalUses(); len(got) != 0 {
		t.Fatalf("nothing used yet, got %+v", got)
	}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"claude-ai","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_people","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_people","arguments":{}}}`,
	}, "\n")
	var out bytes.Buffer
	if err := m.ServeStdio(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	if writes != 1 {
		t.Errorf("three requests in one minute are one note, got %d", writes)
	}
	got := db.mcpLocalUses()
	if len(got) != 1 || got[0].Client != "claude-ai" || got[0].LastUsed != now.Format(time.RFC3339) {
		t.Fatalf("got %+v", got)
	}
	// a call two minutes later moves the time
	now = now.Add(2 * time.Minute)
	m.Handle([]byte(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_people","arguments":{}}}`))
	if got := db.mcpLocalUses(); len(got) != 1 || got[0].LastUsed != now.Format(time.RFC3339) {
		t.Errorf("a later call should move the time, got %+v", got)
	}
	// a second client is listed apart, the latest first; a missing name is "unknown"
	now = now.Add(time.Hour)
	m.Handle([]byte(`{"jsonrpc":"2.0","id":5,"method":"initialize","params":{}}`))
	got = db.mcpLocalUses()
	if len(got) != 2 || got[0].Client != "unknown" || got[1].Client != "claude-ai" {
		t.Errorf("got %+v", got)
	}
}

// Over HTTP there is no noter, and nothing is written.
func TestMCPWithoutNoter(t *testing.T) {
	var u *useNoter
	u.initialize(nil)
	u.used()
}
