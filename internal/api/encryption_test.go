package api

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func tlsServer(t *testing.T, curves ...tls.CurveID) string {
	t.Helper()
	ts := httptest.NewUnstartedServer(http.NotFoundHandler())
	ts.TLS = &tls.Config{CurvePreferences: curves}
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestEncryptionCheck(t *testing.T) {
	pq := tlsServer(t)                  // Go's defaults, as Traefik and Caddy use
	classic := tlsServer(t, tls.X25519) // a proxy with an old curve list

	get := func(s *Server, r *http.Request) encryptionView {
		t.Helper()
		return s.encryption(r)
	}

	// Plain http at home only: nothing to check.
	if v := get(&Server{}, httptest.NewRequest("GET", "/admin/encryption", nil)); v.State != "none" || len(v.Checks) != 0 {
		t.Errorf("no HTTPS: %+v", v)
	}

	v := get(&Server{PublicURL: pq}, httptest.NewRequest("GET", "/admin/encryption", nil))
	if v.State != "on" || len(v.Checks) != 1 || v.Checks[0].Kind != "public" || v.Checks[0].KeyExchange != "X25519MLKEM768" {
		t.Errorf("post-quantum public address: %+v", v)
	}

	v = get(&Server{PublicURL: classic}, httptest.NewRequest("GET", "/admin/encryption", nil))
	if v.State != "off" || v.Checks[0].PostQuantum || v.Checks[0].KeyExchange != "X25519" {
		t.Errorf("classic public address: %+v", v)
	}

	// The page opened through another HTTPS address behind a proxy.
	r := httptest.NewRequest("GET", "/admin/encryption", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", strings.TrimPrefix(classic, "https://"))
	v = get(&Server{PublicURL: pq}, r)
	if v.State != "partly" || len(v.Checks) != 2 || v.Checks[1].Kind != "current" || v.Checks[1].PostQuantum {
		t.Errorf("mixed: %+v", v)
	}

	// An address the server can't reach isn't counted either way.
	v = get(&Server{PublicURL: "https://127.0.0.1:1"}, httptest.NewRequest("GET", "/admin/encryption", nil))
	if v.State != "unknown" || v.Checks[0].Problem == "" {
		t.Errorf("unreachable: %+v", v)
	}
}
