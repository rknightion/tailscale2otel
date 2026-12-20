# Reviewing new Tailscale response fields

Open the **API drift** job summary to see which existing GET operations gained JSON
properties in the [published schema](https://api.tailscale.com/api/v2?outputOpenapiSchema=true).
The summary groups a shared field once and lists each operation and full response path.
For example, `VIPServiceInfo.id` can appear at both `getService.id` and
`listServices.vipServices[].id`. The marker `[]` means an array element and `{}` means a
typed map value. For example, `splitDNS{}[].address` describes a resolver address
without naming any domain.

To replay a comparison, give the built classifier two JSON documents.

```sh
apidrift -additions -old spec/tailscale-api.json -new live.json
```

Use `-format json` for an array of field names and read paths. Review whether each field
would help operators and check privacy and cardinality before adding telemetry.
An addition alone returns zero and opens no issue. Invalid JSON or a document with
no modelled GETs returns 2.

The summary uses the parser's selected success response and follows local schema
references within its depth and cycle limits. Request bodies, enum changes and
new operations fall outside this comparison. The regular compatibility check still
reports changes on consumed operations, including breaking removals. The separate
operation inventory covers new endpoints.
