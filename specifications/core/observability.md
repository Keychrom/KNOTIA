# KNOTIA Core — Observability

- Spec: `core/observability`
- Version: 0.1 (v0.8.69)

KNOTIA exposes runtime and store telemetry through a Prometheus-compatible
`/metrics` endpoint and an admin-only system status API used by the admin
console.

## 1. Prometheus metrics (`GET /metrics`)

- Content type: `text/plain; version=0.0.4; charset=utf-8`, `Cache-Control:
  no-store`.
- Controlled by settings group 監視・メトリクス:
  - `metrics_enabled` (env `KNOTIA_METRICS_ENABLED`, default `true`): when
    false the endpoint returns `404 not_found`. Runtime setting.
  - `metrics_token` (env `KNOTIA_METRICS_TOKEN`, default empty): when set,
    requests must send `Authorization: Bearer <token>` or `X-Metrics-Token:
    <token>` (constant-time comparison). Missing/invalid tokens return `401
    unauthorized` with `WWW-Authenticate: Bearer realm="knotia-metrics"`.
- Exported metrics:
  - `knotia_build_info{version,go_version,os,arch}` (gauge, value 1)
  - `knotia_uptime_seconds` (gauge)
  - `knotia_goroutines` (gauge)
  - `knotia_sse_clients` (gauge, connected `/api/v1/stream` clients)
  - `knotia_memory_alloc_bytes`, `knotia_memory_sys_bytes`,
    `knotia_memory_heap_objects` (gauges)
  - `knotia_gc_cycles_total`, `knotia_gc_pause_seconds_total` (counters)
  - Store gauges: `knotia_store_accounts`, `knotia_store_posts`,
    `knotia_store_media_count`, `knotia_store_media_bytes`,
    `knotia_store_media_orphans`, `knotia_store_media_orphan_bytes`
  - Delivery/moderation gauges: `knotia_deliveries_total`,
    `knotia_deliveries_failed`, `knotia_deliveries_dead_letters`,
    `knotia_deliveries_pending_retries`, `knotia_reports_open`,
    `knotia_feedback_open`, `knotia_pending_registrations`
  - Plugin gauges/counters: `knotia_plugins_total`,
    `knotia_plugins_healthy`, `knotia_plugins_degraded`,
    `knotia_plugins_suspended`, `knotia_plugin_requests_total`,
    `knotia_plugin_requests_successful_total`,
    `knotia_plugin_requests_failed_total`

## 2. Admin system status (`GET /api/v1/admin/system`)

- Requires an authenticated admin role with the `overview` scope (admin,
  moderator, operator). `Cache-Control: no-store`.
- Response fields:
  - `version`, `go_version`, `os`, `arch`
  - `started_at`, `server_time`, `uptime_seconds`
  - `goroutines`, `sse_clients`
  - `memory`: `alloc_bytes`, `sys_bytes`, `heap_objects`, `gc_cycles`,
    `gc_pause_seconds`
  - `store`: `accounts`, `posts`, `media_count`, `media_bytes`,
    `media_orphans`, `media_orphan_bytes`, `deliveries`,
    `failed_deliveries`, `dead_letters`, `pending_retries`, `reports_open`,
    `feedback_open`, `pending_registrations`
  - `plugins`: `total`, `healthy`, `degraded`, `suspended`, `unknown`,
    `requests`, `successful`, `failures`
  - `metrics_enabled`, `metrics_token_required`

## 3. Admin console

- Overview (運用状況) shows a システム状態 card fed by the admin system API:
  version/Go/OS/arch/uptime badges, metrics availability badges and a
  `/metrics` link, plus tiles for goroutines, SSE clients, memory alloc/sys,
  heap objects, GC cycles and pause, media count/bytes, orphan media, pending
  retries, dead letters and healthy plugins. Plugin detail and start/fetch
  timestamps appear below the grid.
- The overview 30-second auto refresh and 最新情報に更新 button update both
  `/admin/overview` and `/admin/system`.
