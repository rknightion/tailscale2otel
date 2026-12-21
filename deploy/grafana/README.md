# tailscale2otel Grafana dashboards

Both dashboards use the Grafana 13+ v2 schema. The [operator guide](../../docs/dashboards.md)
covers navigation, data sources and importing the generated files.

- [Tailnet](tailscale2otel-tailnet.json) covers devices, traffic, security, policy and
  [Aperture usage](../../docs/dashboards.md#aperture-usage-and-gateway-health).
- [Exporter health](tailscale2otel-health.json) covers the telemetry pipeline, runtime,
  cost and Aperture diagnostics. The [Infrastructure preflight](../../docs/dashboards.md#infrastructure-preflight)
  lists the external scrape and probe jobs that make the Infrastructure tab visible.

## Generate and preview

Edit the layout in [gen/dashboards.py](gen/dashboards.py) and panels in [gen/tabs](gen/tabs).
Run `just gen-dashboards` from the repository root to regenerate both JSON files and the
alert rules that resolve panels by title.

Use the dashboard key and tab title together for a focused preview. Both dashboards have
an Aperture tab. From the repository root, preview the usage panels with the following command.

```sh
uv run --locked python deploy/grafana/gen/build.py --dashboard tailnet --tab Aperture --out /tmp/tailnet-aperture.json
```

## Publishing and importing

This repository publishes both dashboards through `.github/workflows/grafana-sync.yml` into
the Grafana GitSync source. Direct API pushes with `gcx` can be overwritten at the next sync.
Use the workflow to publish repository changes.

```sh
gh workflow run grafana-sync.yml
```

For your own deployment, follow the [import instructions](../../docs/dashboards.md#importing).
