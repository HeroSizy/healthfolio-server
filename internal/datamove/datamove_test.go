package datamove

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// tree lists what is under dir, for telling that a folder was left as it was.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err == nil {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

func source(t *testing.T) string {
	src := filepath.Join(t.TempDir(), "old")
	write(t, filepath.Join(src, Database), "the database")
	write(t, filepath.Join(src, "token"), "secret")
	write(t, filepath.Join(src, "reports", "2026", "a.pdf"), "a report")
	if err := os.MkdirAll(filepath.Join(src, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestInspect(t *testing.T) {
	src := source(t)
	if s := Inspect(src); !s.Exists || !s.HasData || s.Entries != 4 {
		t.Errorf("a data folder: %+v", s)
	}
	if s := Inspect(filepath.Join(src, "empty")); !s.Exists || s.HasData || s.Entries != 0 {
		t.Errorf("an empty folder: %+v", s)
	}
	if s := Inspect(filepath.Join(src, "nope")); s.Exists || s.HasData {
		t.Errorf("a missing folder: %+v", s)
	}
}

// A copy that is cut short must not leave a folder that looks like Healthfolio data: the
// database arrives after everything else.
func TestCopyDatabaseLast(t *testing.T) {
	src := source(t)
	write(t, filepath.Join(src, "people", "2", Database), "another person's database")
	dst := filepath.Join(t.TempDir(), "new")
	others := int64(len("secret") + len("a report") + len("another person's database"))
	calls := 0
	_, err := Copy(src, dst, func(done, total int64) {
		calls++
		if done <= others && Inspect(dst).HasData {
			t.Errorf("health.db is there after %d of %d bytes, before the rest", done, total)
		}
	})
	if err != nil || calls == 0 {
		t.Fatalf("copy: %v, %d progress calls", err, calls)
	}
	if !Inspect(dst).HasData || read(t, filepath.Join(dst, "people", "2", Database)) != "another person's database" {
		t.Errorf("the finished copy is not complete: %v", tree(t, dst))
	}
}

func TestCopy(t *testing.T) {
	src := source(t)
	before := tree(t, src)
	dst := filepath.Join(t.TempDir(), "a", "new") // not there yet
	var last, total int64
	res, err := Copy(src, dst, func(done, all int64) { last, total = done, all })
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 3 || res.Bytes != int64(len("the database")+len("secret")+len("a report")) {
		t.Errorf("result %+v", res)
	}
	if last != total || total != res.Bytes {
		t.Errorf("progress ended at %d of %d, want %d", last, total, res.Bytes)
	}
	if got := read(t, filepath.Join(dst, "reports", "2026", "a.pdf")); got != "a report" {
		t.Errorf("copied %q", got)
	}
	if got := read(t, filepath.Join(dst, Database)); got != "the database" {
		t.Errorf("copied %q", got)
	}
	if fi, err := os.Stat(filepath.Join(dst, "empty")); err != nil || !fi.IsDir() {
		t.Errorf("the empty folder was not copied: %v", err)
	}
	if fi, _ := os.Stat(filepath.Join(dst, "token")); fi == nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the token's mode was not kept: %v", fi)
	}
	// the old folder is as it was
	if after := tree(t, src); len(after) != len(before) {
		t.Errorf("the source changed: %v, was %v", after, before)
	}
	if got := read(t, filepath.Join(src, Database)); got != "the database" {
		t.Errorf("the source's database is now %q", got)
	}
}

func TestCopyKeepsWhatIsThere(t *testing.T) {
	src := source(t)
	dst := t.TempDir()
	write(t, filepath.Join(dst, "holiday.jpg"), "a photo")
	if _, err := Copy(src, dst, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dst, "holiday.jpg")); got != "a photo" {
		t.Errorf("a file that was in the new folder is now %q", got)
	}
}

func TestCopyRefuses(t *testing.T) {
	src := source(t)

	// the same folder, one inside the other, a link to the same folder
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	for _, dst := range []string{src, filepath.Join(src, "inner"), filepath.Dir(src), link, filepath.Join(link, "x")} {
		if _, err := Copy(src, dst, nil); !errors.Is(err, ErrSame) {
			t.Errorf("%s: got %v, want ErrSame", dst, err)
		}
		if !Overlap(src, dst) {
			t.Errorf("%s: Overlap says they are apart", dst)
		}
	}
	if Overlap(src, filepath.Join(filepath.Dir(src), "old2")) {
		t.Error("a sibling with a longer name is not inside")
	}
	if _, err := os.Stat(filepath.Join(src, "inner")); err == nil {
		t.Error("a refused copy made a folder")
	}

	// data already there
	has := t.TempDir()
	write(t, filepath.Join(has, Database), "other data")
	if _, err := Copy(src, has, nil); !errors.Is(err, ErrHasData) {
		t.Errorf("got %v, want ErrHasData", err)
	}
	if got := read(t, filepath.Join(has, Database)); got != "other data" {
		t.Errorf("the other database is now %q", got)
	}

	// something with a name that would be copied
	clash := t.TempDir()
	write(t, filepath.Join(clash, "reports", "mine.txt"), "mine")
	var ce *ConflictError
	if _, err := Copy(src, clash, nil); !errors.As(err, &ce) || ce.Name != "reports" {
		t.Errorf("got %v, want a conflict on reports", err)
	}
	if got := tree(t, clash); len(got) != 3 { // ".", reports, reports/mine.txt
		t.Errorf("a refused copy wrote to the folder: %v", got)
	}

	// no source
	if _, err := Copy(filepath.Join(src, "nope"), t.TempDir(), nil); err == nil {
		t.Error("a missing source was accepted")
	}
}

func TestCopyFailureLeavesNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	src := source(t)
	secret := filepath.Join(src, "reports", "2026", "locked.pdf")
	write(t, secret, "unreadable")
	if err := os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(secret, 0o600)

	// into a folder that is there: what was in it stays, nothing else does
	dst := t.TempDir()
	write(t, filepath.Join(dst, "holiday.jpg"), "a photo")
	if _, err := Copy(src, dst, nil); err == nil {
		t.Fatal("a copy that could not read a file succeeded")
	}
	if got := tree(t, dst); len(got) != 2 {
		t.Errorf("a failed copy left things behind: %v", got)
	}
	// into a folder that is not there: it is gone again
	fresh := filepath.Join(t.TempDir(), "a", "new")
	if _, err := Copy(src, fresh, nil); err == nil {
		t.Fatal("a copy that could not read a file succeeded")
	}
	if _, err := os.Stat(filepath.Dir(fresh)); err == nil {
		t.Errorf("a failed copy left the folders it made")
	}
	// and the source is whole
	if got := read(t, filepath.Join(src, Database)); got != "the database" {
		t.Errorf("the source's database is now %q", got)
	}
}
