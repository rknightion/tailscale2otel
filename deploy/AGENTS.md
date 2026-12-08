# deploy

Packaging, deployment and observability assets (none compiled into the Go binary). See
`reference/grafana-delivery.md` for live Grafana delivery and `deploy/reference/dashboard-generator.md`
before editing `grafana/gen/` or `alerts/gen/`.

## Helm chart

App config lives under `values.yaml` `config:` (`TestHelmValuesCoverEveryKey` guards drift).

- Credential routing: `tailscale2otel.credentialPaths` in `templates/_helpers.tpl` is the
  authoritative list deciding ConfigMap vs Secret (`<fullname>-config`). **Add every new
  credential config key there**; `deploy/helm/tests/render-tests.sh` (`just helm-lint`) verifies no
  credential leaks into ConfigMaps/annotations/labels/args.
- Never hash secret material in pod annotations (GHSA-825f-hph6-x65w): `checksum/config` renders
  only for ConfigMap-backed configs. Use opaque `rolloutTrigger` (or Reloader) for secret rotation;
  config hot reload is parked (do not add SIGHUP/reload endpoints).
- `values.schema.json` (draft-07) and chart `README.md` are generated (`just gen-helm`); keep root
  strictness flags aligned between `just gen-helm-schema` and `.github/workflows/helm.yml`.
- **Keep chart `README.md` free of an AppVersion badge** (it breaks release-please's drift check).
  Bump `Chart.yaml` `version` on chart changes; `appVersion` belongs to release-please.
- `/var/lib/tailscale2otel` (UID/GID 65532) backs checkpoints, optional persistent flow store, and
  receiver ingress WAL; size PVCs accordingly. Unwritable checkpoint paths fall back to memory with
  WARN; unwritable flow store disables the flow view.

## Listeners, Services and profiling

- Inbound listeners (`prometheus`, `streaming`, `webhook`) default off; `admin` defaults on.
  Services are per-listener and default off (`ClusterIP`), never aggregate. Ingress/HTTPRoute apply
  to `streaming`/`webhook` only.
- Network-reachable binds without credentials fail closed (Validate for `webhook`/`streaming`, 403
  for `admin`/`prometheus`; `prometheus.auth.allow_unauthenticated` is the sole explicit escape).
  Unauthenticated network-reachable `PodMonitor`/`ServiceMonitor` fails to render.
- Profiling is opt-in: pull via admin `/debug/pprof` or push via `config.profiling.pyroscope`
  (Grafana Cloud Profiles requires `basic_auth_user` = profiles instance ID).

## Release and publish

- `release-please.yml` cuts releases/tags via OpenBao-brokered GitHub App tokens; never tag by hand.
- `publish` and `edge` call `publish.yml` (multi-arch image + OCI chart); keep `if: always()` on
  `edge` and `verify-release`.
- `.goreleaser.yaml` deliberately has no docker pipeline (only `publish`/`edge` build images).
