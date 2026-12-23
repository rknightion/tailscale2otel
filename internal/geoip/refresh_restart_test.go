package geoip

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

const restartEdition = "Fixture-Country"

// afterRefresh stops the real updater after it reports the loaded database.
// The report happens after the startup download pass and subsequent reload.
type afterRefresh struct {
	telemetry.Emitter
	cancel context.CancelFunc
}

func (e afterRefresh) Gauge(name, unit, description string, value float64, attrs telemetry.Attrs) {
	e.Emitter.Gauge(name, unit, description, value, attrs)
	if name == MetricBuildTime {
		e.cancel()
	}
}

func runRefreshPass(t *testing.T, d *Downloader, editions ...string) {
	t.Helper()
	db := mustOpen(t, Options{CountryPath: DatabasePath(d.Dir, restartEdition)})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	NewUpdater(UpdaterOptions{
		DB: db, Fetcher: d, Editions: editions, DownloadInterval: time.Hour,
		Emitter: afterRefresh{Emitter: telemetrytest.New().Emitter(), cancel: cancel},
	}).Run(ctx)
	if ctx.Err() != context.Canceled {
		t.Fatalf("startup refresh did not report a loaded database: %v", ctx.Err())
	}
}

func TestUpdater_RestartRespectsDownloadSchedule(t *testing.T) {
	lm := time.Date(2026, 7, 28, 18, 45, 34, 0, time.UTC)
	t.Run("fresh database", func(t *testing.T) {
		mm := &fakeMaxMind{
			archive:      tarball(t, restartEdition, readMMDB(t, countryDB)),
			lastModified: lm,
		}
		var calls atomic.Int64
		handler := mm.handler(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			handler.ServeHTTP(w, r)
		}))
		defer srv.Close()
		d := &Downloader{
			AccountID: "test-account", LicenseKey: "test-license", Endpoint: srv.URL,
			Dir: t.TempDir(), Timeout: time.Second,
		}
		runRefreshPass(t, d, restartEdition)
		if got := calls.Load(); got != 2 {
			t.Fatalf("cold start made %d requests, want archive and checksum", got)
		}
		freshDownloader := *d
		runRefreshPass(t, &freshDownloader, restartEdition)
		if got := calls.Load(); got != 2 {
			t.Errorf("warm restart contacted MaxMind again: %d total requests, want 2", got)
		}

		// A missing file overrides recent success. The second cold start must
		// download again so the loader has data to serve.
		if err := os.Remove(DatabasePath(d.Dir, restartEdition)); err != nil {
			t.Fatal(err)
		}
		coldDownloader := *d
		runRefreshPass(t, &coldDownloader, restartEdition)
		if got := calls.Load(); got != 4 {
			t.Errorf("restart without a database did not fetch archive and checksum: %d total requests, want 4", got)
		}
	})

	t.Run("rate limited account", func(t *testing.T) {
		var calls atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("Retry-After", time.Now().Add(2*time.Hour).UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer srv.Close()
		d := &Downloader{Endpoint: srv.URL, Dir: t.TempDir(), Timeout: time.Second}
		copyFile(t, countryDB, DatabasePath(d.Dir, restartEdition))

		runRefreshPass(t, d, restartEdition, "Fixture-ASN")
		if got := calls.Load(); got != 1 {
			t.Errorf("account cooldown did not stop the next edition: %d requests, want 1", got)
		}
		freshDownloader := *d
		runRefreshPass(t, &freshDownloader, restartEdition, "Fixture-ASN")
		if got := calls.Load(); got != 1 {
			t.Errorf("warm restart ignored Retry-After: %d total requests, want 1", got)
		}
	})
}

// Use the production HTTP handling with a simulated upstream and clock. Real
// network traffic and on-disk restart recovery are covered by the other test.
type refreshRoundTrip func(*http.Request) (*http.Response, error)

func (trip refreshRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	return trip(r)
}

func TestUpdater_RetriesWhenRateLimitExpires(t *testing.T) {
	dir := t.TempDir()
	dbPath := DatabasePath(dir, restartEdition)
	db := mustOpen(t, Options{CountryPath: dbPath})
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int64
		client := &http.Client{Transport: refreshRoundTrip(func(*http.Request) (*http.Response, error) {
			count := calls.Add(1)
			res := &http.Response{StatusCode: http.StatusNotModified, Header: make(http.Header), Body: http.NoBody}
			if count == 1 {
				res.StatusCode = http.StatusTooManyRequests
				res.Header.Set("Retry-After", "120")
			}
			return res, nil
		})}
		d := &Downloader{Endpoint: "https://example.com", Dir: dir, Client: client}
		u := NewUpdater(UpdaterOptions{
			DB: db, Fetcher: d, Editions: []string{restartEdition},
			DownloadInterval: time.Hour, ReloadInterval: time.Minute,
		})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go u.Run(ctx)

		synctest.Wait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("calls at startup = %d, want first HTTP request", got)
		}
		copyFile(t, countryDB, dbPath)
		time.Sleep(119 * time.Second)
		synctest.Wait()
		if db.Empty() {
			t.Error("local database was not reloaded while HTTP downloads were paused")
		}
		if got := calls.Load(); got != 1 {
			t.Errorf("retried before Retry-After expired: %d calls, want 1", got)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if got := calls.Load(); got != 2 {
			t.Errorf("retry did not occur at Retry-After deadline: %d calls, want 2", got)
		}
	})
}
