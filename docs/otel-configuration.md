---
kind: guide
reader: operator
---

# OpenTelemetry configuration

Use the [application configuration](configuration.md) to control the OpenTelemetry
providers that tailscale2otel creates for the process and each tailnet. The same
providers handle delivery, acknowledgement and shutdown.

## Choose the configuration source

The `-config` flag takes tailscale2otel YAML. The exporter creates the Go SDK
providers in code. It does not load an SDK declarative document from
`OTEL_CONFIG_FILE` or `OTEL_EXPERIMENTAL_CONFIG_FILE`. Setting
`OTEL_SDK_DISABLED=true` does not stop these providers exporting. To stop OTLP
delivery, use the application's signal controls or Prometheus delivery mode.

A `TS2OTEL_` environment setting overrides the corresponding application file
setting. For example, `TS2OTEL_OTLP__ENDPOINT` replaces `otlp.endpoint`.
A signal with its own endpoint uses that destination. SDK endpoint variables
cannot override a destination that the application supplies explicitly.

## Check request compression

Use the same environment and configuration file as the running exporter.

```sh
tailscale2otel -config config.yaml -print-effective-config -print-effective-config-provenance
```

On each active OTLP signal's compression row, `value` and `provenance` describe
the application setting. Read `effective_compression` and `compression_source`
to see what the exporter will use and where that choice came from. The source
names an application key, an SDK environment variable or `sdk_default`.

A signal that inherits the common transport uses `otlp.compression`. Setting a
signal's own transport, even just its timeout, replaces that block. Set the
signal's own compression too if you need to retain an explicit setting.

When the selected compression is empty, the SDK checks the signal variable
such as `OTEL_EXPORTER_OTLP_LOGS_COMPRESSION`, then
`OTEL_EXPORTER_OTLP_COMPRESSION`. With neither set it uses `none`. Set
`none` explicitly in the selected transport to prevent inherited gzip.

## Control resource enrichment

The exporter takes a snapshot of `OTEL_RESOURCE_ATTRIBUTES` and
`OTEL_SERVICE_NAME` at startup and removes both from its process environment
before the SDK constructs providers. This prevents the SDK adding excluded
attributes back to OTLP data or Prometheus `target_info`.

Leave `resource.from_env` off to ignore the snapshot. When enabled, allowed
attributes use the budget left after `resource.attributes`. The application
retains control of service identity. Set `resource.service_namespace` explicitly
if you need it. With `pii_filter.hostnames` disabled, the hostname stays out
of the resource even when supplied in the environment. Keep credentials out
of resource attributes. Restart the process after changing the inputs.
