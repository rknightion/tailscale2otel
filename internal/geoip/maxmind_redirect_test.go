package geoip

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The downloader follows a redirect only to the configured origin, keeping its
// credentials, or to MaxMind's documented HTTPS delivery host, without them.
func TestDownloader_RedirectPolicy(t *testing.T) {
	const delivery = "mm-prod-geoip-databases.a2649acb697e2c09b632799562c076f2.r2.cloudflarestorage.com"
	cases := []struct {
		name, endpoint, location string
		followed, authorized     bool
	}{
		{"delivery host", "", "https://" + delivery + "/db?signature=x", true, false},
		{"delivery host from mirror", "http://mirror.example", "https://" + delivery + "/db", true, false},
		{"same origin", "https://mirror.example", "https://mirror.example:443/files/db", true, true},
		{"delivery host over http", "", "http://" + delivery + "/db", false, false},
		{"delivery host on another port", "", "https://" + delivery + ":8443/db", false, false},
		{"scheme downgrade", "https://mirror.example", "http://mirror.example/db", false, false},
		{"another port", "https://mirror.example", "https://mirror.example:8443/db", false, false},
		{"subdomain", "https://mirror.example", "https://files.mirror.example/db", false, false},
		{"another host", "", "https://other.example/db", false, false},
		{"loopback address", "", "http://127.0.0.1/db", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var redirected []*http.Request
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				resp := &http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}
				if r.Response == nil {
					resp.StatusCode = http.StatusFound
					resp.Header.Set("Location", c.location)
					return resp, nil
				}
				redirected = append(redirected, r)
				resp.StatusCode = http.StatusNotModified
				return resp, nil
			})
			d := &Downloader{
				AccountID:  "test-account",
				LicenseKey: "test-license-key",
				Endpoint:   c.endpoint,
				Dir:        t.TempDir(),
				Client:     &http.Client{Transport: transport},
			}
			_, err := d.Fetch(context.Background(), "GeoLite2-Country")

			if !c.followed {
				if err == nil || !strings.Contains(err.Error(), "redirect refused") {
					t.Errorf("Fetch error = %v, want a refused redirect", err)
				}
				if len(redirected) != 0 {
					t.Errorf("redirect was followed to %s", redirected[0].URL.Redacted())
				}
				return
			}
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if len(redirected) != 1 {
				t.Fatalf("redirected requests = %d, want 1", len(redirected))
			}
			if got := redirected[0].Header.Get("Authorization") != ""; got != c.authorized {
				t.Errorf("Authorization sent = %v, want %v", got, c.authorized)
			}
		})
	}
}
