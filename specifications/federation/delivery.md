# KNP — Delivery

- Spec: `federation/delivery`
- Version: 0.1 (draft, not yet implemented)

## 1. Overview

KNOTIA delivers activities to local storage and, where applicable, fans out to remote targets (KNP instances or external protocol adapters).

In v0.1 delivery is synchronous and recorded as a `Delivery` audit entry. The target design adds a persistent delivery queue with retries.

## 2. Outbound Flow

1. User performs an action (post, reply, like, react, repost, follow, delete).
2. Core validates input and stores the local object.
3. For each **verified linked identity** of the acting account (or each remote target):
   - Capability Manager checks capability + visibility. If not representable → record `refused` (reason: privacy/capability) and skip.
   - Adapter performs the delivery.
   - Record `delivered` / `partial` / `failed` with remote object ID or error reason.
4. Deliveries are returned with the API response and retained for diagnostics.

## 3. Delivery Status

| Status | Meaning |
| --- | --- |
| `delivered` | Remote accepted the activity |
| `partial` | Remote accepted with reduced semantics (e.g. emoji reaction delivered as Like) |
| `failed` | Remote unreachable or rejected |
| `refused` | Not attempted: capability or privacy rule |

## 4. Retries (target)

- Retry network failures and `429` / `5xx` with exponential backoff + jitter.
- Initial schedule: 1m, 5m, 30m, 2h, 12h (max 5 attempts).
- Do not retry `400`, `401`, `403`, `404`, `422`.
- Refused deliveries are never retried and never fall back to broader visibility.
- Exhausted deliveries remain visible to operators (dead-letter view).

## 5. Updates and Deletions

- **Delete**: propagate to every target that received the original. If a protocol cannot guarantee deletion, record the limitation (`partial`) and surface it in the UI.
- **Update/Edit**: propagate where the protocol supports edits (ActivityPub `Update`, AT Protocol record replace). Otherwise mark the local object as edited and note that remote copies are not updated.
- External objects that were edited or deleted at the source are updated locally when observed; provenance is preserved and `received_timestamp` unchanged.

## 6. Idempotency

- Every outbound activity carries a stable `id` / idempotency key derived from the local activity URN.
- Receivers and adapters should treat duplicate deliveries of the same ID as no-ops.
