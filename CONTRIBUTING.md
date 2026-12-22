# Contributing to KNOTIA

Thank you for your interest in KNOTIA. This document describes how to work on the project.

## Development Setup

Requirements:

- Go 1.24 or newer
- Node.js 20 or newer (web client / SDK only)

```bash
# API server (with simulated demo data)
go run ./server/cmd/knotia -demo

# Run Go tests
go test ./...

# Web client
cd web
npm install
npm run dev
```

## Repository Structure

| Path | Contents |
| --- | --- |
| `docs/` | Project documents (manifesto, architecture, roadmap, glossary) |
| `specifications/` | Normative specifications for KNOTIA Core, KNP and adapters |
| `server/` | Go implementation of KNOTIA Core and the HTTP API |
| `adapters/` | Protocol adapters (ActivityPub, Nostr, AT Protocol) |
| `web/` | SvelteKit web client |
| `sdk/` | TypeScript client SDK |
| `scripts/` | Development helpers |

## Design Rules

Before changing core behavior, read [docs/architecture.md](docs/architecture.md) and the relevant specification under `specifications/`.

1. **Protocol Agnostic core.** Protocol-specific logic belongs in an adapter or the interoperability layer, not in domain models.
2. **Never widen visibility.** If a target protocol cannot represent the requested visibility, refuse the operation. Never silently downgrade to a broader visibility.
3. **Preserve provenance.** Imported objects keep their original identifier, source protocol, timestamps and signature reference. Never rewrite an external post as if it were native.
4. **Declare capabilities.** Every adapter must report which operations and visibilities it supports. Missing capabilities are treated as unsupported.
5. **Explicit lossy conversions.** When a conversion loses information (for example an emoji reaction sent as a plain Like), mark the record as lossy and keep the original information.
6. **No mandatory key custody.** The server must not require users to hand over private keys. External signing is the preferred path.

## Specification Changes

- Specifications are versioned. Breaking changes require a new version document and an entry in the changelog of the affected spec.
- Adapter capability changes must be reflected in the adapter's `Capabilities()` implementation and in `specifications/interoperability/adapter-interface.md`.

## Code Style

- Go: standard `gofmt` formatting, `go vet ./...` clean, tests for new behavior in `server/` and `adapters/`.
- TypeScript / Svelte: strict TypeScript, 2-space indentation.

## Commit and Pull Request Guidelines

- Keep changes focused. One logical change per commit.
- Describe *why* in commit messages; reference specifications where relevant.
- Add or update tests for behavior changes.
- Do not commit secrets, local runtime state, or `.env` files.

## License

By contributing, you agree that your contributions are licensed under the AGPL-3.0 (see [LICENSE](LICENSE)).
