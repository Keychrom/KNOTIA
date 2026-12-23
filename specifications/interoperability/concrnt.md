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
- **Community metadata (v0.8.15):** documents whose `distributes` includes a
  community timeline (`…/concrnt.world/communities/…`) are enriched with that
  community's document (`name`, `shortname`, `description`, `banner`, `icon`,
  `server`) and stored on the post as `community`.

## 5. Community timeline ingestion

`server/concrnt` runs at startup and every 60 seconds:

1. For each enabled server, query `parent=cckv://<domain>/concrnt.world/communities`
   both `order=desc` and `order=asc` (`limit=100` each) for community timeline
   documents (`https://schema.concrnt.world/t/community.json`), merging them.
   This includes long-standing communities such as **arrival lounge**
   (`cckv://ariake.concrnt.net/concrnt.world/communities/tar69vv26r5s4wk0r067v20bvyw`).
2. Call `net.concrnt.world.timeline.recent` for the discovered community URIs
   in batches (25 URIs, limit 24 each), merge entries by timestamp and take the
   newest items.
3. Fetch unseen posts through the adapter, map them with the Object Mapper and
   store them with protocol `concrnt` (up to 50 new posts per server per
   cycle). Reply notifications are created when a new post replies to a local
   post.
4. The remote cache is pruned to the newest 500 Concrnt posts
   (`PruneProtocolPosts`); local posts are never pruned.

## 6. Communities and posting (v0.8.15)

- `GET /api/v1/concrnt/communities` returns public communities discovered on
  the configured servers with metadata and server name.
- `GET /api/v1/timeline?protocol=concrnt&community=<CCKV URI>` filters the
  stored timeline to one community.
- The Web UI Concrnt view lists communities (arrival lounge prioritized and
  searchable), shows community details and posts, and lets the user choose a
  posting target community; the community composer posts to the viewed
  community.
- Concrnt identity setup lives in **Settings → 連携・Identity → Concrnt**
  (v0.8.16, credentials expanded in v0.8.17) and is stored only in browser
  `localStorage`. Accepted credential formats:
  - **CIP-13 subkey session token** from Concrnt clients:
    `concrnt-subkey <subkey-hex> <account-ccid>@<domain> -` (v1 legacy prefix
    `concurrent-subkey` is also accepted). The CCID in the token is the
    **account (master) CCID** and is used as the document `author`; the browser
    derives the CKID (bech32 `cck` from the subkey public key, same
    RIPEMD160(SHA256(compressed pubkey)) derivation as CCID) and signs with
    proof type `concrnt-ecrecover-subkey` plus
    `key: cckv://<account-ccid>/keys/<ckid>` (the Enact document registered by
    the user's Concrnt client). This is the recommended credential.
  - **Master recovery phrase**: 12/24-word BIP39 mnemonic (English or
    Japanese, NFKD-normalized) derived with the Cosmos HD path
    `m/44'/118'/0'/0/0`; signs with `concrnt-ecrecover-direct`.
  - **Legacy master private key**: 64-hex secp256k1 key; signs with
    `concrnt-ecrecover-direct`.
  - ActivityPub/Bluesky bridge operator Private Keys are for dedicated bridge
    accounts and are not user login credentials.
  - The settings card shows the key type, account CCID, CKID/domain (for
    subkeys), proof type and a local signature self-test (sign + public-key
    recovery) so the user can confirm the key is usable; it also shows the
    selected posting community with a button that opens the Concrnt page.
  - Saved state is tracked separately from the input draft (v0.8.24): a valid
    pasted key shows a preview and an explicit 「Concrnt キーを保存」 button
    until it is persisted to `localStorage`; leaving the input (blur) also
    saves a valid key automatically, and the configured view is shown only
    when a stored valid key exists. This fixes keys disappearing after reload
    when the form was replaced by the configured view before saving.
- When a Concrnt key and target community are configured, Concrnt appears as an
  enabled destination in the home composer's multi-select 「投稿先」 control.
  Selecting it posts public text to the community using the client-side
  signing flow; selecting Concrnt alone does not create a native KNOTIA post or
  trigger ActivityPub delivery, and each destination reports its own result
  (including the Concrnt CDID) in the composer's 投稿結果 list.
- **Deletion (v0.8.29):** the browser signs a Concrnt delete document
  (`kind: delete`, `schema: https://schema.concrnt.net/delete.json`,
  `value: cckv://<author>/...`) with the user's Concrnt key and submits it
  through the same commit endpoint. KNOTIA validates that the target belongs to
  the document author before forwarding; after the Concrnt server accepts it,
  the locally ingested copy is soft-deleted from KNOTIA timelines.
- `POST /api/v1/concrnt/commit` (authenticated) forwards a client-signed
  document to the author's home server and, after the Concrnt server accepts
  it, immediately maps the committed document into the local KNOTIA store
  (`protocol: concrnt`, community from `distributes`) so it appears in the
  home timeline and Concrnt community view without waiting for the periodic
  ingestion cycle. The response includes `post` when local ingestion succeeds;
  ingestion is idempotent and deduplicated by canonical object ID with the
  background sync. The Concrnt page reloads the community immediately after a
  successful commit. The browser builds a `kind: record`
  markdown message with a time-based CDID key and `distributes` containing
  the author's home timeline and the target community URI, signs the exact
  document JSON with Keccak256 + secp256k1 ECDSA (65-byte `r,s,v` hex), and
  submits it; the Concrnt server verifies the signature/Enact document and
  community write policy. The API validates the envelope shape, author CCID,
  allowed proof types (`concrnt-ecrecover-direct`, or
  `concrnt-ecrecover-subkey` with the author's `cckv://<ccid>/keys/…` Enact
  URI), allowed message schemas, posting key prefix and distributes list
  before forwarding.
- Community association/reaction/follow writes are not yet implemented.

## 7. Capabilities and limitations

- `fetch_profile` and `fetch_post`: full (public data).
- `publish`: client-signed community markdown/plaintext/media/reply/reroute
  commits via `POST /api/v1/concrnt/commit` (browser signing only).
- `follow`, `like`, `emoji_reaction`, `repost`, `quote`, `edit`, `delete`,
  `search`, `poll`: unsupported adapter write methods. Inbound likes and emoji
  reactions are read and displayed through associations (v0.8.34).
- Supported visibility: `public` only.
