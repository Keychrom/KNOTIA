# KNOTIA Core — Interactions

- Spec: `core/interactions`
- Version: 0.1 (draft)

## 1. Unified Reaction Model

Protocols model reactions differently:

| Protocol | Like | Emoji reaction | Repost |
| --- | --- | --- | --- |
| ActivityPub | `Like` activity | `EmojiReact` (de-facto extension) | `Announce` |
| Nostr | kind 7 with `+` | kind 7 with emoji content | kind 6 |
| AT Protocol | `app.bsky.feed.like` record | not native | `app.bsky.feed.repost` record |

KNOTIA stores one internal model:

| Field | Description |
| --- | --- |
| `id` | URN |
| `post_id` | Target canonical post ID |
| `actor` | Author who reacted |
| `kind` | `like`, `emoji`, `repost` |
| `emoji` | Emoji for `kind == emoji` |
| `original_kind` | Kind in the source protocol |
| `protocol` | Protocol in which the reaction exists / was delivered |
| `source_object_id` | Remote object ID, if delegated |
| `delegated` | True if delivered to an external network |
| `lossy` | True if conversion lost information |
| `created_at` | Timestamp |

### 1.1 Conversion Rules

1. Outbound conversion is driven by the Capability Manager.
2. **Like** requires `like` capability.
3. **Emoji reaction**:
   - if `emoji_reaction` is supported → send as emoji reaction;
   - else if `like` is supported → send as Like, store `lossy: true`, keep `original_kind = "emoji"` and `emoji`;
   - else → refuse with `capability_unsupported`.
4. **Repost** requires `repost` capability.
5. Uniqueness: one active reaction per `(actor, post, kind, emoji)`.
6. Removing a reaction (future) must be propagated to the same protocol where it was delegated.

## 2. Replies and Quotes

- Replies are posts with `in_reply_to` set to the parent's canonical ID.
- Effective visibility = the narrower of the requested visibility and the parent post's visibility.
- Cross-protocol replies are delivered through the target protocol's adapter and recorded locally as a post plus a delivery.
- Quoting is future work; capability `quote` is declared `partial` where protocol support exists.

## 3. Follows

- A follow is a directed edge `follower → followee` with the protocol used.
- Local follows create a notification for the followee.
- Remote follows are delivered through the adapter's `follow` capability; contact-list semantics (e.g. Nostr kind 3) are handled by the adapter.

## 4. Notifications

Unified per-account notifications: `follow`, `reply`, `like`, `reaction`, `repost`, `mention`. Notifications are generated for interactions on local accounts.

## 5. Deliveries

Every outbound adapter operation records a delivery:

| Field | Description |
| --- | --- |
| `protocol` | Target protocol |
| `capability` | Operation attempted |
| `target` | Target identifier |
| `status` | `delivered`, `partial`, `failed`, `refused` |
| `reason` | Explanation (e.g. privacy refusal, adapter error) |
| `remote_object_id` | Object ID returned by the adapter |
| `created_at` | Timestamp |

Refusals caused by capability or visibility limits are recorded as `refused` with reason. They never trigger fallback to a broader visibility.
