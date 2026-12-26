# KNOTIA Core — Web Client PWA & Mobile Layout

- Spec: `core/web-pwa`
- Version: 0.1

The KNOTIA web client is installable as a Progressive Web App and adapts its
navigation for small touch screens.

## 1. PWA assets

- `/manifest.webmanifest`: `name`/`short_name` KNOTIA, `display: standalone`
  (with `window-controls-overlay`/`minimal-ui` fallbacks), `start_url` and
  `scope` `/`, dark/light theme colors, categories `social`/`news`.
- Icons: `/icon-192.png`, `/icon-512.png`, and `/icon-maskable-512.png`
  (dark full-bleed background with the KNOTIA logo inside the safe zone), plus
  existing favicon and Apple touch icon.
- `app.html` includes the manifest link, `theme-color` (light/dark media
  queries), Apple web-app metas and
  `viewport="width=device-width, initial-scale=1, viewport-fit=cover"`.

## 2. Service worker

`/sw.js` is registered by the root layout (`+layout.svelte`):

- Precaches the app shell (`/`, manifest, logo, icons) on install and removes
  old `knotia-shell-*` caches on activate (`skipWaiting` + `clients.claim`).
- Navigation requests: network-first; successful responses update the cached
  shell; offline falls back to cached `/` (or `/index.html`, then 503).
- Same-origin static assets: cache-first with background network fill.
- Never intercepts `GET` requests under `/api/`, `/knp/`, `/.well-known/`,
  `/media/`, `/healthz`, or `/sw.js` itself; non-GET requests always go to the
  network.
- The Go static handler serves `.webmanifest` as
  `application/manifest+json`, serves `/sw.js` with
  `Cache-Control: no-cache, no-store, must-revalidate` and
  `Service-Worker-Allowed: /`.

The client listens for `beforeinstallprompt` (stored and shown as
「アプリを追加」 at the bottom of the Settings sidebar since v0.8.54, and in
the mobile drawer) and `appinstalled` (shows a confirmation notice).

## 3. Mobile layout

For viewports `<= 760px`:

- Bottom navigation shows up to four configurable primary items plus
  メニュー. By default these are ホーム, 通知, メッセージ, 検索. Other
  destinations (ブックマーク, リスト, 下書き・予約, クロスポスト, マイ連携,
  フィード, Concrnt, Matrix, 更新履歴, プロフィール, 設定, 管理) and
  account/logout/install/compose actions live in a slide-in menu drawer opened
  from メニュー. Feedback and theme switching live in Settings (v0.8.44).
- A floating compose button appears on all views and opens the global compose
  modal (v0.8.34). The Home timeline no longer embeds the composer inline; the
  sidebar compose button, drawer 「投稿する」, FAB and quote actions all open the
  same modal.
- Safe-area insets are applied to the bottom bar, top header, drawer, settings
  windows and content padding (`env(safe-area-inset-*)`).
- Post cards use tighter padding, larger action touch targets (≈40px), readable
  15px content text and a responsive media grid; header scope tabs scroll
  horizontally.
- Settings and admin windows switch from a narrow icon rail to a horizontal
  scrollable tab bar at the top; settings sub-navigation chips remain available
  and stick above the content (nested sidebar sublists are hidden on mobile).

## 4. Feed and post UI (v0.8.34)

- Like buttons show the KNOTIA like count by default; hovering/focusing (or
  tapping the count) reveals per-platform like counts from `by_protocol`.
- At rest, selected actions (liked star, bookmarked, reposted, open reply/quote/
  reaction picker, editing) show only the accent-colored icon (the star and
  bookmark are filled) with `aria-pressed`; the count stays plain text. The
  accent-soft circular background appears only on hover, focus or press
  (v0.8.37). Pressing like or repost again removes it. Emoji reaction pills and the
  picker toggle the viewer's reaction and render custom emoji images when
  `emoji_urls` is present.
- The post action bar uses fixed-width equal-spaced cells; like/repost counts
  are overlaid at the cell edge so counts appearing or changing never shift
  the surrounding icons. Routine interaction successes do not show the top
  notification banner (only errors/failures do).
- The protocol filter chips were removed from the Home timeline header and
  moved to Settings → プロトコル・配信 → タイムライン表示 (persisted in
  `localStorage`).
- The sidebar trends card requests and displays at most 5 tags.
- The composer's per-target result list shows only failures; successful
  targets collapse to a short 「投稿しました」 notice.

## 5. Media, composer, appearance & timeline (v0.8.40)

- **Media lightbox:** clicking an image attachment (or the expand button on
  video) opens a fullscreen viewer with previous/next navigation (buttons and
  ←/→ keys), Esc/backdrop close, position counter, description, download link,
  and image/video/audio rendering.
- **Profile media tab:** own and remote profile pages have 「投稿 / メディア」
  tabs; the media tab renders a thumbnail grid from the loaded posts and opens
  the same lightbox across all profile media. The own profile loads up to 100
  posts.
- **Composer:** supports dragging files onto the compose modal and pasting
  media from the clipboard (same allowed types as the file picker, max 4),
  shows a drop overlay, provides a 5-category emoji picker (~80 emoji) that
  inserts at the cursor, and shows grapheme/byte counts with selected-target
  limits (AT Protocol 300 graphemes/3000 bytes, Nostr 32768 bytes, Concrnt
  grapheme count) plus warnings when exceeded.
- **Appearance (Settings → プロフィール → 外観):** dark/light buttons, six
  accent color presets applied via CSS variables (`--accent`, `--accent-2`,
  `--accent-soft`, `--cover`), and font size small/normal/large applied via
  `--font-scale` to body/post/composer/settings text. Persisted in
  `localStorage` (`knotia-accent`, `knotia-font-size`).
- **Timeline new-posts UX:** SSE refresh while scrolled (`scrollY > 140`) keeps
  the current feed and stores a pending timeline; a sticky 「新着 N 件」 pill
  applies it and scrolls to top. Near the top the timeline refreshes directly.
  `GET /api/v1/timeline` accepts `offset` and returns `total` / `has_more`; the
  Home feed shows 「もっと読み込む」 to append the next page with deduplication.

## 6. Notifications, tags, profiles, connections, share & onboarding (v0.8.41)

- **Notifications:** consecutive like/reaction/repost notifications with the same
  `post_id` are grouped client-side (`Aさん、Bさん 他N人` + count badge).
  Type tabs filter all/unread/likes/replies/mentions/follows/DMs; protocol
  chips filter by actor protocol. Unread groups/rows are highlighted and can be
  marked read individually (group marks all its unread items via
  `POST /api/v1/notifications/{id}/read`).
- **Hashtag pages:** tag buttons and trends open a dedicated tag view backed by
  `GET /api/v1/tags/{tag}?sort=latest|popular` with post count, sort toggle,
  protocol-count badges, related tags and posts; the header back button returns
  to the previous view.
- **Profile:** header image (`header_url`) is rendered behind the profile hero;
  posts can be pinned by the owner (`pinned_post_id`, shown first on the own
  profile with a pin badge); Share uses Web Share API or copies the link, and QR
  generates a local QR code (qrcode package) for `/?u=<account>`; opening that
  URL resolves the account profile. Follow/follower modal has search filtering,
  counts and protocol badges.
- **Connections dashboard (マイ連携):** a dedicated view summarizes KNOTIA,
  Nostr, AT Protocol, Concrnt and Matrix connection state (linked identities,
  browser signer, PDS session, Concrnt key/community, Matrix session/room),
  recent deliveries (10) and recent crossposts (10) with links to settings.
- **Appearance & density:** theme mode supports `auto` (follows
  `prefers-color-scheme`); compact density reduces post padding/line-height via
  `html[data-density=compact]`.
- **Web Share Target:** manifest declares `share_target` (`action: /share`,
  GET params title/text/url). On entry KNOTIA opens the composer prefilled and
  resets the URL; `/?u=` deep links open the profile.
- **Composer:** auto-saves text/visibility/attachments to
  `localStorage['knotia-composer-autodraft']` with debounce, restores on open
  when empty, and clears after posting; Markdown-style preview escapes HTML and
  renders bold/italic/code/links/hashtags.
- **Onboarding:** first login per account (localStorage
  `knotia-onboarded-v1:<accountId>`) shows a 3-step modal: protocol/destination
  selection, suggested local accounts to follow, and optional external-service
  setup links.

## 7. Lightbox zoom, emoji tools, MFM preview, Concrnt selector, timeline gestures & ALT (v0.8.43)

- **Lightbox:** zoom 100–400% via top controls, mouse wheel, double-click, two-finger
  pinch, or `+`/`-`/`0` keys; swipe left/right at 1x navigates, swipe down closes.
- **Emoji picker:** recent emoji history (max 24, `knotia-emoji-history`), custom
  emoji definitions (`knotia-custom-emojis`, shortcode + image URL managed in
  Settings → プロフィール → 外観), a 「最近」/「カスタム」 tab, and `:shortcode:`
  insertion. The composer preview renders custom emoji images and an MFM subset
  (`$[x2..x4]`, `$[spin|flip|shake|jump|tada|jelly|twitch|blur]`,
  `$[fg.color=hex]`, `$[bg.color=hex]`, `$[font.serif|monospace|cursive]`) plus
  Markdown-style emphasis/code/links/tags, always HTML-escaped.
- **Concrnt selector:** the home composer shows a community dropdown when a
  Concrnt key exists; the Concrnt page shows the current target banner with a
  clear button, search result counts/clear, and redesigned cards highlighting the
  selected target with direct 「投稿先にする」/「開く」 actions.
- **Timeline:** an IntersectionObserver sentinel auto-loads the next page near
  the bottom (load-more button remains); touch pull-to-refresh at scroll top
  triggers `refreshData` after a 55px threshold; the top visible post ID and
  viewport offset are saved per scope/filter/custom tab in
  `knotia-timeline-pos:*` and restored when returning Home.
- **ALT editor:** composer attachments show a labeled ALT field with a 0/300
  counter and a 2-row textarea.

## 8. Customizable navigation (v0.8.44)

- Settings → 表示設定 → テーマ・外観 / ナビゲーション and
  サポート → フィードバック organize theme, navigation and feedback in one
  window. Feedback and theme toggles were removed from the sidebar and mobile
  drawer.
- The navigation settings card has サイドバー and モバイルナビゲーション tabs.
  Each shows the ordered visible items with drag-and-drop handles, up/down
  buttons (keyboard/touch accessible), a remove button, and 「項目を追加」
  listing hidden items.
- Sidebar order supports all navigation destinations (ホーム, 通知, メッセージ,
  ブックマーク, リスト, 下書き・予約, クロスポスト, マイ連携, 検索, フィード,
  Concrnt, Matrix, 更新履歴, プロフィール). Settings and Admin remain fixed so
  the user cannot lock themselves out. 更新履歴 is not in the default sidebar
  since v0.8.54; it remains available via 「項目を追加」. Existing saved
  sidebar configs are migrated once to remove 更新履歴 using the browser flag
  `knotia-nav-updates-default-v2`, after which users can re-add it.
- Mobile navigation supports up to four items in the bottom bar. The drawer
  renders the sidebar list; 「モバイルナビゲーションにある項目をドロワーから省く」
  hides bottom-bar items from the drawer.
- Preferences are stored per browser in localStorage under
  `knotia-nav-config-v1` (`{ sidebar, mobile, mobileHideDuplicates,
  sidebarDisplay, chatServices }`), sanitized against the registry on load,
  and resettable via 「初期設定に戻す」 (defaults exclude 更新履歴 since v0.8.54).

## 9. Chat workspace & external chat integrations (v0.8.46)

- Messages view uses a three-pane workspace: service rail, searchable list
  panel, and chat/main panel. The shell widens (`shell-chat`) and hides the
  right column while Messages is active; the standard center header is hidden.
- Service rail switches between local KNOTIA DMs, Linoa, Fluxer and Zulip
  providers (Fluxer and Zulip became live workspaces in v0.8.48; see §11).
  Local DMs keep unread badges and the new-message modal; the empty main pane
  shows 「新しいチャット（プレビュー）」.
- Linoa pane: connect prompt when disconnected; community list with search
  and channel expansion when connected; channel chat with polling refresh,
  send/delete; community management dashboard for profile edit/delete, leave,
  channel CRUD, invite issue/copy/revoke and member list; discover modal for
  public communities and join/leave with optional invite code.
- Settings → 連携・Identity → チャット連携 hosts the Linoa OAuth connect form,
  redirect-URI copy helper, connected account card, reconnect/disconnect, plus
  the Fluxer and Zulip credential cards added in v0.8.48.
- OAuth popups receive `postMessage({type:'knotia-integration', provider,
  status, message})`; full-window fallback handles `/?integration=linoa&
  status=…` on entry, opens Settings → チャット連携 and shows the result.
- Mobile: the rail stays visible; list and main panels share the second grid
  column and swap based on whether a conversation/community is open.

## 10. Sidebar display modes & official service logos (v0.8.47)

- Settings → 表示設定 → ナビゲーション → サイドバー includes a
  「サイドバーの表示形式」 radiogroup with 文字付 / アイコンのみ / 文字のみ.
  It is persisted in `knotia-nav-config-v1` (`sidebarDisplay: both|icon|text`),
  defaults to `both`, and is restored by 「初期設定に戻す」.
- アイコンのみ narrows the desktop sidebar (76px column, 68px at ≤1100px),
  centers icon-only nav buttons, hides labels/brand/account text, turns 投稿
  into a circular icon button, and keeps badges + tooltips. 文字のみ hides
  nav icons and compose icon while keeping labels. Mobile bottom navigation
  and the drawer keep their normal rendering.
- Concrnt uses the official Square SVG logo from
  `https://square.concrnt.net/misc/assets/` bundled at
  `/concrnt-logo.svg`. Matrix uses the official favicon mark from
  `https://matrix.org/assets/favicon.svg` bundled at `/matrix-logo.svg` with
  `currentColor` so it follows theme/accent colors. Both are rendered in the
  desktop sidebar, mobile bottom bar, drawer and navigation settings lists.

## 11. Fluxer & Zulip chat workspaces (v0.8.48)

- Service rail entries for Fluxer and Zulip are live (no 準備中 label);
  reconnect dots reflect each provider's `needs_reconnect` state.
- Fluxer mirrors the searchable community workflow (servers as communities,
  text channels, management dashboard, discover, invites/members) using bot or
  user session tokens; self-service actions (server create/discover/leave) are
  hidden for bot connections.
- Zulip pane: searchable stream list; topic filter chips; topic-aware composer
  (topic input defaults to `general`); message list with author names and
  topic tags plus own-message delete; stream create/edit/archive modal. The
  connected organization is exposed as the single `org` community.
- Settings → 連携・Identity → チャット連携 adds Fluxer (server URL, token kind,
  token) and Zulip (server URL, email, API key) cards; secret values are
  write-only and cleared after connecting.
- Mobile: `.dm-workspace.zulip-active` swaps the stream list and chat panes;
  the Zulip topic input wraps above the message box on narrow screens.

## 12. Chat service rail toggles (v0.8.49)

- Settings → 表示設定 → ナビゲーション gains a チャットサービス tab with
  switches for KNOTIA DM, Linoa, Fluxer and Zulip. Disabled services are removed
  from the Messages workspace service rail and cannot be selected.
- The selection is saved in `knotia-nav-config-v1` as `chatServices`
  (`local | linoa | fluxer | zulip`), defaults to all four, and keeps at least
  one service enabled. Disabling the active service falls back to the first
  remaining service; 「初期設定に戻す」 restores all services.
- Opening Linoa/Fluxer/Zulip from Settings → チャット連携 (or completing the
  Linoa OAuth flow) re-enables the target service if it was hidden.

## 13. External chat unread badges, notifications & retry (v0.8.53)

- The browser tracks recently opened channels per provider (up to 3 each in
  `knotia-chat-unread-v1`) and polls their latest messages every 20 seconds
  while the page is open. Other users' messages newer than the stored last-read
  timestamp count as unread.
- Unread badges appear on the Linoa/Fluxer/Zulip service rail buttons, on
  channel/stream rows, and on the Messages navigation badge (summed with local
  DM unread). Opening a focused channel marks it read; returning focus clears
  unread for the visible channel.
- New unread messages produce an in-app notice; enabling
  「外部チャットの新着をデスクトップ通知で知らせる」 in Settings → 表示設定 →
  ナビゲーション → チャットサービス requests Notification permission and shows
  a browser notification while the page is hidden. Clicking it focuses the
  window.
- Failed sends keep the unsent content (and Zulip topic) and show a 「再送」
  button in the error banner; switching channels clears the pending retry.
  409 reconnect errors refresh connection state and point to chat settings.

## 14. Mobile settings list → detail navigation (v0.8.55)

- At mobile widths (max-width: 760px) the settings window is a two-step
  master–detail flow instead of horizontal top tabs. Opening Settings from the
  navigation shows a grouped list of sections (アカウント / 表示 / セキュリティ /
  安全 / 連合 / データ / サポート) with a profile header at the top (avatar,
  display name, handle, edit icon) that opens the profile section.
- Section rows show an icon, label and right chevron and transition to that
  section's detail view. The detail header shows a back button and the section
  title (e.g. 「表示設定」); the back button or Escape returns to the list, and
  the close button always closes Settings. Existing section sub-items remain
  available as horizontal scrollable sub-tabs in the detail view.
- `openSettings()` without a section opens the list. Deep links that pass a
  section (`openSettings('links', 'chats')`, profile edit, etc.) open that
  detail view directly on mobile. Closing Settings resets the pane state.
- The PWA install action stays pinned below the section list while
  `beforeinstallprompt` is available. Desktop layouts keep the sidebar +
  content split.

## 15. Mobile admin console list → detail navigation (v0.8.56)

- The admin console uses the same master–detail flow at mobile widths
  (max-width: 760px). Opening it from the navigation shows a grouped list
  (インスタンス / モデレーション) with an admin header card (shield icon,
  管理コンソール, instance domain) that opens 概要.
- Rows (概要, ユーザー, 登録・招待, 連合ポリシー, リレー, プラグイン,
  インスタンス設定, お知らせ, 配信ログ, 通報, フィードバック, 監査ログ) show an
  icon, label (including pending/open counts), and right chevron; selecting one
  transitions to that tab. `selectAdminTab()` updates `adminTab` and enters the
  detail pane.
- The detail header shows a back button and the selected tab title; Back or
  Escape returns to the list, the close button always closes the console, and
  the 更新 refresh button remains available in both panes. Closing resets the
  pane state. Desktop keeps the sidebar + content split.

## 16. Admin dashboard alerts, quick actions & auto-refresh (v0.8.57)

- The admin 概要 tab is an operations dashboard. Its 「対応が必要な項目」 card
  lists actionable alerts derived from `/api/v1/admin/overview`: dead letters
  (danger), failed deliveries, pending retries, pending registrations, open
  reports and open feedback (warn/info), each with a count, description and a
  button that opens the matching admin tab with the relevant filter applied
  (dead-letter only / failed deliveries / open reports). When nothing needs
  attention, a green 「対応が必要な項目はありません」 card is shown instead.
- Stat cards are clickable: accounts → users, deliveries → deliveries,
  failed → failed deliveries filter, dead letters → dead-letter filter,
  feedback → feedback, pending registrations → registration, open reports →
  reports filtered to open. The posts card stays display-only.
- While the admin console is open on the 概要 tab, the overview refreshes every
  30 seconds; the interval skips hidden pages and stops when the console closes
  or the component is destroyed. Only the overview data is refreshed, so forms
  in other tabs are never overwritten. The dashboard shows 「最終更新:
  HH:MM:SS ・ 30秒ごとに自動更新」 and a 「最新情報に更新」 button.
- `GET /api/v1/admin/overview` includes `reports_open` (count of open reports).

## 17. Admin user management (v0.8.58)

- The ユーザー tab lists accounts with search (display name, handle, username),
  role filter (all/admin/moderator/operator/user), status filter (all/active/suspended) and sort
  options (newest/oldest registration, name, last login). Each row shows post,
  follower, session and media counters, registration date, last login and
  moderation tags (role, suspended/timed/anonymized, has admin note). Selecting
  a row opens the user detail panel with a 「ユーザー一覧に戻る」 action.
- Detail shows the profile, statistics (posts, followers, following, sessions,
  API tokens, passkeys, media count/bytes), linked identities, active login
  sessions (metadata only, never token hashes), API tokens (name, prefix,
  created/last used), passkeys (name, created/last used), recent admin audit
  entries, and an editable admin note (max 2000 chars, never exposed publicly).
- Suspension accepts an optional reason (max 500 chars) and optional expiry.
  Suspending revokes all sessions and API tokens immediately; login returns
  `403 account_disabled`. Timed suspensions lift automatically once expired
  (login, API authentication and admin views call the store's expiry check).
  Admins cannot suspend themselves or the last enabled admin, and can lift a
  suspension from the detail panel.
- Admins can revoke all sessions, revoke all or individual API tokens, delete
  individual passkeys, and change roles. Every action is written to the audit
  log.
- Password reset: an admin issues a one-time `kpr_…` code valid for 30 minutes
  (shown once). The login screen's 「パスワードを再設定（管理者発行コード）」
  flow submits username, code and new password to
  `POST /api/v1/auth/password-reset`; success changes the password and revokes
  sessions, API tokens and remaining reset codes. Issuing a new code invalidates
  older codes.
- Anonymization requires typing the account username and a confirmation. It
  renames the display name to 「削除済みユーザー」, clears bio/avatar/header/
  pinned post, disables the account, revokes sessions, tokens, passkeys and
  reset codes, and keeps posts/account rows for referential integrity.
- Persistence: admin notes, suspension metadata (`disabled_reason`,
  `disabled_until`, `disabled_at`, `disabled_by`) and `last_login_at` live in
  snapshot `admin_user_meta`; hashed reset codes live in `password_resets`.
  Admin list/detail views add `admin_note`, `disabled_reason`,
  `disabled_until`, `disabled_at`, `last_login_at`, `last_post_at`,
  `session_count`, `token_count`, `passkey_count`, `media_count`,
  `media_bytes`; detail also includes `sessions`, `tokens`, `passkeys` and
  `recent_audit`.

## 18. Delivery & federation operations (v0.8.59)

- Dead-lettered KNP retry jobs keep their Activity payload with
  `dead_letter: true` in the persisted retry jobs; startup and the retry worker
  skip dead-letter jobs. `POST /api/v1/admin/deliveries/{id}/retry` sends one
  immediately via `knp.Service.RetryDelivery` (fresh retry cycle; success marks
  delivered and removes the payload; failure reschedules or dead-letters again).
  `POST /api/v1/admin/deliveries/retry` accepts `{ids}` or
  `{dead_letter: true}` (max 100) and returns attempted/delivered/failed/
  skipped/truncated counts plus per-id results. Deliveries without a stored
  payload (non-KNP or pre-0.8.59 dead letters) are reported as
  `retry_unavailable`.
- `GET /api/v1/admin/deliveries` includes `summary` (total/delivered/failed/
  refused/partial/dead_letters/pending_retries) and `domains` (per-domain
  counters and last_delivery_at) and accepts `domain` (plus status, protocol,
  account_id, dead_letter). `GET /api/v1/admin/deliveries/{id}` returns the
  delivery, extracted `domain`, and `retryable`.
- Delivery UI: summary cards, bulk dead-letter retry button, filterable log
  rows opening a detail panel (fields, reason, retry, 「このドメインをブロック」),
  and a 「ドメイン別の配信状況」 card with search and click-to-filter.
- Federation policy UI uses searchable block/allow lists: add a domain with an
  optional reason (max 300 chars), bulk text add (newlines/commas, common
  reason), remove with confirmation, explicit mode save, JSON export/import
  (import replaces after confirmation). Entries carry `reason`, `added_at` and
  `added_by` persisted in snapshot `blocked_entries` / `allowed_entries`;
  legacy `blocked` / `allowed` string arrays remain in the API.
  `POST /api/v1/admin/federation/block` adds a domain with reason atomically
  for quick actions (delivery detail uses it and records an audit entry).

## 19. Maintenance, backup & media cleanup UI (v0.8.60)

- Below the instance settings card in Admin → インスタンス設定 sit three
  operations cards: メンテナンスモード (custom message, start/release with
  confirmation and status badge), バックアップ・復元 (snapshot JSON download
  from `GET /api/v1/admin/backup` and upload + `RESTORE` confirmation to
  `POST /api/v1/admin/restore`), and メディア使用量・孤立メディア (totals,
  referenced/orphan counts and bytes from `GET /api/v1/admin/media/stats`, plus
  `POST /api/v1/admin/media/cleanup` with `confirm: true` and
  `older_than_hours` 0/24/168).
- Restores validate the snapshot on a temporary store before swapping live
  memory state and persisting via `SetStatePersister`; sessions or admin
  accounts not present in the backup are gone afterwards (the UI warns the user
  to sign in again). Backup files contain password hashes and OAuth tokens and
  must be stored securely.

## 20. Audit log, scheduled announcements, plugin test & step-up re-auth UI (v0.8.61)

- Admin → 監査ログ: search box (terms across action/actor/target/detail),
  action select (populated from server `actions`), actor filter, from/to
  `datetime-local` bounds, filter/clear buttons and CSV export download.
- Admin → お知らせ: form includes a 予約公開 `datetime-local` input; rows show
  a state badge (下書き / 予約公開 / 公開中 / 期限切れ) and scheduled time.
- Admin → プラグイン: each registered plugin exposes a 疎通テスト button that
  calls `POST /api/v1/admin/plugins/{protocol}/test` and displays latency,
  display name, capabilities or the error, refreshing sandbox status.
- Destructive admin actions (restore backup, anonymize user, rotate KNP key,
  maintenance toggle, bulk settings reset, orphan media cleanup) first require
  `POST /api/v1/admin/reauth`; the password dialog stays open until verification
  succeeds and the token is reused for up to 15 minutes. When
  `admin_reauth_required` is false the dialog is skipped.

## 21. Admin roles and scoped admin console (v0.8.62)

- The 管理 navigation entry and admin window are available to `admin`,
  `moderator` and `operator` accounts (see `core/admin-roles.md`).
- Sidebar tabs, overview stat cards and dashboard alerts are rendered only
  when the signed-in role holds the matching scope; `selectAdminTab` refuses
  disallowed tabs and `loadAdmin` only fetches permitted sections.
- The overview header shows the current role and a Japanese summary of its
  scopes.
- User list role filter/options and badges show 管理者 / モデレーター /
  オペレーター / ユーザー. User detail shows a role `<select>` only with
  `users.role`, and gates password reset (`users.reset`), note/suspend
  (`users.write`), credential revocation (`users.revoke`) and anonymization
  (`users.anonymize`). Full-admin targets are read-only for scoped admins.
- Settings tab hides the backup/restore card and federation tab hides the KNP
  key rotation card without `settings.danger`.

## 22. Plugin health diagnostics and bulk connectivity test (v0.8.63)

- Admin → プラグイン shows a summary row of tiles (登録 / 正常 / 劣化 / 一時停止 /
  リクエスト / 成功 / 失敗) and a 「すべて疎通テスト」 button; the last bulk test
  time and success/failure counts are shown below.
- Each plugin sandbox panel shows requests, successes, failures, success rate,
  consecutive failures, rate limit, last success with latency, last failure
  time and the up to five most recent errors (time, op, message).
- Single and bulk connectivity results are displayed in the same format
  (latency, display name, capabilities or error).

## 23. Admin media library and selected orphan cleanup (v0.8.64)

- Admin → インスタンス設定 → メディア使用量 shows kind breakdown chips
  (画像/動画/音声/その他: count and bytes) from `stats.types`.
- Below the age-based cleanup row, the media library lists media with
  thumbnail (image preview or kind label), filename/ID, 使用中/孤立 and kind
  badges, dimensions, size, content type, owner handle, timestamp and an
  「開く」 link.
- Toolbar: search box, 参照状態 (すべて/孤立のみ/使用中のみ), 種類, 並び順
  (新しい順/古い順/容量が大きい順/容量が小さい順), 検索 and 条件をクリア.
  Previous/next buttons page through results.
- Orphan rows have a checkbox; selecting them shows a selection bar with
  選択解除 and 「選択した N 件を削除」, which asks for confirmation and admin
  re-authentication before calling `POST /api/v1/admin/media/cleanup` with `ids`.

## 24. Web Push notification settings and service worker (v0.8.65)

- Settings → 通知・Web Push shows browser notification permission, whether the
  current device is registered, enable/disable buttons, テスト通知を送信, the
  event-type checklist (follow/reply/mention/like/reaction/repost/direct
  message/poll/scheduled/feedback), and the registered device list with
  per-device deletion.
- Enabling requests notification permission, subscribes through the service
  worker's `PushManager` with the VAPID public key, and POSTs the subscription
  keys to `/api/v1/push/subscriptions`. Disabling unsubscribes the browser and
  removes matching server records.
- `web/static/sw.js` handles `push` (showNotification with title/body/icon/
  badge/tag) and `notificationclick` (focus an existing window or open
  `/?view=notifications`). After login, `?view=notifications` switches to the
  notifications view.
- The notifications view header includes a 通知設定 button that opens the
  settings section.

## 25. Content warnings (CW) in composer, replies and timelines (v0.8.66)

- Composer toolbar includes a CW toggle; enabling it shows a 300-character
  warning input and a hint that CW applies to KNOTIA and ActivityPub. Local
  auto-draft saves `cw_enabled` and `cw` and restores them.
- The inline reply box offers a CW checkbox and input, and passes
  `content_warning` to the reply API.
- Post cards render a warning row (警告文 + 「内容を表示」/「内容を隠す」). While
  hidden, the content, attachments, quoted card and poll are not rendered;
  revealing shares state by post ID across timeline/thread/search views.
- Quote cards collapse quoted posts with their own CW independently using the
  key `quote:<post id>`.
- Editing a post accepts CW up to 300 characters; revision history displays
  the CW of previous versions.

## 26. Motion system and animation preference (v0.8.67)

- A CSS-only motion layer (`app.css`) defines `--motion-fast` 140ms,
  `--motion-base` 220ms, `--motion-slow` 340ms and eased entry keyframes
  (`knotia-fade-in`, `knotia-fade-up`, `knotia-fade-down`, `knotia-pop-in`,
  `knotia-window-in`, `knotia-drawer-left`, `knotia-pill-pop`).
- Entry animations with delays use `animation-fill-mode: backwards` so normal
  hover/active transforms still apply after the animation ends. Motion is
  limited to `transform`/`opacity` and short durations; there is no JavaScript
  animation loop.
- Animated elements include: `.center > section`, posts, notification/log
  rows, settings/admin cards with 30–90ms stagger, overview stat cards and
  alerts with stagger, modal/dialog and window backdrops/cards, lightbox
  viewer, mobile drawer/backdrop, banners, announcement banners, new-posts
  pill, composer panels, CW/poll editors, reply boxes, settings subtabs.
  Hover/press transitions cover buttons, chips, nav/tab items, reaction pills,
  tags, media controls, poll options, avatars and nav icons; inputs/selects/
  textareas transition border/background.
- Settings → 表示設定 → テーマ・外観 has an 「アニメーション効果」 checkbox.
  State is stored in localStorage `knotia-motion` (`1` or `0`); the root
  element carries `data-motion="on"` or `"off"`. When unset, the initial value
  follows `prefers-reduced-motion: reduce`. `:root[data-motion='off']` sets
  `animation: none !important` and `transition: none !important` for all
  elements and pseudo-elements, including existing MFM emoji animations.
  Under `prefers-reduced-motion: reduce`, the same suppression applies unless
  the user explicitly chose `data-motion="on"`.

## 27. Observability in the admin console (v0.8.69)

- Overview (運用状況) shows a システム状態 card fed by `GET /api/v1/admin/system`.
  It displays version, Go version, OS/arch and uptime badges, a metrics status
  badge (公開 / 認証あり / 無効) and a `/metrics` link, plus tiles for goroutines,
  SSE clients, memory alloc/sys, heap objects, GC cycles/pause, media
  count/bytes, orphan media, pending retries, dead letters and healthy plugins.
- The 30-second auto refresh and 最新情報に更新 refresh both the overview and the
  system snapshot.
- `GET /metrics` exposes Prometheus text metrics; see `core/observability.md`.

## 28. Outbound webhooks in the admin console (v0.8.70)

- Admin console → Webhook tab (settings.read to view, settings.write to change)
  lists webhooks with status, secret hint, URL, subscribed events, delivery
  counters and last delivery, plus summary tiles and a one-time secret banner.
- The create/edit forms take name, http/https URL, secret (blank = auto), event
  checkboxes (all events `*` or individual events) and enabled.
- Actions: test send (shows HTTP status/duration or error), enable/disable,
  edit, rotate secret, delete. The delivery log can be filtered by webhook and
  status; failed entries can be retried.

## 29. Custom emoji catalog (v0.8.71)

- Web clients call `GET /api/v1/emojis` on mount and keep enabled catalog entries
  in memory alongside browser-local emojis. The merged list (server first,
  deduped by shortcode) drives the composer カスタム picker and preview.
- Post bodies, quoted posts and quote previews render `:shortcode:` tokens as
  inline images (`inline-emoji`); text is escaped before replacement and only
  http(s)/`/media/` URLs are rendered.
- Admin console → カスタム絵文字 tab (settings.read/write) manages the catalog:
  summary tiles, create form with shortcode/category/URL/file upload, search,
  entry cards with preview/badges/URL and enable, edit, delete actions.

## 30. Custom emoji reactions and picker search (v0.8.72)

- Composer カスタム tab includes a search box (shortcode/category) and
  category chips (すべて / category / その他) with a filtered count.
- The post reaction picker shows the standard emoji row plus a scrollable
  custom-emoji row. Selecting a catalog emoji sends `:shortcode:`; active state
  uses `viewer_emojis`. Reaction pills render the stored `emoji_urls` image.
- Nostr client-signed custom emoji reactions use `:shortcode:` content and a
  NIP-30 `["emoji", shortcode, url]` tag.

## 31. Federated custom emoji rendering (v0.8.73)

- `Post.emoji_urls` (shortcode map) is exposed in API post views for federated
  posts. `renderEmojiContent(text, extra)` merges the local catalog with the
  post's map (post entries take precedence) and renders `:shortcode:` inline
  images in post bodies, quoted posts and quote previews.
- Allowed emoji image URLs: `http(s)://`, `/media/` and `/ap/media?` (the
  ActivityPub media proxy). Text is HTML-escaped before replacement.

## 32. Two-factor authentication UI (v0.8.74)

- Login: a password login requiring TOTP shows a code input (6-digit TOTP or
  `XXXXX-XXXXX` recovery code), 認証してログイン and ログインに戻る; passkey login
  remains available without an extra code.
- Settings → セキュリティ → 2段階認証（TOTP）: set up with secret + otpauth URI
  (copy buttons) and 6-digit confirm; recovery codes are shown once with
  copy-all; enabled state shows remaining codes and a disable form requiring
  password + TOTP/recovery code.

## 33. Sessions and scoped API tokens (v0.8.75)

- Settings → セキュリティ → セッション・端末 shows active sessions with a
  browser/OS label, current-session badge, IP, created/last-used/expiry times
  and raw User-Agent, plus 更新, individual 失効 (non-current) and
  他のセッションをすべて失効.
- Settings → セキュリティ → API トークン adds scope (読み取り専用 / 読み書き /
  フルアクセス for admin roles) and expiry (30日/90日/1年/無期限) selectors
  (default read-only + 90 days), and shows scope, expiry/expired badge and last
  used on each token row.

## 34. Two-factor hardening UI (v0.8.76)

- TOTP setup in Settings → セキュリティ → 2段階認証（TOTP） now displays the
  server-generated SVG QR code (`qr_svg`) alongside the secret and otpauth URI.
- When the instance policy requires TOTP enrollment (`two_factor_policy`),
  signed-in accounts without TOTP see a full-screen blocking gate
  「2段階認証の登録が必要です」 instead of the main shell: QR code, secret/URI
  copy, 6-digit confirmation, QR reissue, one-time recovery codes with
  copy-all, 「アプリを開く」 and ログアウト. Normal login/register/passkey/2FA
  responses with `two_factor_enrollment_required: true` and existing sessions
  restored via `/api/v1/auth/me` enter this gate.
- Admin → ユーザー: list rows show a 2FA badge; the detail view adds a
  「2段階認証（TOTP）」 card with enabled status, remaining recovery codes and
  「2段階認証をリセット」 for other accounts (when the signed-in admin has
  `users.reset` and may manage the target).

## 35. Account security self-service (v0.8.77)

- Notifications view gains a セキュリティ filter (`login_alert`). Login alert
  rows show the method/IP summary and a 「セッションを確認」 button opening
  Settings → 認証・API → セッション・端末.
- Settings → 通知・Web Push adds a 「ログイン通知」 toggle (`login_alert`).
- Settings → 認証・API → 2段階認証（TOTP） enabled card adds
  「リカバリーコードを再発行…」: password + current TOTP/recovery code, then the
  new 8 codes appear once in the recovery-code box at the top.
- Settings → 認証・API → API トークン rows add 「再発行」 (confirmation dialog);
  the rotated token is revealed once in the same banner used for new tokens.

## 36. API token IP allowlists (v0.8.78)

- Settings → 認証・API → API トークン creation form adds an optional
  「許可 IP / CIDR（任意・カンマ区切り）」 text input with a hint explaining
  that comma/whitespace separated IPv4/IPv6 addresses or CIDRs restrict where
  the token may be used, and that an empty value is unrestricted.
- Token rows show 「IP制限: 203.0.113.0/24, 198.51.100.7/32」 when the token
  has `allowed_ips`; rotated tokens keep the allowlist.

## 37. Session anomaly detection & trusted devices (v0.8.79)

- Settings → 認証・API → セッション・端末 shows a 「信頼済み」 badge for trusted
  devices and a 「新しい端末」 warning badge for sessions created from an unseen
  IP + User-Agent (when not trusted). Each row has 「信頼済みにする」 or
  「信頼を解除」 (applies to matching sessions and future logins from the same
  device) plus 失効 for non-current sessions.
- Notifications view marks new-device login alerts with a 「新しい端末」 tag;
  the login alert summary distinguishes new-device logins from known-device
  logins.

## 38. Passkey-as-second-factor policy & token editing (v0.8.80)

- Admin settings → 認証・投稿 adds 「パスキーを第2要素として認める」
  (`two_factor_accept_passkey`), letting accounts with a registered passkey
  satisfy the TOTP enrollment policy.
- Settings → 認証・API → API トークン rows add 「編集」: an inline form edits
  the token name, scope preset, expiry (変更しない / 30日後に更新 / 90日後に更新 /
  1年後に更新 / 無期限にする) and 許可 IP / CIDR, saving via
  `PATCH /api/v1/auth/tokens/{id}` and refreshing the list.

## 39. Security event webhooks (v0.8.81)

- Admin console → Webhook tab event selectors include the session, API token
  and two-factor events with Japanese labels: ログイン（セッション作成） /
  セッション失効 / API トークン作成・更新・再発行・失効 / 2段階認証の有効化・
  無効化 / リカバリーコード再発行 / 2段階認証リセット（管理者）.
- Delivery log rows and event chips use the same event names, so security
  events can be filtered and inspected alongside post/account events.

## 40. Bookmark folders (v0.8.82)

- Bookmarks view shows folder chips: すべて, 未分類, and each folder name with
  its count. Selecting a chip filters the list via `GET /api/v1/bookmarks?folder=`.
- Each bookmarked post has a folder selector below the card (未分類 / existing
  folders / ＋ 新しいフォルダを作成…). Changing it calls
  `PATCH /api/v1/bookmarks/{postId}`; choosing the new-folder option prompts for
  a name (max 50 characters) and moves the bookmark there.

## 41. Conversation (thread) mutes (v0.8.83)

- Post action bars include a 会話をミュート button (`threadMute` icon). It calls
  `POST /api/v1/mutes` with `{kind: "thread", post_id}`; when the post view has
  `viewer_thread_muted`, the same control unmutes via
  `DELETE /api/v1/mutes/{viewer_thread_mute_id}` and shows an active state.
- 設定 → 安全 adds a 会話ミュート subpage listing muted conversations with
  `post_preview` excerpts and 解除 buttons.
- Muted conversations disappear from the timeline, search, feeds, bookmarks and
  notifications immediately after the safety reload; a notice confirms the
  mute/unmute.

## 42. Spam protection settings (v0.8.84)

- Admin console → インスタンス設定 automatically renders the **スパム対策**
  group with three integer fields: 投稿レート制限（1時間あたり）,
  重複投稿の検知時間（分）, 新規アカウントのリンク禁止期間（日）.
- Each field shows its default, description and unsaved-change state; saving
  applies the runtime limits immediately with validation errors shown in the
  settings panel.
- Rejected posting actions surface the API error message (`rate_limited`,
  `duplicate_post`, `new_account_link_restricted`) through the composer notice
  without clearing the draft.

## 43. Profile links (v0.8.85)

- 設定 → プロフィール includes a プロフィールリンク（最大5件） editor: rows of
  label + URL inputs, 削除 per row, and ＋ リンクを追加 while under 5 rows.
  Saving sends the trimmed non-empty rows as `links` with the rest of the
  profile update; API validation errors are shown in the settings banner.
- Own profile (`プロフィール`) and other users' profile pages render saved links
  as chips beneath the bio, with a link icon, label and host name. Links open
  in a new tab with `rel="noopener noreferrer nofollow"`.

## 44. Account self-deletion (v0.8.86)

- 設定 → プロフィール adds an 「アカウントの削除」 danger card explaining that
  profile fields, links and images are cleared, credentials are revoked and
  posts remain as 削除済みユーザー.
- 「先にデータをエクスポート」 downloads the account archive; 「アカウントを削除…」
  opens an inline panel requiring the account password and typing the username.
  The delete button stays disabled until the username matches.
- Successful deletion calls `DELETE /api/v1/accounts/me`, clears client state
  via logout and shows a completion notice on the login screen. API errors
  (`invalid_credentials`, `invalid_input`, `last_admin`, `rate_limited`) are
  shown in the settings error banner.

## 45. Email address & login alert emails (v0.8.87)

- 設定 → 認証・API → メールアドレス shows the current verified address (with a
  確認済み badge), pending/change-pending addresses, an email input with
  確認コードを送信, and (while pending) a 6-digit code input with 確認する.
  Verified addresses have a 削除 button.
- Local notice/error banners inside the card report sent codes, verification
  success, removal and API errors (`mail_not_configured`, `mail_send_failed`,
  `rate_limited`, `invalid_verification_code`).
- Admin console → インスタンス設定 automatically renders the **メール・SMTP**
  group with the seven SMTP fields; the password field is masked.

## 46. Password reset by email (v0.8.88)

- The login screen's password reset mode (「パスワードを再設定（メール / 管理者発行コード）」)
  includes a 登録済みメールアドレス input and a メールで再設定コードを送信
  button. Submitting calls `POST /api/v1/auth/password-reset/email` and shows
  the generic completion message (or an SMTP/rate-limit error) in the auth
  notice/error banners.
- The user then enters their username, the mailed `kpr_…` code and a new
  password in the existing username / 再設定コード / 新しいパスワード fields to
  finish via `POST /api/v1/auth/password-reset`.
- Administrator-issued reset codes remain supported in the same form.

## 47. CAPTCHA on login and registration (v0.8.89)

- When `GET /api/v1/auth/captcha` reports enabled, the auth card renders
  `CaptchaWidget` above the submit button for both login and registration
  modes: reCAPTCHA v2 checkbox, reCAPTCHA v3 automatic execution with action
  `login`/`register`, or Turnstile widget. The widget follows the app
  dark/light theme.
- Submit and passkey login stay disabled logically until a token exists
  (showing 「CAPTCHA 認証を完了してください。」); failed attempts and mode
  switches reset the widget for a fresh token.
- Admin console → インスタンス設定 shows the CAPTCHA・ボット対策 group with
  provider, reCAPTCHA mode, site key, secret key and minimum score fields.

## 48. Login attempt visibility & IP brute-force protection (v0.8.90)

- Admin console → 監査ログ adds a ログイン試行 card below the audit log:
  locked-IP warning banner, 失敗のみ checkbox, 更新 button, 試行履歴と制限をクリア
  button with confirmation, and a newest-first list of attempts with status
  (成功/失敗), username, reason, IP, relative time and User-Agent.
- The card loads via `GET /api/v1/admin/login-attempts` when the audit tab is
  selected and during `loadAdmin`; clearing calls `DELETE /api/v1/admin/login-attempts`.
- Login failures from the same IP beyond the configured window/limit return
  `429 rate_limited` + `Retry-After` at the auth endpoints.

## 49. Admin instance settings category navigation (v0.8.91)

- インスタンス設定 uses a two-pane layout: a left category sidebar
  (大分類 headings + 小分類 groups with total/saved/edited badges) and a right
  detail pane showing only the selected group's fields. Unknown backend groups
  are collected under 「その他」.
- Search / 既定値から変更ありのみ switch the detail pane to cross-group search
  results with group headings; selecting a category clears the search filters.
- On narrow screens (< 860px) the sidebar and detail become master–detail
  screens with a 「← カテゴリー一覧」 back button; searching opens the detail.
- All existing actions (export/import, reset drafts/server values, diff
  preview, discard, save, per-item resets) are unchanged.

## 50. Per-event email notification preferences (v0.8.92)

- 設定 → 認証・API → メールアドレス shows a メール通知するイベント checklist
  once the address is verified. All 11 notification types reuse the Web Push
  preference labels/descriptions (follow, reply, mention, like, reaction,
  repost, Direct Message, poll vote, scheduled post, feedback update, login
  alert) in a two-column grid (single column on mobile).
- Checkbox changes update local state; 「メール通知設定を保存」 calls
  `PUT /api/v1/accounts/me/email/preferences` with the full map and shows a
  saved notice or API error in the card banners.
- Removing the email address clears the preferences along with the record.

## 51. Email notification digests & test email (v0.8.93)

- 設定 → 認証・API → メールアドレス (verified state) adds a 配信頻度 select
  (即時 / 1時間ごとにまとめる / 1日ごとにまとめる) above the event checklist;
  saving sends both `types` and `frequency` to
  `PUT /api/v1/accounts/me/email/preferences` and updates the local state from
  the response.
- A 「テストメールを送信」 button next to the save button calls
  `POST /api/v1/accounts/me/email/test` and shows the destination address in
  the success notice (or the API error banner on failure).
- The current `frequency` is loaded from `GET /api/v1/accounts/me/email` when
  the settings card opens and reset on logout.

## 52. Email quiet hours / do not disturb (v0.8.94)

- 設定 → 認証・API → メールアドレス (verified state) adds an おやすみ時間
  (静音時間帯) block inside the notification section: an enable checkbox and
  `type="time"` start/end inputs (disabled while the checkbox is off), plus the
  browser timezone label computed from `-new Date().getTimezoneOffset()`.
- Saving sends `quiet_hours` together with `types` and `frequency`; the
  browser's current timezone offset is always attached to `quiet_hours`.
- The loaded `quiet_hours` come from `GET /api/v1/accounts/me/email` and are
  reset to the defaults (disabled, 22:00–07:00) on logout.
- The email notification section uses a メール通知 heading followed by the
  event checklist heading メール通知するイベント (no duplicate heading).

## 53. Settings & admin connected pages with in-page tabs (v0.8.95)

- Settings: the left sidebar lists only grouped top-level pages (no nested vertical sublists). Selecting a page shows its child sections connected vertically in one scrollable page, with a sticky top row of horizontal subtab chips that scroll to the target card and mark the clicked chip active. Deep links (`selectSettingsSection(section, sub)`) still open the page and scroll to the requested card.
- Admin: the sidebar is consolidated into 7 pages under インスタンス / 運用: 概要, ユーザー・登録 (ユーザー / 登録・招待), インスタンス設定, お知らせ, モデレーション (通報 / フィードバック / 監査ログ), 配信・連合 (配信ログ / 連合ポリシー / リレー), 拡張機能 (プラグイン / カスタム絵文字 / Webhook).
- Admin pages show horizontal subtabs when more than one permitted tab exists (with registration/feedback/open-report count badges) and render all permitted panels connected in one page (`admin-panel-anchor` anchors). Single-panel pages omit the subtab row; the header title is the page label.
- Admin scope checks still filter both sidebar pages and subtabs/panels; overview alerts and shortcuts call `selectAdminTab` and scroll to the target panel. The mobile list → detail flow remains page-based, and the インスタンス設定 category two-pane layout stays inside its page.
- Subtab active highlighting follows the clicked chip (no scroll-position spy).

## 54. Vertical subcategory navigation in settings and admin (v0.8.96)

- Supersedes the desktop connected-page layout of §53. Settings again shows vertical
  `.window-sublist` child items under the active parent page (連携・Identity,
  表示設定, 認証・API, ミュート・ブロック, プロトコル・配信, データ・移行) and
  renders only the selected child card (`subpage-hidden` toggling). Selecting a
  child resets the content scroll position; deep links still select the requested
  child.
- Admin applies the same vertical sublist pattern under its grouped pages:
  ユーザー・登録 (ユーザー / 登録・招待), モデレーション (通報 / フィードバック /
  監査ログ), 配信・連合 (配信ログ / 連合ポリシー / リレー), 拡張機能 (プラグイン /
  カスタム絵文字 / Webhook). Only the active panel renders; single-tab pages
  (概要, インスタンス設定, お知らせ) have no sublist.
- In-page horizontal subtabs (`.settings-subtabs`) are hidden on desktop to avoid
  duplication with the vertical sublists, and remain visible on mobile detail
  screens where the sidebar is hidden. Seven-page grouping, scope filtering,
  count badges, page-name header and mobile list → detail flow are unchanged.
