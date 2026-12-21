# Public address changes in device posture

Enable both settings to count devices whose public address changes between polls.

```yaml
collectors:
  devices:
    collect_posture: true
    public_address_changes: true
```

Both default to false. Restart after changing either setting. Enabling posture collection
adds one request per attempted device. Counting changes reuses those responses.

In Grafana, open **Devices** and look for **Public address comparisons** under posture.
Read the increase in `tailscale.devices.public_address.changes` alongside the latest
`tailscale.devices.public_address.comparable` gauge and scrape health. Each device can
contribute at most one change per poll. Zero comparable devices tells you nothing about
stability. Both instruments are fleet totals with no device or address labels. Even these
counts can reveal activity in a small tailnet.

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
string value but does not guarantee this key for every visible device. Live coverage,
freshness and Headscale support remain unverified.

## Privacy and upgrades

The collector always removes `ip:publicAddress` and its expiry before building posture
signatures, details, expiry signals or attribute metrics. This applies even when free text
is allowed and the namespace list includes `ip` or `*`. Other keys such as `ip:country`
still follow the configured filters. Remove any `posture_compliance_checks` entry that
targets `ip:publicAddress` before upgrading. Configuration validation rejects that key.

An address change alone produces no device event. Existing posture logging settings still
apply, including first observations and `posture_log_mode: always`.

## What counts as a change

The collector accepts one IPv4 or IPv6 address without a zone and treats IPv4-mapped IPv6
as IPv4. It compares [HMAC-SHA256](https://pkg.go.dev/crypto/hmac) digests of the binary
address using a random key for the collector lifetime. It keeps one digest per observed
device in memory. Neither the address nor the digest or key is stored on disk or exported
by this feature.

Count a device only when both this poll and the preceding poll produced valid values
for its ID. Replace the baseline each poll. Missing, invalid, failed or unattempted reads
and devices that disappear break continuity. A failed inventory clears all comparisons.
First sight, restart and the first valid read after a gap establish a baseline.
