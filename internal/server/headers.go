package server

import (
	"net/http"
	"strings"
)

// apiCSP is the default policy for API responses (JSON, thumbnails, zips):
// nothing may load, nothing may run, nobody may frame it. Handlers that
// serve user files replace it with their own policy (see api.serveFile).
const apiCSP = "default-src 'none'; frame-ancestors 'none'; sandbox"

// securityHeaders sets conservative defaults on every response. They are
// written before the inner handler runs, so a handler can override any of
// them with Header().Set.
func securityHeaders(next http.Handler, spaCSP string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Content-Security-Policy", apiCSP)
		} else {
			h.Set("Content-Security-Policy", spaCSP)
		}
		next.ServeHTTP(w, r)
	})
}
