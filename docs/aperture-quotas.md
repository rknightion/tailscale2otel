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
The collector emits no bucket names, model names or balances.

A successful empty list reports zero in every band and zero paused.
A failed read clears the quota snapshot and records the failure under the `aperturequota` scrape.
Use that scrape's success and freshness alongside quota numbers.
An HTTP 403 means the gateway denied the exporter's identity.
Check connectivity and the gateway's access policy before enabling this feature.
