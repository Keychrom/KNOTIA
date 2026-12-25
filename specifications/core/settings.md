# KNOTIA Core — Instance Settings

- Spec: `core/settings`
- Version: 0.1 (draft)

Most deployment configuration previously supplied only through environment
variables and `.env` files is editable from the admin console. Values are
persisted in a small JSON config file and override environment-variable
defaults.

## 1. Config file

- Path: `KNOTIA_CONFIG_FILE`, default `var/settings.json`.
- Format: `{ "version": 1, "values": { "<key>": "<string>" } }`.
- Writes are atomic (temp file + rename) with mode `0600`; the file may contain
  secrets such as `database_url` and `s3_secret_key` and must not be committed.
- Lookup order: config file value (including an explicit empty string) →
  environment variable → built-in default.
- Saving a value equal to the default removes the file override so the
  environment/default can change it later.

## 2. Admin API

Admin account required.

| Method | Path | Body | Response |
| --- | --- | --- | --- |
| `GET` | `/api/v1/admin/settings` | — | `{ config_file, groups: [{ name, items: [...] }], values, count }` |
| `PATCH` | `/api/v1/admin/settings` | `{ "values": { key: value } }` | Same shape as `GET` after saving |

Each item exposes `key`, `env`, `label`, `description`, `type`
(`string | password | bool | duration | select`), optional `options`,
`runtime` (true = applied immediately, false = next restart), `required`,
optional `warning`, effective `value`, `default`, and `source`
(`config | env | default`).

- Unknown keys and invalid types/values return `400 invalid_input`.
- Runtime changes are applied through server callbacks; if applying fails
  (for example invalid S3 or WebAuthn configuration), the previous file
  contents are restored and `400` is returned.
- Successful updates append an audit entry with action `settings.update` and
  publish an SSE `refresh` event on topic `settings`.

## 3. Setting catalogue

| Group | Keys | Runtime? |
| --- | --- | --- |
| サーバー・アクセス | `listen_addr`, `domain`, `instance_url`, `cors_origin`, `web_dir`, `knp_key_file` | `cors_origin` only |
| 永続化 | `state_file`, `database_url` | restart |
| メディア | `media_storage`, `media_dir`, `s3_endpoint`, `s3_bucket`, `s3_access_key`, `s3_secret_key`, `s3_region`, `s3_prefix` | yes |
| 連合・フィード | `nostr_relays`, `atproto_jetstream`, `concrnt_servers`, `matrix_homeserver`, `matrix_access_token`, `feeds_allow_private`, `adapter_plugins`, `demo` | except `adapter_plugins`, `demo` |
| 認証・投稿 | `admin_reauth_required`, `registration_policy`, `rpid`, `rp_origins`, `edit_window` | yes |
| 外部サービス連携 | `linoa_client_id`, `linoa_default_server`, `linoa_redirect_uri` | yes |
| 通知・Web Push | `web_push_enabled`, `web_push_vapid_subject` | yes |
| 監視・メトリクス | `metrics_enabled`, `metrics_token` | yes |

Startup-only values take effect on the next process start (the Web UI marks
them 要再起動). Runtime values take effect immediately:

- `cors_origin` is read dynamically by the CORS middleware.
- Media values rebuild the active storage backend (`local` or `s3`).
- `feeds_allow_private` updates the feed service SSRF policy.
- `edit_window` updates the post edit deadline policy.
- `nostr_relays`, `atproto_jetstream`, `concrnt_servers`, `matrix_homeserver`
  and `matrix_access_token` update adapter/service defaults and reapply relay
  hooks.
- `rpid` / `rp_origins` reconfigure WebAuthn (existing passkeys may stop
  matching if the RP changes).

## 4. Web UI

The admin console has an インスタンス設定 tab grouped by setting group. Each
item shows a リアルタイム or 要再起動 badge, the environment variable name,
description, optional warning, default value and source badge (設定ファイル
when overridden). Password fields render as password inputs. The save button
sends only changed keys; 変更を破棄 resets the unsaved draft.

The user settings window uses nested sub-navigation (v0.8.31): sections with
multiple cards expand into indented sub-items in the sidebar while active, and
the same sub-items are available as chips above the content (useful on mobile
where the nested sidebar list is hidden):

- 表示設定 → テーマ・外観 / ナビゲーション
- 連携・Identity → リンク済み Identity / Nostr / AT Protocol / Concrnt / Matrix / チャット連携
- 認証・API → パスキー（WebAuthn） / API トークン
- ミュート・ブロック → キーワードミュート / アカウントミュート / ブロック
- プロトコル・配信 → タイムライン表示 / 対応プロトコル / 最近の配信
- データ・移行 → アカウント移行 / リモート引き継ぎ / エクスポート / インポート

サポート → フィードバック（送信フォームと送信履歴）も設定ウィンドウ内に表示します。

The admin console also has a 登録・招待 tab (v0.8.45) for the instance
registration policy (`open` / `approval` / `invite` / `closed`), pending
approval requests, and invite codes. The same policy is exposed as the
`registration_policy` admin setting and `KNOTIA_REGISTRATION_POLICY` env.
サイドバー下部とモバイルドロワーのテーマ切替・フィードバック項目は v0.8.44 で設定へ集約しました。

Only the selected sub-page's card is rendered; deep links from other screens
(for example Concrnt key setup or Matrix settings) open the matching sub-item
directly.

On mobile widths (max-width: 760px, v0.8.55), the settings window shows a
grouped section list first (with a profile header that opens the profile
section). Selecting a section transitions to its detail page; the header shows
a back button and the section title, and Back/Escape returns to the list.
Deep links with an explicit section still open that section directly.

Settings → 連携・Identity → チャット連携 (v0.8.46; Fluxer and Zulip added in
v0.8.48) connects external chat services. Linoa shows the server URL, OAuth
client ID, the redirect URI to register in Linoa, the connected account,
reconnect and disconnect controls. Fluxer shows the server URL, token kind
(Bot / user session), token field, connected account, reconnect and disconnect
controls. Zulip shows the server URL, email address, API key, connected account,
reconnect and disconnect controls. Tokens and API keys are submitted to the
KNOTIA server, stored server-side and never displayed after connecting.
`linoa_client_id` / `linoa_default_server` / `fluxer_default_server` /
`zulip_default_server` are pre-filled from admin settings;
`linoa_redirect_uri` defaults to `<instance_url>/api/v1/integrations/linoa/callback`.

Settings → 表示設定 → ナビゲーション → サイドバー (v0.8.47) offers a
サイドバーの表示形式 selector: 文字付 (icon + label), アイコンのみ (icon-only,
narrow sidebar with tooltips) and 文字のみ (labels without icons). The choice is
saved in localStorage `knotia-nav-config-v1` as `sidebarDisplay`
(`both | icon | text`) and applies to the desktop sidebar only.

Settings → 表示設定 → ナビゲーション → チャットサービス (v0.8.49) toggles which
services appear in the Messages workspace service rail (KNOTIA DM, Linoa,
Fluxer, Zulip). The enabled list is persisted in `knotia-nav-config-v1` as
`chatServices` (`local | linoa | fluxer | zulip`), defaults to all four, and
prevents turning off the last enabled service. Disabling the active service
switches to the first remaining service; opening a service from the chat
integration settings automatically re-enables it.

Settings → 連携・Identity → AT Protocol (v0.8.50) offers one-step login:
enter a Bluesky handle / custom-domain handle / DID and click 「Bluesky で
ログイン」 to use AT Protocol OAuth (DPoP + PKCE + PAR), or expand
「アプリパスワードでログイン」 as a fallback. Successful login automatically
links the verified AT Protocol Identity and creates a PDS session; the
connected card shows DID, PDS, authentication method (Bluesky OAuth /
アプリパスワード), whether the session survives restarts, and a 「ログアウト」
button. OAuth is available when the instance URL is HTTPS (or http://localhost
with the virtual client metadata exception); other HTTP development URLs fall
back to app-password login.

Admin setting `atproto_persist_sessions` (env `KNOTIA_ATPROTO_PERSIST_SESSIONS`,
default enabled, runtime) persists AT Protocol OAuth refresh/access tokens and
the DPoP private key in the server state snapshot so logins survive restarts
and expired tokens are refreshed automatically on startup. App-password
sessions are never persisted. Disabling the setting deletes stored OAuth
session records (active memory sessions continue until logout/restart);
enabling saves active OAuth sessions immediately.

Settings → 表示設定 → ナビゲーション → チャットサービス (v0.8.53) also provides
「外部チャットの新着をデスクトップ通知で知らせる」. When enabled (after
browser Notification permission is granted), new messages in tracked channels
while the page is hidden show a desktop notification and an in-app notice.
Unread state, tracked channels and this preference are stored per browser in
localStorage `knotia-chat-unread-v1`.

### Instance settings operations (v0.8.60)

- Admin → インスタンス設定 supports search (label/key/env/description),
  collapsible groups, 「既定値から変更」 badges (effective value vs default),
  「未保存の変更」 badges, per-item reset in the draft and removal of saved
  overrides via `POST /api/v1/admin/settings/reset` (`{keys}`; empty keys resets
  all non-required non-maintenance overrides). Pre-save diff preview masks
  password values.
- Export/import: `GET /api/v1/admin/settings/export` returns
  `{format: "knotia-settings", version: 1, exported_at, values, excluded}` with
  `password`-type settings excluded. `POST /api/v1/admin/settings/import`
  accepts that document or `{values}` and applies validated non-secret values
  only (secrets are skipped).
- Maintenance mode: `maintenance_mode` (bool) and `maintenance_message` (string,
  max 300 chars) settings (`KNOTIA_MAINTENANCE_MODE`, `KNOTIA_MAINTENANCE_MESSAGE`)
  or `POST /api/v1/admin/maintenance` (`{enabled, message}`). While enabled,
  non-admin `/api/` requests other than GET/HEAD/OPTIONS and allow-listed auth
  endpoints (login, logout, password-reset, passkey login, ATProto OAuth
  callback) receive `503 maintenance_mode` with `Retry-After: 600`. Admins are
  unaffected; `/api/v1/auth/registration` exposes `maintenance_mode`.

### Admin step-up re-authentication (v0.8.61)

- `POST /api/v1/admin/reauth` (`{ "password" }`, admin session) verifies the
  admin's password and issues a random token valid for 15 minutes:
  `{ "reauth_token", "expires_at", "expires_in" }`. Failures return `403
  invalid_credentials`; success appends `admin.reauth`.
- Sensitive endpoints require the token in the `X-Admin-Reauth` header while
  `admin_reauth_required` is true (default): snapshot restore, account
  anonymization, KNP key rotation, maintenance toggle, bulk settings reset
  (empty key list or more than one key) and orphan media cleanup. Missing or
  invalid tokens return `403 reauth_required`.
- `admin_reauth_required` (env `KNOTIA_ADMIN_REAUTH_REQUIRED`, default `true`)
  is a runtime boolean setting. Disabling it restores confirmation-only
  behavior.

### Audit log queries and export (v0.8.61)

- `GET /api/v1/admin/audit` accepts `q` (whitespace-separated terms matched
  against action, actor, target, detail and id), `action` (case-insensitive
  prefix), `actor`, `target_type`, `target_id`, `from`/`to` (RFC 3339 or
  `YYYY-MM-DD`, inclusive) and `limit` (1–5000).
- `format=csv` returns UTF-8 (with BOM) CSV with header
  `created_at,actor_id,actor_handle,action,target_type,target_id,detail,id`,
  neutralised leading `= + - @` characters and an `audit.export` audit entry.
- JSON responses include distinct `actions` for filter menus.

### Web Push settings (v0.8.65)

- `web_push_enabled` (`KNOTIA_WEB_PUSH_ENABLED`, default `true`) enables or
  disables browser/PWA push subscriptions and delivery. Existing subscriptions
  are retained when disabled.
- `web_push_vapid_subject` (`KNOTIA_WEB_PUSH_SUBJECT`) sets the VAPID `sub`
  claim (`mailto:` / `https://`). Empty defaults to `mailto:admin@<domain>`.
- VAPID P-256 keys are generated on first use and stored in the state snapshot;
  see `core/notifications-webpush.md`.

### Spam protection settings (v0.8.84)

Admin settings group **スパム対策** exposes three runtime integer settings:
`post_rate_limit_per_hour` (default `60`, `0` disables), 
`duplicate_post_window_minutes` (default `10`, `0` disables) and
`new_account_link_days` (default `0`, disabled). Values are validated as
non-negative integers within bounds (`0`–`10000`, `0`–`1440`, `0`–`365`);
invalid values return `400 invalid_input`. Admin roles are exempt. See
`core/spam-protection.md`.

### Email / SMTP settings (v0.8.87)

Admin settings group **メール・SMTP** exposes `smtp_enabled` (default
`false`), `smtp_host`, `smtp_port` (validated `1`–`65535`, default `587`),
`smtp_security` (`starttls` / `tls` / `none`), `smtp_username`,
`smtp_password` and `smtp_from`. Changes apply immediately to verification
emails and login alert emails. See `core/email.md`.

### CAPTCHA settings (v0.8.89)

Admin settings group **CAPTCHA・ボット対策** exposes `captcha_provider`
(`none` / `recaptcha` / `turnstile`), `captcha_recaptcha_mode` (`v2` / `v3`),
`captcha_site_key`, `captcha_secret_key` and `captcha_min_score`
(`0.1`–`0.9`). Selecting `recaptcha` or `turnstile` requires both keys to be
present in the effective settings when CAPTCHA settings are updated. See
`core/captcha.md`.

### Login protection settings (v0.8.90)

The スパム対策 admin settings group adds `login_ip_failure_limit` (default
`30`, `0` disables, max `1000`) and `login_ip_failure_window_minutes` (default
`15`, `0` disables, max `1440`). When an IP accumulates the configured number
of failed logins inside the window, login attempts receive `429 rate_limited`
with `Retry-After`. See `core/login-protection.md`.
