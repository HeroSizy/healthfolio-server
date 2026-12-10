package server

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/herosizy/healthsync-server/model"
)

// When an AI assistant on this computer last used the data over stdio.
//
// A network connection has a token, and the devices table keeps when each was last used.
// A stdio connection (Claude Desktop starting `healthsync mcp`) has no token and left no
// trace, so the app could not say "it works". The stdio process now notes the client's
// name and the time in the prefs table (key "mcp_stdio:<client>"), at most once a minute,
// and the overview lists them.

const mcpStdioPrefix = "mcp_stdio:"

// mcpUseEvery is the least time between two notes of one process.
const mcpUseEvery = time.Minute

// useNoter notes that the client of a stdio session used the server.
type useNoter struct {
	mu     sync.Mutex
	client string
	last   time.Time
	write  func(client, when string)
	now    func() time.Time
}

// initialize takes the client's name from the initialize request, and notes a use.
func (u *useNoter) initialize(params json.RawMessage) {
	if u == nil {
		return
	}
	var p struct {
		ClientInfo struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	_ = json.Unmarshal(params, &p)
	name := cleanName(p.ClientInfo.Name)
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	u.mu.Lock()
	u.client = firstNonEmpty(name, "unknown")
	u.last = time.Time{}
	u.mu.Unlock()
	u.used()
}

// used notes a use, unless one was noted in the last minute.
func (u *useNoter) used() {
	if u == nil {
		return
	}
	u.mu.Lock()
	now := u.now()
	if u.client == "" || now.Sub(u.last) < mcpUseEvery {
		u.mu.Unlock()
		return
	}
	u.last = now
	client := u.client
	u.mu.Unlock()
	u.write(client, now.Format(time.RFC3339))
}

// stdioUseWriter writes a use to the prefs table of the database at path, through a
// connection of its own opened for the moment: the tools' connection is read-only.
func stdioUseWriter(path string) func(client, when string) {
	return func(client, when string) {
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(3000)")
		if err != nil {
			return
		}
		defer db.Close()
		_, _ = db.Exec(`INSERT INTO prefs (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, mcpStdioPrefix+client, when)
	}
}

// mcpLocalUses is the stdio clients seen on this computer, the latest first.
func (d *DB) mcpLocalUses() []model.MCPUse {
	rows, err := d.sql.Query(`SELECT key, value FROM prefs WHERE key LIKE ?`, mcpStdioPrefix+"%")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []model.MCPUse
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out = append(out, model.MCPUse{Client: strings.TrimPrefix(k, mcpStdioPrefix), LastUsed: v})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastUsed > out[j].LastUsed })
	return out
}
