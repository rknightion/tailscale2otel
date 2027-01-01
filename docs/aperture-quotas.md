---
kind: guide
reader: operator
---

# Aperture quota health

Set `aperture.quotas_url` to the HTTPS URL for an Aperture gateway's quota endpoint.
The exporter needs tailnet connectivity and an identity that the gateway permits to read the quota inventory.
Aperture documents this as an admin operation. See
[Check quota status using the API](https://tailscale.com/docs/aperture/how-to/check-and-refill-budgets#check-quota-status-using-the-api).

```yaml
aperture:
  quotas_url: https://gateway.example.com/api/quotas
```

With Helm, place this block under `config`. Leave the URL empty to disable polling.
Quota polling runs independently of the completion webhook and needs no webhook token.
The collector makes one direct HTTPS GET per minute with a ten-second timeout and a 1 MiB response limit.
It uses the normal system TLS trust store and the source network identity, with no redirects or credentials in the URL.

The balance-band gauge counts depleted buckets at zero or below, low buckets below 20% of capacity, healthy buckets at or above 20% and unknown buckets with missing balances or non-positive or missing capacity.
A separate gauge counts paused buckets across all bands.
A bucket can be paused and counted in a balance band at the same time.
This poll emits no bucket names, model names or balances.

A successful empty list reports zero in every band and zero paused.
A failed read clears the quota snapshot and records the failure under the `aperturequota` scrape.
Use that scrape's success and freshness alongside quota numbers.
An HTTP 403 means the gateway denied the exporter's identity.
Check connectivity and the gateway's access policy before enabling this feature.

## Balances by bucket

The [completion webhook](configuration.md#aperture-asynchronous-ai-request-completions) can report balances without this poll.
Add `quotas` to the hook's `send` list.
`tailscale.aperture.quota.remaining` and `tailscale.aperture.quota.capacity` then hold the latest state of each bucket in US dollars, labelled with `tailscale.aperture.quota.name`.

A call reports only the buckets that applied to it, so a balance can be as old as the bucket's last call.
A refill shows on the next call.
The exporter keeps up to 256 buckets until it restarts and ignores new ones after that.

A bucket name can contain an email address or a node ID.
Setting `pii_filter.emails` or `pii_filter.node_ids` to `false` removes both gauges.
