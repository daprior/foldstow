package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Names used on the wire.
const (
	CookieName   = "foldstow_session"
	ClientHeader = "X-Foldstow-Client"
	ClientValue  = "web"
)

// Authenticator resolves principals and enforces access rules.
type Authenticator struct {
	// Store is nil when Mode is "none".
	Store      *Store
	Mode       string // "local" or "none"
	SessionTTL time.Duration
	Logger     *slog.Logger
	// Deny is called to write an error response. It is injected by the API
	// package so error bodies share one format.
	Deny func(w http.ResponseWriter, status int, code, message string)
}

// None returns an Authenticator for auth.mode none.
func None() *Authenticator {
	return &Authenticator{Mode: "none"}
}

// Enabled reports whether real authentication is on.
func (a *Authenticator) Enabled() bool { return a != nil && a.Mode != "none" && a.Store != nil }

func (a *Authenticator) deny(w http.ResponseWriter, status int, code, msg string) {
	if a.Deny != nil {
		a.Deny(w, status, code, msg)
		return
	}
	http.Error(w, msg, status)
}

func (a *Authenticator) log() *slog.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return slog.Default()
}

// Authenticate resolves the request principal (cookie or bearer) into the
// context without rejecting anything. Sliding session renewal re-issues
// the cookie here.
func (a *Authenticator) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.Enabled() {
			p := &Principal{User: Anonymous, Via: ViaNone, Scope: LevelWrite}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
			return
		}
		ctx := r.Context()
		if h := r.Header.Get("Authorization"); h != "" {
			scheme, secret, ok := strings.Cut(h, " ")
			if ok && strings.EqualFold(scheme, "Bearer") {
				secret = strings.TrimSpace(secret)
				u, t, err := a.Store.LookupToken(ctx, secret)
				switch {
				case err == nil:
					p := &Principal{User: u, Via: ViaBearer, Scope: t.Scope, Token: t}
					next.ServeHTTP(w, r.WithContext(WithPrincipal(ctx, p)))
					return
				case errors.Is(err, ErrNotFound):
					// fall through: unauthenticated
				default:
					a.log().Error("token lookup", "err", err)
					a.deny(w, http.StatusInternalServerError, "internal", "internal error")
					return
				}
			}
			next.ServeHTTP(w, r)
			return
		}
		if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
			u, _, renewed, err := a.Store.LookupSession(ctx, c.Value, a.SessionTTL)
			switch {
			case err == nil:
				if renewed {
					a.SetSessionCookie(w, r, c.Value)
				}
				p := &Principal{User: u, Via: ViaSession, Scope: LevelWrite, SessionSecret: c.Value}
				next.ServeHTTP(w, r.WithContext(WithPrincipal(ctx, p)))
				return
			case errors.Is(err, ErrNotFound):
				a.ClearSessionCookie(w, r)
			default:
				a.log().Error("session lookup", "err", err)
				a.deny(w, http.StatusInternalServerError, "internal", "internal error")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Require rejects unauthenticated requests (401 unauthorized) and enforces
// the CSRF header on cookie-authenticated and auth.mode none mutations
// (403 csrf).
func (a *Authenticator) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := PrincipalFrom(r.Context())
		if p == nil {
			a.deny(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		// Cookie sessions and auth.mode none are both "ambient" authority a
		// cross-site page could borrow; bearer tokens are not.
		if p.Via != ViaBearer && isMutating(r.Method) && r.Header.Get(ClientHeader) != ClientValue {
			a.deny(w, http.StatusForbidden, "csrf", "missing "+ClientHeader+": "+ClientValue+" header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireClientHeader enforces the CSRF header on unauthenticated POST
// endpoints (login, setup, share unlock). Without it a cross-site form with
// a text/plain body shaped like JSON could log a victim's browser into an
// attacker's account, or claim a fresh instance's first admin.
func (a *Authenticator) RequireClientHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isMutating(r.Method) && r.Header.Get(ClientHeader) != ClientValue {
			a.deny(w, http.StatusForbidden, "csrf", "missing "+ClientHeader+": "+ClientValue+" header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireSession additionally rejects bearer-token callers (403 forbidden):
// account management is for browser sessions only.
func (a *Authenticator) RequireSession(next http.Handler) http.Handler {
	return a.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := PrincipalFrom(r.Context()); p.Via == ViaBearer {
			a.deny(w, http.StatusForbidden, "forbidden", "this endpoint requires a browser session, not an API token")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// RequireAdmin rejects non-admins (403 forbidden). Admin mutations (creating
// users, resetting passwords, changing grants) require a browser session: a
// leaked API token must not be enough to take over the instance.
func (a *Authenticator) RequireAdmin(next http.Handler) http.Handler {
	return a.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := PrincipalFrom(r.Context())
		if !p.IsAdmin() {
			a.deny(w, http.StatusForbidden, "forbidden", "admin role required")
			return
		}
		if p.Via == ViaBearer && isMutating(r.Method) {
			a.deny(w, http.StatusForbidden, "forbidden", "admin changes require a browser session, not an API token")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func isMutating(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// IsSecure reports whether the request arrived over HTTPS, directly or via
// a proxy that sets X-Forwarded-Proto.
func IsSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if i := strings.IndexByte(proto, ','); i >= 0 {
		proto = proto[:i]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// SetSessionCookie writes the session cookie.
func (a *Authenticator) SetSessionCookie(w http.ResponseWriter, r *http.Request, secret string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    secret,
		Path:     "/",
		HttpOnly: true,
		Secure:   IsSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(a.SessionTTL / time.Second),
	})
}

// ClearSessionCookie expires the session cookie.
func (a *Authenticator) ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   IsSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// ClientIP returns the direct peer's IP without port. Proxy headers are not
// consulted; see ClientIPResolver for deployments behind a trusted proxy.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return strings.Trim(host, "[]")
}

// ClientIPResolver determines the client IP, honouring X-Forwarded-For /
// X-Real-IP only when the direct peer is one of the trusted proxies.
type ClientIPResolver struct {
	trusted []*net.IPNet
}

// NewClientIPResolver parses CIDRs (or bare IPs) into a resolver. An empty
// list trusts nobody, i.e. the peer address is always used.
func NewClientIPResolver(cidrs []string) (*ClientIPResolver, error) {
	res := &ClientIPResolver{}
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !strings.Contains(c, "/") {
			ip := net.ParseIP(c)
			if ip == nil {
				return nil, fmt.Errorf("trusted proxy %q is not an IP or CIDR", c)
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			c = fmt.Sprintf("%s/%d", ip, bits)
		}
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy %q: %w", c, err)
		}
		res.trusted = append(res.trusted, n)
	}
	return res, nil
}

// Trusted reports whether ip is a configured proxy.
func (c *ClientIPResolver) Trusted(ip net.IP) bool {
	if c == nil || ip == nil {
		return false
	}
	for _, n := range c.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// ClientIP returns the client address for r: the rightmost X-Forwarded-For
// entry that is not itself a trusted proxy (or X-Real-IP) when the peer is
// trusted, else the peer. A nil resolver behaves like ClientIP.
func (c *ClientIPResolver) ClientIP(r *http.Request) string {
	peer := ClientIP(r)
	if c == nil || len(c.trusted) == 0 || !c.Trusted(net.ParseIP(peer)) {
		return peer
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(parts[i])
			ip := net.ParseIP(cand)
			if ip == nil {
				break // malformed: stop trusting the chain
			}
			if !c.Trusted(ip) {
				return ip.String()
			}
		}
	}
	// X-Real-IP only when the proxy sent no X-Forwarded-For at all; a client
	// cannot then smuggle a value past a proxy that appends to XFF.
	if r.Header.Get("X-Forwarded-For") == "" {
		if real := strings.TrimSpace(r.Header.Get("X-Real-IP")); real != "" {
			if ip := net.ParseIP(real); ip != nil {
				return ip.String()
			}
		}
	}
	return peer
}

// IsPrivateAddr reports whether ip is loopback, link-local, RFC 1918,
// CGNAT (100.64/10) or IPv6 ULA: the places a fresh instance may be claimed
// from without an explicit opt-in.
func IsPrivateAddr(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		return v4[0] == 100 && v4[1]&0xC0 == 64 // 100.64.0.0/10
	}
	return false
}

// RateLimiter is a fixed-window per-key limiter that counts failures: a key
// is blocked once Limit failures were recorded within Window. Expired
// buckets are swept at most once per window, and the table is bounded so an
// attacker cycling keys cannot grow it without limit.
type RateLimiter struct {
	Limit  int
	Window time.Duration
	Now    func() time.Time
	// MaxKeys bounds the table (default 50 000).
	MaxKeys int

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	start time.Time
	count int
}

// NewRateLimiter builds a limiter allowing limit failures per window per key.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{Limit: limit, Window: window, Now: time.Now, MaxKeys: 50000, buckets: map[string]*bucket{}}
}

// sweep drops expired buckets; it runs at most once per window unless the
// table is over its cap.
func (l *RateLimiter) sweep(now time.Time, force bool) {
	if !force && now.Sub(l.lastSweep) < l.Window {
		return
	}
	l.lastSweep = now
	for k, b := range l.buckets {
		if now.Sub(b.start) >= l.Window {
			delete(l.buckets, k)
		}
	}
}

// Blocked reports whether key has reached the failure limit in the current
// window. It records nothing.
func (l *RateLimiter) Blocked(key string) bool {
	now := l.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now, false)
	b := l.buckets[key]
	return b != nil && now.Sub(b.start) < l.Window && b.count >= l.Limit
}

// Fail records a failure for key.
func (l *RateLimiter) Fail(key string) {
	now := l.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now, false)
	b := l.buckets[key]
	if b == nil || now.Sub(b.start) >= l.Window {
		if len(l.buckets) >= l.maxKeys() {
			l.sweep(now, true)
			for k := range l.buckets { // still full: evict arbitrary entries
				if len(l.buckets) < l.maxKeys() {
					break
				}
				delete(l.buckets, k)
			}
		}
		l.buckets[key] = &bucket{start: now, count: 1}
		return
	}
	b.count++
}

// Reset forgets a key (e.g. after a successful login).
func (l *RateLimiter) Reset(key string) {
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}

func (l *RateLimiter) maxKeys() int {
	if l.MaxKeys <= 0 {
		return 50000
	}
	return l.MaxKeys
}

// Allow is Blocked+Fail in one step for callers that count every event.
func (l *RateLimiter) Allow(key string) bool {
	if l.Blocked(key) {
		return false
	}
	l.Fail(key)
	return true
}

// Deny writes the standard 429 response.
func RateLimited(w http.ResponseWriter, deny func(w http.ResponseWriter, status int, code, message string)) {
	w.Header().Set("Retry-After", "60")
	deny(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again in a minute")
}

// Bootstrap creates the first admin from config when the database is empty.
// It is a no-op when users exist or no credentials are configured.
func (a *Authenticator) Bootstrap(ctx context.Context, username, password string) error {
	if !a.Enabled() || username == "" {
		return nil
	}
	empty, err := a.Store.SetupRequired(ctx)
	if err != nil {
		return err
	}
	if !empty {
		return nil
	}
	u, err := a.Store.CreateFirstAdmin(ctx, NewUser{Username: username, Password: password})
	if err != nil {
		if errors.Is(err, ErrAlreadySetup) {
			return nil
		}
		return err
	}
	a.log().Info("created initial admin from configuration", "username", u.Username)
	return nil
}
