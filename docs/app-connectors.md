---
kind: explanation
reader: user
---

# App connector candidate coverage

The Tailscale ACL collector reads app connector entries from the
`tailscale.com/app-connectors` capability in `nodeAttrs`. It joins each entry's
connector tags to devices in the same tailnet's latest successful inventory.
Enable the ACL and device collectors for full coverage. Both use their existing
API reads and permissions.

In Grafana, open **Tailnet → Policy & configuration → Access & ACL**.
The **App connector coverage by online candidates** panel counts individual
policy entries. A device carrying
several of the entry's tags counts once for that entry. Shared-in devices are
excluded.

| Online candidates | Meaning |
| --- | --- |
| `none` | The inventory shows no matching device with a control-plane connection. |
| `one` | Exactly one matching device is connected to the control plane. |
| `multiple` | At least two distinct matching devices are connected to the control plane. |
| `unknown` | Candidate coverage could not be established from the policy and inventory. |

The inventory must be within two device polling intervals and any configured
device-cache staleness limit. Before the first device poll, after a failed poll,
or after its freshness expires, the collector puts every configured entry in
`unknown`. It also uses `unknown` when a connector uses an unresolved selector
or missing connection status could change its category. A failed policy read
leaves no sample to classify. The collector publishes a new sample on each
successful ACL poll.

The counts describe candidate devices. To verify that a client can use a
connector, check DNS resolution and application reachability from that client.
The metric carries only the coverage category and normal tailnet scope. It
does not export app names, connector tags, device identities or domains.

[Tailscale app connector policy](https://tailscale.com/docs/features/app-connectors/how-to/setup) ·
[Tailscale route verification](https://tailscale.com/docs/features/route-selection#verify-route-selection)
