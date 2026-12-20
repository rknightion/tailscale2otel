# Public address changes in device posture

An opt-in fleet counter is feasible if the collector removes the address before processing
posture details. This is a [synthetic prototype](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/devices/public_address_test.go).
The exporter has no public address change counter or setting today.

## What you can observe

Tailscale documents [`ip:publicAddress` as a geolocation attribute](https://tailscale.com/docs/features/device-posture/postures-and-attributes)
on Standard, Premium and Enterprise plans. It describes the IPv4 or IPv6 address a device uses
to reach the control plane. Shared NAT can hide a move or change the address for many devices
at once. IPv6 address rotation can produce a change on a stationary device. Polling misses
intermediate changes and cannot establish when a device moved.

The [Tailscale API schema](https://api.tailscale.com/api/v2?outputOpenapiSchema=true) specifies
`devices:core:read` for listing devices and `devices:posture_attributes:read` for
`GET /device/{deviceId}/attributes`. The latter returns an open map of posture attributes.
The [API client](https://github.com/rknightion/tailscale2otel/blob/main/internal/tsapi/devices.go) passes it through to the
[devices collector](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/devices/devices.go). With
`collectors.devices.collect_posture` enabled, the collector already requests this map once
per attempted device. Reusing successful reads adds no requests. The schema permits a
string value but does not guarantee this key for every visible device. The prototype uses
synthetic values. Live coverage, freshness and Headscale support remain unverified.

## Check privacy before enabling posture collection

Posture collection defaults to off. If you enable it, the default `attribute_namespaces`
includes `ip`. Both that namespace and the wildcard can promote the address to the
`value` label of `tailscale.device.attribute.info`. A limit on distinct values still allows
some addresses through. The posture log can also include the full map in
`tailscale.device.posture.details`.

Set `pii_filter.free_text_details` to false to remove both fields across these outputs.
This also removes unrelated free text. To avoid promoting the key, exclude `ip` and the
wildcard from `attribute_namespaces`. Turning off posture logs alone leaves metric promotion
in place. Even with logging off, the collector retains a plaintext signature of the full
posture map in memory to track changes.

## Proposed counting rule

Strip the key and its expiry from each successful response before building the posture
signature, details, expiry signals or promoted attributes. Keep other keys such as
`ip:country` subject to the existing filters. Resolve any exact-match compliance checks
on the removed key explicitly before rollout to avoid reporting false failures.

Parse a single address, reject zones and normalise IPv4-mapped IPv6 to IPv4. Compare
[HMAC-SHA256](https://pkg.go.dev/crypto/hmac) values over the binary address with a fresh
random key per collector lifetime. Keep one digest per currently observed device in memory.
Never persist or export the address, digest or key. A plain hash would allow guessing from
a small address space.

Count a device only when both this poll and the preceding poll produced valid values
for its ID. Replace the baseline each poll. Missing, invalid, failed or unattempted reads
and devices that disappear break continuity. A failed inventory clears all comparisons.
First sight, restart and the first valid read after a gap establish a baseline.

Use two [OpenTelemetry instruments](https://opentelemetry.io/docs/specs/otel/metrics/api/)
over OTLP with no device or address labels. Increment a monotonic counter once per changed
device. Set a gauge to the number of comparable devices on each successful inventory,
including zero. In Grafana, show the counter increase alongside coverage and scrape health.
Zero comparable devices means you cannot infer stability. Even fleet counts can reveal
activity in a small tailnet.

The synthetic sequence expects two comparisons and zero changes for equivalent spellings,
then two changes when both devices rotate. A failed read leaves only the other device
comparable. Separate controls exercise the existing detail log and wildcard metric with
free text allowed and filtered.

Keep individual events out of scope. If you need a filtered event later, emit at most one
opt-in summary per changed poll with only the two counts and a fixed body. Apply the
existing log controls and omit device identity and free text.
