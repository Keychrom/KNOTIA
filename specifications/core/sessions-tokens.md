# KNOTIA Core — Sessions & Scoped API Tokens

- Spec: `core/sessions-tokens`
- Version: 0.5 (v0.8.80)

## 1. Sessions

- Every password login/registration, 2FA login and passkey login creates a
  session token (`ks_…`). Sessions are stored hashed and persist in the state
  snapshot with `user_agent`, `ip`, `new_device`, `trusted`, `created_at`,
  `expires_at` and `last_used_at`.
- `last_used_at` is updated on authenticated use, throttled to at most once
  every 30 seconds. User-Agent is capped at 300 characters, IP at 64.
- Default session TTL remains 30 days (`sessionTTL`).

### API (browser session required)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/auth/sessions` | `{ sessions: [{ id, current, user_agent, ip, new_device, trusted, created_at, expires_at, last_used_at }], count }`, newest first; `current` marks the session used for this request. |
| `DELETE` | `/api/v1/auth/sessions/{id}` | Revoke one session owned by the account (`204`). Revoking the current session also clears the session cookie. Other accounts' sessions return `403 forbidden`; unknown IDs `404 not_found`. |
| `POST` | `/api/v1/auth/sessions/revoke-others` | Revoke all sessions of the account except the current one; returns `{ revoked, count }`. |
| `POST` | `/api/v1/auth/sessions/{id}/trust` | Mark the session's device as trusted; applies to matching sessions and the remembered known-client entry; returns the updated session view. |
| `DELETE` | `/api/v1/auth/sessions/{id}/trust` | Remove trusted status from the session's device; returns the updated session view. |

- Session management endpoints are not reachable with API tokens (see §3).

## 2. API token scopes and expiry

- `APIToken` metadata: `id`, `name`, `prefix`, `scopes`, `allowed_ips`,
  `expires_at`, `created_at`, `last_used_at`.
- `POST /api/v1/auth/tokens` accepts:
  - `name` (optional, max 100 characters, default `API token`)
  - `scopes` (optional array; if provided it must contain at least one value,
    duplicates removed). Allowed values: `read`, `write`, `admin`. Omitting
    `scopes` creates a legacy full-access token (empty scopes).
  - `expires_in_days` (optional integer 1–3650). Omit for no expiry.
  - `allowed_ips` (optional array, max 20 entries): IPv4/IPv6 addresses or
    CIDRs. Bare IPs normalize to `/32` (IPv4) or `/128` (IPv6), CIDRs to the
    masked network; empty entries are ignored, duplicates removed. Invalid
    entries return `400 invalid_input`. Omitted or empty means unrestricted.
- At authentication, a token with a non-empty `allowed_ips` checks the client
  IP (`CF-Connecting-IP`, then `X-Forwarded-For` first hop, then the remote
  address) against the list. A mismatch returns `403 token_ip_not_allowed`.
  Scope and session-only checks still apply.
- `admin` scope may only be requested by an account with an admin role
  (`admin`, `moderator`, `operator`).
- Expired tokens are rejected at authentication and removed from the store.
- `POST /api/v1/auth/tokens/{id}/rotate` revokes a token and issues a new
  plaintext token with a new ID and prefix, keeping the same `name`, `scopes`,
  `allowed_ips` and absolute `expires_at`. The old token stops working immediately. Expired
  tokens return `404 not_found` and are pruned; other accounts' tokens return
  `403 forbidden`. API tokens cannot call this endpoint (`403 session_required`).
  Legacy tokens with empty scopes keep full access after rotation.
- `PATCH /api/v1/auth/tokens/{id}` updates an existing token in place. Optional
  fields: `name`, `scopes`, `allowed_ips` and `expires_in_days` (1–3650, or
  `0` to remove the expiry); omitted fields keep their current values. The
  plaintext token, ID, prefix, creation time and last-used time are unchanged,
  and changes apply immediately at authentication. Validation matches token
  creation (admin scope requires an admin role; empty `scopes` is rejected;
  `allowed_ips` is normalized with max 20 entries). Omitting `scopes` on a
  legacy token keeps full access. Expired tokens return `404 not_found` and are
  pruned; other accounts return `403 forbidden`; API tokens cannot call this
  endpoint (`403 session_required`). The response is `{ token_info }`.

### Enforcement at authentication

For tokens with explicit scopes:

| Request | Required scope |
| --- | --- |
| Path under `/api/v1/admin/` | `admin` |
| Other path, method `GET`/`HEAD`/`OPTIONS` | `read` or `write` or `admin` |
| Other path, any other method | `write` or `admin` |

- Account role checks, `requiredAdminScope` and `requireAdmin` still apply on
  top of token scopes (a moderator's `admin` token cannot perform
  full-admin-only operations).
- Empty scopes (legacy tokens created before v0.8.75, or created without
  `scopes`) retain full access.
- Failure returns `403 insufficient_token_scope`.

### Credential management protection

API tokens cannot call endpoints under these prefixes, even with `admin`
scope, returning `403 session_required`:

- `/api/v1/auth/tokens`
- `/api/v1/auth/passkeys`
- `/api/v1/auth/2fa`
- `/api/v1/auth/sessions`

This prevents a token from minting a broader token or changing account
credentials.

## 3. Web UI

- Settings → セキュリティ → セッション・端末: lists active sessions with a
  browser/OS device label derived from the User-Agent, 現在のセッション badge,
  信頼済み / 新しい端末 badges, IP, created/last-used/expiry timestamps, raw
  User-Agent, 信頼済みにする / 信頼を解除, individual 失効 for other sessions
  and 他のセッションをすべて失効.
- Settings → セキュリティ → API トークン: creation form with name, scope preset
  (読み取り専用 / 読み書き / フルアクセス for admin roles), expiry preset
  (30日 / 90日 / 1年 / 無期限; default read-only + 90日) and an optional
  「許可 IP / CIDR（任意・カンマ区切り）」 field (comma/whitespace separated).
  The token list shows name, prefix, scope label, expiry (with 期限切れ
  marker), IP制限 when set, last used and revoke/再発行 buttons. Rotating asks
  for confirmation and reveals the new token once in the same one-time banner
  used for creation. Each token row also has an 編集 button that opens an
  inline edit form for name, scope preset, expiry (変更しない / 30日後に更新 /
  90日後に更新 / 1年後に更新 / 無期限にする), and 許可 IP / CIDR; legacy tokens
  keep a 「フルアクセス（旧形式・scopes なし）」 option.

## 4. Login alerts (v0.8.77)

- Successful password logins (when TOTP is disabled), completed TOTP
  two-factor logins and passkey logins create a per-account in-app notification
  of type `login_alert` with the login method and client IP in `summary`
  (User-Agent stays on the session row). Logins from an unseen device use the
  prefix 「新しい端末からのログインがありました」; known devices use
  「新しいログインがありました」. Failed logins and initial registration do not
  create alerts.
- `login_alert` is part of `model.PushPreferenceTypes` (Web Push preference
  key `login_alert`, default enabled) and notification push payloads use the
  notification summary as the body.
- The notifications view adds a セキュリティ filter (`login_alert`) and a
  「セッションを確認」 action that opens Settings → 認証・API → セッション・端末.

## 5. Session anomaly detection & trusted devices (v0.8.79)

- Known clients: each account remembers login fingerprints of client IP +
  User-Agent in `known_clients` (`model.KnownClient`: `key`, `ip`,
  `user_agent`, `trusted`, `first_seen_at`, `last_seen_at`, `login_count`),
  capped at 50 per account (oldest `last_seen_at` evicted). The history is
  persisted in the snapshot and cleared on account anonymization.
- Registration records the initial client without flagging the session as a
  new device. Password, TOTP and passkey logins record the client and set
  `new_device: true` on the session when the fingerprint was unseen and not
  trusted; the login alert summary then uses the 「新しい端末からのログイン」
  wording. Re-logins from known fingerprints set `new_device: false`.
- Trusted devices: `trusted: true` on a session means its device was marked
  trusted. `POST /api/v1/auth/sessions/{id}/trust` / `DELETE .../trust` update
  the target session, all active sessions of the same account with the same
  IP and User-Agent, and the remembered known-client entry. Future logins from
  a trusted fingerprint are created with `trusted: true` and
  `new_device: false`. Removing trust clears matching sessions and future
  logins inherit `trusted: false`.
- Trust operations are session-only (API tokens receive `403 session_required`);
  other accounts' sessions return `403 forbidden` and unknown IDs `404 not_found`.

## 6. Deferred

- Session-level details such as server-side OS/browser parsing, login
  notification emails/webhooks and automatic blocking of suspicious logins are
  candidates for later security releases.
