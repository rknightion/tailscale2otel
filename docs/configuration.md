---
title: Configuration
description: Full key-by-key configuration reference for tailscale2otel — layered defaults, YAML, and TS2OTEL_* environment variables
kind: reference
reader: operator
---

# Configuration Reference

This is the exhaustive, per-key reference for `tailscale2otel` configuration. It is the companion to
two other docs:

- **[`config.example.yaml`](https://github.com/rknightion/tailscale2otel/blob/main/config.example.yaml)** - a commented starter showing the common knobs.
  The fastest way to get started.
- **[`docs/metrics.md`](./metrics.md)** - every metric and log signal the exporter emits (and the
  OTLP→Prometheus name normalization you query in Grafana Cloud).

Use this page when you need the precise meaning, default, valid values, and gotchas of a specific
setting.

> This file is **hand-maintained** (unlike `docs/metrics.md`, which is generated). If you change the
> config schema in `internal/config/`, update this page too.

## Layered configuration

Configuration is loaded in three layers, lowest precedence first:

1. **Built-in defaults** - the exporter runs without a config file; any key you do not set keeps its
   default (defined in [`internal/config/defaults.go`](https://github.com/rknightion/tailscale2otel/blob/main/internal/config/defaults.go)).
2. **YAML file** (optional) - pass `-config path/to/file.yaml`; the file overrides defaults for any
   key it mentions. A non-existent path passed with `-config` is an error; omitting `-config`
   entirely is not.
3. **Environment variables** - highest precedence; override both defaults and the file.

## Environment-variable convention

Scalar fields and simple lists are settable via environment variables, so common container
deployments need no mounted config file. Maps and lists of structured entries remain file-only. The
environment layer overrides any file that is present, so secrets can stay outside YAML.

To name a variable, take the dotted config key, prefix it with `TS2OTEL_`, uppercase it and replace
each `.` with `__` (a single `_` inside a name is preserved):

```text
tailscale.auth.oauth.client_secret  ->  TS2OTEL_TAILSCALE__AUTH__OAUTH__CLIENT_SECRET
collectors.flowlogs.interval        ->  TS2OTEL_COLLECTORS__FLOWLOGS__INTERVAL
```

Every variable name is listed in the generated [environment-variable reference](env-vars.md).

Blank environment values for non-optional boolean and numeric fields are ignored with an advisory,
leaving the file or built-in default in place. Optional boolean fields are not affected.

### Credential values and `*_file` siblings

Every credential accepts either its value key or the mounted-file `*_file`
sibling. This is deliberately **not** an exception to the normal environment
precedence rule: supplying both is refused at startup rather than silently
choosing one credential source. The diagnostic names the specific `TS2OTEL_*`
variable when environment supplied a side of the collision, otherwise it names
the configured secret-file path. It never prints a credential value.

### Scalar lists

Fields whose type is a list of strings accept a **comma-separated value** as an env var. Examples:

```sh
TS2OTEL_TAILSCALE__AUTH__OAUTH__SCOPES=all:read,log_streaming
TS2OTEL_COLLECTORS__NODE_METRICS__METRIC_ALLOW=tailscaled_inbound.*,tailscaled_outbound.*
TS2OTEL_COLLECTORS__NODE_METRICS__DROP_LABELS=job,prometheus_replica
TS2OTEL_COLLECTORS__NODE_METRICS__DISCOVERY__INCLUDE_TAGS=tag:server,tag:relay
TS2OTEL_COLLECTORS__DEVICES__ATTRIBUTE_NAMESPACES=intune,jamf,ip
```

### File-only fields

Maps and lists of structs cannot be set via flat env vars, so set them in the YAML file. The
[environment-variable reference](env-vars.md) names each of these keys below its table. For Grafana
Cloud, `otlp.grafana_cloud` avoids the need for `otlp.headers`.

### Reload classifications

Configuration values are read at startup unless the generated reference marks them
`file_content`. The two classifications are:

- `restart` - changing the value takes effect only after a process restart. A
  configured filesystem path remains restart-required if the path itself changes.
- `file_content` - the value is a fixed filesystem path whose contents are
  re-read while the process runs. Replacing that file can take effect live; changing
  the configured path still requires a restart.

The generated [environment-variable reference](env-vars.md) has a `Reload` column for every
variable.

### Unknown-variable advisory

A `TS2OTEL_*` env var that does not match any known config key is logged at startup as a **WARN** -
this almost always means a typo in the variable name. The exporter still starts; the variable is
ignored.

### Unknown YAML keys are a hard error

Unlike an unknown env var, an unrecognized key in the YAML **config file** fails `Load` outright
(`log_leevl: debug` or `collectors.devices.intervaal: 30s` refuse to start rather than being
silently ignored) - the error names the full dotted key path and, when a close match exists,
suggests it. Keys under a dynamic map (`otlp.headers.*`, a node-metrics target's
`headers`/`labels`) are always accepted.

!!! warning "Upgrading: `admin.listen` now defaults to loopback"
    It was `:9091` (all interfaces). If you relied on that default to reach the status page from
    another host - or to map the port out of a container - set `admin.listen` explicitly **and**
    set `admin.auth.token`; a network-reachable bind without a token is refused with HTTP 403
    either way, so the old default was serving 403 to those callers already. `/healthz` and
    `/readyz` are never gated and are unaffected. The Helm chart pins its own `:9091` in
    `values.yaml` and is unchanged; Compose maps no admin port.

!!! warning "Upgrading: a key that used to be ignored now stops startup"
    Before this change every unrecognized file key was silently dropped, so a config carrying a
    typo - or a key removed by an earlier release - started fine and quietly ran on defaults. Those
    same files now fail to load. That is the point (a setting that does nothing should not look
    like it does something), but it means an upgrade can fail at startup on a file that has "always
    worked". Run `tailscale2otel -config <file> -validate` before rolling out.

    A key this project **removed** is called out as removed rather than offered a spelling
    suggestion, because the nearest valid key is usually a different setting: for example
    `cardinality.flow.destination_service` (removed in 0.13.0) sits two edits from
    `cardinality.flow.destination_port`, and taking that suggestion would silently change your
    metric cardinality.

!!! warning "Upgrading: listener addresses are parsed, not just compared"
    Every enabled listener (`admin.listen`, `prometheus.listen`, `streaming.listen`,
    `webhook.listen`) is now parsed at startup, and a listener that cannot be bound is refused
    rather than accepted. A bare port with no colon (`admin.listen: "9091"`), a host with no port,
    a service name (`127.0.0.1:http`) and a port outside `0-65535` all used to validate and then
    fail inside `net.Listen` - on a goroutine, after startup, as a log line on a listener that
    never served while the process reported itself healthy.

    Collisions are compared the same way. `:9091`, `0.0.0.0:9091` and `[::]:9091` are one socket
    however they are spelled, and a wildcard bind owns its port on **every** interface - so
    `admin.listen: ":9091"` alongside `prometheus.listen: "127.0.0.1:9091"` is now rejected. Only
    one of them would ever have bound; the other died silently. A disabled listener binds nothing
    and its address is not checked. Run `tailscale2otel -config <file> -validate` before rolling
    out.

    Related: an enabled listener that fails to bind now makes `/readyz` return **503** with the
    component named in the body, instead of leaving an apparently healthy process. Receivers
    already did this; the admin and Prometheus listeners now use the same one source.

## Conventions

- **Default** is the value used when the key is not set in either the file or an env var.
- **Durations** use Go's syntax: `500ms`, `30s`, `5m`, `1h`, `168h` (= 7 days).
- **Validation** - invalid enum values and inconsistent combinations are rejected at startup by
  `Config.Validate()` (the exporter refuses to start). Softer issues are surfaced as startup
  **WARN** advisories by `Config.Warnings()` but do not block startup. Both are noted below. Active
  advisories are also listed on the admin status page's **Config** tab and in `/api/status.json` as
  `advisories[]`, each with the setting it concerns - the
  `tailscale2otel_config_warnings_ratio` metric reports only the count.
- **Config file permissions** - a `-config` file readable by group or other (for example `0644`)
  raises a startup advisory, since the file may hold credentials. The one exemption is a file the
  Kubernetes kubelet projects from a ConfigMap or Secret volume: when the file resolves through
  that volume's `..data` symlink and the mount is read-only, its mode comes from the volume's
  `defaultMode` and cannot be changed in place, so no advisory is raised. Any other file, including
  a plain file on a read-only mount, still warns.

## Contents

- [Delivery modes](#delivery-modes)
- [Top level](#top-level)
- [`headscale` - Headscale control-plane connection](#headscale-headscale-control-plane-connection)
- [`tailscale` - API connection & authentication](#tailscale-api-connection-authentication)
- [`tailnets` - multi-tailnet / MSP mode](#tailnets-multi-tailnet-msp-mode)
- [`otlp` - the OTLP exporter](#otlp-the-otlp-exporter)
- [`enrichment` - device-name cache](#enrichment-device-name-cache)
- [`cardinality` - metric/label cardinality controls](#cardinality-metriclabel-cardinality-controls)
- [`collectors` - per-source polling](#collectors-per-source-polling)
- [High availability](high-availability.md) and [`coordination`](#coordination-kubernetes-active-passive-operation)
- [`pam`: PAM connection](#pam-tailscale-pam-border0-api-connection)
- [`scheduler`: initial tick spread](#scheduler-initial-tick-spread)
- [`checkpoint` - poll cursors and semantic evidence](#checkpoint-poll-high-water-marks)
- [`ingress_wal` - durable local receiver acceptance](#ingress_wal-durable-local-receiver-acceptance)
- [`streaming` - Splunk-HEC log receiver](#streaming-splunk-hec-log-receiver)
- [`webhook` - event webhook receiver](#webhook-event-webhook-receiver)
- [`self_observability` - the exporter's own telemetry](#self_observability-the-exporters-own-telemetry)
- [`pii_filter` - PII / identifier redaction](#pii_filter-pii-identifier-redaction)
- [`admin` - admin HTTP server (probes + status page)](#admin-admin-http-server-probes-status-page)
- [`prometheus` - Prometheus pull endpoint](#prometheus-prometheus-pull-endpoint)
- [`profiling` - pprof & Pyroscope](#profiling-pprof-pyroscope)
- [`public_derp` - public relay inventory](#public_derp-public-relay-inventory)
- [`version_checks` - outbound "is a newer release available?" checks](#version_checks-outbound-is-a-newer-release-available-checks)
- [`tracing` - OTEL traces pillar](#tracing-otel-traces-pillar)
- [`resource` - OTEL Resource enrichment](#resource-otel-resource-enrichment)
- [`flows` - built-in flow view](#flows-built-in-flow-view)
- [`events` - built-in event explorer](#events-built-in-auditwebhook-event-explorer)
- [`grafana_annotations` - Grafana annotations](#grafana_annotations-publish-tailnet-events-as-grafana-annotations)

---

## Delivery modes {#delivery-modes}

| Key | Default | Description |
|-----|---------|-------------|
| `delivery.log_max_record_age` | `144h` | Age horizon for poll, object-store, key lifecycle and PAM session history, described below. |
| `delivery.mode` | `otlp` | Metrics delivery path: `otlp`, `prometheus` or `dual`, described below. |

`delivery.log_max_record_age` defaults to `144h` (six days). Poll and object-store
catch-up starts at the newer of its cursor/initial lookback and `now - log_max_record_age`.
The scheduler applies this before `max_window` chunking and after replay overlap.
Each intentionally skipped span is consumed in the checkpoint, counted in
`tailscale2otel.log.catchup.skipped` (seconds, with `io.m7kni.exporter.collector.name`), and reported
with one WARN. This is deliberate loss of backend-rejected history, not a record-count estimate.
Old source-timestamped logs inside a returned window or object are also suppressed; metrics
retain their existing processing. Key lifecycle events use the same horizon and baseline older
transitions. On a cold PAM session start, the same horizon records sessions with an older
`StartTime` as seen baseline without session deltas or per-session logs; current active-session
gauges still report. Warm-cursor behaviour is unchanged, and sessions with missing `StartTime`
remain eligible. `0s` disables these clamps everywhere, allowing historical backfill only when the
backend accepts it. Negative values and a nonzero horizon at or below an enabled poll collector's `lag`
are rejected, because that leaves no mature records within the allowed horizon.
Set the horizon below the backend's maximum
accepted record age. The environment override is `TS2OTEL_DELIVERY__LOG_MAX_RECORD_AGE`.
An enabled poll or object-store `initial_lookback` beyond the horizon warns at startup.

`delivery.mode` selects the first-class metrics delivery path. Its default is `otlp`, which preserves
the existing OTLP exporter behaviour. Valid values are:

| Value | Metrics | Logs and traces |
|---|---|---|
| `otlp` | OTLP push. Setting `prometheus.enabled: true` additionally enables pull metrics for backwards-compatible dual delivery. | Existing OTLP settings apply. |
| `prometheus` | Enables the Prometheus reader and `/metrics`; inherited OTLP metrics are disabled. | Inherited OTLP export is disabled. An explicit `otlp.<signal>.endpoint` opts that signal back in when `enabled` is unset; `enabled: false` disables it. No default endpoint is contacted. |
| `dual` | Enables both Prometheus pull and the existing OTLP metrics disposition. | Existing OTLP settings apply. |

The environment-variable spelling is `TS2OTEL_DELIVERY__MODE`. Prometheus-only mode deliberately
does not turn operational logs into an exported log signal: process logs still go to stderr in the
configured `log_format`, while OTLP logs and traces stay off unless explicitly configured as above.
For runnable first-run configurations and evidence for each destination, start at
[Getting Started](getting-started.md#choose-a-destination).

---

## Top level

| Key | Default | Description |
|-----|---------|-------------|
| `log_level` | `info` | Logging verbosity. One of `debug`, `info`, `warn`, `error`. |
| `log_format` | `text` | Operational log encoding: `text` or `json`. JSON emits one record per line with the same attributes, for container and systemd deployments that route logs through a parser. Rejected at startup if it is neither value. |
| `provider` | `tailscale` | Control-plane backend. One of `tailscale` (default, fully back-compatible) or `headscale`. |

---

## `headscale` - Headscale control-plane connection

Used only when `provider: headscale`. Auth is a Bearer API key; keep it in an environment variable
(`TS2OTEL_HEADSCALE__API_KEY`), not in the YAML file.

Under `provider: headscale` the control-plane collectors `devices`, `users`, `keys`, `acl`, and
`nodemetrics` can run. The Tailscale-only collectors (`flowlogs`, `auditlogs`, `services`, `webhooks`,
`contacts`, `posture_integrations`, `log_stream`, `oauth_apps`, `settings`, `dns`) do not run whatever
their `enabled` value; one INFO line at startup names the enabled inactive collectors. `flowlogs` and
`auditlogs` with `source: objectstore` still run, because they read an export bucket and call no
control-plane API.

**Reduced device signal set.** Headscale's API exposes fewer device fields than Tailscale, so under
`provider: headscale` the `devices` collector emits a *subset* of its usual signals - online status,
advertised/enabled routes (exit-node and subnet-router derivations still work), key expiry, last-seen,
and tag/user counts. Two booleans that Tailscale devices carry with no Headscale equivalent are
defaulted to the only value that could ever be correct, rather than treated as missing: `authorized`
(every node Headscale returns is registered, hence authorized, by definition) and `external` (Headscale
has no device-sharing feature, so no node it returns can ever be "external"). By contrast, the
following are genuine **no-data** gaps - the source fields are absent, so the affected signals are
**not emitted at all** rather than reporting a fabricated zero/false: per-DERP-region latency, posture
and posture attributes, tailnet-lock, `tailscale.device.update_available`, `tailscale.devices.ephemeral`,
OS/version distribution, and connectivity quality. Likewise device share-invites and user-invites are
unavailable.

**Reduced user signal set.** Headscale's user API has no per-user device-count or connection-state
concept, so `tailscale.user.devices` and `tailscale.user.connected` are **not emitted** under
`provider: headscale` (rather than reporting a fabricated 0/not-connected). `tailscale.user.last_seen`
and the aggregate `tailscale.users.count` are unaffected.

**Spent one-time pre-auth keys.** Headscale reports whether a non-reusable pre-auth key has already
been redeemed (`used`). A used one-time key is mapped to the same "invalid" state Tailscale's API uses
for a dead/revoked key, so it stops reporting a live `tailscale.key.expiry` gauge and can no longer
trigger the `tailscale.key.expiring` warning. Reusable keys are unaffected by use.

**Headscale server metrics.** Headscale also exposes its own Prometheus endpoint (the *control-plane
server*, default `:9090`) - distinct from per-node `tailscaled` `:5252`. Scrape it by adding it as a
static `node_metrics` target (see the `node_metrics` section); there is no dedicated knob for it.

| Key | Default | Description |
|-----|---------|-------------|
| `headscale.url` | `""` | Headscale origin only: scheme and host (with an optional port), with no non-root path, credentials, query, or fragment, e.g. `https://headscale.example.org`. Required when `provider: headscale`. Set via `TS2OTEL_HEADSCALE__URL`. |
| `headscale.propagate_trace_context` | `false` | Send W3C trace context to the configured Headscale origin. Enable only for an origin you trust to receive trace context. |
| `headscale.api_key` | `""` | Bearer API key for the Headscale server. Required when `provider: headscale`. Set via `TS2OTEL_HEADSCALE__API_KEY`. |
| `headscale.api_key_file` | `""` | Read `headscale.api_key` from a file at startup instead of a literal value (Docker-secrets style). Setting both the value and the file is a config error. File content is whitespace-trimmed. |
| `headscale.ip_prefixes` | `[]` | Tailnet address CIDRs allocated by this Headscale. Empty preserves the Tailscale defaults. Each entry must be canonical and fully inside RFC1918, `fc00::/7`, or `100.64.0.0/10`; validation prevents this configurable range set from admitting public addresses. Comma-separated via `TS2OTEL_HEADSCALE__IP_PREFIXES`. |
| `headscale.max_response_bytes` | `4194304` (4 MiB) | Cap on ONE Headscale API response body before it is decoded. Must be `> 0`. Sized from a measured ~715 B/node, so the default covers roughly 5,800 nodes. These endpoints are **not paginated**, so a larger deployment needs a larger value - raise the container memory limit alongside it, since decoding costs several times the wire size. Above 64 MiB triggers a startup warning. The same fixed structural budgets as `tailscale.max_response_bytes` apply (nesting depth, string length, array elements). |
| `headscale.http.timeout` | `30s` | Per-attempt timeout for Headscale API calls. Retry backoff and rate-limit queueing use the parent context and are not charged against this timeout. |
| `headscale.http.retry.max_attempts` | `0` | Total attempts for retryable transport errors, HTTP 429 and HTTP 5xx. `0` or `1` means one attempt. |
| `headscale.http.retry.base_delay` | `0s` | Initial exponential retry delay. |
| `headscale.http.retry.max_delay` | `0s` | Retry-delay ceiling, including `Retry-After`. |
| `headscale.http.rate_limit` | `0` | Requests per second across Headscale calls; `0` or negative is unlimited. |

---

## `pam` - Tailscale PAM / Border0 API connection

Used only when `collectors.pam.enabled` is true. PAM is exposed through Border0's independent API,
not `api.tailscale.com`, and uses a static service-account bearer token with no refresh path. Use a
read-only service account and keep the token in `TS2OTEL_PAM__TOKEN`, not in YAML. The collector is
GET-only; an HTTP 403 is reported as `scope_denied`, never as a disabled feature.

| Key | Default | Description |
|-----|---------|-------------|
| `pam.tailnet` | `""` | Configured tailnet runtime hosting both PAM schedules. Empty keeps the primary (first configured) runtime. A non-empty value must exactly match `tailscale.tailnet` or an active `tailnets[].name`; unknown names fail validation and list the configured names. Set via `TS2OTEL_PAM__TAILNET`; restart required. |
| `pam.token` | `""` | Static Border0 service-account bearer token. Required when `collectors.pam.enabled` is true. Set via `TS2OTEL_PAM__TOKEN`. |
| `pam.api_url` | `https://api.border0.com/api/v1` | Border0 API base URL. Override only for a compatible proxy or local test endpoint; it must be an absolute HTTP(S) URL without credentials, query, or fragment. |

---

## `tailscale` - API connection & authentication

| Key | Default | Description |
|-----|---------|-------------|
| `tailscale.tailnet` | `-` | Your tailnet's name (e.g. `example.com`), or `-` (the default) for the authenticating principal's default tailnet - which works out of the box for a single-tailnet OAuth client. Set an explicit name only if the principal has access to multiple tailnets. |

### `tailscale.auth`

Prefer OAuth: its tokens are short-lived, auto-refreshing, and not bound to a user.

| Key | Default | Description |
|-----|---------|-------------|
| `tailscale.auth.method` | `oauth` | Authentication method. One of `oauth` (recommended), `apikey`, or `workload_identity` (fully keyless OIDC token exchange - no stored secret). |
| `tailscale.auth.oauth.client_id` | `""` | OAuth client ID. Required when `method: oauth`. Set via `TS2OTEL_TAILSCALE__AUTH__OAUTH__CLIENT_ID`. |
| `tailscale.auth.oauth.client_secret` | `""` | OAuth client secret. Required when `method: oauth`. Set via `TS2OTEL_TAILSCALE__AUTH__OAUTH__CLIENT_SECRET`. |
| `tailscale.auth.oauth.client_secret_file` | `""` | Read `tailscale.auth.oauth.client_secret` from a file at startup instead of a literal value (Docker-secrets style). Setting both the value and the file is a config error. File content is whitespace-trimmed. |
| `tailscale.auth.oauth.scopes` | `["all:read"]` | OAuth scopes requested for the token. Least-privilege read scopes are the default; add `log_streaming` if you use `streaming.auto_configure`. Comma-separated in env: `TS2OTEL_TAILSCALE__AUTH__OAUTH__SCOPES=all:read,log_streaming`. |
| `tailscale.auth.apikey` | `""` | Personal API key. Used **only** when `method: apikey`. Set via `TS2OTEL_TAILSCALE__AUTH__APIKEY`. The key expires after 90 days at most and is tied to its creator. |
| `tailscale.auth.apikey_file` | `""` | Read `tailscale.auth.apikey` from a file at startup instead of a literal value (Docker-secrets style). Setting both the value and the file is a config error. File content is whitespace-trimmed. |
| `tailscale.auth.workload_identity.client_id` | `""` | Federated OAuth client ID (workload identity federation). Required when `method: workload_identity`. Set via `TS2OTEL_TAILSCALE__AUTH__WORKLOAD_IDENTITY__CLIENT_ID`. |
| `tailscale.auth.workload_identity.id_token_file` | `""` | Path to the OIDC ID token (e.g. a Kubernetes projected service-account token) exchanged for a short-lived Tailscale API token. Re-read on every exchange, so in-place rotation is supported. Scopes are fixed by the federated identity's admin-console configuration: there is no scopes field. |

> **WARN (advisory):** `method: apikey` triggers a startup warning - a personal API key expires in
> ≤90 days and stops working when the user who created it is suspended or removed. For an unattended
> exporter, prefer `method: oauth`.

### `tailscale.http`

The HTTP client used for all Tailscale API calls.

| Key | Default | Description |
|-----|---------|-------------|
| `tailscale.http.timeout` | `30s` | Per-attempt timeout for each Tailscale API call (connect + headers + body read). Retries and `Retry-After` backoff are NOT counted against it, so a retried request can exceed this; total attempts are bounded by `max_attempts`. |
| `tailscale.http.retry.max_attempts` | `4` | Maximum attempts per request (initial try + retries) under exponential backoff. |
| `tailscale.http.retry.base_delay` | `500ms` | Initial backoff delay. |
| `tailscale.http.retry.max_delay` | `10s` | Maximum backoff delay between retries. Also **caps a server-sent `Retry-After`**: a `429`/`503` carrying a longer `Retry-After` (numeric seconds or an HTTP date) waits at most `max_delay`, not the full server value, so an upstream cannot park a collector inside one request for hours. A `Retry-After` below `max_delay` is still honoured exactly. The wait counts toward `api.duration`, and request-context cancellation still interrupts it immediately. |
| `tailscale.http.rate_limit` | `0` | Global request rate cap in requests/second across **all** collectors. `0` = unlimited. |

### `tailscale` response-decode budgets

Caps on how large a single API response body may be before it is decoded. They exist so a malicious
or broken upstream (or a proxy in front of it) cannot stream an unbounded body into memory. Both are
**fleet-wide**: they apply to every `tailnets[]` entry, not per tailnet.

| Key | Default | Description |
|-----|---------|-------------|
| `tailscale.max_response_bytes` | `4194304` (4 MiB) | Cap on ONE snapshot-endpoint response body (devices, keys, dns, services, settings, posture, invites, …) before it is decoded. Must be `> 0`. Sized from a live capture at ~1.8 KiB/device, i.e. roughly 2,400 devices. These endpoints are **not paginated**, so a larger tailnet needs a larger value - raise the container memory limit alongside it, since decoding costs several times the wire size. |
| `tailscale.max_log_response_bytes` | `33554432` (32 MiB) | The same cap for the bulk log pulls (`logging/network`, `logging/configuration`), which are legitimately multi-MB: roughly 13,600 flow records at ~2.4 KiB each. Must be `> 0`. If you hit it, shorten the collector's poll window rather than raising this. |
| `tailscale.organization` | `""` | Opt in to alpha Organizations API roster discovery. Empty keeps `tailscale.tailnet` or `tailnets[]` authoritative. Discovery uses the first configured Tailscale runtime credential (which needs `tailnets:read`) and inventories IDs only; each collector runtime still needs explicit credentials. |

A value above 64 MiB triggers a startup warning: decoding allocates several times the wire size, so a
budget that large can exceed a typical container memory limit before the cap ever engages.

> **Structural budgets are fixed and not configurable.** Alongside the byte caps, decoding is bounded
> by nesting depth (64), single-string length (4 MiB), and array elements per container (500,000).
> These bound a degenerate-but-valid body that would otherwise force a large allocation well before the
> byte ceiling is reached - `[0,0,0,…]` costs 2 bytes on the wire per element but roughly 16 decoded.
> Every limit is orders of magnitude above anything the real API emits (the deepest live payload
> measures 7 levels, the longest live string 645 bytes). Exceeding one is reported as a distinct error
> class from a byte-budget overrun, because the remedies differ: a too-large body may just be a big
> tailnet, whereas a too-complex one is not shaped like anything the Tailscale API produces.

> **A budget failure is not retried in a tight loop.** The limit is enforced while decoding a `200`
> response, after the HTTP round-trip has already returned, so it cannot drive the transport's retry
> chain. The collector re-polls on its normal interval instead.

> **Token fetches use the same timeout, end-to-end.** `tailscale.http.timeout` also bounds each OAuth
> client-credentials refresh and workload-identity token exchange - but there it covers the *whole* call
> (connect + headers + **body read**) with no retries and no backoff, unlike a normal API call where it
> bounds one attempt and `max_attempts` governs the retry chain. A token endpoint that sends valid
> headers and then stalls mid-body therefore fails within this timeout instead of hanging the refresh -
> and every collector queued behind that single shared refresh - indefinitely.

> **Cross-origin redirects are refused on credential-bearing requests.** Every authenticated call -
> API key, OAuth client-credentials, and workload-identity token exchange - is bound to the configured
> Tailscale origin. A redirect is followed only when its target is the exact same scheme, host, and
> port, with no injected userinfo; a scheme downgrade, an alternate port, and a subdomain all count as
> different origins. This stops an API key riding a redirect off-origin, and stops a `307`/`308`
> replaying the OAuth client secret or the projected workload-identity JWT in the POST body to another
> host. There is no allowlist knob, and the API origin is not configurable - it is always
> `https://api.tailscale.com`. A refusal is logged at ERROR with the diagnostic class `redirect_refused` and
> names the two origins only - never the credential, the body, or the full destination URL. Seeing it
> means a deliberate control fired, not a bug.

> **Tune `tailscale.http.timeout` together with `flowlogs`/`auditlogs` `max_window`.** After an outage,
> the next poll tick fetches and decodes a catch-up window as large as `max_window` in a single request.
> If streaming and decoding that much log data takes longer than `tailscale.http.timeout`, every attempt
> at that window fails identically (the checkpoint never advances - see the `max_window` field below) -
> a durable wedge that only clears with a config change or a smaller subsequent window. There is
> currently no automatic shrink-on-timeout: raise `tailscale.http.timeout` to comfortably cover decoding
> the largest configured `max_window` for your tailnet's flow/audit log volume, or lower `max_window` so
> a worst-case catch-up window reliably completes within the timeout.

> **Multi-tailnet:** the `tailscale.http` block is the **fleet-wide default** for every `tailnets[]`
> entry. Each entry's `http:` fields are backfilled field-by-field with the precedence *entry >
> `tailscale.http` > built-in defaults*, so an entry that omits `http:` still gets real retry/timeout
> defaults (a zero `max_attempts` would otherwise disable retries entirely), and setting a value once
> on `tailscale.http` - including via `TS2OTEL_TAILSCALE__HTTP__*` env vars - applies it to the whole
> list. An entry that sets its own `http:` field overrides the fleet default for that field only.

---

## `tailnets` - multi-tailnet / MSP mode

Optional list for observing **more than one tailnet from a single instance** (e.g. an MSP watching
several customer tailnets). Empty by default - an empty (or absent) `tailnets:` means the ordinary
single-tailnet `tailscale:` block above is used instead.

| Key | Default | Description |
|-----|---------|-------------|
| `tailnets` | `[]` | List of tailnet entries to fan out over. A non-empty list enables multi-tailnet mode. **File-defined** - a list of structs cannot be set via flat indexed `TS2OTEL_*` variables; the documented name-keyed OAuth-secret overlay below is the sole exception. |

The fields of each entry:

| Entry field | Default | Description |
|-------------|---------|-------------|
| `tailnets[].name` | - (required) | The tailnet's name (e.g. `acme.example.com`). Required, and must be unique within the list - a missing or duplicate name is rejected at startup. |
| `tailnets[].auth` | - | Same shape as [`tailscale.auth`](#tailscale-api-connection-authentication) (`method: oauth\|apikey\|workload_identity` plus the matching sub-fields). **Not inherited** from the top-level `tailscale.auth` - every entry is fully self-contained, including credentials. An entry with an invalid or missing `auth.method` is rejected at startup. Its OAuth `client_secret` may be supplied by the name-keyed environment overlay below. |
| `tailnets[].http` | - | Same shape as [`tailscale.http`](#tailscalehttp). Unlike `auth`, this **is** backfilled field-by-field from the top-level `tailscale.http` block (itself defaulted), which is why `tailscale.http` doubles as the fleet-wide default for the whole list (see the note above). An entry that sets its own `http.*` field overrides the fleet default for that field only. |
| `tailnets[].objectstore.flow` | - | This tailnet's own flow-log export bucket. Same fields as [`collectors.flowlogs.objectstore`](#collectorsflowlogsobjectstore-the-s3-export-as-an-ingestion-source). Optional in general, **required on every entry** when `collectors.flowlogs.source: objectstore` - see the note below. |
| `tailnets[].objectstore.audit` | - | This tailnet's own **configuration**-log export bucket. Same fields again, and a destination of its own - never inherited from `objectstore.flow`. Optional in general, **required on every entry** when `collectors.auditlogs.source: objectstore`. |

> **Per-tailnet object-store destinations.** When a log collector's `source` is `objectstore` and a
> `tailnets:` list is present (**any** length, including one), each entry must carry its own complete
> destination for THAT signal - `objectstore.flow` for `collectors.flowlogs`, `objectstore.audit` for
> `collectors.auditlogs` - at minimum `endpoint`, `region` and `bucket`. The rules:
>
> - **No inheritance, no fallback.** Nothing is taken from `collectors.flowlogs.objectstore`; that
>   block is the destination for single-tailnet (no `tailnets:` list) mode only. An entry with no
>   destination of its own is a startup error naming the tailnet, never a silent fall-back to the
>   global block.
> - **No shared feeds - across tailnets OR across signals.** Any two destinations this process reads
>   whose normalized `endpoint` + `region` + `bucket` + `prefix` + `path_style` match are rejected at
>   startup, naming both. Two tailnets on one feed would each ingest every object and attribute a copy
>   to their own tailnet; two signals on one feed would each fetch every object and then fail to decode
>   the other's records. Give each one a distinct bucket, or a distinct `prefix` within one bucket (one
>   bucket with several prefixes is fine).
> - **Credentials are per entry and never cross runtimes.** Each entry's `access_key_id` /
>   `secret_access_key` / `session_token` are revealed only while that runtime's S3 client is built.
>   Because the list is file-only there is no `TS2OTEL_*` path into a list element, so a static
>   credential must come from the `*_file` sibling (a mounted Secret) or be left empty to use the
>   ambient chain (environment / IRSA / ECS-EKS container endpoint / instance profile) - which is the
>   same chain for every runtime,
>   so per-tailnet static credentials or per-tailnet roles are what actually separate access.
> - **Defaults.** Only the tuning fields (`interval`, `lookback`, `initial_lookback`, `max_objects`,
>   the `max_object_*` / `max_cycle_*` budgets) fall back to the built-in defaults, so an entry only
>   states what makes it different. Destination identity, `path_style`, `allow_insecure_http` and the
>   credentials are never defaulted - that fallback is exactly the inheritance the rules above forbid.
>   For a list entry, `0` reads as "unset" and takes the default; a negative value is still rejected.
> - **Source selection stays global per signal.** `collectors.flowlogs.source` and
>   `collectors.auditlogs.source` are each one value for the whole process; a runtime cannot poll one
>   signal while another runtime reads the same signal from a bucket. The two signals may differ from
>   each other.
> - **Checkpoint identity is the configured name.** The literal `tailnets[].name` keys the durable
>   `objectstore/v1/<tailnet>/…` namespace, including a literal `-`, so a resolved display name never
>   moves a runtime's state.
>
> **Migrating from a single global destination.** Moving from `tailscale:` +
> `collectors.flowlogs.objectstore` to a `tailnets:` list means copying that block under the entry as
> `objectstore.flow` (and giving each further tailnet its own bucket/prefix). Object-store checkpoints
> are keyed by tailnet, so the first tailnet keeps its own namespace only if its `tailnets[].name`
> equals the previous `tailscale.tailnet`; otherwise it cold-starts from `initial_lookback` and may
> re-ingest up to that window once.

> **Mutual exclusion with `tailscale.tailnet`.** `tailnets:` and an explicit `tailscale.tailnet` cannot
> both be set - a non-empty `tailnets` list alongside a `tailscale.tailnet` that names an actual
> tailnet is rejected at startup (the default `"-"` sentinel does not count as a conflict, since it's
> just "no explicit override"). Use one or the other, never both.
>
> **No inheritance of `tailscale.*` auth defaults.** Every `tailnets[]` entry needs its own `name` and
> `auth` - credentials are never inherited from the top-level `tailscale.auth` block (`http` is the one
> exception; see above). An `oauth` entry that omits `scopes` still gets the least-privilege default
> used everywhere else in this exporter: `["all:read"]` - never an unscoped token covering every scope
> the OAuth client holds.
>
> **Per-tailnet OAuth secrets from environment.** Keep the list structure and every non-secret field in YAML, then inject a matching entry's OAuth secret with `TS2OTEL_TAILNET_<NORMALIZED_NAME>__AUTH__OAUTH__CLIENT_SECRET`. `NORMALIZED_NAME` is the configured `tailnets[].name` upper-cased with every non-letter/digit replaced by `_` (for example, `fleet-a` becomes `FLEET_A`). This overlay wins over a literal YAML `client_secret`; the exporter rejects a variable whose normalized name matches no entry or more than one entry, rather than silently ignoring a secret. It does not create a tailnet entry, and it does not apply to `client_secret_file`: value and file remain mutually exclusive.
>
> **Multi-tailnet receivers use explicit routes.** Set `streaming.routes[]` and/or `webhook.routes[]`
> in the YAML file; every route names exactly one `tailnets[].name`, so its request is routed to that
> runtime's processor, cache, emitter, token/secret, and cross-source dedup set. Route lists replace
> the legacy receiver identity fields and cannot be set through environment variables. A receiver
> without routes remains the compatible single-tailnet configuration.
>
> **Checkpoint namespacing.** Poll checkpoint keys are `<name>` (collector name only) in single-tailnet
> mode and `<tailnet>/<name>` in multi-tailnet mode. Switching between single- and multi-tailnet mode,
> or renaming/removing a tailnet, changes the key shape; the exporter migrates a matching legacy key
> automatically when exactly one unambiguous candidate exists, and otherwise leaves the stale key in
> the checkpoint file (logged) while the affected collector cold-starts from `initial_lookback`.
>
> **Telemetry identity.** Each tailnet gets its own `service.instance.id` (and thus its own
> `target_info`/Prometheus `instance`), and every metric data point, log record, and span additionally
> carries `tailscale.tailnet` as a **signal-scoped attribute** - not a Resource attribute - so series
> from different tailnets never collide on the OTLP push path with no `target_info` join required;
> query fleet-wide with `sum without(instance)(...)`. On the
> [`prometheus`](#prometheus-prometheus-pull-endpoint) pull endpoint, `tailscale_tailnet` is the label
> that keeps per-tailnet series distinct at the shared `/metrics` port - see the note in that section.

---

## `otlp` - the OTLP exporter

The single egress path for metrics and logs. `internal/telemetry` is the only component that touches
OTLP.

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.protocol` | `http` | Transport. One of `grpc`, `http`, `http/protobuf` (alias for `http`), or `stdout`. `stdout` prints signals to the console for local debugging (no backend, no network). |
| `otlp.endpoint` | `https://otlp-gateway-prod-us-central-0.grafana.net/otlp` | OTLP endpoint (ignored when `protocol: stdout`). For `protocol: http` or `http/protobuf` this is a full base **URL** - for Grafana Cloud use the `…/otlp` base and the per-signal `/v1/metrics`, `/v1/logs`, and `/v1/traces` paths are appended for you (traces are a real third signal - see [`tracing`](#tracing-otel-traces-pillar) - and the exporter appends its path the same way as metrics and logs). For `protocol: grpc` it must instead be a bare **`host:port`** address (no scheme or path, e.g. `otlp-gateway-prod-us-central-0.grafana.net:443`); a URL-shaped value is rejected at startup. |
| `otlp.metric_interval` | `60s` | How often metrics are collected and pushed. `60s` aligns with the default 1 data-point-per-minute scrape cadence and avoids Grafana Cloud DPM churn. Collection happens only on this schedule: ingress, WAL replay and export retries never add a sample (see [Metric cadence and the WAL completion boundary](#metric-cadence-and-the-wal-completion-boundary)). |
| `otlp.metric_export_batch_size` | `10000` | Maximum datapoints per OTLP metric request. The metric SDK splits one cumulative collection into sequential requests at this boundary, preventing a single high-cardinality payload from blocking all metric delivery. This is not an exact byte limit: serialized size varies with metric names, labels, and values. Smaller values reduce request size at the cost of more requests per export interval. |
| `otlp.metric_temporality` | `cumulative` | Metric aggregation temporality: `cumulative` (required guidance for Grafana Cloud) or `delta`. |
| `otlp.outage_summary_interval` | `5m` | How often a continuing OTLP delivery outage is summarized again. |
| `otlp.limits.log_body_bytes` | `32768` | Cap one log record's body before export. The receivers' request-body limits bound a whole inbound HTTP request, but a perfectly valid request can still contain one enormous record that dominates a batch or breaches the backend's per-record limit. Truncation is UTF-8 safe (a multi-byte rune is never split), runs **after** redaction so a secret can never be truncated into a partially-redacted string, and leaves an explicit marker. Minimum 64 bytes - a smaller bound would leave no room beside the marker. There is deliberately no unlimited setting; set a large value if you want effectively no bound. |
| `otlp.limits.log_attribute_value_bytes` | `4096` | Cap each individual string-valued log attribute. Non-string attribute kinds are fixed-size by construction and unaffected. **Never** applied to metric labels, which must stay byte-exact or the series splits. Same minimum and truncation semantics as `log_body_bytes`. |
| `otlp.headers` | `{}` | Extra raw headers added to every OTLP request (an alternative to `grafana_cloud`). |

With `protocol: http` (or `http/protobuf`), the exporters do not follow redirects on any signal. A `3xx`
response is a failed export, so set `otlp.endpoint` to the final URL.

### `otlp.grafana_cloud`

Convenience for Grafana Cloud: when both are set, an `Authorization: Basic <base64(instance:token)>`
header is built for you (no need to hand-craft it in `otlp.headers`).

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.grafana_cloud.instance_id` | `""` | Grafana Cloud OTLP instance/stack ID (the Basic-auth username). Set via `TS2OTEL_OTLP__GRAFANA_CLOUD__INSTANCE_ID`. |
| `otlp.grafana_cloud.token` | `""` | Grafana Cloud OTLP token (the Basic-auth password). Set via `TS2OTEL_OTLP__GRAFANA_CLOUD__TOKEN`. |
| `otlp.grafana_cloud.token_file` | `""` | Read `otlp.grafana_cloud.token` from a file at startup instead of a literal value (Docker-secrets style). Setting both the value and the file is a config error. File content is whitespace-trimmed. |

### `otlp.tls`

Transport security for `grpc`/`http`.

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.tls.insecure` | `false` | Disable transport security **entirely** (plaintext transport) - this is **not** a certificate-verification skip. It applies after the endpoint scheme, so even an `https://`/gRPC-with-TLS endpoint is downgraded to plaintext when set. Because the exporter's `Authorization: Basic <instanceID:token>` header (built from `otlp.grafana_cloud`/`otlp.headers`) rides on whatever transport this selects, `insecure: true` sends that credential **unencrypted** on the wire. Use only for a trusted local Collector on a private/loopback link - never across an untrusted network. |
| `otlp.tls.ca_file` | `""` | Path to a CA bundle to trust for the server certificate. |
| `otlp.tls.insecure_skip_verify` | `false` | Keep TLS on but skip server-certificate verification (self-signed / private-CA OTLP gateways, testing only). Distinct from `insecure` (which disables TLS entirely). A footgun - prefer `ca_file` in production. |
| `otlp.tls.cert_file` | `""` | Client certificate (for mTLS). |
| `otlp.tls.key_file` | `""` | Client private key (for mTLS). |

> **`insecure` vs `insecure_skip_verify`.** `otlp.tls.insecure` disables TLS **entirely** (plaintext
> h2c / `http://`) - it is NOT a certificate-verify skip, and it sends any `Authorization: Basic`
> Grafana Cloud credential unencrypted. To reach an internal OTLP gateway with a self-signed / private-CA
> certificate over TLS, either add its CA to `otlp.tls.ca_file` (preferred) or set
> `otlp.tls.insecure_skip_verify: true` to keep TLS on while skipping verification (testing only -
> vulnerable to MITM).

### `otlp` - transport tuning

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.compression` | `""` | Request compression: `gzip` or `none`. Empty defers to the standard `OTEL_EXPORTER_OTLP[_<SIGNAL>]_COMPRESSION` variables, then the exporter's own default. Set via `TS2OTEL_OTLP__COMPRESSION`. |
| `otlp.timeout` | `0s` | Per-request export timeout. `0` defers to `OTEL_EXPORTER_OTLP[_<SIGNAL>]_TIMEOUT`, then the exporter's 10s default. Set via `TS2OTEL_OTLP__TIMEOUT`. |
| `otlp.max_request_size` | `0` | Bytes; a client-side **rejection guard**, not a splitter - it fails an oversized request fast instead of shipping it into a backend `413`. It does **not** split a request into smaller ones; `otlp.metric_export_batch_size` is the knob that actually keeps requests under a backend ingest limit. `0` = no cap. Set via `TS2OTEL_OTLP__MAX_REQUEST_SIZE`. |
| `otlp.grpc_reconnection_period` | `0s` | Force a fresh gRPC connection attempt after this long. gRPC only; ignored for `http`/`stdout`. `0` = the gRPC client default. |

> **gRPC credential-rotation asymmetry.** A rotated client certificate takes effect immediately on
> both `http` and `grpc`. A rotated **CA bundle**, however, only takes effect on gRPC's **next new
> connection** - an existing gRPC connection keeps trusting whatever CA it validated against at
> connect time. `otlp.grpc_reconnection_period` bounds how long a rotated CA can go unapplied by
> forcing periodic reconnects; `http` has no equivalent gap since it dials fresh per request.

### `otlp.retry`

The exporter's own retry policy. Retry is enabled by default.

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.retry.enabled` | `true` | Set `false` to disable retry. |
| `otlp.retry.initial_interval` | `5s` | First backoff delay. |
| `otlp.retry.max_interval` | `30s` | Backoff ceiling. |
| `otlp.retry.max_elapsed_time` | `1m` | Give up after this long. |

### `otlp.batch` - log/span processor queues

Tunes the log and span processor queues. The SDK's queues are bounded and drop **silently** under a
receiver burst or a stalled backend - this is what the queue/drop self-observability metrics exist to
surface. Metrics have no equivalent block: a `PeriodicReader` has no queue to saturate, so metrics'
only cadence knob is `otlp.metric_interval`. `0` / `0s` on any field means "leave the SDK default".

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.batch.logs.max_queue_size` | `0` | Log records buffered before new ones are dropped (non-blocking by design). |
| `otlp.batch.logs.export_max_batch_size` | `0` | Log records per export call. Must be `<= max_queue_size` when both are set. |
| `otlp.batch.logs.export_interval` | `0s` | How often a partial batch is flushed. |
| `otlp.batch.logs.export_timeout` | `0s` | Bound on one export attempt. |
| `otlp.batch.traces.max_queue_size` | `0` | Spans buffered before new ones are dropped. |
| `otlp.batch.traces.export_max_batch_size` | `0` | Spans per export call. Must be `<= max_queue_size` when both are set. |
| `otlp.batch.traces.export_interval` | `0s` | How often a partial batch is flushed. |
| `otlp.batch.traces.export_timeout` | `0s` | Bound on one export attempt. |

### `otlp.stdout`

Applies only when `otlp.protocol` is `stdout`, which is a **debugging sink** - no reliability or
rotation promise.

Log and metric resources and metric point attributes are JSON objects keyed by attribute name. Log
record attributes are arrays of single-key objects, and log bodies are JSON values. Trace resources
use a list of key/value entries. If you parse stdout from an older release, update your parser for
these shapes; otherwise it may fail to read log and metric output.

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.stdout.metric_interval` | `5s` | Metric push cadence for the stdout sink - short so a debug run doesn't wait 60s to see a metric. Logs and spans print synchronously regardless. `0` uses the built-in stdout default. |
| `otlp.stdout.pretty` | `false` | Indent the emitted JSON. |

### `otlp.credential_reload`

Rotates the token/header/TLS **files** the OTLP exporters read, without restarting the process.

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.credential_reload.enabled` | `false` | Governs **only the background poller**. Last-known-good validation always applies to a configured file regardless of this flag - a malformed replacement is caught and the previous good material retained, poller or not. |
| `otlp.credential_reload.interval` | `30s` | Poll period. Minimum `5s`. **Ignored when `enabled` is `false`** - a disabled poller never reads this. |

### `otlp.metrics` / `otlp.logs` / `otlp.traces` - per-signal overrides

Send **one signal** somewhere else - a different collector, tenant, credential, or protocol - without
touching the others. Every field is "unset means inherit" from the matching `otlp.*` value above,
**except `headers`, which REPLACES `otlp.headers` for that signal rather than merging** - a signal
that sets its own headers does not also inherit the common block's headers, so a credential never
crosses a signal boundary. The same applies to `otlp.metrics.retry` / `otlp.logs.retry` /
`otlp.traces.retry`: an untouched retry block inherits `otlp.retry` as a whole, but setting **any**
field in a signal's retry block overrides the **entire** policy for that signal (it does not merge
field-by-field with `otlp.retry`).

| Key | Default | Description |
|-----|---------|-------------|
| `otlp.metrics.enabled` / `otlp.logs.enabled` / `otlp.traces.enabled` | unset (inherits) | `null`/unset inherits (the signal is on); an explicit `false` stops exporting this signal without disturbing the others. |
| `otlp.metrics.protocol` / `otlp.logs.protocol` / `otlp.traces.protocol` | `""` | Empty inherits `otlp.protocol`. Accepts `grpc`, `http`, `http/protobuf`, or `stdout`. |
| `otlp.metrics.endpoint` / `otlp.logs.endpoint` / `otlp.traces.endpoint` | `""` | Empty inherits `otlp.endpoint`. |
| `otlp.metrics.headers` / `otlp.logs.headers` / `otlp.traces.headers` | `{}` | **Replaces** `otlp.headers` for this signal rather than merging. FILE-ONLY (maps aren't settable via env). |
| `otlp.metrics.tls.insecure` / `otlp.logs.tls.insecure` / `otlp.traces.tls.insecure` | unset (inherits) | `null` inherits `otlp.tls.insecure`; explicit `true`/`false` overrides. |
| `otlp.metrics.tls.insecure_skip_verify` / `otlp.logs.tls.insecure_skip_verify` / `otlp.traces.tls.insecure_skip_verify` | unset (inherits) | `null` inherits `otlp.tls.insecure_skip_verify`; explicit `true`/`false` overrides. |
| `otlp.metrics.tls.ca_file` / `otlp.logs.tls.ca_file` / `otlp.traces.tls.ca_file` | `""` | Empty inherits `otlp.tls.ca_file`. |
| `otlp.metrics.tls.cert_file` / `otlp.logs.tls.cert_file` / `otlp.traces.tls.cert_file` | `""` | Empty inherits `otlp.tls.cert_file`. |
| `otlp.metrics.tls.key_file` / `otlp.logs.tls.key_file` / `otlp.traces.tls.key_file` | `""` | Empty inherits `otlp.tls.key_file`. |
| `otlp.metrics.compression` / `otlp.logs.compression` / `otlp.traces.compression` | `""` | Inherits `otlp.compression` only when the signal has no transport override. See [effective compression](otel-configuration.md). |
| `otlp.metrics.timeout` / `otlp.logs.timeout` / `otlp.traces.timeout` | `0s` | `0` inherits `otlp.timeout`. |
| `otlp.metrics.max_request_size` / `otlp.logs.max_request_size` / `otlp.traces.max_request_size` | `0` | `0` inherits `otlp.max_request_size`. Same rejection-guard-not-splitter semantics as the common field. |
| `otlp.metrics.grpc_reconnection_period` / `otlp.logs.grpc_reconnection_period` / `otlp.traces.grpc_reconnection_period` | `0s` | `0` inherits `otlp.grpc_reconnection_period`. |
| `otlp.metrics.retry.enabled` / `otlp.logs.retry.enabled` / `otlp.traces.retry.enabled` | unset (inherits) | An untouched `retry` block inherits `otlp.retry` as a whole; setting this field overrides the whole policy for this signal. |
| `otlp.metrics.retry.initial_interval` / `otlp.logs.retry.initial_interval` / `otlp.traces.retry.initial_interval` | `0s` | See above - part of the same all-or-nothing per-signal retry override. |
| `otlp.metrics.retry.max_interval` / `otlp.logs.retry.max_interval` / `otlp.traces.retry.max_interval` | `0s` | See above. |
| `otlp.metrics.retry.max_elapsed_time` / `otlp.logs.retry.max_elapsed_time` / `otlp.traces.retry.max_elapsed_time` | `0s` | See above. |

---

## `enrichment` - device-name cache

The in-memory IP/nodeID→name cache, populated by the `devices` collector and used to enrich flow and
audit records.

| Key | Default | Description |
|-----|---------|-------------|
| `enrichment.cache_ttl` | `5m` | Staleness-alarm threshold for the device cache. If the cache hasn't refreshed within this window, a staleness signal is raised. |
| `enrichment.device_cache_stale_after` | `0s` | Age after which cached control-plane identity is explicitly marked stale. `0` preserves fresh-until-replaced behaviour. |

> Enrichment depends on the `devices` collector. If `devices` is disabled, flow/audit IP→name
> resolution silently degrades to `unknown`/`external`.

### `enrichment.reverse_dns`

Optional async reverse-DNS (PTR) enrichment of external (non-Tailscale) flow addresses. Off by
default. When enabled, resolved hostnames replace the `external` bucket / raw IP in
`tailscale.src.node` / `tailscale.dst.node` on flow logs and metrics. Lookups are async and cached;
the hot path never blocks. When `pii_filter.external_ips` is `false`, flow processing skips
both cached PTR lookups and new resolutions, even if reverse DNS is enabled.

| Key | Default | Description |
|-----|---------|-------------|
| `enrichment.reverse_dns.enabled` | `false` | Turn on reverse-DNS enrichment of external flow addresses. It can add about one flow-metric series per external IP. |
| `enrichment.reverse_dns.server` | `""` | Resolver to query as `ip` or `ip:port` (default port 53). Empty = system resolver. |
| `enrichment.reverse_dns.timeout` | `2s` | Per-lookup timeout. |
| `enrichment.reverse_dns.cache_ttl` | `24h` | Positive-result cache TTL. PTR records rarely change, so a long TTL keeps resolver load low. |
| `enrichment.reverse_dns.negative_ttl` | `5m` | Failed-lookup cache TTL. |
| `enrichment.reverse_dns.stale_ttl` | `1h` | How long past `cache_ttl` a resolved name may still be served while one background refresh runs. `0` disables stale serving. |
| `enrichment.reverse_dns.max_entries` | `50000` | Cache size bound. New external IPs beyond it are not resolved. Each entry takes about 150 bytes. |
| `enrichment.reverse_dns.acknowledge_cardinality` | `false` | Set `true` (once `cardinality.metric_limit` is sized) to silence the startup advisory that fires when reverse-DNS is enabled together with node-dimension flow labels. |

### `enrichment.geoip`

Optional geolocation and autonomous-system enrichment of external (non-Tailscale) addresses, from
MaxMind DB (`.mmdb`) files on local disk. Off by default. When `pii_filter.external_ips` is
`false`, country and continent are retained, including from a City database, but city, region,
coordinates and AS details are omitted from flow logs.

**Lookups never touch the network.** The databases are loaded into memory at startup and a lookup is
a radix-tree walk, so nothing is added to the flow-processing hot path. **Tailnet addresses are never
geolocated** - the CGNAT range `100.64.0.0/10` and the Tailscale ULA `fd7a:115c:a1e0::/48` are
skipped by construction, along with loopback, RFC 1918 and link-local.

Budget for the memory: roughly **9 MB for GeoLite2-Country plus 12 MB for GeoLite2-ASN**, held for the
process lifetime, and several times that for a City database. The files are read into the heap rather
than memory-mapped on purpose - truncating a mapped database (a plain `curl -o` over the old file,
say) faults every in-flight lookup and kills the process.

| Key | Default | Description |
|-----|---------|-------------|
| `enrichment.geoip.enabled` | `false` | Turn on geo/ASN enrichment. |
| `enrichment.geoip.country_database` | `""` | Path to a GeoLite2/GeoIP2 **Country** `.mmdb`. A **City** database is also accepted - it is a superset, and supplying one additionally fills locality, region and coordinates on flow logs when `pii_filter.external_ips` is `true`. Defaults to the downloader's install path when `download.enabled` is set. |
| `enrichment.geoip.asn_database` | `""` | Path to a GeoLite2/GeoIP2 **ASN** `.mmdb`. Defaults to the downloader's install path when `download.enabled` is set. |
| `enrichment.geoip.reload_interval` | `6h` | Re-stat the database paths and hot-swap a changed file. This is what makes an externally-managed database work - a `geoipupdate` cron, an init container, a mounted volume. `0` disables it. |
| `enrichment.geoip.acknowledge_cardinality` | `false` | Set `true` (once `cardinality.metric_limit` is sized) to silence the advisory that fires when `cardinality.flow.geo_dims` puts country labels on the **raw** flow-metric families. |
| `enrichment.geoip.download.enabled` | `false` | Fetch databases from MaxMind directly, so no sidecar is needed. |
| `enrichment.geoip.download.account_id` | `""` | MaxMind account ID. A free GeoLite2 account is enough. |
| `enrichment.geoip.download.license_key` | `""` | MaxMind license key. Keep it in an environment variable (`TS2OTEL_ENRICHMENT__GEOIP__DOWNLOAD__LICENSE_KEY`), never in YAML. |
| `enrichment.geoip.download.license_key_file` | `""` | Read the license key from a file instead (Docker/Kubernetes secret style). Mutually exclusive with the value above. |
| `enrichment.geoip.download.editions` | `[GeoLite2-Country, GeoLite2-ASN]` | MaxMind edition IDs to fetch; each installs as `<directory>/<edition>.mmdb`. Swap `GeoLite2-Country` for `GeoLite2-City` to get locality and coordinates on flow logs when `pii_filter.external_ips` is `true`. |
| `enrichment.geoip.download.directory` | `""` | Where databases are installed. Empty uses the platform state directory, beside the checkpoint file. **Mount it**, or every restart re-downloads. |
| `enrichment.geoip.download.interval` | `24h` | How often to ask MaxMind for a newer build. Each check is a conditional request, so an unchanged database costs a `304` and no download quota. |
| `enrichment.geoip.download.timeout` | `5m` | Per-edition download timeout. |
| `enrichment.geoip.download.endpoint` | `https://download.maxmind.com/geoip/databases` | Download API base. Override only for a local mirror. |

The downloader follows a redirect to the same scheme, host and port as the
endpoint. It also follows one to MaxMind's
[documented delivery host](https://dev.maxmind.com/geoip/updating-databases/)
over HTTPS, and sends no account credentials there. It refuses any other
redirect and reports the download as failed, so a mirror must serve files itself
or redirect to one of those two targets. Behind an egress firewall, allow both
the endpoint and the delivery host.

Keep the download directory on a persistent volume. Each edition records the
last successful check beside its installed database. Restarting with the same
database before the check interval elapses skips that request. If the database
is missing, a startup check runs as soon as downloads are allowed.

HTTP 429 pauses all editions in the directory, including across restarts. The
downloader honours a positive `Retry-After` with a one-minute minimum and a
seven-day maximum. Without usable guidance it waits 24 hours plus up to ten
minutes of jitter. Existing databases remain available, and local file reloads
keep their own schedule.

#### What lands where

The split is deliberate, and it is the whole cardinality story of this feature.

| Attribute | Flow **logs** | Flow **metrics** |
|-----------|---------------|------------------|
| `source.geo.country.iso_code`, `destination.geo.country.iso_code` | always | only with `cardinality.flow.geo_dims` |
| `source.geo.continent.code`, `destination.geo.continent.code` | always | only with `cardinality.flow.geo_dims` |
| `source.as.number`, `source.as.organization.name` (and `destination.*`) | when `pii_filter.external_ips` is `true` | **never** |
| `source.geo.locality.name`, `.region.iso_code`, `.location.lat`, `.location.lon` (City database only) | when `pii_filter.external_ips` is `true` | **never** |

Country and continent are bounded (~250 and 7 values) so they can safely become metric labels. The
autonomous system and the city-level fields are not bounded by anything useful - a log record is not
a time series, so they cost nothing there and would be a cardinality incident on a metric.

An address the databases do not cover produces **no** geo attributes rather than an `unknown`
placeholder: an absent attribute is queryable as absent, a fabricated one is a claim the data never
supported.

#### Attribute naming

The geo attributes are OpenTelemetry-native (`geo.country.iso_code`, `geo.continent.code`,
`geo.locality.name`, `geo.region.iso_code`, `geo.location.lat`/`.lon`), carried under the
`source.`/`destination.` prefixes that OTel's own semantic conventions sanction for them. The
autonomous-system attributes are **ECS** (`source.as.number`, `source.as.organization.name`), because
OpenTelemetry defines no autonomous-system namespace at all.

#### Licensing

GeoLite2 databases are governed by [MaxMind's GeoLite End User License Agreement](https://www.maxmind.com/en/geolite/eula)
and incorporate GeoNames data under CC BY 4.0. No database ships with this project - you supply your
own, whether by mounting it or by letting the downloader fetch it with your credentials.

> **Listener certificates reload without a restart.** Every TLS listener - admin, Prometheus, the
> streaming receiver and the webhook receiver - serves its certificate through a loader that notices
> an atomic file replacement and picks it up in place. There is no SIGHUP and no reload endpoint;
> config hot reload is a separate, parked decision, and a certificate does not need one.
>
> **A broken replacement keeps the previous certificate in service.** This is deliberate: an issuer
> writing cert and key non-atomically will be observed mid-write, so reloading eagerly into a partial
> file would turn a routine rotation into the outage this is meant to prevent. The failure is logged,
> counted, and shown per listener on the status page with its reason - treat it as "fix before the
> current certificate expires", not as an active outage. Expiry, last successful reload and a
> SHA-256 fingerprint of the leaf certificate are on the status page and exported as metrics; the
> fingerprint is a hash, never key material. See the
> [TLS certificate rotation runbook](runbooks.md#tls-certificate-rotation).
>
> **Relative paths resolve against the config FILE, not the working directory.** Every path-bearing
> field - each `*_file` secret sibling, every `cert_file`/`key_file`/`ca_file`, `checkpoint.file_path`
> and `ingress_wal.directory` - resolves a relative value against the directory containing the YAML
> config file. A self-contained config directory therefore works the same whether the binary is
> started from inside it, by systemd, or by a container entrypoint. Absolute paths are used as-is,
> and there is no fallback search: one candidate path, resolved once.
>
> A path supplied through a `TS2OTEL_*` environment variable is **never** reinterpreted this way and
> keeps its traditional working-directory meaning. The environment is set by whoever launches the
> process, which is a different actor from whoever wrote the config file, and silently resolving
> their path against a directory they never mentioned would be worse than the old behaviour. With no
> `-config` file at all, every relative path keeps working-directory semantics - there is no config
> directory to resolve against.
>
> An error names both paths - `admin.tls.cert_file "certs/tls.pem" (resolved to
> "/etc/ts2otel/certs/tls.pem"): no such file` - because the configured path on its own looks correct
> and the resolved path on its own looks unrelated to anything in the config.
>
> **Editor validation (JSON Schema).** `config.schema.json` at the repository root is a generated
> draft-07 JSON Schema covering every configuration key's shape - name, type, closed value sets, and
> the numeric ranges that are validated unconditionally. Point an editor at it via
> [yaml-language-server](https://github.com/redhat-developer/yaml-language-server) by putting this
> line in your `config.yaml` (`config.example.yaml` already carries it):
>
> ```yaml
> # yaml-language-server: $schema=https://raw.githubusercontent.com/rknightion/tailscale2otel/main/config.schema.json
> ```
>
> The schema cannot express cross-field rules - mutually exclusive keys (a value field and its
> `*_file` sibling), a field required only when another takes a particular value, or relationships
> between whole sections (`tailscale.tailnet` vs. `tailnets:`). Those are enforced only at runtime by
> `Config.Validate()`, and bounds that apply only when a gating field is enabled are deliberately
> left out rather than encoded as unconditional ones. **Passing the schema is necessary, not
> sufficient:** run `tailscale2otel -validate` against your real config file as the authoritative
> pre-flight check.
>
> **Every problem in one pass.** `-validate` reports ALL independent problems it can, not just the
> first, so repairing a large config is not a fix-run-fix loop. A rule that cannot be evaluated
> because an earlier value is invalid is skipped rather than reported as derived nonsense - twelve
> diagnostics describing one root cause would be worse than the single error it replaced. Errors go
> to stderr and advisories to stdout, so `-validate >/dev/null` still shows what failed.
>
> `-validate -json` emits a stable array of `{severity, path, message, remediation}` for CI and
> editors. `-warnings-as-errors` makes any advisory fail the exit code, for a deployment gate that
> refuses to ship on a warning. No diagnostic ever contains a secret VALUE - a complaint about a
> malformed credential names the key. `tools/configcheck` reports every diagnostic per file too,
> followed by a `FAIL <file>` summary line.
>
> `-validate` proves the config parses and its cross-field rules hold; it makes no network call.
> To prove the credentials and every enabled collector actually work, use `tailscale2otel
> -preflight`, which runs one collection cycle without starting a listener, exporting, or
> persisting a checkpoint - see
> [Getting started](getting-started.md#check-a-configuration-before-a-rollout).
>
> **`-print-effective-config` shows every key's effective value, redacted, and exits** - the same
> complete key set and redaction rules (by TYPE, never by field name) the admin status page and
> support bundle use: a `config.Secret` field (scalar or inside a `map[string]Secret`) never renders
> a value, only `{secret: true, set, source}`; every other key, including each entry of a
> multi-tailnet `tailnets:` list, prints its actual effective value. Output is JSON by default
> (`-print-effective-config-format yaml` for YAML instead), one row per key, sorted by key for a
> byte-identical result across runs. Add `-print-effective-config-provenance` to also see which
> layer won for every key - `"default"`, `"file"`, or `"env"` - still never a secret's content, just
> its origin; note this can only ever report `"value"`-style ambiguity as `"file"` or `"env"`
> specifically, which is strictly more precise than the admin status page's own secret `source`
> field (`"unset"` / `"value"` / `"file"`), where `"value"` cannot tell a YAML-set secret from an
> env-set one apart. A name-keyed tailnet OAuth secret overlay reports `"env"` on the matching
> `tailnets.<index>.auth.oauth.client_secret` row. If `collectors.flowlogs.replay_seen_capacity` is
> `null` in YAML and has no non-blank environment override, its row reports `"default"` and the
> effective value, adjusted for checkpoint sizing when applicable. An explicit capacity reports
> `"file"` or `"env"` even when it equals the nominal default; a non-blank environment override
> reports `"env"` even when it matches the file value. There is no flag anywhere in
> this command that disables redaction.

> **`-adopt-flow-db <tailnet>` claims a pre-4.0.0 flow database and exits.** Databases written
> before 4.0.0 are named `flows-<tailnet>.db` and carry no tailnet identity row, so the service
> refuses to adopt one on its own - the filename is influenceable and cannot prove which tailnet the
> rows belong to. Naming the tailnet on the command line is that assertion. The command stamps the
> identity, moves the file to the digest-qualified name, reports the row count and exits; it is safe
> to re-run and safe to interrupt. Run it once per tailnet with the service stopped. See
> [Adopting a database written before 4.0.0](flow-view.md#adopting-a-database-written-before-400).

> **Upgrade note - resolved names are now served past their TTL by default.** Previously a positive
> entry became a miss the instant `cache_ttl` elapsed, so `tailscale.src.node` / `tailscale.dst.node`
> fell back to `external` for the whole time the background refresh took, and flapped
> hostname → external → hostname at every expiry. That split the metric series. With
> `stale_ttl: 1h` (the new default) the last-known name keeps being served for up to an hour past
> `cache_ttl` while exactly one refresh runs, and a refresh that FAILS leaves the name in place
> rather than dropping it to a negative entry - a transient resolver blip no longer costs an hour of
> `external` labels. Set `stale_ttl: 0` to restore the old immediate-miss behaviour. Two consequences
> worth knowing: a PTR record that genuinely changed is reflected up to `stale_ttl` later than
> before, and entries occupy the cache for `cache_ttl + stale_ttl` rather than `cache_ttl`, so a
> cache sized close to `max_entries` may see slightly more overflow. Stale serving is visible as the
> `stale` result on `tailscale.rdns.cache.lookups`, the new `tailscale.rdns.refreshes` counter, and
> the `stale_expired` eviction reason.

> **A cache "miss" does not always schedule a resolution.** The `tailscale.rdns.cache.lookups`
> metric's `miss` result covers every sighting that isn't a cached hit or cached negative - but a
> background resolution is only actually scheduled when the address isn't already in flight and the
> cache/worker pool has capacity. A repeat sighting of an address whose resolution is already pending,
> or one that arrives while the cache/worker pool is at capacity, still counts as a `miss` without
> issuing a new query. Don't alert on "misses without a matching query" as a resolver-health signal -
> that gap is expected under normal load, not a fault.

---

## `cardinality` - metric/label cardinality controls

These knobs trade detail for active-series count. They apply to the shared processors, so they take
effect no matter whether logs arrive by poll or by stream.

### Top-level cardinality keys

| Key | Default | Description |
|-----|---------|-------------|
| `cardinality.metric_limit` | `10000` | Hard per-instrument series cap. Beyond this the OTLP SDK collapses extra series into `otel_metric_overflow` (silent loss of detail). Size it above your busiest flow-metric cardinality. `0` or negative = unlimited. |
| `cardinality.derp_region_rollup` | `true` | Emit tailnet-wide per-DERP-region rollup gauges (`tailscale.derp.region.*`) from the devices collector. |
| `cardinality.subnet_route_rollup` | `true` | Emit the per-CIDR advertised and effective router counts (two series per subnet CIDR) from the devices collector. The fleet exit/subnet count aggregates emit regardless. |
| `cardinality.warning_threshold` | `2000` | The admin status page's cardinality view flags a source metric at/above this active-series count (self-observability only). `0` disables the warning level. |
| `cardinality.critical_threshold` | `8000` | The status page flags a source metric critically at/above this active-series count. Must be `>=` `warning_threshold` when both are set. A value above `metric_limit` can never fire (a metric's count pins at `metric_limit`) and triggers a startup advisory. `0` disables the critical level. |
| `cardinality.label_value_sample_cap` | `100` | Distinct values retained per `(metric, label)` by the self-observability cardinality tracker to power the status page's label-cardinality views. Beyond the cap the label is marked capped and its example values truncated (a memory guard for high-cardinality labels such as per-flow IPs). `0` disables label-value capture. |

### `cardinality.flow` - flow metric shaping

These knobs affect flow **metrics** only. Flow **logs** carry detail regardless of these knobs, subject to `pii_filter.external_ips`.

!!! warning "`metrics_mode` gates the port toggles"
    `source_port` and `destination_port` apply **only to the raw families**, so under the default
    `metrics_mode: rollup` they are inert - setting one to `true` changes nothing and reports no
    error. The **Applies to** column below says which mode each knob needs. If a dimension you
    configured is missing from your metrics, check `metrics_mode` first.

| Key | Default | Applies to | Description |
|-----|---------|------------|-------------|
| `cardinality.flow.metrics_mode` | `rollup` | - | Which flow metric families to emit. `rollup` - bounded top-N `*.rollup` families (lowest cardinality; adds per-source-node `tailscale.network.unique.*` gauges). `all` - per-connection raw families shaped by the toggles below. `both` - emit both (≈2× series; summing them double-counts - a startup WARN fires). |
| `cardinality.flow.rollup_top_n` | `500` | `rollup`, `both` | Number of busiest source/destination node pairs kept per flush; the rest fold into `__other__`. `0` selects the default (500). |
| `cardinality.flow.source_port` | `false` | `all`, `both` | Add `source.port` to flow **metrics**. **Inert under `rollup`.** Ports are always present on flow **logs**. The single most expensive knob here - ephemeral source ports are effectively unbounded. |
| `cardinality.flow.destination_port` | `false` | `all`, `both` | Add `destination.port` to flow **metrics**. **Inert under `rollup`**, where `tailscale.dst.service` is the bounded stand-in. |
| `cardinality.flow.node_dims` | `true` | all modes | Include `tailscale.src.node`/`tailscale.dst.node` device names on flow metrics - *who talked to whom*. Off keeps totals accurate but drops the per-peer breakdown, and suppresses the `tailscale.network.unique.*` gauges (they are keyed by source node, so emitting them would reintroduce exactly the cardinality this removes). |
| `cardinality.flow.identity_dims` | `false` | all modes | Include the per-flow endpoint identity - `tailscale.{src,dst}.user`, `.tags` and `.os` - on flow **metrics**. Sourced from the `srcNode`/`dstNodes` blocks the control plane embeds in every flow record, so it costs no extra API call. Identity is a property of the **node**, so with `node_dims` on it widens the label set without multiplying the series count. **Requires `node_dims`** and is ignored without it: identity would otherwise become the only dimension splitting the metric, reintroducing the cardinality that turning `node_dims` off is meant to shed. Off by default because `user` is an email address. Flow **logs** carry these attributes regardless. PII filtering still applies: `tailscale.{src,dst}.user` is classified as an email. On the `*.rollup` families the `__other__` remainder drops identity - the fold is many nodes, so it has no single user to report. |
| `cardinality.flow.geo_dims` | `false` | all modes | Add source and destination country and continent codes to flow **metrics** (needs `enrichment.geoip`). See [`enrichment.geoip`](#enrichmentgeoip). The added series are few under `rollup`, but on the raw families they split the `external` series about 250 ways. |
| `cardinality.flow.collapse_external` | `true` | all modes | Bucket unresolved/off-tailnet IPs as `external`/`unknown` instead of the raw address. Off = one series per distinct external IP. |
| `cardinality.flow.exit_node_attribution` | `true` | all modes | Emit the bounded `tailscale.exit_node.io`/`tailscale.exit_node.packets` counters attributing exit traffic to the relaying node (bounded by exit-node count). Independent of `metrics_mode`. |

**Always on, no toggle.** Two dimensions are emitted on both metric families unconditionally, because
each has a fixed, small value space:

- `tailscale.dst.service` - the IANA service name for the destination port and transport
  (`tcp/443` → `https`), from an embedded copy of the IANA registry. It is the bounded stand-in for
  the destination port: you can ask "how much HTTPS ran between these two nodes" without ephemeral
  ports splitting the series. Ports that map to no registered name omit the attribute entirely.
- `tailscale.path` - how the two nodes actually reached each other, read off the underlay endpoint:
  `direct` or `derp`. A relayed connection additionally carries `tailscale.derp.region_id`, the
  numeric region from the relay marker. Both appear on **physical traffic only**; the overlay traffic
  types describe what the tailnet carried rather than how, so they carry no path rather than one that
  would read as `direct`. Compare IDs within one tailnet using
  [active public map matches](derp-inventory.md#matching-device-reports).
  The device attribute `tailscale.derp.region` holds a name.

### `cardinality.per_entity` - per-entity gauge gates

Set a toggle to `false` to limit per-entity telemetry while retaining fleet aggregates. All default
to `true`.

| Key | Default | Description |
|-----|---------|-------------|
| `cardinality.per_entity.device` | `true` | Emit per-device gauges (online, last-seen, key-expiry, DERP latency, routes). DERP latency also requires `cardinality.per_entity.device_derp_latency`. `false` leaves only `tailscale.devices.count`. |
| `cardinality.per_entity.device_derp_latency` | `true` | Emit per-device DERP latency, with series scaling as devices reporting latency times regions probed. Region rollups are independent. |
| `cardinality.per_entity.user` | `true` | Emit per-user gauges (devices, connected, last-seen). `false` leaves only `tailscale.users.count`. |
| `cardinality.per_entity.key` | `true` | Emit the per-key gauges (`tailscale.key.expiry`, `tailscale.key.scopes`, `tailscale.key.preauthorized`). `false` keeps aggregate metrics and expiry warnings. [Federated identities](federated-identity-coverage.md#upgrading-queries-and-alerts) always contribute only to aggregates, even with per-key output enabled. |
| `cardinality.per_entity.oauth_app` | `true` | Emit per-app scope count, scope class, allowed node attribute count and redirect URI count gauges, plus `tailscale.oauth_app.info` events. Set to `false` to keep only the app inventory count and age histogram. |
| `cardinality.per_entity.webhook` | `true` | Emit per-webhook gauges. `false` leaves only the aggregate count. |
| `cardinality.per_entity.service` | `true` | Emit per-service gauges. `false` leaves only the aggregate count. |

`collectors.oauth_apps.enabled` controls whether the exporter polls the app inventory.
`cardinality.per_entity.key` controls per-key telemetry from the separate keys inventory, which
includes OAuth client trust credentials.

---

## `collectors` - per-source polling

Each collector has an `enabled` setting. The local peer status collector uses a fixed
one-minute interval. The two **log** collectors (`flowlogs`,
`auditlogs`) additionally have `source` and a set of windowing fields; the rest are point-in-time
snapshots.

### Common fields

| Field | Applies to | Default | Description |
|-------|-----------|---------|-------------|
| `<collector>.enabled` | all | per-collector | Whether the collector runs. Both `node_metrics` and `peer_status` default to `false`. |
| `<collector>.interval` | all except `peer_status` | per-collector | Poll cadence. Snapshot collectors read once per interval; window (log) collectors poll one time-window per interval. |

### `source` and the windowing fields (`flowlogs` / `auditlogs` only)

`source` selects how the log collector obtains data:

- **`poll`** (default) - the exporter pulls logs from the Tailscale API on `interval`, one
  time-window per tick.
- **`stream`** - logs are **pushed** to the [`streaming`](#streaming-splunk-hec-log-receiver)
  receiver instead; the exporter does not poll this log type.
- **`objectstore`** - the exporter reads Tailscale's export objects from an S3-compatible bucket
  instead of calling the API. Available for **both** log types, each with its own destination:
  [`collectors.flowlogs.objectstore`](#collectorsflowlogsobjectstore-the-s3-export-as-an-ingestion-source)
  and [`collectors.auditlogs.objectstore`](#collectorsauditlogsobjectstore-the-configuration-log-export).
  The windowing fields below are ignored; the object-store block has its own interval and lookback.
- **`both`** - poll *and* accept the stream. **Discouraged:** the same record can be double-counted.
  Cross-source de-duplication is a best-effort failsafe, not a guarantee, and a startup WARN fires.

Pick exactly one method per log type. Which fields are honored depends on `source`:

| Field | Applies to | `poll` | `stream` | Purpose |
|-------|-----------|:------:|:--------:|---------|
| `enabled` | both | ✓ | ✓ | Turn the collector on/off. |
| `source` | both | ✓ | ✓ | Select the ingestion path. |
| `interval` | both | ✓ | - | Poll cadence (no poller runs under `stream`). |
| `lag` | both | ✓ | - | Query only up to `now − lag`, so late-arriving records aren't missed. Must be **≥ 0** (a negative lag pushes the window end into the future and permanently skips records that arrive within it - rejected at startup). |
| `initial_lookback` | both | ✓ | - | Cold-start reach-back when there is no checkpoint yet. Must be **> 0** - `0` (or negative) leaves the poll window's `from ≥ to` forever, so the collector never polls and never checkpoints; rejected at startup rather than silently stalling. |
| `max_window` | both | ✓ | - | Cap a single tick's window so a long outage catches up over several ticks. `0` (or negative) means **no cap** (the explicit sentinel). A *positive* `max_window ≤ interval` can never catch up (each tick advances at most `max_window`, so a backlog grows or stalls forever), and is now **rejected at startup** as a hard validation error - use `max_window > interval`, or `0` for no cap. Stream-only collectors are unaffected (they have no catch-up window). **Must be tuned together with [`tailscale.http.timeout`](#tailscalehttp)**: a catch-up window that takes longer to fetch+decode than the timeout fails every attempt identically and never advances (see the note under `tailscale.http`). |
| `replay_overlap` | `flowlogs` | ✓ | - | Reread this much before the durable high-water mark so a record that became available after the first completed query can still arrive. Default `5m`; `0` disables; maximum `1h`. This is distinct from `lag`: lag delays closing the newest window, while replay deliberately revisits already completed time. |
| `replay_seen_capacity` | `flowlogs` | ✓ | - | Maximum durable SHA-256 connection identities retained to suppress the intentional replay across restart. Base default `131072`, reduced at load time when needed to fit the checkpoint budget. Valid range `1..1048576` while replay is enabled. Raw node IDs and endpoints are never checkpoint keys. |
| `log_mode` | `flowlogs` | ✓ | ✓ | Log detail level - output shaping in the shared processor. |
| `max_log_records_per_window` | `flowlogs` | ✓ | ✓¹ | Cap on emitted flow LOG records (see below). |

¹ Under `poll` the budget is shared across the whole poll window; under `stream` it is applied per
received record. Either way, **metrics are never capped - only logs.**

> The four windowing fields exist purely to drive the poller, so they are **ignored when
> `source: stream`**. The `streaming`/`webhook` receivers and the pollers feed the *same* processors,
> which is why `log_mode` and the `cardinality.*` knobs apply on every path.
>
> **`source: stream` requires a live ingestion path.** It is rejected at startup unless
> `streaming.enabled: true`; in multi-tailnet mode it additionally requires `streaming.routes` so the
> collector has an unambiguous receiving runtime. Otherwise the collector would have no way to receive
> records and would silently ingest nothing. Use `source: poll` (the default) or `both` when the receiver is off.

### `collectors.devices`

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.devices.enabled` | `true` | Emit device gauges + counts and **populate the enrichment cache**. Flow and audit IP-to-name enrichment needs it: without it, names degrade to `unknown`/`external`. |
| `collectors.devices.interval` | `60s` | Poll cadence. |
| `collectors.devices.change_log_enabled` | `false` | Emit structured device add/remove and field-change records. PII-bearing fields continue to follow `pii_filter`. |
| `collectors.devices.collect_routes` | `false` | Also emit per-device subnet-route gauges. Read from the inline device data - **no extra API call**. |
| `collectors.devices.collect_connectivity` | `true` | Emit per-device NAT/connectivity health (`tailscale.device.connectivity.*`: hard_nat, endpoints, direct_capable, udp, ipv6) plus the fleet connectivity rollups (`tailscale.devices.hard_nat`/`direct_capable`/`client_supports`). Read from the inline device data - **no extra API call**. Per-device gauges additionally gated by `cardinality.per_entity.device`. |
| `collectors.devices.public_address_changes` | `false` | Count [public address changes](public-address-changes.md) across the fleet. Requires `collect_posture`. The collector always excludes `ip:publicAddress` from details, labels and compliance checks. |
| `collectors.devices.collect_posture` | `false` | Also fetch device posture attributes (one **extra API call per device per tick**) and emit posture log events. |
| `collectors.devices.collect_device_invites` | `true` | Also fetch outstanding device share invites per device (one **extra API call per device per tick**, N+1) and emit `tailscale.device_invites.count`. Requires the `device_invites:read` OAuth scope (covered by `all:read`). Per-device failures are non-fatal. |
| `collectors.devices.subrequest_concurrency` | `1` | Maximum concurrent per-device posture/invite calls. `1` preserves sequential behaviour. |
| `collectors.devices.posture_compliance_checks` | `[]` | Bounded exact-match checks with `name`, `attribute`, and `equals`; a missing or different attribute counts as failing. Names become label values, not metric names. |
| `collectors.devices.posture_log_mode` | `changes` | Controls the `tailscale.device.posture` log (requires `collect_posture`). `changes` - full dump on first scrape then deltas only. `always` - every scrape. `off` - suppress the log (the posture gauge metric is still emitted). |
| `collectors.devices.expiry_log_mode` | `daily` | Controls both node-key and posture-attribute expiry WARN cadence. `daily` logs a change immediately plus at most one reminder per 24h; `always` preserves every-scrape behavior; `off` suppresses only the logs. Metrics still emit. |
| `collectors.devices.attribute_namespaces` | `["intune","jamf","kandji","crowdstrike","sentinelone","kolide","ip"]` | Device posture-attribute namespace prefixes promoted to `tailscale.device.attribute{,.info}` metrics (requires `collect_posture`). `["*"]` promotes every namespace; `[]` disables the attribute metrics. Comma-separated in env: `TS2OTEL_COLLECTORS__DEVICES__ATTRIBUTE_NAMESPACES=intune,jamf`. |
| `collectors.devices.attribute_key_limit` | `200` | Busiest posture keys promoted fleet-wide; overflow keys are dropped and counted. `0` or negative is unlimited. The SDK `cardinality.metric_limit` remains the last-resort backstop. |
| `collectors.devices.attribute_value_limit` | `50` | Busiest values per posture key on the `.info` gauge; overflow folds to `value="__other__"`. `0` or negative is unlimited. |
| `collectors.devices.collect_tag_rollup` | `true` | Emit the `tailscale.devices.by_tag` distribution gauge (one series per ACL tag). `false` keeps the other fleet-hygiene aggregates (`untagged`/`ephemeral`/`by_version`/`key_expiry`). |
| `collectors.devices.tag_rollup_limit` | `50` | Cap on distinct tag series for `tailscale.devices.by_tag`: the busiest N tags by device count keep their own series; the rest fold into a single `tailscale.tag="__other__"` series. `0` or negative = unlimited. |

### `collectors.flowlogs`

Network flow logs → aggregated traffic counters + per-connection flow logs.

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.flowlogs.enabled` | `true` | Whether flow logs are collected. |
| `collectors.flowlogs.source` | `poll` | `poll` \| `stream` \| `objectstore` \| `both`. See [`source`](#source-and-the-windowing-fields-flowlogs-auditlogs-only) and [`objectstore`](#collectorsflowlogsobjectstore-the-s3-export-as-an-ingestion-source). |
| `collectors.flowlogs.interval` | `60s` | Poll cadence (poll only). |
| `collectors.flowlogs.lag` | `120s` | Tail-safety margin; query up to `now − lag` (poll only). Flow logs have a noticeable tail, hence the larger default than audit. |
| `collectors.flowlogs.initial_lookback` | `5m` | Cold-start reach-back (poll only). |
| `collectors.flowlogs.max_window` | `1h` | Catch-up cap for one tick (poll only). |
| `collectors.flowlogs.dedup_capacity` | `16384` | Connection identities retained for poll-window and cross-source dedup. Must be positive; unlimited is deliberately unsupported because an unbounded set is a memory leak. |
| `collectors.flowlogs.replay_overlap` | `5m` | Reread this much of completed poll history for late API records (`0` disables; maximum `1h`). Separate from the tail-safety `lag`. |
| `collectors.flowlogs.replay_seen_capacity` | `131072` before checkpoint sizing | Bounded durable hashed connection identities used to suppress the replay across restart (`1..1048576` while enabled). |
| `collectors.flowlogs.trusted_reporter_node_ids` | `[]` | Optional allowlist of verified `FlowLog.NodeID` reporters, classified as `configured`. The reporter observation metric carries only the bounded trust/consistency classes, never these raw IDs. |
| `collectors.flowlogs.trusted_reporter_tags` | `[]` | Optional authoritative device tags that classify a verified reporter as `tagged`. Only the devices collector's control-plane cache can grant tag trust; tags embedded in the flow record never do. Other reporters are `untrusted`; with both trust lists empty, reporter trust is `unconfigured`. |
| `collectors.flowlogs.log_mode` | `per_connection` | Flow-log detail. One of `per_connection` (one log per 5-tuple), `per_record` (one summary log per node window), or `off` (no flow logs, metrics only). |
| `collectors.flowlogs.max_log_records_per_window` | `0` | Cap on flow LOG records emitted (`0` = unlimited). Excess is counted into `tailscale.network.flow.logs_dropped`. Metrics are never capped. |

When `replay_seen_capacity` is omitted or `null` (how the Helm chart and `config.example.yaml` ship it), the exporter keeps `131072` for a single tailnet with a
file checkpoint. It can retain fewer identities per tailnet when several pollers share a file or
when using Kubernetes checkpoints. Kubernetes sizing uses the most constrained ConfigMap shard
and gives no credit for compression, so the same configuration gets the same capacity after a
restart. Less retained history can let duplicates through during replay.

An explicit YAML or environment value is kept. If it exceeds the conservative checkpoint budget,
`-validate` and startup warn without rejecting the configuration; for Kubernetes the warning names the 1 MiB (1048576 bytes) ConfigMap shard limit. Use the suggested lower capacity
if one is available. The estimate reserves some room for other rows but cannot account for all
other checkpoint state or older flow rows with non-UTC timestamps. It does not apply to memory
checkpoints, non-polling sources or disabled replay.

#### `collectors.flowlogs.objectstore` - the S3 export as an ingestion source

Tailscale can export network flow logs to an S3-compatible bucket. Reading that export is the third
ingestion path (`collectors.flowlogs.source: objectstore`), and the cheapest one for a large tailnet:
the objects are immutable, already batched, and cost no API quota. It is also the only practical way
to backfill a long history.

The records in the bucket are the **same** records the API returns, so they go through the same
processor and produce the same signals. That is also why running `objectstore` alongside `poll` or the
stream receiver double-counts - pick one, exactly as for the other sources.

Every field below applies **only** when `source: objectstore`.

**This block is the destination for single-tailnet mode.** With a `tailnets:` list every entry carries
its own destination under `tailnets[].objectstore.flow` instead, with the same fields and no
inheritance from here - see
[per-tailnet object-store destinations](#tailnets-multi-tailnet-msp-mode). An endpoint that is not an
absolute `http://`/`https://` URL with a host is rejected at startup either way: the S3 client cannot
be built from it, and that is an immutable fault rather than something a retry fixes.

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.flowlogs.objectstore.endpoint` | `""` | **Required.** Service URL, e.g. `https://s3.eu-west-2.amazonaws.com`, or a MinIO/Ceph address. Deliberately not derived from the region: a non-AWS implementation would be derived wrong. Must be an absolute `http`/`https` URL with a host. |
| `collectors.flowlogs.objectstore.region` | `""` | **Required.** Part of the request signature, so a wrong or missing value fails every request with HTTP 403 rather than degrading quietly. |
| `collectors.flowlogs.objectstore.bucket` | `""` | **Required.** The bucket Tailscale exports into. |
| `collectors.flowlogs.objectstore.prefix` | `""` | The export's root within the bucket, above the `YYYY/MM/DD` partitions. **No leading slash** - an S3 key prefix has none, and Tailscale writes none. One is accepted but warned about, because it forms part of this feed's durable checkpoint identity: removing it later reads as a brand-new feed, so the cursor and seen set start over and up to `initial_lookback` of already-ingested objects are re-emitted. |
| `collectors.flowlogs.objectstore.layout` | `partitioned` | How objects are arranged under `prefix`: `partitioned` or `flat`. Not autodetected - see [export layouts](#export-layouts-partitioned-vs-flat) below. Any other value is a startup error. |
| `collectors.flowlogs.objectstore.path_style` | `false` | Address as `<endpoint>/<bucket>/<key>` rather than `<bucket>.<endpoint>/<key>`. Required by most non-AWS implementations. Getting it backwards shows up as a DNS failure, not an HTTP error. |
| `collectors.flowlogs.objectstore.allow_insecure_http` | `false` | Permit plaintext HTTP to a **remote** object-store endpoint. HTTP loopback endpoints (`localhost`, `127.0.0.0/8`, `::1`) remain available without the override for local MinIO development. Enabling this sends signing credentials and temporary session tokens over the network without TLS and emits a startup warning; prefer HTTPS. |
| `collectors.flowlogs.objectstore.access_key_id` | `""` | Static credential. **Set via `TS2OTEL_*` env only.** Leave empty to use the ambient chain (below). |
| `collectors.flowlogs.objectstore.access_key_id_file` | `""` | Read the static access key ID from this path instead of an inline value. Set value **or** file, never both; content is whitespace-trimmed at startup. |
| `collectors.flowlogs.objectstore.secret_access_key` | `""` | Static credential. **Env only.** |
| `collectors.flowlogs.objectstore.secret_access_key_file` | `""` | Read the static secret access key from this path instead of an inline value. Set value **or** file, never both; content is whitespace-trimmed at startup. |
| `collectors.flowlogs.objectstore.session_token` | `""` | Static credential, temporary sessions only. **Env only.** |
| `collectors.flowlogs.objectstore.session_token_file` | `""` | Read the temporary session token from this path instead of an inline value. Set value **or** file, never both; content is whitespace-trimmed at startup. |
| `collectors.flowlogs.objectstore.interval` | `60s` | How often the bucket is listed. |
| `collectors.flowlogs.objectstore.lookback` | `1h` | How far back past the cursor each listing reaches, so an object that arrived late is still found. Setting it below `interval` is warned about: the overlap would be smaller than the gap between listings, so an object landing between two cycles could be missed. |
| `collectors.flowlogs.objectstore.initial_lookback` | `6h` | Cold-start reach-back, so a first run against a bucket holding months of exports does not try to ingest all of it. **Clamped to `delivery.log_max_record_age` (six days by default).** With that clamp disabled, `layout: partitioned` additionally enumerates at most the newest 14 day partitions and warns about a larger lookback; flat and recorder layouts have no partition cap. |
| `collectors.flowlogs.objectstore.max_objects` | `200` | Objects ingested per cycle. Exceeding it is not an error: the remainder is counted into `tailscale2otel.objectstore.skipped{reason="per_cycle_budget"}`, logged at WARN, reported by the `tailscale2otel.objectstore.backlog` gauge, and picked up next cycle. |
| `collectors.flowlogs.objectstore.max_seen_keys` | `5000` | Durable seen-object identities retained per destination. Too small a value can re-admit an evicted object inside the lookback as new; must be positive. |
| `collectors.flowlogs.objectstore.max_object_wire_bytes` | `67108864` (64 MiB) | Maximum GET response bytes read from one object. A breach quarantines that object as a durable gap, including compressed objects that consume work without producing decoded rows. Must be positive. |
| `collectors.flowlogs.objectstore.max_object_decompressed_bytes` | `33554432` (32 MiB) | Maximum decompressed bytes accepted from one object. A breach quarantines that object as a durable gap. Must be positive. |
| `collectors.flowlogs.objectstore.max_object_records` | `100000` | Maximum records accepted from one object. A breach quarantines that object as a durable gap. Must be positive. |
| `collectors.flowlogs.objectstore.max_cycle_wire_bytes` | `536870912` (512 MiB) | Maximum GET response bytes read in one cycle. Once reached, the current object and untouched objects are deferred without creating gaps. Must be positive and at least `max_object_wire_bytes`. |
| `collectors.flowlogs.objectstore.max_cycle_decompressed_bytes` | `268435456` (256 MiB) | Maximum decompressed bytes processed in one cycle. Once reached, untouched objects are deferred to a later cycle without creating gaps. Must be positive and at least `max_object_decompressed_bytes`. |
| `collectors.flowlogs.objectstore.max_cycle_records` | `500000` | Maximum records processed in one cycle. Once reached, untouched objects are deferred to a later cycle without creating gaps. Must be positive and at least `max_object_records`. |

##### Export layouts: `partitioned` vs `flat`

Tailscale's own export always writes day partitions. Verified against a live export on 2026-07-27, for
both the network and configuration log types, the keys look like this - the date appears **twice**, in
the partitions and again in a self-contained basename:

```
<prefix>/YYYY/MM/DD/YYYY-MM-DD-HH-MM-SS.ndjson[.zst|.gz]
```

The extension follows the destination's `compressionFormat`: `.ndjson` for `none`, `.ndjson.zst` for
`zstd`, `.ndjson.gz` for `gzip` (all three observed live). The configured `s3KeyPrefix` is used
verbatim, so it must carry its own trailing slash. Tailscale also writes a **zero-byte object** for an
upload period with nothing to report; that is a normal empty object, not an error.

Tailscale's documentation describes a time-only basename instead
(`<prefix>/YYYY/MM/DD/HH:MM:SS.json[.zst|.gz]`). That form has never been observed from the live
publisher, but it is accepted too, so a change of publisher behaviour would not silently drop data.

`layout: partitioned` (the default) enumerates exactly the `YYYY/MM/DD/` partitions spanning the
listing window. That bound is what keeps a first run against a bucket holding months of exports from
walking all of it, and it is the right setting for every bucket Tailscale writes to directly.

A **copied or mirrored** export can end up flattened, with self-contained basenames and no partition
directories above them:

```
<prefix>/YYYY-MM-DD-HH-MM-SS.ndjson[.zst|.zstd|.gz|.gzip]
```

Those keys have always parsed, but under `partitioned` they are never **listed**, so they were never
discovered. `layout: flat` lists `prefix` itself with no delimiter, which finds them.

Choosing `flat` is an explicit decision and emits a startup advisory. There is no `auto`: the two
layouts are distinguishable only by listing the bucket, and guessing wrong changes what the durable
scan positions mean.

What to know before setting it:

- **`flat` is a superset, so a mixed bucket works.** An undelimited listing of `prefix` also returns
  everything beneath the day partitions, and both key shapes parse, so one bucket holding both is
  fully ingested.
- **It costs more LIST requests.** There are no partitions to bound the re-walk, so once caught up
  every cycle re-walks the prefix. Each cycle is still bounded - one listing of at most
  `max_objects * 4` keys - and resumes from a durable position, so no single cycle scans an unbounded
  bucket. But a large flat prefix takes several cycles per full sweep, and a newly written object is
  discovered only when the walk reaches its key, which raises ingestion latency accordingly.
- **A time-only key directly under a flat root stays unreadable.** `<prefix>/HH:MM:SS.json`
  carries no date - the date lives in the three directories the flattening removed - so it is counted
  into `tailscale2otel.objectstore.skipped{reason="unrecognized_key"}` rather than guessed at. Only
  the self-contained `YYYY-MM-DD-HH-MM-SS` basename is genuinely flat-readable.
- **Switching layout is safe in both directions.** The scan positions the other layout wrote are
  recognized as stale on the first cycle after the switch and deleted there, so nothing is left behind
  to be listed under one layout and never pruned under the other. `lookback` still bounds recovery:
  an object older than the overlap window is out of reach under either layout.

With a `tailnets:` list the key is `tailnets[].objectstore.flow.layout`, per entry, with the same
values and the same default.

**Credentials.** The three credential values are `config.Secret` fields: config dumps, structured
logs, validation errors, and the admin status surface redact or omit them. They are revealed only
when the S3 provider client is constructed. Each has a `_file` sibling for a mounted Secret; setting
both a value and its file is a startup error.

Leave all three values and files empty and the ambient chain is used, in this order:
the environment (`AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` / `AWS_SESSION_TOKEN`), then **web
identity** (`AWS_ROLE_ARN` + `AWS_WEB_IDENTITY_TOKEN_FILE` - this is IRSA on EKS), then the
**container credential endpoint** (`AWS_CONTAINER_CREDENTIALS_RELATIVE_URI` on ECS task roles, or
`AWS_CONTAINER_CREDENTIALS_FULL_URI` plus a token file on EKS Pod Identity), then the **EC2
instance profile** via IMDSv2. Set `AWS_EC2_METADATA_DISABLED=true` off EC2 to skip the last probe,
which otherwise costs a connection timeout on every refresh. Temporary credentials are refreshed
5 minutes before expiry.

The container endpoint is the only step whose address comes from the environment, so it is
constrained harder than the AWS SDKs constrain it: the host must be loopback, `169.254.170.2` (ECS)
or `169.254.170.23` / `fd00:ec2::23` (EKS Pod Identity); a hostname is refused unless *every* address
it resolves to is in that set; the destination is re-checked at connect time and dialled by literal,
so a DNS answer that changes in between cannot redirect the fetch; redirects are refused outright;
and userinfo in the URL is rejected. **This is stricter than the AWS SDKs, which apply their host
allow-list only to `http://` URLs and let `https://` reach any host.** An outbound credential fetch
aimed at an arbitrary host is an egress channel, and neither ECS nor EKS needs one - both agents
serve on the documented link-local addresses. If you are using a third-party local credential broker
on some other address, this exporter will refuse it and say so.

The shared config file (`~/.aws/credentials`, `AWS_PROFILE`, SSO login) is **not** supported. It is a
developer-laptop convenience; static environment credentials cover the same ground in one variable,
and container deployments use a role. This is a deliberate omission, not a gap - see
[#238](https://github.com/rknightion/tailscale2otel/issues/238) for the reasoning and the binary-size
measurement behind it.

**At-least-once durability boundary.** With the file checkpoint store, successful object identities,
bounded per-prefix listing progress, and failed-object gaps survive restart. A failed GET or stream
read is retried independently with exponential backoff capped at one hour, even after later objects
advance the timestamp cursor. Invalid gzip/zstd framing is deterministic for an immutable object and
is quarantined immediately. The three gap gauges report unresolved count, oldest age, and health
without object-key attributes; logs identify an object only by a 12-character SHA-256 digest.

Malformed JSON and semantically invalid flow rows are record-level failures: good rows in the same
NDJSON object are accepted and the object can complete. GET, decompressor, and scanner failures are
object-level gaps. A scanner failure emits no rows from that object; see
[Object-store durability](streaming-webhooks.md#object-store-durability-and-failed-gaps) for the processing boundary. OTLP/backend
acknowledgement is outside this boundary. An in-memory checkpoint can replay successful objects and
loses pending gaps on restart.

**Quarantine and acknowledgement.** A quarantined gap is not retried automatically and keeps
`tailscale2otel.objectstore.gap.healthy` at `0`. To acknowledge it, stop the process and remove only
its `objectstore/v1/<tailnet>/<provider>/<signal>/<feed>/gap/...` row from the owner-only checkpoint
JSON; the paired `.../seen/...` row keeps the immutable object from being fetched again. The tailnet
component is base64url-encoded and the feed is a one-way digest of endpoint, bucket, and prefix, so
raw provider identifiers do not enter checkpoint paths. To replace the object at the same key and
retry it, remove both the gap row and its paired seen row before restarting. On first startup after
upgrade, the previous `objectstore.flowlogs.*` rows are migrated atomically into this scoped layout;
existing scoped rows win if both layouts are present.


### `collectors.auditlogs`

Configuration/audit events → event logs + a counter.

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.auditlogs.enabled` | `true` | Whether audit logs are collected. |
| `collectors.auditlogs.source` | `poll` | `poll` \| `stream` \| `objectstore` \| `both`. See [`source`](#source-and-the-windowing-fields-flowlogs-auditlogs-only) and [`objectstore`](#collectorsauditlogsobjectstore-the-configuration-log-export) below. |
| `collectors.auditlogs.interval` | `60s` | Poll cadence (poll only). |
| `collectors.auditlogs.lag` | `60s` | Tail-safety margin (poll only). |
| `collectors.auditlogs.initial_lookback` | `5m` | Cold-start reach-back (poll only). |
| `collectors.auditlogs.max_window` | `6h` | Catch-up cap for one tick (poll only). |
| `collectors.auditlogs.dedup_capacity` | `4096` | Audit identities retained for poll-window and audit/webhook cross-source dedup. Must be positive. |

#### `collectors.auditlogs.objectstore` - the configuration-log export

Tailscale exports configuration (audit) logs to an S3-compatible bucket exactly as it does network flow
logs, as a separate destination with its own key space. Setting `collectors.auditlogs.source:
objectstore` reads that export.

**The fields, defaults, layout rules, budgets and credential handling are identical to
[`collectors.flowlogs.objectstore`](#collectorsflowlogsobjectstore-the-s3-export-as-an-ingestion-source)**
- read that section for all of them; only the key prefix differs
(`collectors.auditlogs.objectstore.*`). With a `tailnets:` list, each entry carries its own
`objectstore.audit` block instead, with no inheritance from here.

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.auditlogs.objectstore.endpoint`, `collectors.auditlogs.objectstore.region`, `collectors.auditlogs.objectstore.bucket`, `collectors.auditlogs.objectstore.prefix`, `collectors.auditlogs.objectstore.layout`, `collectors.auditlogs.objectstore.path_style`, `collectors.auditlogs.objectstore.allow_insecure_http`, `collectors.auditlogs.objectstore.access_key_id`, `collectors.auditlogs.objectstore.access_key_id_file`, `collectors.auditlogs.objectstore.secret_access_key`, `collectors.auditlogs.objectstore.secret_access_key_file`, `collectors.auditlogs.objectstore.session_token`, `collectors.auditlogs.objectstore.session_token_file`, `collectors.auditlogs.objectstore.interval`, `collectors.auditlogs.objectstore.lookback`, `collectors.auditlogs.objectstore.initial_lookback`, `collectors.auditlogs.objectstore.max_objects`, `collectors.auditlogs.objectstore.max_seen_keys`, `collectors.auditlogs.objectstore.max_object_wire_bytes`, `collectors.auditlogs.objectstore.max_object_decompressed_bytes`, `collectors.auditlogs.objectstore.max_object_records`, `collectors.auditlogs.objectstore.max_cycle_wire_bytes`, `collectors.auditlogs.objectstore.max_cycle_decompressed_bytes`, `collectors.auditlogs.objectstore.max_cycle_records` | As for `collectors.flowlogs.objectstore` | Read the network flow export's [field table](#collectorsflowlogsobjectstore-the-s3-export-as-an-ingestion-source) for each one. |

`collectors.auditlogs.objectstore.max_seen_keys` defaults to `5000`, as does
`collectors.k8s_audit.objectstore.max_seen_keys`; both are positive bounds on the durable
seen-object identities retained per destination.

Two rules are specific to running both signals from object storage:

- **Nothing is shared between the two destinations.** The network and configuration exports are
  different objects; pointing the audit collector at the flow bucket decodes nothing and looks like an
  idle tailnet.
- **No two destinations this process reads may name the same feed** - the same endpoint, region,
  bucket, prefix and `path_style`. Both engines would fetch every object and then fail to decode the
  other signal's records, burning their budgets to produce undecodable-object errors. One bucket with a
  distinct prefix per signal is the normal arrangement, and it is what Tailscale's own console
  encourages via `s3KeyPrefix`.

The records carry their own `eventTime`, so an object-store audit event is timestamped identically to a
polled or streamed one and reaches the same processor. The export additionally carries a `logged`
publisher timestamp, which supplies the ingest freshness/lag view; the polled API carries a `type`
field the export does not. Neither field is required.

### `collectors.k8s_audit`

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.k8s_audit.enabled` | `false` | Collect Kubernetes audit events from object storage. |

The keys under `collectors.k8s_audit.objectstore.*` are the same as
`collectors.flowlogs.objectstore`, except that `layout` defaults to `recorder`.
Object storage is the only source, so there is no `source` key. tsrecorder writes one event per
object, so a busy cluster needs a higher `max_objects` than a flow or audit export. See
[Kubernetes audit collection](kubernetes-audit.md) for setup, the `prefix` rule and long terminal
sessions.

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.k8s_audit.objectstore.endpoint`, `collectors.k8s_audit.objectstore.region`, `collectors.k8s_audit.objectstore.bucket`, `collectors.k8s_audit.objectstore.prefix`, `collectors.k8s_audit.objectstore.layout`, `collectors.k8s_audit.objectstore.path_style`, `collectors.k8s_audit.objectstore.allow_insecure_http`, `collectors.k8s_audit.objectstore.access_key_id`, `collectors.k8s_audit.objectstore.access_key_id_file`, `collectors.k8s_audit.objectstore.secret_access_key`, `collectors.k8s_audit.objectstore.secret_access_key_file`, `collectors.k8s_audit.objectstore.session_token`, `collectors.k8s_audit.objectstore.session_token_file`, `collectors.k8s_audit.objectstore.interval`, `collectors.k8s_audit.objectstore.lookback`, `collectors.k8s_audit.objectstore.initial_lookback`, `collectors.k8s_audit.objectstore.max_objects`, `collectors.k8s_audit.objectstore.max_seen_keys`, `collectors.k8s_audit.objectstore.max_object_wire_bytes`, `collectors.k8s_audit.objectstore.max_object_decompressed_bytes`, `collectors.k8s_audit.objectstore.max_object_records`, `collectors.k8s_audit.objectstore.max_cycle_wire_bytes`, `collectors.k8s_audit.objectstore.max_cycle_decompressed_bytes`, `collectors.k8s_audit.objectstore.max_cycle_records` | As for `collectors.flowlogs.objectstore`, except `layout` (`recorder`) | Read the network flow export's [field table](#collectorsflowlogsobjectstore-the-s3-export-as-an-ingestion-source) for each one. |

### Snapshot collectors

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.users.enabled` / `collectors.users.interval` | `true` / `300s` | User/role/status counts and per-user device & connection gauges. |
| `collectors.keys.enabled` / `collectors.keys.interval` | `true` / `300s` | Key inventory gauges (auth keys, OAuth clients, and API tokens via the unified key model), counts bucketed by `type`/`auth_kind`/`revoked`/`invalid`, and an "expiring soon" WARN log. Per-key `key.expiry`/`key.scopes`/`key.preauthorized` gauges are gated by `cardinality.per_entity.key`. |
| `collectors.keys.expiry_warn` | `168h` | Emit the "expiring soon" WARN log when a key expires within this window (default 7 days). |
| `collectors.keys.expiry_log_mode` | `daily` | Expiry WARN cadence: `daily` logs a change plus at most one reminder per 24h; `always` preserves every-scrape behavior; `off` suppresses only the log. Metrics still emit. |
| `collectors.settings.enabled` / `collectors.settings.interval` | `true` / `600s` | Tailnet feature-toggle gauges. |
| `collectors.settings.snapshot_enabled` | `false` | Emit the complete settings response to logs on change plus a heartbeat. |
| `collectors.pam.enabled` / `collectors.pam.interval` | `false` / `600s` | Opt-in Border0-only PAM connector, service, policy, identity, organization and subscription telemetry. It does not duplicate Tailscale Service ports or audit-change metrics. |
| `collectors.pam.sessions_interval` | `60s` | Poll cadence for the independent newest-first session poller. It stops at the durable seen-session boundary rather than paging the whole history. |
| `collectors.pam.session_log_enabled` | `false` | Emit one log record per newly observed session, with replay and restart deduplication. The result is authorization outcome, not connection health; grant-layer denials produce no record. Existing `pii_filter` semantics apply: false removes the category, true retains it. Email, display name, SSH user, device name and command use emails, user_display_names, user_ids, hostnames and command_text respectively; client IP uses tailscale_ips for tailnet addresses and external_ips otherwise, with its port emitted only alongside the IP. Raw auth_info and event metadata are never emitted. |
| `collectors.pam.snapshot_enabled` | `false` | Emit safe PAM inventory and configuration-shape snapshots on change plus a heartbeat. Authentication objects, credentials and identity details are removed before serialization. |
| `collectors.pam.snapshot_heartbeat` | `24h` | Refresh an unchanged PAM snapshot at this cadence. Must be positive. |
| `collectors.pam.snapshot_body_bytes` | `32768` | Maximum bytes in one PAM snapshot log body chunk. Must be positive. |
| `collectors.acl.enabled` / `collectors.acl.interval` | `true` / `600s` | ACL size + a "policy changed" signal (detected by ETag), plus policy risk-scoring gauges (wildcard / unrestricted / auto-approver / SSH-wildcard / posture-gated rules). |
| `collectors.acl.snapshot_enabled` | `false` | **Explicit PII consent:** ship the raw policy and its diffs, including every user email and group member, to the logs backend. This opt-in overrides `pii_filter` for those raw bodies, so logs retention holds tailnet identity data. |
| `collectors.acl.snapshot_heartbeat` | `24h` | Refresh an unchanged raw policy snapshot at this cadence. Must be positive. |
| `collectors.acl.validate` | `true` | Validate the tailnet's active policy each tick via `POST /tailnet/{tailnet}/acl/validate`. The exporter sends the fetched policy document for validation and rejects an empty document locally. This read-only operation requires `policy_file:read` and leaves the active policy unchanged. It is the only non-GET call in ordinary Tailscale collection, so set `false` if you require a strictly GET-only client. Permission denial reports as unavailable, never as a passing validation. |
| `collectors.dns.enabled` / `collectors.dns.interval` | `true` / `600s` | Nameserver / search-path / split-zone counts, the MagicDNS and override-local flags, the count of exit-node-eligible resolvers, and a per-resolver info gauge (`tailscale.dns.resolver`) labeled by address, kind, domain, and exit-node eligibility. |
| `collectors.dns.snapshot_enabled` | `false` | Emit the complete DNS response to logs on change plus a heartbeat. |
| `collectors.contacts.enabled` / `collectors.contacts.interval` | `true` / `600s` | Tailnet security-contact gauges. |
| `collectors.webhooks.enabled` / `collectors.webhooks.interval` | `true` / `600s` | Configured webhook gauges and per-webhook status. |
| `collectors.webhooks.snapshot_enabled` | `false` | Emit the complete webhook inventory response to logs on change plus a heartbeat. |
| `collectors.webhooks.desired_events` | `[]` | Optional list of webhook event categories this tailnet is expected to subscribe to (e.g. `["nodeCreated","userSuspended"]`). When set, the collector reports which desired categories no endpoint covers, so a silently-unsubscribed alerting path becomes visible. Empty means coverage is still exported per category but nothing is flagged as missing. Values outside the documented event vocabulary fold to `other`. |
| `collectors.posture_integrations.enabled` / `collectors.posture_integrations.interval` | `true` / `600s` | MDM/EDR posture-integration gauges. |
| `collectors.posture_integrations.snapshot_enabled` | `false` | Emit the complete posture-integration response to logs on change plus a heartbeat. |
| `collectors.log_stream.enabled` / `collectors.log_stream.interval` | `true` / `600s` | Log-streaming configuration gauges. |
| `collectors.log_stream.configuration_interval` / `collectors.log_stream.network_interval` | `0s` / `0s` | Independent probe cadences. `0` inherits the shared `interval`. |
| `collectors.oauth_apps.enabled` / `collectors.oauth_apps.interval` | `true` / `300s` | Polls OAuth-application inventory. Per-app telemetry requires `cardinality.per_entity.oauth_app`. The collector idles silently on tailnets without this alpha API. |

### `collectors.services`

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.services.enabled` | `true` | Emit Tailscale VIP-Services gauges and counts. |
| `collectors.services.interval` | `600s` | Poll cadence. |
| `collectors.services.collect_hosts` | `false` | Also fetch per-service backing-host detail - one extra API call per service (N+1). Off by default. |
| `collectors.services.subrequest_concurrency` | `1` | Maximum concurrent backing-host subrequests. `1` preserves sequential behaviour. |
| `collectors.services.collect_tag_rollup` | `true` | Emit the `tailscale.services.by_tag` distribution gauge (one series per ACL tag). `false` disables this rollup while service count and other enabled signals continue. |
| `collectors.services.tag_rollup_limit` | `50` | Cap on distinct tag series for `tailscale.services.by_tag`: the busiest N tags by service count keep their own series; the rest fold into a single `tailscale.tag="__other__"` series. `0` or negative = unlimited. |

With `cardinality.per_entity.service` enabled, the collector compares service names by
[stable service ID](https://api.tailscale.com/api/v2?outputOpenapiSchema=true) within each tailnet.
The first successful list after restart sets the baseline. Failed reads preserve it.
A service without an ID still contributes metrics. It can retain a known name but cannot
confirm a rename. Reusing a name with a different ID starts a new history.

In Grafana **Audit Trail**, select one tailnet and **service renamed** under **Log event**.
Enter either name in **Log filter**, then use the ID from that row to find other renames.
The ID stays in logs. Existing metric series use the current name.
Set `pii_filter.service_addrs: false` to hide the ID and both names.

### `collectors.peer_status`

The [local peer status collector](peer-protocols.md) reads one Linux daemon
once a minute, even when the exporter monitors several tailnets. The exporter
identity needs permission to connect to the socket. Restart after changing either setting.

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.peer_status.enabled` | `false` | Count visible peers by last observed protocol. |
| `collectors.peer_status.socket` | `/var/run/tailscale/tailscaled.sock` | Absolute path to the local daemon socket inside the exporter environment. |

### `collectors.node_metrics`

Optional scraper that pulls `tailscaled` per-node Prometheus `/metrics` and forwards them centrally
over OTLP (counters as deltas, gauges as gauges, plus a per-target `tailscale.node.up`). **Off by
default**, and inert unless it has at least one static target or discovery enabled. Node identity is
carried as the `tailscale.node` label (Prometheus: `tailscale_node`), not an OTEL Resource and
deliberately not `instance` - Grafana Cloud's OTLP→Prometheus translation promotes the resource
attribute `service.instance.id` to the `instance` label, and that would clobber a per-series
`instance` attribute and collapse `tailscale.node.up` to one series. See
**[`docs/node-metrics.md`](./node-metrics.md)** for the operator how-to.

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.node_metrics.enabled` | `false` | Master switch. Even when `true`, the scraper only runs if `targets` is non-empty **or** `discovery.enabled` is `true`. |
| `collectors.node_metrics.targets` | `[]` | Static list of endpoints to scrape. See [`targets[]`](#collectorsnode_metricstargets). **File-only**. |
| `collectors.node_metrics.native_histograms` | `false` | Forward supported classic histogram families as OTLP histograms. See [Node histogram forwarding](node-histograms.md). |
| `collectors.node_metrics.interval` | `60s` | Scrape cadence. |
| `collectors.node_metrics.timeout` | `10s` | Per-target scrape timeout. |
| `collectors.node_metrics.max_response_bytes` | `4194304` (4 MiB) | Per-target response-size cap. Must be `> 0` when enabled. |
| `collectors.node_metrics.max_samples` | `50000` | Per-target sample cap per scrape. Must be `> 0` when enabled. |
| `collectors.node_metrics.max_distinct_metrics` | `2000` | Cap on **distinct forwarded metric names** over the process lifetime. A scrape target chooses its own metric names and every unseen name creates an OTEL instrument that is never released, so `max_samples` (a per-scrape cap) does not bound them. `0` selects a default of `2000`; a negative value disables the budget. Names beyond the budget are dropped and counted rather than silently ignored. |
| `collectors.node_metrics.metric_allow` | `[]` | Anchored regexes on the forwarded metric **name**; if non-empty, a name must match one to be forwarded. Must compile. |
| `collectors.node_metrics.metric_deny` | `[]` | Anchored regexes; a name matching any is dropped (applied after `metric_allow`). Must compile. |
| `collectors.node_metrics.drop_labels` | `[]` | Label keys stripped from the forwarded series' **emitted** attributes. `tailscale.node` (the node-identity label) is never dropped. Dropping affects only the output labels: counter delta baselines are keyed off the full pre-drop source series (see below), so dropping a label that distinguishes two source counters merges them on output while each keeps its own correct delta. |

These filters apply **only** to forwarded samples - never to `tailscale.node.up` or the `discovery.*`
gauges.

> **Source-series identity vs. emitted labels.** Cumulative counters are forwarded as deltas, and each
> delta baseline is keyed off the *complete* scraped source series - its metric name, every raw label
> (before `drop_labels` and before any curated folding), and the target's stable identity (normalized
> URL + node-identity label). So two source series that collapse onto one emitted series - because
> `drop_labels` removed a distinguishing label, or a curated mapping folds one - keep separate baselines
> (and separate first-observation suppression and reset detection), and their individually-correct
> deltas sum on the merged output. Distinct targets never share a baseline even when they scrape
> identical series.
>
> **Duplicate targets are rejected.** Two static `targets[]` that resolve to the same effective identity
> (same normalized URL **and** same `instance`/node label) are a startup config error - such a pair
> would scrape one endpoint twice under one identity and corrupt each other's baselines. Targets that
> differ only by URL, or only by `instance`, are fine (e.g. a verify-on and a skip-verify scrape of the
> same URL, labeled distinctly). Discovered targets remain deduped against the static set by URL (static
> wins), and any residual same-identity duplicate at runtime is collapsed deterministically.

#### `collectors.node_metrics.targets[]`

A static list of endpoints to scrape (keys below are relative to each list entry). Native
`tailscaled` endpoints are plain HTTP and need no auth/TLS; the optional fields cover proxied/HTTPS
targets.

| Entry field | Default | Description |
|-------------|---------|-------------|
| `url` | - (required) | Scrape URL, e.g. `http://100.64.0.10:5252/metrics`. Required for each target when the scraper is enabled. |
| `instance` | URL `host:port` | Overrides the `tailscale.node` identity label for this target. |
| `labels` | `{}` | Extra static labels merged onto every series from this target. |
| `bearer_token` | `""` | Static bearer token sent as `Authorization: Bearer …`. |
| `bearer_token_file` | `""` | Path read fresh each scrape; takes precedence over `bearer_token`. |
| `headers` | `{}` | Extra request headers (e.g. `X-Scope-OrgID`). |
| `tls.ca_file` / `tls.cert_file` / `tls.key_file` / `tls.server_name` | `""` | TLS trust/identity for HTTPS targets. |
| `tls.insecure_skip_verify` | `false` | Skip server-cert verification (footgun guard defaults off). |

#### `collectors.node_metrics.discovery`

Discover scrape targets dynamically from the Tailscale devices API (under
`collectors.node_metrics.discovery`). Discovered targets are unioned (deduped by URL, static wins) with the static
`targets`, on this block's **own** interval.

| Key | Default | Description |
|-----|---------|-------------|
| `collectors.node_metrics.discovery.enabled` | `false` | Turn on dynamic discovery. |
| `collectors.node_metrics.discovery.interval` | `5m` | How often the devices API is polled for targets (independent of the scrape `interval`). Must be `> 0`. |
| `collectors.node_metrics.discovery.max_targets` | `1000` | Cap on emitted discovered targets per refresh, not devices; static targets are not counted. Must be `> 0`. |
| `collectors.node_metrics.discovery.scheme` | `http` | `http` \| `https`. The metrics-endpoint scheme applied to each device. |
| `collectors.node_metrics.discovery.port` | `5252` | Metrics port (1-65535). |
| `collectors.node_metrics.discovery.port_overrides` | `{}` | Optional **file-only** YAML map from a tag string to a non-empty list of ports (the full key is `collectors.node_metrics.discovery.port_overrides`; there is no `TS2OTEL_*` encoding). A matching override tag replaces `discovery.port`; multiple matching tags contribute a deduplicated, sorted union. A device with no matching tag uses `discovery.port`. Ports must be 1-65535, and an empty list is invalid. `max_targets` counts emitted targets. |
| `collectors.node_metrics.discovery.path` | `/metrics` | Metrics path. |
| `collectors.node_metrics.discovery.online_only` | `true` | Only devices currently connected to the control plane. |
| `collectors.node_metrics.discovery.exclude_external` | `true` | Skip shared/external devices. |
| `collectors.node_metrics.discovery.include_tags` | `[]` | If non-empty, only devices with one of these tags (e.g. `["tag:server"]`). |
| `collectors.node_metrics.discovery.exclude_tags` | `[]` | Devices with any of these tags are skipped (wins over `include_tags`). |
| `collectors.node_metrics.discovery.address_order` | `ipv4` | Preferred address family, `ipv4` \| `ipv6` (falls back to the other). |
| `collectors.node_metrics.discovery.instance_source` | `name` | Identity-label source: `name` (MagicDNS short name - unique per tailnet **and** human-friendly; the default), `address` (Tailscale host:port - always unique), or `hostname` (OS hostname - every label is suffixed with `@<address>` to keep devices distinct, with the port before the suffix for multiple ports). The hostname form is removed when `pii_filter.tailscale_ips` is `false`; use `name` for a unique label without an address. |
| `collectors.node_metrics.discovery.include_host_labels` | `true` | Attach `host.name`/`host.id` for joins with `tailscale.device.*`. |
| `collectors.node_metrics.discovery.include_tags_label` | `true` | Attach `tailscale.tags`. |

---

## `scheduler` - initial tick spread

| Key | Default | Description |
|-----|---------|-------------|
| `scheduler.initial_stagger_window` | `3s` | Window across which initial collector ticks are spread. The default preserves the existing single-runtime behaviour. |

## `coordination` - Kubernetes active-passive operation

Coordination is opt-in and Kubernetes-only. With `mode: kubernetes`, every replica competes for one
`coordination.k8s.io` Lease. Only the holder starts collectors, receivers, replay workers, and the
heartbeat; standby replicas keep the admin and Prometheus listeners live and become Ready once the
coordinator starts campaigning. The leader keeps the normal collector and component readiness gates.
In coordinated mode, per-listener Services select `tailscale2otel.m7kni.io/role: leader`; the
coordinator sets that label on its own pod after acquiring the Lease and clears it before campaigning
and when stepping down. A handover can briefly leave a Service without an endpoint while the next
leader labels itself. Headless discovery and monitoring selectors still include every replica.

The chart grants `get` and `patch` on pods in the release namespace through a separate Role and
RoleBinding. The grant is namespace-wide because replica pod names are not fixed in the chart's
RBAC rules; the application targets only its own pod. It reads the pod namespace from the mounted
service account and uses the coordination identity as the pod name. Missing `pods` `patch`
permission fails startup with an actionable error. Standby readiness lets StatefulSet RollingUpdate
and `helm --wait` complete; coordinated Services require the application version carrying TSO-0144
or later so the selected label is actually set.

If the API server cannot
renew within `renew_deadline`, the leader stops active work and exits successfully so the kubelet can
restart it. Outside Kubernetes, leave the default `none`: the exporter remains singleton-only.

| Key | Default | Description |
|-----|---------|-------------|
| `coordination.mode` | `none` | `none` \| `kubernetes`. Enables whole-process Lease election only for the Kubernetes mode. |
| `coordination.lease_name` | `tailscale2otel` | DNS-1123 name of the shared Lease. All replicas in one coordinated deployment use the same value. |
| `coordination.namespace` | `default` | DNS-1123 namespace containing the Lease and, when selected, the checkpoint ConfigMap. |
| `coordination.lease_duration` | `15s` | Lease expiry. Must be greater than `renew_deadline`. |
| `coordination.renew_deadline` | `10s` | Maximum renewal outage before the leader steps down. Must be greater than `1.2 * retry_period`. |
| `coordination.retry_period` | `2s` | Standby acquisition and leader renewal retry interval. Must be greater than zero. |

`source: both` remains valid because configuration alone cannot prove a deployment has multiple
replicas. The exporter emits a loud startup warning when it is combined with Kubernetes coordination:
cross-source de-duplication is process-local, so coordinated multi-replica deployments should select
one ingestion source per log type.

## `checkpoint` - poll cursors and semantic evidence {#checkpoint-poll-high-water-marks}

Checkpoints record how far each **polled** log collector (`flowlogs`/`auditlogs` with
`source: poll` or `both`) has read, so a restart resumes without gaps or large overlaps. Object-store identities and bounded dedup state can also use checkpoints; streaming does not
make every checkpoint namespace unused. The same atomic file also carries
**semantic evidence** that must survive independently of polling: the first observation of the
current ACL revision and the newest authoritative ACL-change audit timestamp.

| Key | Default | Description |
|-----|---------|-------------|
| `checkpoint.store` | `file` | `file` \| `memory` \| `kubernetes`. See below. |
| `checkpoint.evidence_store` | `file` | `file` \| `memory`, independently of poll cursors. `memory` resets ACL revision provenance on restart and emits an actionable warning. |
| `checkpoint.file_path` | `/var/lib/tailscale2otel/checkpoints.json` | Where either file-backed class persists. Both classes share one atomic JSON file, so existing ACL evidence keys remain readable. The parent directory is created automatically. If the default path cannot be written, as in a native run, the platform state directory is used instead and logged. An explicit path is never moved: if it cannot be made writable, the affected class logs a WARN and falls back to `memory`. |
| `checkpoint.write_debounce` | `0s` | Coalesce nearby checkpoint writes. `0` preserves synchronous `Set` durability; shutdown always flushes once this is enabled. |

- **`file`** (default) - the high-water mark is persisted to `file_path` with an atomic write on each
  tick and reloaded at startup, so polling **resumes from the exact high-water mark** across restarts
  (minor boundary overlap is de-duplicated). For the checkpoint to actually survive a restart, mount a
  writable, **persistent** path at the file's directory (a volume in Kubernetes/Docker). If the path is
  not writable (e.g. a read-only root filesystem with no volume, or a local run without access to
  `/var/lib`), the exporter logs a WARN and transparently falls back to `memory` rather than erroring.
- **`memory`** - the high-water mark lives in RAM only and is lost on restart. After a restart the
  poller cold-starts from `initial_lookback`, so any **downtime longer than `initial_lookback` leaves
  a gap**. Needs no volume; fine for streamed or stateless deployments where the checkpoint is unused
  or disposable. This setting controls poll cursors only.
- **`kubernetes`**: cursor and dedup state is compressed into per-collector ConfigMap shards,
  named from the Lease and a shard hash. Writes are coalesced and flushed on orderly shutdown.
  Updates use resource-version conflict checks; each compressed shard must fit the ConfigMap
  limit. Startup rejects configured capacities that cannot fit. This mode requires
  `coordination.mode: kubernetes` and uses `coordination.namespace`. The legacy
  `<lease>-checkpoints` object is retained for migration and rollback reconciliation. See
  [High availability](high-availability.md) for local-state limits and rollout requirements.


`checkpoint.evidence_store` is deliberately separate. A streamed deployment with no poll cursors
can set `checkpoint.store: memory` while leaving `checkpoint.evidence_store: file`; the existing
`checkpoint.file_path` then opens only for semantic evidence. If both selectors are `file`, the
process uses one shared store instance rather than two snapshots of the same file. If evidence
degrades to memory because the path is unavailable, the admin status page and `/api/status.json`
report the effective evidence store/path/reason separately from the poll-cursor outcome.

> **Startup sweep of orphaned staging files.** Each save is staged through a uniquely named temporary
> file in the checkpoint directory and then renamed into place, so a crash can never leave a partially
> written checkpoint. A `SIGKILL` or power loss between those two steps does leave the staging file
> behind, and because the names are unique they would otherwise accumulate one per hard kill. On
> startup the exporter removes staging files matching `.<checkpoint-file>.<random>.tmp` that have gone
> untouched for over an hour.
>
> The one-hour guard is what makes this safe: a staging file exists for milliseconds in normal
> operation, so a second instance's in-flight save can never be old enough to be swept. The checkpoint
> file itself, symlinks, directories, and every other file in the directory are never touched, and a
> sweep failure is logged and ignored rather than blocking startup. The threshold is fixed and not
> configurable.

---

## `ingress_wal` - durable local receiver acceptance

The process-global ingress WAL is an opt-in durability boundary for accepted streaming and webhook
request bodies. It is disabled by default, so the default remains stateless. When enabled, a
successful receiver ACK means the accepted payload was fsynced into the local WAL: the raw
authenticated webhook body or the fully validated decompressed streaming body. It means **durable
local acceptance only**: it does not mean OTLP export completed or the backend acknowledged the data.
Accepted bodies are stored unfiltered on disk; `pii_filter` does not filter the stored bodies.
Restrict access to the WAL directory and encrypt its storage. Removing entries is not secure erasure,
and underlying storage or backups may retain their bytes. Expiry is checked at replay drain, not
continuously. The default `ingress_wal.acknowledge_data_at_rest: false` leaves the advisory enabled;
setting it to `true` only suppresses the advisory and does not change storage or retention.

With tracing enabled, the WAL stores the local receiver trace ID, span ID and sampled bit
in a 25-byte prefix. It stores no trace headers, trace state or baggage. The
`ingress.replay` span starts a new trace and links to that receiver span, even after
a restart. Replayed logs carry the replay span IDs. The first durable receipt wins
when a sender retries a pending body. Trace delivery is independent of the WAL
acknowledgement. Existing version 1 entries replay without links. Drain version 2
entries before downgrading to an exporter that only reads version 1.

Replay is at-least-once. A crash after applying an envelope and before the local completion commit
can replay the whole body on restart, so exported data and the metrics and log records derived from
it can be emitted twice. The in-memory apply progress and cross-source deduplication sets are rebuilt
empty at startup and do not suppress this; the WAL deliberately does not persist an applied marker.
There is no capacity eviction: an exhausted byte or entry limit refuses new receiver
requests, and a file/directory fsync failure or corrupt state fails closed rather than acknowledging
data whose durability is uncertain.

The WAL is a short-horizon buffer for work ahead of delivery, not a historical store. Before each
drain (on startup and on every promotion), entries accepted more than `ingress_wal.max_replay_age`
ago (default **6h**) are retired without replay, oldest first, through the same durable completion
path as a delivered entry, so they never replay again. The usual case is a former leader whose pod
sat as a standby for days: a standby never replays and the new leader cannot read its volume, so its
backlog would otherwise replay on the next promotion as records backends reject as too old (Grafana
Cloud Loki refuses anything older than seven days), tripping the permanent-rejection loss advisory.
This is deliberate, counted data loss: `tailscale2otel.ingress_wal.expired.entries` counts one per
retired entry, labelled `source` and `signal` on the entry's tailnet provider, and one WARN line
reports the entries and bytes retired. An entry whose route is no longer configured is left alone
and keeps its fail-closed replay behavior. `0` disables expiry.

On startup - and, in `coordination.mode: kubernetes`, on every promotion to leader - the accepted
backlog is drained before the streaming and webhook listeners bind, so buffered ingress is replayed
ahead of new ingress. That drain runs alongside the rest of the service rather than in front of it:
collectors, self-observability and the admin and Prometheus listeners all start immediately, so
`tailscale2otel.ingress_wal.pending.entries` and the rest of the WAL gauges are exported *while* a
backlog drains rather than only after it. Only the receivers wait, and only for 30 seconds; past that
they bind anyway and the backlog keeps draining behind them. The drain is logged at INFO when it
begins (with the pending entries and bytes) and when it completes (with its duration), and at WARN
when it outlasts the receiver budget.

While the receivers are still held, `/readyz` answers 503 with
`ingress_wal: draining startup backlog (N entries, N bytes)` - the listeners genuinely are not open
yet. A replay in progress is not a component failure and does not mark `ingress_wal` failed on the
status page.

### Metric cadence and the WAL completion boundary

Metric collection follows `otlp.metric_interval` and nothing else. Each telemetry provider collects
once per interval, starting one interval after it starts: `60s` gives one sample per minute for every
continuously present series and `15s` gives four. Receiver arrivals, WAL replay, log export, export
retries and backend recovery never start an extra collection or reset that schedule, and this holds
for every metric sharing the provider, not just the ones ingress produced.

A replayed entry is applied without waiting for delivery. Its metric effects are held until the next
scheduled collection, which takes them all at once, and the entry is only committed (removed from the
WAL) when both of these hold:

- the first scheduled collection that contains all of its metric effects has been delivered in full (or deliberately dropped by the permanent-rejection policy below) -
  when `otlp.metric_export_batch_size` splits a collection into several requests, every request has
  to be acknowledged, unless the collection is deliberately dropped; and
- every log batch it produced has been delivered or deliberately dropped by that policy.

The two can finish in either order, and log delivery never forces a metric collection. A signal that
is explicitly disabled (`otlp.metrics.enabled` or `otlp.logs.enabled` set to `false`) is not an obligation; an enabled signal always is. Up to
64 entries (and at most `ingress_wal.max_bytes` of them) are prepared and applied ahead of their
acknowledgement, so a burst or a replayed backlog shares collections instead of taking one interval
per entry. Expect a body's effects to appear at the first scheduled collection after it is applied,
so roughly one interval of delivery lag in normal running.

That window also sets peak memory. Everything applied ahead of its acknowledgement is held until the
next scheduled collection: each prepared entry's decoded body and work, its recorded metric effects
and its captured log records, for up to 64 entries and up to `ingress_wal.max_bytes` of encoded input.
Decoded and recorded data is larger than the stored bytes, so a full window of large bodies can cost a
multiple of `ingress_wal.max_bytes` in memory; size the container's memory for that, not for the WAL's
disk footprint alone.

When delivery fails, the exporter retries the same retained collection, with its original timestamps
and values, using 100ms exponential backoff capped at 5s. A retry is never a new collection and there
is no catch-up sample after recovery: the next sample is the next scheduled one. Each provider keeps
at most two collections for delivery. A collection that carries WAL-covered effects stays pinned until
it is delivered or the permanent-rejection threshold is reached. In a sustained transient outage the
schedule keeps collecting, but once both places are held a newer collection with no WAL coverage is
discarded and counted; these capacity-related discards show on the status page. New WAL work for that
provider waits on disk with no effects applied, and once the unchanged `ingress_wal` limits are reached
the receivers refuse new requests. There is no capacity eviction of accepted entries.

**Permanent rejection is an explicit data-loss tradeoff.** This supersedes the previous design's
“permanent rejection is retained, never an automatic drop of required data” stance. After
`ingress_wal.max_permanent_rejections` consecutive permanent HTTP rejections (default **5**), the pinned
metrics collection or durable log batch is deliberately dropped so the next work can proceed.
Permanent means any **4xx except 401, 403, 408 and 429**; no 5xx, timeout, cancellation, transport,
unknown or partial-success failure triggers this policy. A success or any other failure class breaks
the consecutive run. Successful metric parts are not resent; a successful part resets the run, and
log batches each receive their own allowance.

Dropped members resolve that signal's WAL obligation instead of being poisoned. Once their other
signal also resolves, their WAL entries complete and are removed, so the rejected unit will not replay
on restart. The monotonic `tailscale2otel.ingress_wal.permanent.drops` counter records **one per dropped
collection or log batch**, not per entry, point or record, labelled `signal=metrics|logs` with the
provider's standard tailnet attributes. It is emitted even when optional self-observability is off;
its advisory Grafana alert is non-paging (`page=false`) on any increase. A first positive observation
without a sample five minutes earlier also alerts, so the first loss is visible even when no zero
baseline reached the backend. A monitoring gap can re-raise this advisory; an established positive
total without further loss stays quiet. This intentionally favors progress over keeping data the
backend repeatedly refuses (for example, stale timestamps). The loss
counter is in memory until export and is not a durable audit trail; a crash can lose its last update.

With `ingress_wal` enabled, delivery readiness also reports retrying when a metrics or durable-log
export attempt is older than the resolved metric reader timeout (30 seconds by default, overridden
by `OTEL_METRIC_EXPORT_TIMEOUT` in milliseconds), even if the exporter ignores cancellation and
never returns an error. A younger attempt is not retrying merely because it is still running. The
hung-attempt state clears automatically when the attempt returns; any delivery failure still follows
the normal retry rules. This adds no readiness gate when `ingress_wal` is disabled.

Application that fails after it has started - an error, a panic, or output exceeding the bound that
was reserved for it before it began - poisons that entry. It is never acknowledged or reapplied in the
same process: the WAL fails closed, the receivers refuse new requests, and the entry stays on disk for
the next process to replay.

**Lifecycle.** Startup replay can apply entries before the first collection but cannot bring that
collection forward. A restarted process starts new cumulative series (a new start time) and
acknowledges nothing on behalf of the old one; whatever was not committed replays. Process shutdown
and loss of leadership are the **only** exceptions to the schedule. On either, each provider makes at
most one extra collection, and only if a retention place is free or the ready WAL work already owns
one; otherwise it is skipped and counted, and the entries stay on disk. The final drain, inside the
existing 10-second budget, only retries and commits entries that were already applied - it applies
nothing new - and everything unfinished replays on the next start. The status page reports normal
attempts, collect failures, discarded and evicted collections, acknowledged WAL-covering collections,
retained and reserved places, and the terminal attempts and skips separately from the normal ones.

A WAL that cannot be read (corrupt, incompatible, unowned, or carrying an unknown persisted
identity) still fails closed. Its receivers never open, `/readyz` reports `ingress_wal: failed`, and
the process exits non-zero. Should that verdict only arrive after the receiver budget already let the
listeners bind, they refuse every request with `wal_unavailable` instead: an entry is never appended
to a WAL that can no longer replay it, whatever the underlying store would accept. The same applies
long after startup, if the live drain worker reaches that state with the listeners already bound.

| Key | Default | Description |
|-----|---------|-------------|
| `ingress_wal.enabled` | `false` | Enable durable local acceptance and oldest-first replay for receiver request bodies. With both receivers disabled, this is a valid drain-only configuration for clearing already persisted entries. It does not require the admin server or a persistent volume. |
| `ingress_wal.acknowledge_data_at_rest` | `false` | Acknowledge the unfiltered receiver bodies stored on disk and silence the data-at-rest advisory. |
| `ingress_wal.directory` | `/var/lib/tailscale2otel/ingress-wal` | WAL directory. When enabled, it must be an absolute, filepath-clean path and must not be the filesystem root. The existing parent must be writable; the WAL creates and secures the final directory. |
| `ingress_wal.max_bytes` | `268435456` (256 MiB) | Encoded byte ceiling. Must be `> 0` and `< 9223372036854775807`. Counts pending entries and staging/recovery state; full means new receiver requests fail closed. |
| `ingress_wal.max_entries` | `10000` | Encoded entry ceiling. Must be `> 0`; full means new receiver requests fail closed. |
| `ingress_wal.max_replay_age` | `6h` | On startup and every promotion, retire without replay any entry accepted longer ago than this, counted in `tailscale2otel.ingress_wal.expired.entries`. Must be `>= 0`; `0` disables expiry. |
| `ingress_wal.max_permanent_rejections` | `5` | Consecutive permanent HTTP rejections before a pinned metric collection or durable log batch is deliberately dropped with explicit loss accounting. Must be `>= 1` even when the WAL is disabled. This delivery threshold also applies to scheduled best-effort metric collections. |
| `ingress_wal.corruption` | `fail` | Corruption policy. `fail` is the only supported value: malformed, truncated, checksum-invalid, or incompatible state blocks startup/drain instead of being discarded. |

The WAL is process-global and provider-neutral: `provider: headscale` is valid. It does not require
an enabled receiver, so an operator can disable both receivers and drain already accepted entries.
It also has no dependency on the admin listener.

Each enabled receiver must set its own `max_body_bytes` to a positive value no larger than
`67108864` (64 MiB) while the WAL is enabled. The receiver cap bounds one accepted payload before it
becomes an encoded WAL entry. The usual `0` receiver defaults and negative unlimited values remain
valid when the WAL is disabled, and dormant WAL storage fields are not validated. The
`max_permanent_rejections` delivery-policy floor is always validated because scheduled metric
collections also use it when the WAL is disabled.

The directory is owner-only and held under an exclusive writer lock for the process lifetime. A
second writer, a symlink/non-regular object, or state with unsafe permissions is refused. Keep one
process per WAL and run it under the same filesystem user after restart. WAL entries contain
sensitive raw or decompressed receiver payloads; do not expose, share, or back them up without the
same access controls as the source data. Durable filesystem WAL construction is supported on Linux
and macOS; Windows builds retain stateless operation, but enabling the WAL is unsupported.

Persisted identities include the configured runtime/tailnet, source, and signal. Before renaming or
removing a configured identity, stop new ingress for it and run the same configuration in drain-only
mode until its entries are gone. Renaming first leaves the old identity with no valid replay route
and intentionally fails closed.

For Docker Compose, the existing named `checkpoints` volume already mounts
`/var/lib/tailscale2otel`, so it holds checkpoints and the WAL without stranding the old volume. In
the Helm chart, the default `emptyDir` survives container restarts within one pod but is lost on pod
replacement, rescheduling, or node loss. Use `persistence.enabled=true` (optionally with
`persistence.existingClaim`) for reschedule durability. The chart keeps its existing `64Mi`
checkpoint-only PVC default; for the default 256 MiB encoded WAL ceiling, request at least `512Mi`
for entries, staging files, and metadata.

---

## `streaming` - Splunk-HEC log receiver

Optional receiver for Tailscale's log streaming (a Splunk-HEC sink). When you enable it, set the
relevant log collector(s) to `source: stream` so each log type is ingested by exactly one path.
**Off by default.**

| Key | Default | Description |
|-----|---------|-------------|
| `streaming.enabled` | `false` | Run the HEC receiver. |
| `streaming.listen` | `:8088` | Listen address. |
| `streaming.path` | `/services/collector/event` | HEC event path. |
| `streaming.token` | `""` | Shared secret for the receiver. Required at startup when the enabled listener is network-reachable; credential-free loopback remains supported for local-only use. Tailscale's log-streaming sender authenticates with **HTTP Basic auth** - `Authorization: Basic base64(<user>:<token>)`, where the password is this token (any username is accepted). The `Authorization: Splunk <token>` scheme is also accepted, as a fallback for other Splunk-HEC-compatible senders, but is not what Tailscale itself sends. Set via `TS2OTEL_STREAMING__TOKEN`. |
| `streaming.token_file` | `""` | Read `streaming.token` from a file at startup instead of a literal value (Docker-secrets style). Setting both the value and the file is a config error. File content is whitespace-trimmed. |
| `streaming.public_url` | `""` | Externally reachable receiver URL. **Required when `auto_configure: true`**. Must be an absolute HTTP(S) URL with a valid host and port. HTTPS may use a public endpoint. Tailscale's private-HTTP contract accepts a shared-node hostname/FQDN or IPv6 literal but rejects every IPv4 literal; such HTTP URLs receive a startup warning because local validation cannot prove node sharing or policy. The configured path and query are preserved exactly. |
| `streaming.tls.cert_file` / `streaming.tls.key_file` | `""` | HTTPS is required by Tailscale; a `tailscale cert` works for private tailnet endpoints. |
| `streaming.decompress` | `auto` | Request-body decompression: `auto` \| `gzip` \| `zstd` \| `none`. |
| `streaming.auto_configure` | `false` | On startup, PUT this receiver as a Splunk-HEC log-streaming sink. **Requires `enabled: true`, `public_url`, and an OAuth client with the `log_streaming` scope.** It registers the sink for both log types (network and configuration) and **overwrites** any existing sink for either. |
| `streaming.max_body_bytes` | `0` | Cap on the **decompressed** request body. `0` selects a 64 MiB default; a negative value disables the cap. An over-cap POST is rejected with HTTP 413. When `ingress_wal.enabled=true` and this receiver is enabled, set an explicit value `> 0` and `<= 67108864` (64 MiB). |
| `streaming.max_concurrent_requests` | `0` | How many requests may buffer a body **at once**. `max_body_bytes` caps one body; this caps their sum, so N simultaneous in-limit POSTs cannot exceed the process memory budget. `0` selects a default of `4`; a negative value disables the limit. An over-limit POST is rejected with HTTP 503 + `Retry-After: 1`. Raise it only alongside the container/process memory limit - worst-case buffering is roughly this × `max_body_bytes`. |
| `streaming.per_route_max_concurrent_requests` | `0` | Maximum concurrent requests admitted for one multi-tailnet route. `0` selects an automatic fair share of the global budget. |
| `streaming.routes` | `[]` | File-only multi-tailnet routes: `tailnet`, exact rooted `path`, `token` or `token_file`, optional `public_url`, and per-route `auto_configure`. Every route tailnet must match one configured `tailnets[]` runtime; paths and tailnets are unique. Every route requires its own effective credential when the enabled listener is network-reachable. Non-empty routes replace legacy `path`/token/public-url/auto-configure identity. |

> **Validation:** `auto_configure: true` errors at startup unless both `streaming.enabled: true` and
> a non-empty `streaming.public_url` are set. Running the poller and this receiver for the same log
> type triggers a dual-ingestion **WARN**.
>
> Private HTTP log streaming also needs the receiver node shared to Tailscale's logging service,
> policy access for `logstream@tailscale`, and OAuth authority covering `device_invites` and
> `policy_file`. The exporter warns because it cannot prove those control-plane prerequisites.

> **Startup fails closed without a token.** An empty `streaming.token` is accepted only when
> `streaming.listen` is a **loopback** address (`127.0.0.1`, `::1`, `localhost`). On any other bind -
> including the `:8088` default and any tailnet address - configuration validation fails before the
> receiver starts. An unauthenticated receiver on a reachable port lets anyone inject arbitrary
> flow/audit records, so it is rejected rather than silently accepted. A tailnet address counts as
> reachable: every peer on the tailnet can connect to it. To run without a token, bind to loopback
> and put an authenticating proxy in front.

> **Resource limits.** Three internal, non-configurable caps bound what one request can cost, on top
> of `max_body_bytes` and `max_concurrent_requests`: at most **500,000 records** per request (a body of
> concatenated tiny objects would otherwise amplify ~50× into multi-GB of allocation - rejected with
> HTTP 413 + `rejected{reason=too_many_records}`); envelope unwrapping is bounded to **4 levels** of
> nesting (deeper wrappers are skipped and counted, the batch still succeeds); and a **30s** handler
> response deadline as defence in depth. The record and depth caps are the required controls: the
> deadline bounds the response, not the work.

> **Batch delivery is all-or-nothing.** The receiver parses and type-checks a whole POST before routing
> a single record, so a request is never acknowledged `200` after silently dropping part of its payload.
> A structurally corrupt/truncated body (`rejected{reason=malformed}`) or a record that classifies as a
> known type but fails typed decoding (`rejected{reason=decode_error}`, e.g. after an unhandled
> wire-format change) rejects the **whole** request with a `4xx` and emits nothing, so the sender
> retries rather than treating the loss as delivered. A record whose type is not recognised at all stays
> forward-compatible: it is skipped and counted (`skipped`) and the batch still succeeds. This replaces
> the earlier valid-prefix salvage - salvaging a truncated batch and ACKing it `200` was itself a
> durability hole.

---

## `aperture` - asynchronous AI request completions

| Key | Default | Meaning |
| --- | --- | --- |
| `aperture.enabled` | `false` | Accept `POST /aperture-events` on the admin listener. Requires `admin.enabled: true`. |
| `aperture.token` | `""` | Required when enabled. Set a dedicated random bearer token without whitespace via `TS2OTEL_APERTURE__TOKEN`. Keep it separate from the admin token. Restart after rotation. |
| `aperture.agent_observability` | `false` | Export eligible timed inference spans through OTLP for Grafana Agent Observability. Requires `aperture.enabled`, `tracing.enabled` and both allowlists. |
| `aperture.providers` | `[]` | Optional restriction to exact provider identifiers. Empty discovers every provider. |
| `aperture.models` | `[]` | Optional restriction to exact model identifiers. Empty discovers every model. Also applies to the model label of the native gateway metrics. Each list works alone and accepts up to 32 distinct identifiers of 1 to 128 ASCII characters. Start with a letter or digit and use letters, digits, dots, underscores, colons, slashes and hyphens. `other` is reserved for unmatched values. |
| `aperture.caller_dimension` | `false` | Add the caller's login to the usage counters as `user.name`. It can be an email address, so `pii_filter.emails: false` removes it. |
| `aperture.combination_limit` | `1000` | Cap on distinct provider, model, client and caller combinations per process, from 1 to 2500. Later combinations become `other` on every dimension. |
| `aperture.quotas_url` | `""` | Enable independent read-only polling of an authorised HTTPS endpoint with the exact path `/api/quotas`. The URL accepts an optional port and excludes credentials, query and fragment. |
| `aperture.metrics_url` | `""` | Enable independent scraping of native gateway metrics through HTTPS at the exact path `/metrics`. The URL accepts an optional port and excludes credentials, query and fragment. The exporter identity needs the [Aperture `read_metrics` grant](https://tailscale.com/docs/aperture/configuration). |

Enable the receiver with `TS2OTEL_APERTURE__ENABLED=true`. In Helm set
`config.aperture.enabled` and supply the token environment variable from a Secret.
Publish only the exact path over HTTPS to Aperture, for example through a private
reverse proxy to the loopback admin listener. Keep the admin UI private. Disable
request body and authorisation header logging at the proxy.

With `coordination.mode: kubernetes`, route the hook only to the active leader.
The admin listener also runs on standbys. An authenticated delivery received
during standby, promotion or after leadership loss returns 503. A valid delivery
also returns 503 if leadership is lost before accounting. Those deliveries do
not count towards usage or reserve a request ID, so you can retry on the leader.

In the [Aperture configuration](https://tailscale.com/docs/aperture/how-to/build-custom-webhook),
add a named entry under `hooks` with the HTTPS `url` ending in `/aperture-events`
and set `apikey` to the same token. Leave the default bearer authentication in place.
Add this member to the existing `tailscale.com/cap/aperture` capability for the
requests you want to measure, using the same hook name.

```json
{
  "send_hooks": [
    {"name": "usage", "events": ["entire_request"], "send": ["estimated_cost", "quotas"]}
  ]
}
```

A grant in tailnet policy also needs `dst` targeting the Aperture device. A hook
definition alone sends nothing. This asynchronous receiver accepts only the
`post_complete` stage with that single event and a non-empty request ID.
`quotas` is optional. For the estimate, both the [webhook guide](https://tailscale.com/docs/aperture/how-to/build-custom-webhook)
form at the top level and the [configuration reference](https://tailscale.com/docs/aperture/configuration)
form under `metadata` are supported. Every other field is optional, and a value
of the wrong type is ignored. The receiver cannot allow, block or modify a model request.

With self-observability enabled, a rejected delivery adds to `tailscale.aperture.rejected`
with one of these `reason` values. The body checks return 400.

| Reason | Failed check |
| --- | --- |
| `method`, `unauthorized`, `inactive`, `busy`, `too_large`, `read_error` | The HTTP request, before its content is read as JSON. |
| `invalid_json` | The body can be decoded as a completion. |
| `unexpected_stage` | `stage` is `post_complete`. |
| `unexpected_events` | `events` holds only `entire_request`. |
| `missing_request_id` | `request_id` is a non-empty string. |
| `conflicting_cost` | The estimate is in one position. |
| `negative_cost`, `negative_tokens` | Reported amounts are zero or more. |

Each accepted completion with an estimate adds to `tailscale.aperture.requests`. When supplied,
`dollars` adds to `tailscale.aperture.estimated_cost` in USD and usage adds to
`tailscale.aperture.tokens` by `token_type` (input, output, cached or reasoning).
Types can overlap. A completion without an `estimated_cost` object adds to
`tailscale.aperture.no_cost_reported` instead and writes a log of the same name. The
hook has no status field, so this can mean a failed upstream call or a successful call
to an unpriced model. With gateway v0.0.102, a request the provider rejected with HTTP 400 and
a stream the client cancelled both arrived without an estimate. The `tailscale.aperture.completed` log at receipt time preserves
reported zeroes and omits missing or null numbers. These are process-wide totals
across senders. Select All for tailnet and provider on **Exporter health > Aperture**.
These counters carry the provider, model and client, so new ones appear without a
configuration change. See [Aperture usage breakdowns](aperture-tracing.md#break-down-requests-by-model).

When upgrading, review queries and alerts for these counters: provider, model and client labels
now split their series. Empty provider and model lists discover values rather than disabling the
model breakdown, which can increase series counts. Set the lists and combination limit to bound
the breakdown if needed. Deliveries without an estimate are now accepted and counted separately.

Both logs also record the provider, model, client, full user agent, URL path, caller
login, node ID, session ID, request ID and cost basis when reported. The caller is
logged even when `aperture.caller_dimension` is off. Use `pii_filter` to remove it
(`emails`), the node (`node_ids`), the session (`user_ids`), the path (`endpoint_paths`) or the
full user agent (`free_text_details`). The receiver never reads prompts, replies or tool
calls, and it drops the URL's host, credentials and query string.

Enable inference spans only for traffic without existing agent instrumentation.
See [Aperture tracing](aperture-tracing.md) for the timed completion format,
[gateway metrics](aperture-metrics.md) for native monitoring and
[Aperture quotas](aperture-quotas.md) for the separate quota poll.

With `self_observability.enabled` on, open **Exporter health > Data pipeline > Ingestion**
and select All for tailnet and provider. The Aperture row shows receiver activity,
replays, rejections, handling time and time since the last unique completion.
Each unique completion adds one record with `source="aperture"` and `signal="completion"`
and its JSON body size to the cross-source byte counter. The timestamp records
local receipt. The payload supplies no reliable event time for the event-age panels.

A 204 acknowledges local processing or a duplicate, without waiting for OTLP
delivery. The receiver keeps only digests of the last 4096 distinct request IDs
in memory. Deliveries with and without an estimate are tracked separately, so a no-cost
delivery never hides a later cost for the same request. Replays after eviction, restart or delivery to another replica can
count again. Use one receiver per ID namespace. There is no disk queue or
guaranteed delivery. Authentication failures return 401, malformed notifications
400, bodies over 64 KiB 413 and more than 16 concurrent deliveries 429.

---

## `webhook` - event webhook receiver

Optional receiver for real-time Tailscale events (HMAC-verified). **Off by default.**

| Key | Default | Description |
|-----|---------|-------------|
| `webhook.enabled` | `false` | Run the webhook receiver. |
| `webhook.listen` | `:8089` | Listen address. |
| `webhook.path` | `/tailscale/webhook` | Webhook path. |
| `webhook.secret` | `""` | Shared secret for HMAC-SHA256 verification. Empty is accepted only on a loopback `webhook.listen`; an enabled network-reachable listener without a secret fails configuration validation at startup. Set via `TS2OTEL_WEBHOOK__SECRET`. |
| `webhook.secret_file` | `""` | Read `webhook.secret` from a file at startup instead of a literal value (Docker-secrets style). Setting both the value and the file is a config error. File content is whitespace-trimmed. |
| `webhook.tls.cert_file` / `webhook.tls.key_file` | `""` | Serve the webhook listener over native HTTPS when both readable files are set. Tailscale webhook endpoints require HTTPS. Leave both empty for an HTTPS reverse proxy; setting only one is a startup error. Certificate issuance/ACME is out of scope. |
| `webhook.tolerance` | `5m` | Allowed clock skew in **both** directions: a signed timestamp older than `now - tolerance` **or** newer than `now + tolerance` is rejected (the boundary itself is allowed). The two-sided check matters because a correctly signed but future-dated request would otherwise stay replayable until its future timestamp plus this window - turning a short skew allowance into a much longer one. `0` disables the timestamp check. |
| `webhook.max_body_bytes` | `0` | Cap on the **raw** request body read before signature verification. `0` selects a 1 MiB default; a negative value disables the cap. An over-cap POST is rejected with HTTP 413 and counted into `tailscale.webhook.rejected{reason="too_large"}`. Distinct from `streaming.max_body_bytes`, which caps a *decompressed* body. When `ingress_wal.enabled=true` and this receiver is enabled, set an explicit value `> 0` and `<= 67108864` (64 MiB). |
| `webhook.max_concurrent_requests` | `0` | How many requests may buffer a body **at once**, before the HMAC is verified. The signature covers the whole body, so buffering necessarily precedes authentication; `max_body_bytes` caps one body and this caps their sum, so unauthenticated senders cannot multiply it. `0` selects a default of `4`; a negative value disables the limit. An over-limit POST is rejected with HTTP 503 + `Retry-After: 1` and counted into `tailscale.webhook.rejected{reason="overloaded"}`. Worst-case buffering is roughly this × `max_body_bytes`. |
| `webhook.per_route_max_concurrent_requests` | `0` | Maximum concurrent requests admitted for one multi-tailnet route. `0` selects an automatic fair share of the global budget. |
| `webhook.dedup_audit_events` | `false` | Best-effort: drop a webhook event already counted via the audit logs (shares a cross-source de-dup set with the audit processor). |
| `webhook.routes` | `[]` | File-only multi-tailnet routes: `tailnet`, `secret` or `secret_file`. Every route tailnet must match one configured `tailnets[]` runtime and is unique, and every route requires its own effective secret when the enabled listener is network-reachable. A delivery is routed only when every event carries the same non-empty matching tailnet, before that route's HMAC is verified; non-empty routes replace legacy `path`/secret identity. |

---

## `self_observability` - the exporter's own telemetry

| Key | Default | Description |
|-----|---------|-------------|
| `self_observability.enabled` | `true` | Emit the exporter's own health metrics (`tailscale2otel.*`: scrape duration/success/errors, API requests/retries, cardinality, …). |
| `self_observability.instance_id` | `""` | Sets the `service.instance.id` resource attribute so multiple exporter instances are distinguishable. Empty falls back to the host name. In Kubernetes set via env: `TS2OTEL_SELF_OBSERVABILITY__INSTANCE_ID=$POD_NAME`. |

---

## `pii_filter` - PII / identifier redaction

Runtime opt-out toggles for each identifier category. All 14 categories default to **`true`**
(identifiers are emitted as-is). Set a category to `false` to drop those identifiers from metrics,
logs **and traces** at collection time. Gauges whose only meaningful identity is a redacted category
are suppressed entirely. Categories are independent - you can redact external IPs while keeping
Tailscale IPs, for example.

> **Traces are covered by the same policy** (since #212). Span attributes whose key maps to a
> disabled category are dropped before export. For how values are scrubbed from spans, events and
> links, see [Security](security.md#span-status-descriptions-follow-the-free-text-policy).
> `endpoint_paths: false` removes `url.full` and `tailscale.endpoint` from API spans, and
> `hostnames: false` removes `host.name`.
> When no category is disabled the filter is not installed at all, so the default configuration pays
> nothing and exported spans are byte-identical.
>
> **This filter does not apply to the built-in flow view.** It governs what this process
> **exports**; `/flows` reads its own store - in memory by default, or the opt-in persistent
> backend when `flows.store.directory` is set (see [`flows`](#flows-built-in-flow-view) below) - which is
> never sent anywhere except to the admin-authenticated surface itself. So `emails: false` still
> leaves the users breakdown populated there, and `hostnames: false` still leaves the topology graph
> drawn - see [Privacy](flow-view.md#privacy) in the flow-view guide for the full reasoning (#241).
> "At collection time" above describes the export path only. Note that the persistent backend
> writes rows to disk, which is a data-at-rest exposure the in-memory store never had - the filter
> is still applied before a row is written, but see [Persistent
> storage](flow-view.md#persistent-storage) for what that does and does not cover.
>
> Two things traces do **not** filter: **span names** are safe by construction rather than by policy
> (`endpointLabel` already strips the tailnet segment and elides variable ID segments before the name
> is built), and **resource attributes** go through the separate existing resource gate. If you add a
> span name that interpolates an identifier, this filter will not catch it.

| Key | Default | Description |
|-----|---------|-------------|
| `pii_filter.emails` | `true` | User/actor login names (frequently email addresses, e.g. `user.name`). |
| `pii_filter.user_display_names` | `true` | Actor display (human) names (e.g. `user.full_name`). |
| `pii_filter.user_ids` | `true` | Numeric/opaque user IDs (e.g. `user.id`). |
| `pii_filter.hostnames` | `true` | Device and collector-host hostnames. |
| `pii_filter.node_ids` | `true` | Tailscale node IDs (e.g. the `nodeId` field on a device). |
| `pii_filter.tailscale_ips` | `true` | Tailscale overlay addresses: `100.64.0.0/10` (IPv4) and `fd7a:115c:a1e0::/48` (IPv6). |
| `pii_filter.internal_ips` | `true` | RFC 1918 / ULA / link-local addresses (non-Tailscale private ranges). |
| `pii_filter.external_ips` | `true` | Public/routable (non-private) IP addresses. When `false`, flow reverse-DNS names and fine GeoIP details (city, region, coordinates, AS number and organisation) are also withheld, including reverse-DNS names in the admin flow view and store. Country and continent remain. |
| `pii_filter.service_addrs` | `true` | VIP service names, display names and the ID and previous name on rename logs. |
| `pii_filter.endpoint_paths` | `true` | Tailscale API endpoint paths carried on self-observability metrics and spans. The path embeds the tailnet name and device IDs, so `false` drops `url.full` and `tailscale.endpoint` from exported spans and scrubs the URL out of span status descriptions and error events. |
| `pii_filter.network_topology` | `true` | Route CIDRs, split-DNS domains, and search paths from the DNS/ACL collectors. |
| `pii_filter.tailnet_name` | `true` | The tailnet identifier (e.g. `example.com` or the numeric tailnet ID). Disabling it also omits the universal `tailscale.tailnet` attribute from every metric, log, and span. The configured name is also scrubbed out of surviving span attribute values. **On the OTLP push path** each tailnet stays distinct (its own `service.instance.id` target). **On the Prometheus `/metrics` pull path** `tailscale_tailnet` is the only per-tailnet distinguisher, so disabling it in multi-tailnet mode makes the per-tailnet series identical - they collapse to one (the scrape still returns 200; a startup warning flags the lost breakdown). |
| `pii_filter.free_text_details` | `true` | Audit `old`/`new`/`details` payloads, target names, key descriptions, and posture values. Also governs **span status descriptions** - see the note below. |
| `pii_filter.command_text` | `true` | The verbatim `kubectl exec` command line on Kubernetes-audit logs (`tailscale.k8s.command`). Separate from `free_text_details` because it is the only attribute a human types at a shell, so it can carry a pasted secret. Setting it to `false` **keeps** the bounded `tailscale.k8s.command_class` classification that the exec metrics are built on. |

> **Note:** these toggles gate emission only - they do not encrypt or hash values. Setting a
> category to `false` simply omits that class of identifier from emitted telemetry entirely.

> **Scope: exported telemetry only.** These toggles do not apply to the admin server's own
> surfaces. In particular the [flow view](flow-view.md) shows device names, addresses and users in
> full regardless of what is set here - it is local introspection behind the admin token, not
> something the process sends anywhere, whether it is reading the default in-memory store or the
> opt-in on-disk one (`flows.store.directory`).

> **`host:port` values are classified by their address, not their string shape.** Some IP-valued
> attributes - notably the node-metrics identity default `tailscale.node` - can appear as `host:port`
> (`100.64.0.1:5252`) or bracketed IPv6 (`[fd7a:115c:a1e0::1]:5252`). These are classified by the
> address portion alone, so they are gated by the matching `tailscale_ips` / `internal_ips` /
> `external_ips` toggle - never by `hostnames`. A value that merely looks like `host:port` but whose
> host segment is not a parseable IP (a genuine hostname such as `laptop-1:5252`) still falls back to
> `hostnames`, unchanged.
>
> Addresses are **normalised before classification**, so a category cannot be bypassed by changing the
> textual representation. Surrounding whitespace is trimmed, and an IPv4-mapped IPv6 address is
> unmapped first - `::ffff:100.64.0.1` is a Tailscale CGNAT address and is gated by `tailscale_ips`,
> not `external_ips`.

> **Unclassifiable values on IP-only attributes fail closed.** Three attributes are IP-valued by
> definition and have no hostname fallback: `source.address`, `destination.address`, and
> `tailscale.dns.resolver.address`. If one of them carries a non-empty value that will not parse as an
> address, and any IP category is disabled, the value is **dropped** rather than emitted - the filter
> cannot tell which category it would have belonged to, so it declines to guess. When every IP category
> is enabled, such a value is kept unchanged. The rejected value is never logged.

> **Span status descriptions follow the free-text policy.** Collector errors and recovered panic text
> reach span status descriptions, which are free text like an exception message. With
> `pii_filter.free_text_details` set to `false`, a status description is replaced unless it is one of a
> fixed set of code-defined strings (the receivers' reject reasons and the standard HTTP status texts),
> which pass through as-is. A description outside that set fails closed, so a newly added message loses
> diagnostic value until it is listed - never the reverse. Diagnosis survives regardless: the span's
> error **status code** and its bounded `error.type` attribute (`panic`, `timeout`, or `error`) are
> always kept. No status string is ever used as a metric label.

> **The filter covers log message bodies too, not only attributes.** A disabled category's identifiers
> are removed from log record **bodies** as well as from metric labels and log **attributes** - so an
> operator who turns a category off does not get it leaked back through the human-readable body. Two
> shapes of body are handled:
>
> - **Standalone free-text bodies** - a raw upstream message or error whose whole content is free text
>   (`tailscale.webhook.*`, `tailscale.device.tailnet_lock_error`, `tailscale.logstream.error`). When
>   `pii_filter.free_text_details` is `false` the body is replaced entirely with `[redacted]`; the
>   generic event name, severity, and low-cardinality attributes still convey what happened.
> - **Mixed bodies** - a body that embeds an identifier which is also carried as an attribute (flow
>   addresses on `tailscale.network.flow`, the key description on `tailscale.key.expiring`, the app name
>   on `tailscale.oauth_app.info`). Only the disabled-category value is masked, in place, wherever it
>   appears; the non-PII structure (transport, byte counts, scope counts, …) is preserved. A flow body's
>   Tailscale source address, for example, is masked when `tailscale_ips` is `false` but kept when it is
>   `true`, independent of the `hostnames` toggle.
>
> When every category is enabled (the default) bodies are byte-identical to before - redaction only
> engages once a category is turned off. A handful of bodies are generic by construction and so are
> never affected: `tailscale.acl.risky_rule` (`"Unrestricted ACL rule in section %q"` - the rule text
> lives only in the `tailscale.acl.rule` attribute) and `tailscale.key.scopes`
> (`"Tailscale key (%s) has %d scope(s)"` - the description lives only in the
> `tailscale.key.description` attribute); both attributes are still gated by
> `pii_filter.free_text_details`. (`tailscale.audit.details` is an unrelated audit-log attribute.)

---

## `admin` - admin HTTP server (probes + status page)

Enabled-by-default HTTP server exposing liveness/readiness probes plus a status page.
The status page surfaces operational metadata (collector health, cardinality, discovered nodes,
**redacted** config) but never secret values. Bind it to a tailnet/loopback address, not the public
internet.

| Key | Default | Description |
|-----|---------|-------------|
| `admin.enabled` | `true` | Run the admin server (`/healthz`, `/readyz`, and - unless disabled - the status page). |
| `admin.listen` | `127.0.0.1:9091` | Listen address. **Loopback by default.** The status page is enabled by default and is refused with HTTP 403 on any network-reachable bind without `admin.auth.token`, so a wildcard default made the exporter's own UI unusable out of the box. Widen it only together with a token (or a tailnet IP plus network controls). |
| `admin.landing_page` | `true` | Serve the human status page at `/` and machine-readable `/api/status.json`. |
| `admin.status_refresh_interval` | `5s` | How often the status page's JS re-polls `/api/status.json` to patch the live view. The 1s freshness ticker is independent. |
| `admin.support_bundle_log_tail_records` | `200` | Maximum redaction-safe recent log records included in a support bundle. `0` disables capture. |
| `admin.auth.token` | `""` | When set, the status page and pprof require this token as the HTTP Basic password (browsers prompt) **or** `Authorization: Bearer <token>`. When **empty**, the status page and JSON APIs are served only on a **loopback** `admin.listen`; on any other bind they are refused with HTTP 403 (see below). `/healthz` and `/readyz` are never gated either way. Set via `TS2OTEL_ADMIN__AUTH__TOKEN`. |
| `admin.auth.token_file` | `""` | Read `admin.auth.token` from a file at startup instead of a literal value (Docker-secrets style). Setting both the value and the file is a config error. File content is whitespace-trimmed. |
| `admin.auth.failure_limit` | `5` | Failed attempts from one source inside `failure_window` before throttling; `0` disables. |
| `admin.auth.failure_window` | `1m` | Rolling authentication-failure window. |
| `admin.auth.failure_backoff` | `30s` | Throttle duration after the source reaches the limit. |
| `admin.tls.cert_file` | `""` | HTTPS certificate for the admin server. Set together with `key_file` (both-or-neither); unset serves plain HTTP. |
| `admin.tls.key_file` | `""` | HTTPS key for `admin.tls.cert_file`. Both paths must exist and be readable at startup. |
| `admin.tls.client_ca_file` | `""` | CA for admin-listener mutual TLS. Requires the server certificate/key pair. |
| `admin.tls.client_auth` | `""` | Client-certificate mode, matching `prometheus.tls.client_auth`; empty selects `require_and_verify` when a CA is set. |

> **The status page fails closed.** With no `admin.auth.token`, the landing page and every JSON API
> (`/`, `/api/status.json`, `/api/cardinality.json`, `/api/config.json`, `/api/rdns/purge`) are served
> only when `admin.listen` is a **loopback** address. On any other bind they are refused with **HTTP
> 403** (no `WWW-Authenticate` challenge - this is misconfiguration, not a missing credential, and a
> 401 would make browsers prompt for a password that does not exist), a startup **WARN** fires, and
> each refusal is counted with `reason=auth_required`.
>
> This matters because `/api/status.json` otherwise discloses, with no credential, every observed
> device's name, hostname, OS version, user, addresses and tags - across **all** tailnets in
> multi-tailnet/MSP mode - plus the OTLP endpoint, the TLS-insecure flag and the enabled collectors.
> A tailnet address counts as reachable, not loopback: every peer on the tailnet can connect to it.
>
> `/healthz` and `/readyz` are registered outside the auth wrapper and stay open on every bind, so
> container and Kubernetes probes are unaffected. The default is the loopback-only
> `admin.listen: "127.0.0.1:9091"`; widening it requires a token for data-bearing endpoints.

> **`/api/config.json` reports the COMPLETE effective configuration.** Alongside the existing named
> fields it carries a `full` map: every effective key, dotted-path keyed (the `TS2OTEL_*` naming with
> `.` instead of `__`), reflected straight off the running config so no key can be silently omitted
> as a new field is added. Secret-bearing values never appear - only
> `{"secret":true,"set":<bool>,"source":"unset"|"value"|"file"}` - and redaction is driven by the
> field's TYPE rather than a name list, which would be one forgotten entry away from a leak. Values
> that merely LOOK like URLs are stripped of embedded credentials and signed queries the same way the
> rest of the status page does. Header maps are redacted; tag and label maps are not, because those
> values are already published to your backend as profile tags and metric attributes, and hiding them
> would cost the operator asking "why is my label not applied" the one place they could check.

---

## `flows` - built-in flow view

Keeps a bounded, pre-aggregated picture of recent tailnet traffic and serves it at `/flows` on the
admin server: a topology graph, a timeline, top talkers/pairs/ports, identity breakdowns and a
recent-connection list. It is a convenience view, not a second telemetry pipeline - OTLP remains the
system of record. **By default the store is in memory and lost on restart**; setting
`flows.store.directory` (below) opts into a persistent on-disk backend instead - see
[Persistent storage](flow-view.md#persistent-storage) in the flow-view guide for the full picture
before turning it on.

| Key | Default | Description |
|-----|---------|-------------|
| `flows.enabled` | `true` | Build the store and serve `/flows`. Requires `admin.enabled` **and** `admin.landing_page`; with either off the store is not built at all and a startup advisory says so. |
| `flows.retention` | `6h` | How far back the **in-memory ring** can see, as a ring of one-minute buckets. Must be between `1m` and `24h` - this sizes process memory, not a database, and is **unchanged and unrelated to `flows.store.retention`** below: setting the store's own retention does not widen this one, and vice versa. Memory also scales with the number of tailnets. The ring is lost on restart. |
| `flows.max_future_skew` | `5m` | Largest amount a record may lead the process clock and still enter the local view (`0`-`1h`). Rejection is counted by `tailscale.network.store.dropped`; OTLP emission is unchanged. Applies to both the in-memory ring and the persistent store. |
| `flows.capacity_profile` | `default` | Trades memory for fidelity on every per-bucket dimension (pairs, nodes, ports, labels, identity matrices, unexplained relationships, rules, peer paths) AND the raw-connection ring, together: `compact` (roughly half the default footprint, folds into "everything else" sooner on a busy tailnet), `default` (today's hardcoded limits, unchanged), or `expanded` (roughly double). One of three fixed, hard-coded presets - never an arbitrary/unbounded number - so an invalid value fails validation by name. The status page reports the effective per-dimension limits and an estimated worst-case footprint for whichever profile is active. **Applies to the in-memory ring only** - the persistent store has no per-key caps to trade away; see below. |

Notes:

- **Both ingestion paths feed it.** The poll collector and the streaming receiver share one flow
  processor, so the view is complete regardless of `collectors.flowlogs.source`.
- **It obeys `pii_filter`.** The store sits behind the OTLP redactor, so it applies the same policy
  itself, on every row before it is recorded - in memory or on disk: disabling `pii_filter.emails`
  removes users from the view, `pii_filter.hostnames` removes device names, `pii_filter.tailscale_ips`
  removes the raw endpoints from the connection list.
- **The in-memory ring is bounded in every dimension.** Per-minute caps fold overflow into
  `__other__` and the page reports the truncation rather than implying complete coverage. Memory
  scales with `retention`, and in multi-tailnet mode each tailnet keeps its own ring.
- **It never slows ingestion.** Recording is a short lock and a handful of map writes on the
  in-memory path; the persistent store below is architected the same way - see the write-behind note
  in its table.

### `flows.store` - opt-in persistent backend

Off by default (empty `directory`). Setting `flows.store.directory` to a directory stores one row per
connection in a per-tailnet SQLite database (`flows-<tailnet>-<digest>.db` inside that directory) **instead
of** the bounded in-memory ring, so `/flows` can answer over the configured retention (default 30
days) rather than `flows.retention`'s capped 24h, and survives a restart. The two are alternatives,
not tiers: a store is one or the other, and with a directory set every query is served from disk. Engine is `modernc.org/sqlite`, pure Go / cgo-free, so it doesn't
touch the single-static-binary or distroless-image story (adds ~4.6 MB to the binary). See
[Persistent storage](flow-view.md#persistent-storage) for the two-retention distinction, what's exact
versus bounded, the drop-and-count write-behind behaviour, and the PII/data-at-rest note - read that
before enabling this in a deployment with a shared backup destination.

| Key | Default | Description |
|-----|---------|-------------|
| `flows.store.directory` | `""` | Directory for this tailnet's `flows-<tailnet>-<digest>.db`. Empty (default) disables persistence entirely - the in-memory ring keeps working unchanged. Must be writable; a relative path resolves against the config file's own directory, like `ingress_wal.directory`. If it cannot be opened the flow view is switched **off** (and `/flows` 404s) rather than silently falling back to memory, since an operator who asked for history must not be shown a view that looks like it. The process keeps exporting OTLP regardless - an auxiliary view's disk problem does not stop telemetry. A database written before 4.0.0 carries the older `flows-<tailnet>.db` name and no identity row, and is never adopted automatically; see [Adopting a database written before 4.0.0](flow-view.md#adopting-a-database-written-before-400). Persistence writes flow rows, including user identities, to disk, where they survive restarts and can reach backups. |
| `flows.store.retention` | `720h` (30d), bounds `1h`-`8760h` (365d) | How far back the on-disk store keeps rows before the retention sweep deletes them. **Separate from and unrelated to `flows.retention`** above, which still sizes the in-memory ring and stays capped at 24h - this bound has no such cap. |
| `flows.store.max_rows` | `5000000`, bounds `10000`-`1000000000` | Hard cap on retained rows, enforced independently of `retention` so a traffic flood can't fill the disk before the next sweep runs. |
| `flows.store.max_export_rows` | `50000`, bounds `100`-`1000000` | Bound on how many rows one CSV/JSON export (`/api/flows/export.*`) may read in a single request, so an export can't try to materialise the whole retained window at once. |
| `flows.store.queue_size` | `8192`, bounds `64`-`1048576` | Bound on the write-behind queue between the emit path and the disk-writer goroutine. A full queue **drops the observation and counts it** rather than blocking - the hot path never waits on disk I/O. |
| `flows.store.batch_size` | `512`, bounds `1`-`100000` | Rows written per transaction by the background writer. Must not exceed `queue_size`; `Validate()` rejects the pair otherwise. |
| `flows.store.flush_interval` | `5s`, bounds `100ms`-`5m` | How often a partial batch is forced to disk, so a quiet tailnet's last few connections don't sit in memory indefinitely between flushes. |
| `flows.store.query_timeout` | `15s`, bounds `1s`-`5m` | Timeout on a single read from the store. A window scan that exceeds it returns an error rather than hanging the admin page. |
| `flows.store.sweep_interval` | `1h`, bounds `1m`-`24h` | How often the retention window and the row cap are enforced. |
| `flows.store.incremental_vacuum_interval` | `0s` | Periodic SQLite page reclamation; `0` inherits `sweep_interval`. |
| `flows.store.incremental_vacuum_pages` | `1000` | Maximum pages reclaimed per vacuum tick. |
| `flows.store.acknowledge_data_at_rest` | `false` | Set `true` (once the on-disk store and its backup/retention coverage are a deliberate choice) to silence the startup advisory that fires whenever `flows.store.directory` is set, warning that flow rows including user identities are written to disk. Silences only that advisory: the "set but has no effect" and `capacity_profile` advisories still fire. |

---

## `events` - built-in audit/webhook event explorer

`/events` on the admin server: a bounded, filterable list of recent audit and webhook events - by
time, actor, action, target, severity, error and type - without a metrics/logs backend in the loop.
It is a convenience view, not a second telemetry pipeline: OTLP remains the system of record, and
the store is lost on restart.

| Key | Default | Description |
|-----|---------|-------------|
| `events.enabled` | `true` | Build the store and serve `/events`. Requires `admin.enabled` **and** `admin.landing_page`; with either off the store is not built at all and a startup advisory says so. |
| `events.max_events` | `5000` | How many individual audit+webhook events `/events` can see. Must be between `100` and `100000` - this is a plain event count, not a time span, and sizes process memory, not a database. The oldest event is evicted first and the ring is lost on restart. |

Notes:

- **Both audit and webhook feed one shared store.** Unlike the flow store (one per tailnet), a
  single event store is shared across every configured tailnet's audit processor and webhook
  receiver, matching the issue's framing of "one bounded view of what happened".
- **Local, admin-authenticated identity is shown in full**, the same way `/flows` shows raw endpoint
  identity: this view sits behind admin auth and never crosses a process boundary, so it is not
  subject to `pii_filter` (that setting governs what this process exports over OTLP).
- **Policy diffs and message bodies are truncated**, not dropped. An audit `old`/`new` pair or a
  webhook `policyUpdate` message can carry an entire ACL document; retaining that verbatim for every
  event in the ring would make one field unbounded even though the event count is bounded. A
  truncated entry is marked as such rather than shown as if it were complete.
- **It is bounded by count, not time.** Once the ring hits `events.max_events` the oldest retained
  event is evicted to make room for the newest; the eviction count is surfaced, never silent.
- **It never slows ingestion.** Recording is a short lock and a single append, after the
  corresponding OTLP log record and counters have already been emitted; there is no I/O and no
  backpressure onto the export path.

---

## `prometheus` - Prometheus pull endpoint

An opt-in `GET /metrics` endpoint on a **dedicated listener** (`prometheus.listen`, default
`127.0.0.1:2112`). `delivery.mode: prometheus` enables this pull path and disables inherited OTLP
export; `delivery.mode: dual` deliberately enables both. The legacy `otlp` default also preserves
the existing dual-delivery opt-in when `prometheus.enabled: true` is set.

> **Pick one delivery path per backend.** "Complementary" means the two paths can run side by side
> without one breaking the other - it is not a recommendation to point both at the *same* backend.
> Scraping `/metrics` into a backend that also receives this exporter's OTLP push duplicates or
> conflicts the same series (two sources writing the same identity). Use OTLP push for Grafana Cloud
> (or any OTLP-native backend) and reserve the Prometheus endpoint for infrastructure that can only
> scrape.

The endpoint is fully separate from the admin server (`admin.listen`) and must bind to a different
address. It serves only `GET /metrics`; no status page or probes are exposed here.

> **Multi-tailnet:** each tailnet's metrics carry a `tailscale_tailnet="<name>"` data-point label
> that keeps multi-tailnet series distinct at a shared `/metrics` endpoint. This label is what
> prevents a collision, so disabling `pii_filter.tailnet_name` removes it and the per-tailnet series
> collapse (the endpoint uses first-wins and still returns 200 rather than a 500 - see the
> `pii_filter.tailnet_name` note above).
> A `target_info` info metric is also emitted per provider. On **Grafana Cloud** the primary metrics
> path is OTLP (which uses the `target_info` join for resource attributes); the Prometheus endpoint
> is an additional pull-compatible path for existing Prometheus-only infrastructure. Per-tailnet
> identity (`tailscale.tailnet`, `tailscale2otel.provider`) is a signal-scoped metric/log/trace
> attribute rather than a resource attribute, so it needs no `target_info` join on either export path.

| Key | Default | Description |
|-----|---------|-------------|
| `prometheus.enabled` | `false` | Run the Prometheus pull endpoint on its own dedicated listener. Off by default. `delivery.mode: prometheus` or `dual` also enables it. |
| `prometheus.listen` | `127.0.0.1:2112` | Listen address for `/metrics`. Must differ from `admin.listen`. Keep the loopback default unless a scraper requires another reachable address. |
| `prometheus.auth.token` | `""` | Optional shared secret gating `/metrics`. Accepted as the HTTP Basic password (any username) **or** `Authorization: Bearer <token>`. Empty on a **network-reachable** bind is refused with HTTP 403 unless `allow_unauthenticated` is set; empty on a loopback bind stays open. Set via `TS2OTEL_PROMETHEUS__AUTH__TOKEN`. |
| `prometheus.auth.allow_unauthenticated` | `false` | Acknowledge serving `/metrics` with **no** token on a network-reachable bind. `/metrics` carries every series this exporter produces - device names, flow endpoints, audit identities - so the default refuses that combination rather than inheriting it. In-cluster scraping behind a NetworkPolicy is a legitimate reason to set it. Ignored when `token` is set: a configured token is always enforced. |
| `prometheus.auth.token_file` | `""` | Read `prometheus.auth.token` from a file at startup instead of a literal value (Docker-secrets style). Setting both the value and the file is a config error. File content is whitespace-trimmed. |
| `prometheus.max_requests_in_flight` | `4` | Cap concurrent `/metrics` gathers; excess scrapes are answered `503`. A `Gather` walks every series in the registry, so N simultaneous slow scrapes cost N times that walk. It must be positive while `prometheus.enabled` is true - `0` meant unlimited before v4.0.0 and is now refused, since unlimited is the state the cap exists to prevent. Unchecked while the endpoint is off. See [Upgrading](upgrading.md#the-prometheus-pull-endpoint-gained-real-defaults). |
| `prometheus.timeout` | `8s` | Give up on a single `/metrics` gather after this long, answering `503`. Keep it below the scraper's own timeout. |
| `prometheus.coalesce_gather` | `true` | Serve overlapping scrapes from the same in-flight gather rather than duplicating collection work. This costs a small amount of staleness. |
| `prometheus.tls.cert_file` | `""` | HTTPS certificate for the Prometheus pull endpoint. Set together with `key_file` (both-or-neither); unset serves plain HTTP. |
| `prometheus.tls.key_file` | `""` | HTTPS key for `prometheus.tls.cert_file`. Both paths must exist and be readable at startup. |
| `prometheus.tls.client_ca_file` | `""` | Require scrapers to present a client certificate signed by this CA (mutual TLS). Requires `cert_file`/`key_file` - TLS only ever asks for a client certificate during a handshake, so a client CA on a plaintext listener is silently inert and is refused at startup. Composes with `prometheus.auth.token`: when both are set a request must satisfy both. The bundle must contain at least one parseable certificate. |
| `prometheus.tls.client_auth` | `""` | How strictly the client certificate is checked: `require_and_verify` (the default once `client_ca_file` is set), `verify_if_given`, `require`, `request`, or `none`. Only `require_and_verify` and `verify_if_given` validate the presented chain, and both require `client_ca_file`; the weaker modes exist for staged rollouts. |

> **WARN (advisory):** if `prometheus.enabled` is `true` on a wildcard bind (empty host, e.g.
> `:2112`) with no `prometheus.auth.token`, a startup warning fires - the endpoint exposes every
> series (including device hostnames, flow identifiers, and tailnet name) to anyone who can reach
> the port. Set a token or bind to loopback/tailnet.

> **Validation:** every *enabled* HTTP listener - `admin.listen`, `prometheus.listen`,
> `streaming.listen`, and `webhook.listen` - must bind a distinct address. If any two enabled servers
> share an address the exporter errors at startup (otherwise only one would win the `net.Listen` race
> and the other would die silently).

### Prometheus `scrape_configs` snippet

```yaml
scrape_configs:
  - job_name: tailscale2otel
    static_configs:
      - targets: ["host:2112"]
    # If prometheus.auth.token is set:
    authorization:
      credentials: "<token>"
```

---

## `profiling` - pprof & Pyroscope

Optional continuous/on-demand profiling. Everything here is **off by default** and carries no
Tailscale data. The pprof handlers mount on the admin server.

| Key | Default | Description |
|-----|---------|-------------|
| `profiling.pprof.enabled` | `false` | Mount `net/http/pprof` handlers on the admin server so Alloy's `pyroscope.scrape` (or `go tool pprof`) can pull profiles. |
| `profiling.pyroscope.enabled` | `false` | Run the Pyroscope continuous-profiling push agent. |
| `profiling.pyroscope.server_address` | `""` | Pyroscope/Grafana Cloud Profiles URL. **Required when `pyroscope.enabled`.** |
| `profiling.pyroscope.basic_auth_user` | `""` | Grafana Cloud: the profiles instance ID (Basic-auth user). Set via `TS2OTEL_PROFILING__PYROSCOPE__BASIC_AUTH_USER`. |
| `profiling.pyroscope.basic_auth_password` | `""` | Grafana Cloud: an access-policy token with `profiles:write` (Basic-auth password). Set via `TS2OTEL_PROFILING__PYROSCOPE__BASIC_AUTH_PASSWORD`. |
| `profiling.pyroscope.basic_auth_password_file` | `""` | Read the password from a whitespace-trimmed file, for example a Docker secret. Set the value or the file, not both. |
| `profiling.pyroscope.headers` | `{}` | Extra HTTP headers on profile uploads. Values are secrets and redact from status and logs; reserved authorization and tenant headers take precedence. |
| `profiling.pyroscope.tls.insecure_skip_verify` | `false` | Skip server-certificate verification while retaining TLS. Prefer `ca_file`. |
| `profiling.pyroscope.tls.ca_file` | `""` | PEM CA bundle trusted by the outbound profiles client. |
| `profiling.pyroscope.tls.cert_file` | `""` | Client certificate for mutual TLS. Set together with `key_file`. |
| `profiling.pyroscope.tls.key_file` | `""` | Client key for `profiling.pyroscope.tls.cert_file`. |
| `profiling.pyroscope.span_profiles.enabled` | `false` | Correlate sampled CPU profiles with trace spans. Requires tracing and Pyroscope; other profile types cannot carry span identity. |
| `profiling.pyroscope.credential_reload.enabled` | `false` | Run the background poller for password, header and TLS file rotation without restarting. |
| `profiling.pyroscope.credential_reload.interval` | `30s` | Credential-file poll period, minimum `5s`. Ignored when reload is disabled. |
| `profiling.pyroscope.tenant_id` | `""` | `X-Scope-OrgID` for multi-tenant servers (leave empty for Grafana Cloud). |
| `profiling.pyroscope.upload_rate` | `60s` | How often profiles are flushed to the server. |
| `profiling.pyroscope.tags` | `{}` | Extra static labels merged onto every profile, e.g. `{ env: prod }`. Must be set via YAML (map field). |
| `profiling.pyroscope.tailnet_label` | `off` | One of `off`, `hashed`, `name` - whether continuous profiles carry a tailnet dimension. A tailnet name is a **customer** identifier and profiles go to a different destination from metrics/logs, so this is opt-in and NOT covered by `pii_filter`. `hashed` emits a stable 12-hex SHA-256 prefix (answers "which tenant is burning CPU" for an MSP without shipping the name - pseudonymous, not anonymous: a small tailnet-name space is enumerable). `name` emits the raw name. Emitted only for a single configured tailnet; multi-tailnet mode gets no tag, since there is one profiler per process. Set via `TS2OTEL_PROFILING__PYROSCOPE__TAILNET_LABEL`. |
| `profiling.mutex_profile_fraction` | `5` | `runtime.SetMutexProfileFraction`; on by default (samples 1/5 of contention events). Applied only when `pprof` or `pyroscope` is enabled. `0` disables the mutex profile. |
| `profiling.block_profile_rate` | `100000` | `runtime.SetBlockProfileRate` (ns); on by default (records blocking events averaging ≥100µs). Applied only when `pprof` or `pyroscope` is enabled. `0` disables the block profile. |

> **Validation / advisories:**
> - `pprof.enabled` errors at startup unless `admin.enabled: true` **and** `admin.auth.token` is set
>   (heap/goroutine dumps can expose in-memory secrets, so pprof must not be served unauthenticated).
> - `pyroscope.enabled` errors at startup without `pyroscope.server_address`.
> - A `grafana.net` `server_address` with an empty `basic_auth_password` triggers a **WARN** -
>   Grafana Cloud Profiles requires the Basic-auth credentials.
> - When enabled, Pyroscope pushes the full profile set: CPU, memory (alloc/inuse), goroutines,
>   mutex/block contention, and **goroutine-leak**. Goroutine-leak is generally available in Go 1.27;
>   the exporter retains a runtime availability check and silently omits that one profile type if
>   unavailable. The mutex/block sampling rates above are applied only when a consumer (`pprof`
>   or `pyroscope`) is enabled.

---

## `public_derp` - public relay inventory

Set `public_derp.enabled: true` or `TS2OTEL_PUBLIC_DERP__ENABLED=true` to
monitor [Tailscale's public DERP map](derp-inventory.md). The default is
`false`. The active exporter makes an anonymous HTTPS request on startup
and every 24 hours, shared across tailnets. No device collection or
self-observability setting is required. Leave this off in air-gapped deployments.

| Key | Default | Description |
|-----|---------|-------------|
| `public_derp.enabled` | `false` | Monitor Tailscale's public DERP map. |
| `public_derp.default_map_tailnets` | `[]` | Tailnets confirmed to use the public default map, described below. |

Set `public_derp.default_map_tailnets` to a list of configured Tailscale
tailnet names only where the effective map is the public default. The empty
default keeps [device report matching](derp-inventory.md#matching-device-reports)
off. The environment variable `TS2OTEL_PUBLIC_DERP__DEFAULT_MAP_TAILNETS`
accepts a comma-separated list.

## `version_checks` - outbound "is a newer release available?" checks

Optional outbound checks that compare the running build / device client versions against the latest
releases. Both sub-checks make external HTTPS calls and are **fail-open** (a failed or blocked fetch
emits no comparison metric, never errors); the admin status page reports its last failure class so
that state is not indistinguishable from current data. Disable both for air-gapped deployments.

| Key | Default | Description |
|-----|---------|-------------|
| `version_checks.self.enabled` | `true` | Emit `tailscale2otel.update_available` (0/1 flag) comparing the running build to the latest tailscale2otel GitHub release. Independent of `self_observability.enabled`. |
| `version_checks.devices.enabled` | `true` (`false` by default with `provider: headscale`) | Emit per-device `tailscale.device.version_skew` (minor releases behind latest Tailscale stable), `tailscale.fleet.latest_version` (info gauge), and `tailscale.devices.outdated` (fleet count). Requires the `devices` collector; a WARN fires if the collector is disabled. With `provider: headscale`, the implicit default is off because Headscale device versions are not comparable to Tailscale stable; an explicit YAML/environment value still wins. |
| `version_checks.devices.outdated_minor_threshold` | `3` | A device at least this many minor releases behind the latest Tailscale stable counts toward `tailscale.devices.outdated`. Must be ≥ 1. |
| `version_checks.cache_ttl` | `1h` | How long a fetched "latest version" is cached before re-fetching. Must be ≥ 5m (validated). |
| `version_checks.timeout` | `10s` | Per-request timeout for the external version fetch. Must be > 0. |

> **Advisories:**
> - `version_checks.devices.enabled=true` with `collectors.devices.enabled=false` triggers a **WARN** -
>   the per-device version-skew metrics need the devices collector to run.

---

## `tracing` - OTEL traces pillar

Optional OTEL traces pillar. **Off by default.** When enabled, the exporter emits spans for its own
internal work - reusing `otlp.*` for the endpoint/protocol/headers/TLS (no separate trace endpoint).
When `tracing.enabled` is true, the metric exemplar filter also flips to trace-based, so the
`tailscale2otel.api.duration` latency histogram carries trace exemplars that link directly to the
corresponding API request span.

| Key | Default | Description |
|-----|---------|-------------|
| `tracing.enabled` | `false` | Emit spans. When true, also enables trace-based exemplars on `tailscale2otel.api.duration`. Set via `TS2OTEL_TRACING__ENABLED`. |
| `tracing.sampler` | `parentbased_always_on` | Head sampler. One of `always_on`, `always_off`, `traceidratio`, `parentbased_always_on`, `parentbased_traceidratio`. Mirrors `OTEL_TRACES_SAMPLER` semantics. Set via `TS2OTEL_TRACING__SAMPLER`. |
| `tracing.sampler_arg` | `1.0` | Sample ratio in `[0,1]` for the `*traceidratio` samplers; ignored by the others. Set via `TS2OTEL_TRACING__SAMPLER_ARG`. |
| `tracing.remote_parent` | `trust` | How an **inbound** W3C `traceparent`'s sampled bit is treated by the stream/webhook receivers. One of `trust` (today's behavior - the sender's sampled bit is honored), `ignore` (the local sampler alone decides, so an authenticated sender cannot force sampling), or `link` (start a new local root trace and link the remote one instead of continuing it). Set via `TS2OTEL_TRACING__REMOTE_PARENT`. |

> **Advisories:**
> - `tracing.enabled=true` with `sampler_arg=0` and a `*traceidratio` sampler triggers a **WARN** -
>   no spans will be recorded at ratio 0.

### `tracing.samplers` - per-workload-class head sampler

Overrides the head sampler per workload class instead of one global sampler for everything. An empty
`sampler` on any class inherits `tracing.sampler`/`tracing.sampler_arg` above, so an untouched block
behaves exactly like a single global sampler. The three classes are a closed set: `scrape` (one root
span per collector scrape cycle), `receiver` (one root span per HEC-stream / webhook request - usually
the highest-rate class, and the one worth turning down), and `background` (periodic non-scrape work,
e.g. the release/update check).

| Key | Default | Description |
|-----|---------|-------------|
| `tracing.samplers.scrape.sampler` | `""` | Sampler for collector scrape spans. Empty inherits `tracing.sampler`. Same enum as `tracing.sampler`. Set via `TS2OTEL_TRACING__SAMPLERS__SCRAPE__SAMPLER`. |
| `tracing.samplers.scrape.arg` | `0.0` | Ratio in `[0,1]` for the `*traceidratio` samplers. Set via `TS2OTEL_TRACING__SAMPLERS__SCRAPE__ARG`. |
| `tracing.samplers.receiver.sampler` | `""` | Sampler for HEC-stream/webhook receiver request spans. Empty inherits `tracing.sampler`. Set via `TS2OTEL_TRACING__SAMPLERS__RECEIVER__SAMPLER`. |
| `tracing.samplers.receiver.arg` | `0.0` | Ratio in `[0,1]` for the `*traceidratio` samplers. Set via `TS2OTEL_TRACING__SAMPLERS__RECEIVER__ARG`. |
| `tracing.samplers.background.sampler` | `""` | Sampler for periodic background-work spans. Empty inherits `tracing.sampler`. Set via `TS2OTEL_TRACING__SAMPLERS__BACKGROUND__SAMPLER`. |
| `tracing.samplers.background.arg` | `0.0` | Ratio in `[0,1]` for the `*traceidratio` samplers. Set via `TS2OTEL_TRACING__SAMPLERS__BACKGROUND__ARG`. |

### Span names and key attributes

When `tracing.enabled` is true the following spans are emitted:

| Span name | Emitted by | Key attributes |
|---|---|---|
| `scrape <collector>` | Scheduler (one per scrape cycle) | `io.m7kni.exporter.collector.name` (collector name); span status `Error` on failure |
| `tailscale.api <endpoint>` | Tailscale API transport (one per logical request) | `url.full` (full path incl. tailnet/device ID - useful for "which device's request was slow/failed"), `http.request.method`, `http.response.status_code`, `http.request.resend_count`, `server.address`; retry events carry `attempt`/`status`/`sleep_ms` |
| `stream.receive` | HEC stream receiver (one per HTTP request) | `tailscale.stream.flows`, `tailscale.stream.audits`, `tailscale.stream.skipped`, `http.request.body.size`; span status `Error` on auth/parse failure |
| `webhook.receive` | Webhook receiver (one per HTTP request) | `tailscale.webhook.events`, `http.request.body.size`; span status `Error` on auth/parse failure |

**PII note:** Spans are unaggregated (like logs), so useful identifiers such as the tailnet name and device ID
appear on `url.full` by design - they help operators answer "which device's request failed or was slow?"
Tier-1 secrets (auth headers/tokens, OAuth/webhook/logstream credentials) and large response/request
bodies are never attached. Per-record source/destination IPs are not put on receiver spans; they flow to
the flow/audit log records instead.

---

## `resource` - OTEL Resource enrichment

Optional custom attributes on the OTEL Resource, applied to metrics, logs, **and** traces. Deliberately
narrow and bounded: Grafana Cloud promotes the whole `service.*` namespace to a per-series label, so
`resource.service_namespace` multiplies active-series cardinality by its distinct values. The
application's own identity always wins - `service.name`, `service.version`, and `service.instance.id`
cannot be overridden here, and `service.version` stays off the metrics Resource regardless (see
`docs/metrics.md`). `tailscale.tailnet` and `tailscale2otel.provider` are per-signal attributes, not
Resource attributes (see the [`otlp`](#otlp-the-otlp-exporter) telemetry-identity note above), and are
refused as custom keys for the same reason.

The log Resource does not automatically include OS, telemetry SDK or process attributes. It retains
service identity, configured enrichment and `host.name` when the hostnames privacy filter permits
it. Metrics and traces retain the OS, SDK and process detectors. If your log queries or dashboards
use those automatically detected attributes, update them to use metric `target_info` or trace
resources where available; otherwise those log fields will be absent.

| Key | Default | Description |
|-----|---------|-------------|
| `resource.service_namespace` | `""` | Sets `service.namespace`. Grafana Cloud promotes it to a per-series label alongside `job`, so keep it low-cardinality and stable across deploys. Max 256 bytes. Set via `TS2OTEL_RESOURCE__SERVICE_NAMESPACE`. |
| `resource.deployment_environment` | `""` | Sets `deployment.environment.name`. Outside the `service.*` namespace, so it lands in `target_info` rather than on every series, and may safely vary per environment (e.g. `staging` vs `production`). Max 256 bytes. Set via `TS2OTEL_RESOURCE__DEPLOYMENT_ENVIRONMENT`. |
| `resource.attributes` | `{}` | Custom Resource attributes, e.g. `{ deploy.team: platform }`. Max 32 entries, 128-byte keys and 256-byte values. Startup fails for keys beginning with `service.` and for `tailscale.tailnet` or `tailscale2otel.provider`. Use `resource.service_namespace` to set `service.namespace`. FILE-ONLY (maps aren't settable via env). |
| `resource.from_env` | `false` | Also read `OTEL_RESOURCE_ATTRIBUTES` / `OTEL_SERVICE_NAME`, filtered by the same reserved-key and size rules. Off by default: it hands the ambient process environment a channel onto a per-series label surface, which should be a deliberate opt-in rather than something inherited from whatever set those variables. Set via `TS2OTEL_RESOURCE__FROM_ENV`. |

Before upgrading, remove custom `resource.attributes` keys longer than 128 bytes or beginning with
`service.`. Move `service.namespace` to `resource.service_namespace`. Otherwise validation fails and
the exporter cannot start.

> **Why `tailscale.tailnet` / `tailscale2otel.provider` are refused here.** They are emitted as
> per-signal (metric/log/span) attributes rather than Resource attributes, so they are real joinless
> labels on every backend with no `target_info` join needed. Accepting them as custom Resource
> attributes would either be silently ignored (the per-signal value already wins) or would move a
> value that is deliberately per-series onto the Resource instead - so `resource.attributes` refuses
> both keys outright.

## `grafana_annotations` - publish tailnet events as Grafana annotations

A graph shows a discontinuity; it does not say why. This block answers that by publishing a curated,
closed set of tailnet events into a Grafana organization as annotations, so any dashboard can show
"what changed at 14:00" without an external automation shipping them.

It is **the one thing tailscale2otel writes anywhere.** Everything else is read-only polling plus
OTLP push. The narrowness is structural rather than promised: the package speaks exactly one HTTP
call (`POST /api/annotations`) to exactly one destination, the path is a compile-time constant rather
than a parameter, and there is no Tailscale API client inside it - annotations are derived from
records the collectors already emit, so the feature adds no API load at all.

**Setting `url` is the whole opt-in.** Unset (the default) registers no writer, opens no client,
starts no goroutine and logs nothing.

### The token

One Grafana action: **`annotations:create`** on scope **`annotations:type:organization`**. A custom
role granting exactly that pair is the documented minimum. The fixed role
`fixed:annotations:writer` ("Annotations writer" in the UI) also works, but additionally grants
`annotations:write` and `annotations:delete`, which tailscale2otel never uses. Nothing here reads
dashboards, datasources or existing annotations.

Supply it via `TS2OTEL_GRAFANA_ANNOTATIONS__TOKEN` or `token_file` - never in committed YAML. In the
Helm chart a non-empty inline `config.grafana_annotations.token` moves the whole rendered config out
of the ConfigMap and into a Secret, for the same reason every other credential there does.

### Startup is fail-fast, on purpose

Once `url` is set, the process **refuses to start** unless the token can actually write. The startup
marker *is* the write probe - one real annotation rather than a synthetic one needing
`annotations:delete` to clean up. The alternative, discovering a dead token at the first real event,
means the context an operator went looking for during an incident was never there and nothing said
so. Every other failure mode is isolated: a Grafana outage, a 429 or an expired token later on is
counted on `tailscale2otel.annotation.dropped`, surfaced on `tailscale2otel.annotation.degraded`, and
can never block or fail a poll.

### What gets annotated

The rule set is closed. Each rule reads a log record the collectors already emit, and renders its
text from a per-rule **allow-list** of attribute keys - so a field added to a source record later
cannot silently ride out to Grafana - over the **`pii_filter`-redacted** view of that record, so a
category an operator suppressed from OTLP is suppressed here too.

| Category | Source | What it marks |
|---|---|---|
| `config_change` | `tailscale.config.audit` | The curated security/lifecycle subset of the configuration audit log: ACL edits, device approval and churn, key lifecycle, user role changes, DNS and tailnet settings. Uses the same vocabulary as `tailscale.config.audit.changes`, so routine node-tag churn and machine renames never appear. |
| `expiry` | `tailscale.key.expiring`, `tailscale.device.key_expiring` | An auth key or node key entering its expiry warning window - the marker that explains a device count stepping down. |
| lifecycle | this process | The startup marker (version), which doubles as the write probe. It has no toggle: disabling it would only make a deployment go silently unverified. |

Deliberately **not** annotated: `tailscale.acl.risky_rule`, `tailscale.acl.validation_issue` and
`tailscale.device.tailnet_lock_error` describe a standing posture rather than a moment, so they are
re-emitted for as long as the condition holds and would draw a picket fence across the dashboard -
they are alert material, and the repo ships alerts for them. `tailscale.network.flow` is
per-connection and would bury every real marker.

### Every annotation carries these tags

This is the contract a dashboard annotation query selects on:

```
tailscale2otel            the root selector — on every annotation
tailnet:<label>           omitted in single-tailnet mode
category:<category>       config_change | expiry | lifecycle
rule:<rule id>            the curated rule that produced it
severity:<value>          only when the source record carries one
rollup                    only on an interval rollup (a region annotation)
```

Everything identifying - device names, key descriptions, who made the change - goes in the annotation
**text**, never a tag: Grafana indexes tags, so a tag carrying an identifier grows the tag store
forever without ever being queried.

### Duplicates, restarts and volume

Each occurrence gets a dedupe key hashed from (tailnet, rule, source identity) and nothing else - no
clock, no counter - so a record re-delivered by an overlapping poll window, re-observed on the next
snapshot tick, or seen again after a restart derives the same key and is dropped. The set persists to
`state_file` and is evicted after `dedupe_retention`; **without a persistent volume a restart may
republish recent annotations once**, which is why the default puts it beside `checkpoint.file_path`.

A rolled-up category buffers its events into `rollup_interval` buckets and publishes one **region**
annotation summarizing each, rather than a marker per event. Both curated categories roll up by
default: the audit log is high-volume on a busy tailnet, and a fresh deployment finds every
currently-expiring key at once.

| Key | Default | Description |
|-----|---------|-------------|
| `grafana_annotations.url` | `""` | Grafana base URL, e.g. `https://mystack.grafana.net`. **Setting it is the opt-in**; empty disables the feature entirely. Must be a full `http(s)` URL - a schemeless `host:3000` is refused at startup rather than failing on every write forever. Set via `TS2OTEL_GRAFANA_ANNOTATIONS__URL`. |
| `grafana_annotations.token` | `""` | Grafana service-account token, needing `annotations:create` and nothing else. Set via `TS2OTEL_GRAFANA_ANNOTATIONS__TOKEN`. |
| `grafana_annotations.token_file` | `""` | Path to a file holding the token (Docker/k8s secret mount), read once at load. Value XOR file - setting both is a config error. |
| `grafana_annotations.dashboard_uid` | `""` | Confine annotations to one dashboard. Empty writes **organization** annotations, visible on every board and in Explore - which is the point of pushing them rather than deriving them on one board. Setting it is warned about at startup for that reason. |
| `grafana_annotations.timeout` | `10s` | Per-request timeout for `POST /api/annotations`. Also the total budget for the shutdown drain. |
| `grafana_annotations.max_per_minute` | `60` | Token-bucket ceiling on annotations written per process. Overage is **dropped and counted**, never delayed: a marker arriving after the moment it explains is worse than absent. Distinct from Grafana's own 429, which additionally arms a Retry-After-aware backoff. |
| `grafana_annotations.queue_size` | `512` | Hand-off buffer between the collector goroutines and the single publisher. A full queue drops and counts rather than blocking collection - the caller is a collector mid-poll. |
| `grafana_annotations.rollup_interval` | `5m` | Bucket width for rolled-up categories: one region annotation per interval per category per tailnet. |
| `grafana_annotations.dedupe_retention` | `48h` | How long a published annotation's dedupe key is remembered. Must comfortably exceed the longest source overlap window; too short republishes a still-current condition, too long grows the state file. |
| `grafana_annotations.state_file` | `""` | Where the dedupe set persists. Empty resolves to `annotations.json` beside `checkpoint.file_path`. Deliberately its own file: the window pollers rewrite the checkpoint file every tick and the startup key migration walks its keys. An unopenable path degrades to memory-only (may republish once per restart) rather than failing startup. |
| `grafana_annotations.extra_tags` | `[]` | Extra tags added to every annotation, e.g. `[env:prod]`, for overlaying these on an existing tag scheme. Comma-separated via env. |
| `grafana_annotations.categories.config_change.enabled` | `true` | Publish curated configuration-audit changes. Needs `collectors.auditlogs`; a startup warning fires if it is off. |
| `grafana_annotations.categories.config_change.rollup` | `true` | Summarize the category into one region annotation per `rollup_interval` instead of a marker per event. |
| `grafana_annotations.categories.expiry.enabled` | `true` | Publish key/device-key expiry-window entries. Needs `collectors.keys` or `collectors.devices`. |
| `grafana_annotations.categories.expiry.rollup` | `true` | Summarize the category per `rollup_interval`. |
| `grafana_annotations.categories.policy_change.enabled` | `true` | Publish ACL revision and policy-diff markers from the policy snapshot family. |
| `grafana_annotations.categories.policy_change.rollup` | `false` | Keep rare policy changes individually visible. |
| `grafana_annotations.categories.inventory.enabled` | `true` | Publish device additions, removals, and material field changes. |
| `grafana_annotations.categories.inventory.rollup` | `true` | Summarize higher-volume device churn per `rollup_interval`. |
| `grafana_annotations.categories.risk.enabled` | `true` | Publish newly observed ACL, SSH, and auto-approver risk findings. |
| `grafana_annotations.categories.risk.rollup` | `false` | Keep each newly observed risk finding individually visible. |
