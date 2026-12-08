# internal/collector

Polling framework (scheduling, jitter, checkpoints, scrape self-obs) plus one subpackage per data
source. `internal/archtest` + `depguard` enforce collector isolation from `app`/`catalog`/`config`
and OTLP/SDK packages.

## Interfaces, scheduling and checkpoints

- `SnapshotCollector` reads point-in-time state; `WindowCollector` adds `CollectWindow` + `Lag()`.
  **Return a zero high-water mark on failure** so checkpoints never advance past unread windows.
- First ticks use an absolute stagger (`defaultStaggerWindow`, 3s), not a fraction of interval.
  Tick panics/errors are recovered, still emit scrape metrics, and never stop other collectors.
- Tailscale log windows are inclusive on both ends; window collectors hold a bounded `dedup.Set`.
- Atomic checkpoint writes live in `atomicfile.go` (`stagingNameBounds` shared by writer and
  `Lstat`-based sweeper); never simplify back to a predictable `<path>.tmp`.
- `StatusTracker` records ticks regardless of `WithSelfObs` (in-process admin view only).

## Adding a collector

Declare `metricdoc` descriptors in `catalog.go`, use `internal/semconv` / `internal/telemetry/semconv`
constants, take a narrow API interface, and wire into `internal/app/collectors.go` (gating window
collectors on `pollSource(cfg.Source)`) and `internal/catalog/catalog.go`.

- Call `apistate.Observe(e, c.tracker, c.Name(), opConst, apistate.Disposition{}, err, c.now())`
  before branching on `err` (`TestEveryRegisteredCollectorRecordsAPIState` enforces coverage).
  `flowlogs` is the only operation permitted `DisabledOn: []int{403}`. Per-entity subrequests
  aggregate into one tick entry under their bounded subrequest name (`device_posture`,
  `device_invites`, `user_invites`); emit nothing on zero attempts.

## Domain gotchas

- Put emission logic in shared processors (`flowlog`, `audit`), never in pollers, so poll and
  stream/webhook stay aligned.
- Cross-source dedup keys must stay content-based and time-free (streamed audit has no ns
  `eventTime`).
- Feature-gated collectors treat 403/feature-off as idle (`feature.enabled=0`, advance checkpoint,
  no error).
- `nodemetrics`: scrapes tailscaled port 5252 (`--webclient`); discovery unions with static targets
  (**static wins**) and preserves the prior active set on discovery error. `metric_allow`/`deny`
  and `drop_labels` (`instance` never dropped) apply only to forwarded passthrough samples.
- `cardinality.per_entity.*` toggles per-entity gauges (falling back to aggregates; key-expiry WARN
  still fires); `cardinality.flow.{collapse_external,node_dims}` control flow label cardinality.
