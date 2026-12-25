# KNOTIA Interoperability — External Adapter Plugins

- Spec: `interoperability/adapter-plugins`
- Version: 0.3 (draft)

External adapter plugins let operators connect a custom protocol without
recompiling KNOTIA. A plugin is an HTTP/JSON service registered through a
configuration file referenced by `KNOTIA_ADAPTER_PLUGINS`:

```json
{
  "plugins": [
    {
      "protocol": "custom",
      "display_name": "Custom Network",
      "base_url": "https://plugin.example/adapter",
      "token": "optional-bearer-token",
      "timeout_seconds": 15,
      "allow_private_network": false,
      "allowed_capabilities": ["fetch_profile", "fetch_post", "publish"],
      "max_requests_per_minute": 120
    }
  ]
}
```

- `protocol` must match `^[a-z][a-z0-9_-]{1,31}$` and must not be `knotia`
  (reserved for the native protocol); duplicates are rejected.
- `base_url` must be an `http(s)` URL. `timeout_seconds` defaults to 15 and is
  capped at 120.
- **Sandbox settings (v0.8.39):**
  - `allow_private_network` (default false): loopback, private, link-local,
    multicast, unspecified and CGNAT destinations are refused unless this is
    true (or `KNOTIA_PLUGIN_ALLOW_PRIVATE=1`). Hostnames are resolved and every
    dialed IP is validated; the connection is pinned to the validated IP.
    Environment HTTP proxies are not used.
  - `allowed_capabilities`: optional allowlist of capability names
    (`fetch_profile`, `fetch_post`, `publish`, `reply`, `follow`, `like`,
    `emoji_reaction`, `repost`, `quote`, `edit`, `delete`, `search`, `poll`).
    Unknown names are rejected. Capabilities not in the list are clamped to
    `unsupported` with a note when the plugin's `/capabilities` response is
    processed. Empty = all plugin-declared capabilities.
  - `max_requests_per_minute`: token-bucket rate limit per plugin (default 120,
    max 6000). Exceeding it returns a plugin error without contacting the
    upstream service.
- If `token` is set, every plugin request carries `Authorization: Bearer <token>`.
- Plugin protocol names become available in the capability matrix, identity
  linking (using the `protocol:identifier` prefix), publish fan-out for verified
  linked identities, timeline/search protocol filters and
  `GET /api/v1/remote/post?protocol=<plugin>&id=…`.

## Plugin HTTP contract

All request bodies are JSON; responses must be `2xx` JSON. The plugin service
base URL is `base_url`; each operation is a sub-path:

| Operation | Method and path | Request body | Response body |
| --- | --- | --- | --- |
| Capabilities | `GET /capabilities` | — | `adapter.CapabilitySet` JSON (`display_name`, `supports`, `visibilities`, `notes`); protocol is overwritten with the configured value |
| Fetch profile | `POST /fetch_profile` | `{"identifier": "…"}` | `adapter.RemoteProfile` JSON |
| Fetch post | `POST /fetch_post` | `{"object_id": "…"}` | `adapter.RemotePost` JSON |
| Publish | `POST /publish` | `adapter.PublishRequest` JSON | `adapter.DeliveryResult` JSON (`delivered`, `partial`, `object_id`, `note`) |
| Follow | `POST /follow` | `adapter.FollowRequest` JSON | `adapter.DeliveryResult` JSON |
| Like | `POST /like` | `adapter.LikeRequest` JSON | `adapter.DeliveryResult` JSON |
| React | `POST /react` | `adapter.ReactRequest` JSON | `adapter.DeliveryResult` JSON |
| Repost | `POST /repost` | `adapter.RepostRequest` JSON | `adapter.DeliveryResult` JSON |
| Delete | `POST /delete` | `adapter.DeleteRequest` JSON | `adapter.DeliveryResult` JSON |
| Verify ownership proof | `POST /verify_proof` | `{"identifier": "…", "proof": {"method": "…", "challenge": "…", "signature": "…"}}` | `{"verified": true}` or `{"verified": false, "error": "…"}` (HTTP error also fails verification) |

Capability declarations are cached for 5 minutes. Responses larger than 2 MiB
are rejected.

## Behavior notes

- Outbound requests to plugins use a 15 second default timeout (configurable).
- Redirects are allowed only to the same host, `http(s)` scheme, without
  credentials, up to 3 hops.
- **Circuit breaker / observability (v0.8.39):** consecutive transport, HTTP
  or decode failures increment a per-plugin counter; 5 consecutive failures
  suspend the plugin for 30 seconds (requests fail fast without contacting the
  upstream). A success resets the counter. Each adapter exposes a status
  snapshot: `state` (`healthy` / `degraded` / `suspended`), `requests`,
  `failures`, `consecutive_failures`, `last_error`, `last_success_at`,
  `last_failure_at`, `suspended_until`, effective `allowed_capabilities`,
  `allow_private_network` and `max_requests_per_minute`.
- The adapter implements `adapter.Adapter` and `adapter.ProofVerifier`; linking an
  external identity for a plugin protocol succeeds only when the plugin's
  `/verify_proof` endpoint returns `verified: true`.
- Privacy and capability rules from the Capability Manager apply unchanged: if
  the plugin declares a visibility unsupported or a capability unsupported, the
  corresponding action is refused rather than silently widened.
- Plugin plugins are external processes: they see the content and identifiers
  KNOTIA sends them. Run only trusted plugins and protect `token` accordingly.

## Runtime management (v0.8.33)

Plugin definitions can be managed by instance admins from the admin console
(「プラグイン」tab) or the REST API without restarting KNOTIA:

- `GET /api/v1/admin/plugins` (admin) returns
  `{ "path": "var/adapter-plugins.json", "plugins": [ { "protocol", "display_name", "base_url", "timeout_seconds", "token_set", "allow_private_network", "allowed_capabilities", "max_requests_per_minute", "status": { … } } ], "count": n }`.
  Tokens are never returned; `token_set` reports whether a token exists.
- `PUT /api/v1/admin/plugins` (admin) accepts
  `{ "plugins": [ { "protocol", "display_name", "base_url", "token"?, "clear_token"?, "timeout_seconds"?, "allow_private_network"?, "allowed_capabilities"?, "max_requests_per_minute"? } ] }`.
  - All entries are validated first (protocol format/reserved native protocol,
    http(s) base URL, timeout ≤ 120 s, duplicate protocols, and no collision
    with built-in adapter protocols). Invalid input leaves the live plugins
    untouched.
  - An omitted/empty `token` preserves the existing token for the same
    protocol; `clear_token: true` removes it.
  - Validated configs are written atomically (0600) to the configured
    `adapter_plugins` path, or `var/adapter-plugins.json` when the setting is
    empty.
  - Live plugin adapters are unregistered/registered in the adapter registry
    immediately, so the capability matrix, identity resolver, timeline/search
    protocol validation, publish fan-out and KNP protocol list reflect the new
    plugins without a restart.
  - Changes append audit action `plugins.update` and publish an SSE refresh
    event with topic `plugins`.
- Deleting a native post propagates to server-side protocols (AT Protocol
  linked identities and external adapter plugins) when a publish delivery with
  a remote object ID exists and the adapter declares the `delete` capability:
  the router calls the adapter's `Delete` endpoint with the stored remote ID
  and records a `delete` delivery (delivered/failed/refused).
- `POST /api/v1/admin/plugins/{protocol}/reset` (admin, v0.8.39) clears the
  plugin's circuit breaker, failure counters, rate-limit bucket and cached
  capabilities; appends audit action `plugins.reset`.
- The admin console shows a plugin card editor (protocol, display name,
  base_url, optional Bearer token, timeout, private-network opt-in, rate limit,
  capability allowlist) with add/remove actions, 「保存して即時反映」, and a live
  sandbox status panel (state badge, request/failure counters, last error,
  suspended-until time, reset button).

Implementation: `adapters/plugin/plugin.go`, `server/plugins/manager.go`,
`server/api/plugins.go`; tests: `adapters/plugin/plugin_test.go`,
`adapters/plugin/sandbox_test.go`, `server/plugins/manager_test.go`,
`server/api/plugin_test.go`, `server/api/admin_plugins_test.go`.

## Health diagnostics, error history and bulk tests (v0.8.63)

- Plugin sandbox `Status` adds `last_latency_ms` (latency of the last
  successful request) and `recent_errors`: the five most recent failures as
  `{ "at", "op", "message" }`, newest first. The error history survives later
  successes for diagnostics and is cleared by the sandbox reset endpoint.
- `GET /api/v1/admin/plugins` and `PUT /api/v1/admin/plugins` include an
  aggregate `summary`:
  `{ "total", "healthy", "degraded", "suspended", "unknown", "requests", "successful", "failures" }`.
- `POST /api/v1/admin/plugins/test-all` (admin, `settings.write` scope) runs a
  live `/capabilities` probe for each configured plugin in configuration order
  (60 s total timeout) and returns
  `{ "results": [ { "protocol", "display_name", "ok", "latency_ms", "capabilities", "error", "status" } ], "count", "ok_count", "failed_count", "tested_at" }`.
  Per-plugin connectivity failures are reported inside the result array with
  `ok=false`; the request itself returns `200`. The run is audited as
  `plugins.test_all`.
- The admin console plugin tab shows summary tiles, per-plugin success count
  and rate, last success/failure timestamps, last latency, the recent error
  history, and a 「すべて疎通テスト」 button with the last run summary.
- `GET /api/v1/capabilities` tolerates unreachable adapters: capability sets
  that fail to load are skipped instead of failing the whole request, so a
  degraded plugin cannot block web-client startup. The failure remains visible
  in the plugin sandbox status and error history.
