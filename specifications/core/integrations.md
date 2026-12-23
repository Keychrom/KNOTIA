# KNOTIA Core — External Chat Integrations & Chat Workspace

- Spec: `core/integrations`
- Version: 0.1 (draft)

KNOTIA can connect each user account to external chat services and expose
their communities, channels and messages inside the Messages workspace. Linoa
is the first implemented provider (OAuth 2.0 Authorization Code + PKCE).
Fluxer and Zulip are registered as planned providers so additional services can
be implemented behind the same API and UI.

## 1. Chat workspace (v0.8.46)

The Messages view is a three-pane workspace while the rest of KNOTIA keeps its
normal shell:

- **Service rail:** KNOTIA DM, Linoa, Fluxer (準備中) and Zulip (準備中) icons,
  plus a settings shortcut and account avatar. Unread local DMs and Linoa
  reconnect warnings are badged on the rail.
- **List panel:** searchable local conversation list with a new-message button;
  for Linoa, a searchable community list that expands into channels and
  community management actions.
- **Main panel:** local DM thread/composer, Linoa channel chat/composer, the
  Linoa community management dashboard, or the preview empty state
  「新しいチャット（プレビュー）」.

Local DM behavior (direct/group conversations, unread counts, read markers,
attachments, delete, notifications) is unchanged. On narrow screens the rail
remains visible and the list/main panels swap based on whether a conversation
or community is open.

## 2. Provider registry

`server/integration` owns a provider registry. Each provider implements:

- `Descriptor()` — UI metadata (`id`, `name`, `status` `available|planned`,
  description, auth type, scopes, capabilities / planned capabilities, docs).
- OAuth-style connection methods (`Discover`, `AuthorizeURL`, `ExchangeCode`,
  `Refresh`, `Revoke`, `FetchMe`).
- `Do(ctx, conn, method, resource, query, body, idempotencyKey)` for normalized
  resources (`me`, `discover/communities`, `communities`,
  `communities/{id}`, `communities/{id}/channels`, `channels/{id}`,
  `communities/{id}/invites`, `communities/{id}/members`, `channels/{id}/messages`,
  `messages/{id}`, `communities/{id}/join|leave`).

Built-in providers:

| ID | Name | Status | Auth | Notes |
| --- | --- | --- | --- | --- |
| `linoa` | Linoa | available | OAuth 2.0 PKCE (`profile read write`) | Communities, channels, invites, members, channel messages |
| `fluxer` | Fluxer | planned | reserved | Discord-compatible chat; API/OAuth pending |
| `zulip` | Zulip | planned | reserved | Topic-based team chat; streams/topics/API key |

Planned providers are visible in the UI with 「準備中」; connect/proxy calls
return `501 provider_not_available`. Adding a new service requires a provider
implementation plus `Service.Register` — storage, API routes and settings
plumbing stay unchanged.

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

## 4. Settings

| Key | Env | Description | Runtime |
| --- | --- | --- | --- |
| `linoa_client_id` | `KNOTIA_LINOA_CLIENT_ID` | Default public OAuth client ID | yes |
| `linoa_default_server` | `KNOTIA_LINOA_DEFAULT_SERVER` | Default server URL shown in the connect form | yes |
| `linoa_redirect_uri` | `KNOTIA_LINOA_REDIRECT_URI` | Override for the callback URL (default: `<instance_url>/api/v1/integrations/linoa/callback`) | yes |

## 5. API

All endpoints except the OAuth callback require a KNOTIA session/API token.
The callback is bound to the account through the server-side OAuth state.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/integrations` | Providers + token-free connections |
| `POST` | `/api/v1/integrations/{provider}/connect` | Start OAuth (`server_url`, `client_id`, `frontend_base`, `popup`) |
| `GET` | `/api/v1/integrations/{provider}/callback` | OAuth callback |
| `DELETE` | `/api/v1/integrations/{provider}/connection` | Revoke + remove connection |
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
| `GET/POST` | `/api/v1/integrations/{provider}/channels/{channelID}/messages` | List events (`limit`, `before_seq`, `after_seq`) / send message (`content`) |
| `DELETE` | `/api/v1/integrations/{provider}/messages/{eventID}` | Delete message |

Every mutating Linoa request carries a generated `Linoa-Idempotency-Key`
(32 hex chars). Upstream status/error codes are mapped without turning an
external 401 into a KNOTIA logout; token failures surface as
`integration_reconnect_required`.

## 6. Persistence & security

- `model.ExternalIntegration` stores account ID, provider, server URL, client ID,
  external user profile, scope, access/refresh tokens, expiry, last error and
  timestamps. It is persisted in the JSON / PostgreSQL state snapshot
  (`external_integrations`).
- Tokens are never returned by the API or rendered in the UI. The state file
  already contains sensitive credentials (password hashes, tokens) and must be
  protected accordingly.
- Linoa server URLs must be `https://`; loopback `http://localhost`,
  `127.0.0.1` and `[::1]` are accepted for local development only.
- The OAuth state is one-time, expires after 10 minutes and binds the callback
  to the initiating KNOTIA account and validated frontend origin.
- Linoa E2EE personal DMs are out of scope; the integration covers community
  channels and management operations.
