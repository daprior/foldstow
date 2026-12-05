package trash

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/daprior/foldstow/internal/source"
)

func newSrc(t *testing.T) (*source.Source, string) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "Documents", "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "Documents", "Report.pdf"), []byte("pdf-bytes"), 0o644)
	os.WriteFile(filepath.Join(root, "Documents", "sub", "deep.txt"), []byte("deep"), 0o644)
	s, err := source.New("d", "D", root, false)
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Root
}

func TestIDs(t *testing.T) {
	a := NewID(time.UnixMilli(1000))
	b := NewID(time.UnixMilli(2000))
	if len(a) != 26 || !ValidID(a) || !(a < b) {
		t.Errorf("ids: %s %s", a, b)
	}
	for _, bad := range []string{"", "..", "../x", "01X", "abcdefghijklmnopqrstuvwxyz", a + "/"} {
		if ValidID(bad) {
			t.Errorf("ValidID(%q) should be false", bad)
		}
	}
}

func TestMoveListRestoreRemove(t *testing.T) {
	s, root := newSrc(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)

	abs, _ := s.ResolveNoFollow("Documents/Report.pdf")
	m, err := Move(s, abs, "Documents/Report.pdf", 7, now)
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "Report.pdf" || m.IsDir || m.Size != 9 || m.DeletedBy != 7 || !m.DeletedAt.Equal(now) || !ValidID(m.ID) {
		t.Errorf("meta = %+v", m)
	}
	if _, err := os.Stat(abs); !os.IsNotExist(err) {
		t.Error("original still present")
	}
	if b, _ := os.ReadFile(filepath.Join(root, source.TrashDir, m.ID, "item")); string(b) != "pdf-bytes" {
		t.Error("item content wrong")
	}
	// Folder with size.
	dabs, _ := s.ResolveNoFollow("Documents")
	dm, err := Move(s, dabs, "Documents", 7, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !dm.IsDir || dm.Size != 4 {
		t.Errorf("dir meta = %+v", dm)
	}
	// The trash never shows up through the source.
	if l, _ := s.List(""); len(l.Items) != 0 {
		t.Errorf("trash visible: %+v", l.Items)
	}
	// Moving the root or something outside is refused.
	if _, err := Move(s, root, "", 1, now); !errors.Is(err, source.ErrInvalidPath) {
		t.Errorf("move root: %v", err)
	}
	if _, err := Move(s, filepath.Dir(root), "", 1, now); !errors.Is(err, source.ErrInvalidPath) {
		t.Errorf("move outside: %v", err)
	}

	items, err := List(s)
	if err != nil || len(items) != 2 || items[0].ID != dm.ID || items[1].ID != m.ID {
		t.Fatalf("list = %v %v (newest first expected)", items, err)
	}
	got, err := Get(s, m.ID)
	if err != nil || got.OriginalPath != "Documents/Report.pdf" {
		t.Errorf("get = %+v %v", got, err)
	}
	if _, err := Get(s, "../etc"); !errors.Is(err, ErrBadID) {
		t.Errorf("bad id: %v", err)
	}
	if _, err := Get(s, NewID(now)); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing id: %v", err)
	}

	// Restore the file: parent "Documents" is gone (trashed) and is recreated.
	tabs, trel, err := RestoreTarget(s, m.OriginalPath, m.IsDir)
	if err != nil || trel != "Documents/Report.pdf" {
		t.Fatalf("target = %q %v", trel, err)
	}
	if err := Restore(s, m.ID, tabs); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "Documents", "Report.pdf")); string(b) != "pdf-bytes" {
		t.Error("restored content wrong")
	}
	if _, err := Get(s, m.ID); !errors.Is(err, ErrNotFound) {
		t.Error("trash entry should be gone after restore")
	}
	// Restoring the folder now collides with the recreated Documents → suffix.
	tabs, trel, err = RestoreTarget(s, dm.OriginalPath, dm.IsDir)
	if err != nil || trel != "Documents (restored)" {
		t.Fatalf("dir target = %q %v", trel, err)
	}
	if err := Restore(s, dm.ID, tabs); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "Documents (restored)", "sub", "deep.txt")); err != nil {
		t.Error("restored tree incomplete")
	}
	// File suffix goes before the extension, and counts up.
	abs, _ = s.ResolveNoFollow("Documents/Report.pdf")
	m2, _ := Move(s, abs, "Documents/Report.pdf", 7, now)
	os.WriteFile(filepath.Join(root, "Documents", "Report.pdf"), []byte("new"), 0o644)
	os.WriteFile(filepath.Join(root, "Documents", "Report (restored).pdf"), []byte("x"), 0o644)
	_, trel, _ = RestoreTarget(s, m2.OriginalPath, m2.IsDir)
	if trel != "Documents/Report (restored 2).pdf" {
		t.Errorf("suffix target = %q", trel)
	}
	// Restore target outside the source is refused.
	if err := Restore(s, m2.ID, filepath.Join(filepath.Dir(root), "escape")); !errors.Is(err, source.ErrInvalidPath) {
		t.Errorf("restore outside: %v", err)
	}
	// Original path pointing into the trash itself is refused.
	if _, _, err := RestoreTarget(s, source.TrashDir+"/x", false); !errors.Is(err, source.ErrNotFound) {
		t.Errorf("restore into trash: %v", err)
	}
	// Remove.
	if err := Remove(s, m2.ID); err != nil {
		t.Fatal(err)
	}
	if err := Remove(s, m2.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove twice: %v", err)
	}
	if err := Remove(s, "nope"); !errors.Is(err, ErrBadID) {
		t.Errorf("remove bad id: %v", err)
	}
}

func TestPurge(t *testing.T) {
	s, root := newSrc(t)
	abs, _ := s.ResolveNoFollow("Documents/Report.pdf")
	old, _ := Move(s, abs, "Documents/Report.pdf", 1, time.Now().Add(-48*time.Hour))
	abs, _ = s.ResolveNoFollow("Documents/sub")
	fresh, _ := Move(s, abs, "Documents/sub", 1, time.Now())
	n, err := Purge(s, time.Now().Add(-24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("purge = %d %v", n, err)
	}
	if _, err := Get(s, old.ID); !errors.Is(err, ErrNotFound) {
		t.Error("old item should be purged")
	}
	if _, err := Get(s, fresh.ID); err != nil {
		t.Error("fresh item should remain")
	}
	// A stray non-id folder in the trash dir is ignored.
	os.MkdirAll(filepath.Join(root, source.TrashDir, "junk"), 0o755)
	items, _ := List(s)
	if len(items) != 1 {
		t.Errorf("list with junk = %v", items)
	}
	// RunPurger runs once at start and stops on ctx.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		RunPurger(ctx, []*source.Source{s}, time.Nanosecond, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	if items, _ := List(s); len(items) != 0 {
		t.Errorf("purger should have removed everything: %v", items)
	}
}
