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
「アプリを追加」 in the desktop sidebar and mobile drawer) and `appinstalled`
(shows a confirmation notice).

## 3. Mobile layout

For viewports `<= 760px`:

- Bottom navigation shows five primary items: ホーム, 通知, メッセージ, 検索,
  メニュー. Other destinations (ブックマーク, リスト, 下書き・予約, フィード,
  Concrnt, Matrix, フィードバック, 更新履歴, プロフィール, 設定, 管理) and
  account/theme/logout/install/compose actions live in a slide-in menu drawer
  opened from メニュー.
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
- Active like state shows the star accent-colored and filled with the accent-soft
  circular background (`aria-pressed`); the count stays plain text. All post
  action buttons share the same accent-soft circular hover/focus/press effect,
  and toggled/open actions (reply, quote, repost, bookmark, reaction picker,
  edit) keep the accent background while selected (v0.8.36). Pressing like or
  repost again removes it. Emoji reaction pills and the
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
