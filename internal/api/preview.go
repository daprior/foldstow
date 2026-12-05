package api

import (
	"net/http"
	"os"

	"github.com/daprior/foldstow/internal/preview"
	"github.com/daprior/foldstow/internal/source"
)

// GET /api/preview/{source}/{path...}?size=256
func (h *Handler) previewHandler(w http.ResponseWriter, r *http.Request) {
	s, rel, ok := h.fsPath(w, r, "/api/preview/")
	if !ok {
		return
	}
	h.servePreview(w, r, s, rel)
}

// servePreview generates (or fetches from cache) and streams a thumbnail for
// rel inside s. The cache is keyed on the resolved file, not the view.
func (h *Handler) servePreview(w http.ResponseWriter, r *http.Request, s *source.Source, rel string) {
	size, err := preview.ParseSize(r.URL.Query().Get("size"))
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	entry, abs, err := s.Stat(rel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if entry.IsDir || !preview.Supported(entry.Mime) {
		h.writeSourceError(w, r, preview.ErrUnsupported)
		return
	}
	if h.preview == nil {
		h.writeSourceError(w, r, preview.ErrUnsupported)
		return
	}
	info, err := os.Stat(abs)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	thumbPath, err := h.preview.Thumbnail(r.Context(), abs, entry.Mime, info, size)
	if err != nil {
		if r.Context().Err() != nil {
			return // client went away
		}
		h.writeSourceError(w, r, err)
		return
	}
	f, err := os.Open(thumbPath)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	defer f.Close()
	tinfo, err := f.Stat()
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=31536000")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "thumb.jpg", tinfo.ModTime(), f)
}
