package preview

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writePNG(t *testing.T, path string, w, h int) os.FileInfo {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	fi, _ := f.Stat()
	return fi
}

func TestThumbnail(t *testing.T) {
	dir := t.TempDir()
	g, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "big.png")
	info := writePNG(t, src, 400, 200)

	out, err := g.Thumbnail(context.Background(), src, "image/png", info, 128)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 128 || img.Bounds().Dy() != 64 {
		t.Errorf("thumb size = %v, want 128x64", img.Bounds())
	}

	// Cached: same path, no regeneration (mtime of cache file unchanged).
	fi1, _ := os.Stat(out)
	out2, err := g.Thumbnail(context.Background(), src, "image/png", info, 128)
	if err != nil || out2 != out {
		t.Fatalf("second call: %q %v", out2, err)
	}
	fi2, _ := os.Stat(out)
	if !fi1.ModTime().Equal(fi2.ModTime()) {
		t.Error("thumbnail was regenerated instead of served from cache")
	}

	// Different size -> different cache file.
	out3, _ := g.Thumbnail(context.Background(), src, "image/png", info, 256)
	if out3 == out {
		t.Error("size should be part of the cache key")
	}

	// Errors.
	if _, err := g.Thumbnail(context.Background(), src, "text/plain", info, 128); !errors.Is(err, ErrUnsupported) {
		t.Errorf("want ErrUnsupported, got %v", err)
	}
	if _, err := g.Thumbnail(context.Background(), src, "image/png", info, 100); !errors.Is(err, ErrBadSize) {
		t.Errorf("want ErrBadSize, got %v", err)
	}
	bad := filepath.Join(dir, "bad.png")
	os.WriteFile(bad, []byte("not an image"), 0o644)
	badInfo, _ := os.Stat(bad)
	if _, err := g.Thumbnail(context.Background(), bad, "image/png", badInfo, 128); !errors.Is(err, ErrUnsupported) {
		t.Errorf("want ErrUnsupported for garbage, got %v", err)
	}
}

func TestTooLarge(t *testing.T) {
	dir := t.TempDir()
	g, _ := New(dir)
	// A PNG header claiming 10000x10000 (100 MP) with no pixel data: the
	// config decodes but the size check must reject it before decoding.
	chunk := []byte{'I', 'H', 'D', 'R',
		0, 0, 0x27, 0x10, 0, 0, 0x27, 0x10, // 10000 x 10000
		8, 6, 0, 0, 0}
	hdr := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}
	hdr = append(hdr, chunk...)
	hdr = binary.BigEndian.AppendUint32(hdr, crc32.ChecksumIEEE(chunk))
	p := filepath.Join(dir, "huge.png")
	os.WriteFile(p, hdr, 0o644)
	info, _ := os.Stat(p)
	if _, err := g.Thumbnail(context.Background(), p, "image/png", info, 128); !errors.Is(err, ErrTooLarge) {
		t.Errorf("want ErrTooLarge, got %v", err)
	}
}

func TestApplyOrientation(t *testing.T) {
	// 3x2 image: top-left pixel red, others black.
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	red := color.RGBA{255, 0, 0, 255}
	img.Set(0, 0, red)
	cases := []struct {
		o          int
		w, h, x, y int // expected size and where red ends up
	}{
		{1, 3, 2, 0, 0},
		{2, 3, 2, 2, 0},
		{3, 3, 2, 2, 1},
		{4, 3, 2, 0, 1},
		{5, 2, 3, 0, 0},
		{6, 2, 3, 1, 0},
		{7, 2, 3, 1, 2},
		{8, 2, 3, 0, 2},
	}
	for _, c := range cases {
		out := applyOrientation(img, c.o)
		if out.Bounds().Dx() != c.w || out.Bounds().Dy() != c.h {
			t.Errorf("o=%d size %v, want %dx%d", c.o, out.Bounds(), c.w, c.h)
			continue
		}
		if out.At(c.x, c.y) != red {
			t.Errorf("o=%d: red pixel not at (%d,%d)", c.o, c.x, c.y)
		}
	}
}

// C4: two different files with identical name, size and mtime in different
// folders must not share a cache entry; the same file reached twice does.
func TestCacheKeyIsFileIdentity(t *testing.T) {
	dir := t.TempDir()
	g, _ := New(dir)
	a := filepath.Join(dir, "a", "pic.png")
	b := filepath.Join(dir, "b", "pic.png")
	os.MkdirAll(filepath.Dir(a), 0o755)
	os.MkdirAll(filepath.Dir(b), 0o755)
	writeColorPNG(t, a, 64, 64, color.RGBA{255, 0, 0, 255})
	writeColorPNG(t, b, 64, 64, color.RGBA{0, 0, 255, 255})
	mt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	os.Chtimes(a, mt, mt)
	os.Chtimes(b, mt, mt)
	ia, _ := os.Stat(a)
	ib, _ := os.Stat(b)
	if ia.Size() != ib.Size() {
		t.Skip("png sizes differ; identity test needs equal sizes")
	}
	pa, err := g.Thumbnail(context.Background(), a, "image/png", ia, 128)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := g.Thumbnail(context.Background(), b, "image/png", ib, 128)
	if err != nil {
		t.Fatal(err)
	}
	if pa == pb {
		t.Fatal("different files share a thumbnail cache entry")
	}
	ta, _ := decodeJPEG(t, pa)
	if r, _, bl, _ := ta.At(10, 10).RGBA(); r < bl {
		t.Error("thumbnail of a is not red: poisoned by b?")
	}
	if again, _ := g.Thumbnail(context.Background(), a, "image/png", ia, 128); again != pa {
		t.Error("same file should hit the same cache entry")
	}
}

func writeColorPNG(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func decodeJPEG(t *testing.T, path string) (image.Image, error) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return jpeg.Decode(f)
}

func TestOrientationAfterDownscale(t *testing.T) {
	// 300x100 image with a red left edge; orientation 6 (rotate 90 CW) must
	// give a 100x300-ish thumbnail with the red strip at the top.
	img := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 300; x++ {
			c := color.RGBA{0, 0, 255, 255}
			if x < 30 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	out := applyOrientation(resize(img, 128), 6)
	if out.Bounds().Dx() != 42 || out.Bounds().Dy() != 128 {
		t.Fatalf("bounds = %v", out.Bounds())
	}
	if r, _, b, _ := out.At(20, 5).RGBA(); r < b {
		t.Error("red strip should be at the top after rotation")
	}
	if r, _, b, _ := out.At(20, 120).RGBA(); r > b {
		t.Error("bottom should be blue")
	}
}

func TestParseSize(t *testing.T) {
	if n, err := ParseSize(""); err != nil || n != 256 {
		t.Errorf("default: %d %v", n, err)
	}
	if n, err := ParseSize("1024"); err != nil || n != 1024 {
		t.Errorf("1024: %d %v", n, err)
	}
	for _, bad := range []string{"0", "300", "abc", "-128"} {
		if _, err := ParseSize(bad); err == nil {
			t.Errorf("ParseSize(%q) should fail", bad)
		}
	}
}
