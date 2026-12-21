package geoip

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

// Fetcher is the narrow view of the MaxMind downloader the updater needs, so the
// schedule can be tested without an HTTP server. *Downloader satisfies it.
type Fetcher interface {
	Fetch(ctx context.Context, edition string) (DownloadResult, error)
}

// UpdaterOptions configures an Updater.
type UpdaterOptions struct {
	// DB is the database set to reload. Required.
	DB *DB
	// Fetcher downloads databases from MaxMind. Nil disables downloading, which
	// is the operator-managed path: something else (a geoipupdate cron, a
	// sidecar, a mounted volume) writes the files and the reload tick notices.
	Fetcher Fetcher
	// Editions are the MaxMind edition IDs to download. Ignored when Fetcher is nil.
	Editions []string
	// DownloadInterval is how often to ask MaxMind for a newer database. Zero
	// disables repeats (an eligible download can still run at startup).
	DownloadInterval time.Duration
	// ReloadInterval is how often to re-stat the configured paths and hot-swap a
	// changed file. Zero disables it.
	ReloadInterval time.Duration
	// Logger receives the update loop's INFO/WARN lines. Nil uses slog.Default.
	Logger *slog.Logger
	// Emitter, when non-nil, receives self-observability metrics on each tick.
	// Nil disables emission; the admin status page reads Stats() either way.
	Emitter telemetry.Emitter
}

// Updater keeps a DB current: it downloads fresh databases from MaxMind (when
// configured) and hot-swaps any file that has changed on disk.
//
// The two schedules are deliberately independent, because they answer different
// questions. DownloadInterval is "has MaxMind published a newer build?" — a
// network question, answered with a conditional request, worth asking about
// daily since GeoLite2 rebuilds twice a week. ReloadInterval is "has the file on
// disk changed?" — a local stat, and the only thing that makes the
// operator-managed path work at all. Setting one does not imply the other.
type Updater struct {
	db               *DB
	fetcher          Fetcher
	editions         []string
	downloadInterval time.Duration
	reloadInterval   time.Duration
	logger           *slog.Logger
	emitter          telemetry.Emitter
}

// NewUpdater returns an Updater; call Run to start it.
func NewUpdater(opts UpdaterOptions) *Updater {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Updater{
		db:               opts.DB,
		fetcher:          opts.Fetcher,
		editions:         opts.Editions,
		downloadInterval: opts.DownloadInterval,
		reloadInterval:   opts.ReloadInterval,
		logger:           logger,
		emitter:          opts.Emitter,
	}
}

// Run drives the update loop until ctx is canceled. It never returns an error:
// a failed download cannot take down enrichment or stop local file reloads.
func (u *Updater) Run(ctx context.Context) {
	schedule := u.newDownloadSchedule()
	u.update(ctx, &schedule)

	var downloadTimer *time.Timer
	var downloadC, reloadC <-chan time.Time
	if u.downloadInterval > 0 && u.fetcher != nil && len(u.editions) > 0 {
		downloadTimer = time.NewTimer(schedule.wait())
		defer downloadTimer.Stop()
		downloadC = downloadTimer.C
	}
	if u.reloadInterval > 0 {
		t := time.NewTicker(u.reloadInterval)
		defer t.Stop()
		reloadC = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-downloadC:
			u.update(ctx, &schedule)
			downloadTimer.Reset(schedule.wait())
		case <-reloadC:
			u.reload()
			u.report()
		}
	}
}

// downloadSchedule keeps one deadline per edition and a single pause for the
// download directory. A MaxMind 429 can indicate an account-wide limit.
type downloadSchedule struct {
	next    map[string]time.Time
	retryAt time.Time
}

func (u *Updater) newDownloadSchedule() downloadSchedule {
	s := downloadSchedule{next: make(map[string]time.Time, len(u.editions))}
	now := time.Now()
	d, persistent := u.fetcher.(*Downloader)
	if persistent {
		s.retryAt = d.loadCooldown(now)
	}
	for _, edition := range u.editions {
		s.next[edition] = now
		if persistent && u.downloadInterval > 0 {
			if checked := d.lastChecked(edition, now); !checked.IsZero() {
				s.next[edition] = checked.Add(u.downloadInterval)
			}
		}
	}
	return s
}

func (s *downloadSchedule) wait() time.Duration {
	var earliest time.Time
	for _, at := range s.next {
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}
	if s.retryAt.After(earliest) {
		earliest = s.retryAt
	}
	return time.Until(earliest)
}

func (u *Updater) update(ctx context.Context, schedule *downloadSchedule) {
	if u.fetcher != nil {
		u.download(ctx, schedule)
	}
	u.reload()
	u.report()
}

func (u *Updater) download(ctx context.Context, s *downloadSchedule) {
	d, persistent := u.fetcher.(*Downloader)
	for _, edition := range u.editions {
		now := time.Now()
		if ctx.Err() != nil || now.Before(s.retryAt) {
			return
		}
		if now.Before(s.next[edition]) {
			continue
		}
		res, err := u.fetcher.Fetch(ctx, edition)
		now = time.Now()
		u.db.ObserveDownload(u.emitter, edition, res, err)
		if limited, ok := errors.AsType[*rateLimitError](err); ok {
			s.retryAt = now.Add(rateLimitDelay(limited.retryAfter))
			if persistent {
				u.reportScheduleError(d.saveCooldown(s.retryAt))
			}
			u.logger.Warn("geoip database download failed; keeping the installed database",
				"edition", edition, "error", err, "retry_at", s.retryAt)
			return
		}
		s.next[edition] = now.Add(u.downloadInterval)
		switch {
		case err != nil:
			u.logger.Warn("geoip database download failed; keeping the installed database",
				"edition", edition, "error", err)
		default:
			if persistent {
				u.reportScheduleError(d.saveCheck(edition, now))
			}
			if res.Updated {
				u.logger.Info("geoip database updated",
					"edition", edition, "path", res.Path, "build_time", res.BuildTime)
			} else {
				u.logger.Debug("geoip database is already current", "edition", edition)
			}
		}
	}
}

func rateLimitDelay(hint time.Duration) time.Duration {
	if hint <= 0 {
		// A 429 without useful guidance can mean that the account hit its daily
		// quota. Space retries beyond a day, with jitter between replicas.
		return 24*time.Hour + rand.N(10*time.Minute) //nolint:gosec // Scheduling jitter does not require cryptographic randomness.
	}
	// A near-zero delay on a repeating 429 would otherwise hot-loop.
	return min(max(hint, time.Minute), maxRateLimitDelay)
}

func (u *Updater) reportScheduleError(err error) {
	if err != nil {
		u.logger.Warn("could not persist the geoip download schedule", "error", err)
	}
}

func (u *Updater) reload() {
	changed, err := u.db.Reload()
	if err != nil {
		u.logger.Warn("geoip database reload failed; keeping the loaded database", "error", err)
		return
	}
	if changed {
		s := u.db.Stats()
		u.logger.Info("geoip databases reloaded",
			"country_build_time", s.CountryBuildTime, "asn_build_time", s.ASNBuildTime)
	}
}

func (u *Updater) report() {
	if u.emitter != nil {
		u.db.Report(u.emitter)
	}
}
