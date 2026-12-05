package api

import (
	"archive/zip"
	"compress/flate"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/daprior/foldstow/internal/source"
)

// GET /api/raw/{source}/{path...}
func (h *Handler) raw(w http.ResponseWriter, r *http.Request) {
	s, rel, ok := h.fsPath(w, r, "/api/raw/")
	if !ok {
		return
	}
	entry, abs, err := s.Stat(rel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	q := r.URL.Query()
	if entry.IsDir {
		kind := "attachment"
		if isTrue(q.Get("inline")) {
			kind = "inline"
		}
		h.streamZip(w, r, s.Root, abs, entry.Name, kind, false)
		return
	}

	h.serveFile(w, r, entry, abs, "private, no-cache")
}

// scriptLike reports mime types a browser would execute if a page loaded
// the raw URL as a script or module: those are served as plain text.
func scriptLike(mime string) bool {
	switch mime {
	case "text/javascript", "application/javascript", "application/x-javascript",
		"application/ecmascript", "text/ecmascript", "application/wasm", "text/jsx", "text/tsx", "text/typescript":
		return true
	}
	return strings.HasSuffix(mime, "+javascript") || strings.HasSuffix(mime, "+ecmascript")
}

// blockedFetchDest lists Sec-Fetch-Dest values for which user files are
// never served: a same-origin page must not be able to load a user file as
// its script, worker or stylesheet.
func blockedFetchDest(dest string) bool {
	switch strings.ToLower(dest) {
	case "script", "worker", "sharedworker", "serviceworker", "style", "xslt", "audioworklet", "paintworklet":
		return true
	}
	return false
}

// serveFile streams a regular file with range support. ?dl=1 → attachment.
// cacheControl is the Cache-Control value for the response.
func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request, entry source.Entry, abs string, cacheControl string) {
	if blockedFetchDest(r.Header.Get("Sec-Fetch-Dest")) {
		writeError(w, http.StatusForbidden, "forbidden", "user files cannot be loaded as scripts, workers or styles")
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	ct := entry.Mime
	if scriptLike(ct) {
		ct = "text/plain"
	}
	if source.IsText(ct) {
		ct += "; charset=utf-8"
	}
	kind := "inline"
	if isTrue(r.URL.Query().Get("dl")) || forceDownload(entry.Mime) {
		kind = "attachment"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", contentDisposition(kind, entry.Name))
	w.Header().Set("Cache-Control", cacheControl)
	setUserContentHeaders(w.Header(), entry.Mime)
	// http.ServeContent handles Range, If-Modified-Since, HEAD and sets
	// Accept-Ranges: bytes.
	http.ServeContent(w, r, entry.Name, info.ModTime(), f)
}

// userFileCSP is the policy for user files served inline. "sandbox" (without
// allow-scripts or allow-same-origin) runs the document in an opaque origin
// with scripts, forms and plugins disabled, so an uploaded HTML or SVG file
// cannot act as the logged-in user. Only same-origin framing is allowed
// (the UI previews files in an iframe).
const userFileCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox; frame-ancestors 'self'"

// forceDownload reports whether a mime type is markup that browsers would
// render as a full page. Those are always sent as attachments; the sandbox
// policy above is a second layer, not the only one.
func forceDownload(mime string) bool {
	switch mime {
	case "text/html", "application/xhtml+xml", "text/xml", "application/xml",
		"application/xslt+xml", "application/mathml+xml", "application/rdf+xml":
		return true
	}
	return false
}

// setUserContentHeaders protects the app origin from user-controlled files.
// PDFs are exempt from the sandbox because Chromium refuses to run its PDF
// viewer in a sandboxed document; PDF scripting never runs in the page's
// origin in current browsers.
func setUserContentHeaders(h http.Header, mime string) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	if mime == "application/pdf" {
		h.Set("Content-Security-Policy", "frame-ancestors 'self'")
		return
	}
	h.Set("Content-Security-Policy", userFileCSP)
}

// storedExts are already compressed; deflating them again just burns CPU.
var storedExts = map[string]bool{
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true, "avif": true, "heic": true,
	"mp4": true, "m4v": true, "mkv": true, "mov": true, "webm": true, "avi": true,
	"mp3": true, "m4a": true, "aac": true, "flac": true, "ogg": true, "opus": true,
	"zip": true, "gz": true, "tgz": true, "bz2": true, "xz": true, "zst": true, "7z": true, "rar": true,
	"dmg": true, "jar": true, "apk": true, "docx": true, "xlsx": true, "pptx": true, "epub": true,
	"woff": true, "woff2": true, "pdf": true,
}

// streamZip writes dir as a zip archive straight to the response. Unreadable
// entries are skipped; the walk stops if the client goes away. File symlinks
// are followed only when their target stays inside boundary (the root of
// the source view the caller may read); others are left out, so a link to
// /etc/passwd inside a shared folder cannot leak the target.
func (h *Handler) streamZip(w http.ResponseWriter, r *http.Request, boundary, dir, name, kind string, skipHidden bool) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", contentDisposition(kind, name+".zip"))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}

	zw := zip.NewWriter(w)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestSpeed)
	})
	ctx := r.Context()
	root := dir
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			h.log.Warn("zip: skipping", "path", p, "err", walkErr)
			if d != nil && d.IsDir() && p != root {
				return fs.SkipDir
			}
			return nil
		}
		relPath, err := filepath.Rel(root, p)
		if err != nil || relPath == "." {
			return nil
		}
		if d.IsDir() && source.Reserved(d.Name()) {
			return fs.SkipDir
		}
		if skipHidden && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		zipName := zipEntryName(name, relPath)

		info, err := os.Stat(p) // follow symlinks for files
		if err != nil {
			h.log.Warn("zip: skipping", "path", p, "err", err)
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if info.IsDir() {
				return nil // do not follow directory symlinks (loops)
			}
			target, err := filepath.EvalSymlinks(p)
			if err != nil || !within(boundary, target) {
				h.log.Warn("zip: skipping symlink that leaves the source", "path", p)
				return nil
			}
		}
		if info.IsDir() {
			hdr := &zip.FileHeader{Name: zipName + "/", Method: zip.Store, Modified: info.ModTime()}
			hdr.SetMode(info.Mode())
			_, err := zw.CreateHeader(hdr)
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			h.log.Warn("zip: skipping", "path", p, "err", err)
			return nil
		}
		defer f.Close()
		hdr := &zip.FileHeader{Name: zipName, Method: zip.Deflate, Modified: info.ModTime()}
		if storedExts[source.Ext(d.Name())] {
			hdr.Method = zip.Store
		}
		hdr.SetMode(info.Mode())
		ew, err := zw.CreateHeader(hdr)
		if err != nil {
			return err // response writer failed; stop
		}
		if _, err := io.Copy(ew, f); err != nil {
			if ctx.Err() != nil || isWriteError(err) {
				return err
			}
			h.log.Warn("zip: read error, entry truncated", "path", p, "err", err)
		}
		return nil
	})
	if err := zw.Close(); err != nil && ctx.Err() == nil {
		h.log.Warn("zip: close", "err", err)
	}
}

// zipEntryName builds a safe archive member name: forward slashes only,
// backslashes and control characters replaced, no "." / ".." segments, so a
// folder literally named `..\..\evil` cannot become a traversal when the
// archive is extracted on Windows (zip-slip).
func zipEntryName(top, rel string) string {
	var parts []string
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		parts = append(parts, sanitizeSegment(seg))
	}
	return strings.Join(append([]string{sanitizeSegment(top)}, parts...), "/")
}

func sanitizeSegment(seg string) string {
	var b strings.Builder
	for _, r := range seg {
		switch {
		case r == '\\' || r == '/' || r < 0x20 || r == 0x7f:
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "." || out == ".." {
		return "_" + out
	}
	return out
}

// within reports whether abs is root or below it (both clean, absolute).
func within(root, abs string) bool {
	if abs == root {
		return true
	}
	return strings.HasPrefix(abs, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
}

// isWriteError guesses whether an io.Copy error came from the client side.
func isWriteError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "broken pipe") || strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "write:")
}
