# KNOTIA Interoperability — External Adapter Plugins

- Spec: `interoperability/adapter-plugins`
- Version: 0.2 (draft)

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
      "timeout_seconds": 15
    }
  ]
}
```

- `protocol` must match `^[a-z][a-z0-9_-]{1,31}$` and must not be `knotia`
  (reserved for the native protocol); duplicates are rejected.
- `base_url` must be an `http(s)` URL. `timeout_seconds` defaults to 15 and is
  capped at 120.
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
  `{ "path": "var/adapter-plugins.json", "plugins": [ { "protocol", "display_name", "base_url", "timeout_seconds", "token_set" } ], "count": n }`.
  Tokens are never returned; `token_set` reports whether a token exists.
- `PUT /api/v1/admin/plugins` (admin) accepts
  `{ "plugins": [ { "protocol", "display_name", "base_url", "token"?, "clear_token"?, "timeout_seconds"? } ] }`.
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
- The admin console shows a plugin card editor (protocol, display name,
  base_url, optional Bearer token, timeout) with add/remove actions and
  「保存して即時反映」.

Implementation: `adapters/plugin/plugin.go`, `server/plugins/manager.go`,
`server/api/plugins.go`; tests: `adapters/plugin/plugin_test.go`,
`server/plugins/manager_test.go`, `server/api/plugin_test.go`,
`server/api/admin_plugins_test.go`.
