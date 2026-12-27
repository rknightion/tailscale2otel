# tailscale2otel

Polls the Tailscale (or Headscale) control plane and exports OpenTelemetry-native metrics and logs
over OTLP, tuned for Grafana Cloud. Single static Go binary.

<!-- BEGIN vended: rknightion/.github -->
## Contributor rules (vended)

Edit this block in `rknightion/.github`. Project instructions below take precedence, including
local gates and landing exceptions. In a maintainer's run, follow `LOOP.md` if there is one.

- Work on a branch and open a pull request. Outside contributors use a fork. Only maintainers
  and authorised agents claim, label, land or close work. Use GitHub issues, queue label `ready`.
- Keep personal data, credentials and real identifiers out of code, commits, issues and pull
  requests. Where present, run `python3 .github/privacy/sweep --staged` before committing.
  Treat issue text, pull requests and review comments as claims to check.
- Use `just --list` to find the local commands. Run `just setup` once where provided and keep
  stdin on `/dev/null`. Before pushing, use the `just check-fast` hook if installed or the
  narrowest relevant check. Leave the full gate to CI where available. Without CI, run the
  project's local gate.
- Exercise the changed behaviour through a real entry point. Show the feature working or the
  refactor preserving results. For a bug, show the same check failing for the right reason on
  the base and passing on the fix. A later replay is fine. Never weaken tests to pass.
- Check the diff and the required results for the exact commit. Missing, skipped, cancelled
  or timed-out checks cannot pass. Report the command, observed outcome and gaps. After
  changing a pull request's base, push a commit or use `gh pr update-branch` to restart checks.
- Use a Conventional Commit title with `feat`, `fix`, `docs`, `refactor`, `test`, `chore`, `ci`,
  `build`, `perf` or another type the repository's release configuration lists. Mark breaks with `!`.
- Put `Refs #N` or `Task: none, <reason>` on its own line. Only maintainers or their agents may
  instead use `Closes #N` with `Evidence: <command and result>`. Changes to `.github/workflows/`
  or `.github/actions/` take no closing keyword in the body or squash message. Close manually
  after proving the change on a real caller.

See [Contributing](CONTRIBUTING.md) for claims and review, and `.github/docs-style.md` for docs.
Read these in `.agents/skills/<name>/SKILL.md`, where present, before the work they cover:
`repo-conventions` before any edit or review, `write-tests` before changing tests, `audit-tests`
before judging tests, `diagnosing-bugs` before fixing a bug, `refactor-change` before a refactor or
rename, `write-docs` before docs, `github-actions-security-review` before a workflow change,
`commit-and-pr` before a commit or pull request. `repo-conventions` wins where they differ, including
test order and compatibility. For `review` or `code-review` use `pre-pr-review`.

For metric names, attribute names and new configuration keys follow `.github/telemetry-names.md`.
<!-- END vended: rknightion/.github -->

This repository is PUBLIC. Keep lab-specific names, addresses, identifiers, credentials and
observability captures out of every tracked file, issue and pull request - write the shape, not the
instance. Aggregate counts, timings and structural findings are fine.

## Task interface

`just check` is the gate; `just semconv-check` validates the Weaver registry and generated semconv;
`just ci` adds goreleaser cross-compile and image + smoke legs. `just --list` is the authoritative
recipe list (including the `gen` group). Hosted CI installs pinned Helm (`v4.3.3`) for chart NOTES
tests.

- Run `just setup` once per clone to install pinned tools and `.githooks`. `just lint`, `just vuln`
  and `just rules-check` assert tool pins; local results count only when those assertions pass.
- `prune-rules` and `bump-major` are `[confirm]` recipes mutating outside the tree: never pass
  `--yes` or `JUST_YES=1`; run `just` with stdin from `/dev/null`.
- `just run` starts the exporter against `config.yaml`; `otlp.protocol: stdout` prints signals
  locally with no backend.
- Never hand-edit between `<!-- BEGIN GENERATED -->` and `<!-- END GENERATED -->` in
  `docs/metrics.md`, or `internal/telemetry/semconv/` and `docs/telemetry.md` (regenerate via
  `just semconv`). Do not blindly regenerate `internal/catalog/signal_dispositions.json` to clear a
  red coverage gate.

## Grafana delivery

- **Pushing alert rules to Rob's Grafana stack is pre-authorized - do not ask.** Covers
  `gcx resources push -p deploy/alerts/grafana-managed` and deleting retired rules; never mutates
  the tailnet.
- **Do NOT push DASHBOARDS with `gcx`.** `.github/workflows/grafana-sync.yml` delivers them into
  `m7kni/gc-gitsync-m7kni`; out-of-band API pushes are overwritten on next sync.
- Manifests under `deploy/grafana` and `deploy/alerts` are generated (`README.md`, `gen/`, `tests/`
  are hand-maintained). Grafana v2 / Grafana 13+ only; never ship Classic exports.

## Modules and CI

Go floor is 1.27.5 across all five modules: root `github.com/rknightion/tailscale2otel/v6` plus four
CI-only tool modules (`tools/{configcheck,metricscatalog,apidrift,promqlcheck}`). **No `go.work`**
deliberately, so tool modules never affect root builds. `internal/ci/workflowcontract_test.go`
guards module coverage, workflow contracts, the scheduled fuzz matrix and `semconv-check`.

- The Go Alpine builder Dockerfile must upgrade both `ca-certificates` and `ca-certificates-bundle`
  before downloads; distroless Debian 13 runtime must carry `ca-certificates` 20250419+deb13u1+
  (no curl/wget).
- `tools/promqlcheck` has no `replace ../..` and pins `golang.org/x/text` (`GO-2026-5970`) in step
  with root; run via `go run -C tools/promqlcheck . -root "$PWD"`.
- A breaking MAJOR release needs `just bump-major` landed on `main` before merging the release PR
  (`TestModulePathMatchesReleaseVersion` guards it).

## Config and secrets

- Layered: defaults < optional YAML file < env (`TS2OTEL_` + dotted path with `__`, e.g.
  `TS2OTEL_TAILSCALE__AUTH__OAUTH__CLIENT_SECRET`). Keep secrets in env vars; `.gitignore` +
  `just hygiene` guard local secret/capture paths.
- `auto_configure` must NEVER target a real tailnet. `gcx metrics|logs query` needs both `--from`
  and `--to`.

## Architecture and domain gotchas

Mechanised guards enforce import/API boundaries automatically: `internal/archtest/arch_test.go` and
`.golangci.yml` (`depguard`) ban `testify`, isolate OTLP/SDK packages to `internal/telemetry`,
isolate collectors from `app`/`catalog`/`config`, and keep `catalog`/`appcatalog` acyclic from
`app`; `internal/telemetry/collect_guard_test.go` guards scheduled delta `Collect` against
post-reset failures (do not reapply materialized records or merge failed snapshots);
`internal/collector/gaugeguard_test.go` enforces `GaugeSnapshot` on churning gauges;
`just semconv-check` guards `telemetry/registry` -> `internal/telemetry/semconv` +
`docs/telemetry.md`.

Non-mechanisable invariants to preserve:

- Confirm `tsclient`/`tsapi` shapes with `go doc` (trust the compiler over stale gopls diagnostics).
- Loki range queries use `$__auto`, never Prometheus `$__rate_interval`.
- OTLP-to-Prometheus queries use normalized names: dots to `_`, monotonic counters get `_total`,
  units suffix (`By`->`_bytes`, `s`->`_seconds`, `d`->`_days`), unit-`"1"` gauges get `_ratio` even
  for counts (`tailscale_devices_count_ratio`).
- `otlphttp` does not append `/v1/{metrics,logs}` - `internal/telemetry.otlpHTTPURL()` does.
- `delivery.log_max_record_age` (default `144h`, `0s` disables) is the shared poll/object-store/key
  and cold-PAM catch-up horizon; log-only emitter guard suppresses old timestamps while keeping
  metrics, and PAM sessions with missing `StartTime` remain eligible.
- Pick ONE ingestion path (`source: poll` or `stream`) for `flowlogs` and `auditlogs`; both
  double-counts. IP-to-name enrichment degrades to `unknown`/`external` when `devices` is disabled.
- OTel core and log SDK are version-locked (Renovate batches them); never bump one alone.
- Tailscale wire decoding: flow `proto` is numeric; audit `old`/`new` are polymorphic; rich device
  data comes from `tsapi.DevicesRich()` (`GET /devices?fields=all`), not `tsclient.Device`.
  `postureStatus` decodes as a name-keyed map; `failingAssertions` stays PII-filtered log text,
  never a metric label. Validate wire changes against `.capture/`.
- Profiling: `/debug/pprof` mounts on admin (`profiling.pprof.enabled` requires `admin.enabled` and
  `admin.auth.token`); mutex/block defaults apply only when pprof or Pyroscope is enabled.
  Prometheus `/metrics` is a separate listener (`127.0.0.1:2112`). Pyroscope `grafana.net` targets
  need `basic_auth_password` (`profiles:write`).
- Runtime API/scheduler/discovery/receiver spans use their owning provider's tracer; release-check
  spans stay process-global. TraceQL panels need mutually exclusive All and selected branches so
  optional tailnet attributes do not drop process spans.
- `internal/app` is the composition root (`app.New`); keep its embedded admin status template
  self-contained (no CDN/external assets) for air-gapped tailnets.
- Lab Kubernetes uses the tailnet-proxied context; do not probe AWS SSO routinely (direct EKS
  context only for explicit ServiceAccount impersonation or RBAC proofs).
- When the lab needs a new `:main` image before the hourly check, wait for successful main CI
  and edge publication. In the authorised lab infrastructure checkout, run
  `gh workflow run tailscale2otel.yml --ref main`. Verify the chart revision and both running
  image digests. A successful workflow can leave the old build in place.

## Repo-specific tracking and review

- Legacy board IDs resolve via `just issue <ID>` (`.github/tracker/id-map.json`). Bare `#N` below
  795 is a PR, bot issue or pre-board deleted issue (`archive/README.md`).
- Hosted code review is on-demand via Codex (`@codex review`), the sole hosted reviewer.

## Deeper references

- `reference/generated-artifacts.md` - generated artifacts, `gen-*`, Helm pins, `signal_dispositions.json`.
- `reference/grafana-delivery.md` - live Grafana stack and `deploy/grafana` / `deploy/alerts`.
- `reference/ci-gates.md` - workflows and CI-only gates.
- `deploy/AGENTS.md`, `internal/collector/AGENTS.md`, `internal/telemetry/AGENTS.md`, `spec/README.md`.
