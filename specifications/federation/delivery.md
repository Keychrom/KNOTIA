# KNP — Delivery

- Spec: `federation/delivery`
- Version: 0.1
- Status: synchronous delivery and audit implemented in KNOTIA v0.1; persistent queue and retries planned for v0.2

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

## 4. Retries (planned for v0.2)

- Retry network failures and `429` / `5xx` with exponential backoff + jitter.
- Initial schedule: 1m, 5m, 30m, 2h, 12h (max 5 attempts).
- Do not retry `400`, `401`, `403`, `404`, `422`.
- Refused deliveries are never retried and never fall back to broader visibility.
- Exhausted deliveries remain visible to operators (dead-letter view).

## 5. Updates and Deletions

- **Delete**: propagated to remote followers over KNP. If a protocol cannot guarantee deletion, record the limitation (`partial`) and surface it in the UI.
- **Update/Edit**: propagated where the protocol supports edits (KNP `Update`, ActivityPub `Update`, AT Protocol record replace). Otherwise mark the local object as edited and note that remote copies are not updated.
- Inbound KNP `Update` and `Delete` are applied to cached remote posts only when the authenticated actor owns the object and the object's recorded source instance matches the sender instance.
- External objects that were edited or deleted at the source are updated locally when observed; provenance is preserved and `received_timestamp` unchanged.

## 6. Idempotency

- Every outbound activity carries a stable `id` (`urn:knotia:activity:…`).
- Receivers deduplicate inbound activities by `activity.id` (bounded cache) and treat repeated `Create` for the same object ID as a no-op.
- Outbound KNP deliveries are signed and can be safely retried by a future delivery queue.
