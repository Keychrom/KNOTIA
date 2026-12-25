# KNOTIA Core — Saved Searches

- Spec: `core/saved-searches`
- Version: 0.1 (draft)

## 1. Model

```json
{
  "id": "urn:knotia:search:…",
  "account_id": "urn:knotia:user:…",
  "query": "golang",
  "created_at": "2026-12-25T12:00:00Z"
}
```

## 2. API (auth required)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/saved-searches` | `{ "searches": [ … ], "count": n }`, newest first |
| `POST` | `/api/v1/saved-searches` | `{ "query": "…" }`: query 1–200 characters; duplicate queries (case-insensitive, trimmed) return `200 { "search", "created": false }`; new ones return `201` |
| `DELETE` | `/api/v1/saved-searches/{id}` | Delete an owned saved search (`204`; other accounts `404`) |

Maximum 50 saved searches per account. Records are private to the owner and
persisted in the state snapshot (`saved_searches`).

## 3. Web UI

The search view shows saved-query chips below the search box: clicking a chip
runs the search, `×` deletes it. While a non-empty query is present, 「この検索を保存」
stores it.

Implementation: `server/model/saved_search.go`,
`server/store/saved_searches.go`, `server/api/saved_searches.go`, Web UI
`+page.svelte`.

## Saved searches with advanced operators (v0.8.68)

- Saved queries may contain search operators recognized by `GET /api/v1/search`
  (`from:`, `has:`, `is:`, `since:`, `until:`, `protocol:`, `sort:`,
  `-exclude`, quoted phrases). The web UI's 「この検索を保存」 serializes
  active filter-panel values into this query string (up to the 200-character
  saved-search limit).
- Applying a saved search clears the filter panel and runs the saved query
  string, so the server parses the operators and returns the same results.
  See `core/search.md`.
