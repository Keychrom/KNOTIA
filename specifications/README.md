# KNOTIA Specifications

Normative specifications for KNOTIA Core, the KNOTIA Network Protocol (KNP) and the interoperability layer.

## Index

### Core
- [core/identity.md](core/identity.md) — identifiers, keys, identity model
- [core/accounts.md](core/accounts.md) — accounts, handles, account linking, migration
- [core/objects.md](core/objects.md) — posts, provenance, visibility
- [core/media.md](core/media.md) — media storage backends (local / S3-compatible), uploads, dimensions and owner media library
- [core/settings.md](core/settings.md) — admin-editable instance settings, config file precedence, runtime vs restart keys
- [core/observability.md](core/observability.md) — Prometheus `/metrics` endpoint and admin system status API/card
- [core/webhooks.md](core/webhooks.md) — admin-managed outbound webhooks, HMAC signatures, delivery log, retry, and security events (sessions, API tokens, 2FA)
- [core/custom-emoji.md](core/custom-emoji.md) — instance-managed custom emoji catalog, rendering and admin API
- [core/two-factor.md](core/two-factor.md) — TOTP two-factor authentication, QR enrollment, login challenge, recovery-code regeneration, instance policy (including passkey-as-second-factor) and admin reset
- [core/sessions-tokens.md](core/sessions-tokens.md) — login session/device management, anomaly detection & trusted devices, scoped expiring & rotatable API tokens with IP allowlists, and login alerts
- [core/interactions.md](core/interactions.md) — reactions, follows, notifications, deliveries
- [core/timeline-views.md](core/timeline-views.md) — multi-protocol timeline filters and saved custom federation tabs
- [core/updates.md](core/updates.md) — release versioning, release notes files, `/api/v1/updates` and `/updates` pages
- [core/account-export.md](core/account-export.md) — account export/import archive for backup and migration
- [core/account-migration.md](core/account-migration.md) — account Move, follower handover and remote Move across KNOTIA/ActivityPub
- [core/safety.md](core/safety.md) — bookmarks with folders, account/keyword/thread mutes and bidirectional blocks
- [core/spam-protection.md](core/spam-protection.md) — posting rate limits, duplicate detection and new-account link restrictions
- [core/login-protection.md](core/login-protection.md) — login attempt history, per-IP brute-force failure limits and admin unlock
- [core/email.md](core/email.md) — private email addresses, verification codes, login alert emails and SMTP settings
- [core/captcha.md](core/captcha.md) — reCAPTCHA v2/v3 and Cloudflare Turnstile on registration and login
- [core/direct-messages.md](core/direct-messages.md) — local 1:1 and group direct messages, read state, attachments and notifications
- [core/integrations.md](core/integrations.md) — chat workspace, external chat providers (Linoa OAuth PKCE, Fluxer token, Zulip email + API key), community/channel/topic management and persistence
- [core/drafts.md](core/drafts.md) — drafts, scheduled posts, publishing and the background scheduler
- [core/lists.md](core/lists.md) — private user lists, members and list timelines
- [core/saved-searches.md](core/saved-searches.md) — reusable saved search queries
- [core/feedback.md](core/feedback.md) — feedback corner, admin inbox, statuses/replies and notifications
- [core/announcements.md](core/announcements.md) — admin-created instance announcements and user banners
- [core/threads.md](core/threads.md) — conversation threads (ancestors, focused post, nested replies)
- [core/follows.md](core/follows.md) — follow lists, unfollow, user profile pages and actor post lookup
- [core/web-pwa.md](core/web-pwa.md) — installable PWA (manifest, icons, service worker) and mobile navigation layout

### API
- [api/rest-api.md](api/rest-api.md) — public REST API v1, discovery, auth, OpenAPI/docs and SDK

### Federation
- [federation/knp-0001.md](federation/knp-0001.md) — KNOTIA Network Protocol overview
- [federation/authentication.md](federation/authentication.md) — instance and request authentication
- [federation/delivery.md](federation/delivery.md) — delivery, retries, deletion and updates

### Interoperability
- [interoperability/adapter-interface.md](interoperability/adapter-interface.md) — adapter contract and capability model
- [interoperability/activitypub.md](interoperability/activitypub.md) — ActivityPub adapter
- [interoperability/nostr.md](interoperability/nostr.md) — Nostr adapter
- [interoperability/atproto.md](interoperability/atproto.md) — AT Protocol adapter
- [interoperability/concrnt.md](interoperability/concrnt.md) — Concrnt read-only adapter and community timeline ingestion
- [interoperability/matrix.md](interoperability/matrix.md) — Matrix read-only adapter, public rooms and room message ingestion
- [interoperability/rss-atom.md](interoperability/rss-atom.md) — RSS / Atom feed subscriptions and outbound feeds
- [interoperability/adapter-plugins.md](interoperability/adapter-plugins.md) — external HTTP adapter plugins for custom protocols
- [interoperability/relays.md](interoperability/relays.md) — admin-managed ActivityPub / Nostr / AT Protocol relays

## Versioning

Specifications use `Major.Minor` versions recorded in each document's header.

- **Minor** changes add clarification, optional fields or new capabilities; they must not break existing implementations.
- **Major** changes may remove fields, change semantics or change wire formats. A new major version is published as a new document (e.g. `knp-0002.md`), and the previous version remains available.
- Breaking changes must be listed in a `## Changelog` section of the affected document.
- External protocols evolve independently (e.g. Nostr NIPs are optional; AT Protocol extends via Lexicons). Adapters therefore declare capabilities explicitly instead of assuming protocol-wide support.
