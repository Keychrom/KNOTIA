# KNOTIA Core — Accounts

- Spec: `core/accounts`
- Version: 0.1 (draft)

## 1. Account

| Field | Design |
| --- | --- |
| Username | User-chosen; unique per instance (case-insensitive) |
| Handle | `@username@<instance-domain>` |
| Internal ID | URN with UUID, e.g. `urn:knotia:user:…` |
| Public Identity | Optional public key (Ed25519) |
| Authentication | Passkeys / passwords (planned) |
| Account Linking | Proof of ownership (see §4) |
| Account Migration | Planned; domain handle + public key identity support it |
| Profile | Display name, bio, avatar, links |

## 2. Creation

`POST /api/v1/accounts`

```json
{
  "username": "suiren",
  "display_name": "Suiren",
  "bio": "Hello, Social Web!",
  "avatar_url": "https://…"
}
```

- Username: `^[a-zA-Z0-9_][a-zA-Z0-9_.-]{1,29}$`.
- Created account includes `id`, `handle`, timestamps and empty `linked_identities`.

## 3. Linked Identities

| Field | Meaning |
| --- | --- |
| `id` | URN of the link record |
| `account_id` | Owning KNOTIA account |
| `protocol` | `activitypub`, `nostr`, `atproto`, … |
| `identifier` | Protocol-specific identifier (handle, npub, DID) |
| `display_handle` | Human-friendly rendering |
| `instance` | Remote instance/relay/PDS host (if known) |
| `proof` | `{method, challenge, signature}` |
| `verified` | True only after successful proof verification |
| `verified_at` | Timestamp of verification |

### 3.1 Rules

1. A remote identity may be linked to at most one KNOTIA account at a time.
2. Linking is only stored as verified when a proof verifier succeeds.
3. Removing a link does not delete or modify the external account.
4. Outbound cross-protocol actions are only performed for **verified** linked identities of the acting account.

## 4. Account Linking Flow (target)

1. Client requests a challenge for `{protocol, identifier}`.
2. User publishes or signs the challenge using the external identity.
3. Server verifies via the adapter's proof verifier.
4. On success, a verified `LinkedIdentity` is stored and the user is notified.

## 5. Account Migration (future)

Migration relies on:
- domain-based handle transferable with DNS control,
- public-key identity that persists across instances,
- signed migration statements published by the old and new instances.
