# Interoperability — ActivityPub Adapter

- Spec: `interoperability/activitypub`
- Protocol: ActivityPub (W3C), ActivityStreams 2.0
- Priority: 1
- Version: 0.3 (native actor surface, outbound interactions and media proxy implemented in v0.3)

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
- **Inbound reactions (v0.8.34):** `EmojiReact` (Akkoma/Pleroma) maps `content` / object `content` to an emoji reaction. Misskey's `Like` extension is supported: `_misskey_reaction` or `content` (other than empty/`+`) becomes an emoji reaction, and custom emoji shortcodes `:name:` resolve their image from `tag` (`type: Emoji`, `icon.url`) into `emoji_url`. Plain Likes without reaction content remain likes. `Undo` accepts an embedded `Like`/`EmojiReact`/`Announce` or a bare activity IRI and removes the matching reaction.
- **Outbound activities:** `Create`/`Delete` of native posts to remote ActivityPub followers, `Accept` after a follow, and interactions with external accounts: `Follow` (WebFinger handle resolution), `Create{Note}` replies with `inReplyTo`, `Like`, `EmojiReact` (content = emoji) and `Announce`, plus `Undo` wrapping the previously sent reaction activity when a like/reaction/repost is removed (v0.8.34). Delivery uses `endpoints.sharedInbox` when advertised (deduplicated per inbox), else the actor `inbox`; failures are recorded with one retry. Remote actor documents are cached for 10 minutes.
- **Identity proof (`http-get`):** linking an external ActivityPub account requires a 16+ character challenge string to appear in the actor document fetched from the claimed identity (for example in `summary`/bio or an attachment).
- **Media:** inbound Note `attachment` entries are stored with their original media type/description and rewritten to `GET /ap/media?url=<escaped remote URL>`. The proxy accepts only `http(s)` URLs, resolves and rejects loopback/private/link-local/multicast hosts, does not follow redirects, accepts only `image/*`, `video/*`, `audio/*`, and limits responses to 10 MiB. Outbound Notes include the post's attachments.
- **Polls and quotes (v0.9):** native polls are delivered as `Question` objects with `oneOf` (single choice) or `anyOf` (multiple choice), `endTime`, and per-option `replies.totalItems`; inbound `Question` objects are mapped to KNOTIA polls. Quote posts are emitted with the `quote` property (URI of the quoted object) and inbound `quote` values are resolved to the quoted post; ActivityPub implementations that use provider-specific quote fields remain interoperable as ordinary Notes.
- **Not yet:** real-world Mastodon/Misskey verification against live instances.

## 7. Limitations

- Delivery behavior depends on the remote server implementation.
- Emoji reactions are not part of core ActivityPub; servers without `EmojiReact` may drop them.
- Quote posts and polls lack a single universally deployed standard; interoperating servers may use different fields.
- Deletion is best-effort.
