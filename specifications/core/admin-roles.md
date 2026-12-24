# KNOTIA Core — Admin Roles and Scopes

- Spec: `core/admin-roles`
- Version: 0.1 (v0.8.62)

KNOTIA has three administrator roles with distinct scopes. Regular accounts use
`user` and have no admin access.

## 1. Roles

| Role | Description |
| --- | --- |
| `admin` | Full administrator; implicitly holds every scope. |
| `moderator` | Community moderation: reports, post removal, feedback, user suspension and credential revocation, audit log. |
| `operator` | Infrastructure operations: settings, federation/relays, plugins, deliveries, registration, announcements, audit log; read-only user list. |
| `user` | Normal account. |

Role changes use `PATCH /api/v1/admin/users/{id}` with `{ "role": "..." }` and
require the `users.role` scope (full admin). The last enabled full admin cannot
be demoted or suspended (`409 conflict`).

## 2. Scopes

| Scope | Purpose | admin | moderator | operator |
| --- | --- | --- | --- | --- |
| `overview` | Dashboard overview | ✓ | ✓ | ✓ |
| `users.read` | User list and detail | ✓ | ✓ | ✓ |
| `users.write` | Admin note, suspend/unsuspend | ✓ | ✓ | — |
| `users.role` | Change account roles | ✓ | — | — |
| `users.revoke` | Revoke sessions, API tokens, passkeys | ✓ | ✓ | — |
| `users.reset` | Issue password reset codes | ✓ | — | — |
| `users.anonymize` | Anonymize and disable accounts | ✓ | — | — |
| `reports` | Reports and admin post deletion | ✓ | ✓ | — |
| `feedback` | Feedback responses | ✓ | ✓ | — |
| `registration` | Registration policy, pending approvals, invites | ✓ | — | ✓ |
| `federation` | Federation policy, relays | ✓ | — | ✓ |
| `deliveries` | Delivery log and retries | ✓ | — | ✓ |
| `settings.read` | Read settings, plugin list, media stats | ✓ | — | ✓ |
| `settings.write` | Update settings, plugins, maintenance, media cleanup | ✓ | — | ✓ |
| `settings.danger` | Backup download/restore, KNP key rotation | ✓ | — | — |
| `announcements` | Announcement management | ✓ | — | ✓ |
| `audit` | Audit log search and CSV export | ✓ | ✓ | ✓ |

## 3. Enforcement

- Every admin endpoint maps its HTTP method and path to a scope in
  `requiredAdminScope` (`server/api/admin.go`); `requireAdmin` checks
  `model.RoleHasScope` after authenticating the session and verifying that the
  account has an admin role.
- Insufficient scope returns `403` with error code `insufficient_scope`.
  Unknown admin paths fail closed to full-admin only.
- Scoped admins cannot modify a full admin account or revoke its credentials
  (except their own account); `forbidScopedAdminTarget` returns `403
  insufficient_scope`.
- Sensitive operations keep their step-up re-authentication requirement
  (`POST /api/v1/admin/reauth`, `X-Admin-Reauth`).
- Scoped admins bypass maintenance mode writes just like full admins.
- Account views (`/api/v1/auth/me`, login/register/passkey responses, admin
  user summaries) include `admin_scopes` for admin roles.
- `GET /api/v1/admin/overview` includes the caller's `role` and `scopes`.

## 4. Web UI

- The 管理 navigation entry and admin console are available to all admin roles.
- Sidebar tabs and overview cards/alerts are filtered by scope. The overview
  header shows the current role and scope labels.
- User list role filter and badges use 管理者 / モデレーター / オペレーター /
  ユーザー. Full admins get a role `<select>` in user detail; password reset,
  anonymization and credential revocation cards/buttons are shown only with the
  matching scope and hidden for full-admin targets viewed by scoped admins.
- Backup/restore and KNP key rotation cards are hidden without
  `settings.danger`.
