package auth

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Roles.
const (
	RoleTraveller = "traveller"
	RoleBuddy     = "buddy"
	RoleAdmin     = "admin"
)

// Principal is the authenticated caller.
type Principal struct {
	UserID    string
	Roles     []string
	SessionID string
	// MFAOK: the token carries a second factor, or the policy doesn't
	// require one.
	MFAOK bool
}

// HasRole reports whether the caller holds role.
func (p Principal) HasRole(role string) bool { return slices.Contains(p.Roles, role) }

type principalKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the caller, if the request was authenticated.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// MustPrincipal returns the caller. Use only behind RequireAuth.
func MustPrincipal(ctx context.Context) Principal {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		panic("auth.MustPrincipal called on an unauthenticated request")
	}
	return p
}

// RequireAuth rejects requests without a valid bearer token with 401.
func RequireAuth(v *Verifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := bearer(r)
			if !ok {
				unauthorized(w, r, "missing bearer token")
				return
			}
			c, err := v.Verify(raw)
			if err != nil {
				logging.FromContext(r.Context()).Info("access token rejected", "reason", err.Error())
				unauthorized(w, r, "invalid or expired access token")
				return
			}
			ctx := WithPrincipal(r.Context(), Principal{UserID: c.Subject, Roles: c.Roles, SessionID: c.SessionID,
				MFAOK: c.HasMFA() || !v.AdminMFA})
			ctx = logging.WithLogger(ctx, logging.FromContext(ctx).With("user_id", c.Subject))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// OptionalAuth authenticates the caller when an Authorization header is
// present (rejecting an invalid one) and lets anonymous requests through.
func OptionalAuth(v *Verifier) func(http.Handler) http.Handler {
	required := RequireAuth(v)
	return func(next http.Handler) http.Handler {
		withAuth := required(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				next.ServeHTTP(w, r)
				return
			}
			withAuth.ServeHTTP(w, r)
		})
	}
}

// RequireRole rejects authenticated callers lacking role with 403. Use it
// inside RequireAuth.
func RequireRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := PrincipalFrom(r.Context())
			if !ok {
				unauthorized(w, r, "authentication required")
				return
			}
			if !p.HasRole(role) {
				httpx.Error(w, r, http.StatusForbidden, httpx.CodeForbidden, "this action needs the "+role+" role")
				return
			}
			if role == RoleAdmin && !p.MFAOK {
				httpx.Error(w, r, http.StatusForbidden, "mfa-required",
					"admin actions need two-factor authentication: verify a code at POST /v1/auth/mfa/verify, then refresh the access token")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func bearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	const prefix = "bearer "
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(h[len(prefix):]), true
}

func unauthorized(w http.ResponseWriter, r *http.Request, detail string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="travelbuddy"`)
	httpx.Error(w, r, http.StatusUnauthorized, httpx.CodeUnauthorized, detail)
}
