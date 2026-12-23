# Interoperability — Matrix Adapter

- Spec: `interoperability/matrix`
- Protocol: Matrix Client-Server API v3 (https://spec.matrix.org/)
- Version: 0.3 (read-only server adapter + browser Matrix client with live sync)

## 1. Purpose

Connect KNOTIA to Matrix homeservers for public profile lookup, public room
directory discovery and recent room message editing. KNOTIA does not store
Matrix credentials; an operator-provided access token (or a short-lived guest
token where the homeserver permits guest registration) is used for reads.

## 2. Configuration

- Configured homeservers are base URLs such as `https://matrix.org` (admin
  `matrix` relays, or `KNOTIA_MATRIX_HOMESERVER` / the `matrix_homeserver`
  setting, default `https://matrix.org`).
- Access token comes from `KNOTIA_MATRIX_ACCESS_TOKEN` / `matrix_access_token`
  and is sent as `Authorization: Bearer <token>`.
- Without a token the adapter attempts `POST /_matrix/client/v3/register?kind=guest`
  once per homeserver. Homeservers may disable guest registration; adapter
  reads then report an error (`M_MISSING_TOKEN`, `M_FORBIDDEN`, …).

## 3. Reads

- `FetchProfile`: `GET /_matrix/client/v3/profile/{userId}` — `displayname`,
  `avatar_url` (`mxc://` converted to a media URL), user ID.
- `ListPublicRooms`: `GET /_matrix/client/v3/publicRooms` — returns rooms
  with `room_id`, `name`, `topic`, `avatar_url`, `canonical_alias`,
  `world_readable`, `guest_can_join`, `num_joined_members`, `room_type`.
  Rooms with `room_type == "m.space"` are skipped by ingestion; ingestion
  only reads rooms that are `world_readable` or `guest_can_join`.
- `RoomMessages`: `GET /_matrix/client/v3/rooms/{roomId}/messages?dir=b&limit=N`
  (with `filter={"types":["m.room.message"]}` when supported) — recent
  timeline events, oldest-first after reversal.
- Media: `mxc://<server>/<mediaId>` maps to
  `GET /_matrix/media/v3/download/<server>/<mediaId>` (or the configured
  homeserver base URL).

## 4. Event mapping

- Object IDs: `matrix:<roomID>/<eventID>`; authors: `@user:server` with
  display name/avatar from `FetchProfile`; room name/alias used as context.
- Message types: `m.text`, `m.notice`, `m.emote` become text posts;
  `m.image`, `m.file`, `m.video`, `m.audio` become media posts with
  `mimetype` and filename; `body` fallback text is kept when meaningful.
- Replies: `m.relates_to.m.in_reply_to.event_id` (or `m.in_reply_to`) is
  preserved as reply reference and produces reply notifications for local
  accounts mentioned in `m.mentions.user_ids`.
- `m.mentions.user_ids` are mapped to mentions.

## 5. HTTP API

- `GET /api/v1/matrix/rooms[?server=<configured homeserver>]` — public room
  directory for the configured Matrix homeservers; each room includes
  `server`. A `server` value that is not in the configured homeserver list is
  rejected with `400 invalid_input`. Response: `{ rooms, count, servers }`.
- `GET /api/v1/matrix/rooms/{roomID}/messages[?server=...&limit=N]` — recent
  room messages mapped to KNOTIA posts (oldest-first), with room metadata;
  `limit` defaults to 30 and must be between 1 and 50. Reads use the adapter's
  configured access token or guest token. Response:
  `{ room_id, server, room, posts, count }`.
- Both endpoints return `503 matrix_not_configured` when no Matrix service is
  wired (for example in minimal test servers).

## 6. Browser Matrix client

The Web UI implements a direct Matrix client (`web/src/lib/matrix.ts`) that
keeps the Matrix homeserver URL and access token in browser `localStorage`
only. The token is never sent to KNOTIA; all requests go directly from the
browser to the Matrix homeserver (CORS is required by the Matrix specification).

- Settings → 連携・Identity → Matrix validates the token with
  `GET /_matrix/client/v3/account/whoami`, then stores homeserver, token and
  user ID locally.
- Matrix page:
  - 参加済みルーム: `GET /_matrix/client/v3/joined_rooms` plus room state
    (`m.room.name`, `m.room.canonical_alias`, `m.room.topic`).
  - 公開ルーム: KNOTIA `/api/v1/matrix/rooms` (falls back to direct
    `/_matrix/client/v3/publicRooms`).
  - Room timeline: `GET /_matrix/client/v3/rooms/{roomId}/messages` with a
    `m.room.message` / `m.room.encrypted` filter; encrypted events render a
    placeholder because E2EE decryption is not supported.
  - Join/leave: `POST /_matrix/client/v3/join/{roomIdOrAlias}` and
    `POST /_matrix/client/v3/rooms/{roomId}/leave`.
  - Sending: `PUT /_matrix/client/v3/rooms/{roomId}/send/m.room.message/{txnId}`
    with `m.text` and optional `m.relates_to.m.in_reply_to`.
  - Media: upload via `POST /_matrix/media/v3/upload`, send with
    `msgtype` chosen from MIME type (`m.image` / `m.video` / `m.audio` /
    `m.file`) and image dimensions; downloads use authenticated
    `/_matrix/client/v1/media/download/...` with fallback to
    `/_matrix/media/v3/download/...`, rendered as Blob URLs.
- Without a saved token, the Matrix page can still preview public rooms via
  the read-only KNOTIA API when the homeserver permits guest/world-readable
  reads.
- Deleting the corresponding native KNOTIA post redacts the Matrix event via
  `PUT /_matrix/client/v3/rooms/{roomId}/redact/{eventId}/{txnId}` using the
  browser-held access token when the crosspost was registered from the home
  composer.
- From a joined room, 「ホームの投稿先にする」 stores a browser-only default room
  (`knotia-matrix-target`). It enables the Matrix destination in the home
  composer's multi-select 投稿先 control; public text posts are sent directly
  to that room with the client-held access token and reported in the 投稿結果
  list (rich content and media remain available from the Matrix page).
- **Live incremental sync (v0.8.42):** the browser client calls
  `GET /_matrix/client/v3/sync?since=…&timeout=25000&filter=…` (25-second long
  poll; filter excludes presence/account_data/ephemeral and limits room
  timeline to 30 events with `lazy_load_members`). The Matrix page runs a sync
  loop after the session is established: new messages for the open room are
  merged and deduplicated by event ID, new joined rooms are added, per-room
  unread counts from `unread_notifications` (`notification_count` /
  `highlight_count`) are shown as badges, and failures reconnect with
  exponential backoff (1.5 s → 30 s). AbortController cancels the in-flight
  request on session change, disconnect or component destroy. The live-sync
  toggle is persisted in `localStorage` (`knotia-matrix-live`). Opening a room
  or receiving new messages while it is open sends `POST
  /_matrix/client/v3/rooms/{roomId}/read_markers` (`m.fully_read` + `m.read`,
  best effort). Encrypted events still render a placeholder.
- Limitations: no E2EE decryption (Megolm/Olm) and no server-side Matrix
  writes; the ingestion adapter remains read-only.

## 7. Ingestion service

- Runs on startup and every 90 seconds (`server/matrix`).
- For each configured homeserver: lists public rooms (bounded to 20 rooms per
  server), reads up to 20 recent messages per room (bounded to 50 new posts
  per server per cycle), maps and stores new posts with protocol `matrix`.
- Dedupe by Matrix event ID/object ID; cached Matrix posts pruned to the
  newest 500.
- Capabilities: `fetch_profile`, `fetch_post` full; all write capabilities
  (`publish`, `follow`, `like`, `announce`, `delete`, `edit`, `reply`,
  `media_upload`) unsupported. Browser-side Matrix writes and live `/sync`
  incremental sync are supported in the Web UI; E2EE decryption is not.

Implementation: `adapters/matrix/matrix.go`, `server/matrix/service.go`,
`server/api/matrix.go`, `server/api/relays.go`, `server/api/settings.go`,
`server/model/relay.go`, `server/model/timeline_view.go`,
`web/src/lib/matrix.ts`, `web/src/lib/MatrixView.svelte`,
`web/src/lib/MatrixMedia.svelte`, `web/src/routes/+page.svelte`.
