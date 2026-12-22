# Interoperability — Adapter Interface

- Spec: `interoperability/adapter-interface`
- Version: 0.1

## 1. Purpose

Every external protocol is integrated as an adapter. The core and the interoperability layer depend only on this contract, never on protocol-specific code.

Go package: `github.com/knotia-project/knotia/server/adapter`.

```go
type Adapter interface {
    Protocol() model.Protocol
    Capabilities(ctx context.Context) (CapabilitySet, error)

    FetchProfile(ctx context.Context, identifier string) (*RemoteProfile, error)
    FetchPost(ctx context.Context, objectID string) (*RemotePost, error)

    Publish(ctx context.Context, req PublishRequest) (*DeliveryResult, error)
    Follow(ctx context.Context, req FollowRequest) (*DeliveryResult, error)
    Like(ctx context.Context, req LikeRequest) (*DeliveryResult, error)
    React(ctx context.Context, req ReactRequest) (*DeliveryResult, error)
    Repost(ctx context.Context, req RepostRequest) (*DeliveryResult, error)
    Delete(ctx context.Context, req DeleteRequest) (*DeliveryResult, error)
}
```

Optional interfaces (checked with type assertions):

```go
// ProofVerifier verifies ownership of an external identity for account linking.
type ProofVerifier interface {
    VerifyOwnership(ctx context.Context, identifier string, proof model.Proof) error
}
```

## 2. Capabilities

```go
type SupportLevel string
const (
    SupportFull        SupportLevel = "full"
    SupportPartial     SupportLevel = "partial"
    SupportUnsupported SupportLevel = "unsupported"
)

type CapabilitySet struct {
    Protocol     model.Protocol
    Supports     map[Capability]SupportLevel
    Visibilities []model.Visibility
    Notes        map[Capability]string
}
```

Capabilities:

| Capability | Meaning |
| --- | --- |
| `fetch_profile` | Resolve a profile |
| `fetch_post` | Fetch a post object |
| `publish` | Publish a new post |
| `reply` | Reply to an existing post |
| `follow` | Follow a remote actor |
| `like` | Send a like |
| `emoji_reaction` | Send an emoji reaction |
| `repost` | Repost / announce / boost |
| `quote` | Quote post |
| `edit` | Edit an existing post |
| `delete` | Delete a post |
| `search` | Remote search |
| `poll` | Polls |

Rules:

1. Missing capability entries are treated as `unsupported`.
2. `partial` means supported with limitations; `Notes[capability]` explains them.
3. `Visibilities` lists only visibilities the protocol can faithfully represent. A missing visibility leads to refusal, never to widening.
4. Capabilities describe the adapter's target support; server-level variation (e.g. Mastodon instances without EmojiReact) is reported via notes and, in future, a Capability Registry.

## 3. Common Request/Result Types

- `ExternalRef{protocol, identifier, instance}` — reference to a remote actor or object.
- `RemoteProfile{protocol, id, handle, display_name, bio, avatar_url, raw}`.
- `RemotePost{protocol, object_id, author, content, visibility, created_at, in_reply_to, attachments, tags, raw, signature_reference}`.
- `PublishRequest{actor, content, visibility, in_reply_to, quoted, attachments, tags, mentions, idempotency_key}` — replies use `Publish` with `in_reply_to`.
- `DeliveryResult{protocol, object_id, delivered, partial, note, raw}`.

## 4. Errors

Adapters return wrapped sentinel errors so the API can map them:

| Error | API status | Code |
| --- | --- | --- |
| `ErrCapabilityUnsupported` | 422 | `capability_unsupported` |
| `ErrVisibilityUnsupported` | 422 | `privacy_restricted` |
| `ErrNotFound` | 404 | `not_found` |
| `ErrUnauthorized` | 502/401 | `adapter_unauthorized` |
| `ErrNotImplemented` | 501 | `not_implemented` |

## 5. Adding a New Protocol

1. Create `adapters/<protocol>/` implementing `Adapter`.
2. Declare capabilities and visibilities honestly; add notes for limitations.
3. Register the adapter in `server/cmd/knotia/main.go`.
4. Add a spec under `specifications/interoperability/<protocol>.md`.
5. Add tests with a fake transport; never require live network access in tests.
