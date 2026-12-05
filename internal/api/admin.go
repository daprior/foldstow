package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/source"
)

type adminSourceInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
	Path     string `json:"path"`
}

// GET /api/admin/sources — every configured source, unfiltered.
func (h *Handler) adminSources(w http.ResponseWriter, r *http.Request) {
	out := make([]adminSourceInfo, 0, len(h.ordered))
	for _, s := range h.ordered {
		out = append(out, adminSourceInfo{ID: s.ID, Name: s.Name, ReadOnly: s.ReadOnly, Path: s.Root})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": out})
}

func (h *Handler) requireUsersEnabled(w http.ResponseWriter) bool {
	if !h.auth.Enabled() {
		writeError(w, http.StatusBadRequest, "bad_request", disabledMsg)
		return false
	}
	return true
}

func userID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no such user")
		return 0, false
	}
	return id, true
}

// prepareGrants validates grants against the configured sources, cleans the
// paths and creates the granted sub-folder when the source is writable.
func (h *Handler) prepareGrants(grants []auth.Grant) ([]auth.Grant, error) {
	out := make([]auth.Grant, 0, len(grants))
	for _, g := range grants {
		base, ok := h.sources[g.SourceID]
		if !ok {
			return nil, fmt.Errorf("%w: unknown source %q in grants", auth.ErrBadInput, g.SourceID)
		}
		clean, err := source.Clean(g.Path)
		if err != nil {
			return nil, fmt.Errorf("%w: grant path for %s: invalid path", auth.ErrBadInput, g.SourceID)
		}
		g.Path = clean
		if clean != "" {
			if _, err := base.Resolve(clean); err != nil {
				return nil, fmt.Errorf("%w: grant path for %s: invalid path", auth.ErrBadInput, g.SourceID)
			}
			if !base.ReadOnly {
				if _, err := base.Mkdir(clean); err != nil && !errors.Is(err, source.ErrExists) {
					return nil, fmt.Errorf("%w: grant path for %s: %v", auth.ErrBadInput, g.SourceID, err)
				}
			}
		}
		out = append(out, g)
	}
	return out, nil
}

// GET /api/admin/users
func (h *Handler) adminListUsers(w http.ResponseWriter, r *http.Request) {
	if !h.requireUsersEnabled(w) {
		return
	}
	users, err := h.auth.Store.ListUsers(r.Context())
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

// POST /api/admin/users
func (h *Handler) adminCreateUser(w http.ResponseWriter, r *http.Request) {
	if !h.requireUsersEnabled(w) {
		return
	}
	var body struct {
		Username    string       `json:"username"`
		Password    string       `json:"password"`
		DisplayName string       `json:"displayName"`
		Role        string       `json:"role"`
		Grants      []auth.Grant `json:"grants"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	grants, err := h.prepareGrants(body.Grants)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	u, err := h.auth.Store.CreateUser(r.Context(), auth.NewUser{
		Username: body.Username, Password: body.Password, DisplayName: body.DisplayName, Role: body.Role, Grants: grants,
	})
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	h.log.Info("user created", "username", u.Username, "role", u.Role, "by", auth.PrincipalFrom(r.Context()).User.Username)
	writeJSON(w, http.StatusCreated, u)
}

// GET /api/admin/users/{id}
func (h *Handler) adminGetUser(w http.ResponseWriter, r *http.Request) {
	if !h.requireUsersEnabled(w) {
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	u, err := h.auth.Store.GetUser(r.Context(), id)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// PATCH /api/admin/users/{id}
func (h *Handler) adminPatchUser(w http.ResponseWriter, r *http.Request) {
	if !h.requireUsersEnabled(w) {
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	var body struct {
		DisplayName *string       `json:"displayName"`
		Role        *string       `json:"role"`
		Disabled    *bool         `json:"disabled"`
		Password    *string       `json:"password"`
		Grants      *[]auth.Grant `json:"grants"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	up := auth.UserUpdate{DisplayName: body.DisplayName, Role: body.Role, Disabled: body.Disabled, Password: body.Password,
		// An admin reset cuts off the account completely, tokens included.
		RevokeTokens: body.Password != nil}
	if body.Grants != nil {
		grants, err := h.prepareGrants(*body.Grants)
		if err != nil {
			h.writeSourceError(w, r, err)
			return
		}
		up.Grants = &grants
	}
	p := auth.PrincipalFrom(r.Context())
	keep := ""
	if p.User.ID == id {
		keep = auth.HashSecret(p.SessionSecret)
	}
	u, err := h.auth.Store.UpdateUser(r.Context(), id, up, keep)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	h.log.Info("user updated", "username", u.Username, "by", p.User.Username)
	writeJSON(w, http.StatusOK, u)
}

// DELETE /api/admin/users/{id}
func (h *Handler) adminDeleteUser(w http.ResponseWriter, r *http.Request) {
	if !h.requireUsersEnabled(w) {
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	p := auth.PrincipalFrom(r.Context())
	if p.User.ID == id {
		writeError(w, http.StatusBadRequest, "last_admin", "you cannot delete your own account")
		return
	}
	if err := h.auth.Store.DeleteUser(r.Context(), id); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	h.log.Info("user deleted", "id", id, "by", p.User.Username)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
