// Package datamove copies Healthfolio's data folder to a new place when the user changes
// it in Settings: copy, check every file against what was read, and only then is the new
// folder used. The old folder is never changed or removed; a copy that fails is taken
// away again, so the new place is left as it was found.
package datamove

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Database is the file that makes a folder a Healthfolio data folder.
const Database = "health.db"

// State is what is at a path, as a place for the data.
type State struct {
	Exists bool
	// HasData: a health.db is there already.
	HasData bool
	// Entries is how many files and folders are directly inside.
	Entries int
}

// Inspect looks at dir.
func Inspect(dir string) State {
	var s State
	list, err := os.ReadDir(dir)
	if err != nil {
		return s
	}
	s.Exists, s.Entries = true, len(list)
	if fi, err := os.Stat(filepath.Join(dir, Database)); err == nil && !fi.IsDir() {
		s.HasData = true
	}
	return s
}

var (
	// ErrSame: the two folders are one, or one is inside the other.
	ErrSame = errors.New("the new folder is the same as, inside, or around the current one")
	// ErrHasData: the new folder already holds a health.db.
	ErrHasData = errors.New("the new folder already has Healthfolio data")
	// ErrChanged: a file changed while it was being copied.
	ErrChanged = errors.New("a file changed while it was being copied")
)

// ConflictError: the new folder has something with the name of what would be copied.
type ConflictError struct{ Name string }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("the new folder already has %q", e.Name)
}

// Result is what Copy copied.
type Result struct {
	Files int
	Bytes int64
}

// resolve is the path with links followed, for telling whether two folders are one. A
// path that is not there yet is resolved from its nearest folder that is.
func resolve(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rest := ""
	for cur := p; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// inside reports whether path is dir or under it.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Overlap reports whether a and b are one folder, or one is inside the other.
func Overlap(a, b string) bool {
	ra, err := resolve(a)
	if err != nil {
		return false
	}
	rb, err := resolve(b)
	if err != nil {
		return false
	}
	return inside(ra, rb) || inside(rb, ra)
}

type item struct {
	rel  string
	info fs.FileInfo
	link string // the target, for a symbolic link
}

// Copy copies everything in src into dst and checks the copy. dst may be missing or hold
// other things, but no health.db and nothing named like what src holds at its top. progress,
// if not nil, is called with the bytes copied so far and the total.
//
// src is only read. When Copy fails, what it wrote to dst is removed again.
func Copy(src, dst string, progress func(done, total int64)) (res Result, err error) {
	rs, err := resolve(src)
	if err != nil {
		return res, err
	}
	rd, err := resolve(dst)
	if err != nil {
		return res, err
	}
	if inside(rd, rs) || inside(rs, rd) {
		return res, ErrSame
	}
	if fi, err := os.Stat(src); err != nil {
		return res, err
	} else if !fi.IsDir() {
		return res, fmt.Errorf("%s is not a folder", src)
	}
	if Inspect(dst).HasData {
		return res, ErrHasData
	}

	// what there is to copy
	var items []item
	var total int64
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, _ := filepath.Rel(src, p)
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		it := item{rel: rel, info: info}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			if it.link, err = os.Readlink(p); err != nil {
				return err
			}
		case info.IsDir():
		case info.Mode().IsRegular():
			total += info.Size()
		default:
			return nil // sockets and the like are not data
		}
		items = append(items, it)
		return nil
	})
	if err != nil {
		return res, err
	}
	// health.db is what makes a folder a data folder (Inspect), so it is copied last: a
	// copy that is cut short (the app quit, the power went) then leaves a folder that
	// is not taken for Healthfolio data, and is never offered as "use the data there".
	sort.SliceStable(items, func(i, j int) bool { return items[i].rel != Database && items[j].rel == Database })
	for _, it := range items {
		if !strings.ContainsRune(it.rel, filepath.Separator) {
			if _, err := os.Lstat(filepath.Join(dst, it.rel)); err == nil {
				return res, &ConflictError{Name: it.rel}
			}
		}
	}

	// copy, remembering what was made so that a failure can take it away again
	var made []string
	defer func() {
		if err != nil {
			for i := len(made) - 1; i >= 0; i-- {
				os.Remove(made[i])
			}
		}
	}()
	for cur := dst; ; cur = filepath.Dir(cur) { // the folders that MkdirAll will make
		if _, serr := os.Stat(cur); serr == nil || filepath.Dir(cur) == cur {
			break
		}
		made = append([]string{cur}, made...)
	}
	if err = os.MkdirAll(dst, 0o700); err != nil {
		return res, err
	}
	sums := map[string][sha256.Size]byte{}
	var done int64
	buf := make([]byte, 1<<20)
	for _, it := range items {
		to := filepath.Join(dst, it.rel)
		switch {
		case it.link != "":
			if err = os.Symlink(it.link, to); err != nil {
				return res, err
			}
			made = append(made, to)
		case it.info.IsDir():
			if err = os.Mkdir(to, it.info.Mode().Perm()|0o700); err != nil {
				return res, err
			}
			made = append(made, to)
		default:
			made = append(made, to)
			var sum [sha256.Size]byte
			if sum, err = copyFile(filepath.Join(src, it.rel), to, it.info, buf, func(n int64) {
				done += n
				if progress != nil {
					progress(done, total)
				}
			}); err != nil {
				return res, err
			}
			sums[it.rel] = sum
			res.Files++
			res.Bytes += it.info.Size()
		}
	}

	// check: every file reads back as what was read from the source, and the source is
	// still what it was (nothing wrote to it meanwhile)
	for _, it := range items {
		if !it.info.Mode().IsRegular() {
			continue
		}
		var got [sha256.Size]byte
		if got, err = hashFile(filepath.Join(dst, it.rel), buf); err != nil {
			return res, err
		}
		if got != sums[it.rel] {
			err = fmt.Errorf("%s did not copy correctly", it.rel)
			return res, err
		}
		now, serr := os.Lstat(filepath.Join(src, it.rel))
		if serr != nil || now.Size() != it.info.Size() || !now.ModTime().Equal(it.info.ModTime()) {
			err = fmt.Errorf("%w: %s", ErrChanged, it.rel)
			return res, err
		}
	}
	// folders get their own modes last (a read-only folder could not be filled)
	for _, it := range items {
		if it.info.IsDir() {
			_ = os.Chmod(filepath.Join(dst, it.rel), it.info.Mode().Perm())
		}
	}
	return res, nil
}

// copyFile copies one file with its mode and time, and returns the hash of what it read.
func copyFile(from, to string, info fs.FileInfo, buf []byte, wrote func(int64)) (sum [sha256.Size]byte, err error) {
	in, err := os.Open(from)
	if err != nil {
		return sum, err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return sum, err
	}
	h := sha256.New()
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return sum, werr
			}
			wrote(int64(n))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return sum, rerr
		}
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return sum, err
	}
	if err := out.Close(); err != nil {
		return sum, err
	}
	_ = os.Chtimes(to, info.ModTime(), info.ModTime())
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func hashFile(path string, buf []byte) (sum [sha256.Size]byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, buf); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}
