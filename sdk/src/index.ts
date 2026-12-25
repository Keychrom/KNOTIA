/**
 * KNOTIA TypeScript SDK (v0.2).
 *
 * Dependency-free client for the KNOTIA REST API v1. Supports cookie sessions
 * and Bearer API tokens, timeline/post targets, crosspost deletion tracking,
 * media uploads, DMs, drafts, lists, feeds, notifications and protocol
 * integration endpoints.
 */

export type Protocol =
	| 'knotia'
	| 'activitypub'
	| 'nostr'
	| 'atproto'
	| 'concrnt'
	| 'matrix'
	| 'rss'
	| 'atom';
export type Visibility = 'public' | 'unlisted' | 'followers' | 'mentioned' | 'private';
export type SupportLevel = 'full' | 'partial' | 'unsupported';
export type DeliveryStatus = 'delivered' | 'partial' | 'failed' | 'refused';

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

export interface Post {
	id: string;
	author: Author;
	content: string;
	content_warning?: string;
	visibility: Visibility;
	created_at: string;
	updated_at?: string;
	edited?: boolean;
	in_reply_to?: string;
	quoted_post_id?: string;
	poll?: Poll;
	attachments?: Attachment[];
	tags?: Tag[];
	mentions?: string[];
	community?: CommunityInfo;
	source: Source;
}

export interface ReactionSummary {
	likes: number;
	emojis?: Record<string, number>;
	reposts: number;
}

export interface PostView extends Post {
	reactions: ReactionSummary;
	quoted_post?: PostView;
	bookmarked?: boolean;
}

export interface PostRevision {
	id: string;
	post_id: string;
	content: string;
	content_warning?: string;
	created_at: string;
}

export interface ThreadReply {
	post: PostView;
	replies: ThreadReply[];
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

export interface Account {
	id: string;
	username: string;
	handle: string;
	display_name: string;
	bio?: string;
	avatar_url?: string;
	header_url?: string;
	pinned_post_id?: string;
	public_key?: string;
	role?: string;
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

export interface AuthResponse {
	account: Account;
	token: string;
}

export interface APITokenInfo {
	id: string;
	account_id: string;
	name: string;
	prefix: string;
	created_at: string;
	last_used_at?: string;
}

export interface NotificationItem {
	id: string;
	account_id: string;
	type: string;
	post_id?: string;
	conversation_id?: string;
	actor: Author;
	summary?: string;
	read: boolean;
	created_at: string;
}

export interface Delivery {
	id: string;
	account_id?: string;
	post_id?: string;
	protocol: Protocol;
	capability: string;
	target?: string;
	status: DeliveryStatus;
	reason?: string;
	remote_object_id?: string;
	lossy?: boolean;
	created_at: string;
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

export interface CapabilitySet {
	protocol: Protocol;
	display_name: string;
	supports: Record<string, SupportLevel>;
	visibilities: Visibility[];
	notes?: Record<string, string>;
}

export interface PublishResult {
	post: PostView;
	deliveries: Delivery[];
}

export interface InteractionResult {
	reaction: Record<string, unknown>;
	delivery?: Delivery;
	summary: ReactionSummary;
}

export interface FollowResult {
	follow: Record<string, unknown>;
	delivery?: Delivery;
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
	kind: 'direct' | 'group';
	title?: string;
	display_title?: string;
	participant_ids?: string[];
	participants?: { id: string; username: string; display_name?: string; handle?: string; avatar_url?: string }[];
	created_by?: string;
	created_at: string;
	updated_at: string;
	unread_count?: number;
	last_message?: DirectMessage;
}

export interface DraftPayload {
	content: string;
	visibility?: Visibility;
	content_warning?: string;
	attachments?: Attachment[];
	scheduled_at?: string;
	quoted_post_id?: string;
	poll?: { options: string[]; multiple?: boolean; expires_in?: number };
}

export interface DraftInfo {
	id: string;
	content: string;
	visibility?: Visibility;
	scheduled_at?: string;
	created_at: string;
	updated_at?: string;
	error?: string;
}

export interface UserListInfo {
	id: string;
	account_id: string;
	title: string;
	description?: string;
	member_count?: number;
	created_at: string;
}

export interface FeedInfo {
	id: string;
	url: string;
	title?: string;
	account_id: string;
	last_fetched_at?: string;
	error?: string;
	created_at: string;
}

export interface TimelineViewInfo {
	id: string;
	account_id: string;
	name: string;
	protocols: Protocol[];
	created_at: string;
}

export interface BridgeStatus {
	nostr: { configured: boolean; pubkey?: string; npub?: string };
}

export interface ATProtoSessionStatus {
	connected: boolean;
	did?: string;
	handle?: string;
	pds?: string;
}

export interface AccountImportResult {
	account: Account;
	imported: Record<string, number | boolean>;
	errors: string[];
	dm_unmatched_peers?: string[];
	source_url?: string;
}

export class KnotiaApiError extends Error {
	readonly code: string;
	readonly status: number;

	constructor(message: string, code: string, status: number) {
		super(message);
		this.name = 'KnotiaApiError';
		this.code = code;
		this.status = status;
	}
}

export interface KnotiaClientOptions {
	baseUrl?: string;
	/** API token from POST /api/v1/auth/tokens (sent as Bearer). */
	token?: string;
	headers?: Record<string, string>;
}

export class KnotiaClient {
	readonly baseUrl: string;
	private token: string;
	private readonly headers: Record<string, string>;

	constructor(options: KnotiaClientOptions = {}) {
		this.baseUrl = (options.baseUrl ?? 'http://127.0.0.1:8787').replace(/\/$/, '');
		this.token = (options.token ?? '').trim();
		this.headers = { ...(options.headers ?? {}) };
	}

	setToken(token: string | null): void {
		this.token = (token ?? '').trim();
	}

	streamUrl(): string {
		return `${this.baseUrl}/api/v1/stream`;
	}

	private async request<T>(path: string, init?: RequestInit): Promise<T> {
		const isForm = typeof FormData !== 'undefined' && init?.body instanceof FormData;
		const headers: Record<string, string> = { ...this.headers };
		if (!isForm) headers['Content-Type'] = 'application/json';
		if (this.token) headers.Authorization = `Bearer ${this.token}`;
		Object.assign(headers, (init?.headers as Record<string, string> | undefined) ?? {});
		const res = await fetch(`${this.baseUrl}${path}`, {
			...init,
			credentials: 'include',
			headers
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
				// non-JSON error body
			}
			throw new KnotiaApiError(message, code, res.status);
		}
		if (res.status === 204) return undefined as T;
		return (await res.json()) as T;
	}

	// ---- Discovery ----

	health(): Promise<{ status: string; service: string; version: string }> {
		return this.request('/healthz');
	}

	meta(): Promise<Record<string, unknown>> {
		return this.request('/api/v1/meta');
	}

	capabilities(): Promise<{ capabilities: CapabilitySet[] }> {
		return this.request('/api/v1/capabilities');
	}

	updates(): Promise<{ version: string; updates: unknown[]; count: number }> {
		return this.request('/api/v1/updates');
	}

	update(version: string): Promise<Record<string, unknown>> {
		return this.request(`/api/v1/updates/${encodeURIComponent(version)}`);
	}

	// ---- Authentication ----

	register(input: {
		username: string;
		password: string;
		display_name?: string;
		bio?: string;
		avatar_url?: string;
	}): Promise<AuthResponse> {
		return this.request('/api/v1/auth/register', { method: 'POST', body: JSON.stringify(input) });
	}

	login(username: string, password: string): Promise<AuthResponse> {
		return this.request('/api/v1/auth/login', {
			method: 'POST',
			body: JSON.stringify({ username, password })
		});
	}

	logout(): Promise<void> {
		return this.request('/api/v1/auth/logout', { method: 'POST' });
	}

	me(): Promise<Account> {
		return this.request('/api/v1/auth/me');
	}

	listTokens(): Promise<{ tokens: APITokenInfo[]; count: number }> {
		return this.request('/api/v1/auth/tokens');
	}

	createToken(name: string): Promise<{ token: string; token_info: APITokenInfo; note: string }> {
		return this.request('/api/v1/auth/tokens', { method: 'POST', body: JSON.stringify({ name }) });
	}

	revokeToken(tokenId: string): Promise<void> {
		return this.request(`/api/v1/auth/tokens/${encodeURIComponent(tokenId)}`, { method: 'DELETE' });
	}

	// ---- Accounts & identities ----

	listAccounts(): Promise<{ accounts: Account[]; count: number; domain: string }> {
		return this.request('/api/v1/accounts');
	}

	getAccount(idOrHandle: string): Promise<Account> {
		return this.request(`/api/v1/accounts/${encodeURIComponent(idOrHandle)}`);
	}

	updateProfile(body: { display_name?: string; bio?: string; avatar_url?: string; header_url?: string }): Promise<Account> {
		return this.request('/api/v1/accounts/me', { method: 'PATCH', body: JSON.stringify(body) });
	}

	setPinnedPost(postId: string): Promise<Account> {
		return this.request('/api/v1/accounts/me/pinned-post', {
			method: 'PUT',
			body: JSON.stringify({ post_id: postId })
		});
	}

	tag(tag: string, sort: 'latest' | 'popular' = 'latest'): Promise<{
		tag: string;
		sort: string;
		posts: PostView[];
		count: number;
		total: number;
		protocol_counts: Record<string, number>;
		related_tags: { name: string; count: number }[];
	}> {
		const normalized = tag.startsWith('#') ? tag : '#' + tag;
		return this.request(`/api/v1/tags/${encodeURIComponent(normalized)}?sort=${sort}`);
	}

	accountPosts(idOrHandle: string, limit = 50): Promise<{ posts: PostView[]; count: number }> {
		return this.request(
			`/api/v1/accounts/${encodeURIComponent(idOrHandle)}/posts?limit=${encodeURIComponent(String(limit))}`
		);
	}

	following(): Promise<{ following: Record<string, unknown>[]; count: number }> {
		return this.request('/api/v1/accounts/me/following');
	}

	followers(): Promise<{ followers: Record<string, unknown>[]; count: number }> {
		return this.request('/api/v1/accounts/me/followers');
	}

	listIdentities(accountId: string): Promise<{ identities: LinkedIdentity[]; count: number }> {
		return this.request(`/api/v1/accounts/${encodeURIComponent(accountId)}/identities`);
	}

	linkIdentity(
		accountId: string,
		input: { protocol: Protocol; identifier: string; proof: { method: string; challenge?: string; signature?: string } }
	): Promise<LinkedIdentity> {
		return this.request(`/api/v1/accounts/${encodeURIComponent(accountId)}/identities`, {
			method: 'POST',
			body: JSON.stringify(input)
		});
	}

	exportAccount(): Promise<Record<string, unknown>> {
		return this.request('/api/v1/accounts/me/export');
	}

	importAccount(archive: unknown): Promise<AccountImportResult> {
		return this.request('/api/v1/accounts/me/import', { method: 'POST', body: JSON.stringify(archive) });
	}

	importAccountRemote(body: { source_url: string; token: string }): Promise<AccountImportResult> {
		return this.request('/api/v1/accounts/me/import/remote', {
			method: 'POST',
			body: JSON.stringify(body)
		});
	}

	// ---- Timeline ----

	timeline(
		params: { scope?: 'home' | 'local' | 'global'; protocol?: Protocol; community?: string; limit?: number } = {}
	): Promise<{ posts: PostView[]; count: number }> {
		const query = new URLSearchParams();
		if (params.scope) query.set('scope', params.scope);
		if (params.protocol) query.set('protocol', params.protocol);
		if (params.community) query.set('community', params.community);
		if (params.limit) query.set('limit', String(params.limit));
		const suffix = query.toString() ? `?${query.toString()}` : '';
		return this.request(`/api/v1/timeline${suffix}`);
	}

	timelineViews(): Promise<{ views: TimelineViewInfo[]; count: number }> {
		return this.request('/api/v1/timeline/views');
	}

	createTimelineView(name: string, protocols: Protocol[]): Promise<{ view: TimelineViewInfo }> {
		return this.request('/api/v1/timeline/views', { method: 'POST', body: JSON.stringify({ name, protocols }) });
	}

	updateTimelineView(id: string, body: { name?: string; protocols?: Protocol[] }): Promise<{ view: TimelineViewInfo }> {
		return this.request(`/api/v1/timeline/views/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) });
	}

	deleteTimelineView(id: string): Promise<void> {
		return this.request(`/api/v1/timeline/views/${encodeURIComponent(id)}`, { method: 'DELETE' });
	}

	reorderTimelineViews(ids: string[]): Promise<{ views: TimelineViewInfo[]; count: number }> {
		return this.request('/api/v1/timeline/views/reorder', { method: 'POST', body: JSON.stringify({ ids }) });
	}

	// ---- Posts & interactions ----

	getPost(postId: string): Promise<PostView> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}`);
	}

	thread(postId: string): Promise<{ ancestors: PostView[]; post: PostView; replies: ThreadReply[]; count: number }> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/thread`);
	}

	postRevisions(postId: string): Promise<{ revisions: PostRevision[]; count: number }> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/revisions`);
	}

	createPost(input: {
		account_id?: string;
		content: string;
		visibility?: Visibility;
		content_warning?: string;
		attachments?: Attachment[];
		quoted_post_id?: string;
		tags?: Tag[];
		mentions?: string[];
		poll?: { options: string[]; multiple?: boolean; expires_in?: number };
		targets?: string[];
	}): Promise<PublishResult> {
		return this.request('/api/v1/posts', {
			method: 'POST',
			body: JSON.stringify({ visibility: 'public', ...input })
		});
	}

	updatePost(postId: string, input: Record<string, unknown>): Promise<PublishResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}`, { method: 'PATCH', body: JSON.stringify(input) });
	}

	/** Delete a post and return server-side cross-service deletion results. */
	deletePost(postId: string, accountId?: string): Promise<DeletePostResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}?results=1`, {
			method: 'DELETE',
			body: accountId ? JSON.stringify({ account_id: accountId }) : undefined
		});
	}

	reply(
		postId: string,
		input: {
			account_id?: string;
			content: string;
			content_warning?: string;
			visibility?: Visibility;
		}
	): Promise<PublishResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/reply`, {
			method: 'POST',
			body: JSON.stringify(input)
		});
	}

	like(postId: string, accountId?: string): Promise<InteractionResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/like`, {
			method: 'POST',
			body: accountId ? JSON.stringify({ account_id: accountId }) : undefined
		});
	}

	react(postId: string, emoji: string, accountId?: string): Promise<InteractionResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/react`, {
			method: 'POST',
			body: JSON.stringify({ ...(accountId ? { account_id: accountId } : {}), emoji })
		});
	}

	repost(postId: string, accountId?: string): Promise<InteractionResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/repost`, {
			method: 'POST',
			body: accountId ? JSON.stringify({ account_id: accountId }) : undefined
		});
	}

	votePoll(postId: string, optionIds: string[]): Promise<{ post: PostView }> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/poll/vote`, {
			method: 'POST',
			body: JSON.stringify({ option_ids: optionIds })
		});
	}

	postCrossposts(postId: string): Promise<{ crossposts: CrosspostInfo[]; count: number }> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/crossposts`);
	}

	registerCrosspost(
		postId: string,
		body: { protocol: 'nostr' | 'concrnt' | 'matrix'; remote_id: string; target?: string }
	): Promise<{ crosspost: CrosspostInfo; created: boolean }> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/crossposts`, {
			method: 'POST',
			body: JSON.stringify(body)
		});
	}

	crossposts(): Promise<{ crossposts: CrosspostInfo[]; count: number }> {
		return this.request('/api/v1/crossposts');
	}

	registerStandaloneCrosspost(body: {
		protocol: 'nostr' | 'concrnt' | 'matrix';
		remote_id: string;
		target?: string;
	}): Promise<{ crosspost: CrosspostInfo; created: boolean }> {
		return this.request('/api/v1/crossposts', { method: 'POST', body: JSON.stringify(body) });
	}

	deleteCrosspostEntry(id: string): Promise<void> {
		return this.request(`/api/v1/crossposts/${encodeURIComponent(id)}`, { method: 'DELETE' });
	}

	deleteCrosspostRemote(id: string): Promise<{
		deleted: boolean;
		event_id?: string;
		accepted_relays?: number;
		total_relays?: number;
	}> {
		return this.request(`/api/v1/crossposts/${encodeURIComponent(id)}/delete`, { method: 'POST' });
	}

	// ---- Media ----

	async uploadMedia(file: Blob, filename = 'upload.bin'): Promise<{ media: MediaInfo; url: string }> {
		const form = new FormData();
		form.append('file', file, filename);
		return this.request('/api/v1/media', { method: 'POST', body: form });
	}

	listMedia(): Promise<{ media: (MediaInfo & { url: string })[]; count: number; storage: string }> {
		return this.request('/api/v1/media');
	}

	deleteMedia(id: string): Promise<void> {
		return this.request(`/api/v1/media/${encodeURIComponent(id)}`, { method: 'DELETE' });
	}

	// ---- Discovery, social & notifications ----

	search(
		query: string,
		params: { limit?: number; protocol?: Protocol; scope?: 'local' | 'all' } = {}
	): Promise<{
		query: string;
		scope: string;
		posts: PostView[];
		accounts: Account[];
		tags: { name: string; count: number }[];
		count: number;
	}> {
		const qs = new URLSearchParams({ q: query });
		if (params.limit) qs.set('limit', String(params.limit));
		if (params.protocol) qs.set('protocol', params.protocol);
		if (params.scope) qs.set('scope', params.scope);
		return this.request(`/api/v1/search?${qs.toString()}`);
	}

	trends(limit = 10): Promise<{ tags: { name: string; count: number }[]; count: number }> {
		return this.request(`/api/v1/trends?limit=${encodeURIComponent(String(limit))}`);
	}

	follow(accountId: string, target: string): Promise<FollowResult> {
		return this.request('/api/v1/follows', {
			method: 'POST',
			body: JSON.stringify({ account_id: accountId, target })
		});
	}

	unfollow(followId: string): Promise<void> {
		return this.request(`/api/v1/follows/${encodeURIComponent(followId)}`, { method: 'DELETE' });
	}

	notifications(accountId?: string): Promise<{ notifications: NotificationItem[]; count: number }> {
		const suffix = accountId ? `?account_id=${encodeURIComponent(accountId)}` : '';
		return this.request(`/api/v1/notifications${suffix}`);
	}

	markNotificationsRead(accountId?: string): Promise<void> {
		return this.request('/api/v1/notifications/read', {
			method: 'POST',
			body: accountId ? JSON.stringify({ account_id: accountId }) : undefined
		});
	}

	markNotificationRead(id: string): Promise<void> {
		return this.request(`/api/v1/notifications/${encodeURIComponent(id)}/read`, { method: 'POST' });
	}

	deliveries(accountId?: string): Promise<{ deliveries: Delivery[]; count: number }> {
		const suffix = accountId ? `?account_id=${encodeURIComponent(accountId)}` : '';
		return this.request(`/api/v1/deliveries${suffix}`);
	}

	bookmarks(limit = 50): Promise<{ posts: PostView[]; count: number }> {
		return this.request(`/api/v1/bookmarks?limit=${encodeURIComponent(String(limit))}`);
	}

	bookmarkPost(postId: string): Promise<{ bookmarked: boolean; created: boolean }> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/bookmark`, { method: 'POST' });
	}

	unbookmarkPost(postId: string): Promise<void> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/bookmark`, { method: 'DELETE' });
	}

	// ---- Direct messages ----

	dmConversations(): Promise<{ conversations: DMConversation[]; count: number; total_unread: number }> {
		return this.request('/api/v1/dm/conversations');
	}

	getDMConversation(id: string): Promise<DMConversation> {
		return this.request(`/api/v1/dm/conversations/${encodeURIComponent(id)}`);
	}

	createDMConversation(participants: string[], title?: string): Promise<{ conversation: DMConversation; created: boolean }> {
		return this.request('/api/v1/dm/conversations', {
			method: 'POST',
			body: JSON.stringify({ participants, title })
		});
	}

	dmMessages(
		conversationId: string,
		limit = 50,
		before?: string
	): Promise<{ conversation: DMConversation; messages: DirectMessage[]; count: number }> {
		const qs = new URLSearchParams({ limit: String(limit) });
		if (before) qs.set('before', before);
		return this.request(`/api/v1/dm/conversations/${encodeURIComponent(conversationId)}/messages?${qs.toString()}`);
	}

	sendDM(
		conversationId: string,
		content: string,
		attachments: Attachment[] = []
	): Promise<{ message: DirectMessage; conversation: DMConversation }> {
		return this.request(`/api/v1/dm/conversations/${encodeURIComponent(conversationId)}/messages`, {
			method: 'POST',
			body: JSON.stringify({ content, attachments })
		});
	}

	markDMRead(conversationId: string): Promise<{ conversation: DMConversation }> {
		return this.request(`/api/v1/dm/conversations/${encodeURIComponent(conversationId)}/read`, { method: 'POST' });
	}

	deleteDMMessage(messageId: string): Promise<void> {
		return this.request(`/api/v1/dm/messages/${encodeURIComponent(messageId)}`, { method: 'DELETE' });
	}

	// ---- Drafts ----

	drafts(): Promise<{ drafts: DraftInfo[]; count: number }> {
		return this.request('/api/v1/drafts');
	}

	createDraft(body: DraftPayload): Promise<{ draft: DraftInfo }> {
		return this.request('/api/v1/drafts', { method: 'POST', body: JSON.stringify(body) });
	}

	getDraft(id: string): Promise<{ draft: DraftInfo }> {
		return this.request(`/api/v1/drafts/${encodeURIComponent(id)}`);
	}

	updateDraft(id: string, body: DraftPayload): Promise<{ draft: DraftInfo }> {
		return this.request(`/api/v1/drafts/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) });
	}

	deleteDraft(id: string): Promise<void> {
		return this.request(`/api/v1/drafts/${encodeURIComponent(id)}`, { method: 'DELETE' });
	}

	publishDraft(id: string): Promise<PublishResult> {
		return this.request(`/api/v1/drafts/${encodeURIComponent(id)}/publish`, { method: 'POST' });
	}

	// ---- Lists & saved searches ----

	lists(): Promise<{ lists: UserListInfo[]; count: number }> {
		return this.request('/api/v1/lists');
	}

	createList(title: string, description = ''): Promise<{ list: UserListInfo }> {
		return this.request('/api/v1/lists', { method: 'POST', body: JSON.stringify({ title, description }) });
	}

	updateList(id: string, body: { title?: string; description?: string }): Promise<{ list: UserListInfo }> {
		return this.request(`/api/v1/lists/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) });
	}

	deleteList(id: string): Promise<void> {
		return this.request(`/api/v1/lists/${encodeURIComponent(id)}`, { method: 'DELETE' });
	}

	listTimeline(id: string, limit = 50): Promise<{ list: UserListInfo; posts: PostView[]; count: number }> {
		return this.request(`/api/v1/lists/${encodeURIComponent(id)}/timeline?limit=${encodeURIComponent(String(limit))}`);
	}

	addListMember(listId: string, actor: Record<string, unknown>): Promise<{ member: Record<string, unknown>; created: boolean }> {
		return this.request(`/api/v1/lists/${encodeURIComponent(listId)}/members`, { method: 'POST', body: JSON.stringify(actor) });
	}

	removeListMember(listId: string, memberId: string): Promise<void> {
		return this.request(`/api/v1/lists/${encodeURIComponent(listId)}/members/${encodeURIComponent(memberId)}`, { method: 'DELETE' });
	}

	savedSearches(): Promise<{ searches: { id: string; query: string; created_at: string }[]; count: number }> {
		return this.request('/api/v1/saved-searches');
	}

	createSavedSearch(query: string): Promise<{ search: { id: string; query: string }; created: boolean }> {
		return this.request('/api/v1/saved-searches', { method: 'POST', body: JSON.stringify({ query }) });
	}

	deleteSavedSearch(id: string): Promise<void> {
		return this.request(`/api/v1/saved-searches/${encodeURIComponent(id)}`, { method: 'DELETE' });
	}

	// ---- Feeds, feedback & announcements ----

	feeds(): Promise<{ feeds: FeedInfo[]; count: number }> {
		return this.request('/api/v1/feeds');
	}

	addFeed(url: string): Promise<{ feed: FeedInfo }> {
		return this.request('/api/v1/feeds', { method: 'POST', body: JSON.stringify({ url }) });
	}

	deleteFeed(id: string): Promise<void> {
		return this.request(`/api/v1/feeds/${encodeURIComponent(id)}`, { method: 'DELETE' });
	}

	refreshFeed(id: string): Promise<{ feed: FeedInfo; new_posts: number }> {
		return this.request(`/api/v1/feeds/${encodeURIComponent(id)}/refresh`, { method: 'POST' });
	}

	feedItems(limit = 50): Promise<{ posts: PostView[]; count: number }> {
		return this.request(`/api/v1/feeds/items?limit=${encodeURIComponent(String(limit))}`);
	}

	exportOPML(): Promise<string> {
		const headers: Record<string, string> = {};
		if (this.token) headers.Authorization = `Bearer ${this.token}`;
		return fetch(`${this.baseUrl}/api/v1/feeds/opml`, { credentials: 'include', headers }).then((res) => res.text());
	}

	importOPML(opml: string): Promise<{ imported: number; skipped: number; errors: string[] }> {
		return this.request('/api/v1/feeds/opml', { method: 'POST', body: JSON.stringify({ opml }) });
	}

	submitFeedback(input: { category: string; subject: string; message: string }): Promise<{ feedback: Record<string, unknown> }> {
		return this.request('/api/v1/feedback', { method: 'POST', body: JSON.stringify(input) });
	}

	myFeedback(): Promise<{ feedback: Record<string, unknown>[]; count: number }> {
		return this.request('/api/v1/feedback');
	}

	announcements(): Promise<{ announcements: Record<string, unknown>[]; count: number }> {
		return this.request('/api/v1/announcements');
	}

	// ---- Protocol integrations ----

	bridges(): Promise<BridgeStatus> {
		return this.request('/api/v1/bridges');
	}

	atprotoSessionStatus(): Promise<ATProtoSessionStatus> {
		return this.request('/api/v1/atproto/session');
	}

	createATProtoSession(identifier: string, appPassword: string): Promise<{ did: string; handle: string; pds: string }> {
		return this.request('/api/v1/atproto/session', {
			method: 'POST',
			body: JSON.stringify({ identifier, app_password: appPassword })
		});
	}

	publishNostrEvent(event: Record<string, unknown>): Promise<{ event_id: string; pubkey: string; accepted_relays: number; total_relays: number }> {
		return this.request('/api/v1/nostr/events', { method: 'POST', body: JSON.stringify(event) });
	}

	nostrBridgePost(content: string): Promise<{ event_id: string; pubkey: string; npub: string; accepted_relays: number; total_relays: number }> {
		return this.request('/api/v1/nostr/bridge/post', { method: 'POST', body: JSON.stringify({ content }) });
	}

	concrntCommunities(): Promise<{ communities: CommunityInfo[]; count: number }> {
		return this.request('/api/v1/concrnt/communities');
	}

	concrntCommit(signedDocument: Record<string, unknown>): Promise<{ signed_document: unknown; post?: PostView; removed_post_id?: string }> {
		return this.request('/api/v1/concrnt/commit', {
			method: 'POST',
			body: JSON.stringify({ signed_document: signedDocument })
		});
	}

	matrixRooms(server?: string): Promise<{ rooms: Record<string, unknown>[]; count: number; servers: string[] }> {
		const suffix = server ? `?server=${encodeURIComponent(server)}` : '';
		return this.request(`/api/v1/matrix/rooms${suffix}`);
	}
}

export default KnotiaClient;
