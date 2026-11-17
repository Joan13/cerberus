// Package auth – HTTP middleware helpers for the Cerberus API server.
package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type contextKey int

const claimsKey contextKey = 1

// Middleware wraps an http.Handler and enforces Bearer token authentication.
// Unauthenticated requests receive a 401 JSON response.
func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := extractBearer(r)
		if token == "" {
			writeAuthError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}

		claims, err := m.Validate(token)
		if err != nil {
			status := http.StatusUnauthorized
			msg := "invalid token"
			if err == ErrTokenExpired {
				msg = "token expired"
			}
			writeAuthError(w, status, msg)
			return
		}

		// Inject claims into the request context so handlers can use them.
		ctx := context.WithValue(r.Context(), claimsKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireRoleMiddleware wraps an http.Handler and additionally enforces a
// minimum role level. Must be chained after Middleware.
func RequireRoleMiddleware(role Role, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims := ClaimsFromContext(r.Context())
		if claims == nil {
			writeAuthError(w, http.StatusUnauthorized, "not authenticated")
			return
		}
		if err := RequireRole(claims, role); err != nil {
			writeAuthError(w, http.StatusForbidden, "insufficient privileges")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ClaimsFromContext retrieves authenticated claims from the request context.
// Returns nil if the request was not authenticated.
func ClaimsFromContext(ctx context.Context) *Claims {
	val, _ := ctx.Value(claimsKey).(*Claims)
	return val
}

// extractBearer parses the authentication token from either the Authorization
// header (Bearer <token>) or from the URL query parameters (?token=... or ?auth=...).
// Query parameter support is required for HTML <img>, <video>, and download elements
// which cannot set custom HTTP request headers.
func extractBearer(r *http.Request) string {
	hdr := r.Header.Get("Authorization")
	if hdr != "" {
		parts := strings.SplitN(hdr, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			return strings.TrimSpace(parts[1])
		}
	}

	// Fallback to URL query parameter for browser media tags (<img>, <video>) and downloads
	if qToken := r.URL.Query().Get("token"); qToken != "" {
		return strings.TrimSpace(qToken)
	}
	if qAuth := r.URL.Query().Get("auth"); qAuth != "" {
		return strings.TrimSpace(qAuth)
	}

	return ""
}

// writeAuthError writes a JSON error response.
func writeAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
