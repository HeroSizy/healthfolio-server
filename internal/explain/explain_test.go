package explain

import (
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		msg    string
		kind   Kind
		detail string
	}{
		{"listen tcp 0.0.0.0:8787: bind: address already in use", PortInUse, "8787"},
		{"listen tcp4 127.0.0.1:9000: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.", PortInUse, "9000"},
		{"bind: address already in use", PortInUse, ""},
		{"listen tcp 0.0.0.0:80: bind: permission denied", PortDenied, "80"},
		{"mkdir /Volumes/T7/health: permission denied", NotWritable, "/Volumes/T7/health"},
		{"open /data/token: permission denied", NotWritable, "/data/token"},
		{`open C:\Program Files\hs\token: Access is denied.`, NotWritable, `C:\Program Files\hs\token`},
		{"mkdir /mnt/ro/x: read-only file system", NotWritable, "/mnt/ro/x"},
		{"attempt to write a readonly database (8)", NotWritable, ""},
		{"unable to open database file: out of memory (14)", NotWritable, ""},
		{"database is locked (5) (SQLITE_BUSY)", DBLocked, ""},
		{"write /data/health.db: no space left on device", DiskFull, ""},
		{"database or disk is full (13)", DiskFull, ""},
		{"database disk image is malformed (11)", DBDamaged, ""},
		{"file is not a database (26)", DBDamaged, ""},
		{"starting…", Starting, ""},
		{"no such person", Unknown, ""},
		{"", Unknown, ""},
	} {
		kind, detail := Classify(c.msg)
		if kind != c.kind || detail != c.detail {
			t.Errorf("%q: got (%q, %q), want (%q, %q)", c.msg, kind, detail, c.kind, c.detail)
		}
	}
}

func TestExplain(t *testing.T) {
	raw := "listen tcp 0.0.0.0:8787: bind: address already in use"
	for _, zh := range []bool{true, false} {
		got := Explain(zh, raw)
		if !strings.Contains(got, "8787") || !strings.Contains(got, "8788") || !strings.HasSuffix(strings.TrimRight(got, ")）"), raw) {
			t.Errorf("zh=%v: the port, a next step and the original text must be there: %s", zh, got)
		}
		if got == raw {
			t.Errorf("zh=%v: not explained", zh)
		}
	}
	if got := Explain(true, raw); !strings.Contains(got, "端口") {
		t.Errorf("Chinese expected: %s", got)
	}
	if got := Explain(false, raw); strings.Contains(got, "端口") || !strings.Contains(got, "Port 8787") {
		t.Errorf("English expected: %s", got)
	}
	// the folder is named
	if got := Explain(false, "mkdir /Volumes/T7/health: permission denied"); !strings.Contains(got, "Can't write to /Volumes/T7/health") {
		t.Errorf("got %s", got)
	}
	// a few words for a status line
	for msg, want := range map[string][2]string{
		raw:                                    {"端口 8787 被占用", "Port 8787 is in use"},
		"database is locked (5) (SQLITE_BUSY)": {"数据库被别的程序占用", "The database is in use elsewhere"},
		"starting…":                            {"正在启动…", "Starting…"},
		"no such person":                       {"no such person", "no such person"},
	} {
		if zh, en := Short(true, msg), Short(false, msg); zh != want[0] || en != want[1] {
			t.Errorf("Short(%q) = %q, %q; want %q, %q", msg, zh, en, want[0], want[1])
		}
	}
	// an error it does not know is left alone
	if got := Explain(true, "no such person"); got != "no such person" {
		t.Errorf("got %s", got)
	}
	if got := Explain(true, "starting…"); got != "正在启动…" {
		t.Errorf("got %s", got)
	}
}
