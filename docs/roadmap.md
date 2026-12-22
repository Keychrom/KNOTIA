# KNOTIA Roadmap

This roadmap is a guide, not a promise. Each phase should leave KNOTIA runnable and self-hostable.

## v0.1 — Foundation (current)

- [x] Repository structure, docs and specifications
- [x] Protocol-agnostic domain model (accounts, linked identities, posts, reactions, follows, notifications, deliveries)
- [x] In-memory store
- [x] Adapter contract, capability declarations, registry
- [x] Capability Manager with privacy refusal
- [x] Identity Resolver (identifier parsing + remote profile fetch)
- [x] Object Mapper with provenance preservation
- [x] Activity Router (post, reply, like, react, repost, follow, delete)
- [x] REST API v1 + CORS + error codes
- [x] Adapter read support: ActivityPub (WebFinger + actor/note), AT Protocol (public AppView)
- [x] SvelteKit web client (unified timeline, composer, capabilities, linked identities)
- [x] TypeScript SDK
- [x] Demo seed for simulated federation data

## v0.2 — Native KNOTIA network

- [ ] PostgreSQL persistence (replace in-memory store)
- [ ] Authentication (passkeys / passwords), sessions
- [ ] KNP v0.1: instance discovery, server-to-server auth, post/reply/reaction delivery
- [ ] Delivery queue with retries and dead-letter visibility
- [ ] WebSocket streaming for timeline and notifications
- [ ] Account settings, profile editing, avatar upload (S3-compatible)
- [ ] Identity key management with client-held keys (no mandatory server custody)

## v0.3 — ActivityPub federation

- [ ] HTTP Signatures (draft-cavage) for signed requests
- [ ] Actor, WebFinger, inbox/outbox endpoints for KNOTIA instances
- [ ] Inbound activity processing (Create, Follow, Like, Announce, EmojiReact, Delete, Update)
- [ ] Outbound delivery to remote inboxes with retries
- [ ] Followers-only delivery and visibility mapping tests against Mastodon/Misskey
- [ ] Proof-of-ownership verification for linking ActivityPub accounts

## v0.4 — Nostr

- [ ] Relay pool and subscription management
- [ ] Fetch profiles/posts (kinds 0, 1, 6, 7, 3)
- [ ] Event signing with client-held keys / external signer (NIP-07 / NIP-46 style delegation)
- [ ] Publish notes, replies, reactions, reposts, contact lists
- [ ] NIP-05 identifier verification for identity linking

## v0.5 — AT Protocol

- [ ] OAuth / PDS session handling
- [ ] DID and handle verification for identity linking
- [ ] Publish posts, replies, likes, reposts as repository records
- [ ] Lexicon-aware adapter mapping and capability reporting
- [ ] Quote posts and embeds where supported

## v0.6 — Search, discovery, trust & safety

- [ ] Cross-protocol search (PostgreSQL FTS / OpenSearch)
- [ ] Unified notifications with per-protocol grouping
- [ ] Moderation tools (instance-level block lists, report handling)
- [ ] Rate limiting, abuse protection, audit logs

## Later

- [ ] Account migration
- [ ] Polls, quote posts, video
- [ ] Matrix integration (public rooms / communities / events)
- [ ] RSS / Atom timeline sources
- [ ] Custom protocol support via external adapter plugins
- [ ] Third-party clients using the SDK and public API
