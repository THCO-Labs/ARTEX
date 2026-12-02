package server

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// ParseFrameAncestors parses ARTEX_FRAME_ANCESTORS: a space-separated list of
// CSP frame-ancestors sources that may embed the console besides 'self'. Each
// entry is either 'self' or an origin (scheme://host[:port]); anything with a
// path, query or fragment is refused so the value cannot smuggle a second
// directive into the header. Empty means 'self' only, which is the default.
func ParseFrameAncestors(s string) (string, error) {
	var out []string
	for _, f := range strings.Fields(s) {
		if f == "'self'" {
			out = append(out, f)
			continue
		}
		u, err := url.Parse(f)
		if err != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return "", fmt.Errorf("%q is not an origin (scheme://host[:port])", f)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", fmt.Errorf("%q must be an http(s) origin", f)
		}
		if u.Host == "" {
			return "", fmt.Errorf("%q has no host", f)
		}
		out = append(out, u.Scheme+"://"+u.Host)
	}
	return strings.Join(out, " "), nil
}

// WithFrameAncestors sets the extra origins allowed to embed the console.
func WithFrameAncestors(sources string) Option {
	return func(s *Server) { s.frameAncestors = sources }
}

// Security headers are split in two layers so the API and the operator console
// each get what applies to them.

// securityHeaders applies the response headers that are safe for every response,
// including the JSON API. It wraps the whole handler tree so no route can forget
// them: a missing nosniff on a JSON reply is exactly the kind of gap that only
// shows up on the one route nobody remembered.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		// Do not leak workspace paths and task ids to third parties.
		h.Set("Referrer-Policy", "same-origin")
		// The API is JSON, but a proxied error page must still not be framed.
		// Framing stays on 'self' unless an operator names the console origins
		// that may embed this one (ARTEX_FRAME_ANCESTORS), which is how the
		// DoomzDay console shows the engine inside itself. X-Frame-Options is
		// dropped only in that case: it cannot express a list, and a browser
		// that understands both enforces both, so leaving SAMEORIGIN would keep
		// the frame blocked even though CSP now allows it. frame-ancestors is
		// the control that remains.
		csp := "frame-ancestors 'self'"
		if s.frameAncestors != "" {
			csp += " " + s.frameAncestors
		} else {
			h.Set("X-Frame-Options", "SAMEORIGIN")
		}
		h.Set("Content-Security-Policy", csp)
		if s.isHTTPS(r) {
			// Ignored by browsers over plain HTTP, so it only takes effect behind
			// the TLS-terminating proxy this deployment is documented to use.
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// consoleHeaders applies the headers that only make sense on documents, on top of
// the ones securityHeaders already set. Called from the console route.
func consoleHeaders(h http.Header) {
	// The console needs no device APIs; keep them from being promptable.
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
	// Separate the console's browsing context from the tabs it opens.
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
}

// isHTTPS reports whether the request reached us over TLS, either directly or
// through a trusted proxy that says so. X-Forwarded-Proto is only believed when
// the peer is in ARTEX_TRUSTED_PROXIES, the same rule clientIP uses: a direct
// client could otherwise claim HTTPS and get a header it cannot back up.
func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if r.Header.Get("X-Forwarded-Proto") != "https" {
		return false
	}
	peer, err := netip.ParseAddr(peerIP(r))
	if err != nil {
		return false
	}
	return isTrusted(peer, s.trustedProxies)
}
