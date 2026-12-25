# KNOTIA Core — Spam & Abuse Protection

- Spec: `core/spam-protection`
- Version: 0.1 (v0.8.84)

KNOTIA includes lightweight, instance-configurable spam protections applied to
new local posts, replies and draft publishing. All checks are local; nothing is
federated or reported to other instances.

## 1. Settings

| Key | Env | Default | Range | Description |
| --- | --- | --- | --- | --- |
| `post_rate_limit_per_hour` | `KNOTIA_POST_RATE_LIMIT_HOUR` | `60` | `0`–`10000` | Maximum posts + replies per account in a sliding one-hour window. `0` disables the check. |
| `duplicate_post_window_minutes` | `KNOTIA_DUPLICATE_POST_WINDOW_MINUTES` | `10` | `0`–`1440` | Window in which an identical post/reply is rejected. `0` disables the check. |
| `new_account_link_days` | `KNOTIA_NEW_ACCOUNT_LINK_DAYS` | `0` | `0`–`365` | Accounts younger than this many days cannot include links in posts/replies. `0` disables the check. |

All three are runtime integer settings under the admin settings group
**スパム対策**. Changes apply immediately and are persisted in the settings
store. Invalid, negative, non-numeric or out-of-range values return
`400 invalid_input` when updating settings.

## 2. Enforcement

- Applies to `POST /api/v1/posts`, `POST /api/v1/posts/{id}/reply` and
  `POST /api/v1/drafts/{id}/publish` (manual draft publish).
- **Admin roles (`admin`, `moderator`, `operator`) are exempt** from all three
  checks.
- **Rate limit:** a per-account sliding window tracks successful post/reply/
  draft-publish creations (in memory; resets on restart). When the account has
  reached the limit, the API returns `429` with error code `rate_limited` and a
  `Retry-After` header (seconds until the oldest counted post leaves the
  window).
- **Duplicate detection:** normalizes content and content warning by trimming,
  collapsing whitespace and lower-casing. If a non-deleted post by the same
  account with the same normalized content + content warning exists within the
  window, the API returns `409 duplicate_post`. Empty content (for example
  media-only posts) skips this check. The most recent 100 posts of the account
  are inspected.
- **New-account link restriction:** when the account's `created_at` is younger
  than the configured number of days and content or content warning matches
  `http://`, `https://` or `www.` (case-insensitive), the API returns `403
  new_account_link_restricted`.

## 3. Error codes

| Status | Code | Meaning |
| --- | --- | --- |
| `429` | `rate_limited` | Account exceeded the hourly posting limit; see `Retry-After`. |
| `409` | `duplicate_post` | Same content + content warning posted within the duplicate window. |
| `403` | `new_account_link_restricted` | Link posted by an account younger than the configured restriction period. |

## 4. Scope and limitations

- Scheduled posts published automatically by `ProcessDueScheduled` are not
  rate-limited or duplicate-checked; manual draft publishing is checked.
- Federation/inbound content is not subject to these rules.
- Rate-limit state is process-local (not persisted in the snapshot); duplicate
  and new-account checks use persisted posts and account creation times.
