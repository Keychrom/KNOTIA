# KNOTIA Core — Custom Emoji Catalog

- Spec: `core/custom-emoji`
- Version: 0.3 (v0.8.73)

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

## 6. Reactions (v0.8.72)

- `POST /api/v1/posts/{id}/react` accepts a custom emoji as `:shortcode:` or a
  bare catalog shortcode. The server resolves enabled catalog entries to the
  canonical `:shortcode:` form and stores the image URL on the reaction
  (`emoji_url`), which appears in `reactions.emoji_urls` and `by_protocol`
  summaries.
- Unknown `:shortcode:` tokens, disabled catalog entries, and empty emoji
  values are rejected with `400 invalid_input`.
- `DELETE /api/v1/posts/{id}/react` matches the exact token, the resolved
  canonical form, or the colon-wrapped form of a bare shortcode, so clients
  can remove using either representation.
- Disabling or deleting a catalog entry after a reaction keeps the stored URL
  visible; the emoji remains a normal reaction record.
- Local records on delegated (remote) reactions keep the resolved URL, and
  `adapter.ReactRequest` carries `emoji_url` for plugin adapters.
- Nostr client-signed reactions send `:shortcode:` content plus a NIP-30
  `["emoji", shortcode, url]` tag.

## 7. Picker and UI (v0.8.72)

- Composer カスタム tab: search input (shortcode/category), category chips
  (すべて, each category, その他 for uncategorized), and filtered count.
- Post reaction picker: standard emoji row followed by a scrollable custom
  emoji row; selecting a custom emoji sends the `:shortcode:` reaction and
  active state reflects `viewer_emojis`.

## 8. Federation (v0.8.73)

### ActivityPub

- Outbound `Note` objects (`Create` / `Update`) include one `tag` entry per
  enabled catalog shortcode referenced in `content`:
  `{"type":"Emoji","name":":shortcode:","icon":{"url":"<absolute URL>"}}`.
  Relative `/media/...` URLs are made absolute using the instance URL.
- Outbound `EmojiReact` activities (including the inner activity of `Undo`)
  carry the same Emoji tag when the reaction resolves to an enabled catalog
  emoji. The content remains the canonical `:shortcode:` token.
- Inbound `Note` Emoji tags are stored on the post as `emoji_urls`
  (`shortcode` → URL) on both `Create` and `Update`. Remote icon URLs are
  rewritten through the local `/ap/media?url=...` media proxy.

### KNP

- Inline post objects gain `emoji_urls` (`shortcode` → absolute URL), resolved
  from the sender's enabled catalog when delivered (including quoted
  snapshots). Received posts keep the map and fill missing entries from the
  receiver's catalog.
- `EmojiReact` and `Undo` activities gain `emoji_url` next to `emoji`. It is
  part of the signed activity JSON. Receivers store it on the reaction;
  when absent, the receiver resolves the shortcode from its own catalog.

## 9. Deferred

- None for the emoji catalog; future work may add emoji packs/import-export.
