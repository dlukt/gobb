package clientip

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestResolveHonorsTrustedProxies(t *testing.T) {
	trusted := []netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("10.0.0.0/8"),
	}
	req := func(remote, xff, real string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		if real != "" {
			r.Header.Set("X-Real-IP", real)
		}
		return r
	}

	cases := []struct {
		name   string
		remote string
		xff    string
		real   string
		want   string
	}{
		{"direct", "192.0.2.10:1234", "203.0.113.1", "", "192.0.2.10"},
		{"trusted xff", "127.0.0.1:1234", "203.0.113.7, 10.0.0.5", "", "203.0.113.7"},
		{"trusted all xff", "127.0.0.1:1234", "10.0.0.4, 10.0.0.5", "", "10.0.0.4"},
		{"trusted real ip", "127.0.0.1:1234", "", "198.51.100.9", "198.51.100.9"},
		{"trusted malformed xff falls back", "127.0.0.1:1234", "not-an-ip", "", "127.0.0.1"},
		{"unmapped ipv4", "[::ffff:192.0.2.8]:80", "", "", "192.0.2.8"},
		{"ipv6 xff", "127.0.0.1:1234", "2001:db8::1", "", "2001:db8::1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Resolve(req(tc.remote, tc.xff, tc.real), trusted); got != tc.want {
				t.Fatalf("Resolve() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveJoinsRepeatedForwardedHeaders(t *testing.T) {
	trusted := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.1:1234"
	r.Header.Add("X-Forwarded-For", "203.0.113.7")
	r.Header.Add("X-Forwarded-For", "10.0.0.5")
	if got := Resolve(r, trusted); got != "203.0.113.7" {
		t.Fatalf("Resolve() = %q, want 203.0.113.7", got)
	}
}

func TestResolveWithoutTrustedProxiesIgnoresHeaders(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "192.0.2.50:4321"
	r.Header.Set("X-Forwarded-For", "203.0.113.1")
	if got := Resolve(r, nil); got != "192.0.2.50" {
		t.Fatalf("Resolve() = %q, want 192.0.2.50", got)
	}
}
