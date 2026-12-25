# KNOTIA Core — Accounts

- Spec: `core/accounts`
- Version: 0.3 (v0.8.86)

## 1. Account

| Field | Design |
| --- | --- |
| Username | User-chosen; unique per instance (case-insensitive) |
| Handle | `@username@<instance-domain>` |
| Internal ID | URN with UUID, e.g. `urn:knotia:user:…` |
| Public Identity | Optional public key (Ed25519) |
| Authentication | Passkeys / passwords (planned) |
| Account Linking | Proof of ownership (see §4) |
| Account Migration | Planned; domain handle + public key identity support it |
| Profile | Display name, bio, avatar, links |

## 2. Creation

`POST /api/v1/accounts`

```json
{
  "username": "suiren",
  "display_name": "Suiren",
  "bio": "Hello, Social Web!",
  "avatar_url": "https://…"
}
```

- Username: `^[a-zA-Z0-9_][a-zA-Z0-9_.-]{1,29}$`.
- Created account includes `id`, `handle`, timestamps and empty `linked_identities`.

## 3. Linked Identities

| Field | Meaning |
| --- | --- |
| `id` | URN of the link record |
| `account_id` | Owning KNOTIA account |
| `protocol` | `activitypub`, `nostr`, `atproto`, … |
| `identifier` | Protocol-specific identifier (handle, npub, DID) |
| `display_handle` | Human-friendly rendering |
| `instance` | Remote instance/relay/PDS host (if known) |
| `proof` | `{method, challenge, signature}` |
| `verified` | True only after successful proof verification |
| `verified_at` | Timestamp of verification |

### 3.1 Rules

1. A remote identity may be linked to at most one KNOTIA account at a time.
2. Linking is only stored as verified when a proof verifier succeeds.
3. Removing a link does not delete or modify the external account.
4. Outbound cross-protocol actions are only performed for **verified** linked identities of the acting account.

## 4. Account Linking Flow (target)

1. Client requests a challenge for `{protocol, identifier}`.
2. User publishes or signs the challenge using the external identity.
3. Server verifies via the adapter's proof verifier.
4. On success, a verified `LinkedIdentity` is stored and the user is notified.

## 4.1 Authentication (v0.2)

- **Registration:** `POST /api/v1/auth/register` (also `POST /api/v1/accounts`) with `username`, `password`, optional `display_name`. Passwords must be 8–256 characters and are stored as salted PBKDF2-HMAC-SHA256 hashes (`pbkdf2-sha256$210000$<salt>$<hash>`). The first registered account receives role `admin`; later accounts receive `user`. Admins may change roles to `admin`, `moderator`, `operator` or `user` (v0.8.62; see `core/admin-roles.md`).
- **Registration policy (v0.8.45):** admins choose one of four modes via Admin → 登録・招待 (`PUT /api/v1/admin/registration`) or the `registration_policy` setting / `KNOTIA_REGISTRATION_POLICY`:
  - `open` — anyone can register and receives a session immediately.
  - `approval` — `POST /api/v1/auth/register` stores a pending registration (hashed password, profile) and returns `202 {pending: true, pending_registration, message}` without a session. Pending users are invisible to public account lookups, search and federation, and login returns `403 approval_pending` after a correct password. Admins approve/reject via `GET /api/v1/admin/registration` and `POST /api/v1/admin/registration/pending/{id}/approve|reject`.
  - `invite` — `invite_code` is required; admin-issued invite codes (`GET/POST /api/v1/admin/invites`, `DELETE /api/v1/admin/invites/{id}`) have an optional note, max uses (`0` = unlimited), expiry and atomic usage counting.
  - `closed` — registration returns `403 registration_closed`.
  Before the first account exists, registration behaves as `open` so the initial admin can be created. Public clients discover the effective policy with `GET /api/v1/auth/registration` (also included in `GET /api/v1/meta` under `registration`). Pending registrations and invite codes are persisted in the state snapshot.
- **Login:** `POST /api/v1/auth/login` with `username` and `password` returns `{account, token}` and sets the `knotia_session` cookie (`HttpOnly`, `SameSite=Lax`, `Secure` when the request arrives over HTTPS / `X-Forwarded-Proto: https`).
- **Sessions:** opaque `ks_…` tokens, stored hashed (SHA-256), 30-day expiry. Accepted as the session cookie or `Authorization: Bearer <session-token>`.
- **API tokens:** `POST /api/v1/auth/tokens` issues a `knotia_…` token shown once; only its hash is stored. Tokens are listed (`GET /api/v1/auth/tokens`) and revoked (`DELETE /api/v1/auth/tokens/{id}`). Bearer API tokens authenticate third-party clients and the SDK.
- **Logout:** `POST /api/v1/auth/logout` deletes the current session and clears the cookie.
- **Password reset (v0.8.58):** administrators issue a one-time reset code via `POST /api/v1/admin/users/{id}/password-reset` (`kpr_…`, valid 30 minutes, shown once, persisted hashed in `password_resets`). `POST /api/v1/auth/password-reset` accepts `{username, code, new_password}`, consumes the code, stores the new PBKDF2 hash and revokes all sessions, API tokens and remaining reset codes for the account. Invalid/expired/reused codes return `400 invalid_reset_code`.
- **Suspension (v0.8.58):** admin `PATCH /api/v1/admin/users/{id}` accepts `disabled_reason` and `disabled_until` (RFC3339, future) with `disabled: true`. Sessions and API tokens are revoked immediately; timed suspensions lift automatically after expiry. Metadata lives in snapshot `admin_user_meta` and is separate from public account fields. Successful logins record `last_login_at`.
- **Identity:** `GET /api/v1/auth/me` returns the authenticated account.
- **Authorization:** write endpoints (post, reply, delete, like, react, repost, follow, link identity, notifications, deliveries) require authentication; `account_id` defaults to the authenticated account and must match it (admins may act on deliveries/identities where noted). Public read endpoints (timeline, search, profiles, capabilities, KNP discovery/objects) remain unauthenticated.
- **Rate limiting:** login attempts and registration are limited per client IP (and username for login) with a sliding window; exceeding the limit returns `429 rate_limited` with `Retry-After`. Behind Cloudflare Tunnel / reverse proxies, `CF-Connecting-IP` / `X-Forwarded-For` is used for the client address.
- **Profile editing:** `PATCH /api/v1/accounts/me` updates `display_name` (max 80 chars), `bio` (max 500 chars), `avatar_url`, `header_url` (http(s) URL or an uploaded `/media/{id}` URL) and `links` (profile links, v0.8.85). Omitted fields keep their current values; validation happens before any field is applied. Existing native posts keep the updated author display name/avatar, and the ActivityPub actor document exposes the avatar as `icon`.
- **Profile links (v0.8.85):** `links` is an array of up to 5 `{ "label", "url" }` objects. Labels are trimmed and must be 1–30 characters; URLs are trimmed, must be `http://` or `https://` with a host, at most 500 characters, and unique (case-insensitive). Completely empty rows are dropped. `links: []` clears all links. Account views include `links`; anonymous accounts have their links removed; account export/import carries `links` (an archive without links leaves existing links unchanged).
- **Self-deletion (v0.8.86):** `DELETE /api/v1/accounts/me` with `{ "password", "confirm" }` permanently anonymizes and disables the caller's own account when `confirm` matches the username (case-insensitive) and the password verifies. Profile fields and links are cleared, sessions, API tokens, passkeys and TOTP state are revoked, and existing posts remain as `削除済みユーザー`. Wrong password returns `401 invalid_credentials`, missing/mismatched confirm `400 invalid_input`, the last remaining admin `409 last_admin`, and repeated attempts are rate-limited (`429 rate_limited` + `Retry-After`). The action is audited as `account.self_delete` and persisted in the snapshot.
- **Passkeys (WebAuthn):** authenticated users can register passkeys (`POST /api/v1/auth/passkeys/register/begin|finish`), list them, and delete them. Login uses `POST /api/v1/auth/passkeys/login/begin|finish` with the username and issues the same session cookie/token as password login. Credentials (public key, sign counter, flags) are stored per account; RP ID and allowed origins are configured with `KNOTIA_RPID` / `KNOTIA_RP_ORIGINS`.

## 5. Account Migration (future)

Migration relies on:
- domain-based handle transferable with DNS control,
- public-key identity that persists across instances,
- signed migration statements published by the old and new instances.
