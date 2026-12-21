package geoip

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type refreshCheck struct {
	CheckedAt time.Time `json:"checked_at"`
	Modified  time.Time `json:"modified"`
	Size      int64     `json:"size"`
}

func (d *Downloader) lastChecked(edition string, now time.Time) time.Time {
	if ValidateEdition(edition) != nil {
		return time.Time{}
	}
	dest := DatabasePath(d.Dir, edition)
	info, err := os.Stat(dest)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return time.Time{}
	}
	var check refreshCheck
	if !readSchedule(dest+".refresh", &check) || check.CheckedAt.After(now) ||
		!check.Modified.Equal(info.ModTime()) || check.Size != info.Size() {
		return time.Time{}
	}
	return check.CheckedAt
}

func (d *Downloader) saveCheck(edition string, now time.Time) error {
	dest := DatabasePath(d.Dir, edition)
	info, err := os.Stat(dest)
	if err != nil {
		return err
	}
	return writeSchedule(dest+".refresh", refreshCheck{CheckedAt: now, Modified: info.ModTime(), Size: info.Size()})
}

func (d *Downloader) loadCooldown(now time.Time) time.Time {
	var retryAt time.Time
	if !readSchedule(filepath.Join(d.Dir, ".download-retry"), &retryAt) ||
		!retryAt.After(now) || retryAt.Sub(now) > maxRateLimitDelay {
		return time.Time{}
	}
	return retryAt
}

func (d *Downloader) saveCooldown(retryAt time.Time) error {
	return writeSchedule(filepath.Join(d.Dir, ".download-retry"), retryAt)
}

func readSchedule(filename string, dest any) bool {
	f, err := os.Open(filename) //nolint:gosec // caller chooses a file within the configured GeoIP directory
	if err != nil {
		return false
	}
	defer f.Close()
	const maxScheduleBytes = 512
	b, err := io.ReadAll(io.LimitReader(f, maxScheduleBytes+1))
	return err == nil && len(b) <= maxScheduleBytes && json.Unmarshal(b, dest) == nil
}

func writeSchedule(filename string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(filename), ".geoip-schedule-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write geoip schedule: %w", err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	// A restart sees either the complete new state or the prior state.
	return os.Rename(f.Name(), filename)
}
