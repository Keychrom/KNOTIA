# KNOTIA Core — Timeline Views

- Spec: `core/timeline-views`
- Version: 0.1 (draft)

## 1. Multi-protocol timeline filter

`GET /api/v1/timeline` accepts either:

- `protocol=<protocol>` — single protocol filter (existing behavior), or
- `protocols=<p1>,<p2>,…` — comma-separated list of protocols to include.

Both are optional; empty filters return all protocols. Values are
case-insensitive, trimmed, deduplicated and validated against known protocols
(plus registered plugin protocols). Unknown protocols return `400
invalid_input`. `protocols` takes precedence when both are present. The filter
applies to `scope=home|local|global` and the response is truncated to `limit`
(default 50, max 200) after filtering.

## 2. Saved custom federation tabs

Authenticated accounts can save named views of the federation timeline:

```json
{
  "id": "urn:knotia:view:…",
  "account_id": "urn:knotia:user:…",
  "name": "Tech Mix",
  "protocols": ["nostr", "activitypub", "rss"],
  "created_at": "2026-12-22T12:00:00Z"
}
```

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/timeline/views` | List the caller's saved views (creation order) |
| `POST` | `/api/v1/timeline/views` | Create a view: `{ "name": "…", "protocols": ["knotia", "activitypub", …] }` |
| `PATCH` | `/api/v1/timeline/views/{id}` | Update `name` and/or `protocols` of a view owned by the caller (`200 { "view": … }`; `404` for other accounts) |
| `POST` | `/api/v1/timeline/views/reorder` | Replace the caller's tab order: `{ "ids": [ … ] }` must list every saved view exactly once |
| `DELETE` | `/api/v1/timeline/views/{id}` | Delete a view owned by the caller (`204`; `404` otherwise) |

Rules:

- `name`: required, trimmed, 1–40 characters; duplicate names for the same
  account are rejected case-insensitively with `409 conflict`.
- `protocols`: at least one; allowed values are `knotia`, `activitypub`,
  `nostr`, `atproto`, `rss`, `atom` (deduplicated, preserving request order).
- Maximum 20 saved views per account.
- Views are private to the owning account and persisted in the state snapshot
  (`timeline_views`).

## 3. Web UI

The home header shows a `+` button next to the refresh button. It opens a
dialog to enter a tab name and select protocols. Saved tabs appear in the scope
tab bar after ホーム / ローカル / 連合, load `GET
/api/v1/timeline?scope=global&protocols=…` when selected, and can be removed
with the `×` button next to the tab.

A manage button (gear icon) in the home header opens a manager dialog listing
all saved tabs with up/down reorder buttons, an edit button (reuses the name /
protocol dialog in edit mode) and delete. Reordering sends the complete `ids`
list to `POST /api/v1/timeline/views/reorder`; partial updates use `PATCH`.

Implementation: `server/model/timeline_view.go`,
`server/store/timeline_views.go`, `server/api/timeline_views.go`,
`server/api/server.go` (`handleTimeline`), Web UI `+page.svelte`.
