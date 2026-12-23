// Browser-side Matrix Client-Server API helper.
//
// The Matrix access token is held only in this browser (localStorage) and is
// sent directly to the user's chosen Matrix homeserver, never to the KNOTIA
// server. Matrix homeservers are required by the Matrix spec to support CORS.

export interface MatrixSession {
	homeserver: string;
	accessToken: string;
	userId: string;
}

export interface MatrixRoom {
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

export interface MatrixEvent {
	event_id: string;
	type: string;
	sender: string;
	room_id?: string;
	origin_server_ts?: number;
	content: Record<string, unknown>;
}

export interface MatrixProfile {
	displayname?: string;
	avatar_url?: string;
}

export interface MatrixSyncRoomData {
	timeline?: {
		events?: MatrixEvent[];
		limited?: boolean;
		prev_batch?: string;
	};
	state?: {
		events?: MatrixEvent[];
	};
	unread_notifications?: {
		notification_count?: number;
		highlight_count?: number;
	};
	summary?: Record<string, unknown>;
}

export interface MatrixSyncResult {
	next_batch?: string;
	rooms?: {
		join?: Record<string, MatrixSyncRoomData>;
		invite?: Record<string, Record<string, unknown>>;
		leave?: Record<string, Record<string, unknown>>;
	};
}

export const MATRIX_HOMESERVER_KEY = 'knotia-matrix-homeserver';
export const MATRIX_TOKEN_KEY = 'knotia-matrix-token';
export const MATRIX_USER_ID_KEY = 'knotia-matrix-user-id';
export const MATRIX_TARGET_ROOM_KEY = 'knotia-matrix-target';
export const DEFAULT_MATRIX_HOMESERVER = 'https://matrix.org';

export interface MatrixTargetRoom {
	room_id: string;
	name?: string;
	homeserver: string;
}

export class MatrixError extends Error {
	errcode: string;
	status: number;

	constructor(message: string, errcode: string, status: number) {
		super(message);
		this.name = 'MatrixError';
		this.errcode = errcode;
		this.status = status;
	}
}

export function normalizeMatrixHomeserver(raw: string): string {
	let value = (raw ?? '').trim();
	if (!value) value = DEFAULT_MATRIX_HOMESERVER;
	if (!/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) value = `https://${value}`;
	const url = new URL(value);
	if (url.protocol !== 'https:' && url.protocol !== 'http:') {
		throw new Error('Matrix ホームサーバーは http:// または https:// の URL を入力してください');
	}
	if (!url.hostname) throw new Error('Matrix ホームサーバーの URL が不正です');
	return `${url.protocol}//${url.host}`.replace(/\/+$/, '');
}

function browserStorage(): Storage | null {
	if (typeof window === 'undefined') return null;
	try {
		return window.localStorage;
	} catch {
		return null;
	}
}

export function loadMatrixSession(): MatrixSession | null {
	const storage = browserStorage();
	if (!storage) return null;
	const token = storage.getItem(MATRIX_TOKEN_KEY)?.trim() ?? '';
	const rawHomeserver = storage.getItem(MATRIX_HOMESERVER_KEY) ?? '';
	const userId = storage.getItem(MATRIX_USER_ID_KEY)?.trim() ?? '';
	if (!token || !rawHomeserver) return null;
	try {
		return { homeserver: normalizeMatrixHomeserver(rawHomeserver), accessToken: token, userId };
	} catch {
		return null;
	}
}

export function saveMatrixSession(session: MatrixSession): void {
	const storage = browserStorage();
	if (!storage) return;
	storage.setItem(MATRIX_HOMESERVER_KEY, normalizeMatrixHomeserver(session.homeserver));
	storage.setItem(MATRIX_TOKEN_KEY, session.accessToken.trim());
	storage.setItem(MATRIX_USER_ID_KEY, session.userId.trim());
}

export function clearMatrixSession(): void {
	const storage = browserStorage();
	if (!storage) return;
	storage.removeItem(MATRIX_HOMESERVER_KEY);
	storage.removeItem(MATRIX_TOKEN_KEY);
	storage.removeItem(MATRIX_USER_ID_KEY);
	storage.removeItem(MATRIX_TARGET_ROOM_KEY);
}

export function loadMatrixTargetRoom(): MatrixTargetRoom | null {
	const storage = browserStorage();
	if (!storage) return null;
	try {
		const raw = storage.getItem(MATRIX_TARGET_ROOM_KEY);
		if (!raw) return null;
		const parsed = JSON.parse(raw) as Partial<MatrixTargetRoom>;
		if (typeof parsed.room_id !== 'string' || !parsed.room_id.trim()) return null;
		const homeserver = normalizeMatrixHomeserver(typeof parsed.homeserver === 'string' ? parsed.homeserver : '');
		return {
			room_id: parsed.room_id.trim(),
			name: typeof parsed.name === 'string' ? parsed.name : undefined,
			homeserver
		};
	} catch {
		return null;
	}
}

export function saveMatrixTargetRoom(target: MatrixTargetRoom): void {
	const storage = browserStorage();
	if (!storage) return;
	storage.setItem(
		MATRIX_TARGET_ROOM_KEY,
		JSON.stringify({
			room_id: target.room_id,
			name: target.name ?? '',
			homeserver: normalizeMatrixHomeserver(target.homeserver)
		})
	);
}

export function clearMatrixTargetRoom(): void {
	browserStorage()?.removeItem(MATRIX_TARGET_ROOM_KEY);
}

export function matrixMediaDownloadURL(homeserver: string, mxc: string): string {
	const raw = (mxc ?? '').trim();
	if (!raw.startsWith('mxc://')) return raw;
	const rest = raw.slice('mxc://'.length);
	const slash = rest.indexOf('/');
	if (slash <= 0 || slash === rest.length - 1) return raw;
	const server = rest.slice(0, slash);
	const mediaId = rest.slice(slash + 1);
	return `${homeserver.replace(/\/+$/, '')}/_matrix/media/v3/download/${encodeURIComponent(server)}/${encodeURIComponent(mediaId)}`;
}

function matrixErrorMessage(status: number, body: unknown, fallback: string): { message: string; errcode: string } {
	const record = (body ?? {}) as Record<string, unknown>;
	const errcode = typeof record.errcode === 'string' ? record.errcode : '';
	const serverMessage = typeof record.error === 'string' ? record.error : '';
	let message = serverMessage || fallback || `HTTP ${status}`;
	switch (errcode) {
		case 'M_UNKNOWN_TOKEN':
		case 'M_MISSING_TOKEN':
			message = 'Matrix のアクセストークンが無効または期限切れです。設定で確認してください。';
			break;
		case 'M_FORBIDDEN':
			message = 'この操作を行う権限がありません（ルームに未参加、またはアクセストークンの権限不足）。';
			break;
		case 'M_UNKNOWN_ROOM':
		case 'M_NOT_FOUND':
			message = 'ルームまたはユーザーが見つかりません。';
			break;
		case 'M_LIMIT_EXCEEDED':
			message = 'Matrix ホームサーバーのレート制限に達しました。少し待って再試行してください。';
			break;
	}
	return { message, errcode };
}

export function matrixErrorText(err: unknown): string {
	if (err instanceof MatrixError) return err.message;
	if (err instanceof TypeError) {
		return 'Matrix ホームサーバーに接続できませんでした（URL またはネットワーク、CORS 設定を確認してください）。';
	}
	if (err instanceof Error) return err.message;
	return 'Matrix 操作に失敗しました。';
}

function randomTxnId(): string {
	return `${Date.now()}.${Math.random().toString(36).slice(2, 12)}`;
}

function matrixLocalpart(userId: string): string {
	const raw = userId.startsWith('@') ? userId.slice(1) : userId;
	const idx = raw.indexOf(':');
	return idx > 0 ? raw.slice(0, idx) : raw;
}

function messageInfo(content: Record<string, unknown>): {
	mimetype?: string;
	filename?: string;
	size?: number;
	width?: number;
	height?: number;
} {
	const info = (content.info ?? {}) as Record<string, unknown>;
	const result: { mimetype?: string; filename?: string; size?: number; width?: number; height?: number } = {};
	if (typeof info.mimetype === 'string') result.mimetype = info.mimetype;
	if (typeof content.filename === 'string') result.filename = content.filename;
	else if (typeof content.body === 'string') result.filename = content.body;
	if (typeof info.size === 'number') result.size = info.size;
	if (typeof info.w === 'number') result.width = info.w;
	if (typeof info.h === 'number') result.height = info.h;
	return result;
}

async function imageSize(file: File): Promise<{ width: number; height: number } | null> {
	if (typeof window === 'undefined' || !file.type.startsWith('image/')) return null;
	return await new Promise((resolve) => {
		const url = URL.createObjectURL(file);
		const img = new Image();
		img.onload = () => {
			const size = img.naturalWidth && img.naturalHeight
				? { width: img.naturalWidth, height: img.naturalHeight }
				: null;
			URL.revokeObjectURL(url);
			resolve(size);
		};
		img.onerror = () => {
			URL.revokeObjectURL(url);
			resolve(null);
		};
		img.src = url;
	});
}

export class MatrixClient {
	readonly session: MatrixSession;
	private profileCache = new Map<string, MatrixProfile>();

	constructor(session: MatrixSession) {
		this.session = { ...session, homeserver: normalizeMatrixHomeserver(session.homeserver) };
	}

	private url(path: string): string {
		return `${this.session.homeserver}${path}`;
	}

	private async request<T>(
		method: string,
		path: string,
		body?: unknown,
		rawBody?: BodyInit,
		contentType?: string,
		signal?: AbortSignal
	): Promise<T> {
		const headers: Record<string, string> = {
			Authorization: `Bearer ${this.session.accessToken}`,
			Accept: 'application/json'
		};
		let payload: BodyInit | undefined;
		if (rawBody !== undefined) {
			payload = rawBody;
			headers['Content-Type'] = contentType || 'application/octet-stream';
		} else if (body !== undefined) {
			payload = JSON.stringify(body);
			headers['Content-Type'] = 'application/json';
		}
		const res = await fetch(this.url(path), { method, headers, body: payload, signal });
		const text = await res.text();
		let parsed: unknown = null;
		if (text) {
			try {
				parsed = JSON.parse(text);
			} catch {
				parsed = null;
			}
		}
		if (!res.ok) {
			const { message, errcode } = matrixErrorMessage(res.status, parsed, res.statusText);
			throw new MatrixError(message, errcode, res.status);
		}
		return (parsed ?? {}) as T;
	}

	async whoami(): Promise<string> {
		const res = await this.request<{ user_id?: string }>('GET', '/_matrix/client/v3/account/whoami');
		if (!res.user_id) throw new MatrixError('whoami に user_id がありません', 'M_UNKNOWN', 500);
		return res.user_id;
	}

	async publicRooms(limit = 50): Promise<MatrixRoom[]> {
		const res = await this.request<{ chunk?: MatrixRoom[] }>('GET', `/_matrix/client/v3/publicRooms?limit=${limit}`);
		return (res.chunk ?? []).map((room) => ({ ...room, server: this.session.homeserver }));
	}

	async joinedRoomIds(): Promise<string[]> {
		const res = await this.request<{ joined_rooms?: string[] }>('GET', '/_matrix/client/v3/joined_rooms');
		return res.joined_rooms ?? [];
	}

	private async stateContent(roomId: string, type: string, key = ''): Promise<Record<string, unknown> | null> {
		const encodedRoom = encodeURIComponent(roomId);
		const suffix = key ? `/${encodeURIComponent(key)}` : '';
		try {
			return await this.request<Record<string, unknown>>(
				'GET',
				`/_matrix/client/v3/rooms/${encodedRoom}/state/${type}${suffix}`
			);
		} catch {
			return null;
		}
	}

	async roomInfo(roomId: string): Promise<MatrixRoom> {
		const [nameContent, aliasContent, topicContent] = await Promise.all([
			this.stateContent(roomId, 'm.room.name'),
			this.stateContent(roomId, 'm.room.canonical_alias'),
			this.stateContent(roomId, 'm.room.topic')
		]);
		const name = typeof nameContent?.name === 'string' ? nameContent.name : '';
		const alias = typeof aliasContent?.alias === 'string' ? aliasContent.alias : '';
		const topic = typeof topicContent?.topic === 'string' ? topicContent.topic : '';
		return {
			room_id: roomId,
			server: this.session.homeserver,
			name: name || alias || roomId,
			canonical_alias: alias || undefined,
			topic: topic || undefined
		};
	}

	async joinedRooms(): Promise<MatrixRoom[]> {
		const ids = await this.joinedRoomIds();
		const rooms = await Promise.all(
			ids.map(async (id) => {
				try {
					return await this.roomInfo(id);
				} catch {
					return { room_id: id, server: this.session.homeserver, name: id } satisfies MatrixRoom;
				}
			})
		);
		return rooms.sort((a, b) => (a.name ?? a.room_id).localeCompare(b.name ?? b.room_id));
	}

	async messages(roomId: string, limit = 50): Promise<MatrixEvent[]> {
		const filter = encodeURIComponent(JSON.stringify({ types: ['m.room.message', 'm.room.encrypted'] }));
		const encodedRoom = encodeURIComponent(roomId);
		const res = await this.request<{ chunk?: MatrixEvent[] }>(
			'GET',
			`/_matrix/client/v3/rooms/${encodedRoom}/messages?dir=b&limit=${limit}&filter=${filter}`
		);
		const events = (res.chunk ?? [])
			.filter((ev) => (ev.type === 'm.room.message' || ev.type === 'm.room.encrypted') && ev.event_id && ev.sender)
			.map((ev) => ({ ...ev, room_id: ev.room_id || roomId }));
		return events.reverse();
	}

	async sync(since: string | null, timeoutMs = 25000, signal?: AbortSignal): Promise<MatrixSyncResult> {
		const filter = encodeURIComponent(
			JSON.stringify({
				presence: { not_types: ['*'] },
				account_data: { not_types: ['*'] },
				room: {
					timeline: { limit: 30 },
					state: { lazy_load_members: true },
					ephemeral: { not_types: ['*'] },
					account_data: { not_types: ['*'] }
				}
			})
		);
		const params = new URLSearchParams({ timeout: String(timeoutMs), filter });
		if (since) params.set('since', since);
		return await this.request<MatrixSyncResult>(
			'GET',
			`/_matrix/client/v3/sync?${params.toString()}`,
			undefined,
			undefined,
			undefined,
			signal
		);
	}

	async markRead(roomId: string, eventId: string): Promise<void> {
		if (!roomId || !eventId) return;
		try {
			await this.request<Record<string, unknown>>(
				'POST',
				`/_matrix/client/v3/rooms/${encodeURIComponent(roomId)}/read_markers`,
				{ 'm.fully_read': eventId, 'm.read': eventId }
			);
		} catch {
			// read receipts are best effort
		}
	}

	async joinRoom(roomIdOrAlias: string): Promise<string> {
		const res = await this.request<{ room_id?: string }>(
			'POST',
			`/_matrix/client/v3/join/${encodeURIComponent(roomIdOrAlias)}`,
			{}
		);
		return res.room_id || roomIdOrAlias;
	}

	async leaveRoom(roomId: string): Promise<void> {
		await this.request<Record<string, unknown>>(
			'POST',
			`/_matrix/client/v3/rooms/${encodeURIComponent(roomId)}/leave`,
			{}
		);
	}

	async profile(userId: string): Promise<MatrixProfile> {
		const cached = this.profileCache.get(userId);
		if (cached) return cached;
		try {
			const profile = await this.request<MatrixProfile>(
				'GET',
				`/_matrix/client/v3/profile/${encodeURIComponent(userId)}`
			);
			const result: MatrixProfile = {
				displayname: typeof profile.displayname === 'string' ? profile.displayname : undefined,
				avatar_url: typeof profile.avatar_url === 'string' ? profile.avatar_url : undefined
			};
			this.profileCache.set(userId, result);
			return result;
		} catch {
			const empty: MatrixProfile = {};
			this.profileCache.set(userId, empty);
			return empty;
		}
	}

	displayName(userId: string, profile?: MatrixProfile): string {
		if (profile?.displayname) return profile.displayname;
		return matrixLocalpart(userId);
	}

	private async sendEvent(roomId: string, content: Record<string, unknown>): Promise<string> {
		const txnId = randomTxnId();
		const res = await this.request<{ event_id?: string }>(
			'PUT',
			`/_matrix/client/v3/rooms/${encodeURIComponent(roomId)}/send/m.room.message/${encodeURIComponent(txnId)}`,
			content
		);
		return res.event_id ?? '';
	}

	async sendText(roomId: string, text: string, replyToEventId?: string): Promise<string> {
		const body = text.trim();
		if (!body) throw new MatrixError('メッセージを入力してください', 'M_INVALID', 400);
		const content: Record<string, unknown> = { msgtype: 'm.text', body };
		if (replyToEventId) {
			content['m.relates_to'] = { 'm.in_reply_to': { event_id: replyToEventId } };
		}
		return await this.sendEvent(roomId, content);
	}

	async redactEvent(roomId: string, eventId: string, reason = 'deleted from KNOTIA'): Promise<string> {
		if (!roomId || !eventId) throw new MatrixError('ルーム ID またはイベント ID がありません', 'M_INVALID', 400);
		const txnId = randomTxnId();
		const res = await this.request<{ event_id?: string }>(
			'PUT',
			`/_matrix/client/v3/rooms/${encodeURIComponent(roomId)}/redact/${encodeURIComponent(eventId)}/${encodeURIComponent(txnId)}`,
			{ reason }
		);
		return res.event_id ?? '';
	}

	async uploadMedia(file: File): Promise<string> {
		const encodedName = encodeURIComponent(file.name || 'upload');
		let res: Response;
		try {
			res = await fetch(this.url(`/_matrix/media/v3/upload?filename=${encodedName}`), {
				method: 'POST',
				headers: {
					Authorization: `Bearer ${this.session.accessToken}`,
					'Content-Type': file.type || 'application/octet-stream'
				},
				body: file
			});
		} catch {
			throw new TypeError('Matrix ホームサーバーに接続できませんでした');
		}
		const text = await res.text();
		let parsed: unknown = null;
		if (text) {
			try {
				parsed = JSON.parse(text);
			} catch {
				parsed = null;
			}
		}
		if (!res.ok) {
			const { message, errcode } = matrixErrorMessage(res.status, parsed, res.statusText);
			throw new MatrixError(message, errcode, res.status);
		}
		const contentUri = (parsed as { content_uri?: string } | null)?.content_uri;
		if (!contentUri) throw new MatrixError('メディアのアップロードに失敗しました', 'M_UNKNOWN', 500);
		return contentUri;
	}

	async sendMedia(roomId: string, file: File, replyToEventId?: string, caption?: string): Promise<string> {
		const contentUri = await this.uploadMedia(file);
		const mimetype = file.type || 'application/octet-stream';
		let msgtype = 'm.file';
		if (mimetype.startsWith('image/')) msgtype = 'm.image';
		else if (mimetype.startsWith('video/')) msgtype = 'm.video';
		else if (mimetype.startsWith('audio/')) msgtype = 'm.audio';
		const info: Record<string, unknown> = { mimetype, size: file.size };
		if (msgtype === 'm.image') {
			const dimensions = await imageSize(file);
			if (dimensions) {
				info.w = dimensions.width;
				info.h = dimensions.height;
			}
		}
		const content: Record<string, unknown> = {
			msgtype,
			body: caption?.trim() || file.name || 'file',
			filename: file.name || 'file',
			url: contentUri,
			info
		};
		if (replyToEventId) {
			content['m.relates_to'] = { 'm.in_reply_to': { event_id: replyToEventId } };
		}
		return await this.sendEvent(roomId, content);
	}

	async downloadMedia(mxc: string): Promise<string> {
		const raw = (mxc ?? '').trim();
		if (!raw.startsWith('mxc://')) throw new MatrixError('不正な mxc URL です', 'M_INVALID', 400);
		const rest = raw.slice('mxc://'.length);
		const slash = rest.indexOf('/');
		if (slash <= 0 || slash === rest.length - 1) throw new MatrixError('不正な mxc URL です', 'M_INVALID', 400);
		const server = rest.slice(0, slash);
		const mediaId = rest.slice(slash + 1);
		const endpoints = [
			`/_matrix/client/v1/media/download/${encodeURIComponent(server)}/${encodeURIComponent(mediaId)}`,
			`/_matrix/media/v3/download/${encodeURIComponent(server)}/${encodeURIComponent(mediaId)}`
		];
		let lastError: unknown = null;
		for (const endpoint of endpoints) {
			try {
				const res = await fetch(this.url(endpoint), {
					headers: { Authorization: `Bearer ${this.session.accessToken}` }
				});
				if (res.ok) {
					const blob = await res.blob();
					return URL.createObjectURL(blob);
				}
				if (res.status !== 404 && res.status !== 405) {
					lastError = new MatrixError('メディアを読み込めませんでした', 'M_MEDIA', res.status);
					break;
				}
			} catch (e) {
				lastError = e;
			}
		}
		throw lastError instanceof Error ? lastError : new TypeError('Matrix メディアの取得に失敗しました');
	}
}

export function matrixEventMedia(event: MatrixEvent): {
	mxc?: string;
	mimetype?: string;
	filename?: string;
	size?: number;
	width?: number;
	height?: number;
} | null {
	if (event.type !== 'm.room.message') return null;
	const content = event.content ?? {};
	const url = typeof content.url === 'string' ? content.url : '';
	if (!url) return null;
	const info = messageInfo(content);
	return {
		mxc: url.startsWith('mxc://') ? url : undefined,
		mimetype: info.mimetype,
		filename: info.filename,
		size: info.size,
		width: info.width,
		height: info.height
	};
}

export function matrixReplyTarget(event: MatrixEvent): string {
	const content = event.content ?? {};
	const relates = (content['m.relates_to'] ?? {}) as Record<string, unknown>;
	const reply = (relates['m.in_reply_to'] ?? content['m.in_reply_to'] ?? {}) as Record<string, unknown>;
	return typeof reply.event_id === 'string' ? reply.event_id : '';
}
