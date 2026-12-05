package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"

	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/source"
	"github.com/daprior/foldstow/internal/trash"
)

// trashItem is the API shape: meta.json plus deletedByName, with
// originalPath relative to the caller's scope.
type trashItem struct {
	trash.Meta
	DeletedByName string `json:"deletedByName"`
}

// moveToTrash moves view-relative rel into the base source's trash.
func (h *Handler) moveToTrash(r *http.Request, base, view *source.Source, rel string) (*trash.Meta, error) {
	if view.ReadOnly {
		return nil, source.ErrReadOnly
	}
	abs, err := view.ResolveNoFollow(rel)
	if err != nil {
		return nil, err
	}
	if abs == view.Root {
		return nil, fmt.Errorf("%w: refusing to delete the source root", source.ErrForbidden)
	}
	if _, err := os.Lstat(abs); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, source.ErrNotFound
		}
		return nil, err
	}
	originalPath, ok := base.Rel(abs)
	if !ok {
		return nil, source.ErrInvalidPath
	}
	var by int64
	if p := auth.PrincipalFrom(r.Context()); p != nil {
		by = p.User.ID
	}
	meta, err := trash.Move(base, abs, originalPath, by, h.now())
	if err != nil {
		return nil, err
	}
	h.log.Info("moved to trash", "source", base.ID, "path", originalPath, "trashId", meta.ID, "by", by)
	return meta, nil
}

// trashAccess resolves the source for a trash request. 404 when trash is off.
func (h *Handler) trashAccess(w http.ResponseWriter, r *http.Request) (base, view *source.Source, acc access, ok bool) {
	if !h.trashOn {
		writeError(w, http.StatusNotFound, "not_found", "trash is disabled")
		return nil, nil, access{}, false
	}
	return h.sourceAccess(w, r, chi.URLParam(r, "source"))
}

// canSee reports whether the principal may see a trashed item: admins see
// everything, members only what they deleted inside their grant.
func canSee(p *auth.Principal, acc access, m *trash.Meta) bool {
	if p.IsAdmin() {
		return true
	}
	return m.DeletedBy == p.User.ID && insideScope(m.OriginalPath, acc.path)
}

// userNames resolves deletedBy ids to usernames (cached per request).
func (h *Handler) userNames(r *http.Request) func(id int64) string {
	cache := map[int64]string{}
	return func(id int64) string {
		if name, ok := cache[id]; ok {
			return name
		}
		name := "unknown"
		switch {
		case id == 0:
			name = auth.Anonymous.Username
		case h.store != nil:
			if u, err := h.store.GetUser(r.Context(), id); err == nil {
				name = u.Username
			}
		}
		cache[id] = name
		return name
	}
}

// GET /api/trash/{source}
func (h *Handler) trashList(w http.ResponseWriter, r *http.Request) {
	base, _, acc, ok := h.trashAccess(w, r)
	if !ok {
		return
	}
	p := auth.PrincipalFrom(r.Context())
	metas, err := trash.List(base)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	names := h.userNames(r)
	items := make([]trashItem, 0, len(metas))
	var total int64
	for _, m := range metas {
		if !canSee(p, acc, m) {
			continue
		}
		it := trashItem{Meta: *m, DeletedByName: names(m.DeletedBy)}
		it.OriginalPath = scopedPath(m.OriginalPath, acc.path)
		items = append(items, it)
		total += m.Size
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// trashItemFor loads one visible trash item (404 otherwise) and checks the
// view is writable.
func (h *Handler) trashItemFor(w http.ResponseWriter, r *http.Request) (base, view *source.Source, acc access, m *trash.Meta, ok bool) {
	base, view, acc, ok = h.trashAccess(w, r)
	if !ok {
		return
	}
	if view.ReadOnly {
		h.writeSourceError(w, r, source.ErrReadOnly)
		return nil, nil, access{}, nil, false
	}
	m, err := trash.Get(base, chi.URLParam(r, "id"))
	if err != nil {
		h.writeSourceError(w, r, err)
		return nil, nil, access{}, nil, false
	}
	if !canSee(auth.PrincipalFrom(r.Context()), acc, m) {
		h.writeSourceError(w, r, trash.ErrNotFound)
		return nil, nil, access{}, nil, false
	}
	return base, view, acc, m, true
}

// POST /api/trash/{source}/{id}/restore
func (h *Handler) trashRestore(w http.ResponseWriter, r *http.Request) {
	base, view, acc, m, ok := h.trashItemFor(w, r)
	if !ok {
		return
	}
	// Resolve the original location through the caller's view so a symlink
	// planted there since the delete cannot redirect the restore.
	abs, viewRel, err := trash.RestoreTarget(view, scopedPath(m.OriginalPath, acc.path), m.IsDir)
	if err != nil {
		if errors.Is(err, source.ErrInvalidPath) {
			writeError(w, http.StatusForbidden, "forbidden", "the original location is outside your access")
			return
		}
		h.writeSourceError(w, r, err)
		return
	}
	if err := trash.Restore(base, m.ID, abs); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	h.log.Info("restored from trash", "source", base.ID, "trashId", m.ID, "to", viewRel)
	entry, _, err := view.Stat(viewRel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// DELETE /api/trash/{source}/{id}
func (h *Handler) trashRemove(w http.ResponseWriter, r *http.Request) {
	base, _, _, m, ok := h.trashItemFor(w, r)
	if !ok {
		return
	}
	if err := trash.Remove(base, m.ID); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/trash/{source} — empty what the caller can see.
func (h *Handler) trashEmpty(w http.ResponseWriter, r *http.Request) {
	base, view, acc, ok := h.trashAccess(w, r)
	if !ok {
		return
	}
	if view.ReadOnly {
		h.writeSourceError(w, r, source.ErrReadOnly)
		return
	}
	p := auth.PrincipalFrom(r.Context())
	metas, err := trash.List(base)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	for _, m := range metas {
		if canSee(p, acc, m) {
			if err := trash.Remove(base, m.ID); err != nil {
				h.writeSourceError(w, r, err)
				return
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
