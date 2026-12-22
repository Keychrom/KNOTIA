# KNOTIA

**Beyond Protocol Boundaries.**  
**One Platform. Every Protocol.**

KNOTIA is an independent, decentralized and interoperable social platform. It runs as its own social network — with its own accounts, social graph, posts and federation protocol (KNP) — and connects to other networks such as ActivityPub (Mastodon, Misskey, Pleroma), Nostr and AT Protocol (Bluesky) through a dedicated interoperability layer.

[日本語版 README はこちら](README.ja.md)

> **Status:** Early foundation (v0.1). The core domain model, capability manager, HTTP API and adapter contract are implemented and tested. Adapters for ActivityPub and AT Protocol support read operations against public servers; write/delivery operations (HTTP Signatures, relay publishing, PDS writes) and KNP federation are on the roadmap. See [docs/roadmap.md](docs/roadmap.md).

---

## Why KNOTIA

Most "multi-protocol" tools are clients: they show several networks in one window, but they are not a network themselves. KNOTIA is different:

- **A real social network of its own** — native accounts, native posts, native federation (KNP).
- **A bridge to other networks** — cross-follow, cross-reply, cross-like, cross-reaction, cross-repost.
- **A protocol-agnostic core** — every external protocol is an adapter with explicitly declared capabilities.
- **Privacy first** — when a target protocol cannot represent the requested visibility, the transfer is refused rather than silently widened.

## Core Principles

1. **Protocol Agnostic** — the core never depends on one protocol.
2. **Identity Sovereignty** — linked accounts stay independent identities; linking requires proof of ownership.
3. **Federation First** — no single central server is required.
4. **Interoperability** — interact across protocol boundaries where it is safe and possible.
5. **Privacy by Design** — visibility and secrets are never silently downgraded.
6. **Extensibility** — new protocols are added as adapters.

## Architecture at a Glance

```
Clients (Web / Desktop / Mobile / Third-party)
        │
        ▼
KNOTIA API (REST + WebSocket, planned)
        │
        ▼
KNOTIA Core (Identity, Social Graph, Posts, Interactions, Notifications, Media, Moderation)
        │
        ▼
Interoperability Layer
  Identity Resolver · Object Mapper · Activity Router · Capability Manager · Delivery Queue
        │
        ├── KNP (native federation)
        ├── ActivityPub adapter
        ├── Nostr adapter
        └── AT Protocol adapter
```

See [docs/architecture.md](docs/architecture.md) for details.

## Repository Layout

```
knotia/
├── README.md / README.ja.md
├── LICENSE                     AGPL-3.0
├── docs/                       manifesto, architecture, roadmap, glossary
├── specifications/             core, federation (KNP), interoperability specs
├── server/                     Go core + HTTP API (modular monolith)
├── adapters/                   activitypub, nostr, atproto
├── web/                        SvelteKit web client
├── sdk/                        TypeScript client SDK
└── scripts/                    development helpers (public mirror sync)
```

## Quick Start (Development)

Requirements: Go 1.24+ and Node.js 20+.

```bash
# 1. Run the API server with demo content (simulated federation data)
go run ./server/cmd/knotia -demo
# → listening on http://127.0.0.1:8080

# 2. Run the web client (in another terminal)
cd web
npm install
npm run dev
# → http://127.0.0.1:5173
```

Useful endpoints:

```bash
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/api/v1/capabilities
curl http://127.0.0.1:8080/api/v1/timeline
```

### Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `KNOTIA_LISTEN_ADDR` | `127.0.0.1:8080` | HTTP listen address |
| `KNOTIA_DOMAIN` | `social.example` | Domain used for local handles (`@user@domain`) |
| `KNOTIA_CORS_ORIGIN` | `http://127.0.0.1:5173` | Allowed browser origin (`*` to allow all) |
| `KNOTIA_DEMO` | unset | Set to `1` to seed simulated demo data |

## Documentation

- [docs/manifesto.md](docs/manifesto.md) — what we believe and why
- [docs/architecture.md](docs/architecture.md) — system architecture and design decisions
- [docs/roadmap.md](docs/roadmap.md) — milestones
- [docs/glossary.md](docs/glossary.md) — terms
- [specifications/README.md](specifications/README.md) — specification index and versioning rules

## License

AGPL-3.0. See [LICENSE](LICENSE).
