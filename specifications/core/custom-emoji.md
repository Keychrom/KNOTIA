# KNOTIA Core — Custom Emoji Catalog

- Spec: `core/custom-emoji`
- Version: 0.1 (v0.8.71)

KNOTIA instances can maintain a shared catalog of custom emoji. Users write
`:shortcode:` in posts and previews; enabled catalog entries (plus a user's
browser-local emoji) are rendered as inline images.

## 1. Model

- `CustomEmoji`: `shortcode`, `url`, `category` (optional), `enabled`,
  `created_at`, `updated_at`.
- Shortcodes are normalized to lowercase, with leading/trailing `:` removed,
  and must match `^[a-z0-9_+-]{1,32}$`.
- `url` must be an `http`/`https` URL (no fragment, max 2048 characters) or an
  uploaded `/media/<id>` URL referring to existing media owned by the store.
- `category`: optional, trimmed, max 40 characters.
- Maximum 500 catalog entries per instance. Entries persist in the state
  snapshot (`custom_emojis`).

## 2. Public API

### `GET /api/v1/emojis`

- Public, no authentication. Returns enabled entries only, sorted by category
  (categorized entries first, alphabetically) then shortcode.
- Response: `{ "emojis": [{ "shortcode", "url", "category"? }], "count": n }`
- `Cache-Control: no-store` (admin changes should be visible on the next
  client fetch without stale browser caching).

## 3. Admin API

Reads require scope `settings.read`; mutations require `settings.write`.
Secrets are not involved.

| Method | Path | Body | Response |
| --- | --- | --- | --- |
| `GET` | `/api/v1/admin/emojis` | — | `{ emojis: [CustomEmojiView], count, enabled, categories, limit }` |
| `POST` | `/api/v1/admin/emojis` | `{ shortcode, url, category?, enabled? }` | `201 { emoji }` |
| `PATCH` | `/api/v1/admin/emojis/{shortcode}` | `{ url?, category?, enabled? }` | `{ emoji }` |
| `DELETE` | `/api/v1/admin/emojis/{shortcode}` | — | `204` |

- `enabled` defaults to `true` on creation.
- Invalid shortcode/URL/category returns `400 invalid_input`; unknown media in
  `/media/<id>` returns `400 invalid_input`; duplicate shortcode returns
  `409 conflict`; missing shortcode returns `404 not_found`.
- Audit actions: `emojis.create`, `emojis.update`, `emojis.delete`.
- Mutations publish an SSE `refresh` event with topic `emojis`.

## 4. Rendering

- Web clients fetch `GET /api/v1/emojis` at startup and keep a merged list of
  server entries first, then browser-local `knotia-custom-emojis`, deduped by
  shortcode with server precedence.
- Post bodies, quoted posts, quoted composer previews and the composer preview
  replace `:<shortcode>:` tokens with inline images (`class="inline-emoji"` or
  `preview-emoji`). Text is HTML-escaped first; image URLs are limited to
  `http(s)://` or `/media/`.
- Posts continue to store plain `:shortcode:` text. Removing/disabling an
  emoji leaves the token as plain text in existing posts.
- The composer emoji picker's カスタム tab lists the merged catalog. The
  browser-local settings section remains for per-browser emojis.

## 5. Admin console

- Admin console → カスタム絵文字 tab (visible with `settings.read`): summary
  tiles (total, enabled, categories, limit), create card (shortcode, category,
  image URL or file upload, enabled), search box, and entry cards with preview,
  badges, URL, enable/disable, inline edit (URL/category/enabled) and delete.
- File uploads reuse `POST /api/v1/media` and fill the URL field with the
  returned `/media/...` URL.

## 6. Deferred

- Federation distribution (ActivityPub Emoji tags, Nostr NIP-30, KNP) and
  custom emoji reactions are planned for later releases.
