package api

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/daprior/foldstow/internal/auth"
)

const disabledMsg = "authentication is disabled (auth.mode: none)"

// userRef is a non-reversible reference to a submitted username for logs.
func userRef(username string) string {
	u := strings.ToLower(strings.TrimSpace(username))
	if u == "" {
		return "empty"
	}
	sum := sha256.Sum256([]byte(u))
	return fmt.Sprintf("h:%x len:%d", sum[:4], len(u))
}

// GET /api/auth/status
func (h *Handler) authStatus(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	resp := map[string]any{
		"mode":          h.auth.Mode,
		"setupRequired": false,
		"authenticated": p != nil,
		"version":       h.version,
		"trash":         map[string]any{"enabled": h.trashOn, "retentionDays": h.trashDays},
	}
	if h.auth.Enabled() {
		setup, err := h.auth.Store.SetupRequired(r.Context())
		if err != nil {
			h.writeSourceError(w, r, err)
			return
		}
		resp["setupRequired"] = setup
	}
	if p != nil {
		resp["user"] = p.User
	}
	writeJSON(w, http.StatusOK, resp)
}

// startSession creates a session for u and sets the cookie.
func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	secret, err := h.auth.Store.CreateSession(r.Context(), u.ID, h.auth.SessionTTL, r.UserAgent(), h.clientIP(r))
	if err != nil {
		return err
	}
	h.auth.SetSessionCookie(w, r, secret)
	return nil
}

// setupAllowedFrom reports whether first-run setup may be used for r from ip.
//
// A request that carries forwarding headers but did not come from a configured
// trusted proxy is refused: behind a reverse proxy the peer address is the
// proxy's (often loopback or a private Docker network), which says nothing
// about where the real visitor is.
func (h *Handler) setupAllowedFrom(r *http.Request, ip string) (bool, string) {
	if h.publicOK {
		return true, ""
	}
	if forwarded(r) && !h.ips.Trusted(net.ParseIP(auth.ClientIP(r))) {
		return false, "first-run setup is refused because the request came through a proxy that is not trusted; " +
			"set FOLDSTOW_TRUSTED_PROXIES to your reverse proxy's address, or create the admin with FOLDSTOW_ADMIN_USER / FOLDSTOW_ADMIN_PASSWORD"
	}
	if !auth.IsPrivateAddr(ip) {
		return false, "first-run setup is only available from the local network; set FOLDSTOW_ADMIN_USER / FOLDSTOW_ADMIN_PASSWORD or FOLDSTOW_ALLOW_PUBLIC_SETUP=1"
	}
	return true, ""
}

// forwarded reports whether r carries any proxy forwarding header.
func forwarded(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "X-Real-IP", "Forwarded", "X-Forwarded-Host", "X-Forwarded-Proto"} {
		if r.Header.Get(h) != "" {
			return true
		}
	}
	return false
}

// POST /api/auth/setup
func (h *Handler) authSetup(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Enabled() {
		writeError(w, http.StatusBadRequest, "bad_request", disabledMsg)
		return
	}
	ip := h.clientIP(r)
	if ok, msg := h.setupAllowedFrom(r, ip); !ok {
		h.log.Warn("setup refused", "ip", ip, "reason", msg)
		writeError(w, http.StatusForbidden, "setup_forbidden", msg)
		return
	}
	if h.limitSetup.Blocked(ip) {
		auth.RateLimited(w, writeError)
		return
	}
	var body struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"displayName"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	u, err := h.auth.Store.CreateFirstAdmin(r.Context(), auth.NewUser{Username: body.Username, Password: body.Password, DisplayName: body.DisplayName})
	if err != nil {
		h.limitSetup.Fail(ip)
		h.writeSourceError(w, r, err)
		return
	}
	h.log.Info("setup complete", "username", u.Username, "ip", ip)
	if err := h.startSession(w, r, u); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

// POST /api/auth/login
func (h *Handler) authLogin(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Enabled() {
		writeError(w, http.StatusBadRequest, "bad_request", disabledMsg)
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	ip := h.clientIP(r)
	userKey := ip + "|" + strings.ToLower(strings.TrimSpace(body.Username))
	if h.limitLoginUser.Blocked(userKey) || h.limitLoginIP.Blocked(ip) {
		auth.RateLimited(w, writeError)
		return
	}
	u, err := h.auth.Store.Authenticate(r.Context(), body.Username, body.Password)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			h.limitLoginUser.Fail(userKey)
			h.limitLoginIP.Fail(ip)
			// The submitted name is attacker-controlled: log a short hash and
			// its length, enough to correlate attempts without storing it.
			h.log.Info("login failed", "user", userRef(body.Username), "ip", ip)
		}
		h.writeSourceError(w, r, err)
		return
	}
	h.limitLoginUser.Reset(userKey)
	h.log.Info("login ok", "username", u.Username, "ip", ip)
	if err := h.startSession(w, r, u); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// POST /api/auth/logout
func (h *Handler) authLogout(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	if h.auth.Enabled() && p.SessionSecret != "" {
		if err := h.auth.Store.DeleteSession(r.Context(), p.SessionSecret); err != nil {
			h.writeSourceError(w, r, err)
			return
		}
		h.auth.ClearSessionCookie(w, r)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/auth/me
func (h *Handler) authMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, auth.PrincipalFrom(r.Context()).User)
}

// PATCH /api/auth/me
func (h *Handler) authPatchMe(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Enabled() {
		writeError(w, http.StatusBadRequest, "bad_request", disabledMsg)
		return
	}
	p := auth.PrincipalFrom(r.Context())
	var body struct {
		DisplayName     *string `json:"displayName"`
		Password        *string `json:"password"`
		CurrentPassword string  `json:"currentPassword"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	if body.DisplayName == nil && body.Password == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "nothing to change")
		return
	}
	if body.Password != nil {
		if body.CurrentPassword == "" || !h.auth.Store.CheckPassword(p.User, body.CurrentPassword) {
			writeError(w, http.StatusForbidden, "wrong_password", "current password is missing or wrong")
			return
		}
	}
	u, err := h.auth.Store.UpdateUser(r.Context(), p.User.ID,
		auth.UserUpdate{DisplayName: body.DisplayName, Password: body.Password}, auth.HashSecret(p.SessionSecret))
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// GET /api/auth/tokens
func (h *Handler) tokensList(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Enabled() {
		writeError(w, http.StatusBadRequest, "bad_request", disabledMsg)
		return
	}
	p := auth.PrincipalFrom(r.Context())
	tokens, err := h.auth.Store.ListTokens(r.Context(), p.User.ID)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

// POST /api/auth/tokens
func (h *Handler) tokensCreate(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Enabled() {
		writeError(w, http.StatusBadRequest, "bad_request", disabledMsg)
		return
	}
	p := auth.PrincipalFrom(r.Context())
	var body struct {
		Name      string  `json:"name"`
		Scope     string  `json:"scope"`
		ExpiresAt *string `json:"expiresAt"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	var expires *time.Time
	if body.ExpiresAt != nil && *body.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, *body.ExpiresAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "expiresAt must be RFC3339")
			return
		}
		expires = &t
	}
	if body.Scope == auth.LevelWrite && !p.User.CanWriteSomething() {
		writeError(w, http.StatusBadRequest, "bad_request", "you have no write access, so a write token is not possible")
		return
	}
	tok, secret, err := h.auth.Store.CreateToken(r.Context(), p.User.ID, body.Name, body.Scope, expires)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	h.log.Info("token created", "username", p.User.Username, "token", tok.Prefix, "scope", tok.Scope)
	writeJSON(w, http.StatusCreated, map[string]any{"token": tok, "secret": secret})
}

// DELETE /api/auth/tokens/{id}
func (h *Handler) tokensDelete(w http.ResponseWriter, r *http.Request) {
	if !h.auth.Enabled() {
		writeError(w, http.StatusBadRequest, "bad_request", disabledMsg)
		return
	}
	p := auth.PrincipalFrom(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no such token")
		return
	}
	if err := h.auth.Store.DeleteToken(r.Context(), p.User.ID, id); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
