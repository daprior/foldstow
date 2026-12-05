package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/source"
)

// shareJSON is the authenticated Share shape: the stored share with path
// presented relative to the caller's scope, plus url and name.
type shareJSON struct {
	*auth.Share
	URL  string `json:"url"`
	Path string `json:"path"`
	Name string `json:"name"`
}

func (h *Handler) shareOut(r *http.Request, sh *auth.Share) shareJSON {
	out := shareJSON{Share: sh, URL: "/share/" + sh.Token, Path: sh.Path}
	base, ok := h.sources[sh.SourceID]
	if ok {
		if acc := accessFor(auth.PrincipalFrom(r.Context()), base); acc.visible && insideScope(sh.Path, acc.path) {
			out.Path = scopedPath(sh.Path, acc.path)
		}
		out.Name = base.Name
	}
	if sh.Path != "" {
		out.Name = path.Base(sh.Path)
	}
	return out
}

func (h *Handler) sharesEnabled(w http.ResponseWriter) bool {
	if h.store == nil {
		writeError(w, http.StatusNotFound, "not_found", "share links are unavailable")
		return false
	}
	return true
}

// shareFor loads a share the caller owns (or any, as admin); 404 otherwise.
func (h *Handler) shareFor(w http.ResponseWriter, r *http.Request) (*auth.Share, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no such share")
		return nil, false
	}
	sh, err := h.store.GetShare(r.Context(), id)
	if err != nil {
		h.writeSourceError(w, r, err)
		return nil, false
	}
	p := auth.PrincipalFrom(r.Context())
	if !p.IsAdmin() && sh.CreatedBy.ID != p.User.ID {
		writeError(w, http.StatusNotFound, "not_found", "no such share")
		return nil, false
	}
	return sh, true
}

func requireWrite(w http.ResponseWriter, r *http.Request) bool {
	if !auth.PrincipalFrom(r.Context()).CanWrite() {
		writeError(w, http.StatusForbidden, "forbidden", "a read-only token cannot manage share links")
		return false
	}
	return true
}

// GET /api/shares[?all=1]
func (h *Handler) sharesList(w http.ResponseWriter, r *http.Request) {
	if !h.sharesEnabled(w) {
		return
	}
	p := auth.PrincipalFrom(r.Context())
	createdBy := p.User.ID
	if isTrue(r.URL.Query().Get("all")) {
		if !p.IsAdmin() {
			writeError(w, http.StatusForbidden, "forbidden", "admin role required for all=1")
			return
		}
		createdBy = -1
	}
	shares, err := h.store.ListShares(r.Context(), createdBy)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	out := make([]shareJSON, 0, len(shares))
	for _, sh := range shares {
		out = append(out, h.shareOut(r, sh))
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": out})
}

func validSharePassword(pw string) error {
	n := len([]rune(pw))
	if n < 4 || n > 128 {
		return errors.New("password must be 4-128 characters")
	}
	return nil
}

// POST /api/shares
func (h *Handler) sharesCreate(w http.ResponseWriter, r *http.Request) {
	if !h.sharesEnabled(w) || !requireWrite(w, r) {
		return
	}
	var body struct {
		SourceID     string  `json:"sourceId"`
		Path         string  `json:"path"`
		Password     *string `json:"password"`
		ExpiresAt    *string `json:"expiresAt"`
		MaxDownloads *int    `json:"maxDownloads"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	base, view, _, ok := h.sourceAccess(w, r, body.SourceID)
	if !ok {
		return
	}
	entry, abs, err := view.Stat(body.Path)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	basePath, ok := base.Rel(abs)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_path", "invalid path")
		return
	}
	in := auth.NewShare{SourceID: base.ID, Path: basePath, IsDir: entry.IsDir, MaxDownloads: body.MaxDownloads, CreatedBy: auth.PrincipalFrom(r.Context()).User.ID}
	if body.Password != nil {
		if err := validSharePassword(*body.Password); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		hash, err := auth.HashPassword(*body.Password)
		if err != nil {
			h.writeSourceError(w, r, err)
			return
		}
		in.PasswordHash = hash
	}
	if body.ExpiresAt != nil && *body.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, *body.ExpiresAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "expiresAt must be RFC3339")
			return
		}
		in.ExpiresAt = &t
	}
	sh, err := h.store.CreateShare(r.Context(), in)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	h.log.Info("share created", "id", sh.ID, "source", sh.SourceID, "path", sh.Path, "by", sh.CreatedBy.Username)
	writeJSON(w, http.StatusCreated, h.shareOut(r, sh))
}

// PATCH /api/shares/{id}
func (h *Handler) sharesPatch(w http.ResponseWriter, r *http.Request) {
	if !h.sharesEnabled(w) || !requireWrite(w, r) {
		return
	}
	sh, ok := h.shareFor(w, r)
	if !ok {
		return
	}
	var body map[string]json.RawMessage
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	var up auth.ShareUpdate
	for k, raw := range body {
		isNull := string(raw) == "null"
		switch k {
		case "password":
			up.SetPassword = true
			if !isNull {
				var pw string
				if err := json.Unmarshal(raw, &pw); err != nil {
					writeError(w, http.StatusBadRequest, "bad_request", "password must be a string or null")
					return
				}
				if err := validSharePassword(pw); err != nil {
					writeError(w, http.StatusBadRequest, "bad_request", err.Error())
					return
				}
				hash, err := auth.HashPassword(pw)
				if err != nil {
					h.writeSourceError(w, r, err)
					return
				}
				up.PasswordHash = hash
			}
		case "expiresAt":
			up.SetExpiresAt = true
			if !isNull {
				var s string
				if err := json.Unmarshal(raw, &s); err != nil {
					writeError(w, http.StatusBadRequest, "bad_request", "expiresAt must be a string or null")
					return
				}
				t, err := time.Parse(time.RFC3339, s)
				if err != nil {
					writeError(w, http.StatusBadRequest, "bad_request", "expiresAt must be RFC3339")
					return
				}
				up.ExpiresAt = &t
			}
		case "maxDownloads":
			up.SetMaxDownloads = true
			if !isNull {
				var n int
				if err := json.Unmarshal(raw, &n); err != nil {
					writeError(w, http.StatusBadRequest, "bad_request", "maxDownloads must be an integer or null")
					return
				}
				up.MaxDownloads = &n
			}
		case "disabled":
			var b bool
			if err := json.Unmarshal(raw, &b); err != nil {
				writeError(w, http.StatusBadRequest, "bad_request", "disabled must be a boolean")
				return
			}
			up.Disabled = &b
		default:
			writeError(w, http.StatusBadRequest, "bad_request", "unknown field "+k)
			return
		}
	}
	sh, err := h.store.UpdateShare(r.Context(), sh.ID, up)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.shareOut(r, sh))
}

// DELETE /api/shares/{id}
func (h *Handler) sharesDelete(w http.ResponseWriter, r *http.Request) {
	if !h.sharesEnabled(w) || !requireWrite(w, r) {
		return
	}
	sh, ok := h.shareFor(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteShare(r.Context(), sh.ID); err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// --- public ---

type publicKind int

const (
	kindInfo publicKind = iota
	kindRaw
	kindPreview
	kindUnlock
)

// publicShare is a resolved, access-checked public share.
type publicShare struct {
	share *auth.Share
	base  *source.Source
	// view is the read-only source rooted at the shared folder (nil for a
	// shared file).
	view   *source.Source
	entry  source.Entry // the shared item itself
	abs    string
	locked bool
}

// publicShareFor resolves the token for a public request and writes the
// appropriate error (per docs/API.md) when the share is unusable.
func (h *Handler) publicShareFor(w http.ResponseWriter, r *http.Request, kind publicKind) (*publicShare, bool) {
	if !h.sharesEnabled(w) {
		return nil, false
	}
	notFound := func() { writeError(w, http.StatusNotFound, "not_found", "this link does not exist") }
	sh, err := h.store.GetShareByToken(r.Context(), chi.URLParam(r, "token"))
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			notFound()
		} else {
			h.writeSourceError(w, r, err)
		}
		return nil, false
	}
	if sh.Disabled {
		notFound()
		return nil, false
	}
	if sh.Expired(h.now()) {
		if kind == kindInfo || kind == kindUnlock {
			writeError(w, http.StatusNotFound, "expired", "this link has expired")
		} else {
			notFound()
		}
		return nil, false
	}
	if sh.Exhausted() {
		switch kind {
		case kindInfo, kindUnlock:
			writeError(w, http.StatusNotFound, "exhausted", "this link has reached its download limit")
		case kindRaw:
			writeError(w, http.StatusGone, "exhausted", "this link has reached its download limit")
		default:
			notFound()
		}
		return nil, false
	}
	base, ok := h.sources[sh.SourceID]
	if !ok {
		notFound()
		return nil, false
	}
	// The creator must still exist, be enabled and still have read access
	// covering the shared path. The shared item is then resolved through the
	// creator's current view, so a symlink planted at the shared path cannot
	// lead outside what the creator may read (the stored path string alone
	// proves nothing about where it points today).
	creatorView := base
	creatorScope := ""
	if h.auth.Enabled() {
		u, err := h.store.GetUser(r.Context(), sh.CreatedBy.ID)
		if err != nil || u.Disabled {
			notFound()
			return nil, false
		}
		if !u.IsAdmin() {
			g, ok := u.GrantFor(sh.SourceID)
			if !ok || !insideScope(sh.Path, g.Path) {
				notFound()
				return nil, false
			}
			creatorScope = g.Path
			if creatorView, err = h.derive(base, g.Path, true); err != nil {
				notFound()
				return nil, false
			}
		}
	}
	ps := &publicShare{share: sh, base: base}
	entry, abs, err := creatorView.Stat(scopedPath(sh.Path, creatorScope))
	if err != nil || entry.IsDir != sh.IsDir {
		notFound()
		return nil, false
	}
	if sh.IsDir {
		ps.view = base.Derive(abs, true)
		ps.entry, ps.abs, err = ps.view.Stat("")
		if err != nil || !ps.entry.IsDir {
			notFound()
			return nil, false
		}
		if sh.Path != "" {
			ps.entry.Name = path.Base(sh.Path)
		}
	} else {
		ps.entry, ps.abs = entry, abs
		ps.entry.Path = ""
	}
	if sh.HasPassword {
		c, err := r.Cookie(auth.ShareCookieName(sh.Token))
		ps.locked = err != nil || !auth.UnlockValid(h.secret, sh.Token, sh.PasswordHash, c.Value, h.now())
	}
	if kind != kindUnlock {
		if err := h.store.TouchShare(r.Context(), sh); err != nil {
			h.log.Warn("share touch", "err", err)
		}
	}
	return ps, true
}

// subPath extracts the share-relative path after /api/share/{token}/{kind}.
func shareSubPath(r *http.Request, token, kind string) (string, bool) {
	prefix := "/api/share/" + token + "/" + kind
	rest, found := strings.CutPrefix(r.URL.EscapedPath(), prefix)
	if !found {
		return "", false
	}
	rest = strings.TrimPrefix(rest, "/")
	p, err := url.PathUnescape(rest)
	if err != nil {
		return "", false
	}
	return p, true
}

// hiddenPath reports whether any segment of a cleaned path is a dotfile or
// dot-folder. Share visitors never see those (the owner's UI hides them
// too, and they tend to hold metadata the owner did not mean to publish).
func hiddenPath(clean string) bool {
	for _, seg := range strings.Split(clean, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

// resolve resolves a viewer-supplied path inside the share. The share root
// keeps the shared folder's own name (the derived view would report the
// source name). Hidden entries are 404.
func (ps *publicShare) resolve(rel string) (source.Entry, string, error) {
	c, err := source.Clean(rel)
	if err != nil {
		return source.Entry{}, "", err
	}
	if c != "" && hiddenPath(c) {
		return source.Entry{}, "", source.ErrNotFound
	}
	if ps.view == nil {
		if c != "" {
			return source.Entry{}, "", source.ErrNotFound
		}
		return ps.entry, ps.abs, nil
	}
	entry, abs, err := ps.view.Stat(c)
	if err == nil && entry.Path == "" {
		entry.Name = ps.entry.Name
	}
	return entry, abs, err
}

// downloadOnly reports whether a share with a download limit is restricted
// to explicit downloads (no inline previews, which would burn the limit
// invisibly and could be fetched in uncounted ways).
func (ps *publicShare) downloadOnly() bool { return ps.share.MaxDownloads != nil }

// GET /api/share/{token}[?path=]
func (h *Handler) shareInfo(w http.ResponseWriter, r *http.Request) {
	ps, ok := h.publicShareFor(w, r, kindInfo)
	if !ok {
		return
	}
	sh, e := ps.share, ps.entry
	resp := map[string]any{
		"name":          e.Name,
		"isDir":         e.IsDir,
		"modified":      e.Modified,
		"mime":          e.Mime,
		"ext":           e.Ext,
		"hasPreview":    e.HasPreview,
		"expiresAt":     sh.ExpiresAt,
		"downloadsLeft": sh.DownloadsLeft(),
		"downloadOnly":  ps.downloadOnly(),
		"locked":        ps.locked,
	}
	if ps.locked {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	resp["size"] = e.Size
	if e.IsDir {
		sub, err := source.Clean(r.URL.Query().Get("path"))
		if err != nil {
			h.writeSourceError(w, r, err)
			return
		}
		if hiddenPath(sub) {
			h.writeSourceError(w, r, source.ErrNotFound)
			return
		}
		listing, err := ps.view.List(sub)
		if err != nil {
			h.writeSourceError(w, r, err)
			return
		}
		items := make([]source.Entry, 0, len(listing.Items))
		for _, it := range listing.Items {
			if !it.IsHidden {
				items = append(items, it)
			}
		}
		resp["path"] = listing.Path
		resp["items"] = items
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/share/{token}/unlock
func (h *Handler) shareUnlock(w http.ResponseWriter, r *http.Request) {
	ps, ok := h.publicShareFor(w, r, kindUnlock)
	if !ok {
		return
	}
	sh := ps.share
	if !sh.HasPassword {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ip := h.clientIP(r)
	key := ip + "|" + sh.Token
	if h.limitUnlock.Blocked(key) || h.limitUnlockIP.Blocked(ip) {
		auth.RateLimited(w, writeError)
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	if !auth.VerifyPassword(sh.PasswordHash, body.Password) {
		h.limitUnlock.Fail(key)
		h.limitUnlockIP.Fail(ip)
		h.log.Info("share unlock failed", "share", sh.ID, "ip", ip)
		writeError(w, http.StatusUnauthorized, "invalid_password", "wrong password")
		return
	}
	h.limitUnlock.Reset(key)
	http.SetCookie(w, &http.Cookie{
		Name:     auth.ShareCookieName(sh.Token),
		Value:    auth.UnlockValue(h.secret, sh.Token, sh.PasswordHash, h.now().Add(auth.UnlockTTL)),
		Path:     "/",
		HttpOnly: true,
		Secure:   auth.IsSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(auth.UnlockTTL / time.Second),
	})
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// countsAsDownload decides whether a file request consumes one download:
// HEAD never does; a single range starting after byte 0 (a resumed or
// seeking transfer) does not; everything else does (no Range, a range from
// 0, suffix ranges like "bytes=-100", multiple ranges), because those can
// deliver the whole file.
func countsAsDownload(r *http.Request) bool {
	if r.Method == http.MethodHead {
		return false
	}
	rng := strings.ReplaceAll(strings.TrimSpace(r.Header.Get("Range")), " ", "")
	if rng == "" {
		return true
	}
	spec, ok := strings.CutPrefix(strings.ToLower(rng), "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return true
	}
	start, _, ok := strings.Cut(spec, "-")
	if !ok || start == "" {
		return true // suffix range "-N" or malformed
	}
	n, err := strconv.ParseInt(start, 10, 64)
	return err != nil || n <= 0
}

// GET /api/share/{token}/raw/{path...}
func (h *Handler) shareRaw(w http.ResponseWriter, r *http.Request) {
	ps, ok := h.publicShareFor(w, r, kindRaw)
	if !ok {
		return
	}
	if ps.locked {
		writeError(w, http.StatusUnauthorized, "locked", "this link is password protected")
		return
	}
	rel, ok := shareSubPath(r, ps.share.Token, "raw")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_path", "malformed path")
		return
	}
	entry, abs, err := ps.resolve(rel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if !entry.IsDir && ps.downloadOnly() && !isTrue(r.URL.Query().Get("dl")) {
		writeError(w, http.StatusForbidden, "download_only", "this link has a download limit; files can only be downloaded, not previewed")
		return
	}
	if ps.downloadOnly() {
		// Download-limited shares always serve the whole file and count it:
		// no ranges, so no partial or conditional requests can dodge the count.
		r.Header.Del("Range")
		r.Header.Del("If-Range")
	}
	counts := r.Method != http.MethodHead && (entry.IsDir || countsAsDownload(r))
	if counts {
		if _, err := h.store.CountDownload(r.Context(), ps.share.ID); err != nil {
			h.writeSourceError(w, r, err)
			return
		}
	}
	if entry.IsDir {
		kind := "attachment"
		if isTrue(r.URL.Query().Get("inline")) {
			kind = "inline"
		}
		h.streamZip(w, r, ps.view.Root, abs, entry.Name, kind, true)
		return
	}
	h.serveFile(w, r, entry, abs, "no-store")
}

// GET /api/share/{token}/preview/{path...}
func (h *Handler) sharePreview(w http.ResponseWriter, r *http.Request) {
	ps, ok := h.publicShareFor(w, r, kindPreview)
	if !ok {
		return
	}
	if ps.locked {
		writeError(w, http.StatusUnauthorized, "locked", "this link is password protected")
		return
	}
	rel, ok := shareSubPath(r, ps.share.Token, "preview")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_path", "malformed path")
		return
	}
	c, err := source.Clean(rel)
	if err != nil {
		h.writeSourceError(w, r, err)
		return
	}
	if ps.view != nil {
		if hiddenPath(c) {
			h.writeSourceError(w, r, source.ErrNotFound)
			return
		}
		h.servePreview(w, r, ps.view, c)
		return
	}
	if c != "" {
		h.writeSourceError(w, r, source.ErrNotFound)
		return
	}
	h.servePreview(w, r, ps.base.Derive(filepath.Dir(ps.abs), true), filepath.Base(ps.abs))
}
