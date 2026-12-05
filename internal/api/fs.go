package api

import (
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/daprior/foldstow/internal/source"
)

// fsPath extracts source and path for /api/fs/ routes.
func (h *Handler) fsPath(w http.ResponseWriter, r *http.Request, prefix string) (*source.Source, string, bool) {
	id, rel, ok := splitSourcePath(r, prefix)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_path", "malformed path")
		return nil, "", false
	}
	s, ok := h.sourceFor(w, r, id)
	if !ok {
		return nil, "", false
	}
	return s, rel, true
}

// statResponse writes the stat shape (listing for directories).
func (h *Handler) statResponse(w http.ResponseWriter, r *http.Request, s *source.Source, rel string, status int) {
	entry, _, err := s.Stat(rel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if entry.IsDir {
		l, err := s.List(rel)
		if err != nil {
			h.writeSourceError(w, r, err)
			return
		}
		writeJSON(w, status, l)
		return
	}
	writeJSON(w, status, entry)
}

// GET /api/fs/{source}/{path...}
func (h *Handler) fsGet(w http.ResponseWriter, r *http.Request) {
	s, rel, ok := h.fsPath(w, r, "/api/fs/")
	if !ok {
		return
	}
	h.statResponse(w, r, s, rel, http.StatusOK)
}

// POST /api/fs/{source}/{path...}  {"type":"dir"}
func (h *Handler) fsPost(w http.ResponseWriter, r *http.Request) {
	s, rel, ok := h.fsPath(w, r, "/api/fs/")
	if !ok {
		return
	}
	var body struct {
		Type string `json:"type"`
	}
	if err := decodeJSON(r, &body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	if body.Type != "dir" {
		writeError(w, http.StatusBadRequest, "bad_request", `body must be {"type":"dir"}`)
		return
	}
	if strings.TrimSpace(rel) == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "cannot create the source root")
		return
	}
	created, err := s.Mkdir(rel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	h.statResponse(w, r, s, created, http.StatusCreated)
}

// PUT /api/fs/{source}/{path...}
func (h *Handler) fsPut(w http.ResponseWriter, r *http.Request) {
	s, rel, ok := h.fsPath(w, r, "/api/fs/")
	if !ok {
		return
	}
	overwrite := isTrue(r.URL.Query().Get("overwrite"))
	var modified *time.Time
	if v := r.Header.Get("X-Modified"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "X-Modified must be RFC3339")
			return
		}
		modified = &t
	}
	body := r.Body
	if h.maxUpload > 0 {
		body = http.MaxBytesReader(w, r.Body, h.maxUpload)
	}
	created, err := s.WriteFile(rel, body, overwrite, modified)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	h.statResponse(w, r, s, rel, status)
}

// PATCH /api/fs/{source}/{path...}
func (h *Handler) fsPatch(w http.ResponseWriter, r *http.Request) {
	s, rel, ok := h.fsPath(w, r, "/api/fs/")
	if !ok {
		return
	}
	var body struct {
		Action      string `json:"action"`
		Destination string `json:"destination"`
		Overwrite   bool   `json:"overwrite"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	if body.Destination == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "destination is required")
		return
	}
	if err := source.ValidName(path.Base(strings.TrimSuffix(body.Destination, "/"))); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	var dest string
	var err error
	switch body.Action {
	case "rename", "move":
		dest, err = s.Move(rel, body.Destination, body.Overwrite)
	case "copy":
		dest, err = s.Copy(rel, body.Destination, body.Overwrite)
	default:
		writeError(w, http.StatusBadRequest, "bad_request", "action must be rename, move or copy")
		return
	}
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	h.statResponse(w, r, s, dest, http.StatusOK)
}

// DELETE /api/fs/{source}/{path...}
// Moves the item to the source's trash (200 {trashId}) unless trash is off
// or ?permanent=1, which deletes for real (204).
func (h *Handler) fsDelete(w http.ResponseWriter, r *http.Request) {
	id, rel, ok := splitSourcePath(r, "/api/fs/")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_path", "malformed path")
		return
	}
	base, view, _, ok := h.sourceAccess(w, r, id)
	if !ok {
		return
	}
	if !h.trashOn || isTrue(r.URL.Query().Get("permanent")) {
		if err := view.Delete(rel); err != nil {
			h.writeSourceError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	meta, err := h.moveToTrash(r, base, view, rel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trashId": meta.ID})
}

func isTrue(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes":
		return true
	}
	return false
}
