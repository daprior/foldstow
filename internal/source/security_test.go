package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// C2/C5: every segment is validated; reserved names match case-insensitively.
func TestCleanRejectsBadSegments(t *testing.T) {
	bad := []string{
		`x\..\.foldstow-trash\id\meta.json`, // backslash traversal (Windows)
		`..\..\evil`, `a\b`, "a/b\\c",
		"ctl\x01char", "tab\tname", "del\x7f", "nul\x00",
	}
	for _, in := range bad {
		if _, err := Clean(in); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Clean(%q) = %v, want ErrInvalidPath", in, err)
		}
	}
	reserved := []string{
		".FOLDSTOW-TRASH", ".Foldstow-Trash/x", ".foldstow-trash.", ".foldstow-trash ", ".FOLDSTOW-UPLOADS/a.part", ".foldstow-uploads..",
	}
	for _, in := range reserved {
		if _, err := Clean(in); !errors.Is(err, ErrNotFound) {
			t.Errorf("Clean(%q) = %v, want ErrNotFound (reserved)", in, err)
		}
	}
	for _, name := range []string{".FOLDSTOW-TRASH", ".foldstow-uploads.", `a\b`, "x\x1fy"} {
		if err := ValidName(name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("ValidName(%q) = %v, want ErrInvalidName", name, err)
		}
	}
	// Ordinary names with dots and unicode remain fine.
	for _, ok := range []string{"Ø-tur 2026.md", ".hidden", "a.b.c", "trailing.", "x:y"} {
		if runtime.GOOS == "windows" && strings.Contains(ok, ":") {
			continue
		}
		if _, err := Clean(ok); err != nil {
			t.Errorf("Clean(%q) = %v, want ok", ok, err)
		}
	}
}

// C2: an alias of the reserved folder on a case-insensitive filesystem is
// caught by identity on the resolved path, not only by spelling.
func TestResolveRejectsReservedAliases(t *testing.T) {
	s, root, _ := newTestSource(t)
	os.MkdirAll(filepath.Join(root, TrashDir, "01X"), 0o700)
	os.WriteFile(filepath.Join(root, TrashDir, "01X", "meta.json"), []byte("{}"), 0o600)
	// A symlink with an innocent name pointing at the trash folder.
	os.Symlink(filepath.Join(root, TrashDir), filepath.Join(root, "innocent"))
	for _, p := range []string{"innocent", "innocent/01X/meta.json", ".FOLDSTOW-TRASH/01X/meta.json", ".foldstow-trash./01X"} {
		if _, err := s.Resolve(p); !errors.Is(err, ErrNotFound) {
			t.Errorf("Resolve(%q) = %v, want ErrNotFound", p, err)
		}
	}
	// Acting on the link itself (delete) is fine; anything beneath it is not.
	for _, p := range []string{"innocent/01X", "innocent/01X/meta.json", ".FOLDSTOW-TRASH/01X"} {
		if _, err := s.ResolveNoFollow(p); err == nil {
			t.Errorf("ResolveNoFollow(%q) should fail", p)
		}
	}
	if _, _, err := s.Stat("innocent"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Stat(innocent) = %v", err)
	}
	// The same through a derived (scoped) view: a link inside the view that
	// points at the base's trash.
	os.MkdirAll(filepath.Join(root, "Users", "anna"), 0o755)
	os.Symlink(filepath.Join(root, TrashDir), filepath.Join(root, "Users", "anna", "lnk"))
	view := s.Derive(filepath.Join(root, "Users", "anna"), false)
	if _, err := view.Resolve("lnk/01X/meta.json"); err == nil {
		t.Error("scoped view must not reach the base trash through a symlink")
	}
	if view.Staging() != filepath.Join(root, UploadsDir) {
		t.Errorf("derived staging = %q", view.Staging())
	}
}

// C1: dangling symlinks are not literal paths, and relocated/copied links
// are refused.
func TestSymlinkRules(t *testing.T) {
	s, root, outside := newTestSource(t)
	// Dangling link: not resolvable, not creatable through, but deletable.
	if _, err := s.Resolve("dangling"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(dangling) = %v, want ErrNotFound", err)
	}
	if _, err := s.Resolve("dangling/child"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(dangling/child) = %v, want ErrNotFound", err)
	}
	if _, err := s.WriteFile("dangling", strings.NewReader("x"), false, nil); err == nil {
		t.Error("writing through a dangling link must fail")
	}
	if _, err := s.Mkdir("dangling/sub"); err == nil {
		t.Error("mkdir through a dangling link must fail")
	}
	if err := s.Delete("dangling"); err != nil {
		t.Errorf("deleting a dangling link should work: %v", err)
	}
	// A dangling link whose target later appears outside: after the target
	// exists the link resolves outside and is rejected either way.
	os.Symlink(filepath.Join(outside, "later.txt"), filepath.Join(root, "later"))
	if _, err := s.Resolve("later"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(later) before target = %v", err)
	}
	os.WriteFile(filepath.Join(outside, "later.txt"), []byte("x"), 0o644)
	if _, err := s.Resolve("later"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("Resolve(later) after target = %v", err)
	}
	// Moving or copying a symlink is refused; the link stays put.
	os.Symlink(filepath.Join(root, "docs"), filepath.Join(root, "link-docs"))
	if _, err := s.Move("link-docs", "moved-link", false); !errors.Is(err, ErrBadRequest) {
		t.Errorf("Move(symlink) = %v, want ErrBadRequest", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "link-docs")); err != nil {
		t.Error("link must not have been moved")
	}
	if _, err := s.Copy("link-docs", "copied-link", false); !errors.Is(err, ErrBadRequest) {
		t.Errorf("Copy(symlink) = %v, want ErrBadRequest", err)
	}
	// Copying a tree skips the links inside it.
	os.MkdirAll(filepath.Join(root, "tree"), 0o755)
	os.WriteFile(filepath.Join(root, "tree", "f.txt"), []byte("f"), 0o644)
	os.Symlink("../../outside", filepath.Join(root, "tree", "escape"))
	if _, err := s.Copy("tree", "tree-copy", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "tree-copy", "escape")); !os.IsNotExist(err) {
		t.Error("symlink inside a copied tree must be skipped")
	}
	if _, err := os.Stat(filepath.Join(root, "tree-copy", "f.txt")); err != nil {
		t.Error("regular files must still be copied")
	}
	// A relative symlink planted in a scoped view that points at a sibling
	// user's folder is rejected by the view even though the base accepts it.
	os.MkdirAll(filepath.Join(root, "Users", "anna", "sub"), 0o755)
	os.MkdirAll(filepath.Join(root, "Users", "bob"), 0o755)
	os.WriteFile(filepath.Join(root, "Users", "bob", "secret.txt"), []byte("bob"), 0o644)
	os.Symlink("../../bob", filepath.Join(root, "Users", "anna", "sub", "lnk"))
	view := s.Derive(filepath.Join(root, "Users", "anna"), false)
	if _, err := s.Resolve("Users/anna/sub/lnk/secret.txt"); err != nil {
		t.Fatalf("base resolves the link (expected, admins may): %v", err)
	}
	if _, err := view.Resolve("sub/lnk/secret.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("view.Resolve through sibling link = %v, want ErrInvalidPath", err)
	}
	if _, err := view.Resolve("sub/lnk/new.bin"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("view.Resolve new file through sibling link = %v, want ErrInvalidPath", err)
	}
	if _, err := view.WriteFile("sub/lnk/secret.txt", strings.NewReader("pwned"), true, nil); err == nil {
		t.Error("write through the sibling link must fail")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "Users", "bob", "secret.txt")); string(b) != "bob" {
		t.Error("bob's file was modified")
	}
}

// S6: PUT stages in the hidden uploads folder, never a visible temp file.
func TestWriteFileStagesHidden(t *testing.T) {
	s, root, _ := newTestSource(t)
	if _, err := s.WriteFile("docs/new.txt", strings.NewReader("data"), false, nil); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(root, "docs"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".foldstow") || strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temp file visible in destination: %s", e.Name())
		}
	}
	if fi, err := os.Stat(filepath.Join(root, UploadsDir)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("staging dir missing or wrong mode: %v %v", err, fi)
	}
	left, _ := os.ReadDir(filepath.Join(root, UploadsDir))
	if len(left) != 0 {
		t.Errorf("staging leftovers: %v", left)
	}
	l, _ := s.List("")
	for _, it := range l.Items {
		if it.Name == UploadsDir {
			t.Error("staging dir listed")
		}
	}
	if res, _, _ := s.Search(context.Background(), "", "tmp", 10, true); len(res) != 0 {
		t.Errorf("staging searchable: %v", res)
	}
}
