# Interoperability — AT Protocol Adapter

- Spec: `interoperability/atproto`
- Protocol: AT Protocol (Bluesky, PDS, Lexicon)
- Priority: 2
- Version: 0.1 (draft)

## 1. Scope

Connect KNOTIA with AT Protocol services (Bluesky and other PDS/AppView implementations).

| Operation | Target support | v0.1 |
| --- | --- | --- |
| Profile fetch | full | public AppView `app.bsky.actor.getProfile` |
| Post fetch | full | public AppView `app.bsky.feed.getPosts` |
| Publish | full (requires session) | planned |
| Reply | full | planned |
| Follow | full | planned |
| Like | full | planned |
| Emoji reaction | unsupported (not native) | refused |
| Repost | full | planned |
| Quote | partial | planned (embed records) |
| Delete | full (record delete) | planned |
| Search | partial | later |

**Supported visibilities:** `public` only. AT Protocol repositories are public; non-public posts are refused rather than widened.

## 2. Identity

- Repository identifier: DID (`did:plc:…`, `did:web:…`).
- Human handle: `user.bsky.social` (or custom domain).
- Linking requires DID/handle verification (`atproto-did` proof method).
- Bsky handles omit the `@` in KNOTIA representations; explicit prefix `atproto:` avoids ambiguity with ActivityPub handles.

## 3. Record Mapping

| AT Protocol | KNOTIA |
| --- | --- |
| `app.bsky.actor.profile` | Profile (`displayName`, `description`, `avatar`) |
| `app.bsky.feed.post` | Post (`text`, `createdAt`) |
| post `reply.parent.uri` | `in_reply_to` |
| post facets (links, mentions, tags) | `tags`, `mentions`, links |
| `app.bsky.feed.like` | Reaction `like` |
| `app.bsky.feed.repost` | Reaction `repost` |
| `app.bsky.graph.follow` | Follow |

- AT URI (`at://did/app.bsky.feed.post/rkey`) is `source_object_id`; CID is `signature_reference`.
- `createdAt` maps to `original_timestamp`.

## 4. Lexicon Awareness

- Mapping is driven by NSID/record type.
- Unknown record types are preserved raw and not surfaced as posts.
- Adapter capabilities are declared explicitly; Lexicon extensions do not implicitly widen supported operations.

## 5. Writes (planned)

- Authentication via OAuth / PDS session.
- `com.atproto.repo.createRecord` / `deleteRecord` / `putRecord`.
- Replies, likes, reposts and follows written as repository records.

## 6. Limitations

- No native emoji reactions; emoji reactions are refused (no like fallback is attempted for AT Protocol in target capabilities unless explicitly enabled — conversion rules are decided by the Capability Manager, not the adapter).
- Non-public posts cannot be represented.
