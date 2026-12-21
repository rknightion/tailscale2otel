package aperturehttp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"reflect"
	"testing"
)

func TestMagicDNSRetryScope(t *testing.T) {
	const gateway = "gateway.example.test"
	const ip = "100.64.0.1"
	primaryErr := &net.DNSError{Err: "no such host", Name: gateway, IsNotFound: true}
	for _, tc := range []struct {
		name, host string
		dialErr    error
		wantLookup bool
	}{
		{"configured host and system DNS failure", gateway, primaryErr, true},
		{"different host", "other.example.test", primaryErr, false},
		{"successful system connection", gateway, nil, false},
		{"connection failure", gateway, errors.New("connection refused"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left, right := net.Pipe()
			defer left.Close()
			defer right.Close()
			var dialed, lookups []string
			dial := magicDNSDial(gateway,
				func(_ context.Context, _, addr string) (net.Conn, error) {
					dialed = append(dialed, addr)
					if addr == ip+":8443" || tc.dialErr == nil {
						return left, nil
					}
					return nil, tc.dialErr
				},
				func(_ context.Context, network, host string) ([]netip.Addr, error) {
					lookups = append(lookups, network+" "+host)
					return []netip.Addr{netip.MustParseAddr(ip)}, nil
				})
			conn, err := dial(t.Context(), "tcp", tc.host+":8443")
			wantDial := []string{tc.host + ":8443"}
			if tc.wantLookup {
				wantDial = append(wantDial, ip+":8443")
				if conn != left || err != nil || !reflect.DeepEqual(lookups, []string{"ip " + gateway + "."}) {
					t.Fatalf("retry results: conn=%v err=%v lookups=%v", conn != nil, err, lookups)
				}
			} else if len(lookups) != 0 || !errors.Is(err, tc.dialErr) {
				t.Fatalf("lookup=%v err=%v, want original error %v", lookups, err, tc.dialErr)
			}
			if !reflect.DeepEqual(dialed, wantDial) {
				t.Fatalf("dialed=%v, want %v", dialed, wantDial)
			}
		})
	}
}
