export type Protocol =
	| 'knotia'
	| 'activitypub'
	| 'nostr'
	| 'atproto'
	| 'concrnt'
	| 'matrix'
	| 'rss'
	| 'atom';

export interface Author {
	protocol: Protocol;
	id: string;
	handle?: string;
	display_name?: string;
	avatar_url?: string;
	instance?: string;
	local_account_id?: string;
}

export interface Source {
	protocol: Protocol;
	canonical_object_id: string;
	source_object_id?: string;
	source_author_id?: string;
	source_instance?: string;
	original_timestamp: string;
	received_timestamp: string;
	signature_reference?: string;
}

export interface Attachment {
	url: string;
	media_type?: string;
	description?: string;
	width?: number;
	height?: number;
}

export interface Tag {
	type: string;
	name: string;
	href?: string;
}

export interface CommunityInfo {
	uri: string;
	protocol: string;
	name?: string;
	shortname?: string;
	description?: string;
	banner?: string;
	icon?: string;
	server?: string;
}

export interface PollOption {
	id: string;
	text: string;
	votes: number;
}

export interface Poll {
	id: string;
	options: PollOption[];
	multiple?: boolean;
	expires_at?: string;
	created_at: string;
}

export interface ViewerPoll {
	total_votes: number;
	expired: boolean;
	my_votes?: string[];
}

export interface Post {
	id: string;
	author: Author;
	content: string;
	content_warning?: string;
	visibility: string;
	created_at: string;
	updated_at?: string;
	edited?: boolean;
	in_reply_to?: string;
	quoted_post_id?: string;
	poll?: Poll;
	attachments?: Attachment[];
	tags?: Tag[];
	mentions?: string[];
	emoji_urls?: Record<string, string>;
	community?: CommunityInfo;
	source: Source;
}

export interface ReactionProtocolSummary {
	likes: number;
	emojis?: Record<string, number>;
	reposts: number;
}

export interface ReactionSummary {
	likes: number;
	emojis?: Record<string, number>;
	emoji_urls?: Record<string, string>;
	reposts: number;
	by_protocol?: Record<string, ReactionProtocolSummary>;
	viewer_liked?: boolean;
	viewer_reposted?: boolean;
	viewer_emojis?: string[];
	viewer_like_event_id?: string;
	viewer_repost_event_id?: string;
	viewer_emoji_event_ids?: Record<string, string>;
}

export interface InteractionResponse {
	reaction?: unknown;
	delivery?: Delivery;
	removed?: boolean;
	summary: ReactionSummary;
}

export interface PostView extends Post {
	reactions: ReactionSummary;
	quoted_post?: PostView;
	viewer_poll?: ViewerPoll;
	bookmarked?: boolean;
	bookmark_folder?: string;
	thread_root_id?: string;
	viewer_thread_muted?: boolean;
	viewer_thread_mute_id?: string;
}

export interface DMParticipant {
	id: string;
	username: string;
	handle: string;
	display_name: string;
	avatar_url?: string;
}

export interface DirectMessage {
	id: string;
	conversation_id: string;
	sender_id: string;
	sender: Author;
	content: string;
	attachments?: Attachment[];
	created_at: string;
}

export interface DMConversation {
	id: string;
	kind: 'direct' | 'group' | string;
	title?: string;
	display_title: string;
	participants: DMParticipant[];
	other_participants: DMParticipant[];
	last_message?: DirectMessage;
	unread_count: number;
	created_at: string;
	updated_at: string;
}

export interface IntegrationProviderInfo {
	id: string;
	name: string;
	status: 'available' | 'planned' | string;
	description: string;
	auth_type?: string;
	scopes?: string[];
	capabilities?: string[];
	planned_capabilities?: string[];
	docs_url?: string;
	notes?: string;
	redirect_uri?: string;
	default_server_url?: string;
	default_client_id?: string;
	callback_path?: string;
}

export interface IntegrationConnectionInfo {
	id: string;
	provider: string;
	server_url: string;
	api_base?: string;
	client_id: string;
	auth_mode?: string;
	token_kind?: string;
	external_user_id?: string;
	external_handle?: string;
	external_display_name?: string;
	external_avatar_url?: string;
	scope?: string;
	connected: boolean;
	needs_reconnect: boolean;
	last_error?: string;
	token_expires_at?: string;
	created_at: string;
	updated_at: string;
}

export interface IntegrationsResponse {
	providers: IntegrationProviderInfo[];
	connections: IntegrationConnectionInfo[];
	count: number;
	connected: number;
	linoa_docs?: string;
	instance_base?: string;
}

export interface IntegrationConnectResponse {
	provider: string;
	authorize_url: string;
	redirect_uri: string;
	server_url: string;
	client_id: string;
	scope: string;
	server_name?: string;
}

export interface LinoaUser {
	user_id: string;
	handle: string;
	display_name: string;
	avatar?: unknown;
	home_server?: string;
	is_server_admin?: boolean;
}

export interface LinoaChannel {
	channel_id: string;
	name: string;
	topic?: string | null;
	category?: string | null;
	position: number;
	visibility?: string;
	allowed_roles?: string[];
	overrides?: unknown[];
	slowmode_seconds?: number;
}

export interface LinoaRole {
	role_id: string;
	name: string;
	color?: string | null;
	position: number;
	permissions?: string[];
	mentionable?: boolean;
}

export interface LinoaCommunity {
	community_id: string;
	handle?: string;
	name: string;
	description?: string;
	icon?: unknown;
	visibility?: string;
	join_policy?: string;
	owner?: string;
	member_count?: number;
	latest_seq?: number;
	permissions?: string[];
	channels?: LinoaChannel[];
	roles?: LinoaRole[];
	is_remote?: boolean;
	authority?: unknown;
}

export interface LinoaCommunityDetail {
	community: LinoaCommunity;
	membership?: unknown;
}

export interface LinoaInvite {
	invite_id: string;
	code: string;
	community_id?: string;
	creator_handle?: string;
	max_uses?: number | null;
	uses?: number;
	expires_at?: string | null;
	revoked?: boolean;
	created_at?: string;
	url?: string;
}

export interface LinoaMember {
	user: {
		user_id: string;
		handle: string;
		profile?: { display_name?: string; avatar?: unknown };
	};
	roles?: string[];
	home_server?: string;
	joined_at?: string;
	timed_out_until?: string | null;
}

export interface LinoaEvent {
	event_id: string;
	community_id?: string;
	channel_id?: string;
	seq?: number;
	type: string;
	actor?: string;
	created_at?: string;
	payload?: Record<string, unknown> | null;
}

export interface LinoaMessagesResponse {
	events: LinoaEvent[];
	has_more?: boolean;
	latest_seq?: number;
}

export interface DraftPoll {
	options: string[];
	multiple?: boolean;
	expires_in?: number;
}

export interface DraftInfo {
	id: string;
	account_id: string;
	content: string;
	content_warning?: string;
	visibility: string;
	attachments?: Attachment[];
	quoted_post_id?: string;
	poll?: DraftPoll;
	scheduled_at?: string;
	status: 'draft' | 'scheduled' | 'failed' | string;
	error?: string;
	created_at: string;
	updated_at: string;
}

export interface DraftPayload {
	content: string;
	content_warning?: string;
	visibility: string;
	attachments?: Attachment[];
	quoted_post_id?: string;
	poll?: DraftPoll;
	scheduled_at?: string | null;
}

export interface ListMemberInfo {
	id: string;
	list_id: string;
	author: Author;
	created_at: string;
}

export interface UserListInfo {
	id: string;
	account_id: string;
	title: string;
	description?: string;
	member_count: number;
	members?: ListMemberInfo[];
	contains_member_id?: string;
	created_at: string;
	updated_at: string;
}

export interface SavedSearchInfo {
	id: string;
	account_id: string;
	query: string;
	created_at: string;
}

export interface FeedbackReporter {
	id: string;
	username?: string;
	handle?: string;
	display_name?: string;
	avatar_url?: string;
}

export interface FeedbackInfo {
	id: string;
	account_id: string;
	category: 'bug' | 'feature' | 'other' | string;
	subject?: string;
	message: string;
	status: 'open' | 'in_progress' | 'resolved' | 'dismissed' | string;
	admin_reply?: string;
	admin_id?: string;
	created_at: string;
	updated_at: string;
	reporter?: FeedbackReporter;
}

export interface AnnouncementInfo {
	id: string;
	title: string;
	body: string;
	active: boolean;
	created_by: string;
	created_at: string;
	updated_at: string;
	publish_at?: string;
	expires_at?: string;
}

export interface MuteInfo {
	id: string;
	account_id: string;
	kind: 'account' | 'keyword' | 'thread' | string;
	post_id?: string;
	post_preview?: string;
	target_id?: string;
	local_account_id?: string;
	handle?: string;
	display_name?: string;
	protocol?: Protocol;
	keyword?: string;
	created_at: string;
}

export interface BlockInfo {
	id: string;
	account_id: string;
	target_id: string;
	local_account_id?: string;
	handle?: string;
	display_name?: string;
	protocol?: Protocol;
	created_at: string;
}

export interface PostRevision {
	id: string;
	post_id: string;
	content: string;
	content_warning?: string;
	attachments?: Attachment[];
	poll?: Poll;
	editor_account_id?: string;
	created_at: string;
}

export interface AccountImportSummary {
	profile: boolean;
	posts: number;
	posts_skipped: number;
	feeds: number;
	feeds_skipped: number;
	timeline_views: number;
	timeline_views_skipped: number;
	following: number;
	following_skipped: number;
	media: number;
	media_skipped: number;
	dm_conversations: number;
	dm_conversations_skipped: number;
	dm_messages: number;
	dm_messages_skipped: number;
}

export interface AccountImportResult {
	account: Account;
	imported: AccountImportSummary;
	errors: string[];
	dm_unmatched_peers?: string[];
	source_url?: string;
}

export interface LinkedIdentity {
	id: string;
	account_id: string;
	protocol: Protocol;
	identifier: string;
	display_handle?: string;
	instance?: string;
	verified: boolean;
}

export interface ProfileLink {
	label: string;
	url: string;
}

export interface EmailQuietHours {
	enabled: boolean;
	start: string;
	end: string;
	timezone_offset_minutes: number;
}

export interface AccountEmailStatus {
	email: string;
	verified: boolean;
	pending_email?: string;
	verified_at?: string;
	code_expires_at?: string;
	notify_types?: Record<string, boolean>;
	frequency?: string;
	quiet_hours?: EmailQuietHours;
}

export interface EmailFrequencyOption {
	value: string;
	label: string;
}

export interface EmailPreferencesResponse {
	types: Record<string, boolean>;
	defaults?: Record<string, boolean>;
	frequency?: string;
	options?: EmailFrequencyOption[];
	quiet_hours?: EmailQuietHours;
}

export interface CaptchaConfig {
	enabled: boolean;
	provider: string;
	site_key: string;
	recaptcha_mode?: string;
}

export interface Account {
	id: string;
	username: string;
	handle: string;
	display_name: string;
	bio?: string;
	links?: ProfileLink[];
	avatar_url?: string;
	header_url?: string;
	pinned_post_id?: string;
	role?: string;
	admin_scopes?: string[];
	two_factor_enrollment_required?: boolean;
	disabled?: boolean;
	created_at: string;
	moved_to_handle?: string;
	moved_to_account_id?: string;
	moved_to_actor_url?: string;
	moved_at?: string;
	also_known_as?: string[];
	linked_identities: LinkedIdentity[];
	stats?: { posts: number; following: number; followers: number };
	is_following?: boolean;
	follow_id?: string;
	actor_url?: string;
}

export interface AdminUser extends Account {
	admin_note?: string;
	disabled_reason?: string;
	disabled_until?: string;
	disabled_at?: string;
	last_login_at?: string;
	last_post_at?: string;
	session_count: number;
	token_count: number;
	passkey_count: number;
	media_count: number;
	media_bytes: number;
	two_factor_enabled?: boolean;
	recovery_codes_remaining?: number;
}

export interface AdminUserSession {
	id: string;
	account_id: string;
	created_at: string;
	expires_at: string;
}

export interface AdminUserPasskey {
	id: string;
	name?: string;
	created_at: string;
	last_used_at?: string;
}

export interface AdminUserDetail extends AdminUser {
	sessions: AdminUserSession[];
	tokens: APITokenInfo[];
	passkeys: AdminUserPasskey[];
	recent_audit: AuditEntry[];
}

export interface FollowInfo {
	id: string;
	follower: Author;
	followee: Author;
	protocol: Protocol;
	created_at: string;
}

export interface ThreadReply {
	post: PostView;
	depth: number;
}

export interface TrendTag {
	name: string;
	count: number;
}

export interface AuthResponse {
	account: Account;
	token: string;
}

export interface LoginResponse {
	account?: Account;
	token?: string;
	totp_required?: boolean;
	challenge_token?: string;
	expires_at?: string;
	used_recovery_code?: boolean;
	recovery_codes_remaining?: number;
}

export interface TwoFactorStatus {
	totp_enabled: boolean;
	recovery_codes_remaining: number;
	setup_pending?: boolean;
}

export interface TOTPSetupResponse {
	secret: string;
	otpauth_url: string;
	expires_at: string;
	qr_svg?: string;
}

export interface TOTPConfirmResponse {
	enabled: boolean;
	recovery_codes: string[];
	recovery_codes_remaining: number;
}

export interface PendingRegistrationInfo {
	id: string;
	username: string;
	handle: string;
	display_name: string;
	bio?: string;
	avatar_url?: string;
	invite_code?: string;
	created_at: string;
}

export interface RegisterPendingResponse {
	pending: true;
	pending_registration: PendingRegistrationInfo;
	message?: string;
}

export type RegisterResponse = AuthResponse | RegisterPendingResponse;

export interface RegistrationPolicyInfo {
	policy: 'open' | 'approval' | 'invite' | 'closed' | string;
	configured_policy?: string;
	bootstrap: boolean;
	open: boolean;
	approval_required: boolean;
	invite_required: boolean;
	closed: boolean;
	maintenance_mode?: boolean;
}

export interface InviteInfo {
	id: string;
	code: string;
	note?: string;
	max_uses: number;
	used_count: number;
	created_by?: string;
	created_at: string;
	expires_at?: string;
	revoked_at?: string;
	active: boolean;
	status: 'active' | 'used_up' | 'expired' | 'revoked' | string;
}

export interface AdminRegistrationResponse {
	policy: string;
	effective_policy?: string;
	bootstrap: boolean;
	pending: PendingRegistrationInfo[];
	pending_count: number;
	invites: InviteInfo[];
	invites_count: number;
}

export interface PasskeyInfo {
	id: string;
	name?: string;
	created_at: string;
	last_used_at?: string;
}

export interface APITokenInfo {
	id: string;
	account_id: string;
	name: string;
	prefix: string;
	scopes?: string[];
	allowed_ips?: string[];
	expires_at?: string;
	created_at: string;
	last_used_at?: string;
}

export interface SessionInfo {
	id: string;
	current: boolean;
	user_agent?: string;
	ip?: string;
	new_device?: boolean;
	trusted?: boolean;
	created_at: string;
	expires_at: string;
	last_used_at?: string;
}

export interface NotificationItem {
	id: string;
	account_id: string;
	type: string;
	post_id?: string;
	conversation_id?: string;
	feedback_id?: string;
	actor: Author;
	summary?: string;
	read: boolean;
	created_at: string;
}

export interface PushConfigInfo {
	enabled: boolean;
	public_key?: string;
	subject?: string;
}

export interface PushSubscriptionInfo {
	id: string;
	endpoint: string;
	user_agent?: string;
	created_at: string;
	last_used_at?: string;
	failure_count?: number;
}

export interface PushPreferencesResponse {
	types: Record<string, boolean>;
	updated_at?: string;
}

export interface PushTestResponse {
	sent: number;
	failed: number;
	removed: number;
	subscriptions: number;
}

export interface FeedInfo {
	id: string;
	account_id: string;
	url: string;
	title?: string;
	site_url?: string;
	protocol: Protocol;
	last_fetched_at?: string;
	last_success_at?: string;
	hub_url?: string;
	websub_active?: boolean;
	include_keywords?: string[];
	exclude_keywords?: string[];
	require_media?: boolean;
	last_status?: 'ok' | 'error' | string;
	last_error?: string;
	created_at: string;
}

export interface Delivery {
	id: string;
	account_id?: string;
	post_id?: string;
	protocol: Protocol;
	capability: string;
	target?: string;
	status: 'delivered' | 'partial' | 'failed' | 'refused';
	reason?: string;
	remote_object_id?: string;
	lossy?: boolean;
	attempts?: number;
	next_attempt_at?: string;
	dead_letter?: boolean;
	created_at: string;
}

export interface DeliverySummary {
	total: number;
	delivered: number;
	failed: number;
	refused: number;
	partial: number;
	dead_letters: number;
	pending_retries: number;
}

export interface DomainDeliveryStats {
	domain: string;
	total: number;
	delivered: number;
	failed: number;
	refused: number;
	partial: number;
	dead_letters: number;
	pending_retries: number;
	last_delivery_at?: string;
}

export interface DeliveryDetailResponse {
	delivery: Delivery;
	domain: string;
	retryable: boolean;
}

export interface DeliveryRetryResult {
	id: string;
	attempted: boolean;
	delivered: boolean;
	status?: string;
	reason?: string;
	error?: string;
}

export interface DeliveryBulkRetryResponse {
	attempted: number;
	delivered: number;
	failed: number;
	skipped: number;
	truncated: number;
	results: DeliveryRetryResult[];
}

export interface TimelineViewInfo {
	id: string;
	account_id: string;
	name: string;
	protocols: Protocol[];
	created_at: string;
}

export interface UpdateSection {
	title: string;
	items: string[];
}

export interface UpdateInfo {
	version: string;
	released_at: string;
	title: string;
	summary?: string;
	sections: UpdateSection[];
}

export interface UpdatesResponse {
	version: string;
	count: number;
	latest?: UpdateInfo;
	updates: UpdateInfo[];
}

export interface PluginErrorRecord {
	at: string;
	op?: string;
	message: string;
}

export interface PluginSandboxStatus {
	protocol: string;
	state: 'healthy' | 'degraded' | 'suspended' | string;
	requests: number;
	failures: number;
	consecutive_failures: number;
	last_error?: string;
	last_latency_ms?: number;
	last_success_at?: string;
	last_failure_at?: string;
	suspended_until?: string;
	recent_errors?: PluginErrorRecord[];
	allowed_capabilities?: string[];
	allow_private_network?: boolean;
	max_requests_per_minute: number;
}

export interface PluginHealthSummary {
	total: number;
	healthy: number;
	degraded: number;
	suspended: number;
	unknown: number;
	requests: number;
	successful: number;
	failures: number;
}

export interface PluginTestOutcome {
	protocol: string;
	display_name?: string;
	ok: boolean;
	latency_ms: number;
	capabilities?: string[];
	error?: string;
	status: PluginSandboxStatus;
}

export interface AdminPluginTestAllResponse {
	results: PluginTestOutcome[];
	count: number;
	ok_count: number;
	failed_count: number;
	tested_at: string;
}

export interface PluginConfigInfo {
	protocol: string;
	display_name?: string;
	base_url: string;
	timeout_seconds?: number;
	token_set: boolean;
	allow_private_network?: boolean;
	allowed_capabilities?: string[];
	max_requests_per_minute?: number;
	status?: PluginSandboxStatus;
}

export interface AdminPluginsResponse {
	path: string;
	plugins: PluginConfigInfo[];
	count: number;
	summary?: PluginHealthSummary;
}

export interface PluginConfigInput {
	protocol: string;
	display_name?: string;
	base_url: string;
	token?: string;
	clear_token?: boolean;
	timeout_seconds?: number;
	allow_private_network?: boolean;
	allowed_capabilities?: string[];
	max_requests_per_minute?: number;
}

export interface RelayInfo {
	id: string;
	protocol: 'activitypub' | 'nostr' | 'atproto' | string;
	url: string;
	label?: string;
	enabled: boolean;
	created_at: string;
	follow_id?: string;
	follow_sent_at?: string;
	accepted_at?: string;
}

export interface AdminSettingItem {
	key: string;
	env: string;
	label: string;
	description: string;
	type: 'string' | 'password' | 'bool' | 'duration' | 'select' | string;
	options?: string[];
	runtime: boolean;
	required?: boolean;
	warning?: string;
	value: string;
	default: string;
	source: 'config' | 'env' | 'default' | string;
}

export interface AdminSettingGroup {
	name: string;
	items: AdminSettingItem[];
}

export interface AdminSettingsResponse {
	config_file: string;
	groups: AdminSettingGroup[];
	values: Record<string, string>;
	count: number;
}

export interface AdminMediaStats {
	storage: string;
	count: number;
	total_bytes: number;
	referenced_count: number;
	referenced_bytes: number;
	orphan_count: number;
	orphan_bytes: number;
	oldest_orphan_at?: string;
	types?: { kind: string; count: number; bytes: number }[];
}

export interface AdminMediaItem {
	id: string;
	account_id: string;
	filename?: string;
	content_type: string;
	size: number;
	width?: number;
	height?: number;
	storage?: string;
	created_at: string;
	url: string;
	referenced: boolean;
	kind: string;
	account_handle?: string;
	account_username?: string;
}

export interface AdminMediaListResponse {
	media: AdminMediaItem[];
	count: number;
	total: number;
	offset: number;
	limit: number;
	filter: string;
	kind: string;
	q: string;
	sort: string;
	orphan_count: number;
	referenced_count: number;
	listed_at?: string;
}

export interface FederationEntry {
	domain: string;
	reason?: string;
	added_at?: string;
	added_by?: string;
}

export interface FederationPolicy {
	mode: 'open' | 'allowlist' | string;
	blocked: string[];
	allowed: string[];
	blocked_entries?: FederationEntry[];
	allowed_entries?: FederationEntry[];
}

export interface ReportItem {
	id: string;
	reporter_account_id: string;
	target_type: 'post' | 'account' | string;
	target_id: string;
	reason: string;
	status: 'open' | 'resolved' | 'dismissed' | string;
	resolution_note?: string;
	resolved_by?: string;
	created_at: string;
	resolved_at?: string;
}

export interface AuditEntry {
	id: string;
	actor_id: string;
	actor_handle?: string;
	action: string;
	target_type?: string;
	target_id?: string;
	detail?: string;
	created_at: string;
}

export interface AdminAuditQuery {
	q?: string;
	action?: string;
	actor?: string;
	target_type?: string;
	target_id?: string;
	from?: string;
	to?: string;
	limit?: number;
}

export interface AdminAuditResponse {
	entries: AuditEntry[];
	count: number;
	actions?: string[];
}

export interface LoginAttemptInfo {
	id: string;
	ip: string;
	username?: string;
	success: boolean;
	reason?: string;
	user_agent?: string;
	created_at: string;
}

export interface LockedIPInfo {
	ip: string;
	failures: number;
	retry_after_seconds: number;
}

export interface AdminLoginAttemptsResponse {
	attempts: LoginAttemptInfo[];
	count: number;
	failed_count: number;
	locked_ips: LockedIPInfo[];
	settings: { ip_failure_limit: number; window_minutes: number };
}

export interface PluginTestResult {
	ok: boolean;
	latency_ms: number;
	display_name?: string;
	capabilities?: string[];
	checked_at: string;
	error?: string;
	status: PluginSandboxStatus;
}

export interface PluginTestResponse {
	protocol: string;
	ok: boolean;
	result: PluginTestResult;
	status: PluginSandboxStatus;
}

export interface AdminReauthResponse {
	reauth_token: string;
	expires_at: string;
	expires_in: number;
}

export interface AdminOverview {
	role?: string;
	scopes?: string[];
	instance: string;
	accounts: number;
	posts: number;
	deliveries: number;
	failed_deliveries: number;
	dead_letters: number;
	pending_retries: number;
	feedback_open?: number;
	reports_open?: number;
	pending_registrations?: number;
	registration_policy?: string;
	federation: FederationPolicy;
}

export interface AdminSystemStatus {
	version: string;
	go_version: string;
	os: string;
	arch: string;
	started_at: string;
	server_time: string;
	uptime_seconds: number;
	goroutines: number;
	sse_clients: number;
	memory: {
		alloc_bytes: number;
		sys_bytes: number;
		heap_objects: number;
		gc_cycles: number;
		gc_pause_seconds: number;
	};
	store: {
		accounts: number;
		posts: number;
		media_count: number;
		media_bytes: number;
		media_orphans: number;
		media_orphan_bytes: number;
		deliveries: number;
		failed_deliveries: number;
		dead_letters: number;
		pending_retries: number;
		reports_open: number;
		feedback_open: number;
		pending_registrations: number;
	};
	plugins: {
		total: number;
		healthy: number;
		degraded: number;
		suspended: number;
		unknown: number;
		requests: number;
		successful: number;
		failures: number;
	};
	metrics_enabled: boolean;
	metrics_token_required: boolean;
}

export interface CustomEmojiInfo {
	shortcode: string;
	url: string;
	category?: string;
}

export interface AdminCustomEmoji extends CustomEmojiInfo {
	enabled: boolean;
	created_at: string;
	updated_at: string;
}

export interface AdminCustomEmojisResponse {
	emojis: AdminCustomEmoji[];
	count: number;
	enabled: number;
	categories: string[];
	limit: number;
}

export interface AdminWebhook {
	id: string;
	name: string;
	url: string;
	events: string[];
	enabled: boolean;
	secret_set: boolean;
	secret_hint?: string;
	created_at: string;
	updated_at: string;
	last_delivery_at?: string;
	last_delivery_status?: string;
	last_delivery_code?: number;
	delivery_count: number;
	failure_count: number;
}

export interface AdminWebhookSummary {
	total: number;
	enabled: number;
	deliveries: number;
	delivered: number;
	failed: number;
}

export interface AdminWebhooksResponse {
	webhooks: AdminWebhook[];
	count: number;
	events: string[];
	summary: AdminWebhookSummary;
}

export interface AdminWebhookDelivery {
	id: string;
	webhook_id: string;
	webhook_name?: string;
	event: string;
	url: string;
	payload?: string;
	status: string;
	response_code?: number;
	error?: string;
	attempts: number;
	duration_ms: number;
	retry_of?: string;
	created_at: string;
}

export interface AdminWebhookDeliveriesResponse {
	deliveries: AdminWebhookDelivery[];
	count: number;
	summary: { total: number; delivered: number; failed: number };
}

export interface AdminWebhookInput {
	name?: string;
	url?: string;
	secret?: string;
	events?: string[];
	enabled?: boolean;
}

export type SupportLevel = 'full' | 'partial' | 'unsupported';

export interface CapabilitySet {
	protocol: Protocol;
	display_name: string;
	supports: Record<string, SupportLevel>;
	visibilities: string[];
	notes?: Record<string, string>;
}

export class ApiError extends Error {
	code: string;
	status: number;

	constructor(message: string, code: string, status: number) {
		super(message);
		this.name = 'ApiError';
		this.code = code;
		this.status = status;
	}
}

// Same-origin by default: in production the Go server serves this app, and in
// development Vite proxies /api, /knp, /.well-known and /healthz to the API.
// Set VITE_API_BASE only when the API lives on a different origin.
export const API_BASE = (import.meta.env.VITE_API_BASE ?? '').replace(/\/$/, '');

function reauthHeaders(token?: string): Record<string, string> {
	return token ? { 'X-Admin-Reauth': token } : {};
}

export function apiBaseLabel(): string {
	if (API_BASE) return API_BASE;
	return typeof window !== 'undefined' ? window.location.origin : 'same-origin';
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
	const res = await fetch(`${API_BASE}${path}`, {
		...init,
		credentials: 'include',
		headers: {
			'Content-Type': 'application/json',
			...(init?.headers ?? {})
		}
	});
	if (!res.ok) {
		let message = `HTTP ${res.status}`;
		let code = 'error';
		try {
			const body = await res.json();
			if (body?.error) {
				message = body.error.message ?? message;
				code = body.error.code ?? code;
			}
		} catch {
			// ignore non-JSON error bodies
		}
		throw new ApiError(message, code, res.status);
	}
	if (res.status === 204) {
		return undefined as T;
	}
	return (await res.json()) as T;
}

export interface MatrixRoomInfo {
	room_id: string;
	server?: string;
	name?: string;
	topic?: string;
	avatar_url?: string;
	canonical_alias?: string;
	world_readable?: boolean;
	guest_can_join?: boolean;
	num_joined_members?: number;
	room_type?: string;
}

export interface MatrixRoomsResponse {
	rooms: MatrixRoomInfo[];
	count: number;
	servers?: string[];
}

export interface MatrixRoomMessagesResponse {
	room_id: string;
	server: string;
	room?: MatrixRoomInfo;
	posts: PostView[];
	count: number;
}

export interface BridgeStatus {
	nostr: { configured: boolean; pubkey?: string; npub?: string };
}

export interface CrosspostInfo {
	id: string;
	post_id?: string;
	protocol: Protocol;
	remote_id: string;
	target?: string;
	server_delete?: boolean;
	created_at: string;
}

export interface DeletePostResult {
	post_id: string;
	deleted: boolean;
	deliveries?: Delivery[];
}

export interface ATProtoSessionStatus {
	connected: boolean;
	did?: string;
	handle?: string;
	pds?: string;
	auth_method?: 'oauth' | 'password' | string;
	oauth_available?: boolean;
	persisted?: boolean;
	persist_enabled?: boolean;
}

export interface NostrBridgePostResult {
	event_id: string;
	pubkey: string;
	npub: string;
	accepted_relays: number;
	total_relays: number;
}

export interface MediaInfo {
	id: string;
	account_id: string;
	filename?: string;
	content_type: string;
	size: number;
	width?: number;
	height?: number;
	storage?: string;
	created_at: string;
}

export interface MediaListItem extends MediaInfo {
	url: string;
}

async function uploadMediaFile(file: File): Promise<{ media: MediaInfo; url: string }> {
	const form = new FormData();
	form.append('file', file);
	const res = await fetch(`${API_BASE}/api/v1/media`, {
		method: 'POST',
		body: form,
		credentials: 'include'
	});
	if (!res.ok) {
		let message = `HTTP ${res.status}`;
		let code = 'error';
		try {
			const body = await res.json();
			if (body?.error) {
				message = body.error.message ?? message;
				code = body.error.code ?? code;
			}
		} catch {
			// ignore non-JSON error bodies
		}
		throw new ApiError(message, code, res.status);
	}
	return (await res.json()) as { media: MediaInfo; url: string };
}

export const api = {
	// ---- Auth ----
	register: (body: {
		username: string;
		password: string;
		display_name?: string;
		invite_code?: string;
		captcha_token?: string;
	}) =>
		request<RegisterResponse>('/api/v1/auth/register', { method: 'POST', body: JSON.stringify(body) }),
	registrationInfo: () => request<RegistrationPolicyInfo>('/api/v1/auth/registration'),
	captchaConfig: () => request<CaptchaConfig>('/api/v1/auth/captcha'),
	login: (username: string, password: string, captchaToken?: string) =>
		request<LoginResponse>('/api/v1/auth/login', {
			method: 'POST',
			body: JSON.stringify(
				captchaToken ? { username, password, captcha_token: captchaToken } : { username, password }
			)
		}),
	loginTwoFactor: (challengeToken: string, code: string) =>
		request<LoginResponse & { account: Account; token: string }>('/api/v1/auth/login/2fa', {
			method: 'POST',
			body: JSON.stringify({ challenge_token: challengeToken, code })
		}),
	twoFactorStatus: () => request<TwoFactorStatus>('/api/v1/auth/2fa'),
	twoFactorSetup: () =>
		request<TOTPSetupResponse>('/api/v1/auth/2fa/totp/setup', { method: 'POST' }),
	twoFactorConfirm: (code: string) =>
		request<TOTPConfirmResponse>('/api/v1/auth/2fa/totp/confirm', {
			method: 'POST',
			body: JSON.stringify({ code })
		}),
	twoFactorDisable: (password: string, code: string) =>
		request<{ enabled: boolean }>('/api/v1/auth/2fa/totp/disable', {
			method: 'POST',
			body: JSON.stringify({ password, code })
		}),
	twoFactorRegenerateRecoveryCodes: (password: string, code: string) =>
		request<TOTPConfirmResponse>('/api/v1/auth/2fa/totp/recovery-codes', {
			method: 'POST',
			body: JSON.stringify({ password, code })
		}),
	resetPassword: (username: string, code: string, newPassword: string) =>
		request<{ status: string; message: string }>('/api/v1/auth/password-reset', {
			method: 'POST',
			body: JSON.stringify({ username, code, new_password: newPassword })
		}),
	requestPasswordResetEmail: (email: string) =>
		request<{ status: string; message: string }>('/api/v1/auth/password-reset/email', {
			method: 'POST',
			body: JSON.stringify({ email })
		}),
	logout: () => request<void>('/api/v1/auth/logout', { method: 'POST' }),
	me: () => request<Account>('/api/v1/auth/me'),
	listTokens: () => request<{ tokens: APITokenInfo[]; count: number }>('/api/v1/auth/tokens'),
	createToken: (body: {
		name: string;
		scopes?: string[];
		allowed_ips?: string[];
		expires_in_days?: number;
	}) =>
		request<{ token: string; token_info: APITokenInfo; note: string }>('/api/v1/auth/tokens', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	updateToken: (
		id: string,
		body: { name?: string; scopes?: string[]; allowed_ips?: string[]; expires_in_days?: number }
	) =>
		request<{ token_info: APITokenInfo }>(`/api/v1/auth/tokens/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify(body)
		}),
	rotateToken: (id: string) =>
		request<{ token: string; token_info: APITokenInfo; note: string }>(
			`/api/v1/auth/tokens/${encodeURIComponent(id)}/rotate`,
			{ method: 'POST' }
		),
	revokeToken: (id: string) =>
		request<void>(`/api/v1/auth/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	sessions: () => request<{ sessions: SessionInfo[]; count: number }>('/api/v1/auth/sessions'),
	revokeSession: (id: string) =>
		request<void>(`/api/v1/auth/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	trustSession: (id: string) =>
		request<SessionInfo>(`/api/v1/auth/sessions/${encodeURIComponent(id)}/trust`, { method: 'POST' }),
	untrustSession: (id: string) =>
		request<SessionInfo>(`/api/v1/auth/sessions/${encodeURIComponent(id)}/trust`, { method: 'DELETE' }),
	revokeOtherSessions: () =>
		request<{ revoked: number; count: number }>('/api/v1/auth/sessions/revoke-others', {
			method: 'POST'
		}),
	listPasskeys: () =>
		request<{ passkeys: PasskeyInfo[]; count: number; enabled: boolean }>('/api/v1/auth/passkeys'),
	passkeyRegisterBegin: () =>
		request<{ state: string; options: Record<string, unknown> }>('/api/v1/auth/passkeys/register/begin', {
			method: 'POST',
			body: JSON.stringify({})
		}),
	passkeyRegisterFinish: (state: string, name: string, credential: Record<string, unknown>) =>
		request<PasskeyInfo>('/api/v1/auth/passkeys/register/finish', {
			method: 'POST',
			body: JSON.stringify({ state, name, credential })
		}),
	passkeyLoginBegin: (username: string) =>
		request<{ state: string; options: Record<string, unknown> }>('/api/v1/auth/passkeys/login/begin', {
			method: 'POST',
			body: JSON.stringify({ username })
		}),
	passkeyLoginFinish: (
		state: string,
		credential: Record<string, unknown>,
		captchaToken?: string
	) =>
		request<AuthResponse>('/api/v1/auth/passkeys/login/finish', {
			method: 'POST',
			body: JSON.stringify(
				captchaToken ? { state, credential, captcha_token: captchaToken } : { state, credential }
			)
		}),
	deletePasskey: (id: string) =>
		request<void>(`/api/v1/auth/passkeys/${encodeURIComponent(id)}`, { method: 'DELETE' }),

	// ---- Accounts ----
	accounts: () => request<{ accounts: Account[]; count: number; domain: string }>('/api/v1/accounts'),
	account: (idOrHandle: string) =>
		request<Account>(`/api/v1/accounts/${encodeURIComponent(idOrHandle)}`),
	accountPosts: (idOrHandle: string, limit = 50) =>
		request<{ posts: PostView[]; count: number }>(
			`/api/v1/accounts/${encodeURIComponent(idOrHandle)}/posts?limit=${limit}`
		),
	thread: (postId: string) =>
		request<{ ancestors: PostView[]; post: PostView; replies: ThreadReply[]; count: number }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/thread`
		),
	following: () => request<{ following: FollowInfo[]; count: number }>('/api/v1/accounts/me/following'),
	followers: () => request<{ followers: FollowInfo[]; count: number }>('/api/v1/accounts/me/followers'),
	unfollow: (followId: string) =>
		request<void>(`/api/v1/follows/${encodeURIComponent(followId)}`, { method: 'DELETE' }),
	actorPosts: (params: {
		protocol?: string;
		id?: string;
		handle?: string;
		local_account_id?: string;
		limit?: number;
	}) => {
		const query = new URLSearchParams();
		if (params.protocol) query.set('protocol', params.protocol);
		if (params.id) query.set('id', params.id);
		if (params.handle) query.set('handle', params.handle);
		if (params.local_account_id) query.set('local_account_id', params.local_account_id);
		query.set('limit', String(params.limit ?? 50));
		return request<{ posts: PostView[]; count: number; is_following?: boolean; follow_id?: string }>(
			`/api/v1/actors/posts?${query.toString()}`
		);
	},
	remoteProfile: (identifier: string) =>
		request<{
			profile: {
				protocol: Protocol;
				id: string;
				handle?: string;
				display_name?: string;
				bio?: string;
				avatar_url?: string;
				instance?: string;
			};
		}>(`/api/v1/remote/profile?identifier=${encodeURIComponent(identifier)}`),
	trends: (limit = 10) =>
		request<{ tags: TrendTag[]; count: number }>(`/api/v1/trends?limit=${limit}`),
	updateProfile: (body: {
		display_name?: string;
		bio?: string;
		avatar_url?: string;
		header_url?: string;
		links?: ProfileLink[];
	}) =>
		request<Account>('/api/v1/accounts/me', {
			method: 'PATCH',
			body: JSON.stringify(body)
		}),
	deleteAccount: (body: { password: string; confirm: string }) =>
		request<void>('/api/v1/accounts/me', {
			method: 'DELETE',
			body: JSON.stringify(body)
		}),
	accountEmail: () => request<AccountEmailStatus>('/api/v1/accounts/me/email'),
	setAccountEmail: (email: string) =>
		request<{
			status: string;
			email: string;
			verified: boolean;
			pending_email?: string;
			code_expires_at?: string;
		}>('/api/v1/accounts/me/email', {
			method: 'PUT',
			body: JSON.stringify({ email })
		}),
	verifyAccountEmail: (code: string) =>
		request<AccountEmailStatus>('/api/v1/accounts/me/email/verify', {
			method: 'POST',
			body: JSON.stringify({ code })
		}),
	deleteAccountEmail: () =>
		request<void>('/api/v1/accounts/me/email', { method: 'DELETE' }),
	accountEmailPreferences: () =>
		request<EmailPreferencesResponse>('/api/v1/accounts/me/email/preferences'),
	updateAccountEmailPreferences: (body: {
		types?: Record<string, boolean>;
		frequency?: string;
		quiet_hours?: EmailQuietHours;
	}) =>
		request<EmailPreferencesResponse>('/api/v1/accounts/me/email/preferences', {
			method: 'PUT',
			body: JSON.stringify(body)
		}),
	sendEmailTest: () =>
		request<{ status: string; to: string; sent_at: string }>(
			'/api/v1/accounts/me/email/test',
			{ method: 'POST' }
		),
	moveAccount: (target: string, password: string) =>
		request<{
			account: Account;
			result: {
				target_handle: string;
				target_account_id?: string;
				target_actor_url?: string;
				followers_moved: number;
				media_moved?: number;
				dm_conversations_moved?: number;
				dm_messages_moved?: number;
				moved_at?: string;
			};
		}>('/api/v1/accounts/me/move', {
			method: 'POST',
			body: JSON.stringify({ target, password })
		}),
	concrntCommunities: () =>
		request<{ communities: CommunityInfo[]; count: number }>('/api/v1/concrnt/communities'),
	concrntCommit: (signedDocument: Record<string, unknown>) =>
		request<{ signed_document: unknown; post?: PostView }>('/api/v1/concrnt/commit', {
			method: 'POST',
			body: JSON.stringify({ signed_document: signedDocument })
		}),
	bridges: () => request<BridgeStatus>('/api/v1/bridges'),
	nostrBridgePost: (content: string) =>
		request<NostrBridgePostResult>('/api/v1/nostr/bridge/post', {
			method: 'POST',
			body: JSON.stringify({ content })
		}),
	uploadMedia: uploadMediaFile,
	listMedia: () =>
		request<{ media: MediaListItem[]; count: number; storage: string }>('/api/v1/media'),
	deleteMedia: (id: string) =>
		request<void>(`/api/v1/media/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	linkIdentity: (
		accountId: string,
		input: {
			protocol: string;
			identifier: string;
			proof: { method: string; challenge?: string; signature?: string };
		}
	) =>
		request<LinkedIdentity>(`/api/v1/accounts/${encodeURIComponent(accountId)}/identities`, {
			method: 'POST',
			body: JSON.stringify(input)
		}),
	publishNostrEvent: (event: Record<string, unknown>) =>
		request<{ event_id: string; pubkey: string; accepted_relays: number; total_relays: number }>(
			'/api/v1/nostr/events',
			{ method: 'POST', body: JSON.stringify(event) }
		),
	createATProtoSession: (identifier: string, appPassword: string) =>
		request<{ did: string; handle: string; pds: string }>('/api/v1/atproto/session', {
			method: 'POST',
			body: JSON.stringify({ identifier, app_password: appPassword })
		}),
	deleteATProtoSession: () =>
		request<{ ok: boolean }>('/api/v1/atproto/session', { method: 'DELETE' }),
	startATProtoOAuth: (identifier: string) =>
		request<{ authorize_url: string }>('/api/v1/atproto/oauth/start', {
			method: 'POST',
			body: JSON.stringify({ identifier })
		}),
	atprotoSessionStatus: () => request<ATProtoSessionStatus>('/api/v1/atproto/session'),

	// ---- Admin ----
	adminOverview: () => request<AdminOverview>('/api/v1/admin/overview'),
	adminSystem: () => request<AdminSystemStatus>('/api/v1/admin/system'),
	emojis: () => request<{ emojis: CustomEmojiInfo[]; count: number }>('/api/v1/emojis'),
	adminEmojis: () => request<AdminCustomEmojisResponse>('/api/v1/admin/emojis'),
	adminCreateEmoji: (body: { shortcode: string; url: string; category?: string; enabled?: boolean }) =>
		request<{ emoji: AdminCustomEmoji }>('/api/v1/admin/emojis', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	adminUpdateEmoji: (
		shortcode: string,
		body: { url?: string; category?: string; enabled?: boolean }
	) =>
		request<{ emoji: AdminCustomEmoji }>(`/api/v1/admin/emojis/${encodeURIComponent(shortcode)}`, {
			method: 'PATCH',
			body: JSON.stringify(body)
		}),
	adminDeleteEmoji: (shortcode: string) =>
		request<void>(`/api/v1/admin/emojis/${encodeURIComponent(shortcode)}`, { method: 'DELETE' }),
	adminWebhooks: () => request<AdminWebhooksResponse>('/api/v1/admin/webhooks'),
	adminCreateWebhook: (body: AdminWebhookInput & { url: string; events: string[] }) =>
		request<{ webhook: AdminWebhook; secret: string }>('/api/v1/admin/webhooks', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	adminUpdateWebhook: (id: string, body: AdminWebhookInput) =>
		request<{ webhook: AdminWebhook; secret?: string }>(
			`/api/v1/admin/webhooks/${encodeURIComponent(id)}`,
			{ method: 'PATCH', body: JSON.stringify(body) }
		),
	adminDeleteWebhook: (id: string) =>
		request<void>(`/api/v1/admin/webhooks/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	adminRotateWebhookSecret: (id: string) =>
		request<{ webhook: AdminWebhook; secret: string }>(
			`/api/v1/admin/webhooks/${encodeURIComponent(id)}/rotate-secret`,
			{ method: 'POST' }
		),
	adminTestWebhook: (id: string) =>
		request<{ delivery: AdminWebhookDelivery }>(
			`/api/v1/admin/webhooks/${encodeURIComponent(id)}/test`,
			{ method: 'POST' }
		),
	adminWebhookDeliveries: (
		params: { webhook_id?: string; status?: string; limit?: number } = {}
	) => {
		const query = new URLSearchParams();
		if (params.webhook_id) query.set('webhook_id', params.webhook_id);
		if (params.status) query.set('status', params.status);
		if (params.limit) query.set('limit', String(params.limit));
		const suffix = query.toString() ? `?${query.toString()}` : '';
		return request<AdminWebhookDeliveriesResponse>(`/api/v1/admin/webhooks/deliveries${suffix}`);
	},
	adminRetryWebhookDelivery: (id: string) =>
		request<{ delivery: AdminWebhookDelivery }>(
			`/api/v1/admin/webhooks/deliveries/${encodeURIComponent(id)}/retry`,
			{ method: 'POST' }
		),
	adminUsers: () => request<{ users: AdminUser[]; count: number }>('/api/v1/admin/users'),
	adminUserDetail: (id: string) =>
		request<AdminUserDetail>(`/api/v1/admin/users/${encodeURIComponent(id)}`),
	adminUpdateUser: (
		id: string,
		body: {
			role?: string;
			disabled?: boolean;
			disabled_reason?: string;
			disabled_until?: string;
			admin_note?: string;
		}
	) =>
		request<AdminUser>(`/api/v1/admin/users/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify(body)
		}),
	adminRevokeUserSessions: (id: string) =>
		request<{ revoked: number; account_id: string }>(
			`/api/v1/admin/users/${encodeURIComponent(id)}/revoke-sessions`,
			{ method: 'POST' }
		),
	adminResetUserTwoFactor: (id: string) =>
		request<{
			account_id: string;
			was_enabled: boolean;
			totp_enabled: boolean;
			recovery_codes_remaining: number;
		}>(`/api/v1/admin/users/${encodeURIComponent(id)}/2fa/reset`, { method: 'POST' }),
	adminRevokeUserTokens: (id: string) =>
		request<{ revoked: number; account_id: string }>(
			`/api/v1/admin/users/${encodeURIComponent(id)}/revoke-tokens`,
			{ method: 'POST' }
		),
	adminRevokeUserToken: (id: string, tokenId: string) =>
		request<void>(
			`/api/v1/admin/users/${encodeURIComponent(id)}/tokens/${encodeURIComponent(tokenId)}`,
			{ method: 'DELETE' }
		),
	adminRevokeUserPasskey: (id: string, passkeyId: string) =>
		request<void>(
			`/api/v1/admin/users/${encodeURIComponent(id)}/passkeys/${encodeURIComponent(passkeyId)}`,
			{ method: 'DELETE' }
		),
	adminCreatePasswordReset: (id: string) =>
		request<{ code: string; expires_at: string; username: string; note: string }>(
			`/api/v1/admin/users/${encodeURIComponent(id)}/password-reset`,
			{ method: 'POST' }
		),
	adminAnonymizeUser: (id: string, confirm: string, reauthToken?: string) =>
		request<AdminUser>(`/api/v1/admin/users/${encodeURIComponent(id)}/anonymize`, {
			method: 'POST',
			headers: reauthHeaders(reauthToken),
			body: JSON.stringify({ confirm })
		}),
	adminReauth: (password: string) =>
		request<AdminReauthResponse>('/api/v1/admin/reauth', {
			method: 'POST',
			body: JSON.stringify({ password })
		}),
	adminRegistration: () => request<AdminRegistrationResponse>('/api/v1/admin/registration'),
	adminUpdateRegistration: (policy: string) =>
		request<AdminRegistrationResponse>('/api/v1/admin/registration', {
			method: 'PUT',
			body: JSON.stringify({ policy })
		}),
	adminApprovePending: (id: string) =>
		request<{ account: Account; pending_count: number }>(
			`/api/v1/admin/registration/pending/${encodeURIComponent(id)}/approve`,
			{ method: 'POST' }
		),
	adminRejectPending: (id: string) =>
		request<{ rejected: boolean; pending_count: number }>(
			`/api/v1/admin/registration/pending/${encodeURIComponent(id)}/reject`,
			{ method: 'POST' }
		),
	adminCreateInvite: (body: { note?: string; max_uses?: number; expires_in_hours?: number }) =>
		request<{ invite: InviteInfo }>('/api/v1/admin/invites', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	adminRevokeInvite: (id: string) =>
		request<{ invite: InviteInfo }>(`/api/v1/admin/invites/${encodeURIComponent(id)}`, {
			method: 'DELETE'
		}),
	adminReports: (status = 'all') =>
		request<{ reports: ReportItem[]; count: number }>(
			`/api/v1/admin/reports?status=${encodeURIComponent(status)}`
		),
	adminResolveReport: (id: string, action: 'resolved' | 'dismissed', note = '') =>
		request<ReportItem>(`/api/v1/admin/reports/${encodeURIComponent(id)}/resolve`, {
			method: 'POST',
			body: JSON.stringify({ action, note })
		}),
	adminDeletePost: (id: string) =>
		request<void>(`/api/v1/admin/posts/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	adminAudit: (params: AdminAuditQuery = {}) => {
		const query = new URLSearchParams();
		if (params.q) query.set('q', params.q);
		if (params.action) query.set('action', params.action);
		if (params.actor) query.set('actor', params.actor);
		if (params.target_type) query.set('target_type', params.target_type);
		if (params.target_id) query.set('target_id', params.target_id);
		if (params.from) query.set('from', params.from);
		if (params.to) query.set('to', params.to);
		if (params.limit) query.set('limit', String(params.limit));
		const qs = query.toString();
		return request<AdminAuditResponse>(`/api/v1/admin/audit${qs ? `?${qs}` : ''}`);
	},
	adminLoginAttempts: (params: { limit?: number; failed_only?: boolean; ip?: string } = {}) => {
		const query = new URLSearchParams();
		if (params.limit) query.set('limit', String(params.limit));
		if (params.failed_only) query.set('failed_only', '1');
		if (params.ip) query.set('ip', params.ip);
		const qs = query.toString();
		return request<AdminLoginAttemptsResponse>(`/api/v1/admin/login-attempts${qs ? `?${qs}` : ''}`);
	},
	adminClearLoginAttempts: () =>
		request<void>('/api/v1/admin/login-attempts', { method: 'DELETE' }),
	createReport: (body: { target_type: 'post' | 'account'; target_id: string; reason: string }) =>
		request<ReportItem>('/api/v1/reports', { method: 'POST', body: JSON.stringify(body) }),
	adminSettings: () => request<AdminSettingsResponse>('/api/v1/admin/settings'),
	adminUpdateSettings: (values: Record<string, string>) =>
		request<AdminSettingsResponse>('/api/v1/admin/settings', {
			method: 'PATCH',
			body: JSON.stringify({ values })
		}),
	adminResetSettings: (keys?: string[], reauthToken?: string) =>
		request<AdminSettingsResponse>('/api/v1/admin/settings/reset', {
			method: 'POST',
			headers: reauthHeaders(reauthToken),
			body: JSON.stringify(keys ? { keys } : {})
		}),
	adminImportSettings: (values: Record<string, string>) =>
		request<AdminSettingsResponse & { imported: number; skipped_secret: number }>(
			'/api/v1/admin/settings/import',
			{ method: 'POST', body: JSON.stringify({ format: 'knotia-settings', values }) }
		),
	adminSetMaintenance: (enabled: boolean, message = '', reauthToken?: string) =>
		request<{ maintenance_mode: boolean; maintenance_message: string }>('/api/v1/admin/maintenance', {
			method: 'POST',
			headers: reauthHeaders(reauthToken),
			body: JSON.stringify({ enabled, message })
		}),
	adminRestoreBackup: (snapshot: unknown, reauthToken?: string) =>
		request<{ status: string; accounts: number; posts: number; note: string }>('/api/v1/admin/restore', {
			method: 'POST',
			headers: reauthHeaders(reauthToken),
			body: JSON.stringify({ confirm: 'RESTORE', snapshot })
		}),
	adminMediaStats: () =>
		request<AdminMediaStats>('/api/v1/admin/media/stats'),
	adminMedia: (
		params: { filter?: string; kind?: string; q?: string; sort?: string; limit?: number; offset?: number } = {}
	) => {
		const query = new URLSearchParams();
		if (params.filter) query.set('filter', params.filter);
		if (params.kind) query.set('kind', params.kind);
		if (params.q) query.set('q', params.q);
		if (params.sort) query.set('sort', params.sort);
		if (params.limit !== undefined) query.set('limit', String(params.limit));
		if (params.offset !== undefined) query.set('offset', String(params.offset));
		const qs = query.toString();
		return request<AdminMediaListResponse>(`/api/v1/admin/media${qs ? `?${qs}` : ''}`);
	},
	adminCleanupMedia: (opts: { olderThanHours?: number; ids?: string[] } = {}, reauthToken?: string) =>
		request<{
			mode?: string;
			deleted: number;
			skipped?: number;
			bytes_freed: number;
			stats: AdminMediaStats;
		}>('/api/v1/admin/media/cleanup', {
			method: 'POST',
			headers: reauthHeaders(reauthToken),
			body: JSON.stringify({
				confirm: true,
				older_than_hours: opts.olderThanHours ?? 0,
				ids: opts.ids
			})
		}),
	adminFederation: () => request<FederationPolicy>('/api/v1/admin/federation'),
	adminFederationUpdate: (policy: {
		mode: string;
		blocked: string[];
		allowed: string[];
		blocked_entries?: FederationEntry[];
		allowed_entries?: FederationEntry[];
	}) =>
		request<FederationPolicy>('/api/v1/admin/federation', {
			method: 'PUT',
			body: JSON.stringify(policy)
		}),
	adminFederationBlock: (domain: string, reason = '') =>
		request<FederationPolicy>('/api/v1/admin/federation/block', {
			method: 'POST',
			body: JSON.stringify({ domain, reason })
		}),
	adminRelays: () => request<{ relays: RelayInfo[]; count: number }>('/api/v1/admin/relays'),
	adminPlugins: () => request<AdminPluginsResponse>('/api/v1/admin/plugins'),
	adminSavePlugins: (plugins: PluginConfigInput[]) =>
		request<AdminPluginsResponse>('/api/v1/admin/plugins', {
			method: 'PUT',
			body: JSON.stringify({ plugins })
		}),
	adminResetPlugin: (protocol: string) =>
		request<{ protocol: string; reset: boolean; status?: PluginSandboxStatus }>(
			`/api/v1/admin/plugins/${encodeURIComponent(protocol)}/reset`,
			{ method: 'POST' }
		),
	adminTestPlugin: (protocol: string) =>
		request<PluginTestResponse>(`/api/v1/admin/plugins/${encodeURIComponent(protocol)}/test`, {
			method: 'POST'
		}),
	adminTestAllPlugins: () =>
		request<AdminPluginTestAllResponse>('/api/v1/admin/plugins/test-all', {
			method: 'POST'
		}),
	adminAddRelay: (body: { protocol: string; url: string; label?: string; enabled?: boolean }) =>
		request<{ relay: RelayInfo }>('/api/v1/admin/relays', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	adminUpdateRelay: (id: string, enabled: boolean) =>
		request<{ relay: RelayInfo }>(`/api/v1/admin/relays/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify({ enabled })
		}),
	adminDeleteRelay: (id: string) =>
		request<void>(`/api/v1/admin/relays/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	adminRotateKNPKey: (graceSeconds?: number, reauthToken?: string) =>
		request<{
			rotation: { keyId: string; publicKey: string; previous_keys: number; grace_until: string };
		}>('/api/v1/admin/knp/rotate-key', {
			method: 'POST',
			headers: reauthHeaders(reauthToken),
			body: JSON.stringify(graceSeconds ? { grace_seconds: graceSeconds } : {})
		}),
	adminDeliveries: (params: { status?: string; dead_letter?: boolean; domain?: string } = {}) => {
		const query = new URLSearchParams();
		if (params.status) query.set('status', params.status);
		if (params.dead_letter) query.set('dead_letter', '1');
		if (params.domain) query.set('domain', params.domain);
		const suffix = query.toString() ? `?${query.toString()}` : '';
		return request<{
			deliveries: Delivery[];
			count: number;
			total: number;
			summary: DeliverySummary;
			domains: DomainDeliveryStats[];
		}>(`/api/v1/admin/deliveries${suffix}`);
	},
	adminDeliveryDetail: (id: string) =>
		request<DeliveryDetailResponse>(`/api/v1/admin/deliveries/${encodeURIComponent(id)}`),
	adminRetryDelivery: (id: string) =>
		request<{ result: DeliveryRetryResult; delivery: Delivery; retryable: boolean }>(
			`/api/v1/admin/deliveries/${encodeURIComponent(id)}/retry`,
			{ method: 'POST' }
		),
	adminRetryDeliveries: (body: { ids?: string[]; dead_letter?: boolean }) =>
		request<DeliveryBulkRetryResponse>('/api/v1/admin/deliveries/retry', {
			method: 'POST',
			body: JSON.stringify(body)
		}),

	// ---- Timeline & posts ----
	timeline: (
		scope?: string,
		protocol?: string,
		protocols?: string[],
		community?: string,
		opts: { offset?: number; limit?: number } = {}
	) => {
		const params = new URLSearchParams({ limit: String(opts.limit ?? 50) });
		if (scope) params.set('scope', scope);
		if (protocol) params.set('protocol', protocol);
		if (protocols && protocols.length > 0) params.set('protocols', protocols.join(','));
		if (community) params.set('community', community);
		if (opts.offset && opts.offset > 0) params.set('offset', String(opts.offset));
		return request<{ posts: PostView[]; count: number; scope: string; total?: number; has_more?: boolean }>(
			`/api/v1/timeline?${params.toString()}`
		);
	},
	timelineViews: () =>
		request<{ views: TimelineViewInfo[]; count: number }>('/api/v1/timeline/views'),
	createTimelineView: (name: string, protocols: string[]) =>
		request<{ view: TimelineViewInfo }>('/api/v1/timeline/views', {
			method: 'POST',
			body: JSON.stringify({ name, protocols })
		}),
	createFeedback: (body: { category: string; subject?: string; message: string }) =>
		request<{ feedback: FeedbackInfo }>('/api/v1/feedback', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	myFeedback: () => request<{ feedback: FeedbackInfo[]; count: number }>('/api/v1/feedback'),
	adminFeedback: (params: { status?: string; category?: string } = {}) => {
		const query = new URLSearchParams();
		if (params.status) query.set('status', params.status);
		if (params.category) query.set('category', params.category);
		const qs = query.toString();
		return request<{
			feedback: FeedbackInfo[];
			count: number;
			open_count: number;
			total: number;
		}>(`/api/v1/admin/feedback${qs ? `?${qs}` : ''}`);
	},
	adminUpdateFeedback: (id: string, body: { status?: string; admin_reply?: string }) =>
		request<{ feedback: FeedbackInfo }>(`/api/v1/admin/feedback/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify(body)
		}),
	announcements: () =>
		request<{ announcements: AnnouncementInfo[]; count: number }>('/api/v1/announcements'),
	adminAnnouncements: () =>
		request<{ announcements: AnnouncementInfo[]; count: number }>(
			'/api/v1/admin/announcements'
		),
	adminCreateAnnouncement: (body: {
		title: string;
		body: string;
		active?: boolean;
		publish_at?: string;
		expires_at?: string;
	}) =>
		request<{ announcement: AnnouncementInfo }>('/api/v1/admin/announcements', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	adminUpdateAnnouncement: (
		id: string,
		body: {
			title?: string;
			body?: string;
			active?: boolean;
			publish_at?: string;
			expires_at?: string;
		}
	) =>
		request<{ announcement: AnnouncementInfo }>(
			`/api/v1/admin/announcements/${encodeURIComponent(id)}`,
			{ method: 'PATCH', body: JSON.stringify(body) }
		),
	adminDeleteAnnouncement: (id: string) =>
		request<void>(`/api/v1/admin/announcements/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	notificationRead: (id: string) =>
		request<void>(`/api/v1/notifications/${encodeURIComponent(id)}/read`, { method: 'POST' }),
	lists: (actor?: {
		protocol?: string;
		id?: string;
		handle?: string;
		local_account_id?: string;
	}) => {
		const query = new URLSearchParams();
		if (actor?.protocol) query.set('actor_protocol', actor.protocol);
		if (actor?.id) query.set('actor_id', actor.id);
		if (actor?.handle) query.set('actor_handle', actor.handle);
		if (actor?.local_account_id) query.set('actor_local_account_id', actor.local_account_id);
		const qs = query.toString();
		return request<{ lists: UserListInfo[]; count: number }>(
			`/api/v1/lists${qs ? `?${qs}` : ''}`
		);
	},
	createList: (title: string, description = '') =>
		request<{ list: UserListInfo }>('/api/v1/lists', {
			method: 'POST',
			body: JSON.stringify({ title, description })
		}),
	updateList: (id: string, body: { title?: string; description?: string }) =>
		request<{ list: UserListInfo }>(`/api/v1/lists/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify(body)
		}),
	deleteList: (id: string) =>
		request<void>(`/api/v1/lists/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	list: (id: string) =>
		request<{ list: UserListInfo }>(`/api/v1/lists/${encodeURIComponent(id)}`),
	addListMember: (
		listId: string,
		actor: {
			actor_id?: string;
			local_account_id?: string;
			handle?: string;
			display_name?: string;
			avatar_url?: string;
			instance?: string;
			protocol?: string;
			target?: string;
		}
	) =>
		request<{ member: ListMemberInfo; created: boolean }>(
			`/api/v1/lists/${encodeURIComponent(listId)}/members`,
			{ method: 'POST', body: JSON.stringify(actor) }
		),
	removeListMember: (listId: string, memberId: string) =>
		request<void>(
			`/api/v1/lists/${encodeURIComponent(listId)}/members/${encodeURIComponent(memberId)}`,
			{ method: 'DELETE' }
		),
	listTimeline: (id: string, limit = 50) =>
		request<{ list: UserListInfo; posts: PostView[]; count: number }>(
			`/api/v1/lists/${encodeURIComponent(id)}/timeline?limit=${limit}`
		),
	savedSearches: () =>
		request<{ searches: SavedSearchInfo[]; count: number }>('/api/v1/saved-searches'),
	createSavedSearch: (query: string) =>
		request<{ search: SavedSearchInfo; created: boolean }>('/api/v1/saved-searches', {
			method: 'POST',
			body: JSON.stringify({ query })
		}),
	deleteSavedSearch: (id: string) =>
		request<void>(`/api/v1/saved-searches/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	updateFeed: (
		id: string,
		body: { include_keywords?: string[]; exclude_keywords?: string[]; require_media?: boolean }
	) =>
		request<{ feed: FeedInfo }>(`/api/v1/feeds/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify(body)
		}),
	drafts: () => request<{ drafts: DraftInfo[]; count: number }>('/api/v1/drafts'),
	createDraft: (body: DraftPayload) =>
		request<{ draft: DraftInfo }>('/api/v1/drafts', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	updateDraft: (id: string, body: DraftPayload) =>
		request<{ draft: DraftInfo }>(`/api/v1/drafts/${encodeURIComponent(id)}`, {
			method: 'PUT',
			body: JSON.stringify(body)
		}),
	deleteDraft: (id: string) =>
		request<void>(`/api/v1/drafts/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	publishDraft: (id: string) =>
		request<{ post: PostView; deliveries: Delivery[] }>(
			`/api/v1/drafts/${encodeURIComponent(id)}/publish`,
			{ method: 'POST' }
		),
	post: (postId: string) => request<PostView>(`/api/v1/posts/${encodeURIComponent(postId)}`),
	dmConversations: () =>
		request<{ conversations: DMConversation[]; count: number; total_unread: number }>(
			'/api/v1/dm/conversations'
		),
	createDMConversation: (participants: string[], title?: string) =>
		request<{ conversation: DMConversation; created: boolean }>('/api/v1/dm/conversations', {
			method: 'POST',
			body: JSON.stringify({ participants, title })
		}),
	dmMessages: (conversationId: string, limit = 50, before?: string) => {
		const query = new URLSearchParams({ limit: String(limit) });
		if (before) query.set('before', before);
		return request<{ conversation: DMConversation; messages: DirectMessage[]; count: number }>(
			`/api/v1/dm/conversations/${encodeURIComponent(conversationId)}/messages?${query.toString()}`
		);
	},
	sendDM: (conversationId: string, content: string, attachments: Attachment[] = []) =>
		request<{ message: DirectMessage; conversation: DMConversation }>(
			`/api/v1/dm/conversations/${encodeURIComponent(conversationId)}/messages`,
			{ method: 'POST', body: JSON.stringify({ content, attachments }) }
		),
	markDMRead: (conversationId: string) =>
		request<{ conversation: DMConversation }>(
			`/api/v1/dm/conversations/${encodeURIComponent(conversationId)}/read`,
			{ method: 'POST' }
		),
	deleteDMMessage: (messageId: string) =>
		request<void>(`/api/v1/dm/messages/${encodeURIComponent(messageId)}`, { method: 'DELETE' }),

	// ---- External chat integrations (Linoa available; Fluxer/Zulip planned) ----
	integrations: () => request<IntegrationsResponse>('/api/v1/integrations'),
	integrationConnect: (
		provider: string,
		body: { server_url?: string; client_id?: string; frontend_base?: string; popup?: boolean }
	) =>
		request<IntegrationConnectResponse>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/connect`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	integrationDisconnect: (provider: string) =>
		request<{ ok: boolean }>(`/api/v1/integrations/${encodeURIComponent(provider)}/connection`, {
			method: 'DELETE'
		}),
	integrationMe: (provider: string) =>
		request<LinoaUser>(`/api/v1/integrations/${encodeURIComponent(provider)}/me`),
	integrationDiscover: (provider: string, q = '') =>
		request<{ communities: LinoaCommunity[] }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/discover?q=${encodeURIComponent(q)}`
		),
	integrationCommunities: (provider: string) =>
		request<{ communities: LinoaCommunity[] }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities`
		),
	integrationCommunity: (provider: string, communityId: string) =>
		request<LinoaCommunityDetail>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}`
		),
	integrationCreateCommunity: (provider: string, body: Record<string, unknown>) =>
		request<{ community: LinoaCommunity; event?: LinoaEvent }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	integrationUpdateCommunity: (
		provider: string,
		communityId: string,
		body: Record<string, unknown>
	) =>
		request<{ community: LinoaCommunity; event?: LinoaEvent }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}`,
			{ method: 'PATCH', body: JSON.stringify(body) }
		),
	integrationDeleteCommunity: (provider: string, communityId: string) =>
		request<{ event?: LinoaEvent }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}`,
			{ method: 'DELETE' }
		),
	integrationJoinCommunity: (
		provider: string,
		communityId: string,
		body: { invite_code?: string | null; message?: string | null } = {}
	) =>
		request<{ status?: string; community?: LinoaCommunity; request_id?: string }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}/join`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	integrationLeaveCommunity: (provider: string, communityId: string) =>
		request<unknown>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}/leave`,
			{ method: 'POST', body: JSON.stringify({}) }
		),
	integrationMembers: (provider: string, communityId: string, limit = 100) =>
		request<{ members: LinoaMember[]; next_cursor?: string | null }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}/members?limit=${limit}`
		),
	integrationInvites: (provider: string, communityId: string) =>
		request<{ invites: LinoaInvite[] }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}/invites`
		),
	integrationCreateInvite: (
		provider: string,
		communityId: string,
		body: { max_uses?: number; expires_at?: string | null }
	) =>
		request<{ invite: LinoaInvite }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}/invites`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	integrationRevokeInvite: (provider: string, communityId: string, inviteId: string) =>
		request<unknown>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}/invites/${encodeURIComponent(inviteId)}`,
			{ method: 'DELETE' }
		),
	integrationCreateChannel: (
		provider: string,
		communityId: string,
		body: { name: string; topic?: string | null; visibility?: string; slowmode_seconds?: number }
	) =>
		request<{ channel: LinoaChannel }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/communities/${encodeURIComponent(communityId)}/channels`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	integrationUpdateChannel: (
		provider: string,
		channelId: string,
		body: { name?: string; topic?: string | null; visibility?: string; slowmode_seconds?: number }
	) =>
		request<{ channel: LinoaChannel }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/channels/${encodeURIComponent(channelId)}`,
			{ method: 'PATCH', body: JSON.stringify(body) }
		),
	integrationDeleteChannel: (provider: string, channelId: string) =>
		request<{ event?: LinoaEvent }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/channels/${encodeURIComponent(channelId)}`,
			{ method: 'DELETE' }
		),
	integrationConnectCredentials: (
		provider: string,
		body: {
			server_url?: string;
			email?: string;
			api_key?: string;
			username?: string;
			secret?: string;
			token?: string;
			token_kind?: string;
		}
	) =>
		request<{ connection: IntegrationConnectionInfo }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/credentials`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	integrationMessages: (
		provider: string,
		channelId: string,
		params: { limit?: number; before_seq?: number; after_seq?: number; topic?: string } = {}
	) => {
		const query = new URLSearchParams();
		if (params.limit) query.set('limit', String(params.limit));
		if (params.before_seq) query.set('before_seq', String(params.before_seq));
		if (params.after_seq) query.set('after_seq', String(params.after_seq));
		if (params.topic) query.set('topic', params.topic);
		const qs = query.toString();
		return request<LinoaMessagesResponse>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/channels/${encodeURIComponent(channelId)}/messages${qs ? `?${qs}` : ''}`
		);
	},
	integrationTopics: (provider: string, channelId: string) =>
		request<{ topics: { name: string; max_id?: number }[] }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/channels/${encodeURIComponent(channelId)}/topics`
		),
	integrationSendMessage: (provider: string, channelId: string, content: string, topic?: string) =>
		request<{ event: LinoaEvent }>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/channels/${encodeURIComponent(channelId)}/messages`,
			{ method: 'POST', body: JSON.stringify(topic ? { content, topic } : { content }) }
		),
	integrationDeleteMessage: (provider: string, eventId: string, channelId?: string) =>
		request<unknown>(
			`/api/v1/integrations/${encodeURIComponent(provider)}/messages/${encodeURIComponent(eventId)}${channelId ? `?channel_id=${encodeURIComponent(channelId)}` : ''}`,
			{ method: 'DELETE' }
		),
	mutes: () =>
		request<{
			mutes: MuteInfo[];
			accounts: MuteInfo[];
			keywords: MuteInfo[];
			threads: MuteInfo[];
			count: number;
		}>('/api/v1/mutes'),
	createMute: (body: {
		kind?: string;
		post_id?: string;
		target?: string;
		actor_id?: string;
		local_account_id?: string;
		handle?: string;
		display_name?: string;
		protocol?: string;
		keyword?: string;
	}) =>
		request<{ mute: MuteInfo; created: boolean }>('/api/v1/mutes', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	deleteMute: (id: string) =>
		request<void>(`/api/v1/mutes/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	blocks: () => request<{ blocks: BlockInfo[]; count: number }>('/api/v1/blocks'),
	createBlock: (body: {
		target?: string;
		actor_id?: string;
		local_account_id?: string;
		handle?: string;
		display_name?: string;
		protocol?: string;
	}) =>
		request<{ block: BlockInfo; created: boolean }>('/api/v1/blocks', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	deleteBlock: (id: string) =>
		request<void>(`/api/v1/blocks/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	bookmarkPost: (postId: string, folder?: string) =>
		request<{
			bookmarked: boolean;
			created: boolean;
			bookmark?: { id: string; post_id: string; folder?: string };
		}>(
			`/api/v1/posts/${encodeURIComponent(postId)}/bookmark`,
			{
				method: 'POST',
				...(folder !== undefined ? { body: JSON.stringify({ folder }) } : {})
			}
		),
	unbookmarkPost: (postId: string) =>
		request<void>(`/api/v1/posts/${encodeURIComponent(postId)}/bookmark`, { method: 'DELETE' }),
	bookmarks: (limit = 50, folder?: string) => {
		const params = new URLSearchParams({ limit: String(limit) });
		if (folder !== undefined) params.set('folder', folder);
		return request<{
			posts: PostView[];
			count: number;
			total: number;
			folders: { name: string; count: number }[];
			unfiled_count: number;
		}>(`/api/v1/bookmarks?${params.toString()}`);
	},
	updateBookmarkFolder: (postId: string, folder: string) =>
		request<{ bookmark: { id: string; post_id: string; folder?: string } }>(
			`/api/v1/bookmarks/${encodeURIComponent(postId)}`,
			{ method: 'PATCH', body: JSON.stringify({ folder }) }
		),
	updateTimelineView: (
		id: string,
		body: { name?: string; protocols?: string[] }
	) =>
		request<{ view: TimelineViewInfo }>(`/api/v1/timeline/views/${encodeURIComponent(id)}`, {
			method: 'PATCH',
			body: JSON.stringify(body)
		}),
	reorderTimelineViews: (ids: string[]) =>
		request<{ views: TimelineViewInfo[]; count: number }>('/api/v1/timeline/views/reorder', {
			method: 'POST',
			body: JSON.stringify({ ids })
		}),
	deleteTimelineView: (id: string) =>
		request<void>(`/api/v1/timeline/views/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	postRevisions: (postId: string) =>
		request<{ revisions: PostRevision[]; count: number }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/revisions`
		),
	exportAccount: () => request<Record<string, unknown>>('/api/v1/accounts/me/export'),
	importAccount: (archive: unknown) =>
		request<AccountImportResult>('/api/v1/accounts/me/import', {
			method: 'POST',
			body: JSON.stringify(archive)
		}),
	importAccountRemote: (body: { source_url: string; token: string }) =>
		request<AccountImportResult>('/api/v1/accounts/me/import/remote', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	exportOPML: async (): Promise<string> => {
		const res = await fetch(`${API_BASE}/api/v1/feeds/opml`, { credentials: 'include' });
		if (!res.ok) {
			let message = `HTTP ${res.status}`;
			let code = 'error';
			try {
				const body = await res.json();
				if (body?.error) {
					message = body.error.message ?? message;
					code = body.error.code ?? code;
				}
			} catch {
				// ignore non-JSON error bodies
			}
			throw new ApiError(message, code, res.status);
		}
		return await res.text();
	},
	importOPML: (opml: string) =>
		request<{ imported: number; skipped: number; errors: string[] }>('/api/v1/feeds/opml', {
			method: 'POST',
			body: JSON.stringify({ opml })
		}),
	capabilities: () =>
		request<{ capabilities: CapabilitySet[]; version?: string }>('/api/v1/capabilities'),
	matrixRooms: (server?: string) =>
		request<MatrixRoomsResponse>(
			server ? `/api/v1/matrix/rooms?server=${encodeURIComponent(server)}` : '/api/v1/matrix/rooms'
		),
	matrixRoomMessages: (roomId: string, server?: string, limit = 40) => {
		const params = new URLSearchParams();
		if (server) params.set('server', server);
		if (limit) params.set('limit', String(limit));
		const query = params.toString();
		return request<MatrixRoomMessagesResponse>(
			`/api/v1/matrix/rooms/${encodeURIComponent(roomId)}/messages${query ? `?${query}` : ''}`
		);
	},
	updates: () => request<UpdatesResponse>('/api/v1/updates'),
	update: (version: string) =>
		request<UpdateInfo>(`/api/v1/updates/${encodeURIComponent(version)}`),
	createPost: (body: {
		content: string;
		content_warning?: string;
		visibility: string;
		attachments?: Attachment[];
		quoted_post_id?: string;
		poll?: { options: string[]; multiple?: boolean; expires_in?: number };
		targets?: string[];
	}) =>
		request<{ post: PostView; deliveries: Delivery[] }>('/api/v1/posts', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	votePoll: (postId: string, optionIds: string[]) =>
		request<{ post: PostView }>(`/api/v1/posts/${encodeURIComponent(postId)}/poll/vote`, {
			method: 'POST',
			body: JSON.stringify({ option_ids: optionIds })
		}),
	updatePost: (
		postId: string,
		body: {
			content: string;
			content_warning?: string;
			attachments?: Attachment[];
			poll?: { options?: string[]; multiple?: boolean; expires_in?: number; close?: boolean };
		}
	) =>
		request<{ post: PostView; deliveries: Delivery[] }>(
			`/api/v1/posts/${encodeURIComponent(postId)}`,
			{ method: 'PATCH', body: JSON.stringify(body) }
		),
	reply: (postId: string, body: { content: string; content_warning?: string; visibility: string }) =>
		request<{ post: PostView; deliveries: Delivery[] }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/reply`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	deletePost: (postId: string) =>
		request<DeletePostResult>(`/api/v1/posts/${encodeURIComponent(postId)}?results=1`, {
			method: 'DELETE'
		}),
	postCrossposts: (postId: string) =>
		request<{ crossposts: CrosspostInfo[]; count: number }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/crossposts`
		),
	registerCrosspost: (postId: string, body: { protocol: string; remote_id: string; target?: string }) =>
		request<{ crosspost: CrosspostInfo; created: boolean }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/crossposts`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	crossposts: () => request<{ crossposts: CrosspostInfo[]; count: number }>('/api/v1/crossposts'),
	registerStandaloneCrosspost: (body: { protocol: string; remote_id: string; target?: string }) =>
		request<{ crosspost: CrosspostInfo; created: boolean }>('/api/v1/crossposts', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	deleteCrosspostEntry: (id: string) =>
		request<void>(`/api/v1/crossposts/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	deleteCrosspostRemote: (id: string) =>
		request<{ deleted: boolean; event_id?: string; accepted_relays?: number; total_relays?: number }>(
			`/api/v1/crossposts/${encodeURIComponent(id)}/delete`,
			{ method: 'POST' }
		),
	like: (postId: string) =>
		request<InteractionResponse>(`/api/v1/posts/${encodeURIComponent(postId)}/like`, {
			method: 'POST'
		}),
	unlike: (postId: string) =>
		request<InteractionResponse>(`/api/v1/posts/${encodeURIComponent(postId)}/like`, {
			method: 'DELETE'
		}),
	react: (postId: string, emoji: string) =>
		request<InteractionResponse>(`/api/v1/posts/${encodeURIComponent(postId)}/react`, {
			method: 'POST',
			body: JSON.stringify({ emoji })
		}),
	unreact: (postId: string, emoji: string) =>
		request<InteractionResponse>(
			`/api/v1/posts/${encodeURIComponent(postId)}/react?emoji=${encodeURIComponent(emoji)}`,
			{ method: 'DELETE' }
		),
	repost: (postId: string) =>
		request<InteractionResponse>(`/api/v1/posts/${encodeURIComponent(postId)}/repost`, {
			method: 'POST'
		}),
	unrepost: (postId: string) =>
		request<InteractionResponse>(`/api/v1/posts/${encodeURIComponent(postId)}/repost`, {
			method: 'DELETE'
		}),
	follow: (target: string) =>
		request<{ follow: unknown; delivery?: Delivery }>('/api/v1/follows', {
			method: 'POST',
			body: JSON.stringify({ target })
		}),
	search: (
		q: string,
		params: {
			protocol?: string;
			scope?: string;
			from?: string;
			has?: string;
			is?: string;
			since?: string;
			until?: string;
			sort?: string;
			limit?: number;
		} = {}
	) => {
		const query = new URLSearchParams({ q });
		for (const key of ['protocol', 'scope', 'from', 'has', 'is', 'since', 'until', 'sort'] as const) {
			const value = params[key];
			if (value) query.set(key, value);
		}
		if (params.limit) query.set('limit', String(params.limit));
		return request<{
			query: string;
			text?: string;
			posts: PostView[];
			count: number;
			post_total?: number;
			accounts: Account[];
			account_count: number;
			tags: { name: string; count: number }[];
			parsed?: Record<string, unknown>;
		}>(`/api/v1/search?${query.toString()}`);
	},
	feeds: () => request<{ feeds: FeedInfo[]; count: number }>('/api/v1/feeds'),
	addFeed: (url: string) =>
		request<{ feed: FeedInfo }>('/api/v1/feeds', {
			method: 'POST',
			body: JSON.stringify({ url })
		}),
	deleteFeed: (id: string) =>
		request<void>(`/api/v1/feeds/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	refreshFeed: (id: string) =>
		request<{ feed: FeedInfo; new_posts: number }>(
			`/api/v1/feeds/${encodeURIComponent(id)}/refresh`,
			{ method: 'POST' }
		),
	feedItems: (limit = 50) =>
		request<{ posts: PostView[]; count: number }>(`/api/v1/feeds/items?limit=${limit}`),
	notifications: () =>
		request<{ notifications: NotificationItem[]; count: number }>('/api/v1/notifications'),
	notificationsRead: () =>
		request<void>('/api/v1/notifications/read', { method: 'POST' }),
	pushConfig: () => request<PushConfigInfo>('/api/v1/push/config'),
	pushSubscriptions: () =>
		request<{ subscriptions: PushSubscriptionInfo[]; count: number }>('/api/v1/push/subscriptions'),
	pushSubscribe: (body: {
		endpoint: string;
		keys: { p256dh: string; auth: string };
		user_agent?: string;
	}) =>
		request<{ subscription: PushSubscriptionInfo; count: number }>('/api/v1/push/subscriptions', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	pushUnsubscribe: (id: string) =>
		request<void>(`/api/v1/push/subscriptions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
	pushPreferences: () => request<PushPreferencesResponse>('/api/v1/push/preferences'),
	pushUpdatePreferences: (types: Record<string, boolean>) =>
		request<PushPreferencesResponse>('/api/v1/push/preferences', {
			method: 'PUT',
			body: JSON.stringify({ types })
		}),
	pushTest: () => request<PushTestResponse>('/api/v1/push/test', { method: 'POST' }),
	setPinnedPost: (postId: string) =>
		request<Account>('/api/v1/accounts/me/pinned-post', {
			method: 'PUT',
			body: JSON.stringify({ post_id: postId })
		}),
	tag: (tag: string, sort: 'latest' | 'popular' = 'latest') =>
		request<{
			tag: string;
			sort: string;
			posts: PostView[];
			count: number;
			total: number;
			protocol_counts: Record<string, number>;
			related_tags: { name: string; count: number }[];
		}>(`/api/v1/tags/${encodeURIComponent(tag.startsWith('#') ? tag : '#' + tag)}?sort=${sort}`),
	deliveries: () =>
		request<{ deliveries: Delivery[]; count: number }>('/api/v1/deliveries')
};
