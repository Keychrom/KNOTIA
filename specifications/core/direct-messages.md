# KNOTIA Core — Direct Messages (Local)

- Spec: `core/direct-messages`
- Version: 0.1 (draft)

## 1. Scope

Direct messages (DMs) connect **local accounts on the same KNOTIA instance**.
DMs are never federated over KNP / ActivityPub / other adapters, and content
is stored on the server in plaintext (E2EE is not implemented yet). Access is
strictly limited to conversation participants; other accounts receive `404`
for conversations they do not belong to.

## 2. Data model

### Conversation

```json
{
  "id": "urn:knotia:conv:…",
  "kind": "direct",
  "title": "optional group name",
  "participant_ids": ["urn:knotia:user:…", "urn:knotia:user:…"],
  "created_by": "urn:knotia:user:…",
  "created_at": "2026-12-24T12:00:00Z",
  "updated_at": "2026-12-24T12:01:00Z"
}
```

- `kind = direct`: exactly 2 participants; unique per participant pair (a
  duplicate create returns the existing conversation with `created: false`).
- `kind = group`: 3–20 participants, optional title (≤ 80 characters).
- Only enabled local accounts can be added; the creator is always included.

### DirectMessage

```json
{
  "id": "urn:knotia:dmmsg:…",
  "conversation_id": "urn:knotia:conv:…",
  "sender_id": "urn:knotia:user:…",
  "sender": { "protocol": "knotia", "id": "…", "handle": "@alice@…", "display_name": "Alice" },
  "content": "hello",
  "attachments": [{ "url": "/media/…", "media_type": "image/png", "description": "alt" }],
  "created_at": "2026-12-24T12:01:00Z"
}
```

- `content` is trimmed and limited to 4000 characters; content may be empty
  when at least one attachment is present.
- Up to 4 attachments; each URL must be `http(s)://…` or an existing local
  `/media/{id}` upload. Description ≤ 300 characters.

### Read state

Each participant has a marker (`last_read_message_id`). `unread_count` counts
messages from other participants after the marker (or all such messages when
no marker exists). Sending a message marks it read for the sender; opening a
thread calls the read endpoint.

## 3. HTTP API (all require authentication)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/dm/conversations` | List the caller's conversations (most recently updated first) with `participants`, `other_participants`, `display_title`, `last_message`, `unread_count`; plus `total_unread` |
| `POST` | `/api/v1/dm/conversations` | `{ "participants": ["<id or handle>", …], "title": "optional" }` → `201` (or `200` existing direct) `{ "conversation", "created" }` |
| `GET` | `/api/v1/dm/conversations/{id}` | One conversation view for a participant |
| `GET` | `/api/v1/dm/conversations/{id}/messages?limit=50&before=<messageId>` | `{ "conversation", "messages" (chronological), "count" }`; limit 1–200, `before` returns messages older than that ID |
| `POST` | `/api/v1/dm/conversations/{id}/messages` | `{ "content": "…", "attachments": […] }` → `201 { "message", "conversation" }`; creates `direct_message` notifications for other participants; publishes an SSE refresh `{ "topic": "dm" }` |
| `POST` | `/api/v1/dm/conversations/{id}/read` | Mark the conversation read up to the newest message → `{ "conversation" }` |
| `DELETE` | `/api/v1/dm/messages/{id}` | Delete an own message (`204`; `403` for other accounts, `404` unknown) |

Errors: invalid participants/content/attachments → `400 invalid_input`;
conversation not found or caller not a participant → `404 not_found`; a block
between any sender and another participant → `403 blocked` on conversation
creation and message sending.

## 4. Notifications

Sending a message creates a notification for each other participant:

```json
{
  "type": "direct_message",
  "conversation_id": "urn:knotia:conv:…",
  "actor": { "…": "sender author snapshot" },
  "summary": "sent you a direct message",
  "read": false
}
```

Notifications continue to pass through the existing mute filters (muted actors
are hidden from the notification list).

## 5. Web UI

- 左ナビ「メッセージ」 with an unread badge (`total_unread`).
- Conversation list: display title, group tag, last message preview, relative
  time and unread badge; "+ 新しいメッセージ" opens a modal with local account
  checkboxes and an optional group name.
- Thread view: chronological bubbles (own messages right-aligned), sender
  names in groups, attachment rendering (image / video / audio / link), own
  message delete, auto-scroll and auto-mark-read, composer with Enter-to-send,
  Shift+Enter newline and media upload (up to 4 attachments).
- Notifications of type `direct_message` show an 「開く」 button that opens the
  conversation.
- SSE `refresh` events reload conversations, the active thread and unread
  badges.

Implementation: `server/model/dm.go`, `server/store/dm.go`,
`server/api/dm.go`, Web UI `+page.svelte`.
