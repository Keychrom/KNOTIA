<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import Icon from '$lib/Icon.svelte';
	import {
		api,
		ApiError,
		API_BASE,
		apiBaseLabel,
		type Account,
		type APITokenInfo,
		type CapabilitySet,
		type Delivery,
		type NotificationItem,
		type PostView,
		type TrendTag
	} from '$lib/api';

	const PROTOCOL_LABELS: Record<string, string> = {
		knotia: 'KNOTIA',
		activitypub: 'ActivityPub',
		nostr: 'Nostr',
		atproto: 'AT Protocol',
		matrix: 'Matrix',
		rss: 'RSS',
		atom: 'Atom'
	};
	const SCOPES: { value: 'home' | 'local' | 'global'; label: string }[] = [
		{ value: 'home', label: 'ホーム' },
		{ value: 'local', label: 'ローカル' },
		{ value: 'global', label: '連合' }
	];
	const FILTERS: { value: string; label: string }[] = [
		{ value: '', label: 'すべて' },
		{ value: 'knotia', label: 'KNOTIA' },
		{ value: 'activitypub', label: 'ActivityPub' },
		{ value: 'nostr', label: 'Nostr' },
		{ value: 'atproto', label: 'AT Protocol' }
	];
	const VISIBILITIES = ['public', 'unlisted', 'followers', 'mentioned', 'private'];
	const EMOJIS = ['👏', '🔥', '🎉', '❤️', '👍', '😊'];
	const CAP_ROWS: { key: string; label: string }[] = [
		{ key: 'publish', label: '投稿' },
		{ key: 'reply', label: '返信' },
		{ key: 'follow', label: 'フォロー' },
		{ key: 'like', label: 'いいね' },
		{ key: 'emoji_reaction', label: '絵文字' },
		{ key: 'repost', label: 'リポスト' },
		{ key: 'delete', label: '削除' }
	];

	let me = $state<Account | null>(null);
	let checkingSession = $state(true);
	let loading = $state(false);
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');
	let theme = $state<'dark' | 'light'>('dark');

	let authMode = $state<'login' | 'register'>('login');
	let authUsername = $state('');
	let authPassword = $state('');
	let authDisplayName = $state('');
	let authBusy = $state(false);

	let view = $state<'home' | 'notifications' | 'search' | 'profile' | 'settings'>('home');
	let scope = $state<'home' | 'local' | 'global'>('home');
	let filterProtocol = $state('');
	let timeline = $state<PostView[]>([]);
	let notifications = $state<NotificationItem[]>([]);
	let trends = $state<TrendTag[]>([]);
	let capabilities = $state<CapabilitySet[]>([]);
	let searchQuery = $state('');
	let searchResults = $state<PostView[] | null>(null);
	let profilePosts = $state<PostView[]>([]);
	let tokens = $state<APITokenInfo[]>([]);
	let tokenName = $state('');
	let newToken = $state('');

	let composerText = $state('');
	let composerVisibility = $state('public');
	let composerDeliveries = $state<Delivery[]>([]);
	let composerEl: HTMLTextAreaElement | undefined = $state();

	let replyingTo = $state<string | null>(null);
	let replyText = $state('');
	let replyVisibility = $state('public');
	let emojiPickerFor = $state<string | null>(null);
	let lastDeliveries = $state<Delivery[]>([]);

	let clockText = $state('');
	let dateText = $state('');
	let clockTimer: ReturnType<typeof setInterval> | undefined;
	let stream: EventSource | null = null;
	let refreshTimer: ReturnType<typeof setTimeout> | undefined;

	let unreadCount = $derived(notifications.filter((n) => !n.read).length);
	let headerTitle = $derived(
		view === 'home'
			? 'ホーム'
			: view === 'notifications'
				? '通知'
				: view === 'search'
					? '検索'
					: view === 'profile'
						? 'プロフィール'
						: '設定'
	);
	let displayedNotifications = $derived(notifications.slice(0, 4));

	onMount(() => {
		const saved = localStorage.getItem('knotia-theme');
		if (saved === 'light' || saved === 'dark') theme = saved;
		applyTheme(theme);
		updateClock();
		clockTimer = setInterval(updateClock, 20000);
		void init();
	});

	onDestroy(() => {
		closeStream();
		if (clockTimer) clearInterval(clockTimer);
	});

	function applyTheme(t: 'dark' | 'light') {
		document.documentElement.dataset.theme = t;
		localStorage.setItem('knotia-theme', t);
	}

	function toggleTheme() {
		theme = theme === 'dark' ? 'light' : 'dark';
		applyTheme(theme);
	}

	function updateClock() {
		const now = new Date();
		clockText = now.toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit' });
		dateText = now.toLocaleDateString('ja-JP', { month: 'long', day: 'numeric', weekday: 'long' });
	}

	async function init() {
		error = '';
		try {
			const capRes = await api.capabilities();
			capabilities = capRes.capabilities;
			try {
				me = await api.me();
			} catch (e) {
				if (e instanceof ApiError && e.status === 401) {
					me = null;
				} else {
					throw e;
				}
			}
			if (me) await afterLogin();
		} catch (e) {
			error = describeError(e);
		} finally {
			checkingSession = false;
		}
	}

	async function afterLogin() {
		loading = true;
		try {
			await Promise.all([loadTimeline(), loadNotifications(), loadTrends()]);
			connectStream();
		} finally {
			loading = false;
		}
	}

	async function submitAuth() {
		if (authBusy) return;
		error = '';
		notice = '';
		const username = authUsername.trim();
		if (!username || !authPassword) {
			error = 'ユーザー名とパスワードを入力してください。';
			return;
		}
		if (authMode === 'register' && authPassword.length < 8) {
			error = 'パスワードは8文字以上にしてください。';
			return;
		}
		authBusy = true;
		try {
			const res =
				authMode === 'login'
					? await api.login(username, authPassword)
					: await api.register({
							username,
							password: authPassword,
							display_name: authDisplayName.trim() || undefined
						});
			me = res.account;
			authPassword = '';
			authUsername = '';
			authDisplayName = '';
			view = 'home';
			await afterLogin();
		} catch (e) {
			error = describeError(e);
		} finally {
			authBusy = false;
		}
	}

	async function logout() {
		try {
			await api.logout();
		} catch {
			// ignore logout failures
		}
		closeStream();
		me = null;
		timeline = [];
		notifications = [];
		trends = [];
		profilePosts = [];
		searchResults = null;
		composerDeliveries = [];
		lastDeliveries = [];
		replyingTo = null;
		searchQuery = '';
		filterProtocol = '';
		view = 'home';
		scope = 'home';
		error = '';
		notice = '';
	}

	function connectStream() {
		closeStream();
		if (!me) return;
		stream = new EventSource(`${API_BASE}/api/v1/stream`, { withCredentials: true });
		stream.addEventListener('refresh', () => {
			if (refreshTimer) clearTimeout(refreshTimer);
			refreshTimer = setTimeout(() => {
				void refreshData();
			}, 250);
		});
	}

	function closeStream() {
		if (refreshTimer) {
			clearTimeout(refreshTimer);
			refreshTimer = undefined;
		}
		if (stream) {
			stream.close();
			stream = null;
		}
	}

	async function refreshData() {
		if (!me) return;
		try {
			await loadNotifications();
			await loadTrends();
			if (view === 'home') await loadTimeline();
			if (view === 'profile') await loadProfilePosts();
			if (view === 'notifications') await loadNotifications();
			if (view === 'settings') await loadTokens();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function loadTimeline() {
		const res = await api.timeline(scope, filterProtocol || undefined);
		timeline = res.posts ?? [];
	}

	async function loadNotifications() {
		const res = await api.notifications();
		notifications = res.notifications ?? [];
	}

	async function loadTrends() {
		try {
			const res = await api.trends(10);
			trends = res.tags ?? [];
		} catch {
			trends = [];
		}
	}

	async function loadProfilePosts() {
		if (!me) return;
		const res = await api.accountPosts(me.id, 50);
		profilePosts = res.posts ?? [];
	}

	async function loadTokens() {
		try {
			const res = await api.listTokens();
			tokens = res.tokens ?? [];
		} catch {
			tokens = [];
		}
	}

	async function switchView(target: 'home' | 'notifications' | 'search' | 'profile' | 'settings') {
		view = target;
		error = '';
		notice = '';
		try {
			if (target === 'home') {
				await loadTimeline();
			} else if (target === 'notifications') {
				await loadNotifications();
			} else if (target === 'profile') {
				await loadProfilePosts();
				me = await api.me();
			} else if (target === 'settings') {
				await loadTokens();
				me = await api.me();
			}
		} catch (e) {
			error = describeError(e);
		}
	}

	async function setScope(next: 'home' | 'local' | 'global') {
		scope = next;
		view = 'home';
		searchResults = null;
		error = '';
		try {
			await loadTimeline();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function setFilter(value: string) {
		filterProtocol = value;
		error = '';
		try {
			await loadTimeline();
		} catch (e) {
			error = describeError(e);
		}
	}

	function focusComposer() {
		if (view !== 'home') {
			void switchView('home').then(() => composerEl?.focus());
		} else {
			composerEl?.focus();
		}
	}

	function describeError(e: unknown): string {
		if (e instanceof ApiError) return `${e.code}: ${e.message}`;
		if (e instanceof Error) return `${e.message}（API: ${apiBaseLabel()} に接続できますか？）`;
		return String(e);
	}

	async function refreshMe() {
		try {
			me = await api.me();
		} catch {
			// keep the current account snapshot
		}
	}

	async function createPost() {
		if (!me || !composerText.trim() || busy) return;
		busy = true;
		error = '';
		notice = '';
		composerDeliveries = [];
		try {
			const res = await api.createPost({
				content: composerText.trim(),
				visibility: composerVisibility
			});
			composerText = '';
			composerDeliveries = res.deliveries ?? [];
			lastDeliveries = composerDeliveries;
			await loadTimeline();
			await loadTrends();
			await refreshMe();
			if (view === 'profile') await loadProfilePosts();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function toggleReply(post: PostView) {
		if (replyingTo === post.id) {
			replyingTo = null;
			return;
		}
		replyingTo = post.id;
		emojiPickerFor = null;
		replyText = '';
		replyVisibility = post.visibility;
	}

	async function submitReply(postId: string) {
		if (!me || !replyText.trim() || busy) return;
		busy = true;
		error = '';
		notice = '';
		try {
			const res = await api.reply(postId, {
				content: replyText.trim(),
				visibility: replyVisibility
			});
			lastDeliveries = res.deliveries ?? [];
			replyingTo = null;
			replyText = '';
			await loadTimeline();
			if (view === 'profile') await loadProfilePosts();
			await refreshMe();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function removePost(postId: string) {
		if (!me || busy) return;
		busy = true;
		error = '';
		try {
			await api.deletePost(postId);
			await loadTimeline();
			if (view === 'profile') await loadProfilePosts();
			await refreshMe();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function toggleEmoji(postId: string) {
		emojiPickerFor = emojiPickerFor === postId ? null : postId;
	}

	function applyReactionUpdate(postId: string, updated: PostView) {
		timeline = timeline.map((p) => (p.id === postId ? updated : p));
		profilePosts = profilePosts.map((p) => (p.id === postId ? updated : p));
		if (searchResults !== null) {
			searchResults = searchResults.map((p) => (p.id === postId ? updated : p));
		}
	}

	async function interact(kind: 'like' | 'react' | 'repost', post: PostView, emoji = '') {
		if (!me || busy) return;
		busy = true;
		error = '';
		notice = '';
		emojiPickerFor = null;
		try {
			let res;
			if (kind === 'like') {
				res = await api.like(post.id);
			} else if (kind === 'react') {
				res = await api.react(post.id, emoji);
			} else {
				res = await api.repost(post.id);
			}
			if (res.delivery) {
				lastDeliveries = [res.delivery];
				if (res.delivery.lossy) {
					notice = '変換先プロトコルが絵文字リアクションに未対応のため、Like として送信しました（lossy）。';
				}
			}
			applyReactionUpdate(post.id, { ...post, reactions: res.summary });
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function follow(post: PostView) {
		if (!me || busy) return;
		busy = true;
		error = '';
		notice = '';
		const rawTarget = post.author.handle || post.author.id;
		const target =
			post.author.protocol === 'knotia' && !post.author.local_account_id && !rawTarget.startsWith('knotia:')
				? 'knotia:' + rawTarget
				: rawTarget;
		try {
			const res = await api.follow(target);
			if (res.delivery) lastDeliveries = [res.delivery];
			notice = `フォローしました: ${rawTarget}`;
			await refreshMe();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function doSearch() {
		error = '';
		const q = searchQuery.trim();
		if (!q) {
			searchResults = null;
			return;
		}
		view = 'search';
		try {
			const res = await api.search(q);
			searchResults = res.posts ?? [];
		} catch (e) {
			error = describeError(e);
		}
	}

	async function searchTag(tag: string) {
		searchQuery = tag;
		await doSearch();
	}

	function clearSearch() {
		searchQuery = '';
		searchResults = null;
	}

	async function markAllRead() {
		if (busy) return;
		busy = true;
		try {
			await api.notificationsRead();
			await loadNotifications();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function createToken() {
		if (!me || busy) return;
		busy = true;
		error = '';
		newToken = '';
		try {
			const res = await api.createToken(tokenName.trim() || 'API token');
			newToken = res.token;
			tokenName = '';
			await loadTokens();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function revokeToken(id: string) {
		if (!me || busy) return;
		busy = true;
		error = '';
		try {
			await api.revokeToken(id);
			await loadTokens();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function protocolLabel(p: string): string {
		return PROTOCOL_LABELS[p] ?? p;
	}

	function initial(name?: string): string {
		const trimmed = (name ?? '').trim();
		return trimmed ? trimmed[0].toUpperCase() : '?';
	}

	function timeAgo(iso: string): string {
		const diff = Date.now() - new Date(iso).getTime();
		const mins = Math.floor(diff / 60000);
		if (mins < 1) return 'たった今';
		if (mins < 60) return `${mins}分前`;
		const hours = Math.floor(mins / 60);
		if (hours < 24) return `${hours}時間前`;
		return `${Math.floor(hours / 24)}日前`;
	}

	function statusLabel(status: string): string {
		const labels: Record<string, string> = {
			delivered: '配信済み',
			partial: '一部配信',
			failed: '失敗',
			refused: '拒否'
		};
		return labels[status] ?? status;
	}

	function capabilitySymbol(level: string): string {
		if (level === 'full') return '○';
		if (level === 'partial') return '△';
		return '—';
	}

	function capabilityClass(level: string): string {
		if (level === 'full') return 'cap-full';
		if (level === 'partial') return 'cap-partial';
		return 'cap-unsupported';
	}

	function displayHandle(handle?: string, identifier?: string): string {
		return handle || identifier || '';
	}
</script>

<svelte:head>
	<title>KNOTIA — One Platform. Every Protocol.</title>
</svelte:head>

{#snippet postCard(post: PostView)}
	<article class="post">
		<div class="avatar proto-{post.source.protocol}">{initial(post.author.display_name)}</div>
		<div class="post-main">
			<div class="post-head">
				<div class="post-ident">
					<strong>{post.author.display_name || post.author.handle || post.author.id}</strong>
					<span class="post-handle">{post.author.handle || ''}</span>
					{#if post.source.protocol !== 'knotia'}
						<span class="proto-pill proto-{post.source.protocol}">{protocolLabel(post.source.protocol)}</span>
					{:else if !post.author.local_account_id}
						<span class="proto-pill proto-knotia">KNOTIA</span>
					{/if}
				</div>
				<span class="post-time">{timeAgo(post.created_at)}</span>
			</div>
			{#if post.in_reply_to}
				<div class="reply-hint">返信</div>
			{/if}
			{#if post.content_warning}
				<div class="cw">CW: {post.content_warning}</div>
			{/if}
			<p class="post-content">{post.content}</p>
			{#if post.attachments && post.attachments.length > 0}
				<div class="media-grid">
					{#each post.attachments as att (att.url)}
						<a href={att.url} target="_blank" rel="noreferrer" class="media-item">
							<img src={att.url} alt={att.description ?? ''} loading="lazy" />
						</a>
					{/each}
				</div>
			{/if}
			{#if post.tags && post.tags.length > 0}
				<div class="tags">
					{#each post.tags as tag}
						<button class="tag" onclick={() => searchTag(tag.name)}>{tag.name}</button>
					{/each}
				</div>
			{/if}
			<div class="post-meta">
				<span class="vis-badge">{post.visibility}</span>
				{#if post.source.source_instance}
					<span>via {post.source.source_instance}</span>
				{/if}
			</div>
			<div class="post-actions">
				<button class="icon-btn" onclick={() => toggleReply(post)} title="返信" aria-label="返信">
					<Icon name="reply" size={18} />
				</button>
				<button class="icon-btn" onclick={() => interact('repost', post)} title="リポスト" aria-label="リポスト">
					<Icon name="repost" size={18} />
					{#if post.reactions.reposts > 0}<span>{post.reactions.reposts}</span>{/if}
				</button>
				<button class="icon-btn" onclick={() => interact('like', post)} title="いいね" aria-label="いいね">
					<Icon name="star" size={18} />
					{#if post.reactions.likes > 0}<span>{post.reactions.likes}</span>{/if}
				</button>
				<button class="icon-btn" onclick={() => toggleEmoji(post.id)} title="リアクション" aria-label="リアクション">
					<Icon name="smile" size={18} />
				</button>
				{#if !post.author.local_account_id}
					<button class="icon-btn" onclick={() => follow(post)} title="フォロー" aria-label="フォロー">
						<Icon name="plus" size={18} />
					</button>
				{/if}
				<span class="spacer"></span>
				{#if post.author.local_account_id === me?.id}
					<button class="icon-btn danger" onclick={() => removePost(post.id)} title="削除" aria-label="削除">
						<Icon name="trash" size={17} />
					</button>
				{/if}
			</div>
			{#if emojiPickerFor === post.id}
				<div class="emoji-row">
					{#each EMOJIS as emoji}
						<button class="emoji-choice" onclick={() => interact('react', post, emoji)}>{emoji}</button>
					{/each}
				</div>
			{/if}
			{#if post.reactions.emojis}
				<div class="reactions-row">
					{#each Object.entries(post.reactions.emojis) as [emoji, count]}
						<span class="reaction-pill">{emoji} {count}</span>
					{/each}
				</div>
			{/if}
			{#if replyingTo === post.id}
				<div class="reply-box">
					<textarea
						bind:value={replyText}
						rows="2"
						placeholder="{post.author.display_name || post.author.handle || '投稿者'} への返信…">
					</textarea>
					<div class="composer-row">
						<label class="vis">
							公開範囲
							<select bind:value={replyVisibility}>
								{#each VISIBILITIES as v}
									<option value={v}>{v}</option>
								{/each}
							</select>
						</label>
						<div class="spacer"></div>
						<button class="ghost sm" onclick={() => (replyingTo = null)}>キャンセル</button>
						<button class="primary sm" onclick={() => submitReply(post.id)} disabled={busy || !replyText.trim()}>
							返信
						</button>
					</div>
				</div>
			{/if}
		</div>
	</article>
{/snippet}

{#if checkingSession}
	<div class="boot">読み込み中…</div>
{:else if !me}
	<div class="auth-screen">
		<div class="auth-brand">
			<div class="logo big">K</div>
			<h1>KNOTIA</h1>
			<p>Beyond Protocol Boundaries. · One Platform. Every Protocol.</p>
		</div>
		<section class="auth-card">
			<div class="auth-tabs">
				<button
					class="tab {authMode === 'login' ? 'active' : ''}"
					onclick={() => { authMode = 'login'; error = ''; }}>
					ログイン
				</button>
				<button
					class="tab {authMode === 'register' ? 'active' : ''}"
					onclick={() => { authMode = 'register'; error = ''; }}>
					新規登録
				</button>
			</div>
			{#if error}<div class="banner error" role="alert">{error}</div>{/if}
			<form
				onsubmit={(e) => {
					e.preventDefault();
					void submitAuth();
				}}>
				<label class="field">
					ユーザー名
					<input bind:value={authUsername} autocomplete="username" placeholder="suiren" />
				</label>
				{#if authMode === 'register'}
					<label class="field">
						表示名（任意）
						<input bind:value={authDisplayName} placeholder="Suiren" />
					</label>
				{/if}
				<label class="field">
					パスワード
					<input
						type="password"
						bind:value={authPassword}
						autocomplete={authMode === 'login' ? 'current-password' : 'new-password'}
						placeholder="8文字以上" />
				</label>
				<button class="primary auth-submit" type="submit" disabled={authBusy}>
					{authBusy ? '処理中…' : authMode === 'login' ? 'ログイン' : 'アカウント作成'}
				</button>
			</form>
			{#if authMode === 'register'}
				<p class="muted small">最初に登録したアカウントがインスタンスの管理者になります。</p>
			{/if}
			<p class="muted small">
				デモモード（<code>-demo</code>）では <code>suiren</code> / <code>knotia-demo</code> でログインできます。
			</p>
		</section>
		<button class="ghost sm theme-floating" onclick={toggleTheme}>
			<Icon name={theme === 'dark' ? 'sun' : 'moon'} size={15} />
			{theme === 'dark' ? 'ライトテーマ' : 'ダークテーマ'}
		</button>
	</div>
{:else}
	<div class="shell">
		<aside class="nav">
			<div class="nav-brand">
				<div class="logo">K</div>
				<span>KNOTIA</span>
			</div>
			<nav class="nav-list">
				<button class="nav-item {view === 'home' ? 'active' : ''}" onclick={() => switchView('home')}>
					<Icon name="home" /><span>ホーム</span>
				</button>
				<button
					class="nav-item {view === 'notifications' ? 'active' : ''}"
					onclick={() => switchView('notifications')}>
					<Icon name="bell" /><span>通知</span>
					{#if unreadCount > 0}<span class="nav-badge">{unreadCount}</span>{/if}
				</button>
				<button class="nav-item {view === 'search' ? 'active' : ''}" onclick={() => switchView('search')}>
					<Icon name="search" /><span>検索</span>
				</button>
				<button class="nav-item {view === 'profile' ? 'active' : ''}" onclick={() => switchView('profile')}>
					<Icon name="user" /><span>プロフィール</span>
				</button>
				<button class="nav-item {view === 'settings' ? 'active' : ''}" onclick={() => switchView('settings')}>
					<Icon name="settings" /><span>設定</span>
				</button>
			</nav>
			<div class="nav-spacer"></div>
			<button class="compose-btn" onclick={focusComposer}>
				<Icon name="pen" size={18} /><span>投稿</span>
			</button>
			<button class="nav-item theme-toggle" onclick={toggleTheme}>
				<Icon name={theme === 'dark' ? 'sun' : 'moon'} size={18} />
				<span>{theme === 'dark' ? 'ライトテーマ' : 'ダークテーマ'}</span>
			</button>
			<div class="nav-account">
				<div class="avatar sm">{initial(me.display_name)}</div>
				<div class="nav-account-text">
					<strong>{me.display_name}</strong>
					<span>{me.handle}</span>
				</div>
				<button class="icon-btn" onclick={logout} title="ログアウト" aria-label="ログアウト">
					<Icon name="logout" size={18} />
				</button>
			</div>
		</aside>

		<main class="center">
			<header class="center-header">
				<div class="center-title-row">
					<h1>{headerTitle}</h1>
					{#if view === 'home'}
						<button class="icon-btn" onclick={() => refreshData()} title="更新" aria-label="更新">
							<Icon name="refresh" size={18} />
						</button>
					{/if}
				</div>
				{#if view === 'home'}
					<div class="scope-tabs">
						{#each SCOPES as s}
							<button
								class="scope-tab {scope === s.value ? 'active' : ''}"
								onclick={() => setScope(s.value)}>
								{s.label}
							</button>
						{/each}
					</div>
				{/if}
			</header>

			{#if error}<div class="banner error" role="alert">{error}</div>{/if}
			{#if notice}<div class="banner info">{notice}</div>{/if}

			{#if view === 'home'}
				<section class="composer-card">
					<div class="composer-top">
						<div class="avatar sm">{initial(me.display_name)}</div>
						<textarea
							bind:this={composerEl}
							bind:value={composerText}
							rows="2"
							placeholder="いまどうしてる？">
						</textarea>
					</div>
					<div class="composer-actions">
						<div class="chips">
							{#each FILTERS as f}
								<button
									class="chip mini {filterProtocol === f.value ? 'active' : ''}"
									onclick={() => setFilter(f.value)}>
									{f.label}
								</button>
							{/each}
						</div>
						<div class="spacer"></div>
						<label class="vis">
							公開範囲
							<select bind:value={composerVisibility}>
								{#each VISIBILITIES as v}
									<option value={v}>{v}</option>
								{/each}
							</select>
						</label>
						<button class="primary sm" onclick={createPost} disabled={busy || !composerText.trim()}>投稿</button>
					</div>
					{#if composerDeliveries.length > 0}
						<div class="deliveries">
							{#each composerDeliveries as d (d.id)}
								<span class="delivery {d.status}">
									{protocolLabel(d.protocol)}: {statusLabel(d.status)}{d.lossy ? ' · lossy' : ''}
								</span>
							{/each}
						</div>
						{#each composerDeliveries.filter((d) => d.status === 'refused' || d.status === 'failed') as d (d.id)}
							<div class="delivery-reason">↳ {protocolLabel(d.protocol)}: {d.reason}</div>
						{/each}
					{/if}
				</section>
				<section class="timeline">
					{#if loading}<p class="empty">読み込み中…</p>{/if}
					{#each timeline as post (post.id)}
						{@render postCard(post)}
					{/each}
					{#if !loading && timeline.length === 0}
						<p class="empty">まだ投稿がありません。</p>
					{/if}
				</section>
			{:else if view === 'notifications'}
				<section class="list-page">
					<div class="section-bar">
						<span>{notifications.length} 件</span>
						<button class="ghost sm" onclick={markAllRead} disabled={busy || notifications.length === 0}>
							すべて既読
						</button>
					</div>
					{#each notifications as n (n.id)}
						<div class="notif-row {n.read ? '' : 'unread'}">
							<div class="avatar sm proto-{n.actor.protocol}">{initial(n.actor.display_name)}</div>
							<div class="notif-body">
								<div>
									<strong>{n.actor.display_name || n.actor.handle || n.actor.id}</strong>
									<span class="muted"> {n.summary || n.type}</span>
								</div>
								<div class="muted small">{timeAgo(n.created_at)} · {n.type}</div>
							</div>
						</div>
					{/each}
					{#if notifications.length === 0}
						<p class="empty">通知はまだありません。</p>
					{/if}
				</section>
			{:else if view === 'search'}
				<section class="list-page">
					<form
						class="search-box"
						onsubmit={(e) => {
							e.preventDefault();
							void doSearch();
						}}>
						<Icon name="search" size={18} />
						<input bind:value={searchQuery} placeholder="投稿・ユーザー・タグを検索" aria-label="検索" />
						<button class="primary sm" type="submit">検索</button>
					</form>
					{#if searchResults !== null}
						<div class="section-bar">
							<span>「{searchQuery}」の検索結果 — {searchResults.length} 件</span>
							<button class="ghost sm" onclick={clearSearch}>クリア</button>
						</div>
						{#each searchResults as post (post.id)}
							{@render postCard(post)}
						{/each}
						{#if searchResults.length === 0}
							<p class="empty">該当する投稿はありません。</p>
						{/if}
					{:else}
						<p class="empty">キーワードを入力して検索してください。</p>
					{/if}
				</section>
			{:else if view === 'profile'}
				<section class="profile-hero">
					<div class="profile-cover"></div>
					<div class="profile-hero-body">
						<div class="avatar xl">{initial(me.display_name)}</div>
						<div class="profile-hero-name">
							<h2>{me.display_name}</h2>
							<span>{me.handle}</span>
						</div>
						{#if me.bio}<p class="bio">{me.bio}</p>{/if}
						<div class="profile-stats">
							<div><strong>{me.stats?.posts ?? 0}</strong><span>投稿</span></div>
							<div><strong>{me.stats?.following ?? 0}</strong><span>フォロー中</span></div>
							<div><strong>{me.stats?.followers ?? 0}</strong><span>フォロワー</span></div>
						</div>
						<div class="profile-badges">
							<span class="badge proto-knotia">KNOTIA</span>
							<span class="vis-tag">{me.role === 'admin' ? 'Admin' : 'Native'}</span>
						</div>
					</div>
				</section>
				<section class="timeline">
					{#each profilePosts as post (post.id)}
						{@render postCard(post)}
					{/each}
					{#if profilePosts.length === 0}
						<p class="empty">まだ投稿がありません。</p>
					{/if}
				</section>
			{:else if view === 'settings'}
				<section class="list-page settings-page">
					<div class="settings-card">
						<h2>アカウント</h2>
						<dl class="kv">
							<dt>表示名</dt>
							<dd>{me.display_name}</dd>
							<dt>ハンドル</dt>
							<dd>{me.handle}</dd>
							<dt>ロール</dt>
							<dd>{me.role === 'admin' ? '管理者（admin）' : 'ユーザー'}</dd>
							<dt>プロフィール</dt>
							<dd>{me.bio || '—'}</dd>
						</dl>
					</div>

					<div class="settings-card">
						<h2>リンク済み Identity</h2>
						{#each me.linked_identities as li (li.id)}
							<div class="identity-row">
								<span class="proto">{protocolLabel(li.protocol)}</span>
								<span class="ident" title={displayHandle(li.display_handle, li.identifier)}>
									{displayHandle(li.display_handle, li.identifier)}
								</span>
							</div>
						{/each}
						{#if me.linked_identities.length === 0}
							<p class="muted small">連携済みの外部アイデンティティはありません。</p>
						{/if}
					</div>

					<div class="settings-card">
						<h2><Icon name="key" size={16} /> API トークン</h2>
						<div class="token-form">
							<input bind:value={tokenName} placeholder="トークン名（例: cli）" />
							<button class="primary sm" onclick={createToken} disabled={busy}>作成</button>
						</div>
						{#if newToken}
							<div class="token-reveal">
								<p>このトークンは一度だけ表示されます。安全な場所に保管してください。</p>
								<code>{newToken}</code>
							</div>
						{/if}
						{#each tokens as t (t.id)}
							<div class="identity-row">
								<span>{t.name} <span class="muted small">{t.prefix}…</span></span>
								<button class="ghost sm" onclick={() => revokeToken(t.id)} disabled={busy}>失効</button>
							</div>
						{/each}
						{#if tokens.length === 0}
							<p class="muted small">API トークンはありません。</p>
						{/if}
					</div>

					<div class="settings-card">
						<h2><Icon name="globe" size={16} /> 対応プロトコル</h2>
						<table class="cap-table">
							<thead>
								<tr>
									<th>機能</th>
									{#each capabilities as cap (cap.protocol)}
										<th>{cap.display_name}</th>
									{/each}
								</tr>
							</thead>
							<tbody>
								{#each CAP_ROWS as row (row.key)}
									<tr>
										<td>{row.label}</td>
										{#each capabilities as cap (cap.protocol)}
											<td
												class={capabilityClass(cap.supports[row.key] ?? 'unsupported')}
												title={cap.notes?.[row.key] ?? ''}>
												{capabilitySymbol(cap.supports[row.key] ?? 'unsupported')}
											</td>
										{/each}
									</tr>
								{/each}
							</tbody>
						</table>
						<div class="visibilities">
							{#each capabilities as cap (cap.protocol)}
								<div>
									<span class="muted small">{cap.display_name}:</span>
									<span class="vis-row">
										{#each cap.visibilities as v}
											<span class="vis-tag">{v}</span>
										{/each}
									</span>
								</div>
							{/each}
						</div>
					</div>

					{#if lastDeliveries.length > 0}
						<div class="settings-card">
							<h2>最近の配信</h2>
							<div class="delivery-log">
								{#each lastDeliveries as d (d.id)}
									<div class="log-item {d.status}">
										<div>
											<strong>{protocolLabel(d.protocol)}</strong>
											<span class="muted"> · {d.capability} · {statusLabel(d.status)}</span>
											{#if d.lossy}<span class="muted"> · lossy</span>{/if}
										</div>
										{#if d.reason}<div class="muted small">{d.reason}</div>{/if}
									</div>
								{/each}
							</div>
						</div>
					{/if}
				</section>
			{/if}
		</main>

		<aside class="rightbar">
			<section class="card profile-mini">
				<div class="profile-cover small"></div>
				<div class="profile-mini-body">
					<div class="avatar lg">{initial(me.display_name)}</div>
					<strong>{me.display_name}</strong>
					<span class="muted small">{me.handle}</span>
					<div class="profile-stats compact">
						<div><strong>{me.stats?.posts ?? 0}</strong><span>投稿</span></div>
						<div><strong>{me.stats?.following ?? 0}</strong><span>フォロー中</span></div>
						<div><strong>{me.stats?.followers ?? 0}</strong><span>フォロワー</span></div>
					</div>
					<button class="ghost sm full" onclick={() => switchView('profile')}>プロフィール</button>
				</div>
			</section>

			<section class="card clock-card">
				<div class="clock-time">{clockText || '--:--'}</div>
				<div class="muted small">{dateText}</div>
			</section>

			<section class="card notif-card">
				<div class="card-title">
					<span><Icon name="bell" size={15} /> 通知</span>
					{#if unreadCount > 0}<span class="dot"></span>{/if}
				</div>
				{#each displayedNotifications as n (n.id)}
					<div class="notif-mini {n.read ? '' : 'unread'}">
						<div class="avatar xs proto-{n.actor.protocol}">{initial(n.actor.display_name)}</div>
						<div class="notif-body">
							<div class="small">
								<strong>{n.actor.display_name || n.actor.handle || n.actor.id}</strong>
								<span class="muted">{n.summary || n.type}</span>
							</div>
							<div class="muted tiny">{timeAgo(n.created_at)}</div>
						</div>
					</div>
				{/each}
				{#if notifications.length === 0}
					<p class="muted small">通知はまだありません。</p>
				{/if}
				<button class="ghost sm full" onclick={() => switchView('notifications')}>通知をすべて見る</button>
			</section>

			<section class="card trends-card">
				<div class="card-title"><span><Icon name="hash" size={15} /> トレンド</span></div>
				{#each trends as t (t.name)}
					<button class="trend-row" onclick={() => searchTag(t.name)}>
						<span>{t.name}</span>
						<span class="muted small">{t.count}</span>
					</button>
				{/each}
				{#if trends.length === 0}
					<p class="muted small">現在トレンドはありません。</p>
				{/if}
			</section>

			<div class="right-footer">
				KNOTIA v0.3 · AGPL-3.0<br />
				<button class="link-btn" onclick={() => switchView('settings')}>設定</button> ·
				<span>{apiBaseLabel()}</span>
			</div>
		</aside>
	</div>
{/if}
