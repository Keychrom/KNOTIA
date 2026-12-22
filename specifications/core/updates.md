# KNOTIA Core — Release Notes & Versioning

- Spec: `core/updates`
- Version: 0.1 (draft)

## 1. Versioning

Starting with **v0.8.1**, user-facing KNOTIA releases increment the patch
version on every update: `0.8.1`, `0.8.2`, `0.8.3`, … The running version is
declared in `server/release/release.go` (`CurrentVersion`) and advertised by:

- `GET /healthz` → `{ "version": "0.8.1", … }`
- `GET /api/v1/capabilities` → `{ "version": "0.8.1", "capabilities": […] }`
- `GET /api/v1/updates` → `{ "version": "0.8.1", … }`

## 2. Release notes files

Each update ships one embedded JSON file at
`server/release/releases/<version>.json`:

```json
{
  "version": "0.8.1",
  "released_at": "2026-12-23T12:00:00+09:00",
  "title": "…",
  "summary": "…",
  "sections": [
    { "title": "追加", "items": ["…"] },
    { "title": "変更", "items": ["…"] }
  ]
}
```

Rules:

- The file name must be `<version>.json` and match the `version` field.
- `version` is `MAJOR.MINOR.PATCH` with an optional `-prerelease` / `+build`
  suffix.
- `released_at` (RFC 3339), `title` and at least one section with at least one
  item are required.
- Releases are returned newest version first.
- Cutting a release: add the JSON file, bump `CurrentVersion`, rebuild.

## 3. HTTP API

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/updates` | Public release list: `version` (current), `count`, `latest`, `updates` (newest first) |
| `GET` | `/api/v1/updates/{version}` | Public single release (dedicated page data); unknown version → `404 not_found` |

## 4. Web pages

- `/updates` — 更新履歴 list. Rows show `KNOTIA <version> · <date>`, expand on
  click, and expose a link icon to the version's dedicated page.
- `/updates/<version>` — dedicated page for one update, with title, date,
  summary and categorized sections.
- The right sidebar shows an お知らせ card with the latest version and a link
  to 更新履歴. Both pages are client-routed by the single-page web client; the
  Go server serves `index.html` for `/updates…` so direct links work.
- Deep links are restored after login, and browser back/forward updates the
  view (`popstate`).

Implementation: `server/release/`, `server/api/updates.go`,
`web/src/routes/+page.svelte`.
