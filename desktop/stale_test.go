package desktop

import (
	"testing"
	"time"

	"github.com/herosizy/healthsync-server/model"
)

func TestPhoneStatuses(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	devs := []model.Device{
		{ID: 1, Name: "fresh", Scope: "device", LastSeen: at(2 * time.Hour)},
		{ID: 2, Name: "weekend", Scope: "device", LastSeen: at(71 * time.Hour)},
		{ID: 3, Name: "gone", Scope: "device", LastSeen: at(5*24*time.Hour + time.Hour)},
		{ID: 4, Name: "ai", Scope: "mcp", LastSeen: at(30 * 24 * time.Hour)},
		{ID: 5, Name: "revoked", Scope: "device", Revoked: true, LastSeen: at(30 * 24 * time.Hour)},
		{ID: 6, Name: "never", Scope: "device", Created: at(4 * 24 * time.Hour)},
		{ID: 7, Name: "old row", LastSeen: at(time.Minute)}, // a row from before scopes: a phone
		{ID: 8, Name: "no dates", Scope: "device"},
	}
	got := phoneStatuses(devs, now)
	want := []struct {
		name  string
		stale bool
		days  int
	}{
		{"no dates", false, 0}, // unknown: listed, but not called late
		{"gone", true, 5},
		{"never", true, 4},
		{"weekend", false, 0},
		{"fresh", false, 0},
		{"old row", false, 0},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d phones, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Device.Name != w.name || g.Stale != w.stale || g.Days != w.days {
			t.Errorf("phone %d: got %s stale=%v days=%d, want %s stale=%v days=%d", i, g.Device.Name, g.Stale, g.Days, w.name, w.stale, w.days)
		}
	}
	if len(phoneStatuses(nil, now)) != 0 {
		t.Error("no devices must give no phones")
	}
}
