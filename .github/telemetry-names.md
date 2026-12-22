# Names for telemetry and configuration

The words and names every exporter uses, so that one dashboard and one alert work for all of them. The
Weaver registry in [rknightion/.github](https://github.com/rknightion/.github/tree/main/telemetry/registry)
defines the shared names. Import them and generate constants from it, as its
[guide](https://github.com/rknightion/.github/blob/main/docs/weaver-go/README.md#shared-exporter-names)
shows, instead of typing them.

## Words

| Word | Meaning |
| --- | --- |
| collector | A unit inside the exporter that fetches one area, such as devices or audit logs. |
| collection | One run of a collector, from start to finish. |
| poll | One round of calls to a vendor's API. A collection can need several. |
| scrape | Prometheus reading `/metrics`. Never use it for calls to a vendor. |
| export | Sending telemetry out, for example over OTLP. |

## What an exporter reports about itself

| Meaning | Name | Instrument, unit | In Prometheus |
| --- | --- | --- | --- |
| When a collector last succeeded | `io.m7kni.exporter.collector.last_success.timestamp` | gauge, `s` | `io_m7kni_exporter_collector_last_success_timestamp_seconds` |
| How long a collection took | `io.m7kni.exporter.collector.duration` | histogram, `s` | `io_m7kni_exporter_collector_duration_seconds` |
| Errors a collector met | `io.m7kni.exporter.collector.errors` | counter, `{error}` | `io_m7kni_exporter_collector_errors_total` |
| Which collector, on all three | attribute `io.m7kni.exporter.collector.name` | | `io_m7kni_exporter_collector_name` |

- Record the duration of every collection. Add `error.type` only when it failed. The number of failed
  collections is the count of the duration points that carry `error.type`.
- `errors` also counts errors that did not fail the whole collection. It always carries `error.type`.
- Report no `last_success.timestamp` until the first success. A collection that finds nothing new is a
  success.
- For delivery to the backend use OpenTelemetry's own `otel.sdk.exporter.*` metrics. They are still in
  development, so take them from the semantic conventions version pinned in `telemetry/registry/manifest.yaml`.

## Choosing any other name

1. Use an [OpenTelemetry convention](https://opentelemetry.io/docs/specs/semconv/) if there is one.
2. Start a metric about a vendor's product with that product's system name, such as `tailscale`.
3. Leave the exporter's own name out, because `service.name` already carries it.
4. Leave out units and `total`. Prometheus adds them.
5. If several exporters would report the same thing about themselves, add it to the shared registry.
   Never add a name of your own under `io.m7kni` or an OpenTelemetry namespace.

## Configuration keys

New keys use `log.level` for the exporter's own log level and `admin.listen` for the address of its health
and status endpoints.

## Renaming

- A published metric may be renamed. The same pull request updates the reference dashboards and alerts,
  and its title marks the break with `!`.
- A configuration key is renamed only with a period in which the old and the new key both work.
