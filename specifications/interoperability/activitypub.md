# Interoperability — ActivityPub Adapter

- Spec: `interoperability/activitypub`
- Protocol: ActivityPub (W3C), ActivityStreams 2.0
- Priority: 1
- Version: 0.2 (native actor surface implemented in v0.3)

## 1. Scope

Connect KNOTIA with Mastodon, Misskey, Pleroma and other ActivityPub servers.

| Operation | Target support | v0.1 |
| --- | --- | --- |
| Profile fetch | full | WebFinger + actor JSON |
| Post fetch | full | Note/Article fetch |
| Publish | full | planned (HTTP Signatures) |
| Reply | full | planned |
| Follow | full | planned |
| Like | full | planned |
| Emoji reaction | partial | planned (`EmojiReact` extension; servers may receive Like only) |
| Repost | full | planned (`Announce`) |
| Quote | partial | planned (not standardized across servers) |
| Delete | partial | planned (not all servers honor deletion) |
| Poll | partial | later |
| Search | unsupported | — |

**Supported visibilities:** `public`, `unlisted`, `followers`, `mentioned`. `private` is not representable and is refused.

## 2. Identifiers

- `@user@host`, `acct:user@host`, `https://host/users/...`.
- Handle → actor: `GET https://host/.well-known/webfinger?resource=acct:user@host`.
- Actor fetched with `Accept: application/activity+json` (or `application/ld+json; profile="https://www.w3.org/ns/activitystreams"`).

## 3. Inbound Mapping

| ActivityStreams | KNOTIA |
| --- | --- |
| `Note` / `Article` | Post (`content` = HTML text, attachments) |
| `attributedTo` | `source.source_author_id` |
| `inReplyTo` | `in_reply_to` |
| `published` | `original_timestamp` |
| `to` / `cc` (`Public` collection) | `visibility` (`public` or `unlisted`) |
| `tag` Hashtag/Mention | `tags`, `mentions` |
| `Like` | Reaction `like` |
| `EmojiReact` | Reaction `emoji` (emoji preserved; lossy if target lacks support) |
| `Announce` | Reaction `repost` |
| `Follow` | Follow |

## 4. Outbound Mapping

| KNOTIA | ActivityStreams |
| --- | --- |
| Post | `Create{Note}` to followers/recipients |
| Reply | `Create{Note}` with `inReplyTo` |
| Like | `Like` |
| Emoji reaction | `EmojiReact` (fallback to `Like` is recorded as lossy at routing time) |
| Repost | `Announce` |
| Follow | `Follow` |
| Delete | `Delete` |

## 5. Delivery (planned)

- HTTP Signatures (`draft-cavage-http-signatures`) with instance/actor key.
- Inbox discovery via actor `inbox` property.
- Shared inbox support (optional optimization).
- Retry schedule per `federation/delivery.md`.

## 6. Native KNOTIA ActivityPub Surface (v0.3)

Every native KNOTIA account is also an ActivityPub actor hosted by its instance (`server/apub`):

| Endpoint | Description |
| --- | --- |
| `GET /.well-known/webfinger?resource=acct:user@domain` | Maps the handle to the actor URL |
| `GET /users/{username}` | Person document with `inbox`, `outbox`, `followers`, `following` and `publicKey` (`#main-key`, RSA-2048 PEM) |
| `POST /users/{username}/inbox` | Signed inbox (HTTP Signature `rsa-sha256` + `Digest` header) |
| `GET /users/{username}/outbox` | Public/unlisted posts as `Create{Note}` activities |
| `GET /users/{username}/followers`, `/following` | Ordered collections of actor IDs |
| `GET /ap/objects/{id}` | Public/unlisted Note objects |

- **Actor keys:** RSA-2048 key pair per account, generated on first use and stored with the account state (private PEM is never exposed by APIs).
- **Signing:** draft-cavage HTTP Signatures with `(request-target) host date digest content-type`, `rsa-sha256`, 5-minute Date skew, SHA-256 Digest.
- **Addressing:** `public` → `to: [Public], cc: [followers]`; `unlisted` → `to: [followers], cc: [Public]`; `followers` → `to: [followers]` (no Public collection). `mentioned` and `private` posts are refused for ActivityPub delivery and recorded as `refused`.
- **Inbound activities:** `Create`/`Update`/`Delete` (Note), `Follow` (auto-accepted with an `Accept` reply), `Undo`, `Like`, `Announce`, `EmojiReact`, `Accept`/`Reject`. Inbound authors are attributed to the signed actor document; the signing key actor must equal the activity actor.
- **Outbound activities:** `Create`/`Delete` of native posts to remote ActivityPub followers, and `Accept` after a follow. Delivery failures are recorded with one retry.
- **Not yet:** outbound Follow/Like/Reply/Repost to external ActivityPub accounts (write adapter), shared inboxes, remote actor refresh, external account link proofs.

## 7. Limitations

- Delivery behavior depends on the remote server implementation.
- Emoji reactions are not part of core ActivityPub; servers without `EmojiReact` may drop them.
- Quote posts lack a single standard.
- Deletion is best-effort.
