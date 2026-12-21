// Package aperturehttp makes direct, read-only requests to Aperture gateways.
package aperturehttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ValidEndpoint restricts a gateway URL to one exact HTTPS path without
// credentials or parameters.
func ValidEndpoint(endpoint, route string) bool {
	if strings.ContainsAny(endpoint, "?#%\\") || strings.ContainsFunc(endpoint, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return false
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" ||
		u.EscapedPath() != route || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n > 0
	}
	return true
}

// NewClient avoids proxies and redirects. A configured Tailscale DNS host can fall
// back to MagicDNS after a system DNS error. TLS still verifies the URL host.
func NewClient(endpoint string) *http.Client {
	transport := &http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 64 << 10,
	}
	u, err := url.Parse(endpoint)
	if err == nil && isTailscaleName(u.Hostname()) {
		dialer := net.Dialer{Timeout: 3 * time.Second}
		resolver := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, network, "100.100.100.100:53")
			},
		}
		transport.DialContext = magicDNSDial(u.Hostname(), dialer.DialContext, resolver.LookupNetIP)
	}
	return &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     transport,
	}
}

func canonicalHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

func isTailscaleName(host string) bool {
	labels := strings.Split(canonicalHost(host), ".")
	count := len(labels)
	return count >= 3 && labels[count-2] == "ts" && labels[count-1] == "net"
}

type dialFunc func(context.Context, string, string) (net.Conn, error)
type lookupFunc func(context.Context, string, string) ([]netip.Addr, error)

func magicDNSDial(host string, dial dialFunc, lookup lookupFunc) dialFunc {
	host = canonicalHost(host)
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, origErr := dial(ctx, network, address)
		if origErr == nil {
			return conn, nil
		}
		name, port, err := net.SplitHostPort(address)
		var dnsErr *net.DNSError
		if err != nil || canonicalHost(name) != host || !errors.As(origErr, &dnsErr) || ctx.Err() != nil {
			return nil, origErr
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		// The trailing dot suppresses local search suffixes.
		addrs, err := lookup(lookupCtx, "ip", host+".")
		if err != nil || len(addrs) == 0 {
			return nil, origErr
		}
		for _, addr := range addrs {
			conn, err = dial(ctx, network, net.JoinHostPort(addr.String(), port))
			if err == nil {
				return conn, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		return nil, err
	}
}

type statusError int

func (e statusError) HTTPStatus() int { return int(e) }
func (e statusError) Error() string   { return fmt.Sprintf("Aperture endpoint returned HTTP %d", int(e)) }

// Get reads a configured endpoint. The caller owns the response on success.
// All errors omit URLs and body content.
func Get(ctx context.Context, client *http.Client, endpoint, accept string) (*http.Response, error) {
	if endpoint == "" {
		return nil, errors.New("invalid Aperture endpoint")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid Aperture request")
	}
	req.Header.Set("Accept", accept)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("request to the Aperture endpoint failed")
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, statusError(resp.StatusCode)
	}
	return resp, nil
}
