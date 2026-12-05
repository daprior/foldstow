// Package api implements the HTTP API described in docs/API.md.
package api

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/preview"
	"github.com/daprior/foldstow/internal/source"
	"github.com/daprior/foldstow/internal/trash"
)

// Deps are the collaborators the API needs.
type Deps struct {
	Sources []*source.Source
	Preview *preview.Generator
	Version string
	Logger  *slog.Logger
	// Auth resolves principals. nil behaves like auth.mode none.
	Auth *auth.Authenticator
	// Store backs share links (and user names in trash listings). It is
	// opened even in auth.mode none; nil disables share endpoints.
	Store *auth.Store
	// Secret signs share unlock cookies.
	Secret []byte
	// TrashEnabled/TrashDays configure the per-source trash.
	TrashEnabled bool
	TrashDays    int
	// Usage overrides disk usage lookups (tests); nil uses Source.Usage.
	Usage func(*source.Source) source.Usage
	// TrustedProxies enables X-Forwarded-For/X-Real-IP from these peers.
	TrustedProxies []string
	// AllowPublicSetup lifts the private-network restriction on first-run setup.
	AllowPublicSetup bool
	// MaxUpload limits PUT bodies in bytes. 0 means unlimited.
	// TODO: expose as FOLDSTOW_MAX_UPLOAD / server.maxUpload in config.
	MaxUpload int64
}

// Handler holds the API state and serves the router.
type Handler struct {
	router    chi.Router
	sources   map[string]*source.Source
	ordered   []*source.Source
	preview   *preview.Generator
	version   string
	log       *slog.Logger
	maxUpload int64
	auth      *auth.Authenticator
	store     *auth.Store
	secret    []byte
	trashOn   bool
	trashDays int
	now       func() time.Time
	usageFn   func(*source.Source) source.Usage
	ips       *auth.ClientIPResolver
	publicOK  bool

	// Separate failure-counting limiters so one endpoint or one client
	// cannot lock out the others.
	limitLoginUser *auth.RateLimiter // key ip|username
	limitLoginIP   *auth.RateLimiter // key ip (looser cap)
	limitSetup     *auth.RateLimiter // key ip
	limitUnlock    *auth.RateLimiter // key ip|token
	limitUnlockIP  *auth.RateLimiter // key ip

	// uploadLocks serialises PATCHes per upload id.
	uploadLocks sync.Map // id -> *sync.Mutex

	// derived caches per-grant views of a source (sub-folder root and/or
	// read-only), keyed by what fully determines them.
	derived sync.Map // derivedKey -> *source.Source
}

type derivedKey struct {
	id       string
	path     string
	readOnly bool
}

var ctxBackground = context.Background()

// ServeHTTP serves the API router.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.router.ServeHTTP(w, r) }

// New builds the chi router. The returned handler expects to be mounted at
// the server root: it owns the "/api" prefix itself.
func New(d Deps) *Handler {
	h := &Handler{
		sources:   make(map[string]*source.Source, len(d.Sources)),
		ordered:   d.Sources,
		preview:   d.Preview,
		version:   d.Version,
		log:       d.Logger,
		maxUpload: d.MaxUpload,
		auth:      d.Auth,
		store:     d.Store,
		secret:    d.Secret,
		trashOn:   d.TrashEnabled,
		trashDays: d.TrashDays,
		now:       time.Now,
		usageFn:   d.Usage,
		publicOK:  d.AllowPublicSetup,

		limitLoginUser: auth.NewRateLimiter(10, time.Minute),
		limitLoginIP:   auth.NewRateLimiter(30, time.Minute),
		limitSetup:     auth.NewRateLimiter(10, time.Minute),
		limitUnlock:    auth.NewRateLimiter(10, time.Minute),
		limitUnlockIP:  auth.NewRateLimiter(30, time.Minute),
	}
	if res, err := auth.NewClientIPResolver(d.TrustedProxies); err == nil {
		h.ips = res
	} else if d.Logger != nil {
		d.Logger.Error("trusted proxies ignored", "err", err)
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	if h.auth == nil {
		h.auth = auth.None()
	}
	if h.auth.Deny == nil {
		h.auth.Deny = writeError
	}
	if h.auth.Logger == nil {
		h.auth.Logger = h.log
	}
	for _, s := range d.Sources {
		h.sources[s.ID] = s
	}

	r := chi.NewRouter()
	r.Use(h.recoverer)
	r.Use(h.requestLogger)
	r.Use(middleware.GetHead)
	r.Use(h.auth.Authenticate)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
	})

	csrf := h.auth.RequireClientHeader

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", h.health)

		r.Route("/auth", func(r chi.Router) {
			r.Get("/status", h.authStatus)
			r.With(csrf).Post("/setup", h.authSetup)
			r.With(csrf).Post("/login", h.authLogin)
			r.With(h.auth.RequireSession).Post("/logout", h.authLogout)
			r.With(h.auth.Require).Get("/me", h.authMe)
			r.With(h.auth.RequireSession).Patch("/me", h.authPatchMe)
			r.Group(func(r chi.Router) {
				r.Use(h.auth.RequireSession)
				r.Get("/tokens", h.tokensList)
				r.Post("/tokens", h.tokensCreate)
				r.Delete("/tokens/{id}", h.tokensDelete)
			})
		})

		// Public share endpoints: no auth; unlock needs the CSRF header.
		r.Route("/share/{token}", func(r chi.Router) {
			r.Get("/", h.shareInfo)
			r.With(csrf).Post("/unlock", h.shareUnlock)
			r.Get("/raw", h.shareRaw)
			r.Get("/raw/*", h.shareRaw)
			r.Get("/preview", h.sharePreview)
			r.Get("/preview/*", h.sharePreview)
		})

		r.Route("/admin", func(r chi.Router) {
			r.Use(h.auth.RequireAdmin)
			r.Get("/sources", h.adminSources)
			r.Get("/users", h.adminListUsers)
			r.Post("/users", h.adminCreateUser)
			r.Get("/users/{id}", h.adminGetUser)
			r.Patch("/users/{id}", h.adminPatchUser)
			r.Delete("/users/{id}", h.adminDeleteUser)
		})

		r.Group(func(r chi.Router) {
			r.Use(h.auth.Require)
			r.Get("/sources", h.listSources)
			r.Get("/usage/{source}", h.usage)
			r.Get("/search", h.search)

			r.Route("/fs/{source}", func(r chi.Router) {
				r.Get("/*", h.fsGet)
				r.Post("/*", h.fsPost)
				r.Put("/*", h.fsPut)
				r.Patch("/*", h.fsPatch)
				r.Delete("/*", h.fsDelete)
			})
			r.Get("/raw/{source}", h.raw) // source root (zip of everything)
			r.Get("/raw/{source}/*", h.raw)
			r.Get("/preview/{source}", h.previewHandler)
			r.Get("/preview/{source}/*", h.previewHandler)

			r.Get("/shares", h.sharesList)
			r.Post("/shares", h.sharesCreate)
			r.Patch("/shares/{id}", h.sharesPatch)
			r.Delete("/shares/{id}", h.sharesDelete)

			r.Get("/trash/{source}", h.trashList)
			r.Delete("/trash/{source}", h.trashEmpty)
			r.Post("/trash/{source}/{id}/restore", h.trashRestore)
			r.Delete("/trash/{source}/{id}", h.trashRemove)

			r.Get("/uploads", h.uploadsList)
			r.Post("/uploads", h.uploadsCreate)
			r.Get("/uploads/{id}", h.uploadGet) // HEAD via GetHead
			r.Patch("/uploads/{id}", h.uploadPatch)
			r.Delete("/uploads/{id}", h.uploadDelete)
		})
	})
	h.router = r
	return h
}

// --- middleware ---

func (h *Handler) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				h.log.Error("panic in handler", "method", r.Method, "path", r.URL.Path, "panic", rec)
				writeError(w, http.StatusInternalServerError, "internal", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		h.log.Info("request",
			"method", r.Method,
			"path", redactPath(r.URL.Path),
			"status", ww.Status(),
			"bytes", ww.BytesWritten(),
			"duration", time.Since(start).Round(time.Microsecond),
			"remote", r.RemoteAddr,
		)
	})
}

// shareTokenPath matches the token segment of public share URLs.
var shareTokenPath = regexp.MustCompile(`^(/api/share/)[^/]+`)

// redactPath hides share tokens (capability URLs) from the request log.
func redactPath(p string) string {
	return shareTokenPath.ReplaceAllString(p, "${1}<redacted>")
}

// clientIP returns the caller's address, honouring trusted proxies.
func (h *Handler) clientIP(r *http.Request) string {
	return h.ips.ClientIP(r)
}

// --- simple endpoints ---

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": h.version})
}

type sourceInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
}

// access describes what the principal may do with a configured source.
type access struct {
	visible  bool
	readOnly bool
	path     string
}

// accessFor applies role, grants and token scope to a base source.
func accessFor(p *auth.Principal, base *source.Source) access {
	if p == nil {
		return access{}
	}
	a := access{visible: true, readOnly: base.ReadOnly || !p.CanWrite()}
	if p.IsAdmin() {
		return a
	}
	g, ok := p.User.GrantFor(base.ID)
	if !ok {
		return access{}
	}
	if g.Level != auth.LevelWrite {
		a.readOnly = true
	}
	a.path = g.Path
	return a
}

func (h *Handler) listSources(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	out := make([]sourceInfo, 0, len(h.ordered))
	for _, s := range h.ordered {
		a := accessFor(p, s)
		if !a.visible {
			continue
		}
		out = append(out, sourceInfo{ID: s.ID, Name: s.Name, ReadOnly: a.readOnly})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": out})
}

func (h *Handler) usage(w http.ResponseWriter, r *http.Request) {
	s, ok := h.sourceFor(w, r, chi.URLParam(r, "source"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.Usage())
}

// sourceFor looks up a source by id as seen by the request's principal:
// unknown or not granted → 404 unknown_source; a grant with a path yields a
// derived source rooted at that sub-folder; read grants, read tokens and
// read-only sources yield a read-only view.
func (h *Handler) sourceFor(w http.ResponseWriter, r *http.Request, id string) (*source.Source, bool) {
	_, view, _, ok := h.sourceAccess(w, r, id)
	return view, ok
}

// sourceAccess is sourceFor that also returns the configured base source and
// the principal's access (grant path) — needed where base-relative paths
// matter (trash, shares).
func (h *Handler) sourceAccess(w http.ResponseWriter, r *http.Request, id string) (base, view *source.Source, acc access, ok bool) {
	base, found := h.sources[id]
	if !found {
		writeError(w, http.StatusNotFound, "unknown_source", "unknown source "+id)
		return nil, nil, access{}, false
	}
	acc = accessFor(auth.PrincipalFrom(r.Context()), base)
	if !acc.visible {
		writeError(w, http.StatusNotFound, "unknown_source", "unknown source "+id)
		return nil, nil, access{}, false
	}
	if acc.path == "" && acc.readOnly == base.ReadOnly {
		return base, base, acc, true
	}
	view, err := h.derive(base, acc.path, acc.readOnly)
	if err != nil {
		h.log.Error("grant path cannot be resolved", "source", id, "path", acc.path, "err", err)
		writeError(w, http.StatusForbidden, "forbidden", "the folder you are granted access to is not available")
		return nil, nil, access{}, false
	}
	return base, view, acc, true
}

// safeMessage returns err's text unless the chain carries an OS-level error
// (path, link or syscall errors embed absolute server paths), in which case
// the generic fallback is used. Details stay in the server log.
func safeMessage(err error, fallback string) string {
	var pe *fs.PathError
	var le *os.LinkError
	var se *os.SyscallError
	if errors.As(err, &pe) || errors.As(err, &le) || errors.As(err, &se) || errors.Is(err, fs.ErrPermission) {
		return fallback
	}
	return err.Error()
}

// insideScope reports whether basePath (relative to the base root) lies in
// the scope rooted at scopePath ("" = whole source).
func insideScope(basePath, scopePath string) bool {
	return scopePath == "" || basePath == scopePath || strings.HasPrefix(basePath, scopePath+"/")
}

// scopedPath presents a base-relative path relative to scopePath.
func scopedPath(basePath, scopePath string) string {
	if scopePath == "" {
		return basePath
	}
	if basePath == scopePath {
		return ""
	}
	return strings.TrimPrefix(basePath, scopePath+"/")
}

// derive returns (and caches) a view of base rooted at path and/or read-only.
func (h *Handler) derive(base *source.Source, path string, readOnly bool) (*source.Source, error) {
	key := derivedKey{id: base.ID, path: path, readOnly: readOnly}
	if v, ok := h.derived.Load(key); ok {
		return v.(*source.Source), nil
	}
	root := base.Root
	if path != "" {
		abs, err := base.Resolve(path)
		if err != nil {
			return nil, err
		}
		root = abs
	}
	s := base.Derive(root, readOnly)
	v, _ := h.derived.LoadOrStore(key, s)
	return v.(*source.Source), nil
}

// writeSourceError maps package errors to API errors.
func (h *Handler) writeSourceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, source.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, "invalid_path", "invalid path")
	case errors.Is(err, source.ErrInvalidName):
		writeError(w, http.StatusBadRequest, "invalid_name", "invalid name")
	case errors.Is(err, source.ErrBadRequest):
		writeError(w, http.StatusBadRequest, "bad_request", safeMessage(err, "bad request"))
	case errors.Is(err, source.ErrNotFound), errors.Is(err, source.ErrNotDir):
		writeError(w, http.StatusNotFound, "not_found", "no such file")
	case errors.Is(err, source.ErrExists):
		writeError(w, http.StatusConflict, "conflict", "destination exists")
	case errors.Is(err, source.ErrReadOnly):
		writeError(w, http.StatusForbidden, "read_only", "source is read-only")
	case errors.Is(err, source.ErrForbidden):
		if errors.Is(err, fs.ErrPermission) {
			h.log.Warn("permission denied", "method", r.Method, "path", r.URL.Path, "err", err)
		}
		writeError(w, http.StatusForbidden, "forbidden", safeMessage(err, "forbidden"))
	case errors.Is(err, source.ErrIsDir):
		writeError(w, http.StatusBadRequest, "bad_request", "is a directory")
	case errors.Is(err, preview.ErrUnsupported):
		writeError(w, http.StatusUnsupportedMediaType, "unsupported", "no preview for this type")
	case errors.Is(err, preview.ErrTooLarge):
		writeError(w, http.StatusUnsupportedMediaType, "unsupported", "image too large for preview")
	case errors.Is(err, preview.ErrBadSize):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())

	case errors.Is(err, auth.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, auth.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "username already exists")
	case errors.Is(err, auth.ErrLastAdmin):
		writeError(w, http.StatusBadRequest, "last_admin", "cannot remove, demote or disable the last admin")
	case errors.Is(err, auth.ErrAlreadySetup):
		writeError(w, http.StatusConflict, "already_setup", "setup has already been completed")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
	case errors.Is(err, auth.ErrBadInput):
		writeError(w, http.StatusBadRequest, "bad_request", strings.TrimPrefix(safeMessage(err, "bad request"), auth.ErrBadInput.Error()+": "))
	case errors.Is(err, auth.ErrExhausted):
		writeError(w, http.StatusGone, "exhausted", "download limit reached")
	case errors.Is(err, trash.ErrUnavailable):
		writeError(w, http.StatusConflict, "trash_unavailable", "the trash folder cannot be created in this source")
	case errors.Is(err, trash.ErrNotFound), errors.Is(err, trash.ErrBadID):
		writeError(w, http.StatusNotFound, "not_found", "no such trash item")
	case errors.Is(err, errUploadUnavailable):
		writeError(w, http.StatusConflict, "upload_unavailable", "the upload folder cannot be created in this source")
	case errors.Is(err, fs.ErrPermission):
		// Raw OS errors (e.g. os.Open on an unreadable file) that did not
		// pass through source.mapOSError.
		h.log.Warn("permission denied", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusForbidden, "forbidden", "forbidden")
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, "not_found", "no such file")
	default:
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "request body too large")
			return
		}
		h.log.Error("internal error", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}
