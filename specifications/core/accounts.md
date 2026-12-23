# KNOTIA Core — Accounts

- Spec: `core/accounts`
- Version: 0.1 (draft)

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

- **Registration:** `POST /api/v1/auth/register` (also `POST /api/v1/accounts`) with `username`, `password`, optional `display_name`. Passwords must be 8–256 characters and are stored as salted PBKDF2-HMAC-SHA256 hashes (`pbkdf2-sha256$210000$<salt>$<hash>`). The first registered account receives role `admin`; later accounts receive `user`.
- **Login:** `POST /api/v1/auth/login` with `username` and `password` returns `{account, token}` and sets the `knotia_session` cookie (`HttpOnly`, `SameSite=Lax`, `Secure` when the request arrives over HTTPS / `X-Forwarded-Proto: https`).
- **Sessions:** opaque `ks_…` tokens, stored hashed (SHA-256), 30-day expiry. Accepted as the session cookie or `Authorization: Bearer <session-token>`.
- **API tokens:** `POST /api/v1/auth/tokens` issues a `knotia_…` token shown once; only its hash is stored. Tokens are listed (`GET /api/v1/auth/tokens`) and revoked (`DELETE /api/v1/auth/tokens/{id}`). Bearer API tokens authenticate third-party clients and the SDK.
- **Logout:** `POST /api/v1/auth/logout` deletes the current session and clears the cookie.
- **Identity:** `GET /api/v1/auth/me` returns the authenticated account.
- **Authorization:** write endpoints (post, reply, delete, like, react, repost, follow, link identity, notifications, deliveries) require authentication; `account_id` defaults to the authenticated account and must match it (admins may act on deliveries/identities where noted). Public read endpoints (timeline, search, profiles, capabilities, KNP discovery/objects) remain unauthenticated.
- **Rate limiting:** login attempts and registration are limited per client IP (and username for login) with a sliding window; exceeding the limit returns `429 rate_limited` with `Retry-After`. Behind Cloudflare Tunnel / reverse proxies, `CF-Connecting-IP` / `X-Forwarded-For` is used for the client address.
- **Profile editing:** `PATCH /api/v1/accounts/me` updates `display_name` (max 80 chars), `bio` (max 500 chars), `avatar_url` and `header_url` (http(s) URL or an uploaded `/media/{id}` URL). `PUT /api/v1/accounts/me/pinned-post` with `{post_id}` pins or unpins one of the account's own native posts (`pinned_post_id` on the account view). Existing native posts keep the updated author display name/avatar, and the ActivityPub actor document exposes the avatar as `icon`.
- **Passkeys (WebAuthn):** authenticated users can register passkeys (`POST /api/v1/auth/passkeys/register/begin|finish`), list them, and delete them. Login uses `POST /api/v1/auth/passkeys/login/begin|finish` with the username and issues the same session cookie/token as password login. Credentials (public key, sign counter, flags) are stored per account; RP ID and allowed origins are configured with `KNOTIA_RPID` / `KNOTIA_RP_ORIGINS`.

## 5. Account Migration (future)

Migration relies on:
- domain-based handle transferable with DNS control,
- public-key identity that persists across instances,
- signed migration statements published by the old and new instances.
