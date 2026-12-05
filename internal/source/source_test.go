package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newTestSource builds a root with this layout:
//
//	root/
//	  docs/readme.md
//	  docs/sub/deep.txt
//	  file.txt
//	  link-out        -> <outside dir>
//	  link-in         -> docs
//	  link-file-out   -> <outside>/secret.txt
//	  dangling        -> /nonexistent/xyz
//	  .hidden.txt
//
// outside/secret.txt exists and is not inside root.
func newTestSource(t testing.TB) (*Source, string, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "docs", "sub"), 0o755))
	must(os.MkdirAll(outside, 0o755))
	must(os.WriteFile(filepath.Join(root, "docs", "readme.md"), []byte("# hi\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "docs", "sub", "deep.txt"), []byte("deep"), 0o644))
	must(os.WriteFile(filepath.Join(root, "file.txt"), []byte("hello"), 0o644))
	must(os.WriteFile(filepath.Join(root, ".hidden.txt"), []byte("shh"), 0o644))
	must(os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644))
	must(os.Symlink(outside, filepath.Join(root, "link-out")))
	must(os.Symlink(filepath.Join(root, "docs"), filepath.Join(root, "link-in")))
	must(os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link-file-out")))
	must(os.Symlink("/nonexistent/xyz", filepath.Join(root, "dangling")))

	s, err := New("test", "Test", root, false)
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Root, outside
}

func TestNew(t *testing.T) {
	dir := t.TempDir()
	if _, err := New("x", "X", filepath.Join(dir, "missing"), false); err == nil {
		t.Error("expected error for missing root")
	}
	f := filepath.Join(dir, "file")
	os.WriteFile(f, nil, 0o644)
	if _, err := New("x", "X", f, false); err == nil {
		t.Error("expected error for file root")
	}
	// Root given via a symlink is resolved.
	os.Mkdir(filepath.Join(dir, "real"), 0o755)
	os.Symlink(filepath.Join(dir, "real"), filepath.Join(dir, "alias"))
	s, err := New("x", "X", filepath.Join(dir, "alias"), false)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(filepath.Join(dir, "real"))
	if s.Root != real {
		t.Errorf("Root = %q, want %q", s.Root, real)
	}
}

func TestResolve(t *testing.T) {
	s, root, _ := newTestSource(t)
	j := func(parts ...string) string { return filepath.Join(append([]string{root}, parts...)...) }

	tests := []struct {
		name    string
		rel     string
		want    string // "" means expect error
		wantErr error
	}{
		{"root empty", "", root, nil},
		{"root dot", ".", root, nil},
		{"root slash-dot", "./", root, nil},
		{"simple file", "file.txt", j("file.txt"), nil},
		{"nested", "docs/readme.md", j("docs", "readme.md"), nil},
		{"trailing slash", "docs/", j("docs"), nil},
		{"double slash", "docs//sub", j("docs", "sub"), nil},
		{"dot segments", "docs/./sub/./deep.txt", j("docs", "sub", "deep.txt"), nil},
		{"nonexistent file", "docs/new.txt", j("docs", "new.txt"), nil},
		{"nonexistent deep", "a/b/c/d.txt", j("a", "b", "c", "d.txt"), nil},
		{"hidden", ".hidden.txt", j(".hidden.txt"), nil},
		{"unicode", "Ø-tur 2026.md", j("Ø-tur 2026.md"), nil},
		{"symlink inside ok", "link-in/readme.md", j("docs", "readme.md"), nil},
		{"symlink inside new file", "link-in/new.txt", j("docs", "new.txt"), nil},
		{"file as dir", "file.txt/child", j("file.txt", "child"), nil},

		{"dotdot plain", "..", "", ErrInvalidPath},
		{"dotdot leading", "../etc/passwd", "", ErrInvalidPath},
		{"dotdot middle", "docs/../../etc", "", ErrInvalidPath},
		{"dotdot that would cancel", "docs/../file.txt", "", ErrInvalidPath},
		{"dotdot trailing", "docs/..", "", ErrInvalidPath},
		{"absolute", "/etc/passwd", "", ErrInvalidPath},
		{"absolute root", "/", "", ErrInvalidPath},
		{"nul", "file\x00.txt", "", ErrInvalidPath},
		{"symlink out dir", "link-out", "", ErrInvalidPath},
		{"symlink out file via dir", "link-out/secret.txt", "", ErrInvalidPath},
		{"symlink out new file via dir", "link-out/new.txt", "", ErrInvalidPath},
		{"symlink out file", "link-file-out", "", ErrInvalidPath},
		{"symlink out deep nonexistent", "link-out/a/b/c", "", ErrInvalidPath},
		{"dangling symlink", "dangling", "", ErrNotFound},
		{"dangling symlink child", "dangling/x", "", ErrNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.Resolve(tc.rel)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Resolve(%q) = %q, %v; want error %v", tc.rel, got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve(%q) error: %v", tc.rel, err)
			}
			if got != tc.want {
				t.Errorf("Resolve(%q) = %q, want %q", tc.rel, got, tc.want)
			}
			if !s.inside(got) {
				t.Errorf("Resolve(%q) = %q is outside root %q", tc.rel, got, root)
			}
		})
	}
}

// A sibling directory whose name shares a prefix with the root must not be
// accepted (the classic strings.HasPrefix bug).
func TestResolvePrefixSibling(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "data")
	sibling := filepath.Join(base, "data2")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(sibling, 0o755)
	os.WriteFile(filepath.Join(sibling, "x.txt"), []byte("x"), 0o644)
	os.Symlink(sibling, filepath.Join(root, "link"))
	s, err := New("d", "D", root, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Resolve("link/x.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("expected ErrInvalidPath, got %q, %v", got, err)
	}
}

func TestClean(t *testing.T) {
	cases := map[string]string{
		"":             "",
		".":            "",
		"./":           "",
		"a":            "a",
		"a/":           "a",
		"a//b":         "a/b",
		"./a/./b":      "a/b",
		"a/b/c":        "a/b/c",
		"with space/ø": "with space/ø",
		"a/./b/":       "a/b",
	}
	for in, want := range cases {
		got, err := Clean(in)
		if err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"..", "../a", "a/..", "a/../b", "/a", "a\x00b", "/"} {
		if _, err := Clean(bad); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Clean(%q) expected ErrInvalidPath, got %v", bad, err)
		}
	}
	for _, hidden := range []string{".foldstow-trash", ".foldstow-trash/", ".foldstow-trash/x/item", "./.foldstow-trash/a", ".foldstow-uploads", ".foldstow-uploads/abc.part"} {
		if _, err := Clean(hidden); !errors.Is(err, ErrNotFound) {
			t.Errorf("Clean(%q) expected ErrNotFound, got %v", hidden, err)
		}
	}
	// Deeper folders with the reserved name are not rejected by Clean.
	if _, err := Clean("docs/.foldstow-trash"); err != nil {
		t.Errorf("nested reserved name should pass Clean: %v", err)
	}
}

func TestTrashHidden(t *testing.T) {
	s, root, _ := newTestSource(t)
	os.MkdirAll(filepath.Join(root, TrashDir, "01X", "item"), 0o755)
	os.WriteFile(filepath.Join(root, TrashDir, "01X", "meta.json"), []byte("{}"), 0o644)
	if _, err := s.Resolve(TrashDir + "/01X/meta.json"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve into trash: want ErrNotFound, got %v", err)
	}
	if _, _, err := s.Stat(TrashDir); !errors.Is(err, ErrNotFound) {
		t.Errorf("Stat trash: want ErrNotFound, got %v", err)
	}
	l, _ := s.List("")
	for _, it := range l.Items {
		if it.Name == TrashDir {
			t.Error("trash listed")
		}
	}
	res, _, _ := s.Search(context.Background(), "", "meta", 10, true)
	if len(res) != 0 {
		t.Errorf("trash searchable: %+v", res)
	}
	if _, err := s.Mkdir(TrashDir); !errors.Is(err, ErrNotFound) {
		t.Errorf("mkdir trash at root: %v", err)
	}
	if err := ValidName(TrashDir); !errors.Is(err, ErrInvalidName) {
		t.Errorf("ValidName(trash) = %v", err)
	}
	if err := ValidName(UploadsDir); !errors.Is(err, ErrInvalidName) {
		t.Errorf("ValidName(uploads) = %v", err)
	}
	os.MkdirAll(filepath.Join(root, UploadsDir), 0o700)
	os.WriteFile(filepath.Join(root, UploadsDir, "abc.part"), []byte("partial"), 0o600)
	if _, _, err := s.Stat(UploadsDir + "/abc.part"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Stat upload part: want ErrNotFound, got %v", err)
	}
	l, _ = s.List("")
	for _, it := range l.Items {
		if it.Name == UploadsDir {
			t.Error("uploads folder listed")
		}
	}
	if res, _, _ := s.Search(context.Background(), "", "part", 10, true); len(res) != 0 {
		t.Errorf("upload part searchable: %+v", res)
	}
	if rel, ok := s.Rel(filepath.Join(root, "docs", "readme.md")); !ok || rel != "docs/readme.md" {
		t.Errorf("Rel = %q %v", rel, ok)
	}
	if _, ok := s.Rel(filepath.Dir(root)); ok {
		t.Error("Rel outside root should fail")
	}
	if rel, ok := s.Rel(root); !ok || rel != "" {
		t.Errorf("Rel(root) = %q %v", rel, ok)
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"a", "a b.txt", "Ø-tur 2026.md", ".hidden", "..."} {
		if err := ValidName(ok); err != nil {
			t.Errorf("ValidName(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", ".", "..", "a/b", "a\\b", "a\x00b"} {
		if err := ValidName(bad); !errors.Is(err, ErrInvalidName) {
			t.Errorf("ValidName(%q) = %v, want ErrInvalidName", bad, err)
		}
	}
}

func TestExtAndMime(t *testing.T) {
	cases := []struct{ name, ext, mime string }{
		{"photo.HEIC", "heic", "image/heic"},
		{"notes.md", "md", "text/markdown"},
		{"a.yaml", "yaml", "application/yaml"},
		{"main.go", "go", "text/x-go"},
		{"app.ts", "ts", "text/typescript"},
		{"app.tsx", "tsx", "text/tsx"},
		{"data.json", "json", "application/json"},
		{"data.csv", "csv", "text/csv"},
		{"movie.mkv", "mkv", "video/x-matroska"},
		{"movie.mov", "mov", "video/quicktime"},
		{"song.m4a", "m4a", "audio/mp4"},
		{"song.flac", "flac", "audio/flac"},
		{"logo.svg", "svg", "image/svg+xml"},
		{"pic.webp", "webp", "image/webp"},
		{"pic.avif", "avif", "image/avif"},
		{".bashrc", "", ""},
		{".secret.txt", "txt", "text/plain"},
		{"README", "", ""},
		{"archive.tar.gz", "gz", "application/gzip"},
	}
	for _, c := range cases {
		if got := Ext(c.name); got != c.ext {
			t.Errorf("Ext(%q) = %q, want %q", c.name, got, c.ext)
		}
		if got := MimeByExt(Ext(c.name)); got != c.mime {
			t.Errorf("MimeByExt(%q) = %q, want %q", c.name, got, c.mime)
		}
	}
}

func TestSniffMime(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "noext")
	os.WriteFile(png, []byte("\x89PNG\r\n\x1a\n0000IHDR"), 0o644)
	if got := DetectMime(png, "noext"); got != "image/png" {
		t.Errorf("sniffed %q, want image/png", got)
	}
	txt := filepath.Join(dir, "LICENSE")
	os.WriteFile(txt, []byte("Copyright (c) 2026\nPermission is hereby granted"), 0o644)
	if got := DetectMime(txt, "LICENSE"); got != "text/plain" {
		t.Errorf("sniffed %q, want text/plain", got)
	}
	empty := filepath.Join(dir, "empty")
	os.WriteFile(empty, nil, 0o644)
	if got := DetectMime(empty, "empty"); got != "application/octet-stream" {
		t.Errorf("sniffed %q, want application/octet-stream", got)
	}
}

// FuzzResolve asserts that whatever the input, a successful Resolve never
// returns a path outside the root, even with symlinks pointing outside.
func FuzzResolve(f *testing.F) {
	s, root, _ := newTestSource(f)
	seeds := []string{
		"", ".", "..", "/", "file.txt", "docs/readme.md", "../x", "docs/../..",
		"link-out", "link-out/secret.txt", "link-in/../link-out/secret.txt",
		"link-file-out", "dangling/x", "a\x00b", "//etc//passwd", "....//", "./link-out/./x",
		"%2e%2e/x", "..\\..\\x", "docs/sub/../../link-out/secret.txt", "\\", "C:\\x",
		strings.Repeat("a/", 100) + "x",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	rootPrefix := root + string(filepath.Separator)
	f.Fuzz(func(t *testing.T, rel string) {
		got, err := s.Resolve(rel)
		if err != nil {
			return
		}
		if got != root && !strings.HasPrefix(got, rootPrefix) {
			t.Fatalf("Resolve(%q) = %q escapes root %q", rel, got, root)
		}
		if got != filepath.Clean(got) {
			t.Fatalf("Resolve(%q) = %q is not clean", rel, got)
		}
		// The resolved path must not pass through any symlink that points
		// outside: re-evaluate its existing prefix and compare.
		again, err := evalDeepest(got)
		if err == nil && again != root && !strings.HasPrefix(again, rootPrefix) {
			t.Fatalf("Resolve(%q) = %q re-resolves outside root to %q", rel, got, again)
		}
	})
}
