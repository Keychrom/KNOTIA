# KNP — Delivery

- Spec: `federation/delivery`
- Version: 0.1
- Status: synchronous delivery, retry queue and dead-letter visibility implemented (in-memory queue)

## 1. Overview

KNOTIA delivers activities to local storage and, where applicable, fans out to remote targets (KNP instances or external protocol adapters).

In v0.1 delivery is synchronous and recorded as a `Delivery` audit entry. The target design adds a persistent delivery queue with retries.

## 2. Outbound Flow

1. User performs an action (post, reply, like, react, repost, follow, delete).
2. Core validates input and stores the local object.
3. For each **verified linked identity** of the acting account (external protocols), capability and privacy checks run via the Capability Manager.
4. For KNOTIA federation (KNP):
   - **Create** is sent to every remote instance hosting a follower of the acting account.
   - A **reply** to a post on another KNOTIA instance is also sent to that post's origin instance.
   - **Follow** is sent to the target user's instance; the target instance answers with **Accept**.
   - **Like / EmojiReact / Announce** are sent to the origin instance of the target post.
   - **Vote** (poll vote) is sent to the origin instance of the poll post; the origin applies the ballot and sends an **Update** back with the updated counts, and also sends **Update** to its remote followers when poll results change.
   - **Delete** is sent to remote followers of the author.
5. Each delivery is recorded as `delivered`, `partial`, `failed` or `refused` with a remote activity ID or error reason.

Deliveries are returned with the API response and retained for diagnostics (`GET /api/v1/deliveries`).

## 3. Delivery Status

| Status | Meaning |
| --- | --- |
| `delivered` | Remote accepted the activity |
| `partial` | Remote accepted with reduced semantics (e.g. emoji reaction delivered as Like) |
| `failed` | Remote unreachable or rejected |
| `refused` | Not attempted: capability or privacy rule |

## 4. Retries (implemented for KNP)

- Failed KNP deliveries are queued in memory with a backoff schedule of 1m, 5m, 30m by default (configurable).
- Delivery records carry `attempts`, `next_attempt_at` and `dead_letter`.
- A successful retry marks the delivery `delivered` with a reason such as `delivered after 3 attempts`.
- Exhausted retries set `dead_letter: true` with `next_attempt_at` cleared; operators can list them via `GET /api/v1/deliveries?dead_letter=1` (or `status=failed`).
- Refused deliveries are never retried and never fall back to broader visibility.
- Retry jobs (delivery ID, protocol, account, destination/inbox, activity body, attempts, next attempt time) are persisted in the state snapshot (`retry_jobs`) and restored when the service starts, so pending retries survive restarts. Delivered and dead-lettered jobs are removed from the persisted queue.
- **ActivityPub deliveries** use the same persistent retry queue and backoff schedule as KNP: a failed signed POST to a remote inbox is retried, tracked on the delivery record (`attempts`, `next_attempt_at`, `dead_letter`), and resumed by the AP worker after a restart. Refused deliveries and inbox deduplication are never retried.
- **Federation policy:** admins can set `open` or `allowlist` mode and `blocked` / `allowed` instance domains (`/api/v1/admin/federation`). Blocked instances (and non-allowed instances in allowlist mode) are refused on KNP/ActivityPub inbound inbox requests and skipped/refused on outbound delivery.

## 5. Updates and Deletions

- **Delete**: propagated to remote followers over KNP. If a protocol cannot guarantee deletion, record the limitation (`partial`) and surface it in the UI.
- **Update/Edit**: propagated where the protocol supports edits (KNP `Update`, ActivityPub `Update`, AT Protocol record replace). Otherwise mark the local object as edited and note that remote copies are not updated.
- Inbound KNP `Update` and `Delete` are applied to cached remote posts only when the authenticated actor owns the object and the object's recorded source instance matches the sender instance.
- External objects that were edited or deleted at the source are updated locally when observed; provenance is preserved and `received_timestamp` unchanged.

## 6. Idempotency

- Every outbound activity carries a stable `id` (`urn:knotia:activity:…`).
- Receivers deduplicate inbound activities by `activity.id` (bounded cache) and treat repeated `Create` for the same object ID as a no-op.
- Outbound KNP deliveries are signed and can be safely retried by a future delivery queue.
