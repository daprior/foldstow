package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Entry is the JSON item shape from docs/API.md.
type Entry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	IsDir      bool      `json:"isDir"`
	IsHidden   bool      `json:"isHidden"`
	Size       int64     `json:"size"`
	Modified   time.Time `json:"modified"`
	Mime       string    `json:"mime"`
	Ext        string    `json:"ext,omitempty"`
	HasPreview bool      `json:"hasPreview"`
	ItemCount  *int      `json:"itemCount,omitempty"`
}

// Listing is a directory stat with its children. Items is always non-nil.
type Listing struct {
	Entry
	Items []Entry `json:"items"`
}

// itemCountLimit: above this many entries we skip computing itemCount for
// child directories to keep listings fast.
const itemCountLimit = 2000

// entryFor builds an Entry for abs (already resolved) using info.
func (s *Source) entryFor(abs, rel string, info fs.FileInfo) Entry {
	name := path.Base(rel)
	if rel == "" {
		name = s.Name
	}
	e := Entry{
		Name:     name,
		Path:     rel,
		IsDir:    info.IsDir(),
		IsHidden: rel != "" && strings.HasPrefix(name, "."),
		Modified: info.ModTime().Truncate(time.Second),
	}
	if e.IsDir {
		e.Mime = MimeDir
		return e
	}
	e.Size = info.Size()
	e.Ext = Ext(name)
	e.Mime = DetectMime(abs, name)
	if s.HasPreview != nil {
		e.HasPreview = s.HasPreview(e.Mime)
	}
	return e
}

// Stat returns the entry for rel. Directories get IsDir=true and Size 0.
func (s *Source) Stat(rel string) (Entry, string, error) {
	abs, err := s.Resolve(rel)
	if err != nil {
		return Entry{}, "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return Entry{}, "", mapOSError(err)
	}
	return s.entryFor(abs, s.relOf(abs), info), abs, nil
}

// List returns the directory listing for rel. The caller should have checked
// that rel is a directory (Stat); ErrNotDir is returned otherwise.
func (s *Source) List(rel string) (*Listing, error) {
	entry, abs, err := s.Stat(rel)
	if err != nil {
		return nil, err
	}
	if !entry.IsDir {
		return nil, ErrNotDir
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, mapOSError(err)
	}
	dirents, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return nil, mapOSError(err)
	}
	countChildren := len(dirents) < itemCountLimit
	items := make([]Entry, 0, len(dirents))
	for _, d := range dirents {
		if Reserved(d.Name()) {
			continue
		}
		childAbs := filepath.Join(abs, d.Name())
		if s.escapes(childAbs, d) {
			continue
		}
		// os.Stat follows symlinks so a link to a directory lists as one.
		info, err := os.Stat(childAbs)
		if err != nil {
			// Dangling symlink or vanished file: fall back to lstat info.
			info, err = d.Info()
			if err != nil {
				continue
			}
		}
		childRel := d.Name()
		if entry.Path != "" {
			childRel = entry.Path + "/" + d.Name()
		}
		e := s.entryFor(childAbs, childRel, info)
		if e.IsDir && countChildren {
			if n, ok := countDir(childAbs); ok {
				e.ItemCount = &n
			}
		}
		items = append(items, e)
	}
	return &Listing{Entry: entry, Items: items}, nil
}

// escapes reports whether d (found at abs while reading a directory) is a
// symlink whose target lies outside the source root. Such entries are left
// out of listings and search results: Resolve would refuse to open them
// anyway, and stat-ing or sniffing the target would leak its size, mtime
// and type.
func (s *Source) escapes(abs string, d fs.DirEntry) bool {
	if d.Type()&fs.ModeSymlink == 0 {
		return false
	}
	target, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false // dangling: listed from lstat info
	}
	return !s.inside(target)
}

func countDir(abs string) (int, bool) {
	f, err := os.Open(abs)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return 0, false
	}
	return len(names), true
}

func (s *Source) checkWritable() error {
	if s.ReadOnly {
		return ErrReadOnly
	}
	return nil
}

// Mkdir creates the directory rel and any missing parents. Creating the root
// is a no-op success.
func (s *Source) Mkdir(rel string) (string, error) {
	if err := s.checkWritable(); err != nil {
		return "", err
	}
	abs, err := s.Resolve(rel)
	if err != nil {
		return "", err
	}
	if abs != s.Root {
		if err := ValidName(filepath.Base(abs)); err != nil {
			return "", err
		}
	}
	if info, err := os.Stat(abs); err == nil && !info.IsDir() {
		return "", fmt.Errorf("%w: a file exists at %s", ErrExists, rel)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", mapOSError(err)
	}
	return s.relOf(abs), nil
}

// WriteFile streams body into the file at rel. The data is written to a
// temporary file in the same directory and renamed into place. Returns
// created=true when the file did not exist before. If modified is non-nil
// the mtime is set to it. ErrExists is returned when the file exists and
// overwrite is false. maxBytes > 0 limits the body size (ErrTooLarge).
func (s *Source) WriteFile(rel string, body io.Reader, overwrite bool, modified *time.Time) (created bool, err error) {
	if err := s.checkWritable(); err != nil {
		return false, err
	}
	abs, err := s.Resolve(rel)
	if err != nil {
		return false, err
	}
	if abs == s.Root {
		return false, ErrInvalidName
	}
	if err := ValidName(filepath.Base(abs)); err != nil {
		return false, err
	}
	existing, statErr := os.Stat(abs)
	switch {
	case statErr == nil && existing.IsDir():
		return false, fmt.Errorf("%w: a directory exists at %s", ErrExists, rel)
	case statErr == nil && !overwrite:
		return false, ErrExists
	case statErr != nil && !errors.Is(statErr, fs.ErrNotExist):
		return false, mapOSError(statErr)
	}
	created = statErr != nil

	dir := filepath.Dir(abs)
	if _, err := os.Stat(dir); err != nil {
		return false, mapOSError(err)
	}
	// Stage in the hidden uploads folder (same filesystem as the source, so
	// the final rename is atomic and the half-written file is never listed).
	staging := s.Staging()
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return false, mapOSError(err)
	}
	tmp, err := os.CreateTemp(staging, "put-*.tmp")
	if err != nil {
		return false, mapOSError(err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if _, err := io.Copy(tmp, body); err != nil {
		cleanup()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return false, err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		os.Remove(tmpName)
		return false, err
	}
	if modified != nil {
		if err := os.Chtimes(tmpName, *modified, *modified); err != nil {
			os.Remove(tmpName)
			return false, err
		}
	}
	if err := os.Rename(tmpName, abs); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			os.Remove(tmpName)
			return false, mapOSError(err)
		}
		// The destination folder is a different mount (bind mount inside the
		// source): copy, then rename within that folder.
		local, cerr := os.CreateTemp(dir, ".foldstow-put-*")
		if cerr != nil {
			os.Remove(tmpName)
			return false, mapOSError(cerr)
		}
		localName := local.Name()
		local.Close()
		if cerr := copyFile(tmpName, localName, mustStat(tmpName)); cerr != nil {
			os.Remove(tmpName)
			os.Remove(localName)
			return false, mapOSError(cerr)
		}
		os.Remove(tmpName)
		if cerr := os.Rename(localName, abs); cerr != nil {
			os.Remove(localName)
			return false, mapOSError(cerr)
		}
	}
	return created, nil
}

func mustStat(p string) fs.FileInfo {
	fi, err := os.Stat(p)
	if err != nil {
		return nil
	}
	return fi
}

// prepareDest resolves and validates a destination path for Move/Copy.
func (s *Source) prepareDest(srcAbs, destRel string, overwrite bool) (string, error) {
	destAbs, err := s.Resolve(destRel)
	if err != nil {
		return "", err
	}
	if destAbs == s.Root {
		return "", ErrInvalidName
	}
	if err := ValidName(filepath.Base(destAbs)); err != nil {
		return "", err
	}
	if destAbs == srcAbs {
		return "", fmt.Errorf("%w: source and destination are the same", ErrBadRequest)
	}
	if strings.HasPrefix(destAbs, srcAbs+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: cannot move or copy a directory into itself", ErrBadRequest)
	}
	// The reverse: the destination is an ancestor of the source. With
	// overwrite the destination is removed first, which would take the
	// source with it.
	if strings.HasPrefix(srcAbs, destAbs+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: cannot replace a folder with something inside it", ErrBadRequest)
	}
	// The same folder can go by another name (case-insensitive filesystems,
	// Unicode normalisation, a bind mount), so compare identity as well.
	// Only directories: two names for one file may be hard links.
	if di, err := os.Stat(destAbs); err == nil && di.IsDir() {
		for p := srcAbs; ; p = filepath.Dir(p) {
			if pi, err := os.Stat(p); err == nil && os.SameFile(pi, di) {
				return "", fmt.Errorf("%w: cannot replace a folder with itself or something inside it", ErrBadRequest)
			}
			if p == s.Root || p == filepath.Dir(p) {
				break
			}
		}
	}
	if _, err := os.Lstat(destAbs); err == nil {
		if !overwrite {
			return "", ErrExists
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", mapOSError(err)
	}
	if _, err := os.Stat(filepath.Dir(destAbs)); err != nil {
		return "", mapOSError(err)
	}
	return destAbs, nil
}

// Move renames rel to destRel (both relative to the source root). Falls back
// to copy+delete when rename fails across filesystems.
func (s *Source) Move(rel, destRel string, overwrite bool) (string, error) {
	if err := s.checkWritable(); err != nil {
		return "", err
	}
	srcAbs, err := s.ResolveNoFollow(rel)
	if err != nil {
		return "", err
	}
	if srcAbs == s.Root {
		return "", fmt.Errorf("%w: cannot move the source root", ErrForbidden)
	}
	srcInfo, err := os.Lstat(srcAbs)
	if err != nil {
		return "", mapOSError(err)
	}
	if srcInfo.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: symbolic links cannot be moved; a relocated link could point outside your folder", ErrBadRequest)
	}
	destAbs, err := s.prepareDest(srcAbs, destRel, overwrite)
	if err != nil {
		return "", err
	}
	if overwrite {
		if err := os.RemoveAll(destAbs); err != nil {
			return "", mapOSError(err)
		}
	}
	if err := os.Rename(srcAbs, destAbs); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			return "", mapOSError(err)
		}
		if err := copyTree(srcAbs, destAbs); err != nil {
			return "", mapOSError(err)
		}
		if err := os.RemoveAll(srcAbs); err != nil {
			return "", mapOSError(err)
		}
	}
	return s.relOf(destAbs), nil
}

// Copy copies rel (file or directory, recursively) to destRel.
func (s *Source) Copy(rel, destRel string, overwrite bool) (string, error) {
	if err := s.checkWritable(); err != nil {
		return "", err
	}
	srcAbs, err := s.ResolveNoFollow(rel)
	if err != nil {
		return "", err
	}
	srcInfo, err := os.Lstat(srcAbs)
	if err != nil {
		return "", mapOSError(err)
	}
	if srcInfo.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: symbolic links cannot be copied", ErrBadRequest)
	}
	destAbs, err := s.prepareDest(srcAbs, destRel, overwrite)
	if err != nil {
		return "", err
	}
	if overwrite {
		if err := os.RemoveAll(destAbs); err != nil {
			return "", mapOSError(err)
		}
	}
	if err := copyTree(srcAbs, destAbs); err != nil {
		return "", mapOSError(err)
	}
	return s.relOf(destAbs), nil
}

// CopyTree copies a file or directory tree, preserving modes and mtimes.
// Symbolic links are not copied (a link recreated elsewhere may point
// outside the caller's folder). It is exported for the trash package's
// cross-device fallback.
func CopyTree(src, dst string) error { return copyTree(src, dst) }

// copyTree copies a file or directory tree, preserving modes and mtimes.
// Symlinks are skipped.
func copyTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return nil
	case info.IsDir():
		if err := os.MkdirAll(dst, info.Mode().Perm()|0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		os.Chtimes(dst, info.ModTime(), info.ModTime())
		return nil
	case info.Mode().IsRegular():
		return copyFile(src, dst, info)
	default:
		return nil // sockets, devices: skip
	}
}

func copyFile(src, dst string, info fs.FileInfo) error {
	if info == nil {
		var err error
		if info, err = os.Stat(src); err != nil {
			return err
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// Delete removes rel recursively. Deleting the root is ErrForbidden.
func (s *Source) Delete(rel string) error {
	if err := s.checkWritable(); err != nil {
		return err
	}
	abs, err := s.ResolveNoFollow(rel)
	if err != nil {
		return err
	}
	if abs == s.Root {
		return fmt.Errorf("%w: refusing to delete the source root", ErrForbidden)
	}
	if _, err := os.Lstat(abs); err != nil {
		return mapOSError(err)
	}
	return mapOSError(os.RemoveAll(abs))
}

// SearchTimeout bounds a single search walk.
const SearchTimeout = 10 * time.Second

// Search walks rel looking for names containing q (case-insensitive). It
// stops after limit results or when ctx is done (the caller normally gives a
// SearchTimeout deadline), reporting truncated=true in either case. Hidden
// directories are not descended into unless hidden is true.
func (s *Source) Search(ctx context.Context, rel, q string, limit int, hidden bool) ([]Entry, bool, error) {
	abs, err := s.Resolve(rel)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, false, mapOSError(err)
	}
	if !info.IsDir() {
		return nil, false, ErrNotDir
	}
	if limit <= 0 {
		limit = 200
	}
	needle := strings.ToLower(q)
	results := make([]Entry, 0, 64)
	truncated := false
	errStop := errors.New("stop")
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			truncated = true
			return errStop
		}
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == abs {
			return nil
		}
		name := d.Name()
		if Reserved(name) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		isHidden := strings.HasPrefix(name, ".")
		if d.IsDir() && isHidden && !hidden {
			return fs.SkipDir
		}
		if isHidden && !hidden {
			return nil
		}
		if !strings.Contains(strings.ToLower(name), needle) {
			return nil
		}
		if s.escapes(p, d) {
			return nil
		}
		fi, err := os.Stat(p)
		if err != nil {
			fi, err = d.Info()
			if err != nil {
				return nil
			}
		}
		results = append(results, s.entryFor(p, s.relOf(p), fi))
		if len(results) >= limit {
			truncated = true
			return errStop
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStop) {
		return nil, false, mapOSError(err)
	}
	return results, truncated, nil
}
