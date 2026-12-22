# Interoperability — Nostr Adapter

- Spec: `interoperability/nostr`
- Protocol: Nostr (NIPs)
- Priority: 1
- Version: 0.1 (draft)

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
| kind 7 other content | Reaction `emoji` |
| kind 5 deletion request | Delete (best-effort) |
| kind 3 contact list | Follow set |

Created timestamp (`created_at`) maps to `original_timestamp`; event `id` is `source_object_id`; event `sig` is `signature_reference`; relay host is `source_instance`.

## 4. Relay Handling

- A relay pool manages WebSocket connections to multiple relays.
- Reads use `REQ` subscriptions with filters; writes use `EVENT`.
- Relay-specific policies (write allowlists, paid relays, deletion honoring) are surfaced as partial support, not assumed.

## 5. NIP Coverage (initial target)

NIP-01 (events), NIP-02 (contact list), NIP-07 / NIP-46 (signer integration), NIP-10 (reply tags), NIP-19 (bech32 identifiers), NIP-23 (long-form, later), NIP-25 (reactions), NIP-65 (relay lists).

## 6. Limitations

- Nostr has no native follower-only visibility; KNOTIA refuses to send non-public posts to Nostr.
- Relays are untrusted transport; deletion cannot be guaranteed.
