# Interoperability — AT Protocol Adapter

- Spec: `interoperability/atproto`
- Protocol: AT Protocol (Bluesky, PDS, Lexicon)
- Priority: 2
- Version: 0.8 (reads, identity proofs, PDS sessions, repository writes, OAuth login, session persistence, image uploads and quote embeds implemented)

## 1. Scope

Connect KNOTIA with AT Protocol services (Bluesky and other PDS/AppView implementations).

| Operation | Target support | v0.1 |
| --- | --- | --- |
| Profile fetch | full | public AppView `app.bsky.actor.getProfile` |
| Post fetch | full | public AppView `app.bsky.feed.getPosts` |
| Publish | full (requires session) | planned |
| Reply | full | planned |
| Follow | full | planned |
| Like | full | planned |
| Emoji reaction | unsupported (not native) | refused |
| Repost | full | planned |
| Quote | partial | planned (embed records) |
| Delete | full (record delete) | planned |
| Search | partial | later |

**Supported visibilities:** `public` only. AT Protocol repositories are public; non-public posts are refused rather than widened.

## 2. Identity

- Repository identifier: DID (`did:plc:…`, `did:web:…`).
- Human handle: `user.bsky.social` (or custom domain).
- Linking requires DID/handle verification (`atproto-did` proof method).
- Bsky handles omit the `@` in KNOTIA representations; explicit prefix `atproto:` avoids ambiguity with ActivityPub handles.

## 3. Record Mapping

| AT Protocol | KNOTIA |
| --- | --- |
| `app.bsky.actor.profile` | Profile (`displayName`, `description`, `avatar`) |
| `app.bsky.feed.post` | Post (`text`, `createdAt`) |
| post `reply.parent.uri` | `in_reply_to` |
| post facets (links, mentions, tags) | `tags`, `mentions`, links |
| `app.bsky.feed.like` | Reaction `like` |
| `app.bsky.feed.repost` | Reaction `repost` |
| `app.bsky.graph.follow` | Follow |

- AT URI (`at://did/app.bsky.feed.post/rkey`) is `source_object_id`; CID is `signature_reference`.
- `createdAt` maps to `original_timestamp`.

## 4. Lexicon Awareness

- Mapping is driven by NSID/record type.
- Unknown record types are preserved raw and not surfaced as posts.
- Adapter capabilities are declared explicitly; Lexicon extensions do not implicitly widen supported operations.

## 5. Writes (planned)

- Authentication via OAuth / PDS session.
- `com.atproto.repo.createRecord` / `deleteRecord` / `putRecord`.
- Replies, likes, reposts and follows written as repository records.

## 5.1 Implementation (v0.5)

- **Identity proof (`atproto-did`):** an identifier (handle or DID) is linked only when the handle resolves to a DID via `com.atproto.identity.resolveHandle`, the DID document (PLC directory or `did:web`) lists the handle in `alsoKnownAs`, and the handle resolves back to the same DID. Handles are not restricted to `bsky.social`: custom-domain handles (for example `alice.example.com`) work when the standard AT Protocol handle records are configured (DNS TXT `_atproto.example.com` = `did=…` or `https://example.com/.well-known/atproto-did`), and the public AppView resolves them. Users whose custom handle cannot be resolved can enter their DID directly (`did:plc:…` / `did:web:…`); the PDS is then discovered from the DID document `#atproto_pds`.
- **PDS sessions:** `POST /api/v1/atproto/session` (authenticated) accepts `{identifier, app_password}`, resolves the PDS from the DID document `#atproto_pds` service, calls `com.atproto.server.createSession`, keeps `accessJwt`/`refreshJwt` in memory only (never returned or persisted), and is accepted only if the resulting DID/handle matches a verified linked AT Protocol identity. A `401` triggers `com.atproto.server.refreshSession` and one retry.
- **Repository writes:** posts → `app.bsky.feed.post` (`text`, `createdAt`, hashtag `facets`, `reply.root/parent`, `embed.record` quotes); likes → `app.bsky.feed.like`; reposts → `app.bsky.feed.repost`; follows → `app.bsky.graph.follow`; deletes → `com.atproto.repo.deleteRecord`. Non-public visibilities and emoji reactions are refused. Post text is validated against the standard AT Protocol post lexicon limits (Bluesky-compatible): at most **300 graphemes** and **3000 UTF-8 bytes**; attachments are rejected by this text-only adapter.
- **Inbound mapping:** posts via `app.bsky.feed.getPosts` including `facets` (hashtag/mention) and `embed.record` quote references.
- **Jetstream ingestion (`server/atproto`, v0.8.11):** a background service connects to a Jetstream WebSocket endpoint (default `wss://jetstream2.us-east.bsky.network/subscribe`, overridable via admin `ws://` / `wss://` AT Protocol relays or `KNOTIA_ATPROTO_JETSTREAM`) filtered to `wantedCollections=app.bsky.feed.post&format=json`. Each cycle reads a bounded window/batch, maps `create` records into KNOTIA posts (text, `facets` hashtags/mentions, reply parent, `embed.record` / record-with-media quotes, `createdAt`, CID) and refreshes cached posts for `update` records. Author profiles are resolved through the configured AppView and cached for 10 minutes with a DID fallback. Reply notifications are created when the parent is a local post. The cached remote AT Protocol timeline is pruned to the newest 500 posts (local KNOTIA posts are never pruned).
- **Web UI (v0.5):** Settings → AT Protocol card lets users link a handle/DID (public bidirectional verification) and create an app-password PDS session. After the session exists, public posts cross-post to AT Protocol through the account's PDS (Bluesky, Blacksky, or self-hosted) and replies/likes/reposts on AT Protocol posts are written through that PDS.
- **AT Protocol architecture (v0.8.23 clarification):** AT Protocol is not a
  single Bluesky server. Each account has a DID and a **PDS** (Personal Data
  Server, advertised as `#atproto_pds` in the DID document). Writing a record
  with `com.atproto.repo.createRecord` to that PDS is "posting to AT
  Protocol". AppViews such as Bluesky (`public.api.bsky.app`) and Blacksky
  (`api.blacksky.community`) index the shared AT Protocol network and present
  those records; there is no separate per-AppView publish endpoint. KNOTIA
  resolves the PDS from the handle/DID and never hardcodes bsky.social for
  writes, so Bluesky, Blacksky, and self-hosted PDS accounts all work with
  the same `app.bsky.feed.post` write. Blacksky's custom AppView-hosted
  community posts (`community.blacksky.feed.*`) are a separate private
  lexicon stored at the AppView rather than a PDS, and are not implemented.
- **Per-user configuration only (v0.8.27):** AT Protocol posting is
  configured by each user in **Settings → 連携・Identity → AT Protocol**:
  link a verified handle/DID (`atproto-did` proof) and create a PDS session
  with that account's password / app password. There is no server-level
  shared AT Protocol bridge or `atproto_bridge_*` admin setting; each user
  posts as their own AT Protocol account. App-password sessions live only in
  server memory per account; OAuth sessions can be persisted across restarts
  (v0.8.51, see below). Tokens are never returned by APIs. The session's PDS
  endpoint comes from the DID document `#atproto_pds`, so Bluesky, Blacksky,
  and self-hosted PDS accounts work through the same code path.
- **OAuth and one-step login (v0.8.50):** Settings → 連携・Identity → AT Protocol
  offers 「Bluesky でログイン」. `POST /api/v1/atproto/oauth/start`
  (`{identifier}`) resolves the handle/DID to its PDS, fetches the
  `/.well-known/oauth-protected-resource` and
  `/.well-known/oauth-authorization-server` metadata, creates a PKCE (S256)
  verifier + one-time `state` + ES256 DPoP key, performs a PAR request with
  DPoP (handling `DPoP-Nonce` challenges), and returns `authorize_url` using
  `client_id` + `request_uri`. The public client metadata document is served
  at `GET /api/v1/atproto/oauth/client-metadata.json` (`client_id` =
  `<instance_url>/api/v1/atproto/oauth/client-metadata.json`; public client
  with `token_endpoint_auth_method: none`, `dpop_bound_access_tokens: true`,
  scope `atproto transition:generic`). `http://localhost` instances use the AT
  Protocol virtual metadata exception
  (`http://localhost?redirect_uri=…&scope=…`); other HTTP (non-HTTPS)
  instances disable OAuth and fall back to app passwords.
  `GET /api/v1/atproto/oauth/callback` consumes the one-time state, exchanges
  the code at the token endpoint with DPoP + code verifier, verifies `iss`,
  `sub` (must equal the resolved DID), `token_type` DPoP and the `atproto`
  scope, stores the DPoP-bound access/refresh tokens in memory and, when
  `atproto_persist_sessions` is enabled (default), persists them with the DPoP
  private key in the server state snapshot (JSON / PostgreSQL) so the session
  survives restarts. It refreshes tokens with rotation on 401, persists rotated
  tokens, and sends `Authorization: DPoP …` plus DPoP proofs to PDS XRPC
  calls. Successful OAuth (and app-password) login
  automatically creates a verified linked Identity (`atproto-oauth` /
  `atproto-password`); a mismatched existing AT Protocol identity is rejected
  with 409 to avoid account mix-ups.
- **Session persistence and startup restore (v0.8.51):** OAuth sessions are
  stored in `model.ATProtoSession` (`atproto_sessions` in the state snapshot)
  containing DID, handle, PDS, access/refresh tokens, token expiry, token
  endpoint, client ID and the DPoP private key (base64url scalar). On startup
  `RestoreSessions` loads them, installs them in memory and refreshes tokens
  that are expired or within 45 seconds of expiry; revoked refresh tokens drop
  the session and its stored record, while transient network errors keep the
  session for a later retry. Admin setting `atproto_persist_sessions` (env
  `KNOTIA_ATPROTO_PERSIST_SESSIONS`, default true) controls persistence:
  disabling deletes stored OAuth records (active memory sessions continue
  until logout/restart), and re-enabling immediately saves active OAuth
  sessions. App-password sessions and `POST /api/v1/atproto/session` are never
  persisted, and a password login replaces/removes any stored OAuth record for
  that account.
- **Session status and logout:** `GET /api/v1/atproto/session` (authenticated)
  returns `{connected, did?, handle?, pds?, auth_method?, oauth_available,
  persist_enabled?, persisted?}` for the current account's PDS session without
  exposing tokens. `POST /api/v1/atproto/session` (`{identifier, app_password}`)
  logs in with a single request and auto-links the verified Identity;
  `DELETE /api/v1/atproto/session` logs out and deletes any persisted OAuth
  record. The home composer's AT Protocol destination is enabled only when
  both the linked Identity and PDS session are active.
- **Images and quotes (v0.8.52):** `Publish` attaches up to 4 images from
  KNOTIA uploaded media (`/media/{id}`, loaded through the configured media
  storage with the uploader's content type). Images must be JPEG, PNG, WebP
  or GIF and at most 2,000,000 bytes each. Each image is uploaded with
  `com.atproto.repo.uploadBlob` (raw body and original content type) and
  embedded as `app.bsky.embed.images` with `alt` (KNOTIA attachment
  description) and `aspectRatio` when width/height are known. Quote posts use
  `app.bsky.embed.record` for an AT Protocol target (resolved CID); when images
  and a quote are combined the embed is `app.bsky.embed.recordWithMedia` with
  the record wrapper and images media. External attachment URLs, videos,
  audio, more than 4 images and images over 2 MB are rejected before creating
  the post record. KNOTIA native posts quoted into AT Protocol do not produce a
  quote embed (only AT Protocol records have a URI/CID); text and images are
  still published. Unreferenced blobs are cleaned up by the PDS.
- **Limits:** posts are public through the standard `app.bsky.feed.post`
  record; text is limited to 300 graphemes and 3000 UTF-8 bytes (grapheme
  clusters such as family emoji count as one grapheme, and the byte limit is
  enforced independently) and up to 4 images (JPEG/PNG/WebP/GIF, at most 2 MB
  each, ALT text supported). Polls, video/audio attachments and external link
  cards are unsupported. Replies, likes, reposts and follows use existing AT
  Protocol records through the user's own PDS session.
- **Deletion (v0.8.29):** deleting a native post deletes its linked
  `app.bsky.feed.post` record via `com.atproto.repo.deleteRecord` using the
  author's PDS session and the stored publish delivery URI. If the session is
  absent or the request fails, the deletion failure is recorded/reported while
  the local post is still deleted.
- **Not yet:** confidential-client OAuth (`private_key_jwt`), record
  replacement/editing, video/audio uploads, external link cards, polls, and
  Blacksky/AppView-specific custom lexicons (`community.blacksky.feed.*`).

## 6. Limitations

- No native emoji reactions; emoji reactions are refused (no like fallback is attempted for AT Protocol in target capabilities unless explicitly enabled — conversion rules are decided by the Capability Manager, not the adapter).
- Non-public posts cannot be represented.
- Attachments are image-only (JPEG/PNG/WebP/GIF, max 4 images, max 2 MB each, from KNOTIA `/media/` uploads); videos, audio, polls and external link cards are not supported by this adapter. Quotes embed only AT Protocol posts (URI + CID); quoting a KNOTIA-native post into AT Protocol publishes its text/images without a quote embed.
- AT Protocol publishing requires a user's own account on some PDS
  (Bluesky, Blacksky, or self-hosted); there is no server-level shared bridge
  and no account-less global write. Users log in at Settings → 連携・Identity →
  AT Protocol with Bluesky OAuth or an app password. OAuth sessions are
  persisted by default and restored on restart, while app-password sessions
  live only in server memory and disappear on restart. OAuth requires an HTTPS
  public instance URL (or `http://localhost` virtual client metadata); other
  HTTP instances fall back to app-password login. Persisted OAuth state
  contains refresh tokens and a DPoP private key and must be protected like
  the rest of the state snapshot.
- Whether a given AppView (Bluesky, Blacksky, etc.) displays a PDS record is
  up to that AppView's indexing and moderation rules; KNOTIA writes the
  standard AT Protocol record to the user's PDS and cannot force a particular
  AppView to surface it. Blacksky's AppView-only community posts are not
  standard PDS records and are not supported by KNOTIA.
