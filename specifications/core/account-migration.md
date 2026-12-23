# KNOTIA Core — Account Migration (Move)

- Spec: `core/account-migration`
- Version: 0.2 (draft)

Account migration lets an account hand over its social graph to a successor
account and mark the old account as moved. It covers local KNOTIA accounts,
remote KNOTIA accounts (KNP) and ActivityPub accounts.

## 1. API

`POST /api/v1/accounts/me/move` (authenticated, session or API token)

```json
{ "target": "@new@example.com", "password": "current-password" }
```

- The current account password must verify; failure returns
  `403 invalid_password`.
- Targets:
  - local KNOTIA: `@user`, `@user@<local-domain>`, or `urn:knotia:user:…`
  - remote KNOTIA: `knotia:@user@<domain>`
  - ActivityPub: `@user@<domain>` (resolved through the identity resolver)
- Moving to the same account, moving an already moved account, or targeting an
  already moved local account is rejected.
- Response: `200 { "account": accountView, "result": MigrationResult }` where
  `MigrationResult` includes `target_handle`, `target_account_id`,
  `target_actor_url`, `followers_moved`, `media_moved`,
  `dm_conversations_moved`, `dm_messages_moved`, `deliveries`, `moved_at`.
- Remote ActivityPub targets must list the moving account's ActivityPub actor
  URL (`https://<instance>/users/<username>`, exposed as `actor_url` in
  `accountView`) in their actor document `alsoKnownAs`. KNOTIA fetches and
  checks the target actor before making any changes; if the alias is missing
  or the actor cannot be fetched the request fails with `400 invalid_input`
  explaining that `alsoKnownAs` must be configured first.
- Audit action: `account.move`.

## 2. Account state

The old account records:

```json
{
  "moved_to_handle": "@new@example.com",
  "moved_to_account_id": "urn:knotia:user:…",
  "moved_to_actor_url": "https://old.example/users/old",
  "moved_at": "2026-12-24T00:00:00Z"
}
```

The successor account may carry `also_known_as` (ActivityPub `alsoKnownAs`
alias list). Local targets automatically receive the old ActivityPub actor URL
when the instance has ActivityPub configured.

The ActivityPub actor document exposes `movedTo` from the old account and
`alsoKnownAs` from the successor account. The old account can still sign in and
export data, but creating posts, replying, editing posts and deleting posts is
rejected with `403 account_moved`.

## 3. Follower transfer

- **Local follow edges:** every follow whose followee is the old account is
  redirected to the successor author (local or remote). Duplicate edges where a
  follower already follows the successor are collapsed to the existing edge.
  Followers collection changes are appended for local followees.
- **Remote KNOTIA (KNP):** before redirecting local edges, KNOTIA sends a signed
  `Move` activity (`actor` = old account ID, `object` = successor author) to
  each remote instance that hosts followers of the old account. Receiving KNP
  instances handle `Move` by redirecting follow edges that point at the old
  remote actor to the successor author.
- **ActivityPub:** KNOTIA sends an ActivityStreams `Move` from the old actor to
  each remote ActivityPub follower inbox (`object` = successor actor URL). For
  remote servers to accept the Move, the successor actor must declare the old
  actor in `alsoKnownAs`. Inbound `Move` activities from remote actors redirect
  local follow edges targeting the old actor to the successor actor.

## 4. Local data transfer (v0.8.25)

When moving to another local KNOTIA account on the same instance, KNOTIA also
hands over local data before marking the old account moved:

- **Media:** uploaded media owned by the old account has its `account_id`
  rewritten to the successor. Media URLs and existing post attachments remain
  valid, and the successor sees the items in its media library and can manage
  (delete) them.
- **Local DMs:** conversations containing the old account are transferred to
  the successor:
  - Direct conversations are moved to successor↔peer. If the successor
    already has a direct conversation with that peer, the old messages are
    merged into the existing conversation (chronological order preserved) and
    the old conversation is removed.
  - Group conversations replace the old participant with the successor,
    deduplicating if the successor was already a member; `created_by` is
    updated too.
  - Message `sender_id`/author snapshots that belonged to the old account are
    rewritten to the successor, and read markers are moved to the successor
    (the newer marker wins when both exist).
  - A direct conversation between the old account and the successor itself
    (which would become a self-conversation) is removed.
- The response reports `media_moved`, `dm_conversations_moved` and
  `dm_messages_moved`. The UI shows these counts in the move confirmation
  result.
- Remote KNOTIA and ActivityPub migrations cannot transfer local media or
  local DMs (DMs are local-only and media remains on the origin instance).

## 5. Cross-instance handover workflow (v0.8.38)

For moving to a new KNOTIA account on another instance:

1. Create the successor account on the destination instance and create an API
   token on the old account (Settings → 認証・API → API トークン).
2. On the destination account run **Settings → データ・移行 → リモート引き継ぎ**
   with the old instance URL and token. KNOTIA fetches the old account archive
   server-side (SSRF-guarded, token used once and not stored) and restores
   profile, native posts, media files (base64 archive payloads), local DMs,
   feeds, timeline views and following.
3. DM conversations are restored only when every participant exists on the
   destination instance; skipped conversations report unresolved peers in
   `dm_unmatched_peers`. Create/migrate those peers first and re-run the
   handover (imports are idempotent).
4. Run Move from the old account to the successor so followers are redirected
   and remote instances receive Move. Media/DM transfer from Move itself still
   only applies to a local successor on the same instance.

## 6. Limits

- Migration does not move posts or account credentials.
- Local media/DM transfer only applies when the target is a local KNOTIA
  account on the same instance.
- Remote servers that do not implement Move processing keep following the old
  actor.
- ActivityPub Move acceptance is decided by each remote server; KNOTIA
  validates the target actor `alsoKnownAs` before sending Move, but the remote
  server still performs its own checks.
