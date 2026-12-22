# KNOTIA Core — Objects

- Spec: `core/objects`
- Version: 0.1 (draft)

## 1. Post

Native KNOTIA posts are KNOTIA objects; remote posts are stored with provenance.

```json
{
  "id": "urn:knotia:post:01…",
  "author": {
    "protocol": "knotia",
    "id": "urn:knotia:user:01…",
    "handle": "@suiren@social.example",
    "display_name": "Suiren",
    "local_account_id": "urn:knotia:user:01…"
  },
  "content": "Hello, Social Web!",
  "visibility": "public",
  "created_at": "2026-12-22T12:00:00Z",
  "in_reply_to": null,
  "attachments": [],
  "tags": [],
  "source": {
    "protocol": "knotia",
    "canonical_object_id": "urn:knotia:post:01…",
    "source_object_id": "urn:knotia:post:01…",
    "source_author_id": "urn:knotia:user:01…",
    "source_instance": "social.example",
    "original_timestamp": "2026-12-22T12:00:00Z",
    "received_timestamp": "2026-12-22T12:00:00Z"
  }
}
```

### 1.1 Fields

| Field | v0.1 | Notes |
| --- | --- | --- |
| Text post | yes | |
| Image attachments | yes (data model; upload later) | |
| Video | future | |
| Reply (`in_reply_to`) | yes | Canonical post ID of parent |
| Quote post (`quoted_post_id`) | future | |
| Repost | interaction record | |
| Like / Emoji reaction | interaction record | |
| Poll | future | |
| Hashtag / Mentions | yes | `tags`, `mentions` |
| Thread | reply chains | |
| Content warning | yes | |

## 2. Provenance

Every object carries `source`:

| Field | Description |
| --- | --- |
| `protocol` | Origin protocol (`knotia`, `activitypub`, `nostr`, `atproto`, …) |
| `canonical_object_id` | KNOTIA identifier of the object |
| `source_object_id` | Identifier in the source protocol (object IRI, event ID, AT URI) |
| `source_author_id` | Author identifier in the source protocol |
| `source_instance` | Origin instance / relay / PDS |
| `original_timestamp` | Timestamp assigned by the source |
| `received_timestamp` | Timestamp KNOTIA ingested the object |
| `signature_reference` | Reference to the source signature (e.g. HTTP Signature, Nostr sig, CID) |

Rules:

1. KNOTIA must not rewrite an external post into a native-looking object.
2. For remote objects, `canonical_object_id` is derived deterministically from `(protocol, source_object_id)`.
3. The raw original payload is retained internally for verification and re-mapping.

## 3. Visibility

| Value | Meaning |
| --- | --- |
| `public` | Public post |
| `unlisted` | Public, excluded from public timelines |
| `followers` | Followers only |
| `mentioned` | Limited to mentioned recipients |
| `private` | Private / direct |

Ordering: `public < unlisted < followers < mentioned < private`.

**Privacy rule:** an object may be delivered to a target protocol only if that protocol's capability set includes the object's effective visibility (or a narrower one it can express). Otherwise delivery is refused. Replies must use an effective visibility not broader than the parent post's visibility.
