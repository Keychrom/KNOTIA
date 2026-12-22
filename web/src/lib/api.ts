export type Protocol = 'knotia' | 'activitypub' | 'nostr' | 'atproto' | 'matrix' | 'rss' | 'atom';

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
	visibility: string;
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
	created_at: string;
	linked_identities: LinkedIdentity[];
}

export interface Delivery {
	id: string;
	account_id?: string;
	protocol: Protocol;
	capability: string;
	target?: string;
	status: 'delivered' | 'partial' | 'failed' | 'refused';
	reason?: string;
	remote_object_id?: string;
	lossy?: boolean;
	created_at: string;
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

export function apiBaseLabel(): string {
	if (API_BASE) return API_BASE;
	return typeof window !== 'undefined' ? window.location.origin : 'same-origin';
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
	const res = await fetch(`${API_BASE}${path}`, {
		...init,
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

export const api = {
	accounts: () => request<{ accounts: Account[]; count: number; domain: string }>('/api/v1/accounts'),
	createAccount: (body: { username: string; display_name?: string; bio?: string }) =>
		request<Account>('/api/v1/accounts', { method: 'POST', body: JSON.stringify(body) }),
	account: (idOrHandle: string) =>
		request<Account>(`/api/v1/accounts/${encodeURIComponent(idOrHandle)}`),
	timeline: (protocol?: string) =>
		request<{ posts: PostView[]; count: number }>(
			`/api/v1/timeline?limit=50${protocol ? `&protocol=${encodeURIComponent(protocol)}` : ''}`
		),
	capabilities: () => request<{ capabilities: CapabilitySet[] }>('/api/v1/capabilities'),
	createPost: (body: { account_id: string; content: string; visibility: string }) =>
		request<{ post: PostView; deliveries: Delivery[] }>('/api/v1/posts', {
			method: 'POST',
			body: JSON.stringify(body)
		}),
	reply: (postId: string, body: { account_id: string; content: string; visibility: string }) =>
		request<{ post: PostView; deliveries: Delivery[] }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/reply`,
			{ method: 'POST', body: JSON.stringify(body) }
		),
	like: (postId: string, accountId: string) =>
		request<{ reaction: unknown; delivery?: Delivery; summary: ReactionSummary }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/like`,
			{ method: 'POST', body: JSON.stringify({ account_id: accountId }) }
		),
	react: (postId: string, accountId: string, emoji: string) =>
		request<{ reaction: unknown; delivery?: Delivery; summary: ReactionSummary }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/react`,
			{ method: 'POST', body: JSON.stringify({ account_id: accountId, emoji }) }
		),
	repost: (postId: string, accountId: string) =>
		request<{ reaction: unknown; delivery?: Delivery; summary: ReactionSummary }>(
			`/api/v1/posts/${encodeURIComponent(postId)}/repost`,
			{ method: 'POST', body: JSON.stringify({ account_id: accountId }) }
		),
	follow: (accountId: string, target: string) =>
		request<{ follow: unknown; delivery?: Delivery }>('/api/v1/follows', {
			method: 'POST',
			body: JSON.stringify({ account_id: accountId, target })
		}),
	search: (q: string) =>
		request<{ posts: PostView[]; count: number }>(`/api/v1/search?q=${encodeURIComponent(q)}`),
	notifications: (accountId: string) =>
		request<{ notifications: unknown[]; count: number }>(
			`/api/v1/notifications?account_id=${encodeURIComponent(accountId)}`
		),
	deliveries: (accountId?: string) =>
		request<{ deliveries: Delivery[]; count: number }>(
			`/api/v1/deliveries${accountId ? `?account_id=${encodeURIComponent(accountId)}` : ''}`
		)
};
