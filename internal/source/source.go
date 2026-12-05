// Package source is the one place where client-supplied paths are turned
// into filesystem paths. Every operation on files goes through Source so the
// "Path safety" rules in docs/API.md are enforced in exactly one spot.
package source

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// Sentinel errors. The API layer maps these to HTTP status codes.
var (
	ErrInvalidPath = errors.New("invalid path")
	ErrInvalidName = errors.New("invalid name")
	ErrNotFound    = errors.New("not found")
	ErrExists      = errors.New("destination exists")
	ErrReadOnly    = errors.New("source is read-only")
	ErrForbidden   = errors.New("forbidden")
	ErrBadRequest  = errors.New("bad request")
	ErrNotDir      = errors.New("not a directory")
	ErrIsDir       = errors.New("is a directory")
)

// Reserved per-source folder names. They are invisible to every normal API
// path (list, search, zip, resolve); the trash and upload code works on them
// directly.
const (
	TrashDir   = ".foldstow-trash"
	UploadsDir = ".foldstow-uploads"
)

// Reserved reports whether name is one of Foldstow's internal folder names.
// The comparison ignores case and trailing dots/spaces, because on
// case-insensitive filesystems (macOS, Windows, SMB, exFAT, Docker Desktop
// bind mounts) ".FOLDSTOW-TRASH" or ".foldstow-trash." open the same folder.
func Reserved(name string) bool {
	n := strings.TrimRight(name, ". ")
	return strings.EqualFold(n, TrashDir) || strings.EqualFold(n, UploadsDir)
}

// validSegment reports why a single path component is unacceptable: it may
// not contain "/", "\", NUL, other control characters, or ":" on Windows
// (where it denotes a drive or an alternate data stream). Backslashes are
// rejected everywhere so a name created on Linux cannot become a traversal
// when the archive is extracted on Windows.
func validSegment(seg string) error {
	for _, r := range seg {
		switch {
		case r == '/' || r == '\\' || r == 0:
			return ErrInvalidPath
		case r < 0x20 || r == 0x7f:
			return ErrInvalidPath
		case r == ':' && runtime.GOOS == "windows":
			return ErrInvalidPath
		}
	}
	return nil
}

// Source is a browsable directory tree.
type Source struct {
	ID       string
	Name     string
	Root     string // absolute, symlink-resolved
	ReadOnly bool

	// HasPreview reports whether a thumbnail can be produced for the given
	// mime type. It is optional; when nil every entry has hasPreview=false.
	HasPreview func(mime string) bool

	// BaseRoot is the root of the configured source this view belongs to
	// (equal to Root for the source itself). Reserved folders live there.
	BaseRoot string
	// StagingDir overrides where temporary files for writes are staged
	// (defaults to <BaseRoot>/.foldstow-uploads).
	StagingDir string
}

// Derive returns a read-only or sub-folder view of s rooted at absRoot
// (already resolved and inside s). Reserved folders and staging stay those
// of the base source.
func (s *Source) Derive(absRoot string, readOnly bool) *Source {
	return &Source{
		ID: s.ID, Name: s.Name, Root: absRoot, ReadOnly: readOnly, HasPreview: s.HasPreview,
		BaseRoot: s.baseRoot(), StagingDir: s.Staging(),
	}
}

func (s *Source) baseRoot() string {
	if s.BaseRoot != "" {
		return s.BaseRoot
	}
	return s.Root
}

// New validates root (must exist and be a directory), resolves symlinks in it
// and returns a Source.
func New(id, name, root string, readOnly bool) (*Source, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("source %s: %w", name, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("source %s: %s: %w", name, root, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("source %s: %w", name, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("source %s: %s is not a directory", name, root)
	}
	return &Source{ID: id, Name: name, Root: resolved, ReadOnly: readOnly, BaseRoot: resolved}, nil
}

// Clean normalises a relative path: forward slashes, no leading or trailing
// slash, no "." components. It returns ErrInvalidPath for anything the API
// forbids (NUL, absolute paths, ".." components).
func Clean(rel string) (string, error) {
	if strings.IndexByte(rel, 0) >= 0 {
		return "", ErrInvalidPath
	}
	if strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) {
		return "", ErrInvalidPath
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return "", ErrInvalidPath
		}
		if err := validSegment(part); err != nil {
			return "", err
		}
	}
	c := path.Clean("/" + rel)
	c = strings.TrimPrefix(c, "/")
	if c == "." {
		c = ""
	}
	// path.Clean cannot produce ".." here because we rejected the components
	// above, but be paranoid: the result must never climb.
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", ErrInvalidPath
	}
	// Internal folders do not exist as far as the API is concerned.
	first, _, _ := strings.Cut(c, "/")
	if Reserved(first) {
		return "", fmt.Errorf("%w: %s is reserved", ErrNotFound, first)
	}
	return c, nil
}

// Staging returns the directory used for temporary files of in-progress
// writes: the hidden uploads folder of the source this view belongs to.
func (s *Source) Staging() string {
	if s.StagingDir != "" {
		return s.StagingDir
	}
	return filepath.Join(s.Root, UploadsDir)
}

// Rel converts an absolute path under Root into the slash-separated relative
// form used by the API. ok is false when abs is outside the source.
func (s *Source) Rel(abs string) (rel string, ok bool) {
	abs = filepath.Clean(abs)
	if !s.inside(abs) {
		return "", false
	}
	return s.relOf(abs), true
}

// Resolve turns a client-supplied relative path into an absolute path inside
// the source root. It cleans the path, rejects "..", NUL and absolute paths,
// evaluates symlinks on the deepest existing component and finally verifies
// that the result is still inside Root. Any violation returns ErrInvalidPath.
func (s *Source) Resolve(rel string) (string, error) {
	c, err := Clean(rel)
	if err != nil {
		return "", err
	}
	abs := s.Root
	if c != "" {
		abs = filepath.Join(s.Root, filepath.FromSlash(c))
	}
	resolved, err := evalDeepest(abs)
	if err != nil {
		return "", err
	}
	if !s.inside(resolved) {
		return "", ErrInvalidPath
	}
	if s.hitsReserved(resolved) {
		return "", fmt.Errorf("%w: reserved folder", ErrNotFound)
	}
	return resolved, nil
}

// hitsReserved reports whether resolved (absolute, inside the base root)
// lies in one of the base source's reserved folders, however it was
// spelled: the first component is compared case-insensitively and, when
// the reserved folder exists, by identity (os.SameFile), which also catches
// 8.3 short names and Unicode-normalised aliases.
func (s *Source) hitsReserved(resolved string) bool {
	base := s.baseRoot()
	rel, err := filepath.Rel(base, resolved)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}
	first := rel
	if i := strings.IndexByte(rel, filepath.Separator); i >= 0 {
		first = rel[:i]
	}
	if Reserved(first) {
		return true
	}
	fi, err := os.Lstat(filepath.Join(base, first))
	if err != nil {
		return false
	}
	for _, name := range []string{TrashDir, UploadsDir} {
		if ri, err := os.Lstat(filepath.Join(base, name)); err == nil && os.SameFile(fi, ri) {
			return true
		}
	}
	return false
}

// ResolveNoFollow is like Resolve but does not follow a symlink in the final
// component: the parent chain is fully resolved and confined, then the last
// component is re-attached. Delete and Move use it so that acting on a
// symlink affects the link itself, not its target (a dangling link can
// therefore still be deleted).
func (s *Source) ResolveNoFollow(rel string) (string, error) {
	c, err := Clean(rel)
	if err != nil {
		return "", err
	}
	if c == "" {
		return s.Root, nil
	}
	parentAbs, err := s.Resolve(path.Dir(c))
	if err != nil {
		return "", err
	}
	abs := filepath.Join(parentAbs, path.Base(c))
	if !s.inside(abs) || s.hitsReserved(abs) {
		return "", ErrInvalidPath
	}
	return abs, nil
}

// inside reports whether abs is Root or below it. abs must be clean.
func (s *Source) inside(abs string) bool {
	if abs == s.Root {
		return true
	}
	root := s.Root
	if !strings.HasSuffix(root, string(filepath.Separator)) {
		root += string(filepath.Separator)
	}
	return strings.HasPrefix(abs, root)
}

// evalDeepest resolves symlinks for the longest existing prefix of p and
// re-attaches the non-existing tail. For p itself existing this is just
// filepath.EvalSymlinks.
func evalDeepest(p string) (string, error) {
	tail := ""
	cur := filepath.Clean(p)
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			if tail == "" {
				return resolved, nil
			}
			return filepath.Join(resolved, tail), nil
		}
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return "", err
		}
		// If cur itself exists (lstat) but cannot be resolved, it is a
		// dangling symlink or a link chain through a missing target. Such a
		// path must not be treated as a literal name: creating through it
		// would write wherever the link points once the target appears.
		if _, lerr := os.Lstat(cur); lerr == nil {
			return "", fmt.Errorf("%w: unresolvable symlink", ErrNotFound)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err // reached the filesystem root without success
		}
		base := filepath.Base(cur)
		if tail == "" {
			tail = base
		} else {
			tail = filepath.Join(base, tail)
		}
		cur = parent
	}
}

// ValidName checks the final path component used by POST/PUT/PATCH:
// non-empty, not "." or "..", no "/", "\", NUL or control characters.
func ValidName(name string) error {
	if name == "" || name == "." || name == ".." {
		return ErrInvalidName
	}
	if err := validSegment(name); err != nil {
		return ErrInvalidName
	}
	if Reserved(name) {
		return fmt.Errorf("%w: %s is reserved", ErrInvalidName, name)
	}
	return nil
}

// relOf converts an absolute path under Root back into the slash-separated
// relative form used by the API.
func (s *Source) relOf(abs string) string {
	rel, err := filepath.Rel(s.Root, abs)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

// mapOSError converts common filesystem errors to the package sentinels.
func mapOSError(err error) error {
	switch {
	case err == nil:
		return nil
	// Both errors stay in the chain (%w twice) so callers can detect the OS
	// cause (e.g. fs.ErrPermission) and strip server paths from messages.
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, syscall.ENOTDIR):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, fs.ErrExist):
		return fmt.Errorf("%w: %w", ErrExists, err)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%w: %w", ErrForbidden, err)
	case errors.Is(err, syscall.EISDIR):
		return fmt.Errorf("%w: %w", ErrIsDir, err)
	}
	return err
}
