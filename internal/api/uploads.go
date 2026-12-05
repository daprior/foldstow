package api

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/source"
)

// Resumable upload protocol constants (docs/API.md, v0.4).
const (
	UploadChunkSize   = 8 << 20  // advertised chunk size
	UploadMaxChunk    = 64 << 20 // hard cap for one PATCH body
	UploadTTL         = 24 * time.Hour
	uploadContentType = "application/offset+octet-stream"
	hdrUploadOffset   = "Upload-Offset"
	hdrUploadLength   = "Upload-Length"
)

var errUploadUnavailable = errors.New("upload folder is not writable")

// uploadJSON is the wire shape of an upload.
type uploadJSON struct {
	ID        string     `json:"id"`
	SourceID  string     `json:"sourceId"`
	Path      string     `json:"path"`
	Size      int64      `json:"size"`
	Offset    int64      `json:"offset"`
	ChunkSize int        `json:"chunkSize"`
	Overwrite bool       `json:"overwrite"`
	Modified  *time.Time `json:"modified"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
}

func uploadOut(u *auth.Upload, scope string) uploadJSON {
	return uploadJSON{
		ID: u.ID, SourceID: u.SourceID, Path: scopedPath(u.Path, scope), Size: u.Size, Offset: u.Offset,
		ChunkSize: UploadChunkSize, Overwrite: u.Overwrite, Modified: u.Modified, CreatedAt: u.CreatedAt, ExpiresAt: u.ExpiresAt,
	}
}

func partPath(base *source.Source, id string) string {
	return filepath.Join(base.Root, source.UploadsDir, id+".part")
}

func (h *Handler) usageOf(s *source.Source) source.Usage {
	if h.usageFn != nil {
		return h.usageFn(s)
	}
	return s.Usage()
}

func (h *Handler) uploadLock(id string) *sync.Mutex {
	v, _ := h.uploadLocks.LoadOrStore(id, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func (h *Handler) uploadsEnabled(w http.ResponseWriter) bool {
	if h.store == nil {
		writeError(w, http.StatusNotFound, "not_found", "resumable uploads are unavailable")
		return false
	}
	return true
}

func setUploadHeaders(w http.ResponseWriter, offset, size int64) {
	w.Header().Set(hdrUploadOffset, strconv.FormatInt(offset, 10))
	w.Header().Set(hdrUploadLength, strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "no-store")
}

// POST /api/uploads
func (h *Handler) uploadsCreate(w http.ResponseWriter, r *http.Request) {
	if !h.uploadsEnabled(w) {
		return
	}
	p := auth.PrincipalFrom(r.Context())
	if !p.CanWrite() {
		h.writeSourceError(w, r, source.ErrReadOnly)
		return
	}
	var body struct {
		SourceID  string  `json:"sourceId"`
		Path      string  `json:"path"`
		Size      int64   `json:"size"`
		Overwrite bool    `json:"overwrite"`
		Modified  *string `json:"modified"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	base, view, acc, ok := h.sourceAccess(w, r, body.SourceID)
	if !ok {
		return
	}
	if view.ReadOnly {
		h.writeSourceError(w, r, source.ErrReadOnly)
		return
	}
	if body.Size < 1 {
		writeError(w, http.StatusBadRequest, "bad_request", "size must be at least 1 byte (use PUT for empty files)")
		return
	}
	var modified *time.Time
	if body.Modified != nil && *body.Modified != "" {
		t, err := time.Parse(time.RFC3339, *body.Modified)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "modified must be RFC3339")
			return
		}
		modified = &t
	}
	rel, err := source.Clean(body.Path)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if rel == "" {
		h.writeSourceError(w, r, source.ErrInvalidName)
		return
	}
	if err := source.ValidName(path.Base(rel)); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	abs, err := view.Resolve(rel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if fi, err := os.Lstat(abs); err == nil {
		if fi.IsDir() {
			writeError(w, http.StatusConflict, "conflict", "a folder exists at the destination")
			return
		}
		if !body.Overwrite {
			writeError(w, http.StatusConflict, "conflict", "destination exists")
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	basePath, ok := base.Rel(abs)
	if !ok {
		h.writeSourceError(w, r, source.ErrInvalidPath)
		return
	}
	if u := h.usageOf(base); u.Total > 0 && u.Free < uint64(body.Size) {
		writeError(w, http.StatusInsufficientStorage, "insufficient_storage",
			fmt.Sprintf("not enough free space: %d bytes free, %d needed", u.Free, body.Size))
		return
	}
	if err := os.MkdirAll(filepath.Join(base.Root, source.UploadsDir), 0o700); err != nil {
		h.writeSourceError(w, r, fmt.Errorf("%w: %v", errUploadUnavailable, err))
		return
	}
	id, err := auth.NewUploadID()
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	part := partPath(base, id)
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		h.writeSourceError(w, r, fmt.Errorf("%w: %v", errUploadUnavailable, err))
		return
	}
	f.Close()
	now := h.now()
	row, err := h.store.CreateUpload(r.Context(), auth.Upload{
		ID: id, UserID: p.User.ID, SourceID: base.ID, Path: basePath, Size: body.Size,
		Overwrite: body.Overwrite, Modified: modified, ExpiresAt: now.Add(UploadTTL),
	})
	if err != nil {
		os.Remove(part)
		h.writeSourceError(w, r, err)
		return
	}
	h.log.Info("upload started", "id", id, "source", base.ID, "path", basePath, "size", body.Size, "by", p.User.Username)
	setUploadHeaders(w, 0, row.Size)
	writeJSON(w, http.StatusCreated, uploadOut(row, acc.path))
}

// uploadFor loads an upload the caller owns (admins: any) and its source.
func (h *Handler) uploadFor(w http.ResponseWriter, r *http.Request) (*auth.Upload, *source.Source, access, bool) {
	if !h.uploadsEnabled(w) {
		return nil, nil, access{}, false
	}
	row, err := h.store.GetUpload(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "no such upload")
		} else {
			h.writeSourceError(w, r, err)
		}
		return nil, nil, access{}, false
	}
	p := auth.PrincipalFrom(r.Context())
	if !p.IsAdmin() && row.UserID != p.User.ID {
		writeError(w, http.StatusNotFound, "not_found", "no such upload")
		return nil, nil, access{}, false
	}
	base, found := h.sources[row.SourceID]
	if !found {
		writeError(w, http.StatusNotFound, "not_found", "the upload's source is no longer configured")
		return nil, nil, access{}, false
	}
	acc := accessFor(p, base)
	if !acc.visible || !insideScope(row.Path, acc.path) {
		writeError(w, http.StatusNotFound, "not_found", "no such upload")
		return nil, nil, access{}, false
	}
	return row, base, acc, true
}

// GET|HEAD /api/uploads/{id}
func (h *Handler) uploadGet(w http.ResponseWriter, r *http.Request) {
	row, _, acc, ok := h.uploadFor(w, r)
	if !ok {
		return
	}
	setUploadHeaders(w, row.Offset, row.Size)
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, uploadOut(row, acc.path))
}

// GET /api/uploads[?all=1]
func (h *Handler) uploadsList(w http.ResponseWriter, r *http.Request) {
	if !h.uploadsEnabled(w) {
		return
	}
	p := auth.PrincipalFrom(r.Context())
	userID := p.User.ID
	if isTrue(r.URL.Query().Get("all")) {
		if !p.IsAdmin() {
			writeError(w, http.StatusForbidden, "forbidden", "admin role required for all=1")
			return
		}
		userID = -1
	}
	rows, err := h.store.ListUploads(r.Context(), userID)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	out := make([]uploadJSON, 0, len(rows))
	for _, row := range rows {
		scope := ""
		if base, ok := h.sources[row.SourceID]; ok {
			if acc := accessFor(p, base); acc.visible && insideScope(row.Path, acc.path) {
				scope = acc.path
			} else if !p.IsAdmin() {
				continue
			}
		}
		out = append(out, uploadOut(row, scope))
	}
	writeJSON(w, http.StatusOK, map[string]any{"uploads": out})
}

// DELETE /api/uploads/{id}
func (h *Handler) uploadDelete(w http.ResponseWriter, r *http.Request) {
	if !auth.PrincipalFrom(r.Context()).CanWrite() {
		h.writeSourceError(w, r, source.ErrReadOnly)
		return
	}
	row, base, _, ok := h.uploadFor(w, r)
	if !ok {
		return
	}
	mu := h.uploadLock(row.ID)
	mu.Lock()
	defer mu.Unlock()
	if err := os.Remove(partPath(base, row.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		h.writeSourceError(w, r, err)
		return
	}
	if err := h.store.DeleteUpload(r.Context(), row.ID); err != nil && !errors.Is(err, auth.ErrNotFound) {
		h.writeSourceError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) writeOffsetMismatch(w http.ResponseWriter, row *auth.Upload) {
	setUploadHeaders(w, row.Offset, row.Size)
	writeJSON(w, http.StatusConflict, map[string]any{
		"error":  errorDetail{Code: "offset_mismatch", Message: fmt.Sprintf("upload is at offset %d", row.Offset)},
		"offset": row.Offset,
	})
}

// PATCH /api/uploads/{id}
func (h *Handler) uploadPatch(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	if !p.CanWrite() {
		h.writeSourceError(w, r, source.ErrReadOnly)
		return
	}
	row, base, acc, ok := h.uploadFor(w, r)
	if !ok {
		return
	}
	if acc.readOnly {
		h.writeSourceError(w, r, source.ErrReadOnly)
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != uploadContentType {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported", "Content-Type must be "+uploadContentType)
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get(hdrUploadOffset), 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "bad_request", hdrUploadOffset+" header is required")
		return
	}
	if r.ContentLength > UploadMaxChunk {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("a single chunk may be at most %d bytes", UploadMaxChunk))
		return
	}

	// One PATCH at a time per upload.
	mu := h.uploadLock(row.ID)
	if !mu.TryLock() {
		writeError(w, http.StatusConflict, "busy", "another request is writing to this upload")
		return
	}
	defer mu.Unlock()

	// Re-read under the lock: the offset may have moved.
	row, err = h.store.GetUpload(r.Context(), row.ID)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if offset != row.Offset {
		h.writeOffsetMismatch(w, row)
		return
	}
	if row.Offset == row.Size {
		// Everything is on disk already (e.g. an earlier finalize hit a
		// conflict); an empty PATCH retries the finalize.
		h.finalizeUpload(w, r, row, base, acc)
		return
	}
	remaining := row.Size - row.Offset
	if r.ContentLength > remaining {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("chunk exceeds the declared size: %d bytes remain", remaining))
		return
	}

	part := partPath(base, row.ID)
	f, err := os.OpenFile(part, os.O_WRONLY, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			h.store.DeleteUpload(r.Context(), row.ID)
			writeError(w, http.StatusNotFound, "not_found", "the upload's data is gone; start again")
			return
		}
		h.writeSourceError(w, r, err)
		return
	}
	defer f.Close()
	// Drop anything a previous, interrupted request left beyond the durable
	// offset, then append from there.
	if err := f.Truncate(row.Offset); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if _, err := f.Seek(row.Offset, io.SeekStart); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	body := http.MaxBytesReader(w, r.Body, UploadMaxChunk)
	n, err := io.Copy(f, io.LimitReader(body, remaining+1))
	if err != nil {
		var mbe *http.MaxBytesError
		switch {
		case errors.As(err, &mbe):
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("a single chunk may be at most %d bytes", UploadMaxChunk))
		case r.Context().Err() != nil:
			// Client went away mid-chunk: the offset stays where it was.
		default:
			writeError(w, http.StatusBadRequest, "bad_request", "incomplete chunk: "+err.Error())
		}
		return
	}
	if n > remaining {
		f.Truncate(row.Offset)
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("chunk exceeds the declared size: %d bytes remain", remaining))
		return
	}
	if err := f.Sync(); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	newOffset := row.Offset + n
	if err := h.store.SetUploadOffset(r.Context(), row.ID, newOffset); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	row.Offset = newOffset
	if newOffset < row.Size {
		setUploadHeaders(w, newOffset, row.Size)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f.Close()
	h.finalizeUpload(w, r, row, base, acc)
}

// finalizeUpload moves the complete part file into place and answers with
// the resulting Item. On a destination conflict the part and row are kept
// (the client may delete the upload or retry with overwrite after the user
// decides).
func (h *Handler) finalizeUpload(w http.ResponseWriter, r *http.Request, row *auth.Upload, base *source.Source, acc access) {
	part := partPath(base, row.ID)
	if row.Modified != nil {
		if err := os.Chtimes(part, *row.Modified, *row.Modified); err != nil {
			h.writeSourceError(w, r, err)
			return
		}
	}
	if err := os.Chmod(part, 0o644); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	// Resolve the destination through the caller's current view (grant
	// folder or whole source), never through the base with the stored path:
	// between creation and completion a member could have replaced a parent
	// with a symlink into another user's folder, and only the view-confined
	// resolution notices that.
	view, err := h.derive(base, acc.path, acc.readOnly)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if !insideScope(row.Path, acc.path) {
		h.writeSourceError(w, r, source.ErrInvalidPath)
		return
	}
	dest, err := view.Resolve(scopedPath(row.Path, acc.path))
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if fi, err := os.Lstat(dest); err == nil {
		if fi.IsDir() || !row.Overwrite {
			setUploadHeaders(w, row.Offset, row.Size)
			writeError(w, http.StatusConflict, "conflict", "destination exists; delete the upload or create it again with overwrite")
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if err := os.Rename(part, dest); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if err := h.store.DeleteUpload(r.Context(), row.ID); err != nil && !errors.Is(err, auth.ErrNotFound) {
		h.log.Warn("upload row cleanup", "id", row.ID, "err", err)
	}
	h.uploadLocks.Delete(row.ID)
	h.log.Info("upload complete", "id", row.ID, "source", base.ID, "path", row.Path, "size", row.Size)
	entry, _, err := view.Stat(scopedPath(row.Path, acc.path))
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	setUploadHeaders(w, row.Size, row.Size)
	writeJSON(w, http.StatusOK, entry)
}

// CleanupUploads removes expired uploads (row + part), rows whose part file
// is gone, and part files with no row that are older than minOrphanAge
// (pass 0 at start-up, when nothing can be mid-creation). It returns how
// many items it removed.
func (h *Handler) CleanupUploads(now time.Time, minOrphanAge time.Duration) int {
	if h.store == nil {
		return 0
	}
	removed := 0
	rows, err := h.store.ListUploads(ctxBackground, -1)
	if err != nil {
		h.log.Warn("upload cleanup: list", "err", err)
		return 0
	}
	live := map[string]bool{}
	for _, row := range rows {
		base, known := h.sources[row.SourceID]
		expired := !now.Before(row.ExpiresAt)
		partMissing := false
		if known {
			if _, err := os.Stat(partPath(base, row.ID)); errors.Is(err, fs.ErrNotExist) {
				partMissing = true
			}
		}
		if !known || expired || partMissing {
			mu := h.uploadLock(row.ID)
			mu.Lock()
			if known {
				os.Remove(partPath(base, row.ID))
			}
			if err := h.store.DeleteUpload(ctxBackground, row.ID); err == nil {
				removed++
			}
			mu.Unlock()
			h.uploadLocks.Delete(row.ID)
			continue
		}
		live[row.ID] = true
	}
	for _, base := range h.ordered {
		entries, err := os.ReadDir(filepath.Join(base.Root, source.UploadsDir))
		if err != nil {
			continue
		}
		for _, e := range entries {
			id, isPart := strings.CutSuffix(e.Name(), ".part")
			isTmp := strings.HasPrefix(e.Name(), "put-") && strings.HasSuffix(e.Name(), ".tmp")
			if (!isPart && !isTmp) || live[id] {
				continue
			}
			info, err := e.Info()
			if err != nil || now.Sub(info.ModTime()) < minOrphanAge {
				continue
			}
			if err := os.Remove(filepath.Join(base.Root, source.UploadsDir, e.Name())); err == nil {
				removed++
			}
		}
	}
	if removed > 0 {
		h.log.Info("upload cleanup", "removed", removed)
	}
	return removed
}

// RunUploadCleanup runs CleanupUploads now (orphans of any age) and then
// every interval until ctx is done.
func (h *Handler) RunUploadCleanup(ctx interface{ Done() <-chan struct{} }, interval time.Duration, log *slog.Logger) {
	h.CleanupUploads(time.Now(), 0)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.CleanupUploads(time.Now(), time.Hour)
		}
	}
}
