package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStatAndList(t *testing.T) {
	s, _, _ := newTestSource(t)
	s.HasPreview = func(m string) bool { return m == "image/png" }

	e, _, err := s.Stat("")
	if err != nil {
		t.Fatal(err)
	}
	if !e.IsDir || e.Name != "Test" || e.Path != "" || e.Mime != MimeDir || e.IsHidden {
		t.Errorf("root stat: %+v", e)
	}

	e, _, err = s.Stat("docs/readme.md")
	if err != nil {
		t.Fatal(err)
	}
	if e.IsDir || e.Name != "readme.md" || e.Path != "docs/readme.md" || e.Mime != "text/markdown" || e.Ext != "md" || e.Size != 5 {
		t.Errorf("file stat: %+v", e)
	}
	if _, _, err := s.Stat("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
	if _, _, err := s.Stat("file.txt/child"); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound for child of file, got %v", err)
	}

	l, err := s.List("")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Entry{}
	for _, it := range l.Items {
		byName[it.Name] = it
	}
	if h, ok := byName[".hidden.txt"]; !ok || !h.IsHidden {
		t.Errorf("hidden file should be listed with isHidden: %+v", h)
	}
	if d, ok := byName["docs"]; !ok || !d.IsDir || d.ItemCount == nil || *d.ItemCount != 2 {
		t.Errorf("docs dir entry wrong: %+v", d)
	}
	if li, ok := byName["link-in"]; !ok || !li.IsDir {
		t.Errorf("symlink to dir should list as dir: %+v", li)
	}
	if _, ok := byName["dangling"]; !ok {
		t.Error("dangling symlink should still be listed")
	}
	if f := byName["file.txt"]; f.Path != "file.txt" || f.Mime != "text/plain" {
		t.Errorf("file.txt entry wrong: %+v", f)
	}
	if _, err := s.List("file.txt"); !errors.Is(err, ErrNotDir) {
		t.Errorf("want ErrNotDir, got %v", err)
	}

	l, err = s.List("docs")
	if err != nil {
		t.Fatal(err)
	}
	if l.Path != "docs" || l.Name != "docs" || len(l.Items) != 2 {
		t.Errorf("docs listing wrong: %+v", l.Entry)
	}
	for _, it := range l.Items {
		if !strings.HasPrefix(it.Path, "docs/") {
			t.Errorf("child path should be prefixed: %q", it.Path)
		}
	}
	empty := filepath.Join(s.Root, "empty")
	os.Mkdir(empty, 0o755)
	l, _ = s.List("empty")
	if l.Items == nil || len(l.Items) != 0 {
		t.Errorf("empty dir should have non-nil empty items: %#v", l.Items)
	}
}

func TestMkdir(t *testing.T) {
	s, root, _ := newTestSource(t)
	rel, err := s.Mkdir("new/deep/dir")
	if err != nil || rel != "new/deep/dir" {
		t.Fatalf("Mkdir: %q, %v", rel, err)
	}
	if fi, err := os.Stat(filepath.Join(root, "new", "deep", "dir")); err != nil || !fi.IsDir() {
		t.Error("directory not created")
	}
	if _, err := s.Mkdir("new/deep/dir"); err != nil {
		t.Errorf("Mkdir on existing dir should succeed: %v", err)
	}
	if _, err := s.Mkdir("file.txt"); !errors.Is(err, ErrExists) {
		t.Errorf("Mkdir over file: want ErrExists, got %v", err)
	}
	if _, err := s.Mkdir("../x"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("want ErrInvalidPath, got %v", err)
	}
	if _, err := s.Mkdir("link-out/x"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("want ErrInvalidPath via symlink, got %v", err)
	}
	if _, err := s.Mkdir("bad\\name"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("want ErrInvalidPath (backslash is rejected in every segment), got %v", err)
	}
	s.ReadOnly = true
	if _, err := s.Mkdir("ro"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("want ErrReadOnly, got %v", err)
	}
}

func TestWriteFile(t *testing.T) {
	s, root, _ := newTestSource(t)
	mod := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	created, err := s.WriteFile("docs/new.txt", strings.NewReader("content"), false, &mod)
	if err != nil || !created {
		t.Fatalf("WriteFile: created=%v err=%v", created, err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "docs", "new.txt"))
	if string(b) != "content" {
		t.Errorf("content = %q", b)
	}
	fi, _ := os.Stat(filepath.Join(root, "docs", "new.txt"))
	if !fi.ModTime().Equal(mod) {
		t.Errorf("mtime = %v, want %v", fi.ModTime(), mod)
	}
	// No overwrite -> ErrExists.
	if _, err := s.WriteFile("docs/new.txt", strings.NewReader("x"), false, nil); !errors.Is(err, ErrExists) {
		t.Errorf("want ErrExists, got %v", err)
	}
	created, err = s.WriteFile("docs/new.txt", strings.NewReader("replaced"), true, nil)
	if err != nil || created {
		t.Fatalf("overwrite: created=%v err=%v", created, err)
	}
	b, _ = os.ReadFile(filepath.Join(root, "docs", "new.txt"))
	if string(b) != "replaced" {
		t.Errorf("content = %q", b)
	}
	// No temp files left behind.
	entries, _ := os.ReadDir(filepath.Join(root, "docs"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".foldstow-upload-") {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
	if _, err := s.WriteFile("docs", strings.NewReader("x"), true, nil); !errors.Is(err, ErrExists) {
		t.Errorf("writing over a dir: want ErrExists, got %v", err)
	}
	if _, err := s.WriteFile("missing-dir/x.txt", strings.NewReader("x"), false, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing parent: want ErrNotFound, got %v", err)
	}
	if _, err := s.WriteFile("", strings.NewReader("x"), false, nil); !errors.Is(err, ErrInvalidName) {
		t.Errorf("writing root: want ErrInvalidName, got %v", err)
	}
	if _, err := s.WriteFile("link-out/evil.txt", strings.NewReader("x"), false, nil); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("want ErrInvalidPath, got %v", err)
	}
	s.ReadOnly = true
	if _, err := s.WriteFile("x.txt", strings.NewReader("x"), false, nil); !errors.Is(err, ErrReadOnly) {
		t.Errorf("want ErrReadOnly, got %v", err)
	}
}

func TestMoveAndCopy(t *testing.T) {
	s, root, _ := newTestSource(t)
	rel, err := s.Move("file.txt", "docs/renamed.txt", false)
	if err != nil || rel != "docs/renamed.txt" {
		t.Fatalf("Move: %q %v", rel, err)
	}
	if _, err := os.Stat(filepath.Join(root, "file.txt")); !os.IsNotExist(err) {
		t.Error("source still exists after move")
	}
	if _, err := s.Move("docs/renamed.txt", "docs/readme.md", false); !errors.Is(err, ErrExists) {
		t.Errorf("want ErrExists, got %v", err)
	}
	if _, err := s.Move("docs/renamed.txt", "docs/readme.md", true); err != nil {
		t.Errorf("overwrite move failed: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "docs", "readme.md"))
	if string(b) != "hello" {
		t.Errorf("overwritten content = %q", b)
	}
	if _, err := s.Move("docs", "docs/sub/docs", false); !errors.Is(err, ErrBadRequest) {
		t.Errorf("move into itself: want ErrBadRequest, got %v", err)
	}
	if _, err := s.Move("docs", "docs", false); !errors.Is(err, ErrBadRequest) {
		t.Errorf("move onto itself: want ErrBadRequest, got %v", err)
	}
	if _, err := s.Move("", "x", false); !errors.Is(err, ErrForbidden) {
		t.Errorf("move root: want ErrForbidden, got %v", err)
	}
	if _, err := s.Move("docs", "", false); !errors.Is(err, ErrInvalidName) {
		t.Errorf("move to root: want ErrInvalidName, got %v", err)
	}
	if _, err := s.Move("nope", "x", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
	if _, err := s.Move("docs", "link-out/docs", false); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("want ErrInvalidPath, got %v", err)
	}
	if _, err := s.Move("docs", "missing/docs", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing dest parent: want ErrNotFound, got %v", err)
	}

	// Directory move.
	if _, err := s.Move("docs", "archive", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "archive", "sub", "deep.txt")); err != nil {
		t.Error("moved tree incomplete")
	}

	// Copy tree.
	rel, err = s.Copy("archive", "archive-copy", false)
	if err != nil || rel != "archive-copy" {
		t.Fatalf("Copy: %q %v", rel, err)
	}
	for _, p := range []string{"readme.md", "sub/deep.txt"} {
		if _, err := os.Stat(filepath.Join(root, "archive-copy", p)); err != nil {
			t.Errorf("copy missing %s", p)
		}
		if _, err := os.Stat(filepath.Join(root, "archive", p)); err != nil {
			t.Errorf("original missing %s after copy", p)
		}
	}
	if _, err := s.Copy("archive", "archive-copy", false); !errors.Is(err, ErrExists) {
		t.Errorf("want ErrExists, got %v", err)
	}
	if _, err := s.Copy("archive", "archive/inner", false); !errors.Is(err, ErrBadRequest) {
		t.Errorf("copy into itself: want ErrBadRequest, got %v", err)
	}
	// Copy single file with overwrite.
	if _, err := s.Copy("archive/readme.md", "archive-copy/sub/deep.txt", true); err != nil {
		t.Errorf("file copy overwrite: %v", err)
	}
	s.ReadOnly = true
	if _, err := s.Copy("archive", "z", false); !errors.Is(err, ErrReadOnly) {
		t.Errorf("want ErrReadOnly, got %v", err)
	}
}

// Overwriting an ancestor of the source used to remove the destination
// first, and the source with it.
func TestMoveCopyOntoAncestor(t *testing.T) {
	ops := map[string]func(*Source, string, string, bool) (string, error){
		"move": (*Source).Move,
		"copy": (*Source).Copy,
	}
	for name, op := range ops {
		root := t.TempDir()
		keep := filepath.Join(root, "a", "b", "keep.txt")
		sibling := filepath.Join(root, "a", "other.txt")
		if err := os.MkdirAll(filepath.Dir(keep), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{keep, sibling} {
			if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		s, err := New("s", "S", root, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, src := range []string{"a/b", "a/b/keep.txt"} {
			if _, err := op(s, src, "a", true); !errors.Is(err, ErrBadRequest) {
				t.Errorf("%s %s onto ancestor: want ErrBadRequest, got %v", name, src, err)
			}
		}
		for _, p := range []string{keep, sibling} {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("%s onto ancestor destroyed %s: %v", name, p, err)
			}
		}
	}
}

func TestDelete(t *testing.T) {
	s, root, outside := newTestSource(t)
	if err := s.Delete(""); !errors.Is(err, ErrForbidden) {
		t.Errorf("delete root: want ErrForbidden, got %v", err)
	}
	if err := s.Delete("."); !errors.Is(err, ErrForbidden) {
		t.Errorf("delete root via '.': want ErrForbidden, got %v", err)
	}
	if err := s.Delete("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
	if err := s.Delete("link-out/secret.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("want ErrInvalidPath, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil {
		t.Fatal("outside file was deleted!")
	}
	if err := s.Delete("docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs")); !os.IsNotExist(err) {
		t.Error("docs still exists")
	}
	// Deleting a symlink that points outside removes the link itself; the
	// target is never touched (Delete does not follow the last component).
	if err := s.Delete("link-out"); err != nil {
		t.Errorf("delete outside symlink: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "link-out")); !os.IsNotExist(err) {
		t.Error("link should be gone")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("symlink target was removed")
	}
	// Deleting a symlink pointing inside removes the link, not the target.
	os.WriteFile(filepath.Join(root, "target.txt"), []byte("t"), 0o644)
	os.Symlink(filepath.Join(root, "target.txt"), filepath.Join(root, "link-target"))
	if err := s.Delete("link-target"); err != nil {
		t.Fatalf("delete inside symlink: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "link-target")); !os.IsNotExist(err) {
		t.Error("symlink itself should be gone")
	}
	if _, err := os.Stat(filepath.Join(root, "target.txt")); err != nil {
		t.Error("symlink target must survive deleting the link")
	}
	// Same for directories: link-in points at docs-moved... recreate docs.
	os.Mkdir(filepath.Join(root, "docs"), 0o755)
	if err := s.Delete("link-in"); err != nil {
		t.Fatalf("delete dir symlink: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs")); err != nil {
		t.Error("directory behind symlink must survive deleting the link")
	}
	s.ReadOnly = true
	if err := s.Delete("file.txt"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("want ErrReadOnly, got %v", err)
	}
}

func TestSearch(t *testing.T) {
	s, root, _ := newTestSource(t)
	os.MkdirAll(filepath.Join(root, ".git", "objects"), 0o755)
	os.WriteFile(filepath.Join(root, ".git", "readme-in-git.txt"), nil, 0o644)

	ctx := context.Background()
	res, trunc, err := s.Search(ctx, "", "README", 200, false)
	if err != nil {
		t.Fatal(err)
	}
	if trunc || len(res) != 1 || res[0].Path != "docs/readme.md" {
		t.Errorf("search: trunc=%v res=%+v", trunc, res)
	}
	// With hidden=true the .git dir is walked.
	res, _, _ = s.Search(ctx, "", "readme", 200, true)
	if len(res) != 2 {
		t.Errorf("hidden search: got %d results", len(res))
	}
	// Hidden file at top level is skipped without hidden=1.
	res, _, _ = s.Search(ctx, "", "hidden", 200, false)
	if len(res) != 0 {
		t.Errorf("hidden file should be skipped: %+v", res)
	}
	// Limit truncates.
	res, trunc, _ = s.Search(ctx, "", "", 2, false)
	if !trunc || len(res) != 2 {
		t.Errorf("limit: trunc=%v len=%d", trunc, len(res))
	}
	// Scoped to a sub path.
	res, _, _ = s.Search(ctx, "docs", "deep", 10, false)
	if len(res) != 1 || res[0].Path != "docs/sub/deep.txt" {
		t.Errorf("scoped search: %+v", res)
	}
	// Cancelled context truncates.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	_, trunc, err = s.Search(cctx, "", "", 100, false)
	if err != nil || !trunc {
		t.Errorf("cancelled: trunc=%v err=%v", trunc, err)
	}
	if _, _, err := s.Search(ctx, "file.txt", "x", 10, false); !errors.Is(err, ErrNotDir) {
		t.Errorf("want ErrNotDir, got %v", err)
	}
	if _, _, err := s.Search(ctx, "link-out", "x", 10, false); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("want ErrInvalidPath, got %v", err)
	}
}

func TestUsage(t *testing.T) {
	s, _, _ := newTestSource(t)
	u := s.Usage()
	if u.Total == 0 || u.Total < u.Used || u.Total < u.Free {
		t.Errorf("implausible usage: %+v", u)
	}
}
