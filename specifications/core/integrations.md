# KNOTIA Core — External Chat Integrations & Chat Workspace

- Spec: `core/integrations`
- Version: 0.2 (draft, v0.8.48)

KNOTIA can connect each user account to external chat services and expose
their communities, channels, topics and messages inside the Messages workspace.
Three providers are implemented behind one registry:

- **Linoa** — OAuth 2.0 Authorization Code + PKCE.
- **Fluxer** — Discord-compatible chat, connected with a bot token or user
  session token.
- **Zulip** — topic-based team chat, connected with email + API key (HTTP
  Basic auth).

Additional services can be added by registering another provider without
changing the API routes, UI plumbing or state persistence.

## 1. Chat workspace (v0.8.46, extended v0.8.48)

The Messages view is a three-pane workspace while the rest of KNOTIA keeps its
normal shell:

- **Service rail:** KNOTIA DM, Linoa, Fluxer and Zulip icons, plus a settings
  shortcut and account avatar. Unread local DMs and provider reconnect
  warnings (`needs_reconnect`) are badged on the rail. Individual services can
  be hidden from Settings → 表示設定 → ナビゲーション → チャットサービス
  (v0.8.49; `chatServices` in localStorage `knotia-nav-config-v1`, at least one
  service remains enabled).
- **List panel:** searchable local conversation list with a new-message button;
  for Linoa and Fluxer, a searchable community/server list that expands into
  channels and management actions; for Zulip, a searchable channel (stream)
  list.
- **Main panel:** local DM thread/composer; Linoa/Fluxer channel chat and
  management dashboard; Zulip topic-filter chips, channel chat with a
  topic-aware composer, and stream management modal; or the preview empty state
  「新しいチャット（プレビュー）」.

Local DM behavior (direct/group conversations, unread counts, read markers,
attachments, delete, notifications) is unchanged. External chat unread tracking
(v0.8.53) is client-side: the browser remembers the most recent opened channels
per provider (up to 3 each), polls them while the page is open, and stores
per-channel last-read timestamps and unread counts in localStorage
`knotia-chat-unread-v1`. Unread counts appear on the service rail, channel
lists and the Messages navigation badge (summed with local DM unread), and new
messages trigger an in-app notice plus optional browser Notification when the
page is hidden. Disabling a service in the rail clears its tracked channels and
unread state. Send failures keep the unsent message and topic (Zulip) for a
「再送」 retry in the error banner; 409 reconnect errors reload connection
status and point users to chat integration settings. On narrow screens the rail
remains visible and list/main panels swap based on whether a conversation,
community or stream is open (`local-active`, `linoa-active`, `zulip-active`).

## 2. Provider registry

`server/integration` owns a provider registry. Each provider implements:

- `Descriptor()` — UI metadata (`id`, `name`, `status` `available|planned`,
  description, auth type, capabilities / planned capabilities, docs URL, notes).
- OAuth-style connection methods (`Discover`, `AuthorizeURL`, `ExchangeCode`,
  `Refresh`, `Revoke`, `FetchMe`).
- `Do(ctx, conn, method, resource, query, body, idempotencyKey)` for normalized
  resources (`me`, `discover/communities`, `communities`,
  `communities/{id}`, `communities/{id}/channels`, `channels/{id}`,
  `channels/{id}/topics`, `communities/{id}/invites`,
  `communities/{id}/members`, `channels/{id}/messages`, `messages/{id}`,
  `communities/{id}/join|leave`).

Providers that authenticate with credentials instead of OAuth also implement
`CredentialProvider`:

```go
ConnectWithCredentials(ctx, CredentialConnectInput) (*CredentialConnectResult, error)
```

Built-in providers:

| ID | Name | Status | Auth | Notes |
| --- | --- | --- | --- | --- |
| `linoa` | Linoa | available | OAuth 2.0 PKCE (`profile read write`) | Communities, channels, invites, members, channel messages |
| `fluxer` | Fluxer | available | Bot or user session token | Servers (guilds), text channels, invites, members, messages, discover |
| `zulip` | Zulip | available | Email + API key (HTTP Basic) | Single organization community, streams as channels, topics, messages, members |

Provider status `planned` remains supported for future services: planned
providers are visible in the UI with 「準備中」 and connect/proxy calls return
`501 provider_not_available`.

## 3. Linoa OAuth 2.0 PKCE flow

1. The user opens Settings → 連携・Identity → チャット連携 (or the Linoa pane),
   enters a Linoa server URL and a public OAuth client ID (defaults can be set
   by an admin), and starts the connection.
2. `POST /api/v1/integrations/linoa/connect` validates the server URL (`https`,
   or loopback `http` for local development), fetches `/.well-known/linoa`
   and requires the `oauth.pkce` feature. It generates a `state`, PKCE verifier
   (43–128 chars) and S256 challenge, stores the pending flow for 10 minutes,
   and returns the `/oauth/authorize` URL.
3. The browser opens the authorize URL in a popup (falling back to the current
   window if blocked). The user approves scopes on Linoa.
4. Linoa redirects to
   `GET /api/v1/integrations/linoa/callback?code=…&state=…`. KNOTIA consumes
   the one-time state, exchanges the code at `/api/v1/oauth/token` with the
   verifier, fetches `/api/v1/users/@me`, and stores the connection.
5. In popup mode the callback page sends a `postMessage`
   `{ type: 'knotia-integration', provider: 'linoa', status, message }` to the
   validated frontend origin and closes; otherwise it redirects to
   `/?integration=linoa&status=…` and the SPA opens Settings → チャット連携.

Access tokens are refreshed 60 seconds before expiry using the rotating refresh
token; the new refresh token is persisted. A failed refresh marks the connection
「再接続が必要」 and returns `409 integration_reconnect_required`. Disconnects
call `/api/v1/oauth/revoke` (best-effort) and delete the local connection.

## 4. Fluxer token connection (v0.8.48)

1. `POST /api/v1/integrations/fluxer/credentials` accepts `server_url`,
   `token` and `token_kind` (`bot` or `user`; default `bot`).
2. KNOTIA validates the server URL, resolves the API base from
   `https://<server>/.well-known/fluxer` (`endpoints.api_public`, defaulting
   to `<server>/api`), and verifies the token with `GET /v1/users/@me`.
3. Bot tokens use the `Bot <token>` authorization header and have the form
   `<application_id>.<secret>`; user session tokens use `Bearer <token>`.
4. The connection stores `server_url`, resolved `api_base`, `auth_mode=token`,
   `token_kind`, external user ID, handle and display name. The token itself is
   never returned by API responses or rendered in the UI.

Normalized mapping:

- Guilds → communities (`community_id` = guild ID, handle = guild ID).
- Guild text channels (types `0` GUILD_TEXT and `5` GUILD_ANNOUNCEMENT) →
  channels sorted by position; non-text channels are hidden.
- Messages → `message.created` events with `actor` = Fluxer handle
  (`username#discriminator` or `username`), `payload.content` and
  `payload.author_name` (global name or username).
- Invites → normalized codes/uses/expiry; creating an invite selects the first
  text channel and converts `expires_at` to `max_age` seconds.
- Discover lists public guilds; join accepts an invite code (`POST` invite
  redeem) or joins via server membership when allowed.

Limitations:

- Fluxer OAuth2 scopes currently cover `identify`, `email`, `guilds`,
  `connections` and `bot` only, while channel/message/guild write operations
  require bot/session tokens; KNOTIA therefore uses credential auth.
- Server creation and joining by invite require a user session token. A bot
  can only operate in servers it has been invited to.
- Leaving a guild and topic operations are unsupported for Fluxer (`501
  not_supported`); delete-message forwards the `channel_id` query required by
  Fluxer.

## 5. Zulip email + API key connection (v0.8.48)

1. `POST /api/v1/integrations/zulip/credentials` accepts `server_url`, `email`
   and `api_key`.
2. KNOTIA validates the server URL, verifies credentials with
   `GET <server>/api/v1/users/me` using HTTP Basic auth (`email:api_key`), and
   stores `api_base=<server>/api/v1`, `auth_mode=api_key`, `token_kind=api_key`,
   `credential_user=email`, external email handle and display name.
3. The API key is sent only to the configured Zulip server and never returned
   by API responses or rendered in the UI.

Normalized mapping:

- The connected organization is exposed as one community with
  `community_id: "org"`. Its name is derived from the server hostname.
- Subscribed, non-archived streams → channels (`channel_id` = stream ID, `name`,
  `topic` = stream description, `visibility` public/private).
- `GET /channels/{id}/topics` → `{ topics: [{ name, max_id }] }`.
- Channel messages accept a `topic` filter; sending requires `content` and
  optional `topic` (defaults to `general`), sent as form data
  `type=stream&to=<stream_id>&topic=…&content=…`.
- Channel create uses `POST /channels/create` and falls back to
  `POST /users/me/subscriptions` on older servers; edit/archive use
  `PATCH/DELETE /streams/{id}`.
- Members come from `GET /users`.

Limitations: organization discovery, join/leave, invites and community
create/update/delete are not part of the Zulip workspace and return `501
not_supported`; available operations also depend on the connected Zulip
server version and user/bot permissions.

## 6. Settings

| Key | Env | Description | Runtime |
| --- | --- | --- | --- |
| `linoa_client_id` | `KNOTIA_LINOA_CLIENT_ID` | Default public OAuth client ID | yes |
| `linoa_default_server` | `KNOTIA_LINOA_DEFAULT_SERVER` | Default Linoa server URL shown in the connect form | yes |
| `linoa_redirect_uri` | `KNOTIA_LINOA_REDIRECT_URI` | Override for the callback URL (default: `<instance_url>/api/v1/integrations/linoa/callback`) | yes |
| `fluxer_default_server` | `KNOTIA_FLUXER_DEFAULT_SERVER` | Default Fluxer server URL (`https://fluxer.com` when unset) | yes |
| `zulip_default_server` | `KNOTIA_ZULIP_DEFAULT_SERVER` | Default Zulip server URL shown in the connect form | yes |

## 7. API

All endpoints except the OAuth callback require a KNOTIA session/API token.
The callback is bound to the account through the server-side OAuth state.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/integrations` | Providers + token-free connections |
| `POST` | `/api/v1/integrations/{provider}/connect` | Start OAuth (`server_url`, `client_id`, `frontend_base`, `popup`) |
| `POST` | `/api/v1/integrations/{provider}/credentials` | Connect with token/API key (`server_url`, `token`, `token_kind`, `email`, `api_key`) |
| `GET` | `/api/v1/integrations/{provider}/callback` | OAuth callback |
| `DELETE` | `/api/v1/integrations/{provider}/connection` | Revoke (OAuth only) + remove connection |
| `GET` | `/api/v1/integrations/{provider}/me` | External user profile |
| `GET` | `/api/v1/integrations/{provider}/discover` | Public community search (`q`, `limit`) |
| `GET/POST` | `/api/v1/integrations/{provider}/communities` | List / create communities |
| `GET/PATCH/DELETE` | `/api/v1/integrations/{provider}/communities/{communityID}` | Community detail / update / delete |
| `POST` | `/api/v1/integrations/{provider}/communities/{communityID}/join` | Join (optional `invite_code`, `message`) |
| `POST` | `/api/v1/integrations/{provider}/communities/{communityID}/leave` | Leave |
| `GET` | `/api/v1/integrations/{provider}/communities/{communityID}/members` | Members (`limit`) |
| `GET/POST` | `/api/v1/integrations/{provider}/communities/{communityID}/invites` | List / create invites (`max_uses`, `expires_at`) |
| `DELETE` | `/api/v1/integrations/{provider}/communities/{communityID}/invites/{inviteID}` | Revoke invite |
| `POST` | `/api/v1/integrations/{provider}/communities/{communityID}/channels` | Create channel |
| `PATCH/DELETE` | `/api/v1/integrations/{provider}/channels/{channelID}` | Update / delete channel |
| `GET` | `/api/v1/integrations/{provider}/channels/{channelID}/topics` | List topics (Zulip) |
| `GET/POST` | `/api/v1/integrations/{provider}/channels/{channelID}/messages` | List events (`limit`, `before_seq`, `after_seq`, `topic`) / send message (`content`, optional `topic`) |
| `DELETE` | `/api/v1/integrations/{provider}/messages/{eventID}` | Delete message (optional `channel_id` for Fluxer) |

Every mutating Linoa request carries a generated `Linoa-Idempotency-Key`
(32 hex chars). Upstream status/error codes are mapped without turning an
external 401 into a KNOTIA logout; credential failures surface as
`integration_reconnect_required`.

## 8. Persistence & security

- `model.ExternalIntegration` stores account ID, provider, server URL, resolved
  API base, auth mode, token kind, credential user, client ID, external user
  profile, scope, access/refresh tokens (or token/API key as AccessToken),
  expiry, last error and timestamps. It is persisted in the JSON / PostgreSQL
  state snapshot (`external_integrations`).
- Tokens and API keys are never returned by the API or rendered in the UI. The
  state file already contains sensitive credentials (password hashes, tokens)
  and must be protected accordingly.
- External server URLs must be `https://`; loopback `http://localhost`,
  `127.0.0.1` and `[::1]` are accepted for local development only.
- The OAuth state is one-time, expires after 10 minutes and binds the callback
  to the initiating KNOTIA account and validated frontend origin.
- Credential connections do not perform remote token revocation on disconnect;
  the local connection record is removed. Users should revoke tokens in the
  external service if needed.
- Linoa E2EE personal DMs are out of scope; the integration covers community
  channels and management operations.
