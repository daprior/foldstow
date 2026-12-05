package auth

import "context"

// Via says how a request was authenticated.
const (
	ViaSession = "session"
	ViaBearer  = "bearer"
	ViaNone    = "none" // auth.mode: none
)

// Principal is the authenticated caller of a request.
type Principal struct {
	User *User
	Via  string
	// Scope caps what the caller may do: LevelWrite for sessions and mode
	// none, the token's scope for bearer requests.
	Scope string
	// SessionSecret is set for cookie sessions (used by logout and to keep
	// the current session on password change).
	SessionSecret string
	Token         *Token
}

// CanWrite reports whether the principal's scope allows mutations at all
// (grants may still restrict individual sources).
func (p *Principal) CanWrite() bool { return p != nil && p.Scope == LevelWrite }

// IsAdmin reports whether the principal is an admin user.
func (p *Principal) IsAdmin() bool { return p != nil && p.User.IsAdmin() }

type ctxKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// PrincipalFrom returns the request principal, or nil when unauthenticated.
func PrincipalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}

// Anonymous is the implicit admin used when auth.mode is none.
var Anonymous = &User{ID: 0, Username: "anonymous", DisplayName: "Anonymous", Role: RoleAdmin, Grants: []Grant{}}
