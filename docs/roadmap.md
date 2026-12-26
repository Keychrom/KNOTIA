# KNOTIA Roadmap

This roadmap is a guide, not a promise. Each phase should leave KNOTIA runnable and self-hostable.

## Release versioning

From the next update onward, user-facing releases are numbered **v0.8.1,
v0.8.2, v0.8.3, …** (patch version increments on every update). Every release
adds one release-notes file at `server/release/releases/<version>.json`, which
is served by `GET /api/v1/updates` / `GET /api/v1/updates/{version}` and shown
in the in-app 更新履歴 page (`/updates`) with a dedicated page per version
(`/updates/<version>`). The running version lives in `server/release/release.go`
(`CurrentVersion`). See `specifications/core/updates.md`.

## v0.1 — Foundation

- [x] Repository structure, docs and specifications
- [x] Protocol-agnostic domain model (accounts, linked identities, posts, reactions, follows, notifications, deliveries)
- [x] In-memory store
- [x] Adapter contract, capability declarations, registry
- [x] Capability Manager with privacy refusal
- [x] Identity Resolver (identifier parsing + remote profile fetch)
- [x] Object Mapper with provenance preservation
- [x] Activity Router (post, reply, like, react, repost, follow, delete)
- [x] REST API v1 + CORS + error codes
- [x] KNP v0.1: instance discovery, Ed25519 instance keys, HTTP Signatures, embedded activity signatures, signed inbox, users/objects/followers endpoints
- [x] KNP v0.1 inbound activities: Create, Update, Delete, Follow, Accept, Reject, Like, EmojiReact, Announce (with deduplication)
- [x] KNP v0.1 outbound delivery: posts to remote followers, replies to remote instances, remote follow, reactions, delete propagation
- [x] Adapter read support: ActivityPub (WebFinger + actor/note), AT Protocol (public AppView)
- [x] SvelteKit web client (unified timeline, composer, capabilities, linked identities)
- [x] Single-service deployment: Go server serves the built web client (SPA) alongside the API and KNP
- [x] Dockerfile, docker-compose.yml, .env.example, self-hosting guide (Cloudflare Tunnel / Caddy / Nginx)
- [x] GitHub Actions CI (Go vet/test, web check/build, SDK typecheck, Docker build)
- [x] TypeScript SDK
- [x] Demo seed for simulated federation data

## v0.2 — Accounts, persistence & real-time

- [x] Password authentication (PBKDF2-HMAC-SHA256), sessions (HttpOnly cookie + Bearer), API tokens, first account becomes admin
- [x] Authorization: write endpoints require authentication and account ownership; admin role
- [x] Persistent state snapshot (`KNOTIA_STATE_FILE`, atomic JSON, periodic + graceful-shutdown save)
- [x] Real-time updates via Server-Sent Events (`GET /api/v1/stream`)
- [x] Web login/register, notifications tab, post deletion, live refresh
- [x] TypeScript SDK auth methods
- [x] Passkeys (WebAuthn) login
- [ ] PostgreSQL persistence (replace JSON snapshot)
- [x] KNP v0.2: persistent delivery queue with retries and dead-letter visibility (retry jobs survive restarts in v0.10)
- [x] KNP v0.2: key rotation with grace period, followers collection sync, server-level capability registry (v0.10)
- [x] KNP v0.2: remote profile refresh and remote fetch of objects on demand (v0.10)
- [ ] Bidirectional WebSocket gateway (SSE covers v0.2 real-time)
- [ ] Account settings, profile editing, avatar upload (S3-compatible)
- [ ] Identity key management with client-held keys (no mandatory server custody)

## v0.3 — ActivityPub federation

- [x] HTTP Signatures (draft-cavage, rsa-sha256) for inbound verification and outbound signing (per-account RSA-2048 actor keys)
- [x] WebFinger, Actor, inbox, outbox, followers/following and public object endpoints for native KNOTIA accounts
- [x] Inbound activity processing: Create (Note), Update, Delete, Follow, Undo, Accept/Reject, Like, Announce, EmojiReact
- [x] Outbound delivery: Create/Delete to remote ActivityPub followers and Accept replies, with delivery records and a retry attempt
- [x] Visibility mapping: public/unlisted/followers addressing, followers-only without Public collection, refused for mentioned/private
- [x] Signed end-to-end tests against a mock remote ActivityPub actor
- [x] Outbound Follow (WebFinger + signed Follow), Reply (Create with inReplyTo), Like, EmojiReact, Repost to external ActivityPub accounts
- [x] Shared inbox delivery (endpoints.sharedInbox with per-inbox deduplication) and remote actor cache refresh (10-minute TTL)
- [x] Proof-of-ownership verification for linking external ActivityPub accounts (`http-get`: 16+ character challenge in actor profile)
- [x] Remote media attachment mapping and SSRF-guarded media proxy (`/ap/media?url=…`, image/video/audio only, 10 MiB limit, no redirects)
- [ ] Real-world Mastodon/Misskey verification (requires live instances)

## v0.4 — Nostr

- [x] Relay pool (`go-nostr` SimplePool) with configurable relays (`KNOTIA_NOSTR_RELAYS`)
- [x] Read kind 0 metadata and kind 1 notes; NIP-10 reply target, hashtag/mention tags, npub/nprofile/note1/nevent1 identifiers
- [x] Event validation (event ID + Schnorr signature) and relay broadcast of client-signed events (`POST /api/v1/nostr/events`, author must match a verified linked identity)
- [x] Client-held key model: the server never stores `nsec`; adapter write methods return 501 and direct clients to client-signed publishing
- [x] Ownership proofs (`nostr-signature`: signed event with 16+ character challenge, 10-minute freshness) for Identity Linking
- [x] NIP-05 identifier resolution (`user@domain` → pubkey) and NIP-05-based linking
- [x] Tests against an in-process NIP-01 WebSocket relay (reads, publish, tamper rejection, proofs, NIP-05)
- [x] Web UI: Nostr key panel in Settings (NIP-07 extension or browser-stored nsec, generate/import/remove key), signed-challenge Identity Linking, and automatic cross-posting of public posts/replies to relays
- [x] Relay sync (`server/nostr`): contact list (kind 3) → followed authors' notes (kind 1) ingested into the timeline, plus reactions (kind 7) and reposts (kind 6) for cached Nostr notes; runs every 60 seconds for accounts with a verified Nostr identity
- [x] Global public note sync (v0.8.11): recent kind 1 notes from the configured relays are ingested even without a linked Nostr identity, with obvious encrypted/Base64 spam filtering and a startup run
- [x] Client-signed reactions (kind 7), reposts (kind 6) and replies (kind 1 with NIP-10 `e`/`p` tags) on remote Nostr posts from the Web UI
- [x] NIP-46 remote signer: `bunker://` URL / NIP-05 input in Settings using `nostr-tools` BunkerSigner (client key stored locally only) for pubkey, linking and signing
- [ ] Manual verification against live relays and a real NIP-46 bunker

## v0.4.1 — Foundation hardening

- [x] PostgreSQL persistence backend via `KNOTIA_DATABASE_URL` (`knotia_state` snapshot table); JSON file remains the default fallback
- [x] Login / registration rate limiting (in-memory sliding window, 429 + `Retry-After`, client IP via `CF-Connecting-IP` / `X-Forwarded-For`)
- [x] KNP delivery retry queue with backoff, attempt tracking and dead-letter flag; `GET /api/v1/deliveries?status=failed&dead_letter=1`
- [x] Passkeys (WebAuthn): register/login/list/delete endpoints, Settings management and login button, passkey stored per account with sign-counter updates; RP configured via `KNOTIA_RPID` / `KNOTIA_RP_ORIGINS`
- [x] KNP key rotation grace period, followers collection sync, server-level capability registry (v0.10)
- [ ] Normalized PostgreSQL schema (accounts/posts/... tables instead of snapshot)
- [ ] Real-world Mastodon/Misskey, live Nostr relay and NIP-46 bunker verification

## v0.5 — AT Protocol

- [x] PDS session handling with an app password (`POST /api/v1/atproto/session`): in-memory tokens, automatic `refreshSession` retry on 401, accepted only for a matching verified linked identity
- [x] DID and handle verification for identity linking (`atproto-did`: bidirectional `resolveHandle` ↔ DID document `alsoKnownAs` check, PLC directory / `did:web`)
- [x] Publish posts, replies (root/parent refs), likes, reposts, follows and deletes as repository records (`com.atproto.repo.createRecord` / `deleteRecord`)
- [x] Lexicon-aware mapping: `facets` (hashtag/mention) both ways, `embed.record` quotes inbound/outbound, 300-character limit, collections `app.bsky.feed.post|like|repost`, `app.bsky.graph.follow`
- [x] Quote posts / embeds where supported (`embed.record`)
- [x] Web UI for AT Protocol linking, PDS session setup (app password) and status display in Settings
- [ ] Full OAuth (DPoP/PKCE) flow (app-password PDS sessions are implemented instead)

## v0.6 — Search, discovery, admin & trust/safety

- [x] Admin console: overview stats, user list and role changes (last-admin guard), federation policy (open/allowlist with block/allow lists, enforced for KNP and ActivityPub inbound/outbound), delivery/dead-letter log with filters
- [x] Moderation reports: user report API (`POST /api/v1/reports`), admin list/filter, resolve/dismiss with notes, admin post removal, account disable/enable (revokes sessions and blocks login), last-admin/self-disable guards
- [x] Admin audit log (role changes, disable/enable, federation updates, report resolutions, admin post deletion) with `GET /api/v1/admin/audit` and Web UI tab
- [x] Unified notifications: per-protocol groups (`groups` with total/unread), `?protocol=` filter, and Web UI protocol filter chips
- [x] Search: posts + accounts + tag aggregation, `protocol` / `scope=local|all` filters, Web UI account results (in-memory search)
- [x] Rate limiting, instance block lists, audit logs
- [ ] PostgreSQL full-text search / OpenSearch integration
- [ ] Advanced abuse protection (spam heuristics, captcha, IP reputation)
- [ ] Real-world verification against live Mastodon/Misskey, Nostr relays and NIP-46 bunker

## v0.7 — Profiles, media & post editing

- [x] Profile editing: `PATCH /api/v1/accounts/me` (display name, bio, avatar URL), author snapshots on existing posts refreshed, ActivityPub actor `icon` updated
- [x] Local media uploads: `POST /api/v1/media` (content sniffing, disk storage under `KNOTIA_MEDIA_DIR`), `GET /media/{id}` with immutable caching and `nosniff`, `DELETE /api/v1/media/{id}` for the owner (v0.9 expands types to MP4/WebM/MP3 and limit to 25 MiB)
- [x] Post attachments: validated uploads tied to the owning account (up to 4 per post, alt text), absolute URLs on ActivityPub Notes and KNP objects
- [x] Post editing: `PATCH /api/v1/posts/{id}` for own native posts (content, CW, attachments, `edited` / `updated_at`) with Update delivery over KNP and ActivityPub
- [x] Web UI: profile editing form with avatar upload/image previews in the composer, inline post editing with "編集済み" marker
- [x] Media storage backends (S3-compatible via `KNOTIA_S3_*` env vars, local disk fallback), image dimension probing (JPEG/PNG/GIF/WebP), owner media library API/UI (v0.8.12); video/audio uploads shipped in v0.9
- [x] Post edit history: previous-version snapshots saved on edit, `GET /api/v1/posts/{id}/revisions`, Web UI history panel (v0.8.2)
- [x] Edit-window policy: `KNOTIA_EDIT_WINDOW` duration env var enforces an edit deadline with `403 edit_window_expired` (v0.8.12)

## v0.8 — RSS / Atom feeds

- [x] RSS 2.0 and Atom 1.0 parser (title, link/guid, author, published/updated, categories, enclosures/images, HTML stripped to text)
- [x] Feed subscriptions: `GET/POST /api/v1/feeds`, `DELETE /api/v1/feeds/{id}`, `POST /api/v1/feeds/{id}/refresh`; site-URL autodiscovery, ETag / Last-Modified conditional GET, per-feed status and error visibility
- [x] Periodic background refresh (15 minutes) and `GET /api/v1/feeds/items` for ingested posts; entries keep rss/atom provenance and are de-duplicated per feed
- [x] SSRF guard: only publicly routable hosts by default (dial-time IP check, redirect limit), 2 MiB limit; `KNOTIA_FEEDS_ALLOW_PRIVATE=1` opt-in for local feeds
- [x] Outbound feeds: `/feed.xml`, `/atom.xml`, `/users/{username}/feed.xml`, `/users/{username}/atom.xml` (public local posts only)
- [x] Capability matrix entries for RSS and Atom (read-only feed sources)
- [x] Web UI: Feeds view (subscribe, refresh, delete, status, ingested posts), RSS/Atom timeline filters and footer links
- [x] OPML import/export (`GET/POST /api/v1/feeds/opml`, Feeds view buttons) (v0.8.2)
- [x] WebSub/PubSubHubbub push: hub/self discovery, subscribe with synchronous verification, callback challenge echo, HMAC-SHA256 signed push ingestion, unsubscribe on delete, persisted subscriptions and Feeds UI status (v0.8.5)
- [x] Per-feed filtering rules: include/exclude keywords (max 20 each, ≤ 50 chars) and media-only filter applied during ingestion and WebSub pushes, `PATCH /api/v1/feeds/{id}`, Feeds view inline editor (v0.8.6)
- [x] Podcast enclosures / audio and video players: RSS enclosure, Media RSS content and Atom `link rel="enclosure"` mapped to post attachments (image/audio/video, up to 4) rendered with native players (v0.8.3)

## v0.9 — Polls, quote posts & video

- [x] Polls: `POST /api/v1/posts` accepts `poll` (2–4 options, `multiple`, `expires_in` 60s–30d); `POST /api/v1/posts/{id}/poll/vote` records one ballot per account (`option_ids`/`option_id`), updates counts atomically, rejects closed polls (`poll_closed`) and duplicate votes (`already_voted`), notifies the author
- [x] Poll results in `postView` (`poll`, `viewer_poll.total_votes/expired/my_votes`); ballots persisted in the state snapshot
- [x] Poll federation: KNP carries polls inside post objects; ActivityPub maps polls to `Question` (`oneOf`/`anyOf`, `endTime`, per-option `replies.totalItems`) inbound and outbound; adapter fan-out to protocols without poll support is recorded as refused
- [x] Quote posts: `quoted_post_id` on `POST /api/v1/posts` (comment or quote-only), quoted post embedded in `postView.quoted_post`, visibility clamped to the quoted post (never widened), KNP carries a `quoted_snapshot` for remote instances, ActivityPub uses `quote`, AT Protocol uses `embed.record` when the quoted post belongs to that protocol
- [x] Video and audio uploads: MP4/WebM video and MP3 audio accepted by `POST /api/v1/media` (25 MiB limit), rendered with native `<video>`/`<audio>` players in the timeline and composer previews
- [x] Web UI: poll composer (options, multiple choice, duration), inline poll voting/results with bars, quote action + composer preview, quoted post cards, media picker accepts video/audio
- [x] KNP federated poll votes (`Vote` activity): remote KNOTIA ballots are applied by the origin, a `poll_vote` notification is created, and authoritative counts are synced back to the voter instance and KNOTIA followers via `Update`
- [x] Poll editing before votes and closing polls (`PATCH /api/v1/posts/{id}` with `poll: {options, multiple, expires_in}` or `poll: {close: true}`), Web UI "投票を締め切る" button, recursive quote-of-quote embedding
- [ ] ActivityPub poll vote federation (not standardized by ActivityPub; remote AP polls stay read-only)
- [ ] Video transcoding and thumbnails

## v0.10 — KNP v0.2 hardening

- [x] KNP key rotation with grace period: `POST /api/v1/admin/knp/rotate-key` (default 7 days, configurable `grace_seconds` 60 s–90 days, admin only + audit log), key file persists active + retired public keys, `GET /knp/v1/keys/main` publishes `previousKeys`, verifiers accept retired keys until `validUntil` and refresh cached key documents on signature failure (rotation recovery); Admin console rotation button
- [x] Persistent KNP delivery retry queue: retry jobs (domain, signed activity, attempts, next attempt) are stored in the state snapshot and restored on restart; delivered/dead-lettered jobs are removed
- [x] Server-level capability advertisement: KNP discovery `protocols` lists the protocols registered in the adapter registry (KNOTIA, ActivityPub, Nostr, AT Protocol, RSS, Atom) alongside KNP activity `capabilities`
- [x] Followers collection metadata (`type: OrderedCollection`, `totalItems`, live `items`) and on-demand remote fetch APIs: `GET /api/v1/remote/profile?identifier=…`, `GET /api/v1/remote/post?protocol=…&id=…` (KNOTIA objects via `protocol=knotia&domain=…&id=…`)
- [x] Persistent retry queue for ActivityPub deliveries: failed AP deliveries are queued with the same backoff/dead-letter semantics, persisted in the state snapshot (protocol-tagged alongside KNP jobs) and resumed on restart; AP retry worker started with the server
- [x] Followers collection pagination and incremental sync: `/knp/v1/followers/{id}` supports `limit` (1–500), `offset` and stable `next` links; `?since=<RFC3339>` returns `added` / `removed` deltas from a persisted follow change log; KNP client `FetchFollowers` / `FetchFollowerChanges` follow pagination automatically
- [x] External adapter plugins: `KNOTIA_ADAPTER_PLUGINS` JSON config registers HTTP/JSON plugin adapters for arbitrary custom protocols (capabilities, fetch profile/post, publish/follow/like/react/repost/delete, ownership proof verification), usable in identity linking, capability matrix, publish fan-out and on-demand remote fetch
- [ ] Persistent retry queue for feeds/other transports (not needed: feed polling retries on next sync)
- [x] Plugin adapter sandboxing/isolation beyond HTTP process boundaries — v0.8.39

## v0.11 — Admin-managed relays

- [x] Admin relay management API (`GET/POST /api/v1/admin/relays`, `PATCH/DELETE /api/v1/admin/relays/{id}`) and Admin console "リレー" tab with protocol selector, label, enable/disable and delete; every change is persisted and written to the audit log (`relay.add` / `relay.update` / `relay.delete`)
- [x] **Nostr relays**: add/remove/toggle `ws://` / `wss://` relays; the adapter relay pool updates immediately for reads, client-signed event publishing and relay sync; when no relays are stored, `KNOTIA_NOSTR_RELAYS` or the built-in defaults apply; disabling every stored relay disables relay access
- [x] **ActivityPub relays**: add/remove/toggle relay actor URLs; public posts are delivered to the relay's inbox (Create / Update / Delete) with delivery records and the persistent retry queue; unlisted/followers/private posts are never sent to relays (visibility is never widened)
- [x] **AT Protocol relays/AppViews**: add/remove/toggle AppView/relay base URLs used for public reads (profiles, posts, handle resolution, post refs) with ordered fallback; empty list falls back to the public AppView (`https://public.api.bsky.app`)
- [x] **AT Protocol Jetstream relays** (v0.8.11): add/remove/toggle `ws://` / `wss://` Jetstream endpoints for real-time inbound public post ingestion; when none are configured the public Jetstream endpoint (or `KNOTIA_ATPROTO_JETSTREAM`) is used
- [x] ActivityPub relay subscription and inbound forwarding: `/inbox` → actor URL resolution, automatic Follow subscription from the admin actor, Undo on disable/remove, relay-signed forwarded activity acceptance and LitePub Announce dereferencing (v0.8.9)
- [x] ActivityPub relay Accept tracking (`relay_accept`, persisted `accepted_at`), persisted Follow state reused across restarts, 24h subscription renewal and Undo state cleanup (v0.8.12)
- [x] AT Protocol firehose/Jetstream relay ingestion (v0.8.11)

## v0.12 — Custom federation timeline tabs

- [x] Multi-protocol timeline filtering: `GET /api/v1/timeline?protocols=knotia,activitypub,nostr,atproto,rss,atom` (comma-separated, deduplicated, validated; works with `home`, `local` and `global` scopes; single `protocol=` remains supported)
- [x] Saved custom views per account: `GET /api/v1/timeline/views`, `POST /api/v1/timeline/views` (`{ "name", "protocols": [...] }`), `DELETE /api/v1/timeline/views/{id}`; names 1–40 characters, protocols restricted to KNOTIA / ActivityPub / Nostr / AT Protocol / RSS / Atom, max 20 views per account, duplicate names rejected (`409`), persisted in the state snapshot
- [x] Web UI: "+" button beside the refresh button in the home header opens a dialog to name the tab and choose protocols; saved tabs appear in the scope tab bar next to ホーム / ローカル / 連合; clicking a tab loads the filtered federation timeline; "×" deletes a tab
- [x] Reordering custom tabs and editing existing tabs in place (`PATCH /api/v1/timeline/views/{id}`, `POST /api/v1/timeline/views/reorder`, Web UI tab manager) (v0.8.2)

## v0.8.1 — Update history & release versioning

- [x] Release notes package (`server/release/`): one embedded JSON file per release (`releases/<version>.json`), semver ordering, validation, `CurrentVersion = "0.8.1"`
- [x] Public API: `GET /api/v1/updates` (current version, latest release, full list newest first) and `GET /api/v1/updates/{version}` (single release, 404 `not_found` for unknown versions); `/healthz` and `/api/v1/capabilities` advertise the running version
- [x] Web UI: 更新履歴 page (`/updates`) with expandable version rows and link icons, dedicated per-version page (`/updates/<version>`), in-app navigation via left nav / right sidebar お知らせ card / footer, deep-link and browser back/forward support (restored after login)
- [x] Version shown in the right footer (`KNOTIA v0.8.1`) and used for all future patch releases (0.8.2, …)
- [x] Spec (`specifications/core/updates.md`) and README/roadmap documentation

## v0.8.2 — Major update: edit history, tab manager, OPML, account archive

- [x] Post edit history: every edit that changes content, CW or attachments appends a persisted previous-version snapshot (`post_revisions`); `GET /api/v1/posts/{id}/revisions` (newest first; public posts readable, other visibilities owner/admin only); Web UI "編集済み" opens the history panel
- [x] Custom federation tab editing and reordering: `PATCH /api/v1/timeline/views/{id}` (name and/or protocols, conflict checks), `POST /api/v1/timeline/views/reorder` (exact permutation of the account's views); home header gear button opens a manager with up/down, edit and delete
- [x] Feed OPML import/export: `GET /api/v1/feeds/opml` (OPML 2.0 attachment of the caller's feeds), `POST /api/v1/feeds/opml` (raw XML or JSON-wrapped; nested outlines, max 512 KiB / 200 outlines, duplicate skip, per-feed errors); Feeds view buttons
- [x] Account export/import archive (`format: knotia-account-export`, v1): `GET /api/v1/accounts/me/export` and `POST /api/v1/accounts/me/import`; restores profile, native posts (original timestamps, visibility, tags, attachments, polls with votes reset; no federation delivery), feeds, timeline views and following; skips duplicates; never includes or overwrites credentials, tokens, passkeys or identity proofs; Settings → データ・移行 UI
- [x] Specs (`core/objects.md` §1.4, `core/timeline-views.md`, `core/account-export.md`, `interoperability/rss-atom.md`) and release notes `server/release/releases/0.8.2.json`

## v0.8.3 — Major update: bookmarks, mutes/blocks, podcast enclosures

- [x] Bookmarks: `POST/DELETE /api/v1/posts/{id}/bookmark`, `GET /api/v1/bookmarks`, per-viewer `bookmarked` flag in `postView`; persisted; Web UI bookmark button and ブックマーク view
- [x] Mutes: local account and keyword mutes (`GET/POST/DELETE /api/v1/mutes`), keyword 1–100 chars / max 100 per account, duplicates idempotent; hides muted actors and keyword matches from timeline, search, trends, feed items, account posts, notifications and bookmarks; Web UI buttons + Settings → 安全 → ミュート・ブロック
- [x] Blocks: bidirectional content hiding and interaction refusal (`403 blocked` for follow, reply, like/react/repost, poll vote, bookmark, direct post view), `GET/POST/DELETE /api/v1/blocks`; persisted; Settings management UI
- [x] Feed enclosures / podcasts: RSS `<enclosure>`, Media RSS `<media:content>`, Atom `<link rel="enclosure">` mapped to up to 4 attachments (image/audio/video, media type inferred from extension when missing/generic); Web UI renders with existing media players
- [x] Specs (`core/safety.md`, `interoperability/rss-atom.md`) and release notes `server/release/releases/0.8.3.json`

## v0.8.4 — Major update: direct messages (1:1 & group)

- [x] Local direct messages between accounts on the same instance (not federated, server-side storage; E2EE remains future work): conversations (`direct` unique per pair, `group` up to 20 participants with optional title ≤ 80 chars), messages (≤ 4000 chars, up to 4 http(s)/`/media/{id}` attachments), own-message delete, per-participant read markers and unread counts
- [x] DM API: `GET/POST /api/v1/dm/conversations`, `GET /api/v1/dm/conversations/{id}`, `GET/POST /api/v1/dm/conversations/{id}/messages` (`limit`/`before`), `POST /api/v1/dm/conversations/{id}/read`, `DELETE /api/v1/dm/messages/{id}`; participants-only access (`404` otherwise), block enforcement (`403 blocked`), validation; persisted in the state snapshot (`conversations`, `direct_messages`, `dm_reads`)
- [x] DM notifications (`type: direct_message` with `conversation_id`) and SSE refresh topics for conversation list, active thread and unread badges
- [x] Web UI: メッセージ nav with unread badge, conversation list, thread bubbles with group sender names/attachments/media players, auto-scroll and auto-read, composer (Enter to send, Shift+Enter newline, media upload), new message / group modal, notification 「開く」 action
- [x] Specs (`core/direct-messages.md`) and release notes `server/release/releases/0.8.4.json`

## v0.8.5 — Major update: drafts, scheduled posts & WebSub

- [x] Drafts and scheduled posts: create/update/delete/publish API (`GET/POST /api/v1/drafts`, `GET/PUT/DELETE /api/v1/drafts/{id}`, `POST /api/v1/drafts/{id}/publish`), content/CW/visibility/attachments (≤ 4)/quote/poll (`expires_in` relative to publish time)/`scheduled_at` (future, ≤ 366 days), `draft`/`scheduled`/`failed` statuses, persisted in the snapshot (`drafts`)
- [x] Background scheduler: `ProcessDueScheduled` at startup and every 30 seconds; publishes due posts via the normal router (federation deliveries included), creates a `scheduled_post` notification, deletes the draft on success; failures keep the draft with status `failed` + error
- [x] Web UI: composer 予約日時 input + 下書き保存 / 予約投稿 buttons, draft editing mode, 下書き・予約 nav with count badge and list (status, schedule, preview, edit/delete/publish/publish-now), SSE refresh for drafts
- [x] WebSub: RSS/Atom hub/self discovery, subscribe (sync verification), callback verification GET with challenge echo, HMAC-SHA256 signed push ingestion (no extra GET), unsubscribe on feed delete, persisted subscription secrets, feed `hub_url`/`websub_active`, Feeds view badge and real-time status
- [x] Specs (`core/drafts.md`, `interoperability/rss-atom.md` §4) and release notes `server/release/releases/0.8.5.json`

## v0.8.6 — Major update: user lists, saved searches & feed filters

- [x] User lists: private per-account lists (max 50, title ≤ 40 chars, description ≤ 200 chars), local/remote actor members (max 500), idempotent add, member removal, membership lookup via `contains_member_id`; API `GET/POST /api/v1/lists`, `GET/PATCH/DELETE /api/v1/lists/{id}`, `POST /api/v1/lists/{id}/members`, `DELETE /api/v1/lists/{id}/members/{memberId}`, `GET /api/v1/lists/{id}/timeline` (member-authored posts, viewer mute/block filters applied); persisted (`lists`, `list_members`)
- [x] Web UI lists: リスト nav, list index with create/edit modal, list detail with member chips/removal and member timeline, post action 「リストに追加」 modal with per-list checkboxes
- [x] Saved searches: `GET/POST /api/v1/saved-searches`, `DELETE /api/v1/saved-searches/{id}`, 1–200 char queries, case-insensitive dedupe, max 50 per account, persisted; search view chips and 「この検索を保存」
- [x] Per-feed filters: `Feed.include_keywords`, `Feed.exclude_keywords`, `Feed.require_media` with `PATCH /api/v1/feeds/{id}` validation; applied in ingestion/WebSub push before post creation; Feeds view inline editor and summary badge
- [x] Specs (`core/lists.md`, `core/saved-searches.md`, `interoperability/rss-atom.md` §5) and release notes `server/release/releases/0.8.6.json`

## v0.8.7 — Major update: feedback corner, admin announcements & notification read

- [x] Feedback corner: authenticated users submit bug/feature/other feedback (optional subject ≤ 80 chars, message 1–2000 chars, 10/hour per-account rate limit); own submission history shows status and admin reply; API `POST/GET /api/v1/feedback`; persisted (`feedback`)
- [x] Admin feedback inbox: `GET /api/v1/admin/feedback` (status/category filters, reporter info, open_count/total), `PATCH /api/v1/admin/feedback/{id}` (status open/in_progress/resolved/dismissed, admin reply ≤ 2000 chars); audit `feedback.update`; `feedback_update` notification with `feedback_id` for the submitter; admin overview `feedback_open`; admin console フィードバック tab with filters, inline status select and reply editor
- [x] Single notification read: `POST /api/v1/notifications/{id}/read` (owner only) and 「既読」 action in the notifications list; `feedback_update` notifications have an 「開く」 action to the feedback view
- [x] Instance announcements: admin CRUD (`GET/POST /api/v1/admin/announcements`, `PATCH/DELETE /api/v1/admin/announcements/{id}`) with title ≤ 80 chars, body ≤ 1000 chars, active flag and optional expiry; audit entries; active endpoint `GET /api/v1/announcements`; SSE refresh; admin console お知らせ tab; dismissible user banners persisted in `localStorage`
- [x] Specs (`core/feedback.md`, `core/announcements.md`) and release notes `server/release/releases/0.8.7.json`

## v0.8.8 — Major update: threads, user profiles & follow management

- [x] Thread view: `GET /api/v1/posts/{id}/thread` returns ancestors (oldest first, max 50 hops), focused post, and depth-tagged descendant replies (chronological siblings, max depth 20 / 300 replies); viewer mute/block rules applied, blocked target → `403 blocked`, missing/deleted → `404`; Web UI thread view with back navigation and auto-refresh after replies
- [x] User profile pages: clicking post avatar/author opens a profile view; local accounts show bio/stats/posts with follow/unfollow and 「メッセージ」; remote actors use author snapshot + best-effort `GET /api/v1/remote/profile` + `GET /api/v1/actors/posts` and follow/unfollow
- [x] Follow management: `GET /api/v1/accounts/me/following`, `GET /api/v1/accounts/me/followers`, `DELETE /api/v1/follows/{id}` (owner only, records removal in follow change log); account view exposes viewer-specific `is_following` / `follow_id`; own profile stats open following/followers modal with profile navigation and unfollow
- [x] Actor posts API `GET /api/v1/actors/posts` (protocol/id/handle/local_account_id, mute/block filtering, follow state)
- [x] Specs (`core/threads.md`, `core/follows.md`) and release notes `server/release/releases/0.8.8.json`

## v0.8.9 — ActivityPub relay federation fix

- [x] Relay URL resolution: `/inbox` (or alias) relay URLs resolve to the canonical relay actor document (e.g. `https://relay.fedibird.com/inbox` → `/actor`) and the stored relay URL is rewritten
- [x] Relay Follow subscription handshake from the admin actor on add/enable/startup (`relay_follow` delivery records, deduplicated per process) and Undo Follow on disable/delete (`relay_unfollow`)
- [x] Inbound relay forwarding: requests signed by an enabled configured relay actor are accepted when the activity actor is the original remote author; original actor resolved and applied normally; LitePub/FEP-1b12 relay Announce wrappers dereferenced and ingested; non-relay signer/actor mismatches still rejected
- [x] Tests: relay URL normalization + Follow/Undo sync, relay-signed forwarded Create ingestion
- [x] Spec (`interoperability/relays.md` §3.2) and release notes `server/release/releases/0.8.9.json`

## v0.8.10 — ActivityPub relay inbox URL style

- [x] ActivityPub relays now store and deliver to Mastodon / Misskey-style `/inbox` URLs instead of rewriting them to Pleroma / Akkoma actor URLs
- [x] A relay actor URL entered by an admin is converted to the inbox URL advertised by the relay actor document; Follow subscription and Undo use that inbox URL
- [x] Admin relay UI, API validation message, spec §3.2, READMEs and release notes updated
- [x] Tests cover stored `/inbox` URL, Public-object Follow delivery to the inbox, and inbound relay forwarding

## v0.8.11 — Major update: Nostr & AT Protocol inbound federation

- [x] Nostr global public note ingestion without a linked identity: startup + 60s background sync from configured relays, 24h initial lookback, incremental cursor, reply notifications, encrypted/Base64 spam filtering, 60s sync timeout
- [x] Nostr adapter `FetchRecentNotes` (public kind 1 query), service `SyncGlobal`, parallel per-relay queries with 7s timeout, batched kind 0 metadata lookup, and idempotency/spam-filter tests against an in-process relay
- [x] AT Protocol Jetstream ingestion service (`server/atproto`): connects to public or admin-configured `ws://` / `wss://` endpoints, requested `app.bsky.feed.post` collection, JSON format, bounded batch/window per cycle
- [x] AT Protocol mapping: text, facets (hashtags/mentions), reply parent, quotes (`embed.record` and record-with-media), timestamps, CID; AppView profile lookup with 10-minute cache and fallback profile
- [x] AT Protocol duplicate handling and in-place refresh for `update` records; reply notifications for local parent posts; oldest-first pruning to 500 cached remote posts (`PruneProtocolPosts`, local posts protected)
- [x] Admin relay API/UI accepts `ws://` / `wss://` AT Protocol URLs as Jetstream endpoints while `http(s)` URLs remain AppView read bases; `KNOTIA_ATPROTO_JETSTREAM` overrides the default public Jetstream endpoint
- [x] Tests: Jetstream WebSocket mock ingestion, query params, profile cache, duplicate idempotency, relay URL validation, store retention
- [x] Specs, roadmap, READMEs and release notes `server/release/releases/0.8.11.json`

## v0.8.12 — Major update: S3-compatible media storage, media library, relay lifecycle & edit window

- [x] Media storage abstraction (`server/media`): `Local` disk backend and `S3` backend with AWS SigV4 PUT/GET/DELETE, path-style requests, configurable region/prefix/bucket/endpoint (`KNOTIA_S3_*`), startup validation and local fallback
- [x] Image dimension probing for JPEG / PNG / GIF / WebP (including a manual WebP VP8/VP8L/VP8X header parser); `width`/`height` saved on media records and returned by upload APIs
- [x] Owner media library: `GET /api/v1/media` (own uploads, URL, dimensions, storage backend, newest first), `DELETE /api/v1/media/{id}` backend-aware, Web UI Settings → メディアライブラリ tab with previews, metadata and deletion
- [x] Media records expose `storage` (`local`/`s3`) and existing local API behavior remains compatible (including `SetMediaDir`)
- [x] ActivityPub relay subscription lifecycle: persisted `follow_id` / `follow_sent_at` / `accepted_at`; inbound relay `Accept` marks accepted and logs `relay_accept`; persisted Follow reused after restart; 24h renewal; Undo clears stored state; admin relay UI shows accepted/waiting/unsubscribed
- [x] Edit-window policy: `KNOTIA_EDIT_WINDOW` Go duration; expired own native post edits return `403 edit_window_expired`; 0/unset remains unlimited
- [x] Tests: local/S3 storage round trips and SigV4 header, image dimensions (PNG + WebP), media list API, relay Accept/renewal/Undo, edit window
- [x] Specs (`core/media.md`, `core/objects.md`, `interoperability/relays.md`), roadmap, READMEs and release notes `server/release/releases/0.8.12.json`

## v0.8.13 — Major update: long-post collapse & admin-editable instance settings

- [x] Long post collapse in the Web UI: posts over 280 characters for Nostr (500 for other protocols) or more than 10 lines render collapsed with a 続きを読む button and a 折りたたむ toggle; quoted long posts also collapse (`expandedPosts` state, `.read-more` style)
- [x] Persisted instance config file (`KNOTIA_CONFIG_FILE`, default `var/settings.json`, 0600 atomic writes); environment variables remain defaults and the file overrides them
- [x] Admin Settings API: `GET /api/v1/admin/settings` returns grouped item definitions (label, env name, description, type, options, runtime vs restart, required, warning, value, default, source) and `PATCH /api/v1/admin/settings` validates and updates values with rollback on apply failure, audit action `settings.update`, SSE topic `settings`
- [x] Admin console インスタンス設定 tab renders all groups and edits bool/select/text/password/duration values with runtime/restart badges, warnings, default hints, discard and save
- [x] Runtime apply hooks: CORS origin, media backend (local/S3-compatible config), feeds allow-private, edit window, default Nostr relays, default AT Protocol Jetstream endpoint, WebAuthn RP ID/origins; startup-only values (listen address, domain, instance URL, web dir, KNP key file, state file, PostgreSQL URL, adapter plugins, demo) are read from the config file on the next restart
- [x] New env vars: `KNOTIA_CONFIG_FILE`, `KNOTIA_MEDIA_STORAGE` (local/s3; legacy S3 endpoint inference preserved)
- [x] Tests: settings file store round-trip, admin settings API permissions/validation/rollback/audit, plus Web type-check for the new UI
- [x] Spec (`core/settings.md`), READMEs and release notes `server/release/releases/0.8.13.json`

## v0.8.14 — Major update: Concrnt protocol integration (read-only)

- [x] Added `concrnt` protocol to the protocol model, capability matrix, timeline filters and custom timeline views
- [x] Concrnt adapter (`adapters/concrnt`): `.well-known/concrnt` server discovery, CIP-0 entity resolution (CCID → home server), profile fetch via `cckv://<ccid>/concrnt.world/profiles/main`, post fetch/mapping for plaintext/markdown/gfm/mfm/media/reply/reroute schemas (attachments, reply/quote targets, hashtags, signature reference)
- [x] Concrnt ingestion service (`server/concrnt`): queries public communities via `net.concrnt.core.query` (`parent=cckv://<domain>/concrnt.world/communities`), reads `net.concrnt.world.timeline.recent`, maps and stores new posts every 60 seconds + startup, creates reply notifications, dedupes and prunes to the newest 500 cached Concrnt posts
- [x] Admin relay management supports `concrnt` HTTP(S) server URLs (admin console option 「Concrnt（サーバー URL）」, group 「Concrnt サーバー」, protocol docs link to https://square.concrnt.net/protocol/); falls back to `KNOTIA_CONCRNT_SERVERS` or `https://ariake.concrnt.net`
- [x] Admin instance settings adds `concrnt_servers` runtime item
- [x] Web UI protocol labels/filters/custom tabs include Concrnt
- [x] Tests: Concrnt adapter discovery/resolve/profile/post/communities/timeline recent; ingestion service with mock server and idempotency; relay validation/hook
- [x] Spec (`interoperability/concrnt.md`, `interoperability/relays.md` §3.4), READMEs and release notes `server/release/releases/0.8.14.json`

## v0.8.15 — Major update: Concrnt communities, Arrival Lounge & community posting

- [x] Community discovery merges newest (`order=desc`) and oldest (`order=asc`) community pages (up to 200 per server), ensuring long-standing communities such as Arrival Lounge are included; live verified 199 communities on ariake including `arrival lounge`
- [x] Community metadata on posts: `model.CommunityInfo` (`uri`, `protocol`, `name`, `shortname`, `description`, `banner`, `icon`, `server`) resolved from post `distributes` and stored/returned as `post.community`; Web UI shows a community chip on post cards that opens the community view
- [x] Community API: `GET /api/v1/concrnt/communities` (public discovery across configured server URLs) and community filter `GET /api/v1/timeline?protocol=concrnt&community=<uri>`
- [x] Ingestion merges recent entries across all discovered communities in URI batches sorted by timestamp (up to 50 new posts/server/cycle) and prunes to 500 cached Concrnt posts
- [x] Client-signed Concrnt commit: `POST /api/v1/concrnt/commit` verifies envelope basic shape and forwards to author's home server `net.concrnt.core.commit`
- [x] Web UI Concrnt view: community cards (Arrival Lounge prioritized + search), community detail (banner/description/server/URI), community timeline, browser-held Concrnt identity (CCID/private key in localStorage only), @noble/curves secp256k1 Keccak256 signing, CCID derivation (bech32 `con` RIPEMD160(SHA256(pub))), time-based CDID, markdown message commit with home timeline + community distributes
- [x] Tests: adapter community metadata/commit/community list, service community ingestion, API communities/commit/community timeline filter
- [x] Specs (`interoperability/concrnt.md`), READMEs and release notes `server/release/releases/0.8.15.json`

## v0.8.16 — Concrnt identity in user settings & home-composer crossposting

- [x] Concrnt key/CCID setup moved from the Concrnt page into Settings → 連携・Identity → Concrnt (localStorage only, derived CCID, save/delete)
- [x] Settings Concrnt card shows the selected posting community and a button to open the Concrnt page to choose it
- [x] Concrnt community detail adds 「このコミュニティを投稿先にする」 (persisted in localStorage); 「ホームに戻って投稿」 shortcut
- [x] Home composer shows a Concrnt crosspost checkbox when a key and target community are configured; public text posts are signed client-side and committed to the target community in addition to KNOTIA (and optional Nostr mirror)
- [x] Concrnt page composer reuses the settings-managed key and links to Settings when unset
- [x] Release notes `server/release/releases/0.8.16.json`, spec/README updates

## v0.8.17 — Concrnt credential formats: subkeys, recovery phrase & master key

- [x] Accept the Concrnt client session token `concrnt-subkey <hex> <ccid>@<domain> -`: parse CCID/domain, derive CKID (bech32 `cck`), sign with CIP-13 `concrnt-ecrecover-subkey` proof and `key: cckv://<ccid>/keys/<ckid>`
- [x] Accept 12/24-word BIP39 recovery phrases (English / Japanese NFKD) via `@scure/bip39` + `@scure/bip32` Cosmos path `m/44'/118'/0'/0/0`; keep legacy 64-hex master key support; master credentials sign with `concrnt-ecrecover-direct`
- [x] `POST /api/v1/concrnt/commit` accepts both direct and subkey proofs, requiring subkey `key` to be the author's own `cckv://<ccid>/keys/...` document
- [x] Settings Concrnt card explains credential types, shows stored key kind, and clarifies bridge operator private keys are not user logins
- [x] Tests: adapter accepts valid subkey proof and rejects foreign-owner key reference; Node verification of mnemonic derivation, subkey CKID, recovered signature
- [x] Release notes `server/release/releases/0.8.17.json`, spec/README updates

## v0.8.18 — Major update: account migration (Move) across local, KNOTIA & ActivityPub

- [x] Account model migration state: `moved_to_handle`, `moved_to_account_id`, `moved_to_actor_url`, `moved_at`, `also_known_as`; migration result DTO
- [x] `POST /api/v1/accounts/me/move` (password-confirmed, audit `account.move`): target local KNOTIA, remote KNOTIA (`knotia:@user@domain`) or ActivityPub (`@user@domain`), rejecting self/already-moved targets
- [x] Local follower handover (`RedirectFollowee`): moves follow edges from old account to successor, collapses duplicate edges, records follow change log; target local account receives old ActivityPub actor URL in `alsoKnownAs`
- [x] KNP `Move` activity: outbound to remote KNOTIA follower instances (`DeliverMove`, persistent retry), inbound applies follower redirects; capability `move` advertised
- [x] ActivityPub `Move`: outbound to remote AP followers with successor actor object; actor document exposes `movedTo`/`alsoKnownAs`; inbound Move redirects local follow edges to successor actor
- [x] Moved-account protection: `403 account_moved` for create/reply/edit/delete; profile/account views show migration status; Web UI moved banner and Settings → データ・移行 move form (target, password, confirm dialog)
- [x] Tests: store redirect/dedupe/moved state, migration service local handover + alias + conflict, API move endpoint/password/moved guard/account view
- [x] Spec (`core/account-migration.md`), READMEs and release notes `server/release/releases/0.8.18.json`

## v0.8.19 — Major update: Matrix protocol (read-only public rooms, profiles & ingestion)

- [x] Matrix adapter (`adapters/matrix`): Client-Server API profile (`/_matrix/client/v3/profile`), public room directory (`/_matrix/client/v3/publicRooms`), room messages (`/_matrix/client/v3/rooms/{roomId}/messages`); `mxc://` avatar/media URL conversion via media download endpoint
- [x] Message mapping: `m.text` / `m.notice` / `m.emote` / `m.image` / `m.file` / `m.video` / `m.audio`, replies (`m.in_reply_to`), mentions (`m.mentions`), media attachments with mimetype/filename; capabilities are read-only (writes unsupported)
- [x] Matrix ingestion service (`server/matrix`): startup + 90s polling of world-readable / guest-joinable public rooms per homeserver, dedupe, reply notifications, newest 500 cached Matrix posts; access token or guest-registration fallback
- [x] Admin relays support `matrix` homeserver URLs; admin instance settings add `matrix_homeserver` and `matrix_access_token` (runtime); fallback to `KNOTIA_MATRIX_HOMESERVER` or `https://matrix.org`
- [x] Web UI protocol labels, home filter and custom tab views include Matrix; admin relay option 「Matrix（Homeserver URL）」
- [x] Tests: mock Matrix server ingestion (text + mxc image, profile, dedupe), relay validation; existing invalid-protocol tests updated for Matrix support
- [x] Spec (`interoperability/matrix.md`, `interoperability/relays.md` §3.5), settings catalogue, READMEs and release notes `server/release/releases/0.8.19.json`

## v0.8.20 — Major update: Matrix client (rooms, join, posting, replies & media)

- [x] Public Matrix API: `GET /api/v1/matrix/rooms` (configured-homeserver public directory with `server` validation and room `server` tags) and `GET /api/v1/matrix/rooms/{roomID}/messages` (mapped KNOTIA posts, token/guest message reads, limits, unknown-server rejection)
- [x] Browser Matrix Client-Server API library (`web/src/lib/matrix.ts`): client-held homeserver + access token in localStorage (never sent to KNOTIA), `whoami` validation, direct CORS requests to the homeserver, public/joined room discovery, room state metadata, recent messages, join/leave, text send, replies (`m.in_reply_to`), media upload + send with image dimensions, authenticated media download as blob URLs, mini profile cache and friendly Matrix error messages
- [x] Matrix page (`MatrixView.svelte` / `MatrixMedia.svelte`): 参加済みルーム / 公開ルーム tabs with search and homeserver selector, read-only preview without a token via the KNOTIA Matrix API, join/leave, timeline with sender names, reply context, encrypted-message placeholder, image/video/audio/file rendering, composer with reply target and file attachment
- [x] Settings → 連携・Identity → Matrix card: homeserver URL + access token (localStorage only), connection test via `whoami`, save/delete, link to the Matrix page
- [x] Web UI navigation and view routing include Matrix; capability notes clarify server-side read-only adapter vs browser-side writes
- [x] Tests: Matrix API public rooms/messages/validation, existing ingestion/profile tests; Svelte typecheck/build
- [x] Spec (`interoperability/matrix.md`), relays/settings docs, READMEs and release notes `server/release/releases/0.8.20.json`

## v0.8.21 — Major update: multi-destination composer, per-target results & Concrnt subkey fix

- [x] Composer protocol chips are now a real multi-select 「投稿先」 control (すべて / KNOTIA / ActivityPub / Nostr / AT Protocol / Concrnt / Matrix); selection persists in browser localStorage; unavailable destinations are disabled with setup hints
- [x] Timeline protocol filter separated from the composer and moved above the timeline as 「タイムライン表示」
- [x] `POST /api/v1/posts` accepts `targets` and the router gates KNP (`knotia`), ActivityPub (`activitypub`) and linked-identity (`atproto`, …) delivery; empty targets keep legacy behavior; unknown targets return 400
- [x] Per-target posting: KNOTIA/ActivityPub/AT Protocol through the server API, Nostr/Concrnt/Matrix client-side; Concrnt-only posts skip native post/ActivityPub; rich-content restrictions reported clearly; composer shows per-destination success/failure results with reasons (Concrnt shows CDID/CCID)
- [x] Matrix home destination room: choose from a joined room in the Matrix page, stored in browser localStorage, used by the composer Matrix destination
- [x] Concrnt subkey fix: accept `concrnt-subkey` v2 and legacy `concurrent-subkey`; token CCID is the account/master CCID (document author), CKID derived from the subkey public key, proof key `cckv://<account-ccid>/keys/<ckid>`; signature self-test recovers signer CKID; settings shows key kind, CCID, CKID, domain, proof type and self-test status
- [x] Tests: router delivery target gating and API target validation; Concrnt subkey parse/sign/recover Node verification; full Go/Svelte checks
- [x] Specs (`core/objects.md`, `interoperability/concrnt.md`, `interoperability/matrix.md`), READMEs and release notes `server/release/releases/0.8.21.json`

## v0.8.22 — Major update: zero-setup Nostr/AT Protocol bridges & immediate Concrnt timeline ingestion

- [x] Nostr instance bridge: auto-generated/persisted operator key (`var/nostr-bridge-key.json` / `KNOTIA_NOSTR_BRIDGE_KEY_FILE`), `POST /api/v1/nostr/bridge/post` signs kind 1 notes with `client`/hashtag tags and `— <name> (<handle>) via KNOTIA` attribution; 32 KiB limit; public text-only; personal key still preferred
- [x] AT Protocol instance bridge: admin settings `atproto_bridge_identifier` / `atproto_bridge_app_password` (env aliases), lazy/in-memory PDS session, router fallback when no verified linked identity, `GET /api/v1/bridges` status; respects 300 graphemes / 3000 bytes with grapheme-safe truncation + attribution; rejects media/polls/quotes; personal linked session still preferred
- [x] Personal AT Protocol publish now enforces grapheme/byte limits and rejects attachments instead of silently dropping them
- [x] Composer destination availability uses bridge status; Nostr/AT Protocol usable without per-user settings when bridges are available; Settings cards show bridge identity/status
- [x] Concrnt immediate local ingestion: `CommittedPost` adapter mapping + `IngestCommitted` service; commit API stores the post immediately and returns `post`, SSE refresh; Concrnt page reloads right after commit; idempotent with periodic sync
- [x] Tests: Nostr bridge key persistence/signing/relay publish, ATProto bridge limits/truncation/facets/attachment rejection, router bridge fallback, API bridge status/Nostr bridge endpoint, Concrnt committed mapping/ingestion idempotency
- [x] Docs/specs/env/release notes `server/release/releases/0.8.22.json`

## v0.8.23 — AT Protocol PDS generalization (Bluesky / Blacksky / self-hosted)

- [x] Clarified and generalized AT Protocol publishing as PDS-record writes (`com.atproto.repo.createRecord` of `app.bsky.feed.post`), not a Bluesky-only API; UI/status/error wording updated from Bluesky-specific to AT Protocol/PDS
- [x] Optional `atproto_bridge_pds` / `KNOTIA_ATPROTO_BRIDGE_PDS` override (runtime admin setting) for non-standard or self-hosted PDS deployments; blank continues to use `#atproto_pds` from the DID document
- [x] `GET /api/v1/bridges` now includes the resolved/configured bridge `pds` URL; Settings → 連携・Identity displays handle @ PDS
- [x] Tests: bridge publish through an explicit arbitrary/custom PDS using DID identifier; existing PDS/session/bridge tests; full checks
- [x] Spec/README/env/release notes `server/release/releases/0.8.23.json` (including Blacksky standard posts vs AppView-only `community.blacksky.feed.*`)

## v0.8.24 — Concrnt subkey persistence fix

- [x] Fixed Settings → Concrnt key form: the configured view previously replaced the input/Save button as soon as a pasted `concrnt-subkey` became locally valid, so the key could be used in-session but was never written to localStorage and disappeared on reload
- [x] Track persisted key (`knotia-concrnt-key`) separately from draft input; show preview + always-visible save button + unsaved warning until saved; auto-save valid key on blur; configured view only for a stored valid key
- [x] Spec, READMEs and release notes `server/release/releases/0.8.24.json`; full tests/check/build verified

## v0.8.25 — Account migration polish: media/DM handover & ActivityPub alsoKnownAs guidance

- [x] Local Move transfers uploaded media ownership to the successor (`TransferMediaOwnership`); URLs/posts stay valid and successor can manage the media library
- [x] Local Move transfers local DMs (`TransferDMs`): direct conversations transferred or merged chronologically with existing successor↔peer conversations, group participant replacement/dedup, sender snapshots and read states moved, self-conversation old↔successor removed; stats returned (`media_moved`, `dm_conversations_moved`, `dm_messages_moved`)
- [x] Remote ActivityPub Move prerequisite check: KNOTIA fetches target actor `alsoKnownAs` and rejects with actionable `400 invalid_input` before any mutation if old actor URL is missing/unverifiable; `accountView.actor_url` exposed and shown in Settings → データ・移行 guidance
- [x] Migration UI shows transferred media/DM counts and updated explanation for local vs remote limits
- [x] Tests: store media/DM transfer & merge, migration service local transfer, remote AP alsoKnownAs validation success/failure; full checks
- [x] Spec (`core/account-migration.md` v0.2), READMEs and release notes `server/release/releases/0.8.25.json`

## v0.8.26 — Account archive v2: media files & local DM export/import

- [x] Archive version 2 (v1 still importable): exports account media metadata + base64 file data and all local DM conversations/messages/attachments; secrets stay excluded
- [x] Media import restores files into configured storage under deterministic per-account IDs (idempotent re-import), validates type/25 MiB limits, probes image dimensions, and remaps `/media/{id}` attachments in posts and DMs
- [x] DM import maps exporting account to importing account, resolves local participants by ID/username/handle, merges direct conversations, matches groups by title+participants, dedupes messages, preserves timestamps and marks read; reports skipped items in errors
- [x] Import summary/UI/SSE updates include media/DM counts; archive body limit raised to 96 MiB; UI explains plaintext DM/media archive contents and v1 compatibility
- [x] Tests: archive v2 export/import with media data, media serving after import, post/DM attachment remap, DM idempotent re-import, existing v1-compatible export test updated to v2
- [x] Spec (`core/account-export.md` v0.2), READMEs and release notes `server/release/releases/0.8.26.json`

## v0.8.27 — AT Protocol per-user configuration (remove server-side bridge)

- [x] Removed instance-level AT Protocol bridge: `atproto_bridge_identifier` / `atproto_bridge_app_password` / `atproto_bridge_pds` admin settings, env vars, router fallback, `/api/v1/bridges` atproto status, startup bridge login and bridge adapter code
- [x] AT Protocol posting is now strictly per-user: verified linked Identity + per-account in-memory PDS session created via Settings → 連携・Identity; composer destination enabled only when both are active
- [x] Added `GET /api/v1/atproto/session` (auth) returning `{connected, did?, handle?, pds?}` without tokens; Settings card shows PDS session status and explains server-memory lifecycle
- [x] Kept AT Protocol limits (public text-only, 300 graphemes / 3000 bytes; attachments/polls/quotes rejected) and arbitrary PDS support via DID discovery
- [x] Tests: personal publish grapheme/byte limits and attachment rejection, session info, GET session status; removed bridge tests; full checks
- [x] Specs/docs/env/READMEs and release notes `server/release/releases/0.8.27.json`

## v0.8.28 — Custom-domain AT Protocol handle guidance

- [x] Confirmed custom-domain handles (e.g. `alice.example.com`) resolve through the standard AT Protocol handle resolution (`_atproto` DNS TXT / `/.well-known/atproto-did`) and the public AppView; link + PDS session flow works unchanged
- [x] Settings → AT Protocol UI explains custom-domain handles and direct DID entry fallback (`did:plc:…` / `did:web:…`); placeholder includes a custom-domain example
- [x] Atproto spec documents custom-domain handle resolution and DID fallback; release notes `server/release/releases/0.8.28.json`

## v0.8.29 — Cross-service post deletion propagation

- [x] AT Protocol: deleting a native post calls `com.atproto.repo.deleteRecord` for linked `app.bsky.feed.post` publish deliveries using the author's PDS session; failures recorded in delete deliveries
- [x] Nostr: bridge-signed notes receive a server-signed NIP-09 kind 5 deletion event; browser-signed personal notes are deleted by signing kind 5 with the user's Nostr signer and publishing via `/api/v1/nostr/events`
- [x] Concrnt: client-signed `kind: delete` (`delete.json`) commit support (author target validation) + local mirrored copy soft-delete; browser signs deletion with Concrnt key
- [x] Matrix: browser redacts the crossposted event via `/_matrix/client/v3/rooms/{roomId}/redact/{eventId}/{txnId}`
- [x] Crosspost mapping: `Delivery.PostID` + `GET/POST /api/v1/posts/{id}/crossposts`; home composer registers Nostr/Concrnt/Matrix remote IDs after posting; `DELETE /api/v1/posts/{id}?results=1` returns delete deliveries; UI shows linked-service success/failure summary
- [x] Tests: router ATProto/Nostr bridge delete propagation, Nostr bridge kind 5, Concrnt delete validation/cleanup, API crosspost register/list/delete results; full Go/Svelte checks
- [x] Specs (`core/objects.md`, nostr/atproto/concrnt/matrix), READMEs and release notes `server/release/releases/0.8.29.json`

## v0.8.30 — Third-party clients: public API discovery, OpenAPI/docs & SDK v0.2

- [x] Public discovery: `GET /api/v1/meta` (version, domain, instance URL, protocols, features, documentation links, server time)
- [x] Self-contained HTML API reference at `GET /api/docs` generated from the server endpoint catalog; OpenAPI 3.1 document at `GET /api/openapi.json` with paths, auth schemes (Bearer API token / session cookie), path parameters and error schema
- [x] TypeScript SDK v0.2 (`@knotia/sdk`): Bearer token support (`token` option / `setToken`), FormData media upload, full current API coverage (timeline scopes/views, posts+targets+delete results+crossposts, media, DMs, drafts, lists, saved searches, feeds+OPML, feedback/announcements, bridges/ATProto session/Nostr/Concrnt/Matrix endpoints)
- [x] SDK runtime tests with mocked fetch (token header, timeline query, post targets, crosspost registration, delete results, FormData upload, error mapping) and TypeScript typecheck
- [x] API meta/docs/OpenAPI tests; spec (`api/rest-api.md`), READMEs and release notes `server/release/releases/0.8.30.json`

## v0.8.31 — Settings sub-navigation (Discord / Stella style)

- [x] Nested settings sidebar: active multi-card sections expand indented sub-items under the parent tab (vertical guide line), matching Discord/Stella-style settings navigation
- [x] Sub-sections added: 連携・Identity (リンク済み Identity / Nostr / AT Protocol / Concrnt / Matrix), 認証・API (パスキー / API トークン), ミュート・ブロック (キーワード / アカウント / ブロック), プロトコル・配信 (対応プロトコル / 最近の配信), データ・移行 (アカウント移行 / エクスポート / インポート)
- [x] Each settings sub-page renders only its own card; matching chip tabs above content on all widths, nested sidebar hidden on narrow mobile layout
- [x] Deep links from Concrnt key setup and Matrix connection open the matching sub-item directly
- [x] Spec (`core/settings.md`), READMEs and release notes `server/release/releases/0.8.31.json`; Svelte check/build verified

## v0.8.32 — PWA support & mobile UI overhaul

- [x] PWA manifest (`manifest.webmanifest`, standalone display, theme/background colors, 192/512/maskable icons) + app.html manifest link, theme-color, Apple web-app metas and `viewport-fit=cover`
- [x] Service worker (`sw.js`): app-shell precache, network-first navigation with offline SPA fallback, cache-first static assets, bypass for `/api`, `/knp`, `/.well-known`, `/media`, `/healthz`; registered from +layout; Go static handler serves `.webmanifest` / `.js` MIME and no-cache `Service-Worker-Allowed: /` for `/sw.js`
- [x] Install flow: capture `beforeinstallprompt` and show desktop/sidebar + mobile drawer "アプリを追加" action, handle `appinstalled`
- [x] Mobile navigation redesign: bottom bar reduced to 5 primary items (ホーム / 通知 / メッセージ / 検索 / メニュー); all other destinations + account/settings/admin/updates/theme/logout/compose/install moved into a slide-in drawer; compose FAB on non-home views
- [x] Mobile layout polish: safe-area insets, larger post action touch targets, tighter post/composer spacing, horizontal scroll header tabs, responsive media grid; settings/admin windows switch from a cramped 72px icon rail to horizontal scrollable top tabs with sticky sub-tabs
- [x] Spec (`core/web-pwa.md`), READMEs and release notes `server/release/releases/0.8.32.json`; Svelte check/build and full Go tests verified

## v0.8.96 — Vertical subcategory navigation (current)

- [x] Settings: restored vertical `.window-sublist` child lists under active parent pages (links/appearance/security/safety/protocols/data) and restored single-active-card `subpage-hidden` switching (removed 0.8.95 anchor-card classes); switching a child card resets content scroll to top and preserves deep links
- [x] Settings in-page horizontal `.settings-subtabs` hidden on desktop (visible only on mobile detail screens where the sidebar is hidden)
- [x] Admin: added vertical `.window-sublist` child lists under active grouped pages (users/registration, reports/feedback/audit, deliveries/federation/relays, plugins/emojis/webhooks); each panel now renders only when its tab is active (`adminTab === tab && hasAdminScope(scope)`) instead of all panels connected; admin subtabs hidden on desktop, shown on mobile; 7-page structure, scope filtering, count badges, page-title header and mobile master–detail preserved
- [x] Simplified settings/admin navigation functions (`selectSettingsSub` selects card + scroll top; `selectAdminTab` switches panel + scroll top; `selectAdminPage` opens first permitted tab); CSS v0.8.96 keeps `.admin-panel-anchor` stack and hides `.settings-subtabs` on desktop
- [x] Svelte check (0/0) + production build + full Go tests; temp browser verified settings vertical sublists for 認証・API (5 items) and 連携・Identity (6 items), single visible card (2段階認証 → メールアドレス), horizontal tabs display:none on desktop; admin vertical sublists for モデレーション (通報/フィードバック/監査ログ) and 拡張機能 (プラグイン/カスタム絵文字/Webhook), single visible panel, horizontal display:none; web-pwa §54, READMEs/roadmap, release `0.8.96.json`

## v0.8.95 — Settings & admin page layout refresh

- [x] Settings sidebar shows only grouped top-level pages (removed nested `.window-sublist` child lists); all child setting cards in the active page render continuously instead of being hidden by `subpage-hidden`
- [x] Sticky in-page horizontal subtabs scroll the settings content to `settings-anchor-<key>` cards and mark the clicked item active; deep links via `selectSettingsSection(section, sub)` open the page and scroll to the target card
- [x] Admin navigation consolidated into 7 pages across インスタンス / 運用 headings: 概要, ユーザー・登録 (ユーザー / 登録・招待), インスタンス設定, お知らせ, モデレーション (通報 / フィードバック / 監査ログ), 配信・連合 (配信ログ / 連合ポリシー / リレー), 拡張機能 (プラグイン / カスタム絵文字 / Webhook)
- [x] Admin pages render in-page horizontal subtabs (`adminVisibleTabs`, badges for registration/feedback/open reports) and all scoped panels connected vertically inside `.admin-panel-anchor`; single-tab pages omit subtabs; header shows the page label; scope filtering, alerts/shortcut deep links (`selectAdminTab` scrolls to the panel) and mobile master–detail flow preserved
- [x] CSS v0.8.95: sticky `.settings-subtabs`, anchor scroll margins, `.admin-panel-anchor` flex stack; frontend-only change (no API/backend changes)
- [x] Svelte check (0/0) + production build + full Go tests; temp browser verified settings sidebar without sublists, 5 connected 認証・API cards, subtab scroll/active for メールアドレス and API トークン; admin 7-page sidebar, モデレーション connected panels 通報/フィードバック (1)/監査ログ, subtab scroll/active, and 拡張機能 connected panels; web-pwa §53, READMEs/roadmap, release `0.8.95.json`

## v0.8.94 — Email quiet hours / do not disturb

- [x] `model.EmailQuietHours{Enabled,Start,End,TimezoneOffsetMinutes}` on `AccountEmail` plus `DigestNotBefore`; store helpers `SetAccountEmailQuietHours`, `SetAccountEmailDigestNotBefore`, deep-copied `QueueAccountEmailDigest` accepting an optional not-before time; snapshot-persisted and cleared with the email record
- [x] API `GET/PUT /api/v1/accounts/me/email/preferences` return/accept `quiet_hours` (HH:MM validation, 00:00–23:59, start ≠ end when enabled, UTC offset −720..840, overnight windows supported); PUT accepts `types`, `frequency`, `quiet_hours` or combinations and re-evaluates `digest_not_before`; `GET /api/v1/accounts/me/email` includes `quiet_hours`; meta updated
- [x] During quiet hours non-login notifications are queued (even in instant mode) and delivery waits for `digest_not_before`; combined with hourly/daily digests both windows must elapse; login alerts bypass quiet hours; disabling/changing quiet hours releases or delays queued entries on the next maintenance run
- [x] Frontend 設定 → 認証・API → メールアドレス adds おやすみ時間 checkbox, start/end time inputs and browser timezone label; saved together with types/frequency using the browser offset; duplicate section heading fixed
- [x] Tests `server/api/email_quiet_hours_test.go` (defaults, validation, outside-window immediate mail, quiet queueing + snapshot persistence, release at quiet end, login alert bypass, disable flush, hourly + quiet combined wait, no content leak); docs `core/email.md` v0.5 §7, web-pwa §52, rest-api/meta/READMEs/roadmap, release `0.8.94.json`; svelte-check + build

## v0.8.93 — Email notification digests & test emails

- [x] `AccountEmail.Frequency` (`instant` / `hourly` / `daily`, default `instant`), persisted digest queue (`DigestQueue`, `DigestOverflow` max 50, `DigestSince`, `DigestLastSentAt`, `DigestRetryAt`) with deep-copied store helpers (`SetAccountEmailFrequency`, `QueueAccountEmailDigest`, `CompleteAccountEmailDigest`, `DeferAccountEmailDigest`, `ListAccountEmails`); snapshot-persisted and cleared with the email record
- [x] `GET/PUT /api/v1/accounts/me/email/preferences` add `frequency` and `options` (PUT accepts `types`, `frequency` or both; validates `instant|hourly|daily`); `GET /api/v1/accounts/me/email` includes resolved `frequency`
- [x] Hourly/daily notification emails are queued as summaries and sent as one combined 「通知まとめ（N件）」 email by `ProcessDueEmailDigests` (called from the 30s maintenance loop via `ProcessDueScheduled`); queue capped at 50 with overflow count, 5-minute retry on SMTP failure without dropping, login alerts always immediate, switching back to instant flushes queued entries on the next run
- [x] `POST /api/v1/accounts/me/email/test` sends a synchronous test email to the verified address (400 `email_not_verified`, 503 `mail_not_configured`, 502 `mail_send_failed`, 10/hour limit)
- [x] Frontend verified-email card adds a 配信頻度 select, 「テストメールを送信」 button and combined save of types + frequency; CSS v0.8.93
- [x] Tests `server/api/email_digest_test.go` (test email validation/delivery, frequency validation, hourly window and snapshot queue, digest content/no leak, daily window, immediate login alert bypass, instant flush); docs `core/email.md` v0.4, web-pwa §51, rest-api/meta/READMEs/roadmap, release `0.8.93.json`; svelte-check + build

## v0.8.92 — Per-event email notification preferences

- [x] `AccountEmail.NotifyTypes` (deep-copied, snapshot-persisted) + `SetAccountEmailNotifyTypes` merge store; defaults enabled follow/reply/mention/direct_message/login_alert, disabled like/reaction/repost/poll_vote/scheduled_post/feedback_update; clearing email clears prefs
- [x] API `GET/PUT /api/v1/accounts/me/email/preferences` (resolved types + defaults, partial merge, unknown/empty validation); `GET /api/v1/accounts/me/email` includes resolved `notify_types`; meta entries
- [x] Notification hook sends async plain-text event emails via shared `notificationSummaryText` (no post/DM content, notifications link), skips login_alert (dedicated detailed login email controlled by preference), respects conversation mutes and SMTP config; failures logged only
- [x] Frontend verified-email card adds 11-event checkbox grid with save button + notices; CSS v0.8.92
- [x] Tests `server/api/email_notify_test.go` (defaults, validation, partial updates, snapshot roundtrip, follow/like/reply emails and suppression, no body leak, login alert toggle); docs `core/email.md` v0.3, web-pwa §50, rest-api/meta/READMEs/roadmap, release `0.8.92.json`; svelte-check + build

## v0.8.91 — Admin instance settings category navigation

- [x] Two-pane admin settings layout: left category navigation grouped into サーバー・データ / 認証・セキュリティ / 通知・連携 / 監視・運用 with all existing groups mapped (plus automatic その他 fallback), right detail pane renders only the selected group via a shared `adminSettingField` snippet
- [x] Category badges for total items, saved (modified from default) and unsaved draft edits; selected-state highlight
- [x] Cross-group search and changed-only mode remain available and render grouped results; selecting a category clears filters
- [x] Mobile master–detail: category list → detail with 「← カテゴリー一覧」; search opens detail; responsive CSS v0.8.91
- [x] Svelte check (0/0) + production build + full Go tests; desktop browser verification + mobile class-toggle check; web-pwa §49, READMEs/roadmap, release `0.8.91.json`

## v0.8.90 — Login attempt visibility & per-IP brute-force protection

- [x] In-memory login attempt tracker (`model.LoginAttempt`, `model.LockedIP`, newest 300 attempts + per-IP failure timestamps) recording password/2FA/passkey outcomes and truncating User-Agent
- [x] Per-IP sliding-window failure limit settings `login_ip_failure_limit` / `login_ip_failure_window_minutes` (0 disables; 429 `rate_limited` + `Retry-After`; success clears failures) with env vars/defaults/validation
- [x] Admin API `GET/DELETE /api/v1/admin/login-attempts` (scope `audit`; attempts, failed_count, locked_ips, settings; filters limit/failed_only/ip; clear audits `login_attempts.clear`)
- [x] Frontend 監査ログ tab ログイン試行 card (locked IP banner, failed-only filter, refresh, clear with confirm, attempt list); CSS via existing styles
- [x] Tests `server/api/login_attempts_test.go`; spec `core/login-protection.md`, settings/rest-api/web-pwa §48/READMEs/roadmap; release `0.8.90.json`; svelte-check + build

## v0.8.89 — CAPTCHA support: reCAPTCHA (v2/v3) & Cloudflare Turnstile

- [x] `server/captcha`: siteverify client for reCAPTCHA (v2 checkbox / v3 score+action) and Turnstile; `ErrVerificationFailed` vs transport errors; form encoding with secret/response/remoteip
- [x] Settings group CAPTCHA・ボット対策 (provider none/recaptcha/turnstile, recaptcha_mode v2/v3, site_key, secret_key, min_score) with env vars, cross-field key-required validation and public `GET /api/v1/auth/captcha` (secret never exposed)
- [x] Enforcement on `POST /api/v1/auth/register`, `POST /api/v1/auth/login` and `POST /api/v1/auth/passkeys/login/finish` (actions register/login): 400 captcha_required, 403 captcha_failed, 503 captcha_not_configured/captcha_unavailable (fail closed); 2FA completion not repeated
- [x] Frontend `CaptchaWidget.svelte` (explicit reCAPTCHA v2 / automatic v3 / explicit Turnstile, theme-aware), auth card integration, token reset on failure/mode switch, CSS v0.8.89
- [x] Tests `server/captcha/captcha_test.go`, `server/api/captcha_test.go`; spec `core/captcha.md`, settings/rest-api/web-pwa §47/READMEs/roadmap; release `0.8.89.json`; svelte-check + build

## v0.8.88 — Password reset by email

- [x] Store: `FindVerifiedAccountByEmail` lookup over verified `account_emails`
- [x] API: public `POST /api/v1/auth/password-reset/email` with email validation, IP (5/5min) and per-address (10/h) rate limits, generic 200 response for unknown/unverified/disabled addresses, `kpr_…` one-time code via `CreatePasswordReset` (30min) mailed with username/expiry/guidance, SMTP errors 503/502; reuses existing `POST /api/v1/auth/password-reset` to change the password and revoke sessions/tokens
- [x] Frontend: login reset mode email input + メールで再設定コードを送信 button with auth notice/error handling; existing admin-code reset preserved; CSS v0.8.88
- [x] Tests `server/api/password_reset_email_test.go` (fake SMTP end-to-end including session/password rotation, one-time code, account-enumeration-safe response, rate limit); spec `core/email.md` v0.2, web-pwa §46, rest-api/meta/READMEs/roadmap; release `0.8.88.json`; svelte-check + build

## v0.8.87 — Email addresses, verification codes & login alert emails (SMTP)

- [x] Mail transport: `server/mail` stdlib SMTP client (STARTTLS, implicit TLS, AUTH PLAIN, UTF-8 base64 body, Q-encoded subject, header injection rejection); admin settings group メール・SMTP (7 keys, port 1–65535) with env vars and defaults
- [x] Account email storage: `model.AccountEmail` + `store` methods (pending/verify/clear, hash compare, expiry, snapshot `account_emails`, anonymize cleanup); endpoints `GET/PUT/DELETE /api/v1/accounts/me/email`, `POST /api/v1/accounts/me/email/verify`; 6-digit 15-minute hashed codes, 30s resend cooldown, rate limits, private address never exposed on account views
- [x] Login alert email: successful password/2FA/passkey logins send an async notification email (time, method, IP, UA, new-device label, session review link) to verified addresses; failures logged only
- [x] Frontend: 設定 → 認証・API → メールアドレス card (send code, verify code, verified badge, remove, notices/errors); CSS v0.8.87
- [x] Tests `server/api/email_test.go` (fake SMTP server end-to-end), `server/mail/mail_test.go`; spec `core/email.md`, settings/rest-api/web-pwa §45/READMEs/roadmap; release `0.8.87.json`; svelte-check + build

## v0.8.86 — Account self-deletion

- [x] API: `DELETE /api/v1/accounts/me` with `{password, confirm}`; verifies password + username confirmation, rate-limits attempts, blocks deleting the last remaining admin (`409 last_admin`), anonymizes via `AnonymizeAccount`, disables TOTP, clears session cookie, audits `account.self_delete`
- [x] Privacy/security: profile, bio, links, images and pinned post cleared; sessions, API tokens, passkeys and TOTP invalidated; posts remain as 削除済みユーザー; snapshot persistence
- [x] Frontend: 設定 → プロフィール danger card with export-first action, inline password/username confirmation panel and post-delete logout notice; CSS v0.8.86
- [x] Tests `server/api/account_self_delete_test.go`; spec `core/accounts.md` v0.3, web-pwa §44, rest-api/meta/READMEs/roadmap; release `0.8.86.json`; svelte-check + build

## v0.8.85 — Profile links

- [x] Model/store: `model.ProfileLink{Label,URL}` and `Account.Links`; `UpdateAccountLinks` with isolated copies; anonymization clears links; snapshot persistence
- [x] API: `PATCH /api/v1/accounts/me` accepts `links` (max 5, label 1–30 chars, http(s) URL max 500 chars, duplicate URLs rejected, empty rows dropped, `[]` clears); validation happens before any profile field is applied; account views expose `links`; export/import includes links
- [x] Frontend: settings profile links editor (add/remove up to 5) and profile link chips on own/user profile pages; CSS v0.8.85
- [x] Tests `server/api/profile_links_test.go`; spec `core/accounts.md` v0.2, web-pwa §43, rest-api/meta/READMEs/roadmap; release `0.8.85.json`; svelte-check + build

## v0.8.84 — Spam & abuse protection: posting limits, duplicate detection & new-account link restriction

- [x] Settings: `post_rate_limit_per_hour` (default 60, 0 disables, max 10000), `duplicate_post_window_minutes` (default 10, max 1440), `new_account_link_days` (default 0, max 365) with `int` validation and env vars `KNOTIA_POST_RATE_LIMIT_HOUR` / `KNOTIA_DUPLICATE_POST_WINDOW_MINUTES` / `KNOTIA_NEW_ACCOUNT_LINK_DAYS`
- [x] Enforcement: `server/api/spam.go` applies sliding-window per-account rate limiting (429 `rate_limited` + `Retry-After`), normalized duplicate content/CW detection (409 `duplicate_post`), and link restrictions for young accounts (403 `new_account_link_restricted`) on posts, replies and manual draft publishes; admin roles exempt
- [x] Admin settings group スパム対策 rendered in instance settings; runtime updates apply immediately
- [x] Tests `server/api/spam_protection_test.go`; spec `core/spam-protection.md`, settings/rest-api/web-pwa §42/READMEs/roadmap; release `0.8.84.json`; svelte-check + build

## v0.8.83 — Conversation (thread) mutes

- [x] Backend: `MuteKindThread` + `Mute.PostID`/`PostPreview`; `threadRootID` walks `in_reply_to` ancestors (cycle/missing-ancestor safe); `POST /api/v1/mutes` accepts `{kind:"thread", post_id}` (root normalisation, idempotent, max 200, 404/400 validation); `GET /api/v1/mutes` returns `threads` with previews
- [x] Hiding: thread mutes hide the root and all replies from timelines, search, trends, feeds, lists, profile listings, bookmarks and notifications; Web Push is suppressed for muted conversations; post views expose `thread_root_id`, `viewer_thread_muted`, `viewer_thread_mute_id`
- [x] Frontend: post action bar 会話をミュート toggle button; 設定 → 安全 → 会話ミュート list with previews and 解除; safety reload refreshes thread view
- [x] Tests `server/api/thread_mute_test.go`; spec `core/safety.md` v0.3, web-pwa §41, rest-api/meta/READMEs/roadmap; release `0.8.83.json`; svelte-check + build

## v0.8.82 — Bookmark folders

- [x] Backend: `Bookmark.Folder` (max 50 chars, trimmed); `POST /api/v1/posts/{id}/bookmark` optional `{folder}`; `PATCH /api/v1/bookmarks/{postId}` move/clear; `GET /api/v1/bookmarks` `folder` filter (`folder=` unfiled) with `folders` counts, `unfiled_count`, `total`, and `bookmark_folder` on post views; store `GetBookmark`/`SetBookmarkFolder`
- [x] Frontend: bookmarks view folder chips (すべて/未分類/folders with counts), per-post folder selector with new-folder prompt; bookmarking under active folder filter assigns that folder; CSS
- [x] Tests `server/api/bookmark_folders_test.go`; spec `core/safety.md` v0.2, web-pwa §40, rest-api/READMEs/roadmap; release `0.8.82.json`; svelte-check + build

## v0.8.81 — Security event webhooks

- [x] Events: model adds `session.created`, `session.revoked`, `token.created`, `token.updated`, `token.rotated`, `token.revoked`, `two_factor.enabled`, `two_factor.disabled`, `two_factor.recovery_regenerated`, `two_factor.reset`; subscription limit raised 10→20
- [x] Emission: `security_webhooks.go` helpers; login (password/totp/recovery_code/passkey) emits session.created; self/admin session revoke; token create/update/rotate/revoke; 2FA enable/disable/recovery regen/admin reset; payloads carry metadata only (no plaintext tokens/passwords/recovery codes)
- [x] Frontend: Webhook tab event constants + Japanese labels for all security events
- [x] Tests `server/api/security_v0881_test.go` (all security events, payload fields, no token leakage); spec `core/webhooks.md` v0.2, web-pwa §39, rest-api/READMEs/roadmap; release `0.8.81.json`; svelte-check + build

## v0.8.80 — Passkey-as-second-factor policy & API token editing

- [x] 2FA policy option: setting `two_factor_accept_passkey` (`KNOTIA_TWO_FACTOR_ACCEPT_PASSKEY`, default false) in admin settings 認証・投稿; `accountRequiresTwoFactorEnrollment` exempts accounts with ≥1 passkey when enabled (dynamic for existing sessions/tokens; removing last passkey re-applies policy)
- [x] Token editing: store `GetAPIToken`/`UpdateAPIToken` (preserve ID/prefix/CreatedAt/LastUsedAt, prune expired); `PATCH /api/v1/auth/tokens/{id}` merges optional name/scopes/allowed_ips/expires_in_days (0 clears expiry), shared validation helper, ownership/session-only checks, meta
- [x] Frontend: token rows add 編集 inline form (name, scope preset incl. legacy, expiry change keep/30/90/365/0, 許可 IP / CIDR), save reloads list; CSS
- [x] Tests `server/api/security_v0880_test.go`, `server/store/security_v0880_test.go`; spec `core/two-factor.md` v0.4, `core/sessions-tokens.md` v0.5, web-pwa §38, rest-api/meta/READMEs/roadmap; release `0.8.80.json`; svelte-check + build

## v0.8.79 — Session anomaly detection & trusted devices

- [x] Known clients: `model.KnownClient` + store `RecordLoginClient`/`ListKnownClients` (IP + User-Agent SHA-256 fingerprint, max 50 per account with oldest eviction, `trusted`, first/last seen, login count); snapshot `known_clients` persistence and anonymize cleanup
- [x] Detection & alerts: registration records the initial client without flagging; password/2FA/passkey logins set `new_device` on unseen untrusted fingerprints; `login_alert` summary uses 「新しい端末からのログインがありました」 for new devices and 「新しいログインがありました」 otherwise
- [x] Trust: session `trusted` snapshot + `store.SetSessionTrusted`; `POST|DELETE /api/v1/auth/sessions/{id}/trust` updates the target, matching active sessions and known-client entry; future logins from trusted devices inherit `trusted: true`; API tokens blocked (`session_required`)
- [x] Frontend: session rows show 信頼済み / 新しい端末 badges + 信頼済みにする / 信頼を解除 buttons; notifications tag new-device login alerts; CSS
- [x] Tests `server/api/security_v0879_test.go`, `server/store/security_v0879_test.go`; spec `core/sessions-tokens.md` v0.4, web-pwa §37, rest-api/meta/READMEs/roadmap; release `0.8.79.json`; svelte-check + build

## v0.8.78 — API token IP allowlists (CIDR restrictions)

- [x] Model/store: `APIToken.AllowedIPs` (`allowed_ips`), `CreateAPITokenWithPolicy` + clone/persist/rotate preservation; `CreateAPITokenWithOptions` remains a wrapper
- [x] API: `POST /api/v1/auth/tokens` accepts optional `allowed_ips` (max 20 IPv4/IPv6 addresses or CIDRs; bare IP→/32 or /128, CIDR normalized, duplicates removed, invalid→400); authentication checks client IP (CF-Connecting-IP → X-Forwarded-For → RemoteAddr) and returns `403 token_ip_not_allowed` outside the list
- [x] Frontend: token creation form adds 許可 IP / CIDR input + hint; token rows show IP制限; CSS
- [x] Tests `server/api/security_v0878_test.go`, `server/store/security_v0878_test.go`; spec `core/sessions-tokens.md` v0.3, web-pwa §36, rest-api/meta/READMEs/roadmap; release `0.8.78.json`; svelte-check + build

## v0.8.77 — Account security self-service: login alerts, recovery-code regeneration & token rotation

- [x] Login alerts: successful password (without TOTP), TOTP and passkey logins emit `login_alert` notifications with method + client IP (via `emitLoginAlert`); failed logins/registration skip; `login_alert` added to `PushPreferenceTypes` and push payloads; notifications view gains セキュリティ filter + 「セッションを確認」 button; Web Push settings gain ログイン通知 toggle
- [x] Recovery code regeneration: `POST /api/v1/auth/2fa/totp/recovery-codes` verifies password + TOTP/recovery code (rate limited), replaces all hashes with 8 new codes via `store.SetTOTPRecoveryCodes`; settings TOTP enabled card gains 「リカバリーコードを再発行…」 form and one-time display
- [x] Token rotation: store `RotateAPIToken` + `POST /api/v1/auth/tokens/{id}/rotate` keeps name/scopes/absolute expiry, replaces ID/prefix/secret and revokes the old token; expired→404, cross-account→403, API tokens blocked (`session_required`); token rows gain 「再発行」
- [x] Tests `server/api/security_v0877_test.go`, `server/store/security_v0877_test.go`; spec `core/two-factor.md` v0.3, `core/sessions-tokens.md` v0.2, `core/notifications-webpush.md` v0.2, web-pwa §35, rest-api/meta/READMEs/roadmap; release `0.8.77.json`; svelte-check + build

## v0.8.76 — Two-factor hardening: QR enrollment, admin TOTP reset & instance policy

- [x] QR: pure-Go QR encoder (`server/auth/qrcode.go`, byte mode, ECC level M, versions 1–10) renders `otpauth_url` as an inline SVG; `POST /api/v1/auth/2fa/totp/setup` returns `qr_svg`; verified against a reference generator across versions and all 8 masks
- [x] Policy: `two_factor_policy` setting (`off` / `admins` / `all`, env `KNOTIA_TWO_FACTOR_POLICY`) in admin settings; in-scope accounts without TOTP get a restricted session (`403 two_factor_enrollment_required` outside `/auth/me`, `/auth/2fa`, setup/confirm, logout); enforced for existing sessions and API tokens; Web UI shows a blocking enrollment gate with QR, code confirmation and recovery codes
- [x] Admin: admin user list/detail expose `two_factor_enabled` / `recovery_codes_remaining`; `POST /api/v1/admin/users/{id}/2fa/reset` (`users.reset` scope, self-reset refused) clears secret, recovery codes and pending setup, audits `user.reset_2fa`; 2FA badge in user list and TOTP card in detail
- [x] Tests `server/auth/qrcode_test.go`, `server/api/security_v0876_test.go`; spec `core/two-factor.md` v0.2, web-pwa §34, rest-api/meta/READMEs/roadmap; release `0.8.76.json`; svelte-check + build

## v0.8.75 — Sessions/device management & scoped API tokens

- [x] Session metadata: `Session` gains `user_agent`, `ip`, `last_used_at` (30s throttled touch); recorded on register/login/2FA/passkey login via `CreateSessionWithMeta`; snapshot persisted
- [x] Session API: GET `/api/v1/auth/sessions` (current flag, newest first), DELETE `/api/v1/auth/sessions/{id}` (clears cookie for current; 403 cross-account), POST `/api/v1/auth/sessions/revoke-others`; `store.ListSessions`/`RevokeSessionByID`/`RevokeOtherSessions`
- [x] Scoped tokens: `APIToken` gains `scopes` (`read`/`write`/`admin`) and `expires_at`; POST `/api/v1/auth/tokens` validates scopes/expires_in_days (1–3650); admin scope restricted to admin roles; legacy empty scopes keep full access
- [x] Enforcement: `authenticate` rejects expired tokens, enforces admin/write/read scope by path+method (`403 insufficient_token_scope`), and blocks token/passkey/2FA/session management prefixes for API tokens (`403 session_required`)
- [x] Frontend: セッション・端末 card (device label, badges, IP/times/UA, revoke/revoke-others); token creation scope/expiry selectors and enriched token rows; CSS
- [x] Tests `server/api/security_v0875_test.go` (session management + scoped token enforcement), `server/store/sessions_test.go`; spec `core/sessions-tokens.md`, web-pwa §33, rest-api/meta/READMEs/roadmap; release `0.8.75.json`; svelte-check + build

## v0.8.74 — TOTP two-factor authentication: enrollment, login challenge & recovery codes

- [x] `server/auth/totp.go`: RFC 6238 SHA-1 6-digit/30s TOTP (20-byte Base32 secret, ±1 step skew), otpauth URL, 8 recovery codes (`XXXXX-XXXXX`) with SHA-256 hashes and normalization
- [x] Store: pending setup, enabled secrets, recovery hashes, step replay protection; snapshot persistence `totp_secrets` / `totp_recovery_codes`; clear on disable/anonymize
- [x] API: GET `/api/v1/auth/2fa`, POST `/auth/2fa/totp/setup|confirm|disable`, POST `/auth/login/2fa`; password login returns `totp_required` challenge (5 min, 5 attempts) for TOTP accounts; replay protection per step; recovery code single use; dedicated 2FA rate limiter
- [x] Frontend: login second-factor form (TOTP or recovery code); Settings → セキュリティ → 2段階認証（TOTP） with setup (secret + otpauth URI copy, code confirm), one-time recovery codes, status, disable form; CSS
- [x] Tests `server/auth/totp_test.go` (RFC vectors, skew, recovery), `server/api/two_factor_test.go`, `server/store/totp_test.go`; spec `core/two-factor.md`, web-pwa §32, rest-api/READMEs/roadmap/meta; release `0.8.74.json`; svelte-check + build

## v0.8.73 — Federated custom emoji: ActivityPub Emoji tags, KNP emoji_url & remote rendering

- [x] ActivityPub outbound: `Note.tag` Emoji entries (`type`, `name:":shortcode:"`, `icon.url` absolute) for enabled catalog shortcodes in `Create`/`Update`; EmojiReact and Undo EmojiReact carry the same tags
- [x] ActivityPub inbound: Note Emoji tags stored as `Post.EmojiURLs` on Create/Update via `/ap/media?url=` proxy
- [x] KNP: post `emoji_urls` resolved by `wirePost` (including quoted snapshots), preserved on receive with local catalog fallback; Activity `emoji_url` added to EmojiReact/Undo, stored on inbound reactions with catalog fallback
- [x] Frontend: `Post.emoji_urls` type; `renderEmojiContent(text, extra)` merges per-post URLs (priority over local catalog), allows `/ap/media?`, applied to posts/quotes/quote preview
- [x] Tests `server/apub/custom_emoji_test.go`, `server/knp/custom_emoji_test.go`; specs `core/custom-emoji.md` v0.3, knp-0001, authentication, objects, web-pwa §31, READMEs/roadmap; release `0.8.73.json`; svelte-check + build

## v0.8.72 — Custom emoji reactions, picker search & categories

- [x] Reaction resolution in interop router: `:shortcode:` and bare catalog shortcodes resolve to canonical `:shortcode:` + `emoji_url`; stored on local, KNP, AP and delegated records; `unreact` matches exact, resolved and colon-wrapped forms
- [x] API validation: reject unknown `:shortcode:` tokens, disabled catalog entries and empty emoji with `400 invalid_input`; `adapter.ReactRequest` gains `emoji_url`
- [x] Frontend: reaction picker custom emoji row, `:shortcode:` toggle, image pills via `emoji_urls`; composer カスタム tab search + category chips + filtered count; Nostr NIP-30 emoji tag on client-signed custom emoji reactions
- [x] Tests `server/api/emoji_reactions_test.go`; spec `core/custom-emoji.md` v0.2 §6–7, web-pwa §30, READMEs/roadmap; release `0.8.72.json`; svelte-check + build

## v0.8.71 — Custom emoji catalog: server-managed emojis, unified rendering & admin tab

- [x] Model/store: `CustomEmoji` (shortcode, URL, category, enabled, timestamps), max 500, case-insensitive shortcode keys, CRUD + snapshot persistence (`custom_emojis`)
- [x] Public API `GET /api/v1/emojis` (enabled only, category/shortcode sorted, `Cache-Control: no-store`)
- [x] Admin API GET/POST `/api/v1/admin/emojis`, PATCH/DELETE `/api/v1/admin/emojis/{shortcode}`; shortcode normalization, URL validation (http/https or existing `/media/<id>`), category limit, duplicate 409, settings.read/write scopes, audit `emojis.*`, SSE topic `emojis`
- [x] Frontend: startup catalog fetch + merged server/local list; `renderEmojiContent` inline rendering in posts, quotes, quote preview and composer preview; picker カスタム tab lists merged catalog; local settings labels clarified
- [x] Admin console カスタム絵文字 tab: summary tiles, create form with optional image upload (`/api/v1/media`), search, cards with preview/badges/URL, enable/disable, inline edit, delete; CSS
- [x] Tests `server/api/emojis_test.go`, `server/store/emojis_test.go`; spec `core/custom-emoji.md`, web-pwa §29, rest-api/READMEs/roadmap/meta; release `0.8.71.json`; svelte-check + build

## v0.8.70 — Outbound webhooks: signed event notifications, delivery log & retry

- [x] Model/store: `Webhook` (name, URL, secret, events, enabled, counters/last delivery) and `WebhookDelivery` (payload, status, code, error, duration, retry_of); snapshot persistence, max 50 webhooks, 200-entry delivery log cap, filtering helpers
- [x] Dispatcher (`server/webhooks`): async fan-out to enabled subscribed webhooks, envelope `{id,event,created_at,instance,data}`, HMAC-SHA256 signature `X-Knotia-Signature: sha256=HMAC(secret, timestamp + "." + body)`, `X-Knotia-Event/Delivery/Timestamp`, 8s timeout, synchronous test, retry of stored payloads
- [x] Event hooks: `post.created` (create + reply), `account.created` (register + approval), `report.created`, `report.resolved`, `feedback.created`, plus `webhook.test`
- [x] Admin API: GET/POST `/api/v1/admin/webhooks`, PATCH/DELETE `/{id}`, POST `/{id}/test`, POST `/{id}/rotate-secret`, GET `/deliveries` (filters), POST `/deliveries/{id}/retry`; secrets masked in lists/returned once; settings.read/write scopes; audit actions
- [x] Admin UI: Webhook tab with summary tiles, secret reveal banner, create/edit forms with event checkboxes, cards (test/toggle/edit/rotate/delete), filtered delivery log with retry; CSS; svelte-check + build
- [x] Tests `server/webhooks/dispatcher_test.go`, `server/store/webhooks_test.go`, `server/api/webhooks_test.go`; spec `core/webhooks.md`, web-pwa §28, rest-api/meta/READMEs/roadmap; release `0.8.70.json`

## v0.8.69 — Observability: Prometheus metrics & admin system status

- [x] `GET /metrics` (Prometheus 0.0.4 text): build info, uptime, goroutines, SSE clients, memory/GC, store/media/orphan/delivery/moderation counts and plugin health/request counters; `metrics_enabled` (404 when off) and constant-time `metrics_token` auth via Bearer or `X-Metrics-Token`
- [x] `GET /api/v1/admin/system` (overview scope): version/Go/OS/arch, started_at/server_time/uptime, goroutines/SSE clients, memory, store, plugin summary and metrics flags; `Server.startedAt`, `eventHub.clientCount()`
- [x] Settings group 監視・メトリクス: `metrics_enabled` (`KNOTIA_METRICS_ENABLED`, default true) and `metrics_token` (`KNOTIA_METRICS_TOKEN`), runtime apply
- [x] Admin overview システム状態 card: runtime badges, metrics status/link, tiles for goroutines, SSE, memory, GC, media/orphans, retries/dead letters and plugins; refreshed with the 30s overview refresh
- [x] Tests `server/api/system_test.go`; spec `core/observability.md`, settings/web-pwa §27/READMEs/roadmap/meta/env; release `0.8.69.json`; svelte-check + build + full Go tests

## v0.8.68 — Advanced search: operators, filters, sorting & result tabs

- [x] Query parser (`server/api/search.go`): tokenizer with `"quoted phrases"`, `-exclusions`, operators `from:`, `has:` (media/image/video/audio/poll/quote/cw), `is:` (reply/original/quote), `since:`/`until:` (date or RFC3339), `protocol:`, `sort:`; merged with URL parameters `from/has/is/since/until/protocol/sort`; strict validation (`400 invalid_input`)
- [x] Search handler rewritten: filters all non-deleted posts by terms/excludes/author/date/has/is/protocol/scope, applies viewer mute/block filter, sorts latest/oldest, returns `post_total` and `parsed`; account search seeded by `from` or first term with term/exclude filtering; tag aggregation preserved
- [x] Frontend search view: 絞り込み panel toggled from toolbar with active count (author, kind, post type, protocol, date range, sort), operator hints, result tabs (all/posts/accounts/tags), tag chips, total counts, saved searches serialize active filters as operators
- [x] Tests in `server/api/search_advanced_test.go`; spec `core/search.md`, saved-searches note, READMEs/roadmap, meta description; release `0.8.68.json`; svelte-check + build + full Go tests; temp UI verification

## v0.8.67 — Global UI motion system & appearance toggle

- [x] CSS motion system (`web/src/app.css`): keyframes `knotia-fade-in/fade-up/fade-down/pop-in/window-in/drawer-left/pill-pop`, timing variables (140/220/340ms), `backwards` fill for entry animations
- [x] Coverage: section/view fade, post/notification/log entry, settings/admin card & overview stat-card/alert stagger, modal/window/lightbox/mobile-drawer entrances, banners/pills/panels, hover lift + press scale on buttons/chips/nav/tabs, avatar and nav-icon hover, form control transitions
- [x] Appearance toggle: 「アニメーション効果」 checkbox in Settings → 表示設定 → テーマ・外観; `animationsEnabled` state, `applyAnimations()` sets `<html data-motion="on|off">` and persists `knotia-motion` (`1`/`0`); defaults to OS `prefers-reduced-motion` when unset; CSS disables all animations/transitions when off (and under OS reduced motion unless explicitly on)
- [x] Release `0.8.67.json`; web-pwa §26; READMEs/roadmap; svelte-check + build + full Go tests; temp browser verification of data-motion, computed animation-name and persistence

## v0.8.66 — Content warnings (CW), spoiler collapse & reply CW

- [x] Backend: `interop.NormalizeContentWarning` / `MaxContentWarningRunes=300`; `CreatePost`, `EditPost`, `ReplyWithWarning` (Reply wrapper kept) validate/trim CW and set it on local/remote/AP replies and adapter publish requests; `POST /posts/{id}/reply` accepts `content_warning`; drafts validate CW length
- [x] Federation: ActivityPub Note `summary` ↔ CW (Create/Update already wired, covered by tests); KNP post JSON/updates carry CW; personal Nostr signing adds NIP-36 `content-warning` tag
- [x] Frontend: composer CW toggle + input (max 300, hint, auto-draft persistence), reply CW checkbox/input, edit box 300-char CW, post card CW row with 内容を表示/内容を隠す hiding body/media/quote/poll, independent quote-post CW collapse, reveal state shared by post ID
- [x] Tests: `server/api/content_warning_test.go` (create/reply/edit/revisions/drafts/length), `server/apub/content_warning_test.go` (outbound/inbound summary); spec `core/content-warnings.md`, web-pwa §25, SDK reply type, READMEs/roadmap, release `0.8.66.json`

## v0.8.65 — Web Push notifications & notification preferences

- [x] Stdlib Web Push (`server/push`): VAPID ES256 JWT + RFC 8291 aes128gcm encryption, 404/410 gone detection, 10s timeout; unit tests decrypt the payload and verify the VAPID signature
- [x] Store: `PushSubscription`, `PushPreference`, VAPID key pair; snapshot persistence; notification hook invoked outside the store lock; 20-subscription cap; dedupe by account+endpoint
- [x] API: `GET /push/config`, `GET/POST /push/subscriptions`, `DELETE /push/subscriptions/{id}`, `GET/PUT /push/preferences` (10 event types), `POST /push/test`; automatic push dispatch on notifications with per-type preference filtering and async delivery
- [x] Settings: `web_push_enabled` / `web_push_vapid_subject` (env `KNOTIA_WEB_PUSH_ENABLED` / `KNOTIA_WEB_PUSH_SUBJECT`); keys auto-generated and persisted in the state snapshot
- [x] Frontend: Settings → 通知・Web Push section (permission/device status, enable/disable, test notification, event toggles, device list), notifications view 通知設定 button, `?view=notifications` deep link, service worker `push` / `notificationclick` handlers
- [x] Tests: `server/push/webpush_test.go`, `server/store/push_test.go`, `server/api/push_test.go`; spec `core/notifications-webpush.md`, web-pwa §24, settings/env/meta/READMEs/roadmap, release `0.8.65.json`

## v0.8.64 — Media library, kind breakdown & selected orphan cleanup

- [x] `GET /api/v1/admin/media` with `filter` (all/orphan/referenced), `kind` (image/video/audio/other), `q` (filename/id/content-type/owner), `sort` (newest/oldest/largest/smallest), `limit`/`offset`; enriched view adds `url`, `referenced`, `kind`, `account_handle`, `account_username`; response includes totals and orphan/referenced counts
- [x] `GET /api/v1/admin/media/stats` adds `types` (image/video/audio/other count + bytes)
- [x] `POST /api/v1/admin/media/cleanup` accepts `ids` (max 500, dedup; deletes only existing unreferenced media, counts `skipped`, `mode: selected`, audit `media.cleanup_selected`); age-based cleanup keeps `media.cleanup_orphans` and now also returns `skipped`/`mode`
- [x] Admin UI: kind breakdown chips; media library inside the media card with search/filter/sort toolbar, orphan checkboxes, selection bar with bulk delete + re-auth, thumbnail rows (image preview or kind icon, filename, badges, size/type/owner/date/open link), pagination
- [x] Tests in `server/api/admin_media_test.go`; release `0.8.64.json`; specs (media, web-pwa §23), READMEs, roadmap, meta, version bumps

## v0.8.63 — Plugin health diagnostics, error history & bulk test

- [x] Adapter `Status` adds `last_latency_ms` and `recent_errors` (up to 5 `{at, op, message}` entries, newest first, retained after recovery, cleared by `ResetSandbox`); `recordSuccess` measures latency, `recordFailure` records the operation
- [x] Manager `TestAll(ctx)` returns flattened `plugin.TestOutcome` per configured plugin; `POST /api/v1/admin/plugins/test-all` returns results with `ok_count`/`failed_count`/`tested_at`, audits `plugins.test_all`
- [x] `GET/PUT /api/v1/admin/plugins` include aggregate `summary` (total/healthy/degraded/suspended/unknown/requests/successful/failures)
- [x] Admin UI: health summary tiles + 「すべて疎通テスト」 button + last bulk run line; per-plugin success count/rate, last success/failure timestamps, latency and recent error history; unified flat test outcome display
- [x] Tests in `server/api/admin_plugins_health_test.go`; release `0.8.63.json`; specs, READMEs, roadmap, meta, version bumps

## v0.8.62 — Admin roles & scoped permissions

- [x] Roles: `admin` (full), `moderator` (overview, users.read/write/revoke, reports, feedback, audit), `operator` (overview, users.read, registration, federation, deliveries, settings.read/write, announcements, audit), `user`; `model/admin_role.go` defines 17 scopes, `NormalizeRole`, `AdminScopes`, `RoleHasScope`
- [x] Server enforcement: `requiredAdminScope(method, path)` mapping in `requireAdmin` (fail-closed for unknown paths, `403 insufficient_scope`), `forbidScopedAdminTarget` for full-admin targets, role updates via `PATCH /admin/users/{id}` with `users.role`, last-admin protection kept; scoped admins bypass maintenance; `accountView` exposes `admin_scopes`; overview includes `role`/`scopes`
- [x] Admin console: nav/console available to all admin roles; sidebar tabs, overview cards/alerts and action buttons filtered by scope; role badges and filter (admin/moderator/operator/user); full admin role `<select>` in user detail; backup/restore and KNP rotation hidden without `settings.danger`; conditional `loadAdmin` fetches
- [x] Tests in `server/api/admin_roles_test.go`; spec `core/admin-roles.md`; release `0.8.62.json`; READMEs, roadmap, meta, version bumps

## v0.8.61 — Admin security, audit search & announcement scheduling

- [x] Announcements: `publish_at` scheduling + draft/active/expired/scheduled states; `ActiveAt` respects publish time; due announcements detected by periodic sweep and list requests with SSE refresh; `expires_at` must follow `publish_at`; admin UI state badges and scheduling input
- [x] Audit log: `store.AuditFilter` / `ListAuditFilter` / `ListAuditActions`; `GET /api/v1/admin/audit` supports `q`, `action` (prefix), `actor`, `target_type`, `target_id`, `from`/`to` (RFC 3339 or YYYY-MM-DD), `limit`, `format=json|csv`; CSV export with UTF-8 BOM, formula-injection neutralisation and `audit.export` audit entry; admin UI search/filter/export toolbar
- [x] Plugin connectivity test: `plugin.Adapter.TestConnection` (live `/capabilities` probe bypassing cache, updates sandbox health), `plugins.Manager.Test`, `POST /api/v1/admin/plugins/{protocol}/test`, UI button + latency/capability/error result
- [x] Step-up re-auth: `POST /api/v1/admin/reauth` (password check, 15-minute token) + `X-Admin-Reauth` enforcement on restore, anonymize, KNP key rotation, maintenance toggle, bulk settings reset and orphan media cleanup; `admin_reauth_required` setting/env; UI password dialog with token reuse
- [x] Tests in `server/api/admin_v0861_test.go`; release `0.8.61.json`; specs, `README.md`, `README.ja.md`, `.env.example`, API metadata

## v0.8.60 — Instance settings, maintenance, backup & media cleanup

- [x] Settings UI: search, collapsible groups, modified-from-default badges + filter, per-item draft reset and server override reset, pre-save diff preview (password values masked), secret-free JSON export/import
- [x] Maintenance mode (`maintenance_mode` / `maintenance_message` settings + env): non-admin non-GET `/api/` requests return 503 `maintenance_mode` + Retry-After; reads, login/logout, passkey login and password reset allowed; admins unaffected; banner and `maintenance_mode` in `/api/v1/auth/registration`
- [x] Snapshot backup download and confirmed restore (`RESTORE`), validated against a probe store before applying, persisted via configured backend (`StatePersister`)
- [x] Media usage stats + orphan detection across profiles, posts (quotes/revisions), drafts and DMs; age-filtered cleanup (`older_than_hours`) deleting storage blobs and metadata
- [x] `store.LoadFromJSON` and `ListAllMedia`/`DeleteMediaAsAdmin`/`ReferencedMediaIDs`; tests in `server/api/admin_ops_test.go`; specs, `.env.example`, READMEs, roadmap, release `0.8.60.json`

## v0.8.59 — Delivery & federation operations upgrade

- [x] Keep dead-letter retry payloads (`dead_letter` flag on persisted retry jobs; skipped by auto-retry); KNP `RetryDelivery` / `DeliveryRetryable` with immediate manual attempt and fresh retry cycle
- [x] Admin delivery APIs: summary + per-domain aggregates + domain filter on `GET /admin/deliveries`, `GET /admin/deliveries/{id}` detail/retryable, `POST /admin/deliveries/{id}/retry`, bulk `POST /admin/deliveries/retry` (max 100)
- [x] Delivery log UI: summary cards, clickable detail panel (fields, reason, retry, block domain), single retry, bulk dead-letter retry, per-domain stats list with search/click filter
- [x] Managed federation lists: block/allow cards with search, add with reason, bulk text add, remove, mode save, JSON export/import; reasons/timestamps/added_by persisted (`blocked_entries`/`allowed_entries`); `POST /admin/federation/block` quick block from delivery detail
- [x] Tests (`server/knp/retry_test.go` manual dead-letter retry, `server/api/admin_deliveries_test.go` stats/detail/retry/federation entries); specs `core/web-pwa.md` §18, READMEs, roadmap, release `0.8.59.json`

## v0.8.58 — Admin user management upgrade

- [x] Admin Users search (display name / handle / username), role and status filters, sort (created asc/desc, name, last login), summary counters and clickable rows
- [x] User detail panel: profile + stats + last login/post + media usage + linked identities + active sessions + API tokens + passkeys + recent audit + admin note (max 2000 chars)
- [x] Suspend with reason and optional expiry (auto-lifted when expired); revokes sessions/API tokens; impossible to suspend self or last enabled admin; unsuspend action
- [x] Revoke all sessions, revoke all or individual API tokens, delete passkeys, change role from detail
- [x] Admin-issued 30-minute one-time password reset code (`kpr_…`), login-screen reset flow (`POST /api/v1/auth/password-reset`) revoking sessions/tokens; persisted as `admin_user_meta` / `password_resets`
- [x] Anonymize account with typed-username confirmation (clears profile, disables, revokes credentials, keeps posts as 削除済みユーザー)
- [x] New admin endpoints (`GET /admin/users/{id}`, revoke-sessions/tokens, delete token/passkey, password-reset, anonymize) + last-login recording + tests; specs `core/web-pwa.md` §17, `core/accounts.md`, READMEs, roadmap, release `0.8.58.json`

## v0.8.57 — Admin dashboard alerts, quick actions & auto-refresh

- [x] Overview dashboard header with last-updated time, 「30秒ごとに自動更新」 and 「最新情報に更新」; 30s overview-only refresh paused while page hidden, stopped on close/destroy
- [x] 「対応が必要な項目」 alert list for dead letters, failed deliveries, pending retries, pending registrations, open reports and open feedback with severity styling, counts, descriptions and one-tap filtered navigation
- [x] Clickable stat cards navigate to users, filtered deliveries (failed / dead letters), feedback, registration and open reports; 9th card for open reports
- [x] `GET /api/v1/admin/overview` adds `reports_open` (server + client type + test); spec `core/web-pwa.md` §16, READMEs, roadmap, release `0.8.57.json`

## v0.8.56 — Mobile admin console list → detail navigation

- [x] Admin console at mobile widths (max-width: 760px) becomes a master–detail flow: grouped list (インスタンス / モデレーション) with admin header card, section selection transitions to detail
- [x] `selectAdminTab()` + `mobileAdminDetail` state; detail header shows back button + tab title; Back/Escape returns to list, close resets; 更新 button kept in both panes
- [x] All 12 admin tabs keep counts in labels and chevron rows; shared mobile window CSS generalized for settings and admin windows
- [x] Spec `core/web-pwa.md` §15, READMEs, roadmap, release notes `0.8.56.json`; Svelte check/build + Go tests

## v0.8.55 — Mobile settings list → detail navigation

- [x] Mobile (max-width: 760px) settings window becomes a master–detail flow: grouped section list with profile header first, section selection transitions to detail
- [x] Detail header shows back button + section title; Back/Escape returns to list, close button always closes Settings; deep links with a section open detail directly
- [x] List rows use icon + label + chevron, sub-tabs remain in detail view, PWA install stays at the bottom of the list
- [x] Specs (`core/web-pwa.md` §14, `core/settings.md`), READMEs, roadmap, release notes `0.8.55.json`; Svelte check/build + Go tests

## v0.8.54 — Install button in Settings & 更新履歴 out of default sidebar

- [x] Remove transient 「アプリを追加」 PWA install button between 投稿 and the account row in the desktop sidebar; show it at the bottom of the Settings sidebar (after フィードバック) while `beforeinstallprompt` is available; mobile drawer install action unchanged
- [x] Remove `updates` from `DEFAULT_NAV_CONFIG.sidebar` (initial/reset default excludes 更新履歴); `更新履歴` remains addable from Settings → 表示設定 → ナビゲーション → サイドバー → 項目を追加
- [x] One-time migration for saved nav configs (`knotia-nav-updates-default-v2`): remove `updates` once on first load, then keep it if the user re-adds it
- [x] Specs (`core/web-pwa.md`), READMEs, roadmap, release notes `0.8.54.json`; Svelte check/build + Go tests

## v0.8.53 — External chat unread badges, notifications & send retry

- [x] Client-side unread tracking for Linoa/Fluxer/Zulip: track up to 3 recently opened channels per provider in localStorage `knotia-chat-unread-v1`, poll every 20s while open, count other users' messages after last-read timestamp
- [x] Rail badges per provider, channel/stream row badges, Messages nav badge summed with local DM unread; focused visible channel marks read, returning focus clears active channel
- [x] In-app new-message notice + optional desktop Notification setting (Settings → 表示設定 → ナビゲーション → チャットサービス, permission flow, hidden-page only, click focuses window)
- [x] Failed send retry: keep Linoa/Fluxer content and Zulip content+topic, 「再送」 button in error banners, clear on success/channel switch; 409 errors reload connection status and show reconnect guidance
- [x] Specs `core/integrations.md`, `core/settings.md`, `core/web-pwa.md` §13, READMEs, roadmap, release notes `0.8.53.json`; Svelte check/build + Go tests

## v0.8.52 — AT Protocol image uploads & quote embeds

- [x] Image attachments on AT Protocol posts: up to 4 JPEG/PNG/WebP/GIF images from KNOTIA `/media/` (2 MB each), loaded through configured media storage (local or S3), uploaded with `com.atproto.repo.uploadBlob` (raw body + content type) and embedded as `app.bsky.embed.images` with ALT text + aspectRatio
- [x] Quote embeds: `app.bsky.embed.record` for AT Protocol posts; `app.bsky.embed.recordWithMedia` when images + quote are combined; native KNOTIA quote targets publish text/images without an AT Protocol quote embed
- [x] Validation and UI: reject external attachment URLs, non-image media, >4 images and >2 MB images; composer warning for video/audio sent to AT Protocol; updated destination hints, settings text and limits
- [x] Tests: OAuth DPoP + app-password Bearer uploadBlob, image embed fields (blob ref, alt, aspectRatio), quote/recordWithMedia shapes, invalid attachment rejections; spec `interoperability/atproto.md` v0.8, READMEs, roadmap, release notes `0.8.52.json`

## v0.8.51 — AT Protocol session persistence & startup restore

- [x] Persist OAuth sessions in `model.ATProtoSession` / snapshot `atproto_sessions` (DID, handle, PDS, tokens, expiry, token endpoint, client ID, base64url DPoP private key)
- [x] Adapter `SessionPersistence` bridge (`SetSessionPersistence`, `SetPersistSessions`, `RestoreSessions`, `SessionPersisted`, `PersistSessionsEnabled`): restore on startup, proactive refresh when expired/near expiry, drop revoked token records, persist rotated tokens
- [x] Admin setting `atproto_persist_sessions` / `KNOTIA_ATPROTO_PERSIST_SESSIONS` (default on, runtime): disabling deletes stored OAuth records while keeping live memory sessions; enabling saves active OAuth sessions; app-password sessions never persisted and password login removes stored OAuth record
- [x] Status API exposes `persisted` / `persist_enabled`; settings UI shows 「再起動後もログインを維持」 / 「サーバーメモリ内（再起動で再ログイン）」; logout deletes persisted data
- [x] Tests for snapshot round-trip/restore, restored DPoP publish, expired-token startup refresh, revoked refresh drop, disable/enable persistence, logout cleanup and password-session non-persistence; spec `interoperability/atproto.md` v0.7, settings/rest-api/README/roadmap, release notes `0.8.51.json`

## v0.8.50 — Bluesky / AT Protocol OAuth login

- [x] AT Protocol OAuth public client: client metadata endpoint (`GET /api/v1/atproto/oauth/client-metadata.json`), PAR + PKCE S256 + DPoP ES256 with nonce retry, authorization URL (`POST /api/v1/atproto/oauth/start`), callback with code exchange / issuer / sub / scope verification (`GET /api/v1/atproto/oauth/callback`)
- [x] DPoP-bound PDS sessions: `Authorization: DPoP`, nonce retry, rotating refresh token on 401; `auth_method` / `oauth_available` in session status; `DELETE /api/v1/atproto/session` logout
- [x] One-step app-password login that auto-links a verified AT Protocol identity; OAuth callback auto-links too; mismatched existing identity rejected (409)
- [x] Settings → 連携・Identity → AT Protocol redesigned: handle/DID + 「Bluesky でログイン」, app-password fallback details, connected card with DID/PDS/auth method and ログアウト; callback entry `/?atproto=connected|error`
- [x] Fake OAuth/PDS tests verifying DPoP signatures, PAR, PKCE, token exchange/refresh and PDS writes; API tests for metadata/start/callback/auto-link/logout/loopback OAuth unavailable; spec `interoperability/atproto.md` v0.6, settings/rest-api/README/roadmap, release notes `0.8.50.json`

## v0.8.49 — Chat service rail toggles

- [x] Settings → 表示設定 → ナビゲーション に「チャットサービス」タブ: KNOTIA DM / Linoa / Fluxer / Zulip の表示スイッチ、最後の1つはオフ不可、現在のサービスをオフにした場合は残りのサービスへ自動切替
- [x] `knotia-nav-config-v1` に `chatServices` を保存（既存設定は全サービス表示、初期設定に戻すで全サービスへ復元）
- [x] サービスレールの非表示対応、チャット連携設定の「開く」/ Linoa OAuth 完了時の自動再有効化、モバイル・ペイン切替との整合
- [x] Specs (`core/settings.md`, `core/web-pwa.md` §12, `core/integrations.md`), READMEs, release notes `server/release/releases/0.8.49.json`; Svelte check/build + Go tests

## v0.8.48 — Fluxer & Zulip chat integrations

- [x] Fluxer provider (`server/integration/fluxer.go`): bot/user-session token credentials, `/.well-known/fluxer` API discovery, guilds as communities, text channels, messages, invites, members, discover/join; `POST /api/v1/integrations/fluxer/credentials`
- [x] Zulip provider (`server/integration/zulip.go`): email + API key Basic auth, single `org` community, subscribed streams as channels, topic listing, topic-filtered message list/send/delete, stream create/edit/archive, members
- [x] Credential provider framework (`CredentialProvider`), updated settings (`fluxer_default_server` / `zulip_default_server`, env vars), API routes (`credentials`, `channels/{id}/topics`, `topic` / `channel_id` parameters) and OpenAPI metadata
- [x] Frontend: live Fluxer workspace reusing the Linoa-style provider flow (self-service hidden for bot tokens), Zulip topic workspace with stream modal/composer topic input, settings cards without 準備中, mobile `zulip-active` pane rules and topic styling
- [x] Fake Fluxer/Zulip integration tests (`server/api/integrations_extra_test.go`), updated provider assertions; specs (`core/integrations.md` v0.2, `core/settings.md`, `core/web-pwa.md`, `api/rest-api.md`), READMEs, `.env.example`, release notes `server/release/releases/0.8.48.json`; Svelte check/build + Go tests

## v0.8.47 — Sidebar display modes & official Concrnt/Matrix logos

- [x] Settings → 表示設定 → ナビゲーション → サイドバー: 文字付 / アイコンのみ / 文字のみ display modes stored in `knotia-nav-config-v1` (`sidebarDisplay`), with icon-only narrow sidebar and text-only iconless items; mobile bar/drawer unchanged
- [x] Concrnt official Square SVG logo (`web/static/concrnt-logo.svg`, from https://square.concrnt.net/misc/assets/) used in desktop sidebar, mobile bar, drawer and navigation settings
- [x] Matrix official favicon mark (`web/static/matrix-logo.svg`, from https://matrix.org/assets/favicon.svg) with `currentColor` used in the same nav locations
- [x] Specs (`core/settings.md`, `core/web-pwa.md`), READMEs, release notes `server/release/releases/0.8.47.json`; Svelte check/build + Go tests

## v0.8.46 — Chat workspace (3-pane) & Linoa integration with extensible providers

- [x] Messages view redesigned as a three-pane workspace: service rail (KNOTIA DM / Linoa / Fluxer / Zulip), searchable conversation or community/channel list, chat/main panel, and 「新しいチャット（プレビュー）」 empty state
- [x] Extensible provider registry (`server/integration`): Linoa implemented; Fluxer and Zulip registered as planned providers with descriptors and planned capabilities
- [x] Linoa OAuth 2.0 Authorization Code + PKCE connect/callback popup flow, token refresh with rotation, reconnect handling, best-effort revoke on disconnect
- [x] Linoa management API proxy: me, discover, communities CRUD, join/leave, members, invites (create/list/revoke), channels (create/update/delete), channel messages (list/send/delete), idempotency keys on mutations
- [x] Settings → 連携・Identity → チャット連携: connect form with redirect URI copy, connected account, reconnect/disconnect, planned provider cards; admin settings `linoa_client_id`, `linoa_default_server`, `linoa_redirect_uri`
- [x] Snapshot persistence for external integrations; specs (`core/integrations.md`, `core/settings.md`, `core/web-pwa.md`, `api/rest-api.md`), READMEs, release notes `server/release/releases/0.8.46.json`; Go tests + Svelte check/build

## v0.8.45 — Registration policies: open, approval, invite-only & registration closed

- [x] Four admin-selectable registration policies (`registration_policy` setting / `KNOTIA_REGISTRATION_POLICY`): open, approval, invite, closed; bootstrap stays open until the first admin exists
- [x] Approval flow: pending registrations stored separately with hashed passwords, hidden from accounts/search/federation, `403 approval_pending` login, admin approve/reject with audit entries
- [x] Invite flow: admin invite codes with note, max uses (0 = unlimited), expiry, copy and revoke; atomic consumption with refund on failed registration
- [x] Public `GET /api/v1/auth/registration` + `registration` in `/api/v1/meta`; auth UI shows closed/approval/invite states and pending message
- [x] Admin console 登録・招待 tab for policy cards, pending approvals and invite management; overview pending count
- [x] Snapshot persistence for pending registrations and invite codes; specs (`core/accounts.md`, `core/settings.md`, `api/rest-api.md`), READMEs, release notes `server/release/releases/0.8.45.json`; Go tests + Svelte check/build

## v0.8.44 — Customizable sidebar/mobile navigation; feedback and theme consolidated into Settings

- [x] Navigation registry + localStorage config (`knotia-nav-config-v1`) for sidebar and mobile bottom bar item order/visibility
- [x] Settings → 表示設定 → ナビゲーション: サイドバー / モバイルナビゲーション tabs with drag-and-drop + up/down reorder, add/remove items, max 4 mobile items, drawer de-duplication toggle, reset to defaults
- [x] Moved feedback into Settings → サポート → フィードバック and theme/appearance into Settings → 表示設定 → テーマ・外観; removed sidebar/mobile-drawer theme and feedback buttons
- [x] Specs (`core/settings.md`, `core/web-pwa.md`), READMEs, release notes `server/release/releases/0.8.44.json`; Svelte check/build verified

## v0.8.43 — Lightbox zoom/swipe, emoji history/custom emoji, MFM preview, Concrnt selector, auto infinite scroll/pull-to-refresh/read position, ALT editor

- [x] Lightbox: 100–400% zoom (buttons, wheel, double-click, pinch, +/-/0 keys) + touch swipe navigation and swipe-down close
- [x] Emoji picker: recent history (24, localStorage), local custom emoji manager in Settings → 外観, custom tab with images, `:shortcode:` insertion
- [x] Composer preview: MFM subset ($[x2..x4], spin/flip/shake/jump/tada/jelly/twitch/blur, fg/bg color, font) + custom emoji image rendering + Markdown-style formatting
- [x] Concrnt: community dropdown in home composer, target banner/clear, search count/clear, redesigned cards with selected state + quick select/open
- [x] Timeline: IntersectionObserver auto load-more sentinel, pull-to-refresh touch gesture, per-scope/filter/view scroll position memory and restore
- [x] Composer attachment ALT editor: labeled ALT field, character counter, 2-row textarea
- [x] Specs (`core/web-pwa.md`, `core/media.md`), READMEs, release notes `server/release/releases/0.8.43.json`; Svelte check/build + Go/SDK checks

## v0.8.42 — Matrix browser live sync (/sync), unread badges, read receipts & auto-reconnect

- [x] `MatrixClient.sync` long-polling with filter, `since` batch token and AbortSignal support; `markRead` via `read_markers`
- [x] MatrixView live sync loop with status indicator, last-sync time, exponential backoff reconnect, session-change abort and persisted toggle
- [x] Live room updates: new messages merged/deduped into the open room, new joined rooms added, unread notification badges per room, read receipts sent on open/new messages
- [x] E2EE decryption remains unsupported (encrypted events keep placeholder)
- [x] Spec (`interoperability/matrix.md` v0.3), READMEs, release notes `server/release/releases/0.8.42.json`; Svelte check/build + full Go tests

## v0.8.41 — Major update: notification center, hashtag pages, profile upgrades, connections hub, PWA share & onboarding

- [x] Notification center: grouped likes/reactions/reposts, type tabs (all/unread/like/reply/mention/follow/DM), unread emphasis, group & individual read, protocol badges
- [x] Hashtag page view + `GET /api/v1/tags/{tag}` (latest/popular, protocol counts, related tags), tag/trend navigation with back
- [x] Profile upgrades: header image (`header_url`), pinned post (`pinned_post_id`, `PUT /api/v1/accounts/me/pinned-post`), share + QR code (`qrcode`), `/?u=` profile deep link, follow-list filter
- [x] 「マイ連携」 connections dashboard (protocol statuses, recent deliveries, recent crossposts)
- [x] Auto theme mode + compact density; PWA Web Share Target (`/share`); composer offline auto-save/restore + Markdown-style preview; 3-step onboarding
- [x] Tests (tag API, header/pin), specs (`core/accounts.md`, `core/web-pwa.md`, `api/rest-api.md`), READMEs, release notes `server/release/releases/0.8.41.json`

## v0.8.40 — Major update: media viewer, composer upgrades, appearance settings & timeline new-posts UX

- [x] Fullscreen media lightbox (prev/next buttons + arrow keys, Esc/backdrop close, captions, download, image/video/audio)
- [x] Profile / user-profile tabs with media gallery grid + lightbox; profile post fetch raised to 100
- [x] Composer drag & drop + clipboard paste media upload, category emoji picker (~80 emoji) with cursor insertion
- [x] Composer text stats and per-target limits (AT Protocol 300 graphemes / 3000 bytes, Nostr 32 KiB, Concrnt)
- [x] Appearance settings: dark/light theme buttons, 6 accent color presets, font size small/normal/large (localStorage)
- [x] Home timeline 「新着 N 件」 sticky pill via SSE + load-more pagination (`offset`/`total`/`has_more` API)
- [x] Tests (timeline pagination), specs (`core/web-pwa.md`, `core/media.md`, `api/rest-api.md`), READMEs, release notes `server/release/releases/0.8.40.json`

## v0.8.39 — Plugin sandboxing, rate limiting, circuit breaker & health observability

- [x] Plugin transport sandbox: pinned IP resolution + private/loopback/link-local/multicast/CGNAT blocking (opt-in `allow_private_network` or `KNOTIA_PLUGIN_ALLOW_PRIVATE=1`), no env proxy, same-host redirects only
- [x] `allowed_capabilities` allowlist clamping, per-plugin `max_requests_per_minute` token bucket (default 120, max 6000)
- [x] Circuit breaker: 5 consecutive failures suspend the plugin for 30s; success resets; `POST /api/v1/admin/plugins/{protocol}/reset`
- [x] Admin API status snapshot per plugin (`healthy|degraded|suspended`, counters, last error/success, suspended_until)
- [x] Admin console plugin cards: sandbox settings, live status badges/counters, reset button
- [x] Tests (sandbox, allowlist, rate limit, breaker/reset, admin API, manager), spec (`interoperability/adapter-plugins.md` v0.3), READMEs, `.env.example`, release notes `server/release/releases/0.8.39.json`

## v0.8.38 — Major update: crosspost hub & remote handover

- [x] Standalone crosspost registry API: `GET/POST /api/v1/crossposts`, `DELETE /api/v1/crossposts/{id}`, `POST /api/v1/crossposts/{id}/delete` (Nostr bridge NIP-09)
- [x] Composer registers standalone Nostr/Concrnt/Matrix crossposts when no native post is created; `server_delete` flag for bridge-signed Nostr
- [x] Web 「クロスポスト」 hub view: list, open linked native post, delete via NIP-09 / Concrnt delete doc / Matrix redaction / server bridge delete
- [x] Remote handover API `POST /api/v1/accounts/me/import/remote`: fetch old instance export with API token, shared archive import pipeline (profile/posts/media/DMs/feeds/views/follows), SSRF guard (blocked private/loopback/link-local/CGNAT, same-host redirects, 96 MiB / 90 s), `KNOTIA_HANDOVER_ALLOW_PRIVATE=1` for local verification
- [x] `dm_unmatched_peers` guidance in import responses and Settings → データ・移行 → リモート引き継ぎ UI; Move guidance updated
- [x] SDK methods/types, API docs/OpenAPI catalog, specs (`objects`, `account-export`, `account-migration`, `rest-api`), READMEs, `.env.example`
- [x] Tests (crosspost API/standalone/bridge delete, remote handover security & import, SDK), Svelte check/build, full Go tests, release notes `server/release/releases/0.8.38.json`

## v0.8.37 — Resting active state = icon color only; circle background on hover/press

- [x] Liked/selected action buttons show only accent-colored icon (filled star) at rest; accent-soft circle background appears only on hover/focus/press
- [x] Applies to like, bookmark, repost, reply, quote, reaction picker, edit; counts stay plain
- [x] Release notes `server/release/releases/0.8.37.json`

## v0.8.36 — Unified action hover/active effects and repost toggle

- [x] Liked star gets its accent-soft circular background back (count stays plain)
- [x] All post action buttons share the accent-soft circular hover/focus/active effect (danger actions keep red)
- [x] Selected/open states highlighted: reply, quote, repost, bookmark, emoji picker, edit
- [x] Repost toggle (`DELETE /posts/{id}/repost`, Undo for AP/KNP, NIP-09 kind 5 for Nostr) and `viewer_repost_event_id`
- [x] Tests, specs, READMEs and release notes `server/release/releases/0.8.36.json`

## v0.8.35 — Action notification cleanup and stable action bar

- [x] Routine action success banners removed (like/unlike/react, bookmark, mute/block, poll, follow/unfollow, edit, reply, post success); failures/errors remain
- [x] Post action bar uses fixed-width equal-spaced cells; repost/like counts overlay the cell edge so icons never shift when counts change
- [x] Liked state is just a purple/filled star (no background circle, no colored count pill); count stays plain muted text
- [x] Service worker cache bumped; release notes `server/release/releases/0.8.35.json`

## v0.8.34 — Per-platform reactions, like toggle, and feed/composer UI cleanup

- [x] Reaction summary `by_protocol` breakdown (knotia/activitypub/nostr/concrnt/matrix/atproto), `emoji_urls`, viewer state (`viewer_liked`, `viewer_reposted`, `viewer_emojis`, event IDs)
- [x] Like button defaults to KNOTIA likes; hover/focus/tap shows per-platform like counts; active liked styling with `aria-pressed`
- [x] Like and emoji reaction toggle + removal API (`DELETE /posts/{id}/like`, `/react?emoji=`, `/repost`) with Undo for ActivityPub/KNP and NIP-09 kind 5 for Nostr
- [x] Inbound emoji reactions: ActivityPub EmojiReact + Misskey `_misskey_reaction` + custom emoji tags + Undo; Concrnt `associations` sync/reconcile; Nostr global engagement + immediate local mirror of client-signed events + NIP-30 emoji URLs
- [x] Home timeline protocol filter chips moved to Settings → プロトコル・配信 → タイムライン表示 (localStorage)
- [x] Trends limited to top 5; composer results show failures only
- [x] Inline home composer moved to a global compose modal (sidebar button, drawer, FAB on all views, quote)
- [x] Tests (API, AP inbound/Undo, Nostr signed events, Concrnt reconciliation), specs, READMEs and release notes `server/release/releases/0.8.34.json`

## v0.8.33 — Runtime custom protocol plugins (admin UI, live reload & deletion)

- [x] Runtime plugin manager (`server/plugins`): loads `var/adapter-plugins.json` by default, validates/protects built-in protocols, atomically writes configs (0600), swaps plugin adapters in the live registry, updates KNP protocol list via callback
- [x] Admin API: `GET /api/v1/admin/plugins` (token-masked list + path), `PUT /api/v1/admin/plugins` (validated save, live reload, token preservation / `clear_token`, audit `plugins.update`, SSE topic `plugins`)
- [x] Admin console 「プラグイン」 tab: add/remove/edit plugin cards (protocol, display_name, base_url, Bearer token, timeout_seconds), token-set badge and clear option, 「保存して即時反映」
- [x] Generalized server-side post deletion propagation: AT Protocol linked identities and custom plugin protocols delete remote objects via adapter `Delete` using stored publish delivery IDs; records delete deliveries
- [x] Tests: plugin manager load/save/swap/collision/invalid URL, admin plugin API auth/validation/token handling/live capabilities, plugin publish+delete end-to-end; full checks
- [x] Specs (`interoperability/adapter-plugins.md` v0.2, `api/rest-api.md`), READMEs and release notes `server/release/releases/0.8.33.json`

## Later

- [x] Cross-instance handover tooling (remote media import, DM peer mapping guidance) — v0.8.38
- [x] Deleting standalone crosspost-only posts (posts created without a native KNOTIA post) — v0.8.38
- [x] Matrix browser live incremental sync (/sync), unread badges and read receipts — v0.8.42
- [ ] Matrix E2EE decryption (Megolm/Olm) for encrypted rooms
- [ ] Blacksky/AppView-specific custom lexicons and private community posts

Admin manageability series v0.8.57–v0.8.64 is complete.
