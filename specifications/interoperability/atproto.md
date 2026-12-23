# Interoperability — AT Protocol Adapter

- Spec: `interoperability/atproto`
- Protocol: AT Protocol (Bluesky, PDS, Lexicon)
- Priority: 2
- Version: 0.5 (reads, identity proofs, PDS sessions and repository writes implemented in v0.5)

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

## 5.1 Implementation (v0.5)

- **Identity proof (`atproto-did`):** an identifier (handle or DID) is linked only when the handle resolves to a DID via `com.atproto.identity.resolveHandle`, the DID document (PLC directory or `did:web`) lists the handle in `alsoKnownAs`, and the handle resolves back to the same DID.
- **PDS sessions:** `POST /api/v1/atproto/session` (authenticated) accepts `{identifier, app_password}`, resolves the PDS from the DID document `#atproto_pds` service, calls `com.atproto.server.createSession`, keeps `accessJwt`/`refreshJwt` in memory only (never returned or persisted), and is accepted only if the resulting DID/handle matches a verified linked AT Protocol identity. A `401` triggers `com.atproto.server.refreshSession` and one retry.
- **Repository writes:** posts → `app.bsky.feed.post` (`text`, `createdAt`, hashtag `facets`, `reply.root/parent`, `embed.record` quotes); likes → `app.bsky.feed.like`; reposts → `app.bsky.feed.repost`; follows → `app.bsky.graph.follow`; deletes → `com.atproto.repo.deleteRecord`. Non-public visibilities and emoji reactions are refused. Post text is validated against AT Protocol/Bluesky limits: at most **300 graphemes** and **3000 UTF-8 bytes**; attachments are rejected by this text-only adapter.
- **Inbound mapping:** posts via `app.bsky.feed.getPosts` including `facets` (hashtag/mention) and `embed.record` quote references.
- **Jetstream ingestion (`server/atproto`, v0.8.11):** a background service connects to a Jetstream WebSocket endpoint (default `wss://jetstream2.us-east.bsky.network/subscribe`, overridable via admin `ws://` / `wss://` AT Protocol relays or `KNOTIA_ATPROTO_JETSTREAM`) filtered to `wantedCollections=app.bsky.feed.post&format=json`. Each cycle reads a bounded window/batch, maps `create` records into KNOTIA posts (text, `facets` hashtags/mentions, reply parent, `embed.record` / record-with-media quotes, `createdAt`, CID) and refreshes cached posts for `update` records. Author profiles are resolved through the configured AppView and cached for 10 minutes with a DID fallback. Reply notifications are created when the parent is a local post. The cached remote AT Protocol timeline is pruned to the newest 500 posts (local KNOTIA posts are never pruned).
- **Web UI (v0.5):** Settings → AT Protocol card lets users link a handle/DID (public bidirectional verification) and create an app-password PDS session. After the session exists, public posts cross-post to Bluesky and replies/likes/reposts on Bluesky posts are written through the PDS.
- **Instance bridge (v0.8.22):** operators can configure one shared Bluesky
  account with `atproto_bridge_identifier` + `atproto_bridge_app_password`
  (env `KNOTIA_ATPROTO_BRIDGE_IDENTIFIER` / `KNOTIA_ATPROTO_BRIDGE_APP_PASSWORD`,
  runtime admin settings). The adapter lazily logs it into its PDS (session
  stays in memory; the app password comes from settings/env only). When a
  local user has no verified linked AT Protocol identity, the activity router
  publishes their public text posts through this bridge (explicit `targets:
  ["atproto"]` or legacy posts when configured). The bridge text appends
  `

— <display> (<handle>) via KNOTIA`; if the result would exceed 300
  graphemes or 3000 bytes, the content is truncated at grapheme boundaries
  with `…` and the delivery note reports the truncation. Media, polls and
  quotes are refused for the bridge with a clear reason. Users with a linked
  identity and PDS session continue to post as themselves.
- **Bridge status:** `GET /api/v1/bridges` reports `atproto.configured` and
  the bridge handle/identifier without exposing credentials.
- **Not yet:** full OAuth (DPoP/PKCE) flow, record replacement/editing,
  media uploads, and per-user image/video embeds through the bridge.

## 6. Limitations

- No native emoji reactions; emoji reactions are refused (no like fallback is attempted for AT Protocol in target capabilities unless explicitly enabled — conversion rules are decided by the Capability Manager, not the adapter).
- Non-public posts cannot be represented.
- The instance bridge requires an operator-provided Bluesky account/app
  password; there is no way to publish to Bluesky without an account. Bridge
  posts are attributed to the bridge account with a `via KNOTIA` suffix and
  are text-only. Overlong text is truncated to respect the 300-grapheme /
  3000-byte limit.
