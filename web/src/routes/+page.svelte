<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import {
		api,
		ApiError,
		API_BASE,
		apiBaseLabel,
		type Account,
		type CapabilitySet,
		type Delivery,
		type NotificationItem,
		type PostView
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
	const FILTERS: { value: string; label: string }[] = [
		{ value: '', label: 'すべて' },
		{ value: 'knotia', label: 'KNOTIA' },
		{ value: 'activitypub', label: 'ActivityPub' },
		{ value: 'nostr', label: 'Nostr' },
		{ value: 'atproto', label: 'AT Protocol' }
	];
	const VISIBILITIES = ['public', 'unlisted', 'followers', 'mentioned', 'private'];
	const EMOJIS = ['👏', '🔥', '🎉', '❤️'];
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

	let authMode = $state<'login' | 'register'>('login');
	let authUsername = $state('');
	let authPassword = $state('');
	let authDisplayName = $state('');
	let authBusy = $state(false);

	let activeTab = $state<'timeline' | 'notifications'>('timeline');
	let timeline = $state<PostView[]>([]);
	let notifications = $state<NotificationItem[]>([]);
	let searchResults = $state<PostView[] | null>(null);
	let capabilities = $state<CapabilitySet[]>([]);

	let filterProtocol = $state('');
	let composerText = $state('');
	let composerVisibility = $state('public');
	let composerDeliveries = $state<Delivery[]>([]);

	let replyingTo = $state<string | null>(null);
	let replyText = $state('');
	let replyVisibility = $state('public');

	let lastDeliveries = $state<Delivery[]>([]);
	let searchQuery = $state('');

	let displayPosts = $derived(searchResults !== null ? searchResults : timeline);
	let unreadCount = $derived(notifications.filter((n) => !n.read).length);

	let stream: EventSource | null = null;
	let refreshTimer: ReturnType<typeof setTimeout> | undefined;

	onMount(() => {
		void init();
	});
	onDestroy(() => {
		closeStream();
	});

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
			if (me) {
				await afterLogin();
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			checkingSession = false;
		}
	}

	async function afterLogin() {
		loading = true;
		try {
			await loadTimeline();
			await loadNotifications();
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
		searchResults = null;
		composerDeliveries = [];
		lastDeliveries = [];
		replyingTo = null;
		searchQuery = '';
		filterProtocol = '';
		activeTab = 'timeline';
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
		try {
			await loadTimeline();
			await loadNotifications();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function loadTimeline() {
		const res = await api.timeline(filterProtocol || undefined);
		timeline = res.posts ?? [];
	}

	async function loadNotifications() {
		const res = await api.notifications();
		notifications = res.notifications ?? [];
	}

	async function switchTab(tab: 'timeline' | 'notifications') {
		activeTab = tab;
		error = '';
		try {
			if (tab === 'notifications') {
				await loadNotifications();
			} else {
				await loadTimeline();
			}
		} catch (e) {
			error = describeError(e);
		}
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

	async function setFilter(value: string) {
		filterProtocol = value;
		searchResults = null;
		activeTab = 'timeline';
		error = '';
		try {
			await loadTimeline();
		} catch (e) {
			error = describeError(e);
		}
	}

	function describeError(e: unknown): string {
		if (e instanceof ApiError) {
			return `${e.code}: ${e.message}`;
		}
		if (e instanceof Error) {
			return `${e.message}（API: ${apiBaseLabel()} に接続できますか？）`;
		}
		return String(e);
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
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function interact(kind: 'like' | 'react' | 'repost', post: PostView, emoji = '') {
		if (!me || busy) return;
		busy = true;
		error = '';
		notice = '';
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
			const updated = { ...post, reactions: res.summary };
			timeline = timeline.map((p) => (p.id === post.id ? updated : p));
			if (searchResults !== null) {
				searchResults = searchResults.map((p) => (p.id === post.id ? updated : p));
			}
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
			if (res.delivery) {
				lastDeliveries = [res.delivery];
			}
			notice = `フォローしました: ${rawTarget}`;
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
		activeTab = 'timeline';
		try {
			const res = await api.search(q);
			searchResults = res.posts ?? [];
		} catch (e) {
			error = describeError(e);
		}
	}

	function clearSearch() {
		searchQuery = '';
		searchResults = null;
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

<div class="app">
	<header class="topbar">
		<div class="brand">
			<div class="logo">K</div>
			<div>
				<div class="brand-name">KNOTIA</div>
				<div class="brand-tag">Beyond Protocol Boundaries. · One Platform. Every Protocol.</div>
			</div>
		</div>
		<div class="header-right">
			{#if me}
				<span class="handle-pill">{me.handle}</span>
				<button class="ghost" onclick={refreshData} disabled={loading}>更新</button>
				<button class="ghost" onclick={logout}>ログアウト</button>
			{/if}
		</div>
	</header>

	{#if error}
		<div class="banner error" role="alert">{error}</div>
	{/if}
	{#if notice}
		<div class="banner info">{notice}</div>
	{/if}

	{#if checkingSession}
		<p class="muted pad">読み込み中…</p>
	{:else if !me}
		<div class="auth-wrap">
			<section class="card auth-card">
				<div class="auth-tabs">
					<button class="tab {authMode === 'login' ? 'active' : ''}" onclick={() => { authMode = 'login'; error = ''; }}>
						ログイン
					</button>
					<button class="tab {authMode === 'register' ? 'active' : ''}" onclick={() => { authMode = 'register'; error = ''; }}>
						新規登録
					</button>
				</div>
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
		</div>
	{:else}
		<div class="layout">
			<main class="main-col">
				<div class="tabs">
					<button class="tab {activeTab === 'timeline' ? 'active' : ''}" onclick={() => switchTab('timeline')}>
						タイムライン
					</button>
					<button
						class="tab {activeTab === 'notifications' ? 'active' : ''}"
						onclick={() => switchTab('notifications')}>
						通知{unreadCount > 0 ? ` (${unreadCount})` : ''}
					</button>
				</div>

				{#if activeTab === 'timeline'}
					<section class="card composer">
						<div class="composer-head">
							<strong>投稿する</strong>
							<span class="muted small">{me.handle}</span>
						</div>
						<textarea
							bind:value={composerText}
							rows="3"
							placeholder="いまどうしてる？ — 連携済みの各プロトコルへ配信されます">
						</textarea>
						<div class="composer-row">
							<label class="vis">
								公開範囲
								<select bind:value={composerVisibility}>
									{#each VISIBILITIES as v}
										<option value={v}>{v}</option>
									{/each}
								</select>
							</label>
							<button class="primary" onclick={createPost} disabled={busy || !composerText.trim()}>投稿</button>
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

					<section class="toolbar">
						<div class="chips">
							{#each FILTERS as f}
								<button
									class="chip {filterProtocol === f.value ? 'active' : ''}"
									onclick={() => setFilter(f.value)}>
									{f.label}
								</button>
							{/each}
						</div>
						<div class="search">
							<input
								bind:value={searchQuery}
								placeholder="検索（ローカル）"
								aria-label="検索"
								onkeydown={(e) => {
									if (e.key === 'Enter') doSearch();
								}}
							/>
							<button class="ghost" type="button" onclick={doSearch}>検索</button>
						</div>
					</section>

					{#if searchResults !== null}
						<div class="banner info">
							検索結果: 「{searchQuery}」— {searchResults.length} 件
							<button class="ghost sm" style="margin-left: 8px" onclick={clearSearch}>クリア</button>
						</div>
					{/if}

					<section class="timeline">
						{#if loading}
							<p class="muted pad">読み込み中…</p>
						{/if}
						{#each displayPosts as post (post.id)}
							<article class="card post">
								<div class="post-head">
									<div class="avatar proto-{post.author.protocol}">{initial(post.author.display_name)}</div>
									<div class="post-author">
										<div><strong>{post.author.display_name || post.author.handle || post.author.id}</strong></div>
										<div class="muted small">{post.author.handle || post.author.id}</div>
									</div>
									<span class="badge proto-{post.source.protocol}">{protocolLabel(post.source.protocol)}</span>
								</div>

								{#if post.in_reply_to}
									<div class="reply-hint">↳ 返信</div>
								{/if}
								{#if post.content_warning}
									<div class="cw">CW: {post.content_warning}</div>
								{/if}
								<p class="content">{post.content}</p>

								{#if post.tags && post.tags.length > 0}
									<div class="tags">
										{#each post.tags as tag}
											<span class="tag">{tag.name}</span>
										{/each}
									</div>
								{/if}

								<div class="post-meta">
									<span class="muted small">{timeAgo(post.created_at)}</span>
									<span class="vis-badge">{post.visibility}</span>
									{#if post.source.source_instance}
										<span class="muted small">via {post.source.source_instance}</span>
									{/if}
								</div>

								<div class="post-actions">
									<button class="action" onclick={() => toggleReply(post)} aria-label="返信">💬 返信</button>
									<button class="action" onclick={() => interact('like', post)} aria-label="いいね">
										♥ {post.reactions.likes}
									</button>
									{#each EMOJIS as emoji}
										<button
											class="action emoji"
											onclick={() => interact('react', post, emoji)}
											aria-label="リアクション {emoji}">
											{emoji}
										</button>
									{/each}
									<button class="action" onclick={() => interact('repost', post)} aria-label="リポスト">
										🔁 {post.reactions.reposts}
									</button>
									{#if !post.author.local_account_id}
										<button class="action" onclick={() => follow(post)} aria-label="フォロー">＋ フォロー</button>
									{/if}
									{#if post.author.local_account_id === me.id}
										<button class="action" onclick={() => removePost(post.id)} aria-label="削除">🗑 削除</button>
									{/if}
								</div>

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
											<button class="primary" onclick={() => submitReply(post.id)} disabled={busy || !replyText.trim()}>
												返信
											</button>
											<button class="ghost" onclick={() => (replyingTo = null)}>キャンセル</button>
										</div>
										<p class="muted small">
											返信の公開範囲は元投稿より広くなりません（より狭い値に自動調整されます）。
										</p>
									</div>
								{/if}
							</article>
						{/each}
						{#if !loading && displayPosts.length === 0}
							<p class="muted pad">まだ投稿がありません。</p>
						{/if}
					</section>
				{:else}
					<section class="card">
						<div class="card-title">
							通知
							<button class="ghost sm" onclick={markAllRead} disabled={busy || notifications.length === 0}>すべて既読</button>
						</div>
						{#each notifications as n (n.id)}
							<div class="notif-row {n.read ? '' : 'unread'}">
								<div class="avatar proto-{n.actor.protocol}">{initial(n.actor.display_name)}</div>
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
							<p class="muted pad">通知はまだありません。</p>
						{/if}
					</section>
				{/if}
			</main>

			<aside class="sidebar">
				<section class="card">
					<div class="card-title">Identity</div>
					<div class="identity-head">
						<div class="avatar">{initial(me.display_name)}</div>
						<div>
							<div><strong>{me.display_name}</strong></div>
							<div class="identity-handle">{me.handle}</div>
						</div>
						<span class="native-pill">{me.role === 'admin' ? 'Admin' : 'Native'}</span>
					</div>

					<div class="card-title" style="margin-top: 8px">Linked identities</div>
					<div class="identity-list">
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
				</section>

				<section class="card">
					<div class="card-title">Capabilities</div>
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
					<div style="margin-top: 12px">
						{#each capabilities as cap (cap.protocol)}
							<div style="margin-bottom: 6px">
								<span class="muted small">{cap.display_name}:</span>
								<div class="vis-row">
									{#each cap.visibilities as v}
										<span class="vis-tag">{v}</span>
									{/each}
								</div>
							</div>
						{/each}
					</div>
				</section>

				{#if lastDeliveries.length > 0}
					<section class="card">
						<div class="card-title">Delivery log</div>
						<div class="delivery-log">
							{#each lastDeliveries as d (d.id)}
								<div class="log-item {d.status}">
									<div>
										<strong>{protocolLabel(d.protocol)}</strong>
										<span class="muted"> · {d.capability} · {statusLabel(d.status)}</span>
										{#if d.lossy}<span class="muted"> · lossy</span>{/if}
									</div>
									{#if d.reason}
										<div class="muted small">{d.reason}</div>
									{/if}
								</div>
							{/each}
						</div>
					</section>
				{/if}
			</aside>
		</div>
	{/if}

	<div class="footer-note">
		KNOTIA v0.2 · AGPL-3.0 · API: {apiBaseLabel()} · Protocol Agnostic / Identity Sovereignty / Federation First
	</div>
</div>
