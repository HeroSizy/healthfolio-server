package desktop

import (
	"testing"
	"time"

	"github.com/herosizy/healthsync-server/model"
)

func TestLastPairFailure(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	wrong := model.LogEntry{Kind: "pair", Device: "iPhone", IP: "192.168.1.42", Message: "wrong or expired code", Time: at(2 * time.Minute)}
	token := model.LogEntry{Kind: "pair", Device: "Claude Code", OK: true, Message: "MCP token created in the app", Time: at(time.Minute)}

	if f := lastPairFailure(nil, now); f != nil {
		t.Errorf("no log, no failure: got %+v", f)
	}
	// newest first, as the server returns them; an AI token made since does not hide it
	if f := lastPairFailure([]model.LogEntry{token, wrong}, now); f == nil || f.Message != wrong.Message {
		t.Errorf("want the wrong-code attempt, got %+v", f)
	}
	// the phone got through afterwards: nothing to show
	paired := model.LogEntry{Kind: "pair", Device: "iPhone", IP: "192.168.1.42", OK: true, Message: "paired", Time: at(time.Minute)}
	if f := lastPairFailure([]model.LogEntry{paired, wrong}, now); f != nil {
		t.Errorf("a later pairing from the same address ends it, got %+v", f)
	}
	// another phone pairing does not
	other := paired
	other.IP = "192.168.1.50"
	if f := lastPairFailure([]model.LogEntry{other, wrong}, now); f == nil {
		t.Error("a pairing from another address must not hide the failure")
	}
	// old news
	old := wrong
	old.Time = at(31 * time.Minute)
	if f := lastPairFailure([]model.LogEntry{old}, now); f != nil {
		t.Errorf("a failure from over half an hour ago is not shown, got %+v", f)
	}
	// the newest of two
	refused := model.LogEntry{Kind: "pair", IP: "10.8.0.14", Message: "refused: not from the local network or Tailscale", Time: at(30 * time.Second)}
	if f := lastPairFailure([]model.LogEntry{refused, wrong}, now); f == nil || f.IP != "10.8.0.14" {
		t.Errorf("want the newest failure, got %+v", f)
	}
}

func TestPickable(t *testing.T) {
	got := pickable([]model.Address{
		{IP: "192.168.1.10", Kind: "lan", Selected: true}, {IP: "10.8.0.6", Kind: "vpn"},
		{IP: "100.101.102.103", Kind: "tailscale"}, {IP: "192.168.64.1", Kind: "virtual"},
	})
	if len(got) != 2 || got[0].IP != "192.168.1.10" || got[1].IP != "10.8.0.6" {
		t.Errorf("want the home and the VPN address, got %+v", got)
	}
	// a selected address always shows, whatever its kind
	got = pickable([]model.Address{{IP: "192.168.64.1", Kind: "virtual", Selected: true}})
	if len(got) != 1 {
		t.Errorf("the selected address must be listed, got %+v", got)
	}
}
