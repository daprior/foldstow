// Package trash implements the per-source trash folder (.foldstow-trash inside
// the source root). It works on the source root directly because the source
// package hides the trash folder from every normal path.
package trash

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/daprior/foldstow/internal/source"
)

// Errors.
var (
	ErrUnavailable = errors.New("trash folder is not writable")
	ErrNotFound    = errors.New("trash item not found")
	ErrBadID       = errors.New("invalid trash id")
)

// Meta is .foldstow-trash/{id}/meta.json.
type Meta struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	OriginalPath string    `json:"originalPath"`
	IsDir        bool      `json:"isDir"`
	Size         int64     `json:"size"`
	DeletedAt    time.Time `json:"deletedAt"`
	DeletedBy    int64     `json:"deletedBy"`
}

// sizeWalkLimit caps the directory walk used to compute Size at delete time.
const sizeWalkLimit = 10000

var idRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewID returns a ULID-like id: 10 chars of millisecond time + 16 random
// chars, Crockford base32, lexicographically sortable by creation time.
func NewID(now time.Time) string {
	var b [26]byte
	ms := uint64(now.UnixMilli())
	for i := 9; i >= 0; i-- {
		b[i] = crockford[ms&31]
		ms >>= 5
	}
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		panic(err)
	}
	for i, r := range rnd {
		b[10+i] = crockford[int(r)&31]
	}
	return string(b[:])
}

// ValidID reports whether id has the NewID shape (prevents path tricks).
func ValidID(id string) bool { return idRe.MatchString(id) }

func dirOf(base *source.Source) string { return filepath.Join(base.Root, source.TrashDir) }

func itemDir(base *source.Source, id string) string { return filepath.Join(dirOf(base), id) }

// Move moves the file or directory at absItem (already resolved and known to
// be inside base, not the root) into the trash. originalPath is its path
// relative to the base source root.
func Move(base *source.Source, absItem, originalPath string, deletedBy int64, now time.Time) (*Meta, error) {
	if _, ok := base.Rel(absItem); !ok || absItem == base.Root {
		return nil, fmt.Errorf("%w: %s is not inside the source", source.ErrInvalidPath, absItem)
	}
	info, err := os.Lstat(absItem)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dirOf(base), 0o700); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	id := NewID(now)
	dir := itemDir(base, id)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	meta := &Meta{
		ID:           id,
		Name:         path.Base(originalPath),
		OriginalPath: originalPath,
		IsDir:        info.IsDir(),
		Size:         info.Size(),
		DeletedAt:    now.Truncate(time.Second),
		DeletedBy:    deletedBy,
	}
	if info.IsDir() {
		meta.Size = dirSize(absItem)
	}
	dest := filepath.Join(dir, "item")
	if err := os.Rename(absItem, dest); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			os.RemoveAll(dir)
			return nil, err
		}
		// Different filesystem (bind mount): copy then delete.
		if err := source.CopyTree(absItem, dest); err != nil {
			os.RemoveAll(dir)
			return nil, err
		}
		if err := os.RemoveAll(absItem); err != nil {
			return nil, err
		}
	}
	if err := writeMeta(dir, meta); err != nil {
		// Metadata failed: put the item back rather than lose track of it.
		os.Rename(dest, absItem)
		os.RemoveAll(dir)
		return nil, err
	}
	return meta, nil
}

func dirSize(root string) int64 {
	var total int64
	n := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		n++
		if n > sizeWalkLimit {
			return errTooMany
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	if errors.Is(err, errTooMany) {
		return 0
	}
	return total
}

var errTooMany = errors.New("too many entries")

func writeMeta(dir string, m *Meta) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".meta.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "meta.json"))
}

func readMeta(dir string) (*Meta, error) {
	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil, err
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// List returns every trashed item, newest first. Entries without a valid
// meta.json are skipped.
func List(base *source.Source) ([]*Meta, error) {
	entries, err := os.ReadDir(dirOf(base))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []*Meta{}, nil
		}
		return nil, err
	}
	out := make([]*Meta, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		m, err := readMeta(filepath.Join(dirOf(base), e.Name()))
		if err != nil {
			continue
		}
		m.ID = e.Name()
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

// Get returns one trashed item's metadata.
func Get(base *source.Source, id string) (*Meta, error) {
	if !ValidID(id) {
		return nil, ErrBadID
	}
	m, err := readMeta(itemDir(base, id))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	m.ID = id
	return m, nil
}

// Remove permanently deletes a trashed item.
func Remove(base *source.Source, id string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	dir := itemDir(base, id)
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	return os.RemoveAll(dir)
}

// RestoreTarget computes where an item would be restored inside view (the
// caller's resolved scope): rel, or a sibling with " (restored)" /
// " (restored N)" inserted before the extension when something already
// exists there. The path is fully resolved through view, so a symlink
// planted at the original location cannot redirect the restore outside it.
// It returns the absolute target and its path relative to view.
func RestoreTarget(view *source.Source, rel string, isDir bool) (abs, outRel string, err error) {
	abs, err = view.Resolve(rel)
	if err != nil {
		return "", "", err
	}
	if abs == view.Root {
		return "", "", fmt.Errorf("%w: cannot restore over the source root", source.ErrForbidden)
	}
	if _, err := os.Lstat(abs); errors.Is(err, fs.ErrNotExist) {
		outRel, _ = view.Rel(abs)
		return abs, outRel, nil
	}
	dir := filepath.Dir(abs)
	name := filepath.Base(abs)
	stem, ext := name, ""
	if !isDir {
		if e := filepath.Ext(name); e != "" && e != name {
			stem, ext = strings.TrimSuffix(name, e), e
		}
	}
	for n := 1; n < 1000; n++ {
		suffix := " (restored)"
		if n > 1 {
			suffix = fmt.Sprintf(" (restored %d)", n)
		}
		cand := filepath.Join(dir, stem+suffix+ext)
		if _, err := os.Lstat(cand); errors.Is(err, fs.ErrNotExist) {
			outRel, _ = view.Rel(cand)
			return cand, outRel, nil
		}
	}
	return "", "", fmt.Errorf("%w: no free name to restore to", source.ErrExists)
}

// Restore moves the trashed item to abs (from RestoreTarget), recreating
// missing parent folders, and removes the trash entry.
func Restore(base *source.Source, id string, abs string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	dir := itemDir(base, id)
	item := filepath.Join(dir, "item")
	if _, err := os.Lstat(item); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	if _, ok := base.Rel(abs); !ok {
		return source.ErrInvalidPath
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	if err := os.Rename(item, abs); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			return err
		}
		if err := source.CopyTree(item, abs); err != nil {
			return err
		}
	}
	return os.RemoveAll(dir)
}

// Purge permanently removes items deleted before cutoff. Returns how many.
func Purge(base *source.Source, cutoff time.Time) (int, error) {
	items, err := List(base)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range items {
		if m.DeletedAt.Before(cutoff) {
			if err := Remove(base, m.ID); err == nil {
				n++
			}
		}
	}
	return n, nil
}

// PurgeAll purges every writable source's trash of items older than cutoff.
func PurgeAll(sources []*source.Source, cutoff time.Time, log *slog.Logger) {
	for _, s := range sources {
		if s.ReadOnly {
			continue
		}
		n, err := Purge(s, cutoff)
		if err != nil {
			log.Warn("trash purge", "source", s.ID, "err", err)
		} else if n > 0 {
			log.Info("trash purged", "source", s.ID, "items", n)
		}
	}
}

// RunPurger purges all sources once, then every interval, until ctx ends.
// retention <= 0 disables purging.
func RunPurger(ctx context.Context, sources []*source.Source, retention, interval time.Duration, log *slog.Logger) {
	if retention <= 0 {
		return
	}
	run := func() { PurgeAll(sources, time.Now().Add(-retention), log) }
	run()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}
