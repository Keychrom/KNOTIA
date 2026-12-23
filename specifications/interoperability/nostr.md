# Interoperability — Nostr Adapter

- Spec: `interoperability/nostr`
- Protocol: Nostr (NIPs)
- Priority: 1
- Version: 0.4 (relay reads, client-signed publishing and proofs implemented in v0.4)

## 1. Scope

Connect KNOTIA with Nostr relays while keeping public-key identity primary.

| Operation | Target support | v0.1 |
| --- | --- | --- |
| Profile fetch | full (kind 0) | planned (relay pool) |
| Post fetch | full (kind 1) | planned |
| Publish | full (kind 1) | planned |
| Reply | full (kind 1 with `e` tag) | planned |
| Follow | partial (kind 3 contact list) | planned |
| Like | full (kind 7, `+`) | planned |
| Emoji reaction | partial (kind 7 with emoji content) | planned |
| Repost | full (kind 6) | planned |
| Quote | partial (kind 1 with `q` tag) | planned |
| Delete | partial (kind 5; relays may ignore) | planned |
| Search | unsupported | — |

**Supported visibilities:** `public` only. `unlisted`, `followers`, `mentioned`, `private` are refused by the privacy rule.

## 2. Identity

- Public identifier: bech32 `npub1…` (32-byte x-only secp256k1 public key).
- Optional NIP-05 identifier (`user@domain`) for linking.
- **Key custody:** KNOTIA must not require users to hand over `nsec` private keys. Signing uses a client-side signer or external signer flow. Event signatures are Schnorr (BIP-340).

## 3. Event Mapping

| Nostr | KNOTIA |
| --- | --- |
| kind 0 metadata | Profile (`display_name`, `about`, `picture`) |
| kind 1 text note | Post |
| kind 1 with `e` tag (root/reply) | Reply (`in_reply_to`) |
| kind 6 repost | Reaction `repost` |
| kind 7 `+` / empty | Reaction `like` |
| kind 7 other content | Reaction `emoji` (NIP-30 `emoji` tag URL → `emoji_url`) |
| kind 5 deletion request | Delete (best-effort) |
| kind 3 contact list | Follow set |

Created timestamp (`created_at`) maps to `original_timestamp`; event `id` is `source_object_id`; event `sig` is `signature_reference`; relay host is `source_instance`.

## 4. Relay Handling

- A relay pool manages WebSocket connections to multiple relays.
- Reads use `REQ` subscriptions with filters; writes use `EVENT`.
- Relay-specific policies (write allowlists, paid relays, deletion honoring) are surfaced as partial support, not assumed.

## 5. NIP Coverage (initial target)

NIP-01 (events), NIP-02 (contact list), NIP-07 / NIP-46 (signer integration), NIP-10 (reply tags), NIP-19 (bech32 identifiers), NIP-23 (long-form, later), NIP-25 (reactions), NIP-65 (relay lists).

## 5.1 Implementation (v0.4)

- **Relay pool:** `adapters/nostr` uses `go-nostr`'s SimplePool with relays from `KNOTIA_NOSTR_RELAYS` (default: `wss://relay.damus.io`, `wss://nos.lol`, `wss://relay.nostr.band`).
- **Reads:** kind 0 metadata (name, display_name, about, picture, nip05) for profiles; kind 1 notes for posts (NIP-10 `e` tag reply target, `t` hashtags, `p` mentions). Identifiers accept `npub1…`, `nprofile1…`, 64-char hex, NIP-05 `user@domain`, and `note1…` / `nevent1…` event IDs.
- **Client-signed publishing:** `POST /api/v1/nostr/events` (authenticated) takes a signed Nostr event JSON (kind 1 notes/replies, kind 6 reposts, kind 7 reactions, kind 3 contact lists, kind 5 deletions). The server verifies the event ID and Schnorr signature, checks that `pubkey` matches a **verified linked Nostr identity of the current account**, broadcasts to the relay pool, and returns `{event_id, pubkey, accepted_relays, total_relays}`. The server never stores or requests `nsec`; adapter write methods that would require server-side signing return 501.
- **Ownership proof (`nostr-signature`):** `proof.Signature` is a signed kind 22242 event (JSON) whose `content` equals `proof.Challenge` (16+ characters), whose `pubkey` matches the identifier (npub/nprofile/hex or NIP-05 target), and whose `created_at` is within ±10 minutes. NIP-05 lookups fetch `https://<domain>/.well-known/nostr.json?name=<user>`.
- **Web UI (v0.4):** Settings → Nostr 署名鍵 lets users use a NIP-07 extension or import/generate a browser-stored nsec (localStorage only; never uploaded). Linking signs a kind 22242 challenge event and submits it as the `nostr-signature` proof. Public posts and replies to Nostr notes are additionally signed as kind 1 events (with `t` and NIP-10 `e` tags) and broadcast through the API.
- **Sync service (`server/nostr`, v0.4, expanded v0.8.11):** on startup and every 60 seconds, the service ingests recent public kind 1 notes from the configured relay pool even when no Nostr identity is linked (24h initial lookback, incremental `since` cursor, up to 50 notes per pass, 60s sync timeout). Relay queries run in parallel with a 7-second per-relay timeout so one slow or unreachable relay does not block the others; kind 0 profiles for a batch of authors are fetched together and cached for that pass. Obvious encrypted JSON payloads and single-token Base64 blobs that appear as kind 1 spam are skipped. In addition, for each account with a verified linked Nostr identity, it reads the latest kind 3 contact list, fetches recent kind 1 notes from followed authors (24h initial lookback, incremental `since` afterwards), stores them via the Object Mapper with provenance, and refreshes kind 7 reactions and kind 6 reposts for up to 30 recent cached Nostr notes. `+`/empty/❤ reactions map to Like; other kind 7 content maps to an emoji reaction; duplicates are ignored by event ID.
- **Client-signed interactions (Web UI, v0.4):** reactions (`kind 7`, `+` or emoji), reposts (`kind 6`) and replies (`kind 1` with NIP-10 `e`/`p` tags) on remote Nostr posts are signed in the browser and broadcast via `POST /api/v1/nostr/events`; the timeline updates optimistically and the sync service reconciles engagement on the next pass.
- **NIP-46 remote signer:** Settings accepts a `bunker://` URL or NIP-05 identifier; the browser uses `nostr-tools` BunkerSigner with a locally generated client key (stored only in localStorage) for `connect` / `get_public_key` / `sign_event`, and treats it as another signing backend alongside NIP-07 and the browser-held nsec.
- **Deletion (v0.8.29):** deleting a native post sends NIP-09 kind 5 deletion
  events. Bridge-signed notes are deleted server-side with a kind 5 event
  signed by the bridge key (`e` tags + `k=1`); personal-key notes are deleted
  from the browser by signing a kind 5 event with the user's Nostr signer and
  publishing it via `POST /api/v1/nostr/events`. Relay deletion is advisory and
  may be ignored by some relays.
- **Instance bridge (v0.8.22):** users can publish public text notes without
  configuring a personal Nostr key. `main` loads or auto-generates an
  operator-level bridge key in `KNOTIA_NOSTR_BRIDGE_KEY_FILE` (default
  `var/nostr-bridge-key.json`, 0600) and installs it in the adapter memory.
  `POST /api/v1/nostr/bridge/post` (authenticated) signs a kind 1 note with
  this bridge key, adds `["client","knotia"]`, `["knotia", <account handle>]`
  and `t` hashtag tags, appends a provenance suffix
  `

— <display name> (<handle>) via KNOTIA`, and broadcasts to the relay
  pool. Content is limited to 32 KiB (including attribution); rich content
  (media, polls, quotes) and non-public posts are rejected for the bridge.
  Personal NIP-07/NIP-46/browser keys still sign as the user when configured.
  `GET /api/v1/bridges` reports the bridge npub and configured status. The
  bridge key is an instance credential (like the KNP instance key), not a
  user key; user private keys are never stored server-side.
- **Not yet:** manual verification against live relays and a real NIP-46 bunker.

## 6. Limitations

- Nostr has no native follower-only visibility; KNOTIA refuses to send non-public posts to Nostr.
- Relays are untrusted transport; deletion cannot be guaranteed.
- Bridge posts are signed by the instance bridge key (with `via KNOTIA`
  attribution in content), not by a per-user Nostr identity. Some relays
  enforce their own event size/policy limits; bridge content is capped at
  32 KiB and the result reports accepted/total relays.

## 8. Reaction display and toggling (v0.8.34)

- The sync service refreshes kind 7 reactions and kind 6 reposts for the newest
  cached Nostr notes during both global sync and per-account sync. Reactions
  authored by a local account's verified linked pubkey are attributed to the
  `knotia` platform; other authors are attributed to `nostr`.
- Client-signed kind 7 reactions and kind 6 reposts published through
  `POST /api/v1/nostr/events` are mirrored into the local store immediately so
  viewer state (`viewer_liked`, `viewer_emojis`, `viewer_like_event_id`,
  `viewer_emoji_event_ids`) and counts update without waiting for the next
  relay sync.
- Toggling off a reaction signs a NIP-09 kind 5 deletion event in the browser
  targeting the original reaction event ID (`e` tag with `k` tag `7`/`6`); the
  API applies the deletion to the local store when the event is accepted by
  the relays.
