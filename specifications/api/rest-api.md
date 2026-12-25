# KNOTIA Public REST API v1

- Spec: `api/rest-api`
- Version: 1.0

KNOTIA exposes a protocol-agnostic REST API plus an SSE stream for third-party
clients and bots. The TypeScript SDK (`@knotia/sdk`, `sdk/src/index.ts`)
wraps the same endpoints.

## 1. Discovery

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/healthz` | Service health and running version |
| `GET` | `/metrics` | Prometheus text metrics (optional Bearer/`X-Metrics-Token` when `metrics_token` is set; 404 when disabled) |
| `GET` | `/api/v1/meta` | Instance metadata, API version, protocols, features and links |
| `GET` | `/api/v1/capabilities` | Protocol adapter capability matrix |
| `GET` | `/api/v1/updates` | Release notes list |
| `GET` | `/api/v1/updates/{version}` | Release notes for one version |
| `GET` | `/api/v1/emojis` | Enabled custom emoji catalog entries |
| `GET` | `/api/docs` | Self-contained HTML API reference |
| `GET` | `/api/openapi.json` | OpenAPI 3.1 description generated from the endpoint catalog |

`/api/v1/meta` returns `{name, version, api_version, domain, instance_url,
protocols, features, links, server_time}`. `links` includes `docs`, `openapi`,
`stream`, `capabilities`, `updates` and `health`.

## 2. Authentication

- **API tokens (recommended for scripts and third-party clients):**
  `POST /api/v1/auth/tokens` (authenticated browser session) creates a token
  with optional `scopes` (`read`/`write`/`admin`), `expires_in_days` and
  `allowed_ips` (IPv4/IPv6/CIDR allowlist, max 20); send it as `Authorization:
  Bearer <token>`. Requests from an IP outside `allowed_ips` return `403
  token_ip_not_allowed`. `GET /api/v1/auth/tokens` lists tokens, `POST
  /api/v1/auth/tokens/{id}/rotate` issues a replacement with the same
  name/scopes/IP allowlist/expiry and revokes the old token, `PATCH
  /api/v1/auth/tokens/{id}` edits name/scopes/IP allowlist/expiry in place
  (`expires_in_days: 0` clears expiry), and `DELETE /api/v1/auth/tokens/{id}`
  revokes one. Tokens cannot manage
  credentials/sessions and legacy tokens without scopes retain full access.
  See `core/sessions-tokens.md`.
- **Sessions:** `GET /api/v1/auth/sessions` lists active login sessions with
  device/IP/last-used metadata; `DELETE /api/v1/auth/sessions/{id}` revokes one
  and `POST /api/v1/auth/sessions/revoke-others` revokes all but the current.
- **CAPTCHA:** `GET /api/v1/auth/captcha` (public) returns `{enabled, provider,
  site_key, recaptcha_mode}`. When enabled, `POST /api/v1/auth/register`,
  `POST /api/v1/auth/login` and `POST /api/v1/auth/passkeys/login/finish`
  require `captcha_token` (reCAPTCHA v2/v3 or Cloudflare Turnstile verified via
  siteverify; reCAPTCHA v3 also checks score and action); see
  `core/captcha.md`.
- **Session cookies:** `POST /api/v1/auth/login` (or register) sets an HttpOnly
  session cookie; browser clients use `credentials: 'include'`. Accounts with
  TOTP enabled receive `{ totp_required, challenge_token, expires_at }` and
  complete login via `POST /api/v1/auth/login/2fa`; see `core/two-factor.md`.
- **Two-factor policy and admin reset:** `two_factor_policy` (`off` / `admins`
  / `all`) requires in-scope accounts to enroll TOTP; until confirmed, their
  authenticated requests except `/api/v1/auth/me`, `/api/v1/auth/2fa`, TOTP
  setup/confirm and logout return `403 two_factor_enrollment_required`. TOTP
  setup responses include `qr_svg`. `POST /api/v1/auth/2fa/totp/recovery-codes`
  replaces all recovery codes after password + TOTP/recovery-code verification.
  Admins with `users.reset` can clear a user's TOTP state via
  `POST /api/v1/admin/users/{id}/2fa/reset`; see `core/two-factor.md` §3–4.
- **Login alerts:** successful password, TOTP and passkey logins add an
  in-app `login_alert` notification (method + client IP) to the account;
  logins from an unseen IP + User-Agent are prefixed 「新しい端末からのログイン」
  and sessions expose `new_device` / `trusted`, with
  `POST|DELETE /api/v1/auth/sessions/{id}/trust` to manage trusted devices;
  see `core/sessions-tokens.md` §4–5.
- **Password reset by email:** `POST /api/v1/auth/password-reset/email`
  (`{email}`, public) emails a one-time `kpr_…` code (30-minute expiry) to a
  verified address; unknown/unverified/disabled addresses get the same generic
  success response. Complete the reset with `POST /api/v1/auth/password-reset`
  (`{username, code, new_password}`), which revokes all sessions and API
  tokens. Administrator-issued reset codes use the same completion endpoint;
  see `core/email.md` §4 and `core/accounts.md`.
- **Email addresses & alerts:** `GET/PUT/DELETE /api/v1/accounts/me/email`
  and `POST /api/v1/accounts/me/email/verify` manage the private verified email
  address; verified addresses receive login alert emails and per-event
  notification emails according to `GET/PUT
  /api/v1/accounts/me/email/preferences` (`{types: {event: bool}, frequency:
  "instant"|"hourly"|"daily", quiet_hours: {enabled, start, end,
  timezone_offset_minutes}}`) when SMTP is configured; `hourly`/`daily`
  queue notifications and send one combined digest email after the window,
  quiet hours (HH:MM local window with overnight support) hold notifications
  until the window ends, and login alerts stay immediate.
  `POST /api/v1/accounts/me/email/test` sends a test email to the verified
  address; see `core/email.md` §§5–7.
- Endpoints marked *required* need a session or token; *optional* endpoints
  use auth only to add viewer state (reactions, bookmarks, poll votes).
  Admin endpoints require an account with role `admin`.

## 3. Errors

Errors use JSON:

```json
{ "error": { "code": "invalid_input", "message": "human-readable detail" } }
```

Status codes follow HTTP semantics (`400`, `401`, `403`, `404`, `409`, `429`,
`502`, `503`). Common codes include `invalid_input`, `forbidden`,
`account_moved`, `invalid_password`, `too_many_requests`, `rate_limited`
(`429` + `Retry-After`), `duplicate_post` (`409`) and
`new_account_link_restricted` (`403`); see `core/spam-protection.md`.
Email endpoints add `mail_not_configured` (`503`), `mail_send_failed` (`502`)
and `invalid_verification_code` (`400`); see `core/email.md`. CAPTCHA adds
`captcha_required` (`400`), `captcha_failed` (`403`), `captcha_not_configured`
(`503`) and `captcha_unavailable` (`503`); see `core/captcha.md`.

## 4. Posting and targets

`POST /api/v1/posts` creates a native post and optionally restricts fan-out
with `targets` (`knotia`, `activitypub`, `nostr`, `atproto`, `concrnt`,
`matrix`). Omitted/empty targets preserve legacy fan-out. Request fields:
`content`, `visibility`, `content_warning`, `attachments`, `tags`, `mentions`,
`quoted_post_id`, `poll`, `targets`. New posts, replies and manual draft
publishing are subject to the instance's spam protections (posting rate limit,
duplicate detection, new-account link restriction); admin roles are exempt.
See `core/spam-protection.md`.

Deleting a post (`DELETE /api/v1/posts/{id}`) propagates deletion to KNP,
ActivityPub, AT Protocol and the Nostr bridge; add `?results=1` to receive
`{post_id, deleted, deliveries}` with per-service delete results. Browser-side
crosspost IDs (personal Nostr, Concrnt, Matrix) are registered with
`POST /api/v1/posts/{id}/crossposts` and listed with
`GET /api/v1/posts/{id}/crossposts`. Standalone crossposts (no native post) use
`GET/POST /api/v1/crossposts`, `DELETE /api/v1/crossposts/{id}` and
`POST /api/v1/crossposts/{id}/delete` (server-side NIP-09 for bridge-signed
Nostr notes); `POST /api/v1/accounts/me/import/remote` imports an archive
directly from another KNOTIA instance with `{source_url, token}`.

## 5. Realtime

`GET /api/v1/stream` is a Server-Sent Events stream emitting `refresh` events
with a topic such as `posts`, `notifications`, `dm`, `feeds`, `settings` or
`relays`. Browsers can use `EventSource`; Node clients can send the API token
as an `Authorization` header when using an SSE-capable fetch client.

## 6. Endpoint groups

The full endpoint catalog is rendered by `/api/docs` and encoded in
`/api/openapi.json`. Groups:

- **Authentication:** register/login/logout/me, API tokens; registration
  policy discovery (`GET /api/v1/auth/registration`), approval-pending
  registrations and invite-code registration (v0.8.45).
- **Accounts:** list/get profiles, profile update (display name, bio, avatar,
  header image, up to 5 labelled profile `links` with http(s) URLs), self
  deletion (`DELETE /api/v1/accounts/me` with password + username confirmation;
  anonymizes and disables the account, revokes credentials, keeps posts),
  private email addresses (`GET/PUT/DELETE /api/v1/accounts/me/email`,
  `POST /api/v1/accounts/me/email/verify` for 6-digit code confirmation;
  notification preferences/frequency via `/api/v1/accounts/me/email/preferences`
  and `POST /api/v1/accounts/me/email/test`; login alert emails when SMTP is
  configured), pinned post
  (`PUT /api/v1/accounts/me/pinned-post`), posts,
  following/followers,
  follows, linked identities, account archive import/export, Move migration.
- **Timeline:** home/local/global timelines with `protocol`, `community`,
  `limit` (1–200) and `offset`; responses include `total` and `has_more`
  (v0.8.40). Saved custom timeline views and reorder; SSE stream.
- **Posts & interactions:** create/update/delete, replies, threads, revisions,
  likes, emoji reactions, reposts, polls, bookmarks, crossposts. Reactions can
  be removed with `DELETE /api/v1/posts/{id}/like`,
  `DELETE /api/v1/posts/{id}/react?emoji=…` and
  `DELETE /api/v1/posts/{id}/repost` (v0.8.34). Post reaction summaries include
  `by_protocol` breakdowns, `emoji_urls` for custom emoji, and `viewer_*`
  fields for the authenticated viewer. Bookmarks support folders: optional
  `folder` on `POST /api/v1/posts/{id}/bookmark`, `PATCH
  /api/v1/bookmarks/{postId}` to move, and `GET /api/v1/bookmarks?folder=`
  filtering with `folders`/`unfiled_count` counts (see `core/safety.md`).
  Mutes cover accounts, keywords and conversations: `POST /api/v1/mutes` with
  `{kind: "thread", post_id}` mutes a whole thread (root resolved from
  `in_reply_to`), `GET /api/v1/mutes` returns `accounts`/`keywords`/`threads`,
  and post views expose `thread_root_id`, `viewer_thread_muted` and
  `viewer_thread_mute_id`.
- **Media:** multipart upload (`file`, max 25 MiB, JPEG/PNG/GIF/WebP,
  MP4/WebM, MP3), owner library list/delete, public `/media/{id}` serving.
- **Social:** search, trends, hashtag pages (`GET /api/v1/tags/{tag}?sort=`),
  notifications (mark all read / `POST /api/v1/notifications/{id}/read`),
  delivery/retry log.
- **Direct messages:** local conversations, messages, read markers, delete.
- **Drafts, lists, feeds, saved searches, feedback, announcements.**
- **Protocol integrations:** bridges status, Nostr client-signed event and
  bridge posting, Concrnt communities/commit, Matrix public room/message reads.
  AT Protocol (v0.8.50, persistence v0.8.51):
  `GET/POST/DELETE /api/v1/atproto/session` (status with `auth_method` /
  `oauth_available` / `persist_enabled` / `persisted`, one-step app-password
  login that auto-links a verified identity, and logout that also removes
  persisted OAuth tokens),
  `GET /api/v1/atproto/oauth/client-metadata.json` (public client metadata),
  `POST /api/v1/atproto/oauth/start` (`{identifier}` → `authorize_url`,
  accepts `@`-prefixed handles), and `GET /api/v1/atproto/oauth/callback`
  (DPoP + PKCE + PAR completion, auto-link, redirect to `/?atproto=connected`).
- **External chat integrations (v0.8.46; Fluxer/Zulip v0.8.48):**
  `GET /api/v1/integrations` lists providers (Linoa, Fluxer, Zulip available)
  and token-free connections. `POST /api/v1/integrations/{provider}/connect`
  starts OAuth PKCE (Linoa), `GET /api/v1/integrations/{provider}/callback`
  completes it, and `DELETE /api/v1/integrations/{provider}/connection`
  disconnects. `POST /api/v1/integrations/{provider}/credentials` connects
  Fluxer (`server_url`, `token`, `token_kind=bot|user`) and Zulip
  (`server_url`, `email`, `api_key`). Normalized resources are proxied under
  `/api/v1/integrations/{provider}/`: `me`, `discover`, `communities`,
  `communities/{id}`, `join`, `leave`, `members`, `invites`, `channels`,
  `channels/{id}/topics`, `channels/{id}/messages` (`limit`, `before_seq`,
  `after_seq`, `topic` query on GET; `content`, optional `topic` on POST),
  `messages/{id}` (optional `channel_id` query for Fluxer).
- **Admin:** overview, system status (`GET /api/v1/admin/system`), users,
  login attempt history and per-IP failure locks (`GET/DELETE
  /api/v1/admin/login-attempts`, scope `audit`; see `core/login-protection.md`),
  instance settings, relays, custom emoji catalog (`GET/POST
  `/api/v1/admin/emojis`, `PATCH/DELETE /api/v1/admin/emojis/{shortcode}`; see
  `core/custom-emoji.md`), outbound webhooks (`GET/POST
  `/api/v1/admin/webhooks`, `PATCH/DELETE /api/v1/admin/webhooks/{id}`,
  `/test`, `/rotate-secret`, `/deliveries`, `/deliveries/{id}/retry`; events
  include post/account/report/feedback plus session/token/two-factor security
  events; see `core/webhooks.md`), external adapter plugins
  (`GET/PUT /api/v1/admin/plugins`, sandbox status included, and
  `POST /api/v1/admin/plugins/{protocol}/reset`), deliveries, audit. Admin
  routes require an admin role; scoped admins need the matching scope
  (`overview`, `users.read`, …). See `core/observability.md`. Registration management (v0.8.45):
  `GET/PUT /api/v1/admin/registration`, pending approvals
  (`POST /api/v1/admin/registration/pending/{id}/approve|reject`), invites
  (`GET/POST /api/v1/admin/invites`, `DELETE /api/v1/admin/invites/{id}`).

## 7. TypeScript SDK

`@knotia/sdk` (v0.2) is dependency-free and supports both Bearer tokens and
session cookies:

```ts
import { KnotiaClient } from '@knotia/sdk';
const client = new KnotiaClient({ baseUrl: 'https://knotia.example', token: process.env.KNOTIA_TOKEN });
const { posts } = await client.timeline({ scope: 'global', protocol: 'concrnt' });
const created = await client.createPost({ content: 'Hello', targets: ['knotia', 'activitypub'] });
const deleted = await client.deletePost(created.post.id);
```

See `sdk/README.md` for the method overview.

## 8. CORS and deployment

Browser-based third-party clients depend on the `KNOTIA_CORS_ORIGIN` setting
(an allowed Origin or `*`; empty disables CORS). API tokens are passed as
`Authorization: Bearer …`, so the CORS middleware must allow the
`Authorization` and `Content-Type` headers (KNOTIA does).
