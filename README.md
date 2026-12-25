<p align="center">
  <img src="web/static/logo.png" alt="KNOTIA logo" width="140" />
</p>

# KNOTIA

**Beyond Protocol Boundaries.**  
**One Platform. Every Protocol.**

KNOTIA is an independent, decentralized and interoperable social platform. It runs as its own social network — with its own accounts, social graph, posts and federation protocol (KNP) — and connects to other networks such as ActivityPub (Mastodon, Misskey, Pleroma), Nostr and AT Protocol (Bluesky) through a dedicated interoperability layer.

[日本語版 README はこちら](README.ja.md)

> **Status:** v0.8.73 — **Federated custom emoji**: catalog emojis now travel across protocols — ActivityPub Notes carry Emoji tags (absolute icon URLs) for `:shortcode:` references and EmojiReact/Undo include them; inbound Note tags are stored per-post as `emoji_urls` via the media proxy. KNP posts gain `emoji_urls` and EmojiReact/Undo activities gain `emoji_url`; remote emojis render inline in posts and quotes. v0.8.72 — **Custom emoji reactions & picker search**: catalog custom emojis can be used as post reactions (`:shortcode:` tokens resolved to canonical form with stored `emoji_url`; unknown/disabled tokens rejected), rendered as image pills and available in the reaction picker. The composer カスタム tab gains search and category chips, and Nostr custom emoji reactions carry NIP-30 emoji tags. v0.8.71 — **Custom emoji catalog**: instances can manage a shared catalog of custom emoji (`shortcode`, http(s)/`/media/` URL, optional category, enabled) via the admin console カスタム絵文字 tab and `/api/v1/admin/emojis` APIs. `GET /api/v1/emojis` exposes enabled entries; posts, quotes and the composer preview render `:shortcode:` as inline images, and the emoji picker merges the server catalog with browser-local emojis. v0.8.70 — **Outbound webhooks**: admins can register up to 50 HTTP webhooks receiving signed event notifications (`post.created`, `account.created`, `report.created`, `report.resolved`, `feedback.created`, or `*`) with HMAC-SHA256 signatures (`X-Knotia-Signature`), test sends, secret rotation, a 200-entry delivery log with filters and manual retry. Admin console Webhook tab + `/api/v1/admin/webhooks` APIs (settings.read/write scopes). v0.8.69 — **Observability — Prometheus `/metrics` & admin system status**: `GET /metrics` exports Prometheus text metrics (build info, uptime, goroutines, SSE clients, memory/GC, store/media/orphan/delivery/moderation counts, plugin health and request counters) with optional `metrics_token` Bearer/`X-Metrics-Token` auth. Settings → 監視・メトリクス toggles `metrics_enabled` (404 when off) and the token. `GET /api/v1/admin/system` and the overview システム状態 card show runtime, memory, GC, SSE, store/media, retry/dead-letter and plugin health with a 30-second auto refresh. v0.8.68 — **Advanced search & discovery**: `GET /api/v1/search` supports operators in `q` (`from:`, `has:media|image|video|audio|poll|quote|cw`, `is:reply|original|quote`, `since:`/`until:`, `protocol:`, `sort:`, `-exclude`, `"quoted phrase"`) and matching query parameters, returns `post_total` and parsed metadata, and sorts latest/oldest. The search view adds a collapsible filter panel (author, kind, post type, protocol, date range, sort), result tabs (all/posts/accounts/tags), tag chips and operator-aware saved searches. v0.8.67 — **UI motion & animation toggle**: a lightweight CSS motion system adds moderate transitions and entry animations across the app — view switches, timeline posts, notification rows, staggered settings/admin cards and overview stat cards, modals, windows, lightbox, mobile drawer, banners/panels, buttons/chips/nav hover & press feedback, avatars, nav icons and form controls. Settings → 表示設定 → テーマ・外観 provides an 「アニメーション効果」 toggle stored in localStorage (`knotia-motion`, `data-motion` on `<html>`), and the OS `prefers-reduced-motion` preference is respected by default. v0.8.66 — **Content warnings (CW) & spoiler collapse**: posts, replies, drafts and scheduled posts can carry an optional `content_warning` (max 300 characters, trimmed). The composer and reply box have CW controls; timelines collapse CW posts (body, media, quote cards and polls) behind a 「内容を表示」 / 「内容を隠す」 toggle, with independent collapse for quoted posts. Editing/revisions track CW changes. ActivityPub maps CW to Note `summary` in both directions, KNP carries it in post JSON, and personal Nostr signing adds a NIP-36 `content-warning` tag. v0.8.65 — **Web Push notifications**: KNOTIA can deliver browser/PWA notifications while the app is closed using VAPID + aes128gcm implemented with the Go standard library. Users can register/unregister devices, send a test notification, toggle per-event notification types (follow/reply/mention/like/reaction/repost/DM/poll/scheduled/feedback), and manage subscriptions from Settings → 通知・Web Push. The service worker displays pushes and opens the in-app notifications view on click (`/?view=notifications`). Admin settings: `web_push_enabled`, `web_push_vapid_subject`. v0.8.64 — **Media library & cleanup UX**: the admin console gains a media library (`GET /api/v1/admin/media`) with orphan/referenced, kind, keyword (filename/ID/owner) filters, sorting and paging, thumbnails and owner/usage metadata. Media stats now include a per-kind count/byte breakdown (`types`), and orphan media can be selected individually and deleted in bulk (`POST /api/v1/admin/media/cleanup` with `ids`, max 500, skips referenced/missing, re-auth + `media.cleanup_selected` audit). v0.8.63 — **Plugin health diagnostics**: external adapter plugins now expose aggregate health summaries (total/healthy/degraded/suspended, requests/successes/failures), last request latency, last failure timestamp and the five most recent error records in their sandbox status. `POST /api/v1/admin/plugins/test-all` probes every configured plugin in one request (per-plugin ok/latency/capabilities/error plus ok/failed counts) and an admin UI summary row, error history and 「すべて疎通テスト」 button surface the results. v0.8.62 — **Admin roles & scoped permissions**: administrator access is split into three roles — full admin (`admin`), `moderator` (reports, post removal, feedback, user suspension, credential revocation, audit) and `operator` (settings, federation/relays, plugins, deliveries, registration, announcements, read-only users, audit). Admin API requests are checked against 17 server-side scopes (`403 insufficient_scope`), scoped admins cannot modify full-admin accounts, and the admin console filters tabs, overview cards and action controls by scope. Account responses include `admin_scopes`. v0.8.61 — **Admin security, audit & plugin operations**: announcements now support drafts and scheduled publishing (`publish_at`), the audit log supports full-text search, action/actor/date filters and CSV export, external adapter plugins gain a live connectivity test (`POST /api/v1/admin/plugins/{protocol}/test`), and destructive admin operations (snapshot restore, account anonymization, KNP key rotation, maintenance toggle, bulk settings reset, orphan media cleanup) require step-up confirmation with the admin password (`POST /api/v1/admin/reauth`, 15-minute `X-Admin-Reauth` token, toggleable via `admin_reauth_required`). v0.8.60 — **Instance settings, maintenance, backup & orphan media cleanup**: admin instance settings gain search, collapsible groups, 「既定値から変更」 badges, per-item reset, pre-save diff preview and secret-free export/import. A maintenance mode blocks non-admin API writes (reads/login stay available) with a site banner, JSON snapshot backup download / confirmed restore is built in, and media usage stats show orphan uploads with age-filtered cleanup. v0.8.59 — **Delivery & federation operations**: the admin delivery log gains a detail panel, immediate single retry and bulk dead-letter retry (for KNP deliveries with stored retry payloads), 5 summary cards, and per-domain delivery statistics with search and filtering. Federation policy is now managed through searchable block/allow lists with reasons, timestamps, bulk text add, JSON export/import, and a quick 「このドメインをブロック」 action from delivery details. v0.8.58 — **User management upgrade**: admin Users now supports search, role/status filters and sorting, plus a detail panel with sessions, API tokens, passkeys, media usage, linked identities, recent audit history and admin notes. Admins can suspend accounts with a reason and optional expiry (auto-lifted), revoke sessions/tokens/passkeys, issue 30-minute one-time password reset codes (redeemable from the login screen), and anonymize accounts after typing the username. v0.8.57 — **Admin dashboard alerts, quick actions & auto-refresh**: the admin overview now highlights actionable alerts (dead letters, failed deliveries, pending retries, pending registrations, open reports, open feedback) with one-tap navigation to the filtered view, makes stat cards clickable, shows the last-updated time and refreshes the overview every 30 seconds while open; `/api/v1/admin/overview` adds `reports_open`. v0.8.56 — **Mobile admin console list → detail navigation**: the admin console now uses the same mobile master–detail flow as Settings — a grouped list (インスタンス / モデレーション) with an admin header card transitions to each admin tab with a back button, tab title and Back/Escape to the list; desktop keeps the sidebar layout. v0.8.55 — **Mobile settings list → detail navigation**: on mobile widths, opening Settings now shows a grouped list of setting categories with a profile header; selecting an item transitions to that section's page with a back button and section title, and Back/Escape returns to the list. Desktop settings keep the sidebar layout. v0.8.54 — **Install button moved to Settings & 更新履歴 removed from default sidebar**: the transient 「アプリを追加」 button in the desktop sidebar now lives at the bottom of the Settings sidebar; 更新履歴 is no longer a default sidebar item (existing configs are migrated once and users can re-add it from Settings → 表示設定 → ナビゲーション). v0.8.53 — **Chat unread badges, notifications & send retry**: Linoa/Fluxer/Zulip track recently opened channels (up to 3 per service) while the page is open, show unread counts on the service rail, channel lists and Messages nav badge, send in-app/browser notifications for new messages, and keep failed sends for one-click retry with reconnect guidance. v0.8.52 — **AT Protocol image & quote posts**: publish up to 4 images with alt text and aspect ratio to Bluesky/PDS via `uploadBlob` + `app.bsky.embed.images`, quote AT Protocol posts with `embed.record`, and combine both with `recordWithMedia`; text remains limited to 300 graphemes / 3000 bytes and videos/audio/polls are still unsupported. v0.8.51 — **AT Protocol sessions survive restarts**: OAuth access/refresh tokens and the DPoP key are persisted server-side (JSON snapshot / PostgreSQL), restored automatically on startup, refreshed when expired, and deleted on logout; admin setting `atproto_persist_sessions` (`KNOTIA_ATPROTO_PERSIST_SESSIONS`) controls persistence (default on). App-password sessions remain memory-only. v0.8.50 — **Bluesky / AT Protocol login made easy (OAuth)**: sign in from Settings → 連携・Identity → AT Protocol with 「Bluesky でログイン」 using AT Protocol OAuth (DPoP + PKCE + PAR), or use the one-step app-password fallback; login auto-links the Identity, creates a PDS session and can be logged out from the same card. v0.8.49 — **Message service toggles**: show or hide KNOTIA DM, Linoa, Fluxer and Zulip in the Messages service rail from Settings → 表示設定 → ナビゲーション → チャットサービス; the choice is stored per browser in `knotia-nav-config-v1`. v0.8.48 — **Fluxer & Zulip integrations**: connect Fluxer with a bot token or user session token and Zulip with email + API key to manage servers/streams, channels, topics, invites and messages from the KNOTIA Messages workspace. v0.8.47 — **Sidebar display modes & official service logos**: choose 文字付 / アイコンのみ / 文字のみ for the desktop sidebar in Settings → 表示設定 → ナビゲーション; Concrnt and Matrix sidebar icons now use the official logos from square.concrnt.net and matrix.org. v0.8.46 — **Chat workspace & Linoa integration**: Messages is now a three-pane workspace (service rail, searchable list, chat pane) with a built-in extension for Linoa — sign in with OAuth 2.0 PKCE and manage Linoa communities, channels, invites and channel messages from KNOTIA; Fluxer and Zulip are reserved as planned providers behind the same registry. v0.8.45 — **Registration policies**: admins choose open, approval, invite-only or closed registration from Admin → 登録・招待; approval requests can be approved/rejected, invite codes can be issued/copied/revoked, and the auth screen adapts to the policy. v0.8.44 — **Customizable sidebar & mobile navigation**: reorder, add/hide and reset sidebar and mobile bottom-bar items from Settings → 表示設定 → ナビゲーション, with a drawer de-duplication toggle; feedback and light/dark theme switching now live in Settings (表示設定 / サポート). v0.8.43 — **Lightbox zoom/swipe, emoji history & custom emoji, MFM preview, Concrnt selector, timeline gestures**: zoomable/swipeable media viewer, recent & custom emoji, MFM-subset composer preview, Concrnt community dropdown/carded selector, auto infinite scroll, pull-to-refresh, read-position memory and an improved ALT editor. v0.8.42 — **Matrix live sync**: the Matrix page now uses /sync for real-time messages, per-room unread badges, read receipts and auto-reconnect (E2EE decryption remains unsupported). v0.8.41 — **Notification center, hashtag pages, profile upgrades, connections hub, PWA share & onboarding**: grouped notifications with type tabs, dedicated hashtag pages, header image/pinned posts/share QR, a 「マイ連携」 dashboard, auto theme/compact mode, Web Share Target, composer auto-save/preview and a 3-step onboarding. v0.8.40 — **Media viewer, composer upgrades, appearance settings & new-posts pill**: fullscreen media lightbox with profile media galleries, composer drag/drop & paste uploads, emoji picker, per-target character limits, theme/accent/font-size settings, and a 「新着 N 件」 timeline pill with load-more pagination. v0.8.39 — **Plugin sandboxing & health observability**: external adapter plugins now run with a network sandbox (private/loopback blocked by default), capability allowlist, per-minute rate limit and a circuit breaker; the admin console shows live sandbox status and can reset it. v0.8.38 — **Crosspost hub & remote handover**: standalone Nostr/Concrnt/Matrix crossposts can now be listed and deleted from the new 「クロスポスト」 view, and a new remote handover flow imports an old KNOTIA instance archive (profile, posts, media, DMs, feeds, views, follows) using its URL and an API token. v0.8.37 — **Resting active states vs hover effects**: selected actions (liked, bookmarked, reposted, etc.) now show only an accent-colored icon (filled star) at rest; the circular background appears only on hover/focus/press. v0.8.36 — **Unified action hover/active effects & repost toggle**: liked stars get their circular accent background back, and reply/quote/repost/bookmark/reaction/edit buttons share the same accent hover/press/selected effect. Reposts now toggle off on a second click. v0.8.35 — **Action notification cleanup & stable action bar**: routine success banners for likes/reactions/bookmarks/follows were removed, the post action bar now uses fixed equal-width cells so counts never shift icons, and the liked state is just a purple star without background/count highlights. v0.8.34 — **Per-platform reactions, like toggle & feed/composer UI cleanup**: likes show KNOTIA's count by default with a hover/tap breakdown per platform; emoji reactions from Misskey/Akkoma (ActivityPub), Concrnt and Nostr are ingested with custom emoji images; likes can be toggled off (Undo for ActivityPub/KNP, browser-signed NIP-09 kind 5 for Nostr) with clear active state. The timeline protocol filter moved to Settings, trends are limited to 5, composer results show failures only, and the composer moved into a modal. v0.8.33 — **runtime custom protocol plugins**: external HTTP adapter plugins can now be added/edited/removed from the admin console 「プラグイン」 tab or `GET/PUT /api/v1/admin/plugins` with validation, token masking/clear, atomic persistence to `var/adapter-plugins.json` and immediate live registry reload (no restart). Deleting a native post also propagates to plugin adapters that support `delete`. v0.8.32 — **PWA & mobile UI**: installable PWA (manifest, maskable icons, app-shell service worker with offline SPA fallback, add-to-app button) and a mobile-first navigation overhaul (5-item bottom bar + slide-in menu drawer with all destinations, compose FAB, larger touch targets, safe-area insets, horizontal settings/admin tabs). v0.8.31 — **settings sub-navigation**: the settings window now uses Discord/Stella-style nested sidebar items for large sections — 連携・Identity (Identity/Nostr/AT Protocol/Concrnt/Matrix), 認証・API, ミュート・ブロック, プロトコル・配信 and データ・移行 — with matching sub-tabs above the content and deep links from Concrnt/Matrix setup. v0.8.30 — **public API & SDK v0.2**: added `GET /api/v1/meta` discovery, a self-contained API reference at `/api/docs`, an OpenAPI 3.1 document at `/api/openapi.json`, and `@knotia/sdk` v0.2 with Bearer token auth, FormData media uploads, targets/delete results/crossposts, DMs, drafts, lists, feeds and protocol integration endpoints. v0.8.29 — **cross-service post deletion**: deleting a native post now propagates deletion to linked services — AT Protocol (`deleteRecord`), Nostr (NIP-09 kind 5 via bridge key or browser signer), Concrnt (client-signed delete document + local mirror cleanup) and Matrix (redaction via browser token). Crosspost IDs are registered per post; deletion results show per-service success/failure. v0.8.28 — **custom-domain ATProto handles**: clarified that custom-domain Bluesky/AT Protocol handles (e.g. `alice.example.com`, resolved via `_atproto` DNS TXT or `/.well-known/atproto-did`, with DID entry fallback) work with the per-user AT Protocol link + PDS session flow; updated Settings guidance, placeholder and spec. v0.8.27 — **AT Protocol per-user configuration**: removed the server-side shared AT Protocol bridge and its admin settings/env; each user now links their own AT Protocol Identity and creates their own PDS session in Settings (memory-only, per account; `GET /api/v1/atproto/session` reports status). AT Protocol destination is enabled only with both an active linked Identity and PDS session; text-only limits (300 graphemes / 3000 bytes) remain enforced. v0.8.26 — **account archive v2**: account export/import now includes uploaded media files (base64 in JSON, restored under deterministic IDs with post/DM attachment URL remapping) and local DM conversations/messages/attachments. v1 archives remain importable; import limit is 96 MiB; DM/media archives are plaintext and should be stored securely. v0.8.25 — **account migration polish**: local KNOTIA Moves now transfer uploaded media ownership and local DMs (direct/group conversations, messages, sender snapshots, read state; direct conversations merged when the successor already has one with the same peer). Remote ActivityPub Moves verify the target actor's `alsoKnownAs` (old actor URL shown in Settings) before making changes and return actionable errors. v0.8.24 — **Concrnt subkey persistence fix**: the Concrnt settings key form no longer swaps to the configured view before saving; pasted subkeys stay editable with an explicit save button, auto-save on blur, and an unsaved warning, so keys persist in browser localStorage across reloads. v0.8.23 — **AT Protocol PDS generalization**: AT Protocol posting is now clearly PDS-level (standard records written to the account's PDS via DID discovery; works with Bluesky, Blacksky, or self-hosted PDS) rather than Bluesky-specific. Added optional `atproto_bridge_pds` override and `pds` in `GET /api/v1/bridges`, plus updated UI wording and docs (Blacksky AppView-only `community.blacksky.feed.*` posts remain unsupported). v0.8.22 — **zero-setup Nostr/AT Protocol bridges & immediate Concrnt ingestion**: Nostr posting now works without user settings via an auto-generated instance bridge key (kind 1 notes with `via KNOTIA` attribution; 32 KiB limit), and AT Protocol can auto-post public text through an admin-configured shared Bluesky bridge account (respecting 300 graphemes / 3000 bytes with grapheme-safe truncation and text-only enforcement; personal linked sessions still take precedence). `GET /api/v1/bridges` reports bridge availability. Concrnt commits are now ingested immediately into the local timeline (deduplicated with background sync) so posted items appear right away. v0.8.21 — **multi-destination composer & Concrnt subkey fix**: the home composer now has a real multi-select 投稿先 control (すべて or any combination of KNOTIA / ActivityPub / Nostr / AT Protocol / Concrnt / Matrix) with per-target results; Concrnt-only posts no longer create native/ActivityPub posts, and the timeline protocol filter is separate above the timeline. `POST /api/v1/posts` accepts `targets` to gate KNP/ActivityPub/linked-identity delivery. Concrnt subkey tokens (`concrnt-subkey …`, legacy `concurrent-subkey`) now correctly use the account CCID from the token as document author and derive CKID from the subkey, with a signature self-test in Settings. v0.8.20 — **Matrix client**: browse public and joined Matrix rooms, join/leave rooms, send text, replies and media, and read authenticated media directly from the browser using a client-held homeserver + access token (localStorage only, never sent to KNOTIA), plus KNOTIA Matrix public-room/message read APIs for previews and third-party clients. E2EE decryption and full incremental sync are not supported yet. v0.8.19 — **Matrix protocol (read-only)**: connect Matrix homeservers as admin relays, read public room directories, profiles and room messages (`m.text`/`m.notice`/`m.emote`/media/replies/mentions) with `mxc://` media conversion, and ingest world-readable / guest-joinable public rooms into the timeline with an access token or guest registration (startup + every 90s, deduped, newest 500 cached). Matrix writes, room joining, E2EE and full sync are not supported yet. v0.8.18 — **account migration (Move)**: move an account to another KNOTIA (local/remote) or ActivityPub account with password confirmation; local follow edges are transferred and duplicate follows collapsed, KNP/ActivityPub `Move` is delivered to remote followers, old accounts are marked `moved_to` and blocked from posting (`403 account_moved`), and the successor actor receives `alsoKnownAs`/`movedTo` metadata. v0.8.17 — Concrnt credentials now match real Concrnt clients: paste a `concrnt-subkey …` session token (CIP-13/signature `concrnt-ecrecover-subkey`), a 12-word BIP39 recovery phrase (English/Japanese), or a legacy 64-hex master key; master credentials use `concrnt-ecrecover-direct`. v0.8.16 — Concrnt identity setup now lives in **Settings → 連携・Identity → Concrnt** (private key stays in browser localStorage); choose a posting community from the Concrnt page, then cross-post public posts from the home composer to that community. v0.8.15 made **Concrnt communities** first-class: discovery includes long-standing communities such as **Arrival Lounge**, posts carry community metadata, a new Concrnt view lists community info and timelines, and community posting works with browser-held secp256k1 signing (`POST /api/v1/concrnt/commit`). v0.8.14 added **Concrnt** (`https://square.concrnt.net/protocol/`) as a supported protocol: admin-managed Concrnt servers, server discovery/entity resolution, profiles and posts (`plaintext`/`markdown`/`gfm`/`mfm`/`media`/`reply`/`reroute`), and periodic public community timeline ingestion (default `https://ariake.concrnt.net`). Previously v0.8.13 added long-post collapse (**続きを読む / 折りたたむ** for long posts, especially Nostr) and **admin-editable instance settings**: almost all environment configuration can now be changed from the admin console (persisted to `var/settings.json`, with runtime vs restart-required markers and audit logging). Previously v0.8.12 was a media & federation operations update: **S3-compatible media storage** (`KNOTIA_S3_*`), **image dimension probing** (JPEG/PNG/GIF/WebP), an owner **media library** tab, **ActivityPub relay Accept tracking + persisted Follow state + 24h renewal**, and an optional **post edit-window** (`KNOTIA_EDIT_WINDOW`). v0.8.11 was a major inbound federation update: **Nostr** ingests recent public kind 1 notes from the configured relays even without a linked identity (startup + every 60 seconds, obvious spam filtered), and **AT Protocol** receives public posts via **Jetstream** (public endpoint or admin-configured `ws://` / `wss://` relays) with facets, replies, quotes, profile caching and a bounded 500-post remote cache. v0.8.10 made ActivityPub relays use Mastodon / Misskey-style relay **inbox URLs** (e.g. `https://relay.fedibird.com/inbox`) as the stored and delivery target; Pleroma / Akkoma-style actor URLs are accepted and automatically converted to the inbox URL advertised by the relay actor. v0.8.9 fixed ActivityPub relay federation: KNOTIA automatically sends the relay `Follow` subscription from the admin actor (with `Undo` on removal), and inbound relayed activities signed by a configured relay actor (including LitePub `Announce` wrappers) are accepted and ingested. Previously v0.8.8 added **thread view** (click a post's timestamp to see ancestor chain, focused post and indented reply tree), **user profile pages** (click an avatar or author name to see their profile, posts, follow/unfollow and メッセージ), and **follow management** (following/followers lists from your profile stats, unfollow, actor post lookup API). Also shipped recently: v0.8.7 **feedback corner + admin inbox**, **instance announcements**, **individual notification read**; v0.8.6 **private user lists**, **saved searches**, **per-feed filters**; v0.8.5 **drafts and scheduled posts** (automatic background publishing, `scheduled_post` notifications, failed-draft errors) and **WebSub/PubSubHubbub** (verified subscriptions, HMAC-SHA256 signed push ingestion); v0.8.4 **local direct messages** (1:1 and group DMs up to 20 participants, unread badges, read markers, attachments, DM notifications; local-only with no E2EE yet); v0.8.3 **bookmarks**, **mutes and blocks** (account/keyword mutes, bidirectional blocks enforced across listings and interactions), **podcast/media enclosures** for feeds; v0.8.2 **post edit history** (`GET /api/v1/posts/{id}/revisions`), **custom federation tab editing/reordering**, **OPML import/export**, and **account export/import archives**. Releases advance **0.8.1, 0.8.2, 0.8.3, 0.8.4, …** and are documented on the in-app **更新履歴** page (`/updates`) with a dedicated page per version (`/updates/<version>`) served from `GET /api/v1/updates`. Recent features include **custom federation timeline tabs** (named tabs selecting KNOTIA / ActivityPub / Nostr / AT Protocol / RSS / Atom), **admin-managed relays** (ActivityPub relay inbox URLs, Nostr WebSocket relays, AT Protocol AppView / Jetstream URLs), **floating settings and admin windows**, and the new transparent **KNOTIA logo**. KNOTIA also supports **polls** (ActivityPub `Question` + KNP `Vote` activities), **quote posts** (visibility clamped, `quote` / `embed.record`), **media uploads up to 25 MiB** (JPEG/PNG/GIF/WebP, MP4/WebM, MP3), **RSS/Atom feeds**, profile editing and post editing, the admin console / moderation / search, **ActivityPub actors** (WebFinger, signed inbox/outbox, HTTP Signatures, Follow/Create/Update/Delete/Accept/Like/Announce/EmojiReact/Reply), **KNP v0.1** (persistent retries, dead-letter visibility), **accounts & sessions** (passwords, API tokens, passkeys/WebAuthn, first account = admin), JSON snapshot or optional PostgreSQL persistence, SSE live updates, **Nostr** (relay sync, client-signed events, NIP-07/NIP-46 signing) and **AT Protocol** (public reads + PDS writes via Bluesky OAuth or app password). Real-world Mastodon/Misskey, live relay and WebAuthn verification and a normalized PostgreSQL schema remain on the roadmap. See [docs/roadmap.md](docs/roadmap.md) and [specifications/core/updates.md](specifications/core/updates.md).

---

## Why KNOTIA

Most "multi-protocol" tools are clients: they show several networks in one window, but they are not a network themselves. KNOTIA is different:

- **A real social network of its own** — native accounts, native posts, native federation (KNP).
- **A bridge to other networks** — cross-follow, cross-reply, cross-like, cross-reaction, cross-repost.
- **A protocol-agnostic core** — every external protocol is an adapter with explicitly declared capabilities.
- **Privacy first** — when a target protocol cannot represent the requested visibility, the transfer is refused rather than silently widened.

## Core Principles

1. **Protocol Agnostic** — the core never depends on one protocol.
2. **Identity Sovereignty** — linked accounts stay independent identities; linking requires proof of ownership.
3. **Federation First** — no single central server is required.
4. **Interoperability** — interact across protocol boundaries where it is safe and possible.
5. **Privacy by Design** — visibility and secrets are never silently downgraded.
6. **Extensibility** — new protocols are added as adapters.

## Architecture at a Glance

```
Clients (Web / Desktop / Mobile / Third-party)
        │
        ▼
KNOTIA API (REST + WebSocket, planned)
        │
        ▼
KNOTIA Core (Identity, Social Graph, Posts, Interactions, Notifications, Media, Moderation)
        │
        ▼
Interoperability Layer
  Identity Resolver · Object Mapper · Activity Router · Capability Manager · Delivery Queue
        │
        ├── KNP (native federation)
        ├── ActivityPub adapter
        ├── Nostr adapter
        └── AT Protocol adapter
```

See [docs/architecture.md](docs/architecture.md) for details.

## Repository Layout

```
knotia/
├── README.md / README.ja.md
├── LICENSE                     AGPL-3.0
├── Dockerfile / docker-compose.yml / .env.example
├── docs/                       manifesto, architecture, roadmap, glossary, self-hosting
├── specifications/             core, federation (KNP), interoperability specs
├── server/                     Go core + HTTP API + KNP (modular monolith)
├── adapters/                   activitypub, nostr, atproto
├── web/                        SvelteKit web client
├── sdk/                        TypeScript client SDK
├── deploy/                     deployment examples (Cloudflare Tunnel)
├── .github/                    CI (Go tests, web build, SDK check, Docker build)
└── scripts/                    development helpers (public mirror sync)
```

## Quick Start (Self-Hosting with Docker)

Anyone can run their own KNOTIA instance. One container serves the web UI, REST API and KNP endpoints.

```bash
cp .env.example .env
# Edit .env: set KNOTIA_DOMAIN, KNOTIA_INSTANCE_URL and KNOTIA_CORS_ORIGIN
# to your public hostname (for example knotia.example.com)
docker compose up -d --build
# → http://localhost:8787 (put Cloudflare Tunnel or a reverse proxy in front for HTTPS)
```

See [docs/self-hosting.md](docs/self-hosting.md) for Cloudflare Tunnel / Caddy / Nginx setup, upgrading, backups and federation between two local instances.

## Quick Start (Development)

Requirements: Go 1.26+ and Node.js 20+.

```bash
# 1. Run the API server with demo content (simulated federation data)
go run ./server/cmd/knotia -demo
# → API on http://127.0.0.1:8787

# 2. Run the web client dev server (proxies /api, /knp, /.well-known to :8787)
cd web
npm install
npm run dev
# → http://127.0.0.1:5173
```

To serve the web UI directly from the Go binary (single service), build it first:

```bash
cd web && npm install && npm run build && cd ..
go run ./server/cmd/knotia -demo
# → web UI + API on http://127.0.0.1:8787
```

The first account registered becomes the instance admin. With `-demo`, sign in with **`suiren` / `knotia-demo`** (accounts are persisted to `var/state.json`; write API calls require a session cookie or `Authorization: Bearer <token>`).

Useful endpoints:

```bash
curl http://127.0.0.1:8787/healthz
curl http://127.0.0.1:8787/api/v1/capabilities
curl http://127.0.0.1:8787/api/v1/timeline

# KNP (KNOTIA Network Protocol)
curl http://127.0.0.1:8787/.well-known/knotia
curl http://127.0.0.1:8787/knp/v1/keys/main
```

### Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `KNOTIA_LISTEN_ADDR` | `127.0.0.1:8787` | HTTP listen address |
| `KNOTIA_DOMAIN` | `social.example` | Domain used for local handles (`@user@domain`) |
| `KNOTIA_INSTANCE_URL` | `http://<listen-addr>` | Public base URL advertised in KNP discovery (set to `https://<domain>` in production) |
| `KNOTIA_WEB_DIR` | `web/build` if present | Directory of the built web client served by the Go server |
| `KNOTIA_KNP_KEY_FILE` | `var/knp-key.json` | Ed25519 instance key file (created on first start; never commit it) |
| `KNOTIA_STATE_FILE` | `var/state.json` | Persistent state snapshot (accounts, posts, sessions); empty disables persistence |
| `KNOTIA_CONFIG_FILE` | `var/settings.json` | Settings file edited by the admin console; values override environment defaults (restart-only keys apply on next start) |
| `KNOTIA_MEDIA_STORAGE` | `local` (or `s3` if `KNOTIA_S3_ENDPOINT` is set) | Media backend: `local` or `s3` |
| `KNOTIA_MEDIA_DIR` | `var/media` | Directory for uploaded media (avatars and post attachments) when local storage is used, served under `/media/{id}` |
| `KNOTIA_S3_ENDPOINT` | unset | S3-compatible endpoint; when set, media is stored in object storage instead of `KNOTIA_MEDIA_DIR` (path-style, SigV4) |
| `KNOTIA_S3_BUCKET` | unset | S3 bucket for media objects (required with `KNOTIA_S3_ENDPOINT`) |
| `KNOTIA_S3_ACCESS_KEY` / `KNOTIA_S3_SECRET_KEY` | unset | S3 credentials (required with `KNOTIA_S3_ENDPOINT`) |
| `KNOTIA_S3_REGION` | `us-east-1` | S3 signing region (for example `auto` on Cloudflare R2) |
| `KNOTIA_S3_PREFIX` | `knotia/` | Key prefix inside the S3 bucket |
| `KNOTIA_EDIT_WINDOW` | unset (unlimited) | Go duration such as `24h`; older native posts cannot be edited and return `403 edit_window_expired` |
| `KNOTIA_FEEDS_ALLOW_PRIVATE` | unset | Set to `1` to allow RSS/Atom subscriptions from loopback/private addresses (blocked by default to prevent SSRF) |
| `KNOTIA_ADAPTER_PLUGINS` | unset | Path to a JSON file declaring external HTTP adapter plugins for custom protocols (see specs/interoperability/adapter-plugins.md) |
| `KNOTIA_NOSTR_RELAYS` | public default relays | Comma-separated Nostr relay URLs for reads, global note ingestion and client-signed event broadcasting |
| `KNOTIA_ATPROTO_JETSTREAM` | `wss://jetstream2.us-east.bsky.network/subscribe` | Jetstream endpoint used for AT Protocol inbound post ingestion when no `ws://` / `wss://` AT Protocol relay is configured |
| `KNOTIA_CONCRNT_SERVERS` | `https://ariake.concrnt.net` | Comma-separated Concrnt server base URLs used for public reads and community timeline ingestion when no Concrnt server relay is registered |
| `KNOTIA_RPID` | `KNOTIA_DOMAIN` | WebAuthn Relying Party ID for passkeys |
| `KNOTIA_RP_ORIGINS` | `KNOTIA_INSTANCE_URL` | Comma-separated allowed WebAuthn origins |
| `KNOTIA_DATABASE_URL` | unset | Optional PostgreSQL URL; when set, state is persisted in the `knotia_state` table instead of the JSON file |
| `KNOTIA_CORS_ORIGIN` | `http://127.0.0.1:5173` | Allowed browser origin (`*` to allow all) |
| `KNOTIA_DEMO` | unset | Set to `1` to seed simulated demo data |

### KNOTIA Network Protocol (KNP)

KNP is KNOTIA's native federation protocol (see [specifications/federation/knp-0001.md](specifications/federation/knp-0001.md)):

- `GET /.well-known/knotia` — discovery document (version, domain, key, inbox, capabilities)
- `GET /knp/v1/keys/main` — instance public key
- `POST /knp/v1/inbox` — signed inbox (HTTP Signature + embedded activity signature)
- `GET /knp/v1/users/{idOrHandle}`, `/knp/v1/objects/{id}`, `/knp/v1/followers/{id}`

To federate two local instances, run them on different ports and set `KNOTIA_DOMAIN`, `KNOTIA_LISTEN_ADDR` and `KNOTIA_INSTANCE_URL` for each. Follow a user on another instance with an explicit KNOTIA identifier:

```bash
curl -X POST http://127.0.0.1:8788/api/v1/follows \
  -H 'Content-Type: application/json' \
  -d '{"account_id":"<your account id>","target":"knotia:@alice@127.0.0.1:8787"}'
```

> **Choose your domain carefully.** Handles (`@user@domain`), KNP key IDs and ActivityPub actor IDs are all tied to the instance domain. ActivityPub does not allow an actor's domain to change, so decide your permanent domain before you federate — treat a test domain as disposable.

## Documentation

- [docs/self-hosting.md](docs/self-hosting.md) — run your own instance (Docker, Cloudflare Tunnel, reverse proxy, federation test)
- [docs/manifesto.md](docs/manifesto.md) — what we believe and why
- [docs/architecture.md](docs/architecture.md) — system architecture and design decisions
- [docs/roadmap.md](docs/roadmap.md) — milestones
- [docs/glossary.md](docs/glossary.md) — terms
- [specifications/README.md](specifications/README.md) — specification index and versioning rules

## License

AGPL-3.0. See [LICENSE](LICENSE).
