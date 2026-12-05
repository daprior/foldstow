package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/daprior/foldstow/internal/source"
)

const (
	defaultSearchLimit = 200
	maxSearchLimit     = 10000
)

// GET /api/search?source=&q=&path=&limit=&hidden=
func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := q.Get("source")
	if id == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "source is required")
		return
	}
	s, ok := h.sourceFor(w, r, id)
	if !ok {
		return
	}
	term := q.Get("q")
	if term == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "q is required")
		return
	}
	limit := defaultSearchLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be a positive integer")
			return
		}
		limit = min(n, maxSearchLimit)
	}
	ctx, cancel := context.WithTimeout(r.Context(), source.SearchTimeout)
	defer cancel()
	items, truncated, err := s.Search(ctx, q.Get("path"), term, limit, isTrue(q.Get("hidden")))
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "truncated": truncated})
}
