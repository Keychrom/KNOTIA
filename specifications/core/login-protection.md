# KNOTIA Core — Login Attempts & IP Brute-Force Protection

- Spec: `core/login-protection`
- Version: 0.1 (v0.8.90)

KNOTIA records recent login outcomes for administrator visibility and applies
a per-IP failure limit that temporarily blocks brute-force attempts.

## 1. Settings

Settings in the **スパム対策** admin group:

| Key | Env | Default | Range | Description |
| --- | --- | --- | --- | --- |
| `login_ip_failure_limit` | `KNOTIA_LOGIN_IP_FAILURE_LIMIT` | `30` | `0`–`1000` | Failed logins from one IP within the window before blocking. `0` disables. |
| `login_ip_failure_window_minutes` | `KNOTIA_LOGIN_IP_FAILURE_WINDOW_MINUTES` | `15` | `0`–`1440` | Sliding window for counting failures. `0` disables. |

## 2. Failure limit behavior

- Every failed credential/2FA/passkey login records a failure timestamp for the
  client IP. Successful password, 2FA or passkey login clears that IP's failure
  counter.
- When an IP has at least `login_ip_failure_limit` failures inside the window,
  `POST /api/v1/auth/login` (and other login entry points) returns
  `429 rate_limited` with `Retry-After` (seconds until the oldest counted
  failure leaves the window) before verifying credentials.
- Blocked requests do not themselves add failure entries.
- The existing per-IP+username limiter (5 attempts / 5 minutes) and optional
  CAPTCHA continue to apply independently.
- Failure counters are kept in memory and reset on restart. Timestamps older
  than 24 hours are pruned to bound memory.

## 3. Attempt history

- The server keeps the newest 300 login attempts in memory with `id`, `ip`,
  `username`, `success`, `reason`, `user_agent` (truncated to 300 chars) and
  `created_at`.
- Recorded reasons include `password` (success), `two_factor_required`,
  `two_factor`, `passkey`, `invalid_credentials`, `account_disabled`,
  `approval_pending`, `invalid_totp_code` and `passkey_verification_failed`.
- History resets on restart and can be cleared by an administrator.

## 4. Admin API

Scope: `audit` (admin, moderator, operator all have it).

- `GET /api/v1/admin/login-attempts?limit=100&failed_only=1&ip=`
  - `limit`: 1–300 (default 100)
  - `failed_only=1|true`: omit successful attempts
  - `ip`: case-insensitive substring filter for attempts and locked IPs
  - Response: `{ attempts, count, failed_count, locked_ips: [{ ip, failures, retry_after_seconds }], settings: { ip_failure_limit, window_minutes } }`
- `DELETE /api/v1/admin/login-attempts` clears attempts and failure counters,
  returning `204` and appending audit action `login_attempts.clear`.

## 5. Web UI

Admin console → 監査ログ displays a ログイン試行 card below the audit log:
recent attempts (newest first) with success/failure, username, reason, IP and
User-Agent; a locked-IP banner; a 失敗のみ filter; 更新; and
試行履歴と制限をクリア.
