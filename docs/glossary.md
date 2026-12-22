# Glossary

| Term | Meaning |
| --- | --- |
| **KNOTIA** | This platform: an independent, decentralized, interoperable social network. Name from "knot" + "network"; connecting independent networks. |
| **KNP (KNOTIA Network Protocol)** | KNOTIA's native instance-to-instance federation protocol. JSON over HTTPS with standard public-key signatures. |
| **Instance** | A single KNOTIA server hosting users, posts and federation endpoints. |
| **Native object** | An object created on KNOTIA (`source.protocol == "knotia"`). |
| **Remote object** | An object imported from an external protocol; keeps full provenance (`source`). |
| **Account** | A native KNOTIA identity. |
| **Linked identity** | An independent external identity (ActivityPub, Nostr, AT Protocol) associated with a KNOTIA account through proof of ownership. |
| **Handle** | Human-readable identifier of the form `@user@domain` for KNOTIA/ActivityPub. |
| **Canonical object ID** | KNOTIA's internal identifier for any object (native or remote). For remote objects it is derived deterministically from protocol + source object ID. |
| **Source object ID** | Identifier of the object in its original protocol (ActivityPub object IRI, Nostr event ID, AT URI). |
| **Provenance** | Metadata describing where an object came from: protocol, source IDs, instance, timestamps, signature reference. |
| **Unified Timeline** | A single timeline merging posts from all supported protocols. |
| **Visibility** | Audience of a post: `public`, `unlisted`, `followers`, `mentioned` (limited/direct), `private`. Ordered from broadest to narrowest. |
| **Privacy refusal** | Refusing to deliver a post/activity when the target protocol cannot represent the requested visibility (or narrower). |
| **Capability** | An operation an adapter declares it can perform (e.g. `fetch_post`, `reply`, `emoji_reaction`), with level `full`, `partial` or `unsupported`. |
| **CapabilitySet** | An adapter's full declaration: supported capabilities, representable visibilities, limitations/notes. |
| **Capability Manager** | Component that evaluates capability + visibility requests before routing an operation. |
| **Identity Resolver** | Component that parses identifiers and resolves remote profiles across protocols. |
| **Object Mapper** | Component that converts remote objects into the common model and builds external refs for outbound operations. |
| **Activity Router** | Component that routes user operations to local storage or the appropriate protocol adapter. |
| **Lossy conversion** | A conversion that drops information (e.g. emoji reaction → plain Like). Marked `lossy` and original data kept. |
| **Delegated interaction** | A local reaction/reply that was also delivered to an external network via an adapter. |
| **Adapter** | A Go package implementing `server/adapter.Adapter` for one external protocol. |
| **WebFinger** | Standard discovery protocol used by ActivityPub to map `acct:user@host` to an actor URL. |
| **PDS** | Personal Data Server in AT Protocol; hosts a user's repository. |
| **Relay (Nostr)** | A WebSocket server that stores and forwards Nostr events. |
