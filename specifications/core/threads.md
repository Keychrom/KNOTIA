# KNOTIA Core — Threads & Conversation View

- Spec: `core/threads`
- Version: 0.1 (draft)

## 1. API

`GET /api/v1/posts/{id}/thread` (optional auth) returns the conversation
context for a non-deleted post:

```json
{
  "ancestors": [postView, "… oldest first, root … parent"],
  "post": postView,
  "replies": [
    { "post": postView, "depth": 1 },
    { "post": postView, "depth": 2 }
  ],
  "count": 2
}
```

Rules:

- `ancestors` follows `in_reply_to` upward (max 50 hops, cycle guarded),
  skips deleted parents/missing parents, and is returned oldest first.
- `replies` contains all non-deleted descendants of the target post, depth-first
  in chronological sibling order, with `depth = 1` for direct replies and
  incrementing per nesting level (max depth 20 / max 300 replies).
- The viewer's mute keyword/account filters and bidirectional block rules are
  applied to ancestors and replies; blocked authors' subtrees are skipped.
- If the viewer is blocked from the target post's author, the response is
  `403 blocked`; missing/deleted posts return `404 not_found`.

## 2. Web UI

- Clicking a post's timestamp opens the thread view (`view = 'thread'`).
- Ancestors are rendered above the focused post (left accent border), replies
  are rendered below with a left margin based on min(depth - 1, 4) * 14px.
- Existing post actions (reply, like, bookmark, quote, list, mute/block, …)
  work in the thread view; submitting a reply refreshes the thread.
- The header back arrow returns to the view the thread was opened from.

Implementation: `server/api/social.go` (`handlePostThread`), Web UI
`+page.svelte`.
