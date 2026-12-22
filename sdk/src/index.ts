/**
 * KNOTIA TypeScript SDK (v0.1).
 *
 * A small, dependency-free client for the KNOTIA REST API. It mirrors the
 * protocol-agnostic model: posts, reactions, follows and deliveries all carry
 * provenance and explicit capability results.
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

export interface Post {
	id: string;
	author: Author;
	content: string;
	content_warning?: string;
	visibility: Visibility;
	created_at: string;
	updated_at?: string;
	in_reply_to?: string;
	quoted_post_id?: string;
	attachments?: Attachment[];
	tags?: Tag[];
	mentions?: string[];
	source: Source;
}

export interface ReactionSummary {
	likes: number;
	emojis?: Record<string, number>;
	reposts: number;
}

export interface PostView extends Post {
	reactions: ReactionSummary;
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
	public_key?: string;
	role?: string;
	created_at: string;
	linked_identities: LinkedIdentity[];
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
	actor: Author;
	summary?: string;
	read: boolean;
	created_at: string;
}

export interface Delivery {
	id: string;
	account_id?: string;
	protocol: Protocol;
	capability: string;
	target?: string;
	status: DeliveryStatus;
	reason?: string;
	remote_object_id?: string;
	lossy?: boolean;
	created_at: string;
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
	headers?: Record<string, string>;
}

export class KnotiaClient {
	readonly baseUrl: string;
	private readonly headers: Record<string, string>;

	constructor(options: KnotiaClientOptions = {}) {
		this.baseUrl = (options.baseUrl ?? 'http://127.0.0.1:8787').replace(/\/$/, '');
		this.headers = { 'Content-Type': 'application/json', ...(options.headers ?? {}) };
	}

	private async request<T>(path: string, init?: RequestInit): Promise<T> {
		const res = await fetch(`${this.baseUrl}${path}`, {
			...init,
			credentials: 'include',
			headers: { ...this.headers, ...(init?.headers ?? {}) }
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
		if (res.status === 204) {
			return undefined as T;
		}
		return (await res.json()) as T;
	}

	// ---- Discovery ----

	health(): Promise<{ status: string; service: string; version: string }> {
		return this.request('/healthz');
	}

	capabilities(): Promise<{ capabilities: CapabilitySet[] }> {
		return this.request('/api/v1/capabilities');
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
		return this.request('/api/v1/auth/tokens', {
			method: 'POST',
			body: JSON.stringify({ name })
		});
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

	// ---- Timeline & posts ----

	timeline(params: { limit?: number; protocol?: Protocol } = {}): Promise<{ posts: PostView[]; count: number }> {
		const query = new URLSearchParams();
		if (params.limit) query.set('limit', String(params.limit));
		if (params.protocol) query.set('protocol', params.protocol);
		const suffix = query.toString() ? `?${query.toString()}` : '';
		return this.request(`/api/v1/timeline${suffix}`);
	}

	getPost(postId: string): Promise<PostView> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}`);
	}

	createPost(input: {
		account_id?: string;
		content: string;
		visibility?: Visibility;
		content_warning?: string;
		tags?: Tag[];
		mentions?: string[];
	}): Promise<PublishResult> {
		return this.request('/api/v1/posts', {
			method: 'POST',
			body: JSON.stringify({ visibility: 'public', ...input })
		});
	}

	reply(
		postId: string,
		input: { account_id?: string; content: string; visibility?: Visibility }
	): Promise<PublishResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/reply`, {
			method: 'POST',
			body: JSON.stringify(input)
		});
	}

	deletePost(postId: string, accountId: string): Promise<void> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}`, {
			method: 'DELETE',
			body: JSON.stringify({ account_id: accountId })
		});
	}

	// ---- Interactions ----

	like(postId: string, accountId: string): Promise<InteractionResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/like`, {
			method: 'POST',
			body: JSON.stringify({ account_id: accountId })
		});
	}

	react(postId: string, accountId: string, emoji: string): Promise<InteractionResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/react`, {
			method: 'POST',
			body: JSON.stringify({ account_id: accountId, emoji })
		});
	}

	repost(postId: string, accountId: string): Promise<InteractionResult> {
		return this.request(`/api/v1/posts/${encodeURIComponent(postId)}/repost`, {
			method: 'POST',
			body: JSON.stringify({ account_id: accountId })
		});
	}

	follow(accountId: string, target: string): Promise<FollowResult> {
		return this.request('/api/v1/follows', {
			method: 'POST',
			body: JSON.stringify({ account_id: accountId, target })
		});
	}

	// ---- Discovery & logs ----

	search(query: string, limit?: number): Promise<{ query: string; scope: string; posts: PostView[]; count: number }> {
		const queryParams = new URLSearchParams({ q: query });
		if (limit) queryParams.set('limit', String(limit));
		return this.request(`/api/v1/search?${queryParams.toString()}`);
	}

	notifications(accountId?: string): Promise<{ notifications: NotificationItem[]; count: number }> {
		const suffix = accountId ? `?account_id=${encodeURIComponent(accountId)}` : '';
		return this.request(`/api/v1/notifications${suffix}`);
	}

	markNotificationsRead(accountId: string): Promise<void> {
		return this.request('/api/v1/notifications/read', {
			method: 'POST',
			body: JSON.stringify({ account_id: accountId })
		});
	}

	deliveries(accountId?: string): Promise<{ deliveries: Delivery[]; count: number }> {
		const suffix = accountId ? `?account_id=${encodeURIComponent(accountId)}` : '';
		return this.request(`/api/v1/deliveries${suffix}`);
	}
}

export default KnotiaClient;
