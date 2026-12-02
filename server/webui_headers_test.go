package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

// sharedHeaders apply to every response, API included.
var sharedHeaders = map[string]string{
	"X-Content-Type-Options":  "nosniff",
	"Referrer-Policy":         "same-origin",
	"X-Frame-Options":         "SAMEORIGIN",
	"Content-Security-Policy": "frame-ancestors 'self'",
}

// consoleOnlyHeaders must stay off the API: they are document headers.
var consoleOnlyHeaders = map[string]string{
	"Permissions-Policy":           "camera=(), microphone=(), geolocation=(), payment=(), usb=()",
	"Cross-Origin-Opener-Policy":   "same-origin",
	"Cross-Origin-Resource-Policy": "same-origin",
}

// An operator may name the console origins that are allowed to embed this one.
// That case is the only one where X-Frame-Options is dropped: it cannot express
// a list, and a browser that understands both would keep enforcing SAMEORIGIN.
func TestFrameAncestorsAllowNamedConsole(t *testing.T) {
	handler := (&Server{frameAncestors: "http://127.0.0.1:8095"}).Handler()

	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/", nil))
	sent := res.Result().Header
	if got, want := sent.Get("Content-Security-Policy"), "frame-ancestors 'self' http://127.0.0.1:8095"; got != want {
		t.Errorf("Content-Security-Policy = %q, want %q", got, want)
	}
	if got := sent.Get("X-Frame-Options"); got != "" {
		t.Errorf("X-Frame-Options = %q, want none when a console origin is named", got)
	}
}

func TestParseFrameAncestors(t *testing.T) {
	if got, err := ParseFrameAncestors(""); err != nil || got != "" {
		t.Fatalf("empty: got %q, %v; want empty", got, err)
	}
	if got, err := ParseFrameAncestors(" http://127.0.0.1:8095   https://ops.example "); err != nil ||
		got != "http://127.0.0.1:8095 https://ops.example" {
		t.Fatalf("origins: got %q, %v", got, err)
	}
	if got, err := ParseFrameAncestors("'self'"); err != nil || got != "'self'" {
		t.Fatalf("'self': got %q, %v", got, err)
	}
	for _, bad := range []string{
		"127.0.0.1:8095",                    // no scheme
		"http://127.0.0.1:8095/engine",      // a path is not an origin
		"javascript:alert(1)",               // wrong scheme
		"http://127.0.0.1:8095; script-src *", // cannot smuggle a directive
	} {
		if got, err := ParseFrameAncestors(bad); err == nil {
			t.Errorf("%q accepted as %q, want an error", bad, got)
		}
	}
}

func TestSharedHeadersEverywhere(t *testing.T) {
	handler := (&Server{}).Handler()

	for _, path := range []string{"/", "/settings/", "/api/health", "/api/stats"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		sent := res.Result().Header
		for name, want := range sharedHeaders {
			if got := sent.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", path, name, got, want)
			}
		}
	}
}

func TestConsoleOnlyHeaders(t *testing.T) {
	handler := (&Server{}).Handler()

	for _, path := range []string{"/", "/settings/"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		sent := res.Result().Header
		for name, want := range consoleOnlyHeaders {
			if got := sent.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", path, name, got, want)
			}
		}
	}

	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	sent := res.Result().Header
	for name := range consoleOnlyHeaders {
		if got := sent.Get(name); got != "" {
			t.Errorf("api: unexpected %s = %q", name, got)
		}
	}
}

// HSTS is only sent when the request is known to be HTTPS; over plain HTTP it is
// inert and would only add noise. X-Forwarded-Proto is believed only from a
// trusted proxy, so a direct client cannot claim HTTPS on its own.
func TestHSTSOnlyOverHTTPS(t *testing.T) {
	handler := (&Server{}).Handler()

	plain := httptest.NewRecorder()
	handler.ServeHTTP(plain, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := plain.Result().Header.Get("Strict-Transport-Security"); got != "" {
		t.Errorf("http: HSTS = %q, want none", got)
	}

	tlsReq := httptest.NewRequest(http.MethodGet, "/", nil)
	tlsReq.TLS = &tls.ConnectionState{}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, tlsReq)
	if got := res.Result().Header.Get("Strict-Transport-Security"); got == "" {
		t.Error("direct TLS: no HSTS header")
	}
}

// A trusted proxy saying HTTPS earns the header; an untrusted peer saying the
// same must not.
func TestHSTSFromTrustedProxy(t *testing.T) {
	trusted := &Server{trustedProxies: mustTrusted(t, "127.0.0.1/32")}
	handler := trusted.Handler()

	proxied := httptest.NewRequest(http.MethodGet, "/", nil)
	proxied.RemoteAddr = "127.0.0.1:5555"
	proxied.Header.Set("X-Forwarded-Proto", "https")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, proxied)
	if got := res.Result().Header.Get("Strict-Transport-Security"); got == "" {
		t.Error("trusted proxy: no HSTS header")
	}

	untrusted := (&Server{}).Handler()
	spoof := httptest.NewRequest(http.MethodGet, "/", nil)
	spoof.RemoteAddr = "127.0.0.1:5555"
	spoof.Header.Set("X-Forwarded-Proto", "https")
	res = httptest.NewRecorder()
	untrusted.ServeHTTP(res, spoof)
	if got := res.Result().Header.Get("Strict-Transport-Security"); got != "" {
		t.Errorf("untrusted peer: HSTS = %q, want none", got)
	}
}
