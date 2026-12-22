# Interoperability — Matrix Adapter

- Spec: `interoperability/matrix`
- Protocol: Matrix Client-Server API v3 (https://spec.matrix.org/)
- Version: 0.1 (read-only)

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

## 5. Ingestion service

- Runs on startup and every 90 seconds (`server/matrix`).
- For each configured homeserver: lists public rooms (bounded to 20 rooms per
  server), reads up to 20 recent messages per room (bounded to 50 new posts
  per server per cycle), maps and stores new posts with protocol `matrix`.
- Dedupe by Matrix event ID/object ID; cached Matrix posts pruned to the
  newest 500.
- Capabilities: `fetch_profile`, `fetch_post` full; all write capabilities
  (`publish`, `follow`, `like`, `announce`, `delete`, `edit`, `reply`,
  `media_upload`) unsupported. There is no Matrix write/join/E2EE support.

Implementation: `adapters/matrix/matrix.go`, `server/matrix/service.go`,
`server/api/relays.go`, `server/api/settings.go`, `server/model/relay.go`,
`server/model/timeline_view.go`, `web/src/routes/+page.svelte`.
