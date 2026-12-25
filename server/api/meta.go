package api

import (
	"encoding/json"
	"html"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/release"
)

type apiEndpointDoc struct {
	Method      string
	Path        string
	Tag         string
	Auth        string // public | optional | required | admin
	Description string
}

var apiEndpointDocs = []apiEndpointDoc{
	// Discovery
	{"GET", "/healthz", "Discovery", "public", "Service health and running version."},
	{"GET", "/metrics", "Discovery", "optional", "Prometheus text metrics (instance, runtime, store, delivery and plugin gauges/counters). Bearer/X-Metrics-Token auth when metrics_token is set."},
	{"GET", "/api/v1/meta", "Discovery", "public", "Instance metadata, API version, protocols and documentation links."},
	{"GET", "/api/v1/capabilities", "Discovery", "public", "Capability matrix for every registered protocol adapter."},
	{"GET", "/api/v1/updates", "Discovery", "public", "List release notes (newest first)."},
	{"GET", "/api/v1/updates/{version}", "Discovery", "public", "Get release notes for one version."},
	{"GET", "/api/v1/emojis", "Discovery", "public", "List enabled custom emoji catalog entries (shortcode, url, category)."},
	// Auth
	{"GET", "/api/v1/auth/registration", "Authentication", "public", "Current registration policy (open/approval/invite/closed)."},
	{"GET", "/api/v1/auth/captcha", "Authentication", "public", "Public CAPTCHA configuration (enabled, provider, site_key, recaptcha_mode)."},
	{"POST", "/api/v1/auth/register", "Authentication", "public", "Create an account (first account becomes admin). Honors registration policy and CAPTCHA (captcha_token); invite code or approval may be required."},
	{"POST", "/api/v1/auth/login", "Authentication", "public", "Sign in with username and password (captcha_token required when CAPTCHA is enabled)."},
	{"POST", "/api/v1/auth/login/2fa", "Authentication", "public", "Complete a password login with a TOTP or one-time recovery code."},
	{"GET", "/api/v1/auth/2fa", "Authentication", "required", "Current TOTP two-factor status and remaining recovery codes."},
	{"POST", "/api/v1/auth/2fa/totp/setup", "Authentication", "required", "Start TOTP enrollment (returns secret, otpauth URI and SVG QR code)."},
	{"POST", "/api/v1/auth/2fa/totp/confirm", "Authentication", "required", "Confirm TOTP enrollment with a code and receive recovery codes."},
	{"POST", "/api/v1/auth/2fa/totp/disable", "Authentication", "required", "Disable TOTP after confirming password and a TOTP/recovery code."},
	{"POST", "/api/v1/auth/2fa/totp/recovery-codes", "Authentication", "required", "Regenerate one-time recovery codes after confirming password and a TOTP/recovery code."},
	{"POST", "/api/v1/auth/password-reset", "Authentication", "public", "Reset a password with an administrator-issued one-time reset code."},
	{"POST", "/api/v1/auth/password-reset/email", "Authentication", "public", "Request a one-time password reset code by email (sent to a verified address when SMTP is configured)."},
	{"POST", "/api/v1/auth/logout", "Authentication", "optional", "Revoke the current session."},
	{"GET", "/api/v1/auth/me", "Authentication", "required", "Current account with linked identities, stats and admin_scopes for admin roles."},
	{"GET", "/api/v1/auth/tokens", "Authentication", "required", "List API tokens for the current account (scopes and expiry included)."},
	{"GET", "/api/v1/auth/sessions", "Authentication", "required", "List active login sessions with device/user-agent, IP and last-used metadata."},
	{"DELETE", "/api/v1/auth/sessions/{id}", "Authentication", "required", "Revoke one of the current account's login sessions."},
	{"POST", "/api/v1/auth/sessions/{id}/trust", "Authentication", "required", "Mark the device behind a login session as trusted (applies to matching sessions and future logins from that device)."},
	{"DELETE", "/api/v1/auth/sessions/{id}/trust", "Authentication", "required", "Remove trusted-device status from the session's device."},
	{"POST", "/api/v1/auth/sessions/revoke-others", "Authentication", "required", "Revoke all login sessions of the current account except the current session."},
	{"POST", "/api/v1/auth/tokens", "Authentication", "required", "Create an API token (optional scopes read/write/admin, expires_in_days and allowed_ips IP/CIDR allowlist; Bearer authentication for third-party clients)."},
	{"PATCH", "/api/v1/auth/tokens/{id}", "Authentication", "required", "Edit an API token's name, scopes, IP allowlist and/or expiry (expires_in_days=0 removes expiry); omitted fields are unchanged."},
	{"POST", "/api/v1/auth/tokens/{id}/rotate", "Authentication", "required", "Rotate an API token: revoke it and issue a replacement with the same name, scopes, IP allowlist and expiry."},
	{"DELETE", "/api/v1/auth/tokens/{id}", "Authentication", "required", "Revoke an API token."},
	// Accounts
	{"GET", "/api/v1/accounts", "Accounts", "public", "List local accounts."},
	{"GET", "/api/v1/accounts/{id}", "Accounts", "public", "Get a local account by ID or handle."},
	{"PATCH", "/api/v1/accounts/me", "Accounts", "required", "Update display name, bio, avatar URL, header URL or profile links (max 5 labelled http(s) links)."},
	{"DELETE", "/api/v1/accounts/me", "Accounts", "required", "Permanently delete (anonymize and disable) the current account after password and username confirmation; revokes sessions, tokens and passkeys; posts remain as 削除済みユーザー."},
	{"GET", "/api/v1/accounts/me/email", "Accounts", "required", "Get the current account's private email address and verification state."},
	{"PUT", "/api/v1/accounts/me/email", "Accounts", "required", "Set a pending email address and send a 6-digit verification code via SMTP."},
	{"POST", "/api/v1/accounts/me/email/verify", "Accounts", "required", "Confirm a pending email address with the 6-digit code."},
	{"DELETE", "/api/v1/accounts/me/email", "Accounts", "required", "Remove the current account's email address."},
	{"GET", "/api/v1/accounts/me/email/preferences", "Accounts", "required", "Get per-event email notification preferences (types, defaults, delivery frequency, options and quiet hours)."},
	{"PUT", "/api/v1/accounts/me/email/preferences", "Accounts", "required", "Update per-event email notification preferences ({types: {event: bool}, frequency: instant|hourly|daily, quiet_hours: {enabled, start, end, timezone_offset_minutes}}); unknown types or invalid values are rejected."},
	{"POST", "/api/v1/accounts/me/email/test", "Accounts", "required", "Send a test email to the account's verified email address to confirm SMTP delivery."},
	{"PUT", "/api/v1/accounts/me/pinned-post", "Accounts", "required", "Pin or unpin one of the current account's posts."},
	{"GET", "/api/v1/accounts/{id}/posts", "Accounts", "public", "List posts authored by an account."},
	{"GET", "/api/v1/accounts/me/following", "Accounts", "required", "List accounts followed by the current account."},
	{"GET", "/api/v1/accounts/me/followers", "Accounts", "required", "List followers of the current account."},
	{"POST", "/api/v1/follows", "Accounts", "required", "Follow a local or remote account."},
	{"DELETE", "/api/v1/follows/{id}", "Accounts", "required", "Unfollow."},
	{"POST", "/api/v1/accounts/{id}/identities", "Accounts", "required", "Link an external identity with a proof."},
	{"POST", "/api/v1/accounts/me/move", "Accounts", "required", "Move the account to a successor (local KNOTIA, remote KNOTIA or ActivityPub)."},
	{"POST", "/api/v1/accounts/me/import", "Accounts", "required", "Import an account archive (posts, media, DMs, feeds, views, following)."},
	{"POST", "/api/v1/accounts/me/import/remote", "Accounts", "required", "Fetch an account archive from another KNOTIA instance with an API token and import it."},
	// Timeline
	{"GET", "/api/v1/timeline", "Timeline", "optional", "Timeline posts. Query: scope=home|local|global, protocol, community, limit, offset. Returns total and has_more."},
	{"GET", "/api/v1/timeline/views", "Timeline", "required", "List saved custom timeline tabs."},
	{"POST", "/api/v1/timeline/views", "Timeline", "required", "Create a custom timeline tab."},
	{"PATCH", "/api/v1/timeline/views/{id}", "Timeline", "required", "Update a custom timeline tab."},
	{"DELETE", "/api/v1/timeline/views/{id}", "Timeline", "required", "Delete a custom timeline tab."},
	{"GET", "/api/v1/stream", "Timeline", "optional", "Server-Sent Events stream (refresh events)."},
	// Posts
	{"POST", "/api/v1/posts", "Posts", "required", "Create a native post. Optional targets select KNOTIA/ActivityPub/Nostr/AT Protocol/Concrnt/Matrix delivery."},
	{"GET", "/api/v1/posts/{id}", "Posts", "optional", "Get one post with reaction counts (per-platform breakdown) and viewer state."},
	{"PATCH", "/api/v1/posts/{id}", "Posts", "required", "Edit an owned native post."},
	{"DELETE", "/api/v1/posts/{id}", "Posts", "required", "Delete a post. Add ?results=1 for delete delivery results across services."},
	{"POST", "/api/v1/posts/{id}/reply", "Posts", "required", "Reply to a post."},
	{"GET", "/api/v1/posts/{id}/thread", "Posts", "optional", "Get thread ancestors, focused post and nested replies."},
	{"GET", "/api/v1/posts/{id}/revisions", "Posts", "optional", "List edit revisions of a native post."},
	{"POST", "/api/v1/posts/{id}/like", "Posts", "required", "Like a post (idempotent)."},
	{"DELETE", "/api/v1/posts/{id}/like", "Posts", "required", "Remove the current account's like (propagates Undo where supported)."},
	{"POST", "/api/v1/posts/{id}/react", "Posts", "required", "Send an emoji reaction."},
	{"DELETE", "/api/v1/posts/{id}/react", "Posts", "required", "Remove the current account's emoji reaction. Query: emoji."},
	{"POST", "/api/v1/posts/{id}/repost", "Posts", "required", "Repost / announce a post."},
	{"DELETE", "/api/v1/posts/{id}/repost", "Posts", "required", "Remove the current account's repost."},
	{"POST", "/api/v1/posts/{id}/poll/vote", "Posts", "required", "Vote in a poll."},
	{"GET", "/api/v1/posts/{id}/crossposts", "Posts", "required", "List registered browser-side crossposts for deletion propagation."},
	{"POST", "/api/v1/posts/{id}/crossposts", "Posts", "required", "Register a Nostr/Concrnt/Matrix crosspost remote ID for deletion propagation."},
	{"GET", "/api/v1/crossposts", "Posts", "required", "List all crossposts registered by the current account (including standalone crossposts)."},
	{"POST", "/api/v1/crossposts", "Posts", "required", "Register a standalone crosspost not linked to a native post."},
	{"DELETE", "/api/v1/crossposts/{id}", "Posts", "required", "Remove a crosspost registry entry."},
	{"POST", "/api/v1/crossposts/{id}/delete", "Posts", "required", "Delete a bridge-signed Nostr crosspost on the relay pool (NIP-09)."},
	// Media
	{"POST", "/api/v1/media", "Media", "required", "Upload media (multipart field \"file\"; JPEG/PNG/GIF/WebP, MP4/WebM, MP3, max 25 MiB)."},
	{"GET", "/api/v1/media", "Media", "required", "List media owned by the current account."},
	{"DELETE", "/api/v1/media/{id}", "Media", "required", "Delete an owned media object."},
	{"GET", "/media/{id}", "Media", "public", "Serve an uploaded media object."},
	// Discovery & social
	{"GET", "/api/v1/search", "Discovery", "optional", "Search posts, accounts and tags with q operators (from/has/is/since/until/protocol/sort, -exclude, quoted phrases) and matching query parameters."},
	{"GET", "/api/v1/trends", "Discovery", "public", "Trending hashtags."},
	{"GET", "/api/v1/tags/{tag}", "Discovery", "optional", "Hashtag page: latest or popular posts, protocol counts and related tags. Query: sort=latest|popular."},
	{"GET", "/api/v1/notifications", "Social", "required", "List notifications."},
	{"POST", "/api/v1/notifications/read", "Social", "required", "Mark all notifications read."},
	{"GET", "/api/v1/deliveries", "Social", "required", "Outbound delivery/retry log for the current account."},
	{"GET", "/api/v1/bookmarks", "Social", "required", "List bookmarked posts with folder filter (folder=name, folder= for unfiled) and folder counts."},
	{"POST", "/api/v1/posts/{id}/bookmark", "Social", "required", "Bookmark a post (optional body {folder})."},
	{"PATCH", "/api/v1/bookmarks/{postId}", "Social", "required", "Move a bookmark to a folder (empty folder clears it)."},
	{"DELETE", "/api/v1/posts/{id}/bookmark", "Social", "required", "Remove a bookmark."},
	{"GET", "/api/v1/mutes", "Social", "required", "List account, keyword and thread mutes for the current account."},
	{"POST", "/api/v1/mutes", "Social", "required", "Create a mute (account, keyword, or thread with {kind:\"thread\", post_id})."},
	{"DELETE", "/api/v1/mutes/{id}", "Social", "required", "Remove one of the current account's mutes."},
	{"GET", "/api/v1/blocks", "Social", "required", "List blocked accounts for the current account."},
	{"POST", "/api/v1/blocks", "Social", "required", "Block an account."},
	{"DELETE", "/api/v1/blocks/{id}", "Social", "required", "Remove one of the current account's blocks."},
	// DMs
	{"GET", "/api/v1/dm/conversations", "Direct Messages", "required", "List local DM conversations with unread counts."},
	{"POST", "/api/v1/dm/conversations", "Direct Messages", "required", "Create or find a direct/group conversation."},
	{"GET", "/api/v1/dm/conversations/{id}", "Direct Messages", "required", "Get one conversation."},
	{"GET", "/api/v1/dm/conversations/{id}/messages", "Direct Messages", "required", "List messages in a conversation."},
	{"POST", "/api/v1/dm/conversations/{id}/messages", "Direct Messages", "required", "Send a DM message (optional attachments)."},
	{"POST", "/api/v1/dm/conversations/{id}/read", "Direct Messages", "required", "Mark a conversation read."},
	{"DELETE", "/api/v1/dm/messages/{id}", "Direct Messages", "required", "Delete an owned DM message."},
	// Drafts
	{"GET", "/api/v1/drafts", "Drafts", "required", "List drafts and scheduled posts."},
	{"POST", "/api/v1/drafts", "Drafts", "required", "Create a draft or scheduled post."},
	{"GET", "/api/v1/drafts/{id}", "Drafts", "required", "Get a draft."},
	{"PUT", "/api/v1/drafts/{id}", "Drafts", "required", "Update a draft."},
	{"DELETE", "/api/v1/drafts/{id}", "Drafts", "required", "Delete a draft."},
	{"POST", "/api/v1/drafts/{id}/publish", "Drafts", "required", "Publish a draft immediately."},
	// Lists / saved searches
	{"GET", "/api/v1/lists", "Lists", "required", "List private user lists."},
	{"POST", "/api/v1/lists", "Lists", "required", "Create a list."},
	{"PATCH", "/api/v1/lists/{id}", "Lists", "required", "Update a list."},
	{"DELETE", "/api/v1/lists/{id}", "Lists", "required", "Delete a list."},
	{"GET", "/api/v1/lists/{id}/timeline", "Lists", "required", "Timeline for a list."},
	{"GET", "/api/v1/saved-searches", "Lists", "required", "List saved searches."},
	{"POST", "/api/v1/saved-searches", "Lists", "required", "Save a search query."},
	{"DELETE", "/api/v1/saved-searches/{id}", "Lists", "required", "Delete a saved search."},
	// Feeds / feedback / announcements
	{"GET", "/api/v1/feeds", "Feeds", "required", "List subscribed RSS/Atom feeds."},
	{"POST", "/api/v1/feeds", "Feeds", "required", "Subscribe to a feed URL (or site URL for auto-discovery)."},
	{"DELETE", "/api/v1/feeds/{id}", "Feeds", "required", "Unsubscribe a feed."},
	{"POST", "/api/v1/feeds/{id}/refresh", "Feeds", "required", "Refresh a feed now."},
	{"GET", "/api/v1/feeds/items", "Feeds", "required", "List feed items."},
	{"GET", "/api/v1/feeds/opml", "Feeds", "required", "Export subscriptions as OPML."},
	{"POST", "/api/v1/feeds/opml", "Feeds", "required", "Import OPML subscriptions."},
	{"POST", "/api/v1/feedback", "Feedback", "required", "Submit feedback."},
	{"GET", "/api/v1/feedback", "Feedback", "required", "List own feedback."},
	{"GET", "/api/v1/announcements", "Feedback", "optional", "List active, published (publish_at reached) and non-expired instance announcements."},
	// Web Push
	{"GET", "/api/v1/push/config", "Notifications", "required", "Web Push availability and VAPID public key."},
	{"GET", "/api/v1/push/subscriptions", "Notifications", "required", "List the current account's Web Push subscriptions."},
	{"POST", "/api/v1/push/subscriptions", "Notifications", "required", "Register or refresh a browser Web Push subscription (endpoint + p256dh/auth keys)."},
	{"DELETE", "/api/v1/push/subscriptions/{id}", "Notifications", "required", "Remove one of the current account's Web Push subscriptions."},
	{"GET", "/api/v1/push/preferences", "Notifications", "required", "Read notification-type toggles for Web Push."},
	{"PUT", "/api/v1/push/preferences", "Notifications", "required", "Update notification-type toggles for Web Push."},
	{"POST", "/api/v1/push/test", "Notifications", "required", "Send a test Web Push notification to the current account's subscriptions."},
	// Protocol integrations
	{"GET", "/api/v1/bridges", "Integrations", "public", "Instance bridge status (Nostr bridge identity)."},
	{"POST", "/api/v1/nostr/events", "Integrations", "required", "Broadcast a client-signed Nostr event (pubkey must match a verified linked identity)."},
	{"POST", "/api/v1/nostr/bridge/post", "Integrations", "required", "Publish a public text note via the instance Nostr bridge."},
	{"GET", "/api/v1/atproto/session", "Integrations", "required", "Current user's AT Protocol PDS session status (includes auth_method, oauth_available, persisted and persist_enabled)."},
	{"POST", "/api/v1/atproto/session", "Integrations", "required", "Log in with a per-user AT Protocol PDS session from handle/DID + app password (memory-only); auto-links a verified identity."},
	{"DELETE", "/api/v1/atproto/session", "Integrations", "required", "Log out of the current account's AT Protocol PDS session and delete any persisted OAuth tokens."},
	{"GET", "/api/v1/atproto/oauth/client-metadata.json", "Integrations", "public", "AT Protocol OAuth public client metadata document."},
	{"POST", "/api/v1/atproto/oauth/start", "Integrations", "required", "Start AT Protocol OAuth (DPoP + PKCE + PAR) for a handle or DID and return authorize_url."},
	{"GET", "/api/v1/atproto/oauth/callback", "Integrations", "public", "Complete AT Protocol OAuth, create the session (persisted when enabled) and auto-link the verified identity."},
	{"GET", "/api/v1/concrnt/communities", "Integrations", "public", "Discover public Concrnt communities."},
	{"POST", "/api/v1/concrnt/commit", "Integrations", "required", "Forward a client-signed Concrnt record/delete document."},
	{"GET", "/api/v1/matrix/rooms", "Integrations", "public", "List public Matrix rooms for configured homeservers."},
	{"GET", "/api/v1/matrix/rooms/{roomID}/messages", "Integrations", "public", "Read room messages mapped to KNOTIA posts."},
	{"GET", "/api/v1/integrations", "Integrations", "required", "List external chat integration providers (Linoa available; Fluxer/Zulip planned) and the current account connections."},
	{"POST", "/api/v1/integrations/{provider}/connect", "Integrations", "required", "Start an OAuth PKCE authorization for an external chat provider (Linoa)."},
	{"POST", "/api/v1/integrations/{provider}/credentials", "Integrations", "required", "Connect an external chat provider with a token or API key (Fluxer bot/user token, Zulip email + API key)."},
	{"GET", "/api/v1/integrations/{provider}/callback", "Integrations", "public", "OAuth callback for external chat providers."},
	{"DELETE", "/api/v1/integrations/{provider}/connection", "Integrations", "required", "Disconnect an external chat provider and revoke its tokens."},
	{"GET", "/api/v1/integrations/{provider}/me", "Integrations", "required", "Fetch the connected external user profile."},
	{"GET", "/api/v1/integrations/{provider}/discover", "Integrations", "required", "Discover public communities on the connected external service."},
	{"GET", "/api/v1/integrations/{provider}/communities", "Integrations", "required", "List external communities for the connected account."},
	{"POST", "/api/v1/integrations/{provider}/communities", "Integrations", "required", "Create an external community."},
	{"GET", "/api/v1/integrations/{provider}/communities/{communityID}", "Integrations", "required", "Get an external community with channels and permissions."},
	{"PATCH", "/api/v1/integrations/{provider}/communities/{communityID}", "Integrations", "required", "Update an external community."},
	{"DELETE", "/api/v1/integrations/{provider}/communities/{communityID}", "Integrations", "required", "Delete an external community."},
	{"POST", "/api/v1/integrations/{provider}/communities/{communityID}/join", "Integrations", "required", "Join an external community."},
	{"POST", "/api/v1/integrations/{provider}/communities/{communityID}/leave", "Integrations", "required", "Leave an external community."},
	{"GET", "/api/v1/integrations/{provider}/communities/{communityID}/members", "Integrations", "required", "List members of an external community."},
	{"GET", "/api/v1/integrations/{provider}/communities/{communityID}/invites", "Integrations", "required", "List invite codes for an external community."},
	{"POST", "/api/v1/integrations/{provider}/communities/{communityID}/invites", "Integrations", "required", "Create an invite code for an external community."},
	{"DELETE", "/api/v1/integrations/{provider}/communities/{communityID}/invites/{inviteID}", "Integrations", "required", "Revoke an invite code for an external community."},
	{"POST", "/api/v1/integrations/{provider}/communities/{communityID}/channels", "Integrations", "required", "Create a channel in an external community."},
	{"PATCH", "/api/v1/integrations/{provider}/channels/{channelID}", "Integrations", "required", "Update an external channel."},
	{"DELETE", "/api/v1/integrations/{provider}/channels/{channelID}", "Integrations", "required", "Delete an external channel."},
	{"GET", "/api/v1/integrations/{provider}/channels/{channelID}/topics", "Integrations", "required", "List topics in an external channel (Zulip)."},
	{"GET", "/api/v1/integrations/{provider}/channels/{channelID}/messages", "Integrations", "required", "List channel events/messages on the external service."},
	{"POST", "/api/v1/integrations/{provider}/channels/{channelID}/messages", "Integrations", "required", "Send a message to an external channel."},
	{"DELETE", "/api/v1/integrations/{provider}/messages/{eventID}", "Integrations", "required", "Delete an external message."},
	// Admin
	{"GET", "/api/v1/admin/overview", "Admin", "admin", "Instance statistics overview including the caller's admin role and scopes."},
	{"GET", "/api/v1/admin/login-attempts", "Admin", "admin", "Recent login attempts, failed counts and currently locked IPs (scope audit). Query: limit, failed_only, ip."},
	{"DELETE", "/api/v1/admin/login-attempts", "Admin", "admin", "Clear recent login attempts and per-IP failure counters (scope audit)."},
	{"GET", "/api/v1/admin/system", "Admin", "admin", "Runtime and store system status snapshot (version, uptime, goroutines, memory, SSE clients, store/media/delivery counts, plugin health, metrics settings)."},
	{"GET", "/api/v1/admin/webhooks", "Admin", "admin", "List outbound webhooks (secrets masked), event catalog and delivery summary."},
	{"POST", "/api/v1/admin/webhooks", "Admin", "admin", "Create an outbound webhook; returns the signing secret once."},
	{"PATCH", "/api/v1/admin/webhooks/{id}", "Admin", "admin", "Update a webhook (name, URL, events, enabled, optional secret)."},
	{"DELETE", "/api/v1/admin/webhooks/{id}", "Admin", "admin", "Delete a webhook (historical deliveries remain)."},
	{"POST", "/api/v1/admin/webhooks/{id}/test", "Admin", "admin", "Send a webhook.test event and return the delivery result."},
	{"POST", "/api/v1/admin/webhooks/{id}/rotate-secret", "Admin", "admin", "Rotate the webhook signing secret; returns the new secret once."},
	{"GET", "/api/v1/admin/webhooks/deliveries", "Admin", "admin", "Webhook delivery log (filter by webhook_id, status, limit)."},
	{"POST", "/api/v1/admin/webhooks/deliveries/{id}/retry", "Admin", "admin", "Resend a stored webhook delivery."},
	{"GET", "/api/v1/admin/emojis", "Admin", "admin", "List custom emoji catalog entries (including disabled) with category summary."},
	{"POST", "/api/v1/admin/emojis", "Admin", "admin", "Create a custom emoji catalog entry (shortcode, http(s)/media URL, category, enabled)."},
	{"PATCH", "/api/v1/admin/emojis/{shortcode}", "Admin", "admin", "Update a custom emoji URL, category or enabled state."},
	{"DELETE", "/api/v1/admin/emojis/{shortcode}", "Admin", "admin", "Delete a custom emoji catalog entry."},
	{"GET", "/api/v1/admin/users", "Admin", "admin", "List users with moderation metadata and counters."},
	{"GET", "/api/v1/admin/users/{id}", "Admin", "admin", "Get user detail with sessions, tokens, passkeys and recent audit."},
	{"PATCH", "/api/v1/admin/users/{id}", "Admin", "admin", "Change role (admin/moderator/operator/user; requires users.role), note, or suspend/unsuspend a user."},
	{"POST", "/api/v1/admin/users/{id}/2fa/reset", "Admin", "admin", "Reset a user's TOTP secret and recovery codes (requires users.reset scope; not for your own account)."},
	{"POST", "/api/v1/admin/users/{id}/password-reset", "Admin", "admin", "Issue a one-time password reset code (30 minutes)."},
	{"POST", "/api/v1/admin/users/{id}/revoke-sessions", "Admin", "admin", "Revoke all login sessions of a user."},
	{"POST", "/api/v1/admin/users/{id}/revoke-tokens", "Admin", "admin", "Revoke all API tokens of a user."},
	{"DELETE", "/api/v1/admin/users/{id}/tokens/{tokenId}", "Admin", "admin", "Revoke a single API token of a user."},
	{"DELETE", "/api/v1/admin/users/{id}/passkeys/{passkeyId}", "Admin", "admin", "Delete a passkey of a user."},
	{"POST", "/api/v1/admin/users/{id}/anonymize", "Admin", "admin", "Anonymize and disable an account (requires username confirmation)."},
	{"GET", "/api/v1/admin/settings", "Admin", "admin", "Read instance settings (secrets masked)."},
	{"PATCH", "/api/v1/admin/settings", "Admin", "admin", "Update instance settings."},
	{"POST", "/api/v1/admin/settings/reset", "Admin", "admin", "Reset selected settings (or all non-required) to defaults."},
	{"GET", "/api/v1/admin/settings/export", "Admin", "admin", "Export non-secret settings as JSON."},
	{"POST", "/api/v1/admin/settings/import", "Admin", "admin", "Import settings values (secrets skipped)."},
	{"POST", "/api/v1/admin/maintenance", "Admin", "admin", "Enable or disable maintenance mode with an optional message."},
	{"GET", "/api/v1/admin/backup", "Admin", "admin", "Download a full JSON state snapshot backup."},
	{"POST", "/api/v1/admin/restore", "Admin", "admin", "Restore a JSON state snapshot (requires confirm RESTORE and re-auth)."},
	{"GET", "/api/v1/admin/media", "Admin", "admin", "List media for the admin library (filter by orphan/referenced, kind, search, sort, limit/offset)."},
	{"GET", "/api/v1/admin/media/stats", "Admin", "admin", "Media usage, kind breakdown and orphan statistics."},
	{"POST", "/api/v1/admin/media/cleanup", "Admin", "admin", "Delete orphan media older than an optional threshold or specific selected orphan ids."},
	{"GET", "/api/v1/admin/relays", "Admin", "admin", "List configured protocol relays."},
	{"POST", "/api/v1/admin/relays", "Admin", "admin", "Add a relay."},
	{"PATCH", "/api/v1/admin/relays/{id}", "Admin", "admin", "Enable/disable a relay."},
	{"DELETE", "/api/v1/admin/relays/{id}", "Admin", "admin", "Remove a relay."},
	{"GET", "/api/v1/admin/plugins", "Admin", "admin", "List external adapter plugin configurations (tokens masked) with aggregate health summary."},
	{"PUT", "/api/v1/admin/plugins", "Admin", "admin", "Validate, persist and live-reload external adapter plugins."},
	{"POST", "/api/v1/admin/plugins/{protocol}/reset", "Admin", "admin", "Reset a plugin's sandbox circuit breaker, rate limit bucket and cached capabilities."},
	{"POST", "/api/v1/admin/plugins/{protocol}/test", "Admin", "admin", "Run a live connectivity probe against a plugin and report latency, capabilities and health."},
	{"POST", "/api/v1/admin/plugins/test-all", "Admin", "admin", "Run live connectivity probes for every configured plugin and return per-plugin outcomes and counts."},
	{"GET", "/api/v1/admin/deliveries", "Admin", "admin", "Admin delivery log with summary and per-domain statistics (filter by status/protocol/domain/dead_letter)."},
	{"GET", "/api/v1/admin/deliveries/{id}", "Admin", "admin", "Get delivery detail and retry availability."},
	{"POST", "/api/v1/admin/deliveries/{id}/retry", "Admin", "admin", "Retry a single failed or dead-lettered KNP delivery immediately."},
	{"POST", "/api/v1/admin/deliveries/retry", "Admin", "admin", "Bulk retry dead letters ({dead_letter:true}) or selected delivery IDs ({ids})."},
	{"POST", "/api/v1/admin/federation/block", "Admin", "admin", "Add a domain to the federation block list with an optional reason."},
	{"GET", "/api/v1/admin/audit", "Admin", "admin", "Admin audit log with q/action/actor/target/from/to filters and format=json|csv export."},
	{"POST", "/api/v1/admin/reauth", "Admin", "admin", "Verify the admin password and issue a 15-minute step-up token (X-Admin-Reauth)."},
	{"GET", "/api/v1/admin/registration", "Admin", "admin", "Registration policy, pending approvals and invite codes."},
	{"PUT", "/api/v1/admin/registration", "Admin", "admin", "Update the registration policy (open/approval/invite/closed)."},
	{"POST", "/api/v1/admin/registration/pending/{id}/approve", "Admin", "admin", "Approve a pending registration."},
	{"POST", "/api/v1/admin/registration/pending/{id}/reject", "Admin", "admin", "Reject a pending registration."},
	{"GET", "/api/v1/admin/invites", "Admin", "admin", "List invite codes."},
	{"POST", "/api/v1/admin/invites", "Admin", "admin", "Create an invite code (note, max_uses, expires_in_hours)."},
	{"DELETE", "/api/v1/admin/invites/{id}", "Admin", "admin", "Revoke an invite code."},
}

func (s *Server) handleAPIMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":         "KNOTIA",
		"version":      release.CurrentVersion,
		"api_version":  "v1",
		"domain":       s.domain,
		"instance_url": s.instanceURL,
		"protocols":    []string{"knotia", "activitypub", "nostr", "atproto", "concrnt", "matrix", "rss", "atom"},
		"features": []string{
			"timeline", "posts", "targets", "crossposts", "media", "direct_messages",
			"drafts", "lists", "feeds", "search", "notifications", "sse",
			"knp", "activitypub", "nostr", "atproto", "concrnt", "matrix",
			"nostr_bridge", "account_export", "account_migration", "admin",
		},
		"links": map[string]string{
			"docs":         "/api/docs",
			"openapi":      "/api/openapi.json",
			"stream":       "/api/v1/stream",
			"capabilities": "/api/v1/capabilities",
			"updates":      "/api/v1/updates",
			"sdk":          "sdk/src/index.ts (@knotia/sdk)",
			"health":       "/healthz",
		},
		"registration": s.registrationPolicyInfo(),
		"integrations": s.integrationProviderDescriptors(),
		"server_time":  s.clock().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAPIDocs(w http.ResponseWriter, r *http.Request) {
	byTag := make(map[string][]apiEndpointDoc)
	tags := make([]string, 0)
	for _, ep := range apiEndpointDocs {
		if _, ok := byTag[ep.Tag]; !ok {
			tags = append(tags, ep.Tag)
		}
		byTag[ep.Tag] = append(byTag[ep.Tag], ep)
	}
	sort.Strings(tags)
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`)
	b.WriteString(`<title>KNOTIA API Reference</title><style>
body{font-family:ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif;background:#0f1117;color:#e6e9ef;margin:0;line-height:1.55}
main{max-width:1000px;margin:0 auto;padding:32px 20px 80px}
h1{color:#8ea8ff;margin-bottom:4px}h2{margin-top:32px;border-bottom:1px solid #2a2f3a;padding-bottom:6px}
code{background:#1a1e28;padding:2px 6px;border-radius:5px;color:#b9c8ff;font-size:.9em}
pre{background:#1a1e28;padding:14px;border-radius:10px;overflow:auto}
table{width:100%;border-collapse:collapse;font-size:14px}td,th{padding:7px 8px;border-bottom:1px solid #232837;text-align:left;vertical-align:top}
.method{font-family:ui-monospace,monospace;font-weight:700;border-radius:5px;padding:2px 6px;font-size:12px}
.GET{background:#153a2a;color:#7ee2a8}.POST{background:#1e335c;color:#93b8ff}.PATCH{background:#47351a;color:#ffd28a}.DELETE{background:#4a1f24;color:#ff9da7}.PUT{background:#3b2453;color:#d3a6ff}
.muted{color:#93a0b8}.badge{font-size:11px;color:#93a0b8;border:1px solid #343b4d;border-radius:999px;padding:1px 7px;margin-left:6px}
a{color:#8ea8ff}
</style></head><body><main>`)
	b.WriteString(`<h1>KNOTIA API Reference</h1><p class="muted">Beyond Protocol Boundaries. REST API v1 · running version ` + html.EscapeString(release.CurrentVersion) + `</p>`)
	b.WriteString(`<p>Machine-readable metadata: <a href="/api/v1/meta"><code>GET /api/v1/meta</code></a> · OpenAPI 3.1: <a href="/api/openapi.json"><code>GET /api/openapi.json</code></a></p>`)
	b.WriteString(`<h2>Authentication</h2><p>Use an API token (<code>POST /api/v1/auth/tokens</code>) as <code>Authorization: Bearer ktk_…</code>, or use the session cookie from <code>/api/v1/auth/login</code>. Most read endpoints are public or accept optional auth for viewer state.</p>`)
	b.WriteString(`<pre>curl -H "Authorization: Bearer $KNOTIA_TOKEN" ` + html.EscapeString(strings.TrimRight(s.instanceURL, "/")+"/api/v1/timeline") + `</pre>`)
	b.WriteString(`<h2>Errors</h2><p>Errors use <code>{"error":{"code":"invalid_input","message":"…"}}</code> with the matching HTTP status (400, 401, 403, 404, 409, 429, 502).</p>`)
	b.WriteString(`<h2>JavaScript / TypeScript SDK</h2><pre>import { KnotiaClient } from '@knotia/sdk';
const client = new KnotiaClient({ baseUrl: '` + html.EscapeString(strings.TrimRight(s.instanceURL, "/")) + `', token: process.env.KNOTIA_TOKEN });
const { posts } = await client.timeline({ scope: 'global' });
const created = await client.createPost({ content: 'Hello from the SDK', targets: ['knotia', 'activitypub'] });</pre>`)
	b.WriteString(`<h2>Realtime</h2><p><code>GET /api/v1/stream</code> is a Server-Sent Events stream; <code>client.streamUrl()</code> builds the URL with an optional token and visible protocol headers.</p>`)
	for _, tag := range tags {
		b.WriteString(`<h2>` + html.EscapeString(tag) + `</h2><table><thead><tr><th>Method</th><th>Path</th><th>Auth</th><th>Description</th></tr></thead><tbody>`)
		for _, ep := range byTag[tag] {
			auth := ep.Auth
			if auth == "optional" {
				auth = "optional"
			}
			b.WriteString(`<tr><td><span class="method ` + html.EscapeString(ep.Method) + `">` + html.EscapeString(ep.Method) + `</span></td><td><code>` + html.EscapeString(ep.Path) + `</code></td><td>` + html.EscapeString(auth) + `</td><td>` + html.EscapeString(ep.Description) + `</td></tr>`)
		}
		b.WriteString(`</tbody></table>`)
	}
	b.WriteString(`<p class="muted" style="margin-top:40px">Generated at request time from the server's endpoint catalog. See <code>specifications/api/rest-api.md</code> and <code>sdk/src/index.ts</code>.</p></main></body></html>`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func openAPIOperationID(method, path string) string {
	clean := strings.NewReplacer("/", "_", "{", "", "}", "", "-", "_").Replace(path)
	return strings.ToLower(method) + strings.TrimRight(clean, "_")
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	paths := make(map[string]map[string]any)
	sec := []map[string][]string{{"bearerAuth": {}}}
	for _, ep := range apiEndpointDocs {
		method := strings.ToLower(ep.Method)
		op := map[string]any{
			"tags":        []string{ep.Tag},
			"summary":     ep.Description,
			"description": ep.Description,
			"operationId": openAPIOperationID(ep.Method, ep.Path),
			"responses": map[string]any{
				"200": map[string]any{"description": "Success"},
				"default": map[string]any{
					"description": "Error",
					"content": map[string]any{"application/json": map[string]any{
						"schema": map[string]any{"$ref": "#/components/schemas/Error"},
					}},
				},
			},
		}
		if ep.Auth == "required" || ep.Auth == "admin" {
			op["security"] = sec
		}
		if ep.Method == "POST" || ep.Method == "PATCH" || ep.Method == "PUT" || ep.Method == "DELETE" {
			op["requestBody"] = map[string]any{
				"required": false,
				"content": map[string]any{
					"application/json": map[string]any{"schema": map[string]any{"type": "object", "additionalProperties": true}},
				},
			}
		}
		if strings.Contains(ep.Path, "{") {
			params := make([]map[string]any, 0)
			for _, part := range strings.Split(ep.Path, "/") {
				if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
					name := strings.Trim(part, "{}")
					params = append(params, map[string]any{
						"name": name, "in": "path", "required": true,
						"schema": map[string]any{"type": "string"},
					})
				}
			}
			op["parameters"] = params
		}
		if _, ok := paths[ep.Path]; !ok {
			paths[ep.Path] = make(map[string]any)
		}
		paths[ep.Path][method] = op
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "KNOTIA API",
			"version":     release.CurrentVersion,
			"description": "KNOTIA REST API v1 — decentralized social networking across KNOTIA, ActivityPub, Nostr, AT Protocol, Concrnt and Matrix.",
			"license":     map[string]any{"name": "AGPL-3.0"},
		},
		"servers": []map[string]any{{"url": strings.TrimRight(s.instanceURL, "/")}},
		"tags": func() []map[string]string {
			seen := make(map[string]bool)
			out := make([]map[string]string, 0)
			for _, ep := range apiEndpointDocs {
				if !seen[ep.Tag] {
					seen[ep.Tag] = true
					out = append(out, map[string]string{"name": ep.Tag})
				}
			}
			return out
		}(),
		"paths": paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{"type": "http", "scheme": "bearer", "bearerFormat": "KNOTIA API token"},
				"cookieAuth": map[string]any{"type": "apiKey", "in": "cookie", "name": "knotia_session"},
			},
			"schemas": map[string]any{
				"Error": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"error": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"code":    map[string]any{"type": "string"},
								"message": map[string]any{"type": "string"},
							},
							"required": []string{"code", "message"},
						},
					},
					"required": []string{"error"},
				},
			},
		},
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(doc)
}
