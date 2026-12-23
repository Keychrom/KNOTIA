<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { api, type PostView } from './api';
	import Icon from './Icon.svelte';
	import MatrixMedia from './MatrixMedia.svelte';
	import {
		MatrixClient,
		clearMatrixSession,
		clearMatrixTargetRoom,
		matrixErrorText,
		matrixEventMedia,
		matrixReplyTarget,
		saveMatrixTargetRoom,
		type MatrixEvent,
		type MatrixProfile,
		type MatrixSyncResult,
		type MatrixRoom,
		type MatrixSession,
		type MatrixTargetRoom
	} from './matrix';

	let {
		session,
		targetRoom,
		onOpenSettings,
		onSessionChange,
		onTargetChange
	}: {
		session: MatrixSession | null;
		targetRoom: MatrixTargetRoom | null;
		onOpenSettings: () => void;
		onSessionChange?: (session: MatrixSession | null) => void;
		onTargetChange?: (target: MatrixTargetRoom | null) => void;
	} = $props();

	interface DisplayMedia {
		mxc?: string;
		url?: string;
		mimetype?: string;
		filename?: string;
		size?: number;
		width?: number;
		height?: number;
	}

	interface DisplayMessage {
		id: string;
		sender: string;
		senderName: string;
		ts: number;
		msgtype: string;
		body: string;
		encrypted?: boolean;
		replyTo?: string;
		media?: DisplayMedia;
	}

	interface SelectedRoom {
		room_id: string;
		name?: string;
		topic?: string;
		canonical_alias?: string;
		server?: string;
		num_joined_members?: number;
	}

	const allowedMsgTypes = ['m.text', 'm.notice', 'm.emote', 'm.image', 'm.file', 'm.video', 'm.audio'];

	const client = $derived(session ? new MatrixClient(session) : null);
	const sessionKey = $derived(session ? `${session.homeserver}|${session.userId}|${session.accessToken}` : '');

	let publicRooms = $state<MatrixRoom[]>([]);
	let publicServers = $state<string[]>([]);
	let publicServer = $state('');
	let publicLoading = $state(false);
	let publicError = $state('');

	let joinedRooms = $state<MatrixRoom[]>([]);
	let joinedLoading = $state(false);
	let joinedError = $state('');

	let tab = $state<'joined' | 'public'>('public');
	let roomQuery = $state('');

	let selected = $state<SelectedRoom | null>(null);
	let messages = $state<DisplayMessage[]>([]);
	let messagesLoading = $state(false);
	let messagesError = $state('');

	let composerText = $state('');
	let replyTarget = $state<DisplayMessage | null>(null);
	let attachment = $state<File | null>(null);
	let fileInputEl = $state<HTMLInputElement | null>(null);
	let sendBusy = $state(false);
	let sendError = $state('');
	let joinBusy = $state(false);
	let actionNotice = $state('');

	let liveEnabled = $state(true);
	let syncStatus = $state<'idle' | 'connecting' | 'live' | 'error'>('idle');
	let syncError = $state('');
	let lastSyncAt = $state(0);
	let roomUnread = $state<Record<string, number>>({});
	let syncAbort: AbortController | null = null;
	let syncLoopId = 0;

	let lastSessionKey = '';
	$effect(() => {
		const key = sessionKey;
		if (key === lastSessionKey) return;
		lastSessionKey = key;
		stopLiveSync();
		joinedRooms = [];
		joinedError = '';
		selected = null;
		messages = [];
		messagesError = '';
		replyTarget = null;
		actionNotice = '';
		roomUnread = {};
		if (key) {
			tab = 'joined';
			void loadJoined().then(() => {
				if (lastSessionKey === key) void startLiveSync();
			});
		} else {
			tab = 'public';
		}
	});

	onMount(() => {
		try {
			liveEnabled = localStorage.getItem('knotia-matrix-live') !== '0';
		} catch {
			// keep default
		}
		void loadPublicRooms();
		if (!liveEnabled) stopLiveSync();
	});

	onDestroy(() => {
		stopLiveSync();
	});

	function stopLiveSync() {
		syncLoopId++;
		if (syncAbort) {
			syncAbort.abort();
			syncAbort = null;
		}
		syncStatus = 'idle';
		syncError = '';
	}

	function toggleLiveSync() {
		liveEnabled = !liveEnabled;
		try {
			localStorage.setItem('knotia-matrix-live', liveEnabled ? '1' : '0');
		} catch {
			// ignore storage errors
		}
		if (liveEnabled) void startLiveSync();
		else stopLiveSync();
	}

	async function startLiveSync() {
		stopLiveSync();
		const c = client;
		if (!c || !liveEnabled) {
			syncStatus = 'idle';
			return;
		}
		const loopId = syncLoopId;
		syncAbort = new AbortController();
		const signal = syncAbort.signal;
		let since: string | null = null;
		let failures = 0;
		syncStatus = 'connecting';
		syncError = '';
		while (loopId === syncLoopId && !signal.aborted) {
			try {
				const result = await c.sync(since, 25000, signal);
				if (loopId !== syncLoopId || signal.aborted) break;
				since = result.next_batch ?? since;
				failures = 0;
				syncStatus = 'live';
				syncError = '';
				lastSyncAt = Date.now();
				await applySync(result);
			} catch (e) {
				if (loopId !== syncLoopId || signal.aborted) break;
				failures++;
				syncStatus = 'error';
				syncError = matrixErrorText(e);
				const delay = Math.min(30000, 1500 * Math.pow(2, Math.min(failures - 1, 4)));
				await new Promise((resolve) => setTimeout(resolve, delay));
			}
		}
		if (loopId === syncLoopId && signal.aborted) {
			syncStatus = 'idle';
		}
	}

	async function applySync(result: MatrixSyncResult) {
		const c = client;
		if (!c) return;
		const join = result.rooms?.join ?? {};
		const knownIds = new Set(joinedRooms.map((room) => room.room_id));
		const newRoomIds = Object.keys(join).filter((id) => !knownIds.has(id));
		let nextUnread = { ...roomUnread };
		for (const [roomId, data] of Object.entries(join)) {
			const count = data.unread_notifications?.notification_count ?? data.unread_notifications?.highlight_count ?? 0;
			if (selected?.room_id === roomId) {
				nextUnread[roomId] = 0;
				const events = (data.timeline?.events ?? []).filter(
					(ev) => ev.type === 'm.room.message' || ev.type === 'm.room.encrypted'
				);
				if (events.length > 0) {
					const senders = Array.from(new Set(events.filter((ev) => ev.type === 'm.room.message').map((ev) => ev.sender)));
					const profiles = new Map<string, MatrixProfile>();
					await Promise.all(
						senders.map(async (sender) => {
							try {
								profiles.set(sender, await c.profile(sender));
							} catch {
								// best effort
							}
						})
					);
					const additions = events
						.map((ev) => eventToDisplay(ev, profiles))
						.filter((message): message is DisplayMessage => message !== null);
					if (additions.length > 0) {
						const existing = new Map(messages.map((message) => [message.id, message]));
						for (const message of additions) existing.set(message.id, message);
						messages = Array.from(existing.values()).sort((a, b) => a.ts - b.ts);
						if (selectedJoined) void markSelectedRead();
					}
				}
			} else if (count !== (nextUnread[roomId] ?? 0)) {
				nextUnread[roomId] = count;
			}
		}
		if (Object.keys(nextUnread).some((key) => (nextUnread[key] ?? 0) !== (roomUnread[key] ?? 0))) {
			roomUnread = nextUnread;
		}
		if (newRoomIds.length > 0) {
			const placeholders = newRoomIds
				.filter((id) => !joinedRooms.some((room) => room.room_id === id))
				.map((id) => ({ room_id: id, server: c.session.homeserver, name: id }));
			if (placeholders.length > 0) {
				joinedRooms = [...joinedRooms, ...placeholders].sort((a, b) => (a.name ?? a.room_id).localeCompare(b.name ?? b.room_id));
				await loadJoined();
			}
		}
	}

	async function markSelectedRead() {
		const c = client;
		const room = selected;
		if (!c || !room || !selectedJoined) return;
		const last = [...messages].reverse().find((message) => !message.encrypted);
		if (!last) return;
		await c.markRead(room.room_id, last.id);
	}

	const joinedIds = $derived(new Set(joinedRooms.map((r) => r.room_id)));
	const selectedJoined = $derived(selected ? joinedIds.has(selected.room_id) : false);

	const filteredJoined = $derived.by(() => {
		const q = roomQuery.trim().toLowerCase();
		return joinedRooms.filter((room) => roomMatches(room, q));
	});
	const filteredPublic = $derived.by(() => {
		const q = roomQuery.trim().toLowerCase();
		return publicRooms.filter((room) => room.room_type !== 'm.space' && roomMatches(room, q)).slice(0, 80);
	});

	function roomMatches(room: MatrixRoom, query: string): boolean {
		if (!query) return true;
		return [room.name, room.topic, room.canonical_alias, room.room_id]
			.filter((value): value is string => typeof value === 'string')
			.some((value) => value.toLowerCase().includes(query));
	}

	function roomName(room: MatrixRoom | SelectedRoom): string {
		return room.name || room.canonical_alias || room.room_id;
	}

	function matrixLocalpart(userId: string): string {
		const raw = userId.startsWith('@') ? userId.slice(1) : userId;
		const idx = raw.indexOf(':');
		return idx > 0 ? raw.slice(0, idx) : raw;
	}

	function formatTime(ts: number): string {
		if (!ts) return '';
		const d = new Date(ts);
		if (Number.isNaN(d.getTime())) return '';
		return d.toLocaleString('ja-JP', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
	}

	function formatBytes(size?: number): string {
		if (!size || size <= 0) return '';
		if (size < 1024) return `${size} B`;
		if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KiB`;
		return `${(size / (1024 * 1024)).toFixed(1)} MiB`;
	}

	async function verifySession() {
		if (!client) return;
		actionNotice = '';
		messagesError = '';
		try {
			const userId = await client.whoami();
			actionNotice = `接続OK: ${userId} @ ${client.session.homeserver}`;
		} catch (e) {
			messagesError = matrixErrorText(e);
		}
	}

	function disconnect() {
		clearMatrixSession();
		onSessionChange?.(null);
		onTargetChange?.(null);
	}

	function setHomeTarget() {
		if (!selected || !client) return;
		const target: MatrixTargetRoom = {
			room_id: selected.room_id,
			name: roomName(selected),
			homeserver: client.session.homeserver
		};
		saveMatrixTargetRoom(target);
		onTargetChange?.(target);
		actionNotice = `「${target.name || target.room_id}」をホーム投稿の Matrix 投稿先に設定しました。`;
	}

	function clearHomeTarget() {
		clearMatrixTargetRoom();
		onTargetChange?.(null);
		actionNotice = 'Matrix のホーム投稿先を解除しました。';
	}

	async function loadJoined() {
		const c = client;
		if (!c) return;
		joinedLoading = true;
		joinedError = '';
		try {
			joinedRooms = await c.joinedRooms();
		} catch (e) {
			joinedError = matrixErrorText(e);
		} finally {
			joinedLoading = false;
		}
	}

	async function loadPublicRooms(serverOverride?: string) {
		publicLoading = true;
		publicError = '';
		const requested = serverOverride || publicServer || undefined;
		try {
			const res = await api.matrixRooms(requested);
			publicServers = res.servers ?? [];
			publicRooms = (res.rooms ?? []).filter((room) => room.room_type !== 'm.space');
			if (publicServers.length > 0 && !publicServers.includes(publicServer)) {
				publicServer = publicServers[0];
			}
		} catch (e) {
			if (client) {
				try {
					publicRooms = (await client.publicRooms()).filter((room) => room.room_type !== 'm.space');
					publicServers = [client.session.homeserver];
					publicServer = client.session.homeserver;
					publicError = '';
				} catch (fallbackError) {
					publicError = matrixErrorText(fallbackError);
				}
			} else {
				publicError = e instanceof Error ? e.message : '公開ルームを取得できませんでした。';
			}
		} finally {
			publicLoading = false;
		}
	}

	function selectPublicServer(event: Event) {
		const value = (event.currentTarget as HTMLSelectElement).value;
		publicServer = value;
		void loadPublicRooms(value);
	}

	function eventToDisplay(ev: MatrixEvent, profiles: Map<string, MatrixProfile>): DisplayMessage | null {
		const senderName = client?.displayName(ev.sender, profiles.get(ev.sender)) || matrixLocalpart(ev.sender);
		const ts = typeof ev.origin_server_ts === 'number' ? ev.origin_server_ts : Date.now();
		if (ev.type === 'm.room.encrypted') {
			return {
				id: ev.event_id,
				sender: ev.sender,
				senderName,
				ts,
				msgtype: 'm.room.encrypted',
				body: '暗号化されたメッセージ（E2EE 復号は未対応です）',
				encrypted: true,
				replyTo: matrixReplyTarget(ev) || undefined
			};
		}
		const content = ev.content ?? {};
		const msgtype = typeof content.msgtype === 'string' ? content.msgtype : 'm.text';
		if (!allowedMsgTypes.includes(msgtype)) return null;
		let body = typeof content.body === 'string' ? content.body : '';
		if (msgtype === 'm.emote' && body) body = `* ${senderName} ${body}`;
		const media = matrixEventMedia(ev);
		const replyTo = matrixReplyTarget(ev);
		return {
			id: ev.event_id,
			sender: ev.sender,
			senderName,
			ts,
			msgtype,
			body,
			replyTo: replyTo || undefined,
			media: media ?? undefined
		};
	}

	function postToDisplay(post: PostView): DisplayMessage {
		const ts = Date.parse(post.source?.original_timestamp || post.created_at || '') || Date.now();
		const attachment0 = post.attachments?.[0];
		const media: DisplayMedia | undefined = attachment0
			? {
					url: attachment0.url,
					mimetype: attachment0.media_type,
					filename: attachment0.description || 'attachment'
				}
			: undefined;
		return {
			id: post.id,
			sender: post.author.handle || post.author.id,
			senderName: post.author.display_name || post.author.handle || post.author.id,
			ts,
			msgtype: media ? 'm.file' : 'm.text',
			body: post.content,
			media
		};
	}

	async function loadMessages() {
		const room = selected;
		if (!room) return;
		messagesLoading = true;
		messagesError = '';
		sendError = '';
		try {
			if (client) {
				const events = await client.messages(room.room_id, 50);
				const senders = Array.from(
					new Set(events.filter((ev) => ev.type === 'm.room.message').map((ev) => ev.sender))
				).slice(0, 40);
				const profiles = new Map<string, MatrixProfile>();
				await Promise.all(
					senders.map(async (sender) => {
						try {
							profiles.set(sender, await client.profile(sender));
						} catch {
							// profile lookup is best effort
						}
					})
				);
				messages = events
					.map((ev) => eventToDisplay(ev, profiles))
					.filter((message): message is DisplayMessage => message !== null);
			} else if (room.server) {
				const res = await api.matrixRoomMessages(room.room_id, room.server, 40);
				messages = (res.posts ?? []).map(postToDisplay);
			} else {
				messagesError = 'Matrix に接続するには設定からトークンを設定してください。';
			}
		} catch (e) {
			messagesError = matrixErrorText(e);
		} finally {
			messagesLoading = false;
		}
		if (selected?.room_id === room.room_id) void markSelectedRead();
	}

	async function openRoom(room: MatrixRoom) {
		if ((roomUnread[room.room_id] ?? 0) > 0) {
			roomUnread = { ...roomUnread, [room.room_id]: 0 };
		}
		selected = {
			room_id: room.room_id,
			name: room.name || room.canonical_alias || room.room_id,
			topic: room.topic,
			canonical_alias: room.canonical_alias,
			server: room.server || session?.homeserver,
			num_joined_members: room.num_joined_members
		};
		messages = [];
		replyTarget = null;
		composerText = '';
		attachment = null;
		if (fileInputEl) fileInputEl.value = '';
		sendError = '';
		actionNotice = '';
		await loadMessages();
	}

	function closeRoom() {
		selected = null;
		messages = [];
		messagesError = '';
		replyTarget = null;
		actionNotice = '';
	}

	async function joinSelected() {
		const room = selected;
		const c = client;
		if (!room || !c) return;
		joinBusy = true;
		messagesError = '';
		actionNotice = '';
		try {
			const joinedId = await c.joinRoom(room.canonical_alias || room.room_id);
			const fallbackInfo: MatrixRoom = {
				room_id: joinedId,
				server: c.session.homeserver,
				name: room.name,
				topic: room.topic,
				canonical_alias: room.canonical_alias
			};
			const info: MatrixRoom = await c.roomInfo(joinedId).catch(() => fallbackInfo);
			await loadJoined();
			selected = {
				room_id: joinedId,
				name: info.name || room.name || joinedId,
				topic: info.topic || room.topic,
				canonical_alias: info.canonical_alias || room.canonical_alias,
				server: c.session.homeserver,
				num_joined_members: room.num_joined_members
			};
			actionNotice = 'ルームに参加しました。';
			await loadMessages();
		} catch (e) {
			messagesError = matrixErrorText(e);
		} finally {
			joinBusy = false;
		}
	}

	async function leaveSelected() {
		const room = selected;
		const c = client;
		if (!room || !c) return;
		joinBusy = true;
		messagesError = '';
		actionNotice = '';
		try {
			await c.leaveRoom(room.room_id);
			await loadJoined();
			actionNotice = 'ルームから退出しました。';
		} catch (e) {
			messagesError = matrixErrorText(e);
		} finally {
			joinBusy = false;
		}
	}

	function setAttachment(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		attachment = input.files?.[0] ?? null;
	}

	function clearAttachment() {
		attachment = null;
		if (fileInputEl) fileInputEl.value = '';
	}

	async function sendMessage() {
		const room = selected;
		const c = client;
		if (!room || !c) return;
		const text = composerText.trim();
		if (!text && !attachment) return;
		sendBusy = true;
		sendError = '';
		actionNotice = '';
		try {
			if (attachment) {
				await c.sendMedia(room.room_id, attachment, replyTarget?.id, text || undefined);
			} else {
				await c.sendText(room.room_id, text, replyTarget?.id);
			}
			composerText = '';
			replyTarget = null;
			clearAttachment();
			await loadMessages();
		} catch (e) {
			sendError = matrixErrorText(e);
		} finally {
			sendBusy = false;
		}
	}

	function startReply(message: DisplayMessage) {
		replyTarget = message;
		sendError = '';
	}

	function replySnippet(eventId?: string): string {
		if (!eventId) return '';
		const target = messages.find((m) => m.id === eventId);
		if (!target) return eventId;
		const text = target.body || target.media?.filename || '(メディア)';
		return `${target.senderName}: ${text.length > 60 ? `${text.slice(0, 60)}…` : text}`;
	}

	function avatarInitial(name: string): string {
		const trimmed = name.trim();
		return trimmed ? trimmed.slice(0, 1).toUpperCase() : '?';
	}
</script>

<section class="list-page matrix-page">
	<div class="settings-card">
		<h2><Icon name="grid" size={16} /> Matrix</h2>
		<p class="muted small">
			Matrix の公開ルーム閲覧と、ブラウザー保持のアクセストークンによる参加・投稿・返信・メディア送信に対応しています。
			Matrix のアクセストークンはこのブラウザーの localStorage にのみ保存され、KNOTIA サーバーには送信されません。
			ブラウザーから /sync によるライブ同期（新着メッセージ・未読バッジ・自動再接続・既読レシート）を利用できます。
			E2EE（暗号化ルーム）の復号は未対応です。
		</p>
		{#if session && client}
			<div class="matrix-session-row">
				<div>
					<strong>{session.userId || '(ユーザーID未取得)'}</strong>
					<div class="muted small">{session.homeserver}</div>
				</div>
				<span class="matrix-live-badge {syncStatus}">
					{#if syncStatus === 'live'}
						● ライブ同期中
					{:else if syncStatus === 'connecting'}
						… 接続中
					{:else if syncStatus === 'error'}
						⚠ 再接続待ち
					{:else}
						○ 停止中
					{/if}
				</span>
				{#if lastSyncAt}
					<span class="muted tiny">{new Date(lastSyncAt).toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit', second: '2-digit' })}</span>
				{/if}
				<span class="spacer"></span>
				<button class="ghost sm" onclick={toggleLiveSync}>{liveEnabled ? 'ライブ同期を停止' : 'ライブ同期を開始'}</button>
				<button class="ghost sm" onclick={() => void verifySession()}>接続確認</button>
				<button class="ghost sm" onclick={onOpenSettings}>設定を変更</button>
				<button class="ghost sm" onclick={disconnect}>切断</button>
			</div>
			{#if syncError}<div class="muted small" style="margin-top: 4px">↳ {syncError}</div>{/if}
		{:else}
			<div class="composer-row" style="flex-wrap: wrap">
				<span class="muted small">
					未接続でも公開ルームの一覧と、サーバー側で読み取れるルームのプレビューを閲覧できます。
					参加・投稿するには Matrix のアクセストークンを設定してください。
				</span>
				<span class="spacer"></span>
				<button class="primary sm" onclick={onOpenSettings}>設定で Matrix に接続</button>
			</div>
		{/if}
		{#if actionNotice}<div class="banner info" style="margin-top: 10px">{actionNotice}</div>{/if}
		{#if messagesError && !selected}<div class="banner error" style="margin-top: 10px">{messagesError}</div>{/if}
	</div>

	{#if !selected}
		<div class="settings-card">
			<div class="composer-row" style="flex-wrap: wrap; margin-bottom: 10px">
				<button class={tab === 'joined' ? 'primary sm' : 'ghost sm'} onclick={() => (tab = 'joined')}>
					参加済みルーム
				</button>
				<button class={tab === 'public' ? 'primary sm' : 'ghost sm'} onclick={() => (tab = 'public')}>
					公開ルーム
				</button>
				<span class="spacer"></span>
				{#if tab === 'public'}
					<select
						value={publicServer}
						onchange={selectPublicServer}
						disabled={publicLoading || publicServers.length === 0}
						aria-label="Matrix ホームサーバー">
						{#each publicServers as server (server)}
							<option value={server}>{server}</option>
						{/each}
					</select>
				{/if}
				<button
					class="ghost sm"
					onclick={() => (tab === 'joined' ? void loadJoined() : void loadPublicRooms())}
					disabled={tab === 'joined' ? joinedLoading : publicLoading}>
					{tab === 'joined' ? (joinedLoading ? '読み込み中…' : '更新') : publicLoading ? '読み込み中…' : '更新'}
				</button>
			</div>
			<input
				bind:value={roomQuery}
				placeholder={tab === 'joined' ? '参加済みルームを検索' : '公開ルームを検索（名前・トピック・エイリアス）'}
				autocomplete="off" />

			{#if tab === 'joined'}
				{#if !session}
					<p class="muted small" style="margin-top: 10px">
						設定の「連携・Identity」で Matrix のホームサーバーとアクセストークンを設定すると、参加済みルームが表示されます。
					</p>
				{:else if joinedError}
					<div class="banner error" style="margin-top: 10px">{joinedError}</div>
				{:else if joinedLoading && joinedRooms.length === 0}
					<p class="muted small" style="margin-top: 10px">参加済みルームを取得中…</p>
				{:else if filteredJoined.length === 0}
					<p class="muted small" style="margin-top: 10px">
						{roomQuery.trim() ? '該当する参加済みルームはありません。' : '参加済みのルームはありません。公開ルームから参加できます。'}
					</p>
				{:else}
					<div class="matrix-room-grid">
						{#each filteredJoined as room (room.room_id)}
							<button class="matrix-room-card { (roomUnread[room.room_id] ?? 0) > 0 ? 'has-unread' : '' }" onclick={() => void openRoom(room)}>
								<div class="matrix-room-head">
									<strong>{roomName(room)}</strong>
									{#if (roomUnread[room.room_id] ?? 0) > 0}
										<span class="nav-badge matrix-unread">{roomUnread[room.room_id]}</span>
									{/if}
								</div>
								{#if room.canonical_alias}<span class="muted small">{room.canonical_alias}</span>{/if}
								{#if room.topic}<span class="muted small matrix-topic">{room.topic}</span>{/if}
								<span class="muted small matrix-room-id">{room.room_id}</span>
							</button>
						{/each}
					</div>
				{/if}
			{:else}
				{#if publicError}
					<div class="banner error" style="margin-top: 10px">{publicError}</div>
				{:else if publicLoading && publicRooms.length === 0}
					<p class="muted small" style="margin-top: 10px">公開ルームを取得中…</p>
				{:else if filteredPublic.length === 0}
					<p class="muted small" style="margin-top: 10px">公開ルームが見つかりません。</p>
				{:else}
					<div class="matrix-room-grid">
						{#each filteredPublic as room (room.room_id)}
							<button class="matrix-room-card" onclick={() => void openRoom(room)}>
								<div class="matrix-room-head">
									<strong>{roomName(room)}</strong>
									{#if joinedIds.has(room.room_id)}<span class="vis-tag">参加済み</span>{/if}
								</div>
								{#if room.canonical_alias}<span class="muted small">{room.canonical_alias}</span>{/if}
								{#if room.topic}<span class="muted small matrix-topic">{room.topic}</span>{/if}
								<span class="muted small matrix-room-id">
									{room.room_id}
									{#if room.num_joined_members} · {room.num_joined_members}人{/if}
								</span>
							</button>
						{/each}
					</div>
				{/if}
			{/if}
		</div>
	{:else}
		<div class="settings-card">
			<div class="composer-row" style="flex-wrap: wrap">
				<button class="ghost sm" onclick={closeRoom}>← ルーム一覧</button>
				<span class="spacer"></span>
				<button class="ghost sm" onclick={() => void loadMessages()} disabled={messagesLoading}>
					{messagesLoading ? '読み込み中…' : '更新'}
				</button>
				{#if client && selectedJoined}
					{#if targetRoom?.room_id === selected.room_id}
						<span class="vis-tag">ホーム投稿先</span>
						<button class="ghost sm" onclick={clearHomeTarget}>投稿先を解除</button>
					{:else}
						<button class="ghost sm" onclick={setHomeTarget}>ホームの投稿先にする</button>
					{/if}
					<button class="ghost sm" onclick={() => void leaveSelected()} disabled={joinBusy}>退出</button>
				{:else if client}
					<button class="primary sm" onclick={() => void joinSelected()} disabled={joinBusy}>
						{joinBusy ? '参加中…' : 'このルームに参加'}
					</button>
				{/if}
			</div>
			<h3 style="margin-top: 12px">{roomName(selected)}</h3>
			<p class="muted small">
				{#if selected.canonical_alias}{selected.canonical_alias} · {/if}
				{selected.server || ''} · {selected.room_id}
				{#if selected.num_joined_members} · {selected.num_joined_members}人{/if}
				{#if selectedJoined}<span class="vis-tag">参加済み</span>{/if}
			</p>
			{#if selected.topic}<p>{selected.topic}</p>{/if}
			{#if actionNotice}<div class="banner info" style="margin-top: 8px">{actionNotice}</div>{/if}
			{#if !session}
				<div class="banner info" style="margin-top: 8px">
					読み取り専用プレビューです。参加・送信するには
					<button class="link-btn" onclick={onOpenSettings}>設定の「連携・Identity」</button>
					で Matrix アクセストークンを設定してください。
				</div>
			{:else if !selectedJoined}
				<p class="muted small" style="margin-top: 8px">
					このルームにはまだ参加していません。参加するとメッセージの読み取り・投稿ができます。
				</p>
			{/if}
			{#if messagesError}
				<div class="banner error" style="margin-top: 8px">{messagesError}</div>
			{/if}
		</div>

		<div class="settings-card">
			<h2>タイムライン</h2>
			{#if messagesLoading && messages.length === 0}
				<p class="empty">メッセージを読み込み中…</p>
			{:else if messages.length === 0}
				<p class="empty">表示できるメッセージはありません。</p>
			{:else}
				<div class="matrix-messages">
					{#each messages as message (message.id)}
						<article class="matrix-message {message.encrypted ? 'encrypted' : ''}">
							<div class="matrix-message-head">
								<span class="matrix-avatar">{avatarInitial(message.senderName)}</span>
								<div class="matrix-message-meta">
									<strong>{message.senderName}</strong>
									<span class="muted small">{message.sender}</span>
								</div>
								<span class="spacer"></span>
								<span class="muted small">{formatTime(message.ts)}</span>
								{#if client && selectedJoined && !message.encrypted}
									<button class="link-btn" onclick={() => startReply(message)}>返信</button>
								{/if}
							</div>
							{#if message.replyTo}
								<div class="matrix-reply-preview">↩ {replySnippet(message.replyTo)}</div>
							{/if}
							{#if message.encrypted}
								<div class="matrix-encrypted">🔒 {message.body}</div>
							{:else if message.body}
								<div class="matrix-body">{message.body}</div>
							{/if}
							{#if message.media}
								{#if message.media.mxc && client}
									<MatrixMedia
										{client}
										mxc={message.media.mxc}
										mimetype={message.media.mimetype}
										filename={message.media.filename}
										width={message.media.width}
										height={message.media.height} />
								{:else if message.media.url}
									{#if (message.media.mimetype ?? '').startsWith('image/')}
										<img
											class="matrix-image"
											src={message.media.url}
											alt={message.media.filename ?? 'Matrix image'}
											loading="lazy" />
									{:else}
										<a href={message.media.url} target="_blank" rel="noopener noreferrer">
											{message.media.filename || '添付ファイルを開く'}
										</a>
									{/if}
								{/if}
								{#if message.media.size}
									<div class="muted small">{formatBytes(message.media.size)}</div>
								{/if}
							{/if}
						</article>
					{/each}
				</div>
			{/if}
		</div>

		{#if client && selectedJoined}
			<div class="settings-card">
				<h2>Matrix に投稿</h2>
				{#if replyTarget}
					<div class="matrix-reply-target">
						<span class="small">返信先: {replySnippet(replyTarget.id)}</span>
						<button class="link-btn" onclick={() => (replyTarget = null)}>取消</button>
					</div>
				{/if}
				<textarea
					bind:value={composerText}
					rows="3"
					placeholder="メッセージを入力…"
					disabled={sendBusy}></textarea>
				{#if attachment}
					<div class="matrix-attachment">
						<span class="small">添付: {attachment.name} ({formatBytes(attachment.size)})</span>
						<button class="link-btn" onclick={clearAttachment} disabled={sendBusy}>削除</button>
					</div>
				{/if}
				{#if sendError}<div class="banner error" style="margin-top: 8px">{sendError}</div>{/if}
				<div class="composer-row" style="margin-top: 8px; flex-wrap: wrap">
					<label class="ghost sm media-add">
						<input bind:this={fileInputEl} type="file" onchange={setAttachment} disabled={sendBusy} />
						画像・ファイルを添付
					</label>
					<span class="muted small">テキストのみ／添付ファイル付きで送信できます（最大 25 MiB 推奨）</span>
					<span class="spacer"></span>
					<button
						class="primary sm"
						onclick={() => void sendMessage()}
						disabled={sendBusy || (!composerText.trim() && !attachment)}>
						{sendBusy ? '送信中…' : replyTarget ? '返信' : '送信'}
					</button>
				</div>
				<p class="muted small" style="margin-top: 8px">
					送信はこのブラウザーから Matrix ホームサーバーへ直接行われます。暗号化ルームへの送信はサポートしていません。
				</p>
			</div>
		{/if}
	{/if}
</section>

<style>
	.matrix-session-row {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
		margin-top: 10px;
	}
	.matrix-room-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
		gap: 10px;
		margin-top: 12px;
	}
	.matrix-room-card {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 4px;
		text-align: left;
		padding: 12px;
		border: 1px solid var(--border);
		border-radius: 12px;
		background: var(--surface);
		color: inherit;
		cursor: pointer;
		min-width: 0;
	}
	.matrix-room-card:hover {
		border-color: var(--accent, #4f8cff);
	}
	.matrix-room-head {
		display: flex;
		align-items: center;
		gap: 8px;
		width: 100%;
		flex-wrap: wrap;
	}
	.matrix-topic {
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}
	.matrix-room-id {
		word-break: break-all;
		font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
		font-size: 11px;
	}
	.matrix-messages {
		display: flex;
		flex-direction: column;
		gap: 10px;
		margin-top: 10px;
	}
	.matrix-message {
		padding: 10px 12px;
		border: 1px solid var(--border);
		border-radius: 12px;
		background: var(--surface);
		min-width: 0;
	}
	.matrix-message.encrypted {
		opacity: 0.82;
	}
	.matrix-message-head {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
	}
	.matrix-avatar {
		width: 28px;
		height: 28px;
		border-radius: 50%;
		background: var(--surface-2, #2a2f3a);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		font-weight: 700;
		font-size: 12px;
		flex: 0 0 auto;
	}
	.matrix-message-meta {
		display: flex;
		flex-direction: column;
		min-width: 0;
		line-height: 1.25;
	}
	.matrix-message-meta .small {
		word-break: break-all;
		font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
		font-size: 11px;
	}
	.matrix-body {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		margin-top: 6px;
	}
	.matrix-encrypted {
		margin-top: 6px;
		color: var(--muted);
		font-style: italic;
	}
	.matrix-reply-preview,
	.matrix-reply-target,
	.matrix-attachment {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
		flex-wrap: wrap;
		margin-top: 6px;
		padding: 6px 8px;
		border-left: 3px solid var(--accent, #4f8cff);
		background: var(--surface-2, rgba(255, 255, 255, 0.04));
		border-radius: 6px;
		font-size: 12px;
		color: var(--muted);
		overflow-wrap: anywhere;
	}
	.matrix-image {
		display: block;
		max-width: 100%;
		max-height: 380px;
		border-radius: 10px;
		margin-top: 6px;
	}
	.matrix-live-badge {
		font-size: 11px;
		font-weight: 700;
		padding: 2px 8px;
		border-radius: 999px;
		border: 1px solid var(--border);
		color: var(--muted);
	}
	.matrix-live-badge.live {
		color: var(--ok);
		border-color: var(--ok);
	}
	.matrix-live-badge.connecting {
		color: var(--warn);
		border-color: var(--warn);
	}
	.matrix-live-badge.error {
		color: var(--err);
		border-color: var(--err);
	}
	.matrix-room-card.has-unread {
		border-color: var(--accent);
	}
	.matrix-unread {
		font-size: 10.5px;
	}
</style>
