# KNOTIA Core — Sessions & Scoped API Tokens

- Spec: `core/sessions-tokens`
- Version: 0.1 (v0.8.75)

## 1. Sessions

- Every password login/registration, 2FA login and passkey login creates a
  session token (`ks_…`). Sessions are stored hashed and persist in the state
  snapshot with `user_agent`, `ip`, `created_at`, `expires_at` and `last_used_at`.
- `last_used_at` is updated on authenticated use, throttled to at most once
  every 30 seconds. User-Agent is capped at 300 characters, IP at 64.
- Default session TTL remains 30 days (`sessionTTL`).

### API (browser session required)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/auth/sessions` | `{ sessions: [{ id, current, user_agent, ip, created_at, expires_at, last_used_at }], count }`, newest first; `current` marks the session used for this request. |
| `DELETE` | `/api/v1/auth/sessions/{id}` | Revoke one session owned by the account (`204`). Revoking the current session also clears the session cookie. Other accounts' sessions return `403 forbidden`; unknown IDs `404 not_found`. |
| `POST` | `/api/v1/auth/sessions/revoke-others` | Revoke all sessions of the account except the current one; returns `{ revoked, count }`. |

- Session management endpoints are not reachable with API tokens (see §3).

## 2. API token scopes and expiry

- `APIToken` metadata: `id`, `name`, `prefix`, `scopes`, `expires_at`,
  `created_at`, `last_used_at`.
- `POST /api/v1/auth/tokens` accepts:
  - `name` (optional, max 100 characters, default `API token`)
  - `scopes` (optional array; if provided it must contain at least one value,
    duplicates removed). Allowed values: `read`, `write`, `admin`. Omitting
    `scopes` creates a legacy full-access token (empty scopes).
  - `expires_in_days` (optional integer 1–3650). Omit for no expiry.
- `admin` scope may only be requested by an account with an admin role
  (`admin`, `moderator`, `operator`).
- Expired tokens are rejected at authentication and removed from the store.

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
  IP, created/last-used/expiry timestamps, raw User-Agent, individual 失効 for
  other sessions and 他のセッションをすべて失効.
- Settings → セキュリティ → API トークン: creation form with name, scope preset
  (読み取り専用 / 読み書き / フルアクセス for admin roles), expiry preset
  (30日 / 90日 / 1年 / 無期限; default read-only + 90日). The token list shows
  name, prefix, scope label, expiry (with 期限切れ marker), last used and a
  revoke button.
- Token management remains session-only; opening these tabs from an API token
  context is not applicable to the browser UI.

## 4. Deferred

- Session-level details such as OS/browser parsing on the server, login
  notification emails/webhooks, per-token IP allowlists and token rotation are
  candidates for later security releases.
