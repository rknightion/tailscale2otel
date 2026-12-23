---
description: Query parameters, pagination and response fields of the flow view's JSON endpoint, /api/flows.json.
kind: reference
reader: integrator
---

# Flow view JSON API

The admin server serves the data behind the [flow view](../flow-view.md) at `/api/flows.json`. This page
lists its parameters, pagination and response fields. To download the same window as a file, see
[exporting CSV and JSON](../flow-view.md#exporting-csv-and-json).

The endpoint is a supported read-only API, behind the same auth as the rest of the admin server. The
response carries a top-level `schema_version` integer and is a
published, versioned contract - see [`docs/api/compatibility.md`](compatibility.md).

## Parameters

| Parameter | Default | Meaning |
|---|---|---|
| `window` | `1h` | Lookback span. Clamped to `[1m, flows.retention]`. |
| `end` | now | Right-hand edge of the window, RFC3339. Clamped to what is retained. |
| `top` | `20` | Length of each ranked list. Capped at 200. |
| `recent` | `200` | Raw connections returned. Capped at 1000; `0` omits them. |
| `tailnet` | first | Which tailnet to report on. An unknown name is a 404, never another tailnet's data. |
| `device` | - | Substring, case-insensitive, matched against either endpoint's node name. |
| `addr` | - | Substring, case-insensitive, matched against either endpoint's address. |
| `service` | - | Substring, case-insensitive, matched against the destination service. |
| `identity` | - | Substring, case-insensitive, matched against either endpoint's user or tags. |
| `type` | - | Exact: `virtual`, `subnet`, `exit` or `physical`. |
| `verdict` | - | Exact: `permitted`, `no_rule` or `undetermined`. |
| `path` | - | Exact: `direct` or `derp`. |
| `cursor` | - | Opaque page token from a previous response's `next_cursor`. |

## Filtering and pagination

The seven filter parameters run **server-side against the whole retained connection ring**, not
against the page a request happened to return. Before #296 the browser filtered only the rows the
API had already sent, so a connection matching your search but sitting outside the returned tail was
invisible - and the page gave no sign of it. Filters combine with AND, and apply to `recent` only;
the ranked aggregates always describe the unfiltered window.

Each filter value is capped at 128 bytes. A longer one is rejected with `400 Bad Request` naming the
parameter rather than being truncated: a truncated filter matches **more** than you asked for, and
would read as an answer.

Pagination uses `next_cursor`, an opaque token - pass it back as `cursor` for the next page of
matching rows. An absent, malformed or unrecognized cursor is treated as "start from the newest"
rather than an error, so a token held across a restart degrades to a fresh view instead of breaking
it. Do not parse it; its contents are not a stable interface.

Four counters describe what you are looking at, and they are not interchangeable:

| Field | Meaning |
|---|---|
| `recent_matched` | Rows in the window satisfying the filter, ignoring pagination. |
| `recent_returned` | Rows in **this** response. |
| `recent_retained` | Rows the ring currently holds, ignoring both window and filter. |
| `recent_truncated` | The ring is at capacity, so a matching connection older than the oldest row shown may already have been evicted. |

`recent_truncated` is the one that matters when a search comes back empty: it distinguishes "nothing
matched" from "the ring no longer goes back that far".

Alongside the ranked lists, `result` carries `tag_matrix`, `user_matrix` and `os_matrix` - each an
array of `{src, dst, counts}` cells ranked by bytes and capped at 400. Entries in `recent` carry the
endpoint identity (`src_user`, `src_tags`, `src_os` and their `dst_` counterparts) as well as the raw
addresses, plus that connection's own `verdict`, `reversed` and `rule`, and - on underlay connections
only - its `path` and `derp_region`.

`result.ports` is `{port, transport, service, counts}` per destination endpoint, from the **overlay**
traffic types only - a physical entry's port is a WireGuard underlay port, or a DERP region ID on a
relayed path, and neither is a service. A [portless protocol](../flow-view.md#protocols-with-no-ports) contributes
nothing either, having no port to report. Its counts therefore sum to less than `result.totals`.
Entries are ranked by total bytes, highest first. Ties are ordered by port, transport and service,
in that order, using ascending string order before the `top` limit is applied.

Path quality is three more fields on `result`:

| Field | Contents |
|---|---|
| `result.paths` | Connection counts per path: `direct_ipv4`, `direct_ipv6`, `derp`. Empty when the window held no underlay traffic. |
| `result.derp_regions` | `{label, counts}` per DERP **region ID**, for the relayed share only. |
| `result.peer_paths` | `{peer, direct, relayed}` per peer, ranked with the relayed ones first. `direct` folds both IP families. |

```console
$ # Which peers are being relayed, and how much of their traffic.
$ curl -sH "Authorization: Bearer $TOKEN" \
    'http://127.0.0.1:9091/api/flows.json?window=6h&recent=0' \
  | jq -r '.result.peer_paths[] | select(.relayed.flows > 0)
           | "\(.peer)  \(.relayed.flows)/\(.relayed.flows + .direct.flows) conns relayed"'
```

Policy reconciliation spans two places. `result` carries what the policy *said* about the window:

| Field | Contents |
|---|---|
| `result.verdicts` | Connection counts per verdict: `permitted`, `permitted_reverse`, `no_rule`, `undetermined`. Empty when no policy was in force - which is **not** the same as everything being permitted. |
| `result.unexplained` | `{src, dst, transport, port, counts}` relationships nothing explained, ranked by bytes. |
| `result.rules` | `{rule, counts}` per rule index that permitted something. Complete and unranked, so subtracting it from `policy.rules` gives the rules that permitted nothing. |

and `policy` carries what the policy *is*: `available`, an optional compile `error`, and `rules` as
`{index, kind, source}` in document order. `index` is the key `result.rules` joins on.

If a policy fails to compile, `policy.error` reports the failure and the last successfully compiled
policy remains in use, so `available` can still be true while the policy is stale. The error clears
when a valid policy compiles or the last valid document is received again.

```console
$ # Relationships the policy does not explain, busiest first.
$ curl -sH "Authorization: Bearer $TOKEN" \
    'http://127.0.0.1:9091/api/flows.json?window=6h&recent=0' \
  | jq -r '.result.unexplained[] | "\(.src) -> \(.dst)  \(.transport)/\(.port // "-")  \(.counts.flows) conns"'

$ # Rules that permitted nothing in the window.
$ curl -sH "Authorization: Bearer $TOKEN" \
    'http://127.0.0.1:9091/api/flows.json?window=6h&recent=0' \
  | jq -r '[.result.rules[].rule] as $used | .policy.rules[] | select(.index | IN($used[]) | not) | .source'
```

```console
$ curl -sH "Authorization: Bearer $TOKEN" \
    'http://127.0.0.1:9091/api/flows.json?window=15m&top=5&recent=0' | jq '.result.totals'

$ # Which tags talk to which, busiest first.
$ curl -sH "Authorization: Bearer $TOKEN" \
    'http://127.0.0.1:9091/api/flows.json?window=6h&recent=0' \
  | jq -r '.result.tag_matrix[] | "\(.src) -> \(.dst)  \(.counts.tx_bytes + .counts.rx_bytes)"'
```
