package infragrant

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTrustAnchors(t *testing.T) {
	const issuer = "https://infra.test"
	for _, endpoint := range []string{"", "http://infra.test/key", "https://a:b@infra.test/key", "https://infra.test/#x", "https://infra.test:0/keys", "file:///keys"} {
		if _, err := New(issuer, endpoint); err == nil {
			t.Fatalf("unexpected JWKS URL %q", endpoint)
		}
		if _, err := New(endpoint, issuer+"/jwks"); err == nil {
			t.Fatalf("unexpected issuer %q", endpoint)
		}
	}
	for _, endpoint := range []string{"https://infra.test/.well-known/jwks.json", "http://127.0.0.1:3000/keys", "http://[::1]:3401/jwks"} {
		if _, err := New(issuer, endpoint); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnavailableKeys(t *testing.T) {
	var redirected atomic.Bool
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/other", 302)
		case "/other":
			redirected.Store(true)
		case "/invalid":
			_, _ = w.Write([]byte(`{"keys":[{"kty":"EC","alg":"ES256","use":"sig","crv":"P-256","kid":"k","x":"AAAA","y":"AAAA"}]}`))
		case "/large":
			_, _ = w.Write([]byte(strings.Repeat("x", 65537)))
		default:
			w.WriteHeader(503)
		}
	})
	server := httptest.NewServer(h)
	defer server.Close()
	for _, path := range []string{"/redirect", "/invalid", "/large", "/unavailable"} {
		keys := keySet{endpoint: server.URL + path}
		if _, err := keys.lookup(t.Context(), "k"); err == nil {
			t.Fatal("accepted unavailable keys")
		}
	}
	if redirected.Load() {
		t.Fatal("followed JWKS redirect")
	}
}
