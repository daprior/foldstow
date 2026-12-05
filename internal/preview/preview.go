// Package preview produces JPEG thumbnails for raster images, cached on disk.
package preview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/rwcarlsen/goexif/exif"
	xdraw "golang.org/x/image/draw"

	// Image decoders.
	_ "image/gif"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// Errors returned by Thumbnail.
var (
	ErrUnsupported = errors.New("no preview for this type")
	ErrTooLarge    = errors.New("image too large")
	ErrBadSize     = errors.New("invalid size")
)

// MaxPixels is the largest image (in pixels) we are willing to decode.
// Decoding is the expensive, attacker-influenced step, so the cap is low.
const MaxPixels = 40_000_000

// MaxConcurrent caps simultaneous decodes (memory and CPU bound).
const MaxConcurrent = 2

// Sizes lists the allowed thumbnail sizes (longest side in px).
var Sizes = []int{128, 256, 512, 1024}

// DefaultSize is used when the client does not ask for a size.
const DefaultSize = 256

var supported = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
	"image/bmp":  true,
	"image/tiff": true,
}

// Supported reports whether a thumbnail can be made for the mime type.
func Supported(mime string) bool { return supported[mime] }

// ValidSize reports whether size is one of Sizes.
func ValidSize(size int) bool {
	for _, s := range Sizes {
		if s == size {
			return true
		}
	}
	return false
}

// Generator makes and caches thumbnails.
type Generator struct {
	cacheDir string
	sem      chan struct{}
}

// New creates a Generator caching under <dataDir>/cache/thumbs.
func New(dataDir string) (*Generator, error) {
	dir := filepath.Join(dataDir, "cache", "thumbs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create thumbnail cache: %w", err)
	}
	n := runtime.NumCPU()
	if n > MaxConcurrent {
		n = MaxConcurrent
	}
	if n < 1 {
		n = 1
	}
	return &Generator{cacheDir: dir, sem: make(chan struct{}, n)}, nil
}

// CacheDir returns the thumbnail cache directory.
func (g *Generator) CacheDir() string { return g.cacheDir }

// cachePath derives the cache file name from the file's identity: its
// resolved absolute path plus device/inode where the OS exposes them, mtime
// and size. Two callers with different views of the same file share a
// thumbnail; two different files with the same name, size and mtime never
// collide (a scoped user or share visitor cannot read or poison another
// scope's thumbnails).
func (g *Generator) cachePath(abs string, info fs.FileInfo, size int) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%d|%d|%d", abs, fileIdentity(info), info.ModTime().UnixNano(), info.Size(), size)
	return filepath.Join(g.cacheDir, hex.EncodeToString(h.Sum(nil))+".jpg")
}

// Thumbnail returns the path of a cached JPEG thumbnail for the image at
// abs (resolved, absolute), generating it if needed. mime must be one of the
// Supported types.
func (g *Generator) Thumbnail(ctx context.Context, abs, mime string, info fs.FileInfo, size int) (string, error) {
	if !Supported(mime) {
		return "", ErrUnsupported
	}
	if !ValidSize(size) {
		return "", ErrBadSize
	}
	out := g.cachePath(abs, info, size)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}

	// Limit concurrent decodes.
	select {
	case g.sem <- struct{}{}:
		defer func() { <-g.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	// Another request may have produced it while we waited.
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}

	img, orientation, err := decode(abs, mime)
	if err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// Downscale first, then rotate the small image: the longest side is the
	// same before and after an EXIF rotation, so the result is identical and
	// the per-pixel work is bounded by size², not by the source dimensions.
	thumb := applyOrientation(resize(img, size), orientation)

	tmp, err := os.CreateTemp(g.cacheDir, ".tmp-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	if err := jpeg.Encode(tmp, thumb, &jpeg.Options{Quality: 85}); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return "", err
	}
	if err := os.Rename(tmpName, out); err != nil {
		os.Remove(tmpName)
		return "", err
	}
	return out, nil
}

// decode reads the image, enforcing MaxPixels, and returns it together with
// its EXIF orientation (1 when none; only read for JPEGs).
func decode(abs, mime string) (image.Image, int, error) {
	f, err := os.Open(abs)
	if err != nil {
		return nil, 1, err
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, 1, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, 1, fmt.Errorf("%w: %dx%d", ErrTooLarge, cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, 1, err
	}

	orientation := 1
	if mime == "image/jpeg" {
		orientation = exifOrientation(f)
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, 1, err
		}
	}

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, 1, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	return img, orientation, nil
}

// exifOrientation returns the EXIF orientation tag (1..8), 1 when absent.
func exifOrientation(r io.Reader) int {
	// Only the header area is needed; cap the read to avoid scanning a huge
	// file for metadata.
	x, err := exif.Decode(io.LimitReader(r, 1<<20))
	if err != nil {
		return 1
	}
	tag, err := x.Get(exif.Orientation)
	if err != nil {
		return 1
	}
	o, err := tag.Int(0)
	if err != nil || o < 1 || o > 8 {
		return 1
	}
	return o
}

// applyOrientation rotates/flips img according to the EXIF orientation. It
// is called on the already-downscaled thumbnail, so the pixel loop is small;
// RGBA sources use the direct accessors instead of the generic At/Set.
func applyOrientation(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	if o >= 5 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	src, fast := img.(*image.RGBA)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2: // flip horizontal
				dx, dy = w-1-x, y
			case 3: // rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // flip vertical
				dx, dy = x, h-1-y
			case 5: // transpose
				dx, dy = y, x
			case 6: // rotate 90 CW
				dx, dy = h-1-y, x
			case 7: // transverse
				dx, dy = h-1-y, w-1-x
			case 8: // rotate 270 CW
				dx, dy = y, w-1-x
			}
			if fast {
				dst.SetRGBA(dx, dy, src.RGBAAt(b.Min.X+x, b.Min.Y+y))
			} else {
				dst.Set(dx, dy, img.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	}
	return dst
}

// resize scales img so its longest side is at most size px, flattening any
// transparency onto white. Images smaller than size are not enlarged.
func resize(img image.Image, size int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if w > size || h > size {
		if w >= h {
			nw = size
			nh = int(float64(h) * float64(size) / float64(w))
		} else {
			nh = size
			nw = int(float64(w) * float64(size) / float64(h))
		}
		if nw < 1 {
			nw = 1
		}
		if nh < 1 {
			nh = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// EncodeJPEG is a small helper used by tests and tools.
func EncodeJPEG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	return buf.Bytes(), err
}

// ParseSize parses the ?size= query value, defaulting to DefaultSize.
func ParseSize(v string) (int, error) {
	if v == "" {
		return DefaultSize, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || !ValidSize(n) {
		return 0, fmt.Errorf("%w: %q (allowed: 128, 256, 512, 1024)", ErrBadSize, v)
	}
	return n, nil
}
