# Interoperability — ActivityPub Adapter

- Spec: `interoperability/activitypub`
- Protocol: ActivityPub (W3C), ActivityStreams 2.0
- Priority: 1
- Version: 0.1 (draft)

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

## 6. Limitations

- Delivery behavior depends on the remote server implementation.
- Emoji reactions are not part of core ActivityPub; servers without `EmojiReact` may drop them.
- Quote posts lack a single standard.
- Deletion is best-effort.
