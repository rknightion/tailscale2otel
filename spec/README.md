# Vendored Tailscale OpenAPI spec

`tailscale-api.json` is a vendored copy of the **published Tailscale OpenAPI schema**, committed as
the **baseline** the API-drift CI diffs the live spec against, and as the input the schema-driven
decode-fuzz lane reads. It is also a convenient, LLM-readable reference for the API surface.

- **Source:** `https://api.tailscale.com/api/v2?outputOpenapiSchema=true` (YAML).
- **Vendored format:** JSON only. The drift parser (`internal/oas`) is stdlib-only and parses JSON;
  convert the live endpoint's YAML with `yq` before vendoring. Committing YAML too would either pull a
  third-party YAML parser into that leaf package or risk a second out-of-sync copy.
- **Do not hand-edit.** Refresh by re-fetching upstream:

  ```sh
  (
    set -eu
    upstream=
    converted=
    trap 'rm -f "$upstream" "$converted"' 0
    trap 'exit 1' HUP INT TERM
    upstream=$(mktemp)
    converted=$(mktemp spec/.tailscale-api.json.XXXXXX)
    curl --max-time 90 -fsSL "https://api.tailscale.com/api/v2?outputOpenapiSchema=true" -o "$upstream"
    yq -o=json '.' "$upstream" > "$converted"
    mv -f "$converted" spec/tailscale-api.json
  )
  ```

  Run from the repository root with Mike Farah's `yq`. The subshell stops on download or
  conversion failure and cleans up both temporary files, leaving the baseline untouched. The
  converted JSON is created beside the baseline so the final rename replaces it atomically.

  Refreshing is how you acknowledge a detected drift — re-vendor, then update any decoders/manifest
  the change affects.

Consumed by: `internal/oas` + `internal/tsapi/contract` tests (read it directly), and
`.github/workflows/api-drift.yml` (the drift tool's `-old` baseline).

## Tailscale changelog review

The [changelog review workflow](../.github/workflows/changelog-review.yml) runs on the fifth of
each month. It reports unreviewed keyword matches and up to five unmatched entries. The catch-up
batch starts with the oldest publication dates so newer releases cannot displace the backlog.
The report shows the batch size and total awaiting catch-up. Each feed GUID appears once per
report. The workflow uses one open tracking issue for the queue.

Review the existing signals, dashboards and alerts for each candidate. Record the decision and
coverage gaps under its GUID in [the review ledger](changelog-reviewed.json). Include negative
decisions and put related repository issue numbers in `follow_up_issues`. Once a verdict is
recorded, the entry leaves the monthly queue and makes room for the next one. The reporting
command leaves the ledger untouched.

Use a separate read-only run to sample entries marked `pre-baseline`. Review a small batch
and replace those placeholders with individual verdicts as you go. The monthly run excludes
the archive. From the repository root, run the following commands. For a saved RSS file, add
`--feed` with its local path. Set `--catch-up-limit 0` to check keyword matches alone.

```sh
uv run --locked python scripts/review_changelog.py
uv run --locked python scripts/review_changelog.py --sample-pre-baseline 3
```

Exit 3 means that the report contains candidates, exit 0 means that the selected queue is empty,
and exit 2 means that the command could not read the feed or ledger or received invalid arguments.
