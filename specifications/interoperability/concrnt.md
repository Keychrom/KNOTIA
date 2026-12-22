# Interoperability — Concrnt Adapter

- Spec: `interoperability/concrnt`
- Protocol: Concrnt (CIP-0..CIP-16, https://square.concrnt.net/protocol/)
- Version: 0.1 (read-only)

## 1. Purpose

Connect KNOTIA to Concrnt servers for public reads and community timeline
ingestion. Concrnt identities and documents are signed with client-held
secp256k1 keys; KNOTIA does not hold Concrnt private keys, so this adapter is
read-only.

## 2. Discovery and resolution

- Configured servers are base URLs such as `https://ariake.concrnt.net`
  (admin-managed `concrnt` relays or `KNOTIA_CONCRNT_SERVERS`, default
  `https://ariake.concrnt.net`).
- Server discovery: `GET <server>/.well-known/concrnt` (version `2.x`) provides
  `domain`, `csid`, `layer` and an `endpoints` map. KNOTIA uses:
  - `net.concrnt.core.resolve` — resolve CCKV/CCFS documents
  - `net.concrnt.core.query` — community discovery
  - `net.concrnt.world.timeline.recent` — recent timeline entries
- CCID owners (`con1…`) are resolved to their home server through the entity
  document (`cckv://<ccid>` → `value.domain`); documents are fetched from the
  home server and fall back to configured servers. Discovery and entity
  results are cached for 10 minutes.
- Identifiers accepted by the Identity Resolver: `concrnt:<ccid>`, bare CCIDs
  (`con1…`), `cckv://…` / `ccfs://…` URIs and `cckv://` profile URIs.

## 3. Profiles

`FetchProfile` resolves:

1. Entity document `cckv://<ccid>` for the home domain and optional alias.
2. Profile document `cckv://<ccid>/concrnt.world/profiles/main`
   (`https://schema.concrnt.world/p/main.json`):
   `username` → display name, `description` → bio, `avatar` → avatar URL.

If the profile document is missing, the entity is used with the CCID as display
name. The handle is `@<alias>` when an alias exists, otherwise
`@<username>@<home-domain>` or `@<ccid>`.

## 4. Posts

`FetchPost` maps signed Concrnt message documents:

| Schema | Mapping |
| --- | --- |
| `m/plaintext.json`, `m/markdown.json`, `m/gfm.json`, `m/mfm.json` | `value.body` → content |
| `m/media.json` | `body` + `medias[]` → attachments (`mediaURL`, `mediaType`, `altText`) |
| `m/reply.json` | `body` + `targetURI` → `in_reply_to` |
| `m/reroute.json` | `body` + `targetURI` → `quoted_post_id` |

- Hashtags `#tag` in the body become hashtag tags.
- Author comes from `document.author` + profile lookup, with
  `profileOverride` username/avatar applied when present.
- `createdAt` maps to the original timestamp; the proof signature (or
  document reference) is stored as `signature_reference`.
- Non-message documents (for example community or reference records) return
  `ErrNotFound` and are skipped by ingestion.
- Concrnt policies can restrict reads; KNOTIA only ingests documents returned
  anonymously as public.

## 5. Community timeline ingestion

`server/concrnt` runs at startup and every 60 seconds:

1. For each enabled server, query `parent=cckv://<domain>/concrnt.world/communities`
   with `limit=50` for community timeline documents
   (`https://schema.concrnt.world/t/community.json`).
2. For up to 20 communities, call `net.concrnt.world.timeline.recent` with
   `limit=8` to get recent post CCKV URIs.
3. Fetch unseen posts through the adapter, map them with the Object Mapper and
   store them with protocol `concrnt` (up to 30 new posts per server per
   cycle). Reply notifications are created when a new post replies to a local
   post.
4. The remote cache is pruned to the newest 500 Concrnt posts
   (`PruneProtocolPosts`); local posts are never pruned.

## 6. Capabilities and limitations

- `fetch_profile` and `fetch_post`: full (public data).
- `publish`, `reply`, `follow`, `like`, `emoji_reaction`, `repost`, `quote`,
  `edit`, `delete`, `search`, `poll`: unsupported. Concrnt writes require
  client-held secp256k1 identity keys and signed document commits.
- Supported visibility: `public` only.
