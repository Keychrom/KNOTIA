# KNOTIA Core — Interactions

- Spec: `core/interactions`
- Version: 0.1 (draft)

## 1. Unified Reaction Model

Protocols model reactions differently:

| Protocol | Like | Emoji reaction | Repost |
| --- | --- | --- | --- |
| ActivityPub (Mastodon, Misskey, Akkoma, …) | `Like` activity | `EmojiReact` (Akkoma/Pleroma), Misskey `Like` with `_misskey_reaction` / `content`, or Like (fallback) | `Announce` |
| Nostr | kind 7 with `+` | kind 7 with emoji content (NIP-25; NIP-30 `emoji` tag for custom emoji) | kind 6 |
| Concrnt | `a/like.json` association | `a/reaction.json` association (`shortcode` + `imageUrl`) | not supported |
| AT Protocol | `app.bsky.feed.like` record | not native | `app.bsky.feed.repost` record |

KNOTIA stores one internal model:

| Field | Description |
| --- | --- |
| `id` | URN |
| `post_id` | Target canonical post ID |
| `actor` | Author who reacted |
| `kind` | `like`, `emoji`, `repost` |
| `emoji` | Emoji (or custom emoji shortcode) for `kind == emoji` |
| `emoji_url` | Image URL for custom emoji when provided by the source |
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
6. Removing a reaction is propagated to the same protocol where it was
   delegated: ActivityPub sends `Undo{Like|EmojiReact|Announce}`, KNP sends
   `Undo` with the original reaction activity ID, Nostr clients sign a NIP-09
   kind 5 deletion event in the browser, and Concrnt reconciles removed
   associations on the next sync. Local records are removed immediately.
7. **Toggling (v0.8.34):** `DELETE /api/v1/posts/{id}/like`,
   `DELETE /api/v1/posts/{id}/react?emoji=…` and
   `DELETE /api/v1/posts/{id}/repost` remove the current account's reaction
   (idempotent; `removed` reports whether a record existed). `POST` remains
   add-only; clients derive toggle behavior from `viewer_*` summary fields.

### 1.2 Platform breakdown and viewer state (v0.8.34)

`ReactionSummary` returned with every post contains:

- `likes`, `emojis`, `emoji_urls`, `reposts`: totals across all platforms.
- `by_protocol[protocol]`: `{likes, emojis, reposts}` attributed to the
  platform where the reacting actor lives. Reactions by local KNOTIA accounts
  are always counted under `knotia`, even when delivered to a remote post's
  protocol. Remote ActivityPub actors (Misskey, Akkoma, Mastodon, …) count
  under `activitypub`, Nostr actors under `nostr`, Concrnt actors under
  `concrnt`.
- `viewer_liked`, `viewer_reposted`, `viewer_emojis`, `viewer_like_event_id`,
  `viewer_repost_event_id` and `viewer_emoji_event_ids`: the authenticated
  viewer's own reaction state and source IDs (used for client-signed Nostr
  deletions). Matching uses the
  local account and verified linked identities (Nostr pubkey, Concrnt CCID).

The Web UI shows KNOTIA's like count by default and reveals the per-platform
breakdown on hover/focus (or by tapping the count on touch devices). Emoji
pills combine reactions from all platforms, show per-platform counts in their
tooltip, render custom emoji images when available, and toggle the viewer's
reaction when clicked.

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
