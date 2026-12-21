package geoip

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The delivery URL is signed, so a connection failure there must not repeat it.
func TestDownloader_TransportErrorOmitsURL(t *testing.T) {
	errDial := errors.New("connection refused")
	d := &Downloader{Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == deliveryHost {
			return nil, errDial
		}
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"https://" + deliveryHost + "/db?X-Amz-Signature=synthetic"}},
			Body:       http.NoBody,
			Request:    r,
		}, nil
	})}}
	_, _, _, err := d.get(context.Background(), "GeoLite2-City", "tar.gz", time.Time{})
	if !errors.Is(err, errDial) {
		t.Fatalf("get error = %v, want it to wrap the transport error", err)
	}
	if strings.Contains(err.Error(), "synthetic") {
		t.Errorf("get error %q repeats the signed URL", err)
	}
}
