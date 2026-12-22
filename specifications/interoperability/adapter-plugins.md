# KNOTIA Interoperability — External Adapter Plugins

- Spec: `interoperability/adapter-plugins`
- Version: 0.1 (draft)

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

Implementation: `adapters/plugin/plugin.go`; tests: `adapters/plugin/plugin_test.go`
and `server/api/plugin_test.go`.
