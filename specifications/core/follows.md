# KNOTIA Core — Follows, Profiles & Social Graph

- Spec: `core/follows`
- Version: 0.1 (draft)

## 1. Follow state and lists

| Method | Path | Auth | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/accounts/me/following` | account | Follow edges where the caller is the follower: `{ "following": [Follow…], "count": n }` |
| `GET` | `/api/v1/accounts/me/followers` | account | Follow edges where the caller is the followee: `{ "followers": [Follow…], "count": n }` |
| `DELETE` | `/api/v1/follows/{id}` | account | Remove one of the caller's follow edges (`204`; other accounts / unknown → `404`) |

`GET /api/v1/accounts/{idOrHandle}` includes viewer-specific follow state for
authenticated viewers: `is_following: true` and `follow_id` when the caller
follows that local account (omitted otherwise).

Unfollow removes the local follow edge and records the removal in the
followers change log (`RemoveFollowAt`); sending an Undo Follow activity to a
remote instance is not implemented yet.

## 2. Actor posts

`GET /api/v1/actors/posts?protocol=&id=&handle=&local_account_id=&limit=50`
(optional auth, limit 1–200) returns stored posts authored by an actor
(local account or remote actor snapshot), after applying the viewer's
mute/block filters: `{ "posts": [postView…], "count": n, "is_following":
bool, "follow_id": "…" (when following) }`. At least one actor identifier
(`id`, `handle` or `local_account_id`) is required (`400` otherwise).

## 3. Web UI

- Clicking a post author's avatar or display name opens a user profile view
  (`view = 'user'`):
  - Local accounts: account details, bio, stats, follow/unfollow button and
    a 「メッセージ」 button that opens/creates a 1:1 DM.
  - Remote actors: author snapshot, best-effort remote profile fetch through
    `GET /api/v1/remote/profile`, stored posts via `GET /api/v1/actors/posts`,
    and follow/unfollow.
- Own profile (`view = 'profile'`): the フォロー中 / フォロワー stats are
  clickable and open a modal listing the follow edges with profile navigation
  and フォロー解除 for following entries.
- Avatar/author clicks on post cards route to the user profile; clicking
  timestamp opens the thread view.

Implementation: `server/api/social.go` (`handleListMyFollowing`,
`handleListMyFollowers`, `handleUnfollow`, `handleActorPosts`), Web UI
`+page.svelte`.
