<script lang="ts">
	interface BeforeInstallPromptEvent extends Event {
		prompt: () => Promise<void>;
		userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>;
	}
	interface LightboxItem {
		url: string;
		media_type?: string;
		description?: string;
	}
	interface NotificationGroup {
		key: string;
		items: NotificationItem[];
		primary: NotificationItem;
		read: boolean;
		count: number;
	}
	interface LinoaChatMessage {
		id: string;
		actor: string;
		content: string;
		createdAt: string;
		seq?: number;
		edited?: boolean;
		authorName?: string;
		topic?: string;
	}
	type ChatIntegrationId = 'linoa' | 'fluxer' | 'zulip';
	interface ChatTrackedChannel {
		provider: ChatIntegrationId;
		channelId: string;
		channelName: string;
		context: string;
		updatedAt: number;
	}
	interface ChatUnreadStore {
		read: Record<string, number>;
		unread: Record<string, number>;
		tracked: Partial<Record<ChatIntegrationId, ChatTrackedChannel[]>>;
		desktopNotify: boolean;
	}
	interface FailedChatSend {
		provider: ChatIntegrationId;
		channelId: string;
		content: string;
		topic?: string;
	}

	import { onDestroy, onMount, tick } from 'svelte';
	import { finalizeEvent, generateSecretKey, getPublicKey } from 'nostr-tools';
	import { nip19 } from 'nostr-tools';
	import { BunkerSigner, parseBunkerInput } from 'nostr-tools/nip46';
	import { SimplePool } from 'nostr-tools/pool';
	import QRCode from 'qrcode';
	import Icon from '$lib/Icon.svelte';
	import CaptchaWidget from '$lib/CaptchaWidget.svelte';
	import MatrixView from '$lib/MatrixView.svelte';
	import {
		MatrixClient,
		clearMatrixSession,
		clearMatrixTargetRoom,
		loadMatrixSession,
		loadMatrixTargetRoom,
		matrixErrorText,
		normalizeMatrixHomeserver,
		saveMatrixSession,
		type MatrixSession,
		type MatrixTargetRoom
	} from '$lib/matrix';
	import {
		isValidConcrntCredential,
		newConcrntCDID,
		parseConcrntCredential,
		recoverConcrntSigner,
		signConcrntDocument,
		type ConcrntCredential
	} from '$lib/concrnt';
	import {
		api,
		ApiError,
		API_BASE,
		apiBaseLabel,
		type Account,
		type AccountEmailStatus,
		type EmailQuietHours,
		type CaptchaConfig,
		type AdminUser,
		type AdminUserDetail,
		type AdminMediaStats,
		type AdminMediaItem,
		type AdminOverview,
		type AdminSystemStatus,
		type TwoFactorStatus,
		type SessionInfo,
		type AdminCustomEmoji,
		type CustomEmojiInfo,
		type AdminWebhook,
		type AdminWebhookDelivery,
		type AdminWebhookSummary,
		type CommunityInfo,
		type AdminSettingsResponse,
		type AdminSettingGroup,
		type AdminSettingItem,
		type AnnouncementInfo,
		type APITokenInfo,
		type Attachment,
		type AuditEntry,
		type Author,
		type ATProtoSessionStatus,
		type BlockInfo,
		type BridgeStatus,
		type CapabilitySet,
		type CrosspostInfo,
		type Delivery,
		type DeliverySummary,
		type DomainDeliveryStats,
		type FederationEntry,
		type FederationPolicy,
		type DirectMessage,
		type DMConversation,
		type DraftInfo,
		type FeedbackInfo,
		type FeedInfo,
		type FollowInfo,
		type ListMemberInfo,
		type LoginAttemptInfo,
		type LockedIPInfo,
		type MediaListItem,
		type MuteInfo,
		type ProfileLink,
		type SavedSearchInfo,
		type ThreadReply,
		type UserListInfo,
		type NotificationItem,
		type PushConfigInfo,
		type PushSubscriptionInfo,
		type PasskeyInfo,
		type InteractionResponse,
		type PostRevision,
		type PostView,
		type PluginConfigInfo,
		type PluginSandboxStatus,
		type PluginTestResponse,
		type PluginTestOutcome,
		type PluginHealthSummary,
		type RelayInfo,
		type ReportItem,
		type TimelineViewInfo,
		type TrendTag,
		type UpdateInfo,
		type RegistrationPolicyInfo,
		type AdminRegistrationResponse,
		type PendingRegistrationInfo,
		type InviteInfo,
		type IntegrationProviderInfo,
		type IntegrationConnectionInfo,
		type IntegrationsResponse,
		type LinoaUser,
		type LinoaChannel,
		type LinoaCommunity,
		type LinoaCommunityDetail,
		type LinoaInvite,
		type LinoaMember,
		type LinoaEvent
	} from '$lib/api';

	const PUSH_PREF_TYPES: { key: string; label: string; description: string }[] = [
		{ key: 'follow', label: 'フォロー', description: '新しいフォロワー' },
		{ key: 'reply', label: '返信', description: '投稿への返信' },
		{ key: 'mention', label: 'メンション', description: 'あなたへのメンション' },
		{ key: 'like', label: 'いいね', description: '投稿へのいいね' },
		{ key: 'reaction', label: '絵文字リアクション', description: '投稿への絵文字リアクション' },
		{ key: 'repost', label: 'リポスト', description: '投稿のリポスト' },
		{ key: 'direct_message', label: 'ダイレクトメッセージ', description: '新しい DM' },
		{ key: 'poll_vote', label: '投票', description: '投票への参加' },
		{ key: 'scheduled_post', label: '予約投稿の公開', description: '予約投稿が公開されたとき' },
		{ key: 'feedback_update', label: 'フィードバック返信', description: 'フィードバックへの返信' },
		{ key: 'login_alert', label: 'ログイン通知', description: '新しい端末・IP からログインしたとき' }
	];
	const PROTOCOL_LABELS: Record<string, string> = {
		knotia: 'KNOTIA',
		activitypub: 'ActivityPub',
		nostr: 'Nostr',
		atproto: 'AT Protocol',
		concrnt: 'Concrnt',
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
		{ value: 'atproto', label: 'AT Protocol' },
		{ value: 'concrnt', label: 'Concrnt' },
		{ value: 'matrix', label: 'Matrix' },
		{ value: 'rss', label: 'RSS' },
		{ value: 'atom', label: 'Atom' }
	];
	const VIEW_PROTOCOLS: { value: string; label: string }[] = [
		{ value: 'knotia', label: 'KNOTIA' },
		{ value: 'activitypub', label: 'ActivityPub' },
		{ value: 'nostr', label: 'Nostr' },
		{ value: 'atproto', label: 'AT Protocol' },
		{ value: 'concrnt', label: 'Concrnt' },
		{ value: 'matrix', label: 'Matrix' },
		{ value: 'rss', label: 'RSS' },
		{ value: 'atom', label: 'Atom' }
	];
	const DESTINATION_OPTIONS: { value: string; label: string }[] = [
		{ value: 'knotia', label: 'KNOTIA' },
		{ value: 'activitypub', label: 'ActivityPub' },
		{ value: 'nostr', label: 'Nostr' },
		{ value: 'atproto', label: 'AT Protocol' },
		{ value: 'concrnt', label: 'Concrnt' },
		{ value: 'matrix', label: 'Matrix' }
	];
	type SettingsSection = 'profile' | 'links' | 'appearance' | 'notifications' | 'security' | 'safety' | 'protocols' | 'media' | 'data' | 'feedback';
	const SETTINGS_SUBS: Record<string, { key: string; label: string }[]> = {
		appearance: [
			{ key: 'theme', label: 'テーマ・外観' },
			{ key: 'navigation', label: 'ナビゲーション' }
		],
		links: [
			{ key: 'identity', label: 'リンク済み Identity' },
			{ key: 'nostr', label: 'Nostr' },
			{ key: 'atproto', label: 'AT Protocol' },
			{ key: 'concrnt', label: 'Concrnt' },
			{ key: 'matrix', label: 'Matrix' },
			{ key: 'chats', label: 'チャット連携' }
		],
		security: [
			{ key: 'twofactor', label: '2段階認証（TOTP）' },
			{ key: 'sessions', label: 'セッション・端末' },
			{ key: 'passkeys', label: 'パスキー（WebAuthn）' },
			{ key: 'email', label: 'メールアドレス' },
			{ key: 'tokens', label: 'API トークン' }
		],
		safety: [
			{ key: 'mute-keywords', label: 'キーワードミュート' },
			{ key: 'mute-threads', label: '会話ミュート' },
			{ key: 'mute-accounts', label: 'アカウントミュート' },
			{ key: 'blocks', label: 'ブロック' }
		],
		protocols: [
			{ key: 'timeline', label: 'タイムライン表示' },
			{ key: 'capabilities', label: '対応プロトコル' },
			{ key: 'deliveries', label: '最近の配信' }
		],
		data: [
			{ key: 'move', label: 'アカウント移行' },
			{ key: 'handover', label: 'リモート引き継ぎ' },
			{ key: 'export', label: 'エクスポート' },
			{ key: 'import', label: 'インポート' }
		]
	};
	type NavItemId =
		| 'home'
		| 'notifications'
		| 'messages'
		| 'search'
		| 'bookmarks'
		| 'lists'
		| 'drafts'
		| 'crossposts'
		| 'connections'
		| 'feeds'
		| 'concrnt'
		| 'matrix'
		| 'updates'
		| 'profile';
	interface NavItemDef {
		id: NavItemId;
		label: string;
		icon: string;
	}
	type SidebarDisplayMode = 'both' | 'icon' | 'text';
	type ChatServiceId = 'local' | 'linoa' | 'fluxer' | 'zulip';
	interface ChatServiceDef {
		id: ChatServiceId;
		label: string;
		description: string;
	}
	interface NavConfig {
		sidebar: NavItemId[];
		mobile: NavItemId[];
		mobileHideDuplicates: boolean;
		sidebarDisplay: SidebarDisplayMode;
		chatServices: ChatServiceId[];
	}
	const NAV_ITEMS: NavItemDef[] = [
		{ id: 'home', label: 'ホーム', icon: 'home' },
		{ id: 'notifications', label: '通知', icon: 'bell' },
		{ id: 'messages', label: 'メッセージ', icon: 'mail' },
		{ id: 'bookmarks', label: 'ブックマーク', icon: 'bookmark' },
		{ id: 'lists', label: 'リスト', icon: 'list' },
		{ id: 'drafts', label: '下書き・予約', icon: 'clock' },
		{ id: 'crossposts', label: 'クロスポスト', icon: 'link' },
		{ id: 'connections', label: 'マイ連携', icon: 'key' },
		{ id: 'search', label: '検索', icon: 'search' },
		{ id: 'feeds', label: 'フィード', icon: 'globe' },
		{ id: 'concrnt', label: 'Concrnt', icon: 'hash' },
		{ id: 'matrix', label: 'Matrix', icon: 'grid' },
		{ id: 'updates', label: '更新履歴', icon: 'history' },
		{ id: 'profile', label: 'プロフィール', icon: 'user' }
	];
	const CHAT_SERVICES: ChatServiceDef[] = [
		{ id: 'local', label: 'KNOTIA DM', description: 'KNOTIA のダイレクトメッセージ' },
		{ id: 'linoa', label: 'Linoa', description: 'Linoa のコミュニティ・チャンネル' },
		{ id: 'fluxer', label: 'Fluxer', description: 'Fluxer のサーバー・チャンネル' },
		{ id: 'zulip', label: 'Zulip', description: 'Zulip のチャンネル・トピック' }
	];
	const DEFAULT_CHAT_SERVICES: ChatServiceId[] = ['local', 'linoa', 'fluxer', 'zulip'];
	const DEFAULT_NAV_CONFIG: NavConfig = {
		sidebar: [
			'home',
			'notifications',
			'messages',
			'bookmarks',
			'lists',
			'drafts',
			'crossposts',
			'connections',
			'search',
			'feeds',
			'concrnt',
			'matrix',
			'profile'
		],
		mobile: ['home', 'notifications', 'messages', 'search'],
		mobileHideDuplicates: false,
		sidebarDisplay: 'both',
		chatServices: [...DEFAULT_CHAT_SERVICES]
	};
	const NAV_CONFIG_STORAGE_KEY = 'knotia-nav-config-v1';
	const NAV_UPDATES_MIGRATION_KEY = 'knotia-nav-updates-default-v2';
	const CHAT_UNREAD_STORAGE_KEY = 'knotia-chat-unread-v1';
	const MAX_TRACKED_CHAT_CHANNELS = 3;
	const MOBILE_NAV_LIMIT = 4;
	const REGISTRATION_POLICIES: { value: string; label: string; desc: string }[] = [
		{ value: 'open', label: 'オープン状態', desc: '誰でも登録でき、登録後すぐに利用できます。' },
		{ value: 'approval', label: '承認制', desc: '登録申請を受け付け、管理者が承認したアカウントのみ利用できます。' },
		{ value: 'invite', label: '招待制', desc: '管理者が発行した招待コードを入力した人だけ登録できます。' },
		{ value: 'closed', label: '新規登録お断り', desc: '新規登録をすべて拒否します（既存ユーザーは利用できます）。' }
	];
	function registrationPolicyLabel(value: string): string {
		return REGISTRATION_POLICIES.find((item) => item.value === value)?.label ?? value;
	}
	function inviteStatusLabel(status: string): string {
		switch (status) {
			case 'active': return '有効';
			case 'used_up': return '使用済み';
			case 'expired': return '期限切れ';
			case 'revoked': return '失効';
			default: return status;
		}
	}
	const VISIBILITIES = ['public', 'unlisted', 'followers', 'mentioned', 'private'];
	const EMOJIS = ['👏', '🔥', '🎉', '❤️', '👍', '😊'];
	const ACCENT_PRESETS: { id: string; label: string; accent: string; accent2: string }[] = [
		{ id: 'violet', label: 'バイオレット', accent: '#7c5cff', accent2: '#4f8cff' },
		{ id: 'blue', label: 'ブルー', accent: '#3b82f6', accent2: '#22d3ee' },
		{ id: 'pink', label: 'ピンク', accent: '#ec4899', accent2: '#f97316' },
		{ id: 'green', label: 'グリーン', accent: '#10b981', accent2: '#84cc16' },
		{ id: 'orange', label: 'オレンジ', accent: '#f97316', accent2: '#f43f5e' },
		{ id: 'cyan', label: 'シアン', accent: '#06b6d4', accent2: '#6366f1' }
	];
	const FONT_SIZES: { id: string; label: string; scale: string }[] = [
		{ id: 'small', label: '小', scale: '0.92' },
		{ id: 'normal', label: '標準', scale: '1' },
		{ id: 'large', label: '大', scale: '1.12' }
	];
	const COMPOSER_EMOJI_GROUPS: { id: string; label: string; emojis: string[] }[] = [
		{
			id: 'faces',
			label: '顔・気持ち',
			emojis: ['😀', '😃', '😄', '😁', '😆', '😅', '😂', '🤣', '😊', '😇', '🙂', '🙃', '😉', '😍', '🥰', '😘', '😋', '😜', '🤩', '🥳', '😎', '🤔', '🫡', '😴', '😭', '😡', '🤯', '🥺']
		},
		{
			id: 'hands',
			label: '手・人',
			emojis: ['👍', '👎', '👏', '🙌', '🙏', '🤝', '✌️', '🤞', '🤟', '👌', '🫶', '💪', '👀', '🫂', '👋', '🤙', '☝️', '👆', '👇', '👈', '👉']
		},
		{
			id: 'nature',
			label: '動物・自然',
			emojis: ['🐶', '🐱', '🐭', '🐹', '🐰', '🦊', '🐻', '🐼', '🐨', '🐯', '🦁', '🐮', '🐷', '🐸', '🐵', '🐔', '🐧', '🐦', '🌸', '🌼', '🌻', '🌙', '⭐', '✨', '🔥', '🌈', '☀️', '🌧️']
		},
		{
			id: 'food',
			label: '食べ物',
			emojis: ['🍎', '🍊', '🍋', '🍉', '🍇', '🍓', '🍒', '🥝', '🍞', '🥐', '🍕', '🍔', '🍟', '🍣', '🍜', '🍙', '🍰', '🍩', '🍪', '☕', '🍵', '🍺', '🍻', '🥂']
		},
		{
			id: 'symbols',
			label: '記号・活動',
			emojis: ['❤️', '🧡', '💛', '💚', '💙', '💜', '🖤', '🤍', '💯', '💢', '💤', '💬', '🎉', '🎊', '🎁', '🎂', '⚽', '🎮', '🎵', '🎨', '📷', '💻', '📱', '🚀', '✅', '❌', '⚠️', '❓']
		}
	];
	const MEDIA_OPEN_TYPES = new Set([
		'image/png', 'image/jpeg', 'image/gif', 'image/webp',
		'video/mp4', 'video/webm', 'audio/mpeg'
	]);
	interface NostrSignedEvent {
		id: string;
		pubkey: string;
		created_at: number;
		kind: number;
		tags: string[][];
		content: string;
		sig: string;
	}
	interface Nip07Provider {
		getPublicKey?: () => Promise<string>;
		signEvent?: (event: unknown) => Promise<NostrSignedEvent>;
	}
	const NOSTR_KEY_STORAGE = 'knotia-nostr-nsec';
	const NOSTR_BUNKER_STORAGE = 'knotia-nostr-bunker';
	const NOSTR_CLIENT_KEY_STORAGE = 'knotia-nostr-client-sk';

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
	let themeMode = $state<'dark' | 'light' | 'auto'>('dark');
	let compactMode = $state(false);
	let animationsEnabled = $state(true);
	let systemThemeQuery: MediaQueryList | null = null;
	let mobileMenuOpen = $state(false);
	let installPrompt = $state<BeforeInstallPromptEvent | null>(null);

	let authMode = $state<'login' | 'register' | 'reset'>('login');
	let authUsername = $state('');
	let authPassword = $state('');
	let authDisplayName = $state('');
	let authInviteCode = $state('');
	let authResetCode = $state('');
	let authResetEmail = $state('');
	let authResetEmailBusy = $state(false);
	let captchaConfig = $state<CaptchaConfig>({
		enabled: false,
		provider: '',
		site_key: '',
		recaptcha_mode: 'v2'
	});
	let captchaToken = $state('');
	let captchaError = $state('');
	let captchaWidgetKey = $state(0);
	let authNotice = $state('');
	let authBusy = $state(false);
	let twoFactorChallenge = $state<{ token: string; expiresAt?: string } | null>(null);
	let twoFactorCode = $state('');
	let registrationInfo = $state<RegistrationPolicyInfo>({
		policy: 'open',
		configured_policy: 'open',
		bootstrap: false,
		open: true,
		approval_required: false,
		invite_required: false,
		closed: false
	});

	let view = $state<
		| 'home'
		| 'notifications'
		| 'messages'
		| 'search'
		| 'feeds'
		| 'bookmarks'
		| 'lists'
		| 'drafts'
		| 'crossposts'
		| 'tag'
		| 'connections'
		| 'feedback'
		| 'concrnt'
		| 'matrix'
		| 'thread'
		| 'user'
		| 'profile'
		| 'settings'
		| 'admin'
		| 'updates'
	>('home');
	let crossposts = $state<CrosspostInfo[]>([]);
	let crosspostsLoading = $state(false);
	let crosspostBusyId = $state<string | null>(null);
	let importUnmatchedPeers = $state<string[]>([]);
	let handoverSource = $state('');
	let handoverToken = $state('');
	let handoverBusy = $state(false);
	let handoverResult = $state('');
	let drafts = $state<DraftInfo[]>([]);
	let draftsLoading = $state(false);
	let editingDraftId = $state<string | null>(null);
	let scheduleAt = $state('');
	let draftBusy = $state(false);
	let lists = $state<UserListInfo[]>([]);
	let listsLoading = $state(false);
	let activeListId = $state<string | null>(null);
	let activeList = $state<UserListInfo | null>(null);
	let listMembers = $state<ListMemberInfo[]>([]);
	let listPosts = $state<PostView[]>([]);
	let listTimelineLoading = $state(false);
	let listFormOpen = $state(false);
	let listFormEditingId = $state<string | null>(null);
	let listFormTitle = $state('');
	let listFormDescription = $state('');
	let listFormBusy = $state(false);
	let listMemberModalAuthor = $state<Author | null>(null);
	let listMemberModalLists = $state<UserListInfo[]>([]);
	let listMemberBusy = $state(false);
	let savedSearches = $state<SavedSearchInfo[]>([]);
	let editingFeedId = $state<string | null>(null);
	let feedIncludeText = $state('');
	let feedExcludeText = $state('');
	let feedRequireMedia = $state(false);
	let feedFilterBusy = $state(false);
	let announcements = $state<AnnouncementInfo[]>([]);
	let dismissedAnnouncementIds = $state<string[]>([]);
	let feedbackCategory = $state('feature');
	let feedbackSubject = $state('');
	let feedbackMessage = $state('');
	let feedbackBusy = $state(false);
	let myFeedback = $state<FeedbackInfo[]>([]);
	let myFeedbackLoading = $state(false);
	let visibleAnnouncements = $derived(
		announcements.filter((a) => !dismissedAnnouncementIds.includes(a.id))
	);
	let threadPost = $state<PostView | null>(null);
	let threadAncestors = $state<PostView[]>([]);
	let threadReplies = $state<ThreadReply[]>([]);
	let threadLoading = $state(false);
	let threadReturnView = $state<
		| 'home'
		| 'notifications'
		| 'messages'
		| 'search'
		| 'feeds'
		| 'concrnt'
		| 'matrix'
		| 'bookmarks'
		| 'lists'
		| 'drafts'
		| 'crossposts'
		| 'tag'
		| 'connections'
		| 'feedback'
		| 'profile'
		| 'user'
		| 'updates'
	>('home');
	interface UserProfileState {
		id: string;
		protocol?: string;
		username?: string;
		handle?: string;
		display_name?: string;
		bio?: string;
		avatar_url?: string;
		header_url?: string;
		links?: ProfileLink[];
		instance?: string;
		local_account_id?: string;
		stats?: { posts: number; following: number; followers: number };
		is_following?: boolean;
		follow_id?: string;
		is_remote?: boolean;
		moved_to_handle?: string;
		moved_to_account_id?: string;
	}
	let userProfile = $state<UserProfileState | null>(null);
	let userProfilePosts = $state<PostView[]>([]);
	let userProfileLoading = $state(false);
	let userProfileReturnView = $state<
		| 'home'
		| 'notifications'
		| 'messages'
		| 'search'
		| 'feeds'
		| 'concrnt'
		| 'matrix'
		| 'bookmarks'
		| 'lists'
		| 'drafts'
		| 'crossposts'
		| 'tag'
		| 'connections'
		| 'feedback'
		| 'profile'
		| 'thread'
		| 'updates'
	>('home');
	let followListModal = $state<'following' | 'followers' | null>(null);
	let followListItems = $state<FollowInfo[]>([]);
	let followListLoading = $state(false);
	let dmConversations = $state<DMConversation[]>([]);
	let dmUnreadCount = $state(0);
	let activeDMId = $state<string | null>(null);
	let activeDM = $state<DMConversation | null>(null);
	let dmMessages = $state<DirectMessage[]>([]);
	let dmLoading = $state(false);
	let dmSending = $state(false);
	let dmText = $state('');
	let dmAttachments = $state<Attachment[]>([]);
	let dmUploading = $state(false);
	let dmComposeOpen = $state(false);
	let dmAccounts = $state<Account[]>([]);
	let dmSelectedParticipants = $state<string[]>([]);
	let dmGroupTitle = $state('');
	let dmCreateBusy = $state(false);
	let dmMessagesEl: HTMLDivElement | undefined = $state();
	let dmSearch = $state('');
	let chatSource = $state<'local' | 'linoa' | 'fluxer' | 'zulip'>('local');

	// External chat integrations (Linoa available; Fluxer/Zulip planned)
	let integrationsInfo = $state<IntegrationsResponse | null>(null);
	let integrationsLoading = $state(false);
	let integrationBusy = $state(false);
	let integrationNotice = $state('');
	let integrationError = $state('');
	let linoaServerUrl = $state('');
	let linoaClientId = $state('');
	let linoaUser = $state<LinoaUser | null>(null);
	let linoaCommunities = $state<LinoaCommunity[]>([]);
	let linoaCommunitiesLoading = $state(false);
	let linoaSelectedCommunityId = $state<string | null>(null);
	let linoaCommunityDetail = $state<LinoaCommunityDetail | null>(null);
	let linoaCommunityLoading = $state(false);
	let linoaSelectedChannelId = $state<string | null>(null);
	let linoaChannelMessages = $state<LinoaChatMessage[]>([]);
	let linoaMessagesLoading = $state(false);
	let linoaMessageText = $state('');
	let linoaSending = $state(false);
	let linoaWorkspaceNotice = $state('');
	let linoaWorkspaceError = $state('');
	let linoaPollTimer: ReturnType<typeof setTimeout> | undefined;
	let linoaCommunitySearch = $state('');
	let linoaInvites = $state<LinoaInvite[]>([]);
	let linoaMembers = $state<LinoaMember[]>([]);
	let linoaMessagesEl: HTMLDivElement | undefined = $state();
	let linoaCommunityModalOpen = $state(false);
	let linoaCommunityEditingId = $state<string | null>(null);
	let linoaCommunityName = $state('');
	let linoaCommunityLocalpart = $state('');
	let linoaCommunityDescription = $state('');
	let linoaCommunityVisibility = $state('public');
	let linoaCommunityJoinPolicy = $state('invite');
	let linoaCommunityBusy = $state(false);
	let linoaDiscoverOpen = $state(false);
	let linoaDiscoverQuery = $state('');
	let linoaDiscoverResults = $state<LinoaCommunity[]>([]);
	let linoaDiscoverLoading = $state(false);
	let linoaDiscoverInviteCode = $state('');
	let linoaDiscoverBusy = $state(false);
	let linoaDiscoverError = $state('');
	let linoaChannelModalOpen = $state(false);
	let linoaChannelEditingId = $state<string | null>(null);
	let linoaChannelName = $state('');
	let linoaChannelTopic = $state('');
	let linoaChannelVisibility = $state('public');
	let linoaChannelSlowmode = $state('0');
	let linoaChannelBusy = $state(false);
	let linoaInviteMaxUses = $state('0');
	let linoaInviteExpiresAt = $state('');
	let linoaInviteBusy = $state(false);

	// Fluxer / Zulip connections and Zulip workspace
	let fluxerServerUrl = $state('');
	let fluxerToken = $state('');
	let fluxerTokenKind = $state<'bot' | 'user'>('bot');
	let fluxerBusy = $state(false);
	let zulipServerUrl = $state('');
	let zulipEmail = $state('');
	let zulipApiKey = $state('');
	let zulipBusy = $state(false);
	let zulipOrg = $state<LinoaCommunity | null>(null);
	let zulipStreams = $state<LinoaChannel[]>([]);
	let zulipStreamsLoading = $state(false);
	let zulipOrgLoaded = $state(false);
	let zulipSelectedStreamId = $state<string | null>(null);
	let zulipTopics = $state<{ name: string; max_id?: number }[]>([]);
	let zulipSelectedTopic = $state('');
	let zulipComposeTopic = $state('general');
	let zulipMessages = $state<LinoaChatMessage[]>([]);
	let zulipMessagesLoading = $state(false);
	let zulipMessageText = $state('');
	let zulipSending = $state(false);
	let zulipWorkspaceNotice = $state('');
	let zulipWorkspaceError = $state('');
	let zulipStreamSearch = $state('');
	let zulipMessagesEl: HTMLDivElement | undefined = $state();
	let zulipPollTimer: ReturnType<typeof setTimeout> | undefined;
	let zulipStreamModalOpen = $state(false);
	let zulipStreamEditingId = $state<string | null>(null);
	let zulipStreamName = $state('');
	let zulipStreamDescription = $state('');
	let zulipStreamBusy = $state(false);
	let chatUnreadStore = $state<ChatUnreadStore>({
		read: {},
		unread: {},
		tracked: {},
		desktopNotify: false
	});
	let chatWatchTimer: ReturnType<typeof setInterval> | undefined;
	let chatWatchBusy = false;
	let failedChatSend = $state<FailedChatSend | null>(null);

	let dmFilteredConversations = $derived.by(() => {
		const q = dmSearch.trim().toLowerCase();
		if (!q) return dmConversations;
		return dmConversations.filter((conv) => {
			const hay = [
				conv.display_title,
				conv.title ?? '',
				conv.last_message?.content ?? '',
				...conv.participants.map((p) => p.display_name + ' ' + p.handle)
			]
				.join(' ')
				.toLowerCase();
			return hay.includes(q);
		});
	});
	let linoaConnection = $derived(
		integrationsInfo?.connections?.find((c) => c.provider === 'linoa') ?? null
	);
	let linoaConnected = $derived(!!linoaConnection);
	let linoaProviderInfo = $derived(
		integrationsInfo?.providers?.find((p) => p.id === 'linoa') ?? null
	);
	let fluxerConnection = $derived(
		integrationsInfo?.connections?.find((c) => c.provider === 'fluxer') ?? null
	);
	let zulipConnection = $derived(
		integrationsInfo?.connections?.find((c) => c.provider === 'zulip') ?? null
	);
	let fluxerProviderInfo = $derived(
		integrationsInfo?.providers?.find((p) => p.id === 'fluxer') ?? null
	);
	let zulipProviderInfo = $derived(
		integrationsInfo?.providers?.find((p) => p.id === 'zulip') ?? null
	);
	let activeExternalProvider = $derived<'linoa' | 'fluxer'>(
		chatSource === 'fluxer' ? 'fluxer' : 'linoa'
	);
	let activeExternalConnection = $derived(
		integrationsInfo?.connections?.find((c) => c.provider === activeExternalProvider) ?? null
	);
	let activeExternalConnected = $derived(!!activeExternalConnection);
	let activeExternalLabel = $derived(activeExternalProvider === 'fluxer' ? 'Fluxer' : 'Linoa');
	let activeExternalCommunityLabel = $derived(
		activeExternalProvider === 'fluxer' ? 'サーバー' : 'コミュニティ'
	);
	let activeExternalCanSelfService = $derived(
		activeExternalProvider === 'fluxer' ? activeExternalConnection?.token_kind === 'user' : true
	);
	let zulipConnected = $derived(!!zulipConnection);
	let zulipSelectedStream = $derived(
		zulipStreams.find((stream) => stream.channel_id === zulipSelectedStreamId) ?? null
	);
	let zulipFilteredStreams = $derived.by(() => {
		const q = zulipStreamSearch.trim().toLowerCase();
		if (!q) return zulipStreams;
		return zulipStreams.filter((stream) =>
			[stream.name, stream.topic ?? ''].join(' ').toLowerCase().includes(q)
		);
	});
	let chatProviderUnread = $derived.by(() => {
		const out: Record<ChatIntegrationId, number> = { linoa: 0, fluxer: 0, zulip: 0 };
		for (const [key, count] of Object.entries(chatUnreadStore.unread)) {
			const provider = key.split(':')[0] as ChatIntegrationId;
			if (provider in out && typeof count === 'number' && count > 0) out[provider] += count;
		}
		return out;
	});
	let linoaSelectedCommunity = $derived(
		linoaCommunityDetail?.community?.community_id === linoaSelectedCommunityId
			? linoaCommunityDetail.community
			: (linoaCommunities.find((c) => c.community_id === linoaSelectedCommunityId) ?? null)
	);
	let sortedLinoaChannels = $derived(
		[...(linoaSelectedCommunity?.channels ?? [])].sort(
			(a, b) => (a.position ?? 0) - (b.position ?? 0) || a.name.localeCompare(b.name)
		)
	);
	let linoaSelectedChannel = $derived(
		sortedLinoaChannels.find((c) => c.channel_id === linoaSelectedChannelId) ?? null
	);
	let linoaFilteredCommunities = $derived.by(() => {
		const q = linoaCommunitySearch.trim().toLowerCase();
		if (!q) return linoaCommunities;
		return linoaCommunities.filter((c) => {
			const channelNames =
				linoaSelectedCommunityId === c.community_id
					? sortedLinoaChannels.map((ch) => ch.name).join(' ')
					: '';
			return [c.name, c.handle ?? '', c.description ?? '', channelNames]
				.join(' ')
				.toLowerCase()
				.includes(q);
		});
	});
	let bookmarkedPosts = $state<PostView[]>([]);
	let bookmarksLoading = $state(false);
	let bookmarkFolders = $state<{ name: string; count: number }[]>([]);
	let bookmarkUnfiledCount = $state(0);
	let bookmarkTotal = $state(0);
	let bookmarkFolderFilter = $state<string | null>(null);
	let bookmarkFolderBusy = $state(false);
	let mutedAccounts = $state<MuteInfo[]>([]);
	let mutedKeywords = $state<MuteInfo[]>([]);
	let mutedThreads = $state<MuteInfo[]>([]);
	let blockedAccounts = $state<BlockInfo[]>([]);
	let safetyBusy = $state(false);
	let muteKeywordInput = $state('');
	let updates = $state<UpdateInfo[]>([]);
	let updatesLoaded = $state(false);
	let updatesLoading = $state(false);
	let updatesError = $state('');
	let currentVersion = $state('0.8.96');
	let updateDetailVersion = $state<string | null>(null);
	let expandedUpdates = $state<string[]>([]);
	let updatesReturnView = $state<
		| 'home'
		| 'notifications'
		| 'messages'
		| 'search'
		| 'feeds'
		| 'concrnt'
		| 'matrix'
		| 'bookmarks'
		| 'lists'
		| 'drafts'
		| 'crossposts'
		| 'tag'
		| 'connections'
		| 'feedback'
		| 'thread'
		| 'user'
		| 'profile'
	>('home');
	let latestUpdate = $derived(updates[0] ?? null);
	let updateDetail = $derived(
		updateDetailVersion ? (updates.find((u) => u.version === updateDetailVersion) ?? null) : null
	);
	let settingsOpen = $state(false);
	let adminOpen = $state(false);
	let settingsSection = $state<SettingsSection>('profile');
	let settingsSub = $state('');
	let settingsContentEl = $state<HTMLDivElement | null>(null);
	let mobileSettingsDetail = $state(false);
	let navConfig = $state<NavConfig>(cloneNavConfig());
	let chatUnreadTotal = $derived.by(() => {
		let total = 0;
		if (chatServiceEnabled('linoa')) total += chatProviderUnread.linoa;
		if (chatServiceEnabled('fluxer')) total += chatProviderUnread.fluxer;
		if (chatServiceEnabled('zulip')) total += chatProviderUnread.zulip;
		return total;
	});
	let navSettingsTab = $state<'sidebar' | 'mobile' | 'services'>('sidebar');
	let navAddOpen = $state(false);
	let navDrag = $state<{ list: 'sidebar' | 'mobile'; id: NavItemId } | null>(null);
	let navSettingsNotice = $state('');
	let scope = $state<'home' | 'local' | 'global'>('home');
	let timelineViews = $state<TimelineViewInfo[]>([]);
	let activeViewId = $state<string | null>(null);
	let viewFormOpen = $state(false);
	let viewManagerOpen = $state(false);
	let editingViewId = $state<string | null>(null);
	let viewName = $state('');
	let viewProtocolSelection = $state<string[]>([]);
	let viewBusy = $state(false);
	let filterProtocol = $state('');
	let timeline = $state<PostView[]>([]);
	let pendingTimeline = $state<PostView[] | null>(null);
	let hasMoreTimeline = $state(false);
	let timelineLoadingMore = $state(false);
	let timelineSentinel: HTMLDivElement | undefined = $state();
	let timelineScrollTimer: ReturnType<typeof setTimeout> | undefined;
	let restoreTimelineOnLoad = false;
	let pullStartY = 0;
	let pullDistance = $state(0);
	let pullRefreshing = $state(false);
	let pullTracking = false;
	let expandedPosts = $state<Record<string, boolean>>({});
	let cwRevealed = $state<Record<string, boolean>>({});
	let concrntCommunities = $state<CommunityInfo[]>([]);
	let concrntLoading = $state(false);
	let concrntSelected = $state<CommunityInfo | null>(null);
	let concrntPosts = $state<PostView[]>([]);
	let concrntPostsLoading = $state(false);
	let concrntQuery = $state('');
	let concrntIdentityCCID = $state('');
	let concrntIdentityKey = $state('');
	let concrntSavedKey = $state('');
	let concrntIdentityKind = $state<'' | 'master' | 'subkey'>('');
	let concrntIdentityNotice = $state('');
	let concrntComposerText = $state('');
	let concrntPostBusy = $state(false);
	let concrntNotice = $state('');
	let concrntTargetURI = $state('');
	let concrntIdentityDetails = $state<{
		kind: 'master' | 'subkey';
		ccid: string;
		ckid?: string;
		domain?: string;
		selfTest: boolean;
		proofType: string;
		keyURI?: string;
	} | null>(null);
	let matrixSession = $state<MatrixSession | null>(null);
	let matrixTargetRoom = $state<MatrixTargetRoom | null>(null);
	let matrixHomeserverInput = $state('https://matrix.org');
	let matrixTokenInput = $state('');
	let matrixNotice = $state('');
	let matrixBusy = $state(false);
	let bridgeInfo = $state<BridgeStatus | null>(null);
	let atprotoSession = $state<ATProtoSessionStatus | null>(null);
	let composerDestinations = $state<string[]>(['knotia', 'activitypub']);
	let composerSelectAllDestinations = $state(true);
	let destinationsLoaded = false;
	let postResults = $state<{ target: string; status: 'success' | 'error'; message: string }[]>([]);
	let failedPostResults = $derived(postResults.filter((result) => result.status !== 'success'));
	let concrntReady = $derived(isValidConcrntCredential(concrntIdentityKey));
	let concrntSaved = $derived(concrntSavedKey !== '' && isValidConcrntCredential(concrntSavedKey));
	let concrntTargetCommunity = $derived<CommunityInfo | null>(
		concrntTargetURI
			? (concrntCommunities.find((c) => c.uri === concrntTargetURI) ?? {
					uri: concrntTargetURI,
					protocol: 'concrnt'
				})
			: null
	);
	let concrntFilteredCommunities = $derived(
		[...concrntCommunities]
			.filter((c) => {
				const q = concrntQuery.trim().toLowerCase();
				if (!q) return true;
				return `${c.name ?? ''} ${c.shortname ?? ''} ${c.description ?? ''} ${c.server ?? ''} ${c.uri}`
					.toLowerCase()
					.includes(q);
			})
			.sort((a, b) => {
				const rank = (c: CommunityInfo) =>
					(c.name ?? '').toLowerCase().includes('arrival lounge') ||
					(c.shortname ?? '').toLowerCase() === 'arrival'
						? 0
						: 1;
				const r = rank(a) - rank(b);
				if (r !== 0) return r;
				return (a.name || a.uri).localeCompare(b.name || b.uri);
			})
	);
	let notifications = $state<NotificationItem[]>([]);
	let pushConfig = $state<PushConfigInfo | null>(null);
	let pushSubscriptionsList = $state<PushSubscriptionInfo[]>([]);
	let pushPrefs = $state<Record<string, boolean>>({});
	let pushSupported = $state(false);
	let pushPermission = $state('default');
	let pushCurrentEndpoint = $state('');
	let pushBusy = $state(false);
	let pushPrefsSaving = $state(false);
	let trends = $state<TrendTag[]>([]);
	let capabilities = $state<CapabilitySet[]>([]);
	let searchQuery = $state('');
	let searchResults = $state<PostView[] | null>(null);
	let searchAccounts = $state<Account[]>([]);
	let searchTags = $state<{ name: string; count: number }[]>([]);
	let searchTotal = $state(0);
	let searchFrom = $state('');
	let searchHas = $state('');
	let searchIs = $state('');
	let searchSince = $state('');
	let searchUntil = $state('');
	let searchProtocol = $state('');
	let searchSort = $state<'latest' | 'oldest'>('latest');
	let searchFiltersOpen = $state(false);
	let searchResultTab = $state<'all' | 'posts' | 'accounts' | 'tags'>('all');
	let notifFilter = $state('');
	let notifTypeFilter = $state('all');
	let profilePosts = $state<PostView[]>([]);
	let profileHeaderUrl = $state('');
	let profileQrOpen = $state(false);
	let profileQrDataUrl = $state('');
	let profileQrBusy = $state(false);
	let profileQrCopied = $state(false);
	let activeTag = $state('');
	let tagPosts = $state<PostView[]>([]);
	let tagSort = $state<'latest' | 'popular'>('latest');
	let tagData = $state<{
		total: number;
		count: number;
		protocol_counts: Record<string, number>;
		related_tags: { name: string; count: number }[];
	} | null>(null);
	let tagLoading = $state(false);
	let tagReturnView = $state('home');
	let connectionsDeliveries = $state<Delivery[]>([]);
	let connectionsCrossposts = $state<CrosspostInfo[]>([]);
	let connectionsLoading = $state(false);
	let onboardingOpen = $state(false);
	let onboardingStep = $state(0);
	let onboardingProtocols = $state<string[]>(['knotia', 'activitypub', 'nostr', 'atproto', 'concrnt', 'matrix']);
	let onboardingAccounts = $state<Account[]>([]);
	let onboardingFollowing = $state<string[]>([]);
	let onboardingBusy = $state(false);
	let followListQuery = $state('');
	let profileTab = $state<'posts' | 'media'>('posts');
	let userProfileTab = $state<'posts' | 'media'>('posts');
	let lightbox = $state<{ items: LightboxItem[]; index: number } | null>(null);
	let lightboxZoom = $state(1);
	let lightboxPinchStartDist = 0;
	let lightboxPinchStartZoom = 1;
	let lightboxTouchStartX = 0;
	let lightboxTouchStartY = 0;
	let accentPreset = $state('violet');
	let fontSizeChoice = $state('normal');
	let tokens = $state<APITokenInfo[]>([]);
	let tokenName = $state('');
	let newToken = $state('');
	let tokenScopesPreset = $state('read');
	let tokenExpiryDays = $state('90');
	let tokenAllowedIps = $state('');
	let editingTokenId = $state('');
	let editTokenName = $state('');
	let editTokenScopes = $state('read');
	let editTokenExpiry = $state('keep');
	let editTokenAllowedIps = $state('');
	let editTokenLegacy = $state(false);
	let sessions = $state<SessionInfo[]>([]);
	let sessionsBusy = $state(false);
	let passkeys = $state<PasskeyInfo[]>([]);
	let passkeysEnabled = $state(false);
	let passkeyBusy = $state(false);
	let twoFactorStatus = $state<TwoFactorStatus | null>(null);
	let twoFactorEnrollmentRequired = $state(false);
	let twoFactorSetupData = $state<{ secret: string; otpauth_url: string; expires_at: string; qr_svg?: string } | null>(null);
	let twoFactorSetupCode = $state('');
	let twoFactorSetupBusy = $state(false);
	let twoFactorRecoveryCodes = $state<string[]>([]);
	let twoFactorDisablePassword = $state('');
	let twoFactorDisableCode = $state('');
	let twoFactorDisableBusy = $state(false);
	let twoFactorRegenOpen = $state(false);
	let twoFactorRegenPassword = $state('');
	let twoFactorRegenCode = $state('');
	let twoFactorRegenBusy = $state(false);
	let twoFactorNotice = $state('');
	let feeds = $state<FeedInfo[]>([]);
	let feedPosts = $state<PostView[]>([]);
	let feedUrl = $state('');
	let feedBusy = $state(false);
	let opmlBusy = $state(false);
	let exportBusy = $state(false);
	let importBusy = $state(false);

	// Nostr signing material stays in the browser (localStorage) or in a
	// NIP-07 extension; it is never sent to the KNOTIA server.
	let nostrSecretHex = $state('');
	let nostrPubkey = $state('');
	let nostrNsecInput = $state('');
	let nostrBackup = $state('');
	let nostrStatus = $state('');
	let nip07Available = $state(false);
	let nostrBusy = $state(false);
	let nip46Connected = $state(false);
	let nip46Busy = $state(false);
	let bunkerInput = $state('');
	let bunkerSigner = $state<BunkerSigner | null>(null);
	let atprotoIdentifier = $state('');
	let atprotoPassword = $state('');
	let atprotoBusy = $state(false);
	let atprotoStatus = $state('');

	// Admin console
	type AdminTab =
		| 'overview'
		| 'users'
		| 'registration'
		| 'federation'
		| 'relays'
		| 'plugins'
		| 'emojis'
		| 'webhooks'
		| 'settings'
		| 'deliveries'
		| 'reports'
		| 'feedback'
		| 'announcements'
		| 'audit';
	let adminTab = $state<AdminTab>('overview');
	let adminContentEl = $state<HTMLDivElement | null>(null);
	let mobileAdminDetail = $state(false);
	let adminOverview = $state<AdminOverview | null>(null);
	let adminSystem = $state<AdminSystemStatus | null>(null);
	let adminUsers = $state<AdminUser[]>([]);
	let adminUserQuery = $state('');
	let adminUserRoleFilter = $state<string>('all');
	const ADMIN_ROLE_SCOPES: Record<string, string[]> = {
		admin: ['*'],
		moderator: ['overview', 'users.read', 'users.write', 'users.revoke', 'reports', 'feedback', 'audit'],
		operator: [
			'overview',
			'users.read',
			'registration',
			'federation',
			'deliveries',
			'settings.read',
			'settings.write',
			'announcements',
			'audit'
		]
	};
	const ADMIN_SCOPE_LABELS: Record<string, string> = {
		overview: '概要',
		'users.read': 'ユーザー閲覧',
		'users.write': 'ユーザー停止・メモ',
		'users.role': 'ロール変更',
		'users.revoke': 'セッション・トークン失効',
		'users.reset': 'パスワード再設定',
		'users.anonymize': 'アカウント匿名化',
		reports: '通報対応・投稿削除',
		feedback: 'フィードバック対応',
		registration: '登録・招待',
		federation: '連合ポリシー・リレー',
		deliveries: '配信ログ',
		'settings.read': '設定閲覧・プラグイン閲覧',
		'settings.write': '設定変更・プラグイン管理',
		'settings.danger': 'バックアップ・復元・鍵ローテーション',
		announcements: 'お知らせ管理',
		audit: '監査ログ'
	};
	const ADMIN_TAB_SCOPES: Record<AdminTab, string> = {
		overview: 'overview',
		users: 'users.read',
		registration: 'registration',
		federation: 'federation',
		relays: 'federation',
		plugins: 'settings.read',
		emojis: 'settings.read',
		webhooks: 'settings.read',
		settings: 'settings.read',
		announcements: 'announcements',
		deliveries: 'deliveries',
		reports: 'reports',
		feedback: 'feedback',
		audit: 'audit'
	};

	type AdminPage = 'overview' | 'accounts' | 'moderation' | 'delivery' | 'extensions' | 'settings' | 'announcements';
	interface AdminNavPageDef {
		key: AdminPage;
		label: string;
		icon: string;
		tabs: AdminTab[];
	}
	const ADMIN_NAV: { label: string; pages: AdminNavPageDef[] }[] = [
		{
			label: 'インスタンス',
			pages: [
				{ key: 'overview', label: '概要', icon: 'shield', tabs: ['overview'] },
				{ key: 'accounts', label: 'ユーザー・登録', icon: 'users', tabs: ['users', 'registration'] },
				{ key: 'settings', label: 'インスタンス設定', icon: 'settings', tabs: ['settings'] },
				{ key: 'announcements', label: 'お知らせ', icon: 'bell', tabs: ['announcements'] }
			]
		},
		{
			label: '運用',
			pages: [
				{ key: 'moderation', label: 'モデレーション', icon: 'flag', tabs: ['reports', 'feedback', 'audit'] },
				{ key: 'delivery', label: '配信・連合', icon: 'globe', tabs: ['deliveries', 'federation', 'relays'] },
				{ key: 'extensions', label: '拡張機能', icon: 'link', tabs: ['plugins', 'emojis', 'webhooks'] }
			]
		}
	];
	const ADMIN_PAGE_FOR_TAB: Record<AdminTab, AdminPage> = {
		overview: 'overview',
		users: 'accounts',
		registration: 'accounts',
		reports: 'moderation',
		feedback: 'moderation',
		audit: 'moderation',
		deliveries: 'delivery',
		federation: 'delivery',
		relays: 'delivery',
		plugins: 'extensions',
		emojis: 'extensions',
		webhooks: 'extensions',
		settings: 'settings',
		announcements: 'announcements'
	};
	function adminPageForTab(tab: AdminTab): AdminPage {
		return ADMIN_PAGE_FOR_TAB[tab] ?? 'overview';
	}
	function adminPageDef(page: AdminPage): AdminNavPageDef {
		for (const section of ADMIN_NAV) {
			for (const def of section.pages) {
				if (def.key === page) return def;
			}
		}
		return ADMIN_NAV[0].pages[0];
	}
	function adminPageTabs(page: AdminPage): AdminTab[] {
		return adminPageDef(page).tabs;
	}
	function adminPageLabel(page: AdminPage): string {
		return adminPageDef(page).label;
	}
	function adminVisibleTabs(page: AdminPage): AdminTab[] {
		return adminPageTabs(page).filter((tab) => adminTabAllowed(tab));
	}
	function adminPageVisible(page: AdminPage): boolean {
		return adminVisibleTabs(page).length > 0;
	}

	function isAdminRole(role?: string | null): boolean {
		return role === 'admin' || role === 'moderator' || role === 'operator';
	}

	function roleLabel(role?: string | null): string {
		switch (role) {
			case 'admin':
				return '管理者';
			case 'moderator':
				return 'モデレーター';
			case 'operator':
				return 'オペレーター';
			default:
				return 'ユーザー';
		}
	}

	function adminScopes(): string[] {
		if (!me) return [];
		const role = me.role ?? '';
		if (role === 'admin') return Object.keys(ADMIN_SCOPE_LABELS);
		return me.admin_scopes ?? ADMIN_ROLE_SCOPES[role] ?? [];
	}

	function hasAdminScope(scope: string): boolean {
		if (!me) return false;
		if (me.role === 'admin') return true;
		return adminScopes().includes(scope);
	}

	function adminTabAllowed(tab: AdminTab): boolean {
		return hasAdminScope(ADMIN_TAB_SCOPES[tab] ?? 'admin');
	}

	function adminScopeSummary(): string {
		return adminScopes()
			.map((scope) => ADMIN_SCOPE_LABELS[scope] ?? scope)
			.join(' / ');
	}

	function canManageAdminTarget(target?: { id?: string; role?: string } | null): boolean {
		if (!me) return false;
		if (target?.role === 'admin' && me.role !== 'admin' && target.id !== me.id) return false;
		return true;
	}
	let adminUserStatusFilter = $state<'all' | 'active' | 'disabled'>('all');
	let adminUserSort = $state<'created_desc' | 'created_asc' | 'name' | 'last_login'>('created_desc');
	let adminUserDetail = $state<AdminUserDetail | null>(null);
	let adminUserDetailId = $state<string | null>(null);
	let adminUserDetailLoading = $state(false);
	let adminUserActionBusy = $state(false);
	let adminSuspendFormOpen = $state(false);
	let adminSuspendReason = $state('');
	let adminSuspendUntil = $state('');
	let adminNoteDraft = $state('');
	let adminResetCode = $state<{ code: string; expires_at: string; username: string } | null>(null);
	let adminAnonymizeOpen = $state(false);
	let adminAnonymizeConfirm = $state('');
	let adminDeliveriesList = $state<Delivery[]>([]);
	let adminOverviewUpdatedAt = $state<number | null>(null);
	let adminOverviewRefreshing = $state(false);
	let adminAutoRefreshTimer: ReturnType<typeof setInterval> | undefined;
	let adminMode = $state('open');
	let adminFederation = $state<FederationPolicy | null>(null);
	let adminFederationBlockedQuery = $state('');
	let adminFederationAllowedQuery = $state('');
	let adminNewBlockedDomain = $state('');
	let adminNewBlockedReason = $state('');
	let adminNewAllowedDomain = $state('');
	let adminNewAllowedReason = $state('');
	let adminFederationBulkMode = $state<'blocked' | 'allowed' | null>(null);
	let adminFederationBulkText = $state('');
	let adminFederationBulkReason = $state('');
	let adminFilterStatus = $state('');
	let adminFilterDead = $state(false);
	let adminDeliveryDomainFilter = $state('');
	let adminDomainQuery = $state('');
	let adminDeliverySummary = $state<DeliverySummary | null>(null);
	let adminDeliveryDomains = $state<DomainDeliveryStats[]>([]);
	let adminDeliveryDetail = $state<Delivery | null>(null);
	let adminDeliveryDetailId = $state<string | null>(null);
	let adminDeliveryDetailDomain = $state('');
	let adminDeliveryDetailRetryable = $state(false);
	let adminDeliveryDetailLoading = $state(false);
	let adminDeliveryRetryBusy = $state(false);
	let adminBusy = $state(false);
	let adminNotice = $state('');
	let adminReports = $state<ReportItem[]>([]);
	let adminAudit = $state<AuditEntry[]>([]);
	let adminAuditQuery = $state('');
	let adminAuditAction = $state('');
	let adminAuditActor = $state('');
	let adminAuditFrom = $state('');
	let adminAuditTo = $state('');
	let adminAuditActions = $state<string[]>([]);
	let adminAuditBusy = $state(false);
	let adminLoginAttempts = $state<LoginAttemptInfo[]>([]);
	let adminLoginLockedIps = $state<LockedIPInfo[]>([]);
	let adminLoginAttemptSettings = $state({ ip_failure_limit: 30, window_minutes: 15 });
	let adminLoginFailedOnly = $state(false);
	let adminLoginAttemptsBusy = $state(false);
	let adminReportFilter = $state('all');
	let adminRelays = $state<RelayInfo[]>([]);
	let adminPlugins = $state<PluginConfigInfo[]>([]);
	let adminPluginsPath = $state('');
	let adminPluginDraft = $state<
		{
			protocol: string;
			display_name: string;
			base_url: string;
			token: string;
			token_set: boolean;
			clear_token: boolean;
			timeout_seconds: string;
			allow_private_network: boolean;
			allowed_capabilities: string;
			max_requests_per_minute: string;
		}[]
	>([]);
	let adminPluginsBusy = $state(false);
	let adminPluginsSummary = $state<PluginHealthSummary | null>(null);
	let pluginTestResults = $state<Record<string, PluginTestOutcome>>({});
	let pluginTesting = $state<string | null>(null);
	let pluginBulkTesting = $state(false);
	let pluginBulkTestedAt = $state('');
	let pluginTestSummary = $derived.by(() => {
		const values = Object.values(pluginTestResults);
		return { total: values.length, ok: values.filter((v) => v.ok).length, failed: values.filter((v) => !v.ok).length };
	});
	const WEBHOOK_EVENT_TYPES = [
		'post.created',
		'account.created',
		'report.created',
		'report.resolved',
		'feedback.created',
		'session.created',
		'session.revoked',
		'token.created',
		'token.updated',
		'token.rotated',
		'token.revoked',
		'two_factor.enabled',
		'two_factor.disabled',
		'two_factor.recovery_regenerated',
		'two_factor.reset'
	];
	const WEBHOOK_EVENT_LABELS: Record<string, string> = {
		'*': 'すべてのイベント',
		'post.created': '投稿・返信の作成',
		'account.created': 'アカウント登録・承認',
		'report.created': '通報の作成',
		'report.resolved': '通報の解決・却下',
		'feedback.created': 'フィードバックの作成',
		'session.created': 'ログイン（セッション作成）',
		'session.revoked': 'セッション失効',
		'token.created': 'API トークン作成',
		'token.updated': 'API トークン更新',
		'token.rotated': 'API トークン再発行',
		'token.revoked': 'API トークン失効',
		'two_factor.enabled': '2段階認証の有効化',
		'two_factor.disabled': '2段階認証の無効化',
		'two_factor.recovery_regenerated': 'リカバリーコード再発行',
		'two_factor.reset': '2段階認証リセット（管理者）'
	};
	let adminWebhooks = $state<AdminWebhook[]>([]);
	let adminWebhookEvents = $state<string[]>([]);
	let adminWebhookSummary = $state<AdminWebhookSummary | null>(null);
	let adminWebhookDeliveries = $state<AdminWebhookDelivery[]>([]);
	let adminWebhookDeliverySummary = $state<{ total: number; delivered: number; failed: number } | null>(
		null
	);
	let adminWebhookFilterID = $state('');
	let adminWebhookFilterStatus = $state('');
	let adminWebhooksBusy = $state(false);
	let adminWebhookTesting = $state('');
	let adminWebhookRetrying = $state('');
	let adminWebhookRevealedSecret = $state<{ name: string; secret: string } | null>(null);
	let adminWebhookShowNew = $state(false);
	let adminWebhookNew = $state({
		name: '',
		url: '',
		secret: '',
		events: ['*'] as string[],
		enabled: true
	});
	let adminWebhookEditId = $state('');
	let adminWebhookEdit = $state({
		name: '',
		url: '',
		events: [] as string[],
		enabled: true
	});
	let adminEmojis = $state<AdminCustomEmoji[]>([]);
	let adminEmojiCategories = $state<string[]>([]);
	let adminEmojiLimit = $state(500);
	let adminEmojiQuery = $state('');
	let adminEmojiBusy = $state(false);
	let adminEmojiUploading = $state(false);
	let adminEmojiNew = $state({
		shortcode: '',
		url: '',
		category: '',
		enabled: true
	});
	let adminEmojiEditCode = $state('');
	let adminEmojiEdit = $state({
		url: '',
		category: '',
		enabled: true
	});
	let adminEmojiFiltered = $derived.by(() => {
		const q = adminEmojiQuery.trim().toLowerCase();
		if (!q) return adminEmojis;
		return adminEmojis.filter(
			(emoji) =>
				emoji.shortcode.includes(q) ||
				(emoji.category ?? '').toLowerCase().includes(q) ||
				emoji.url.toLowerCase().includes(q)
		);
	});
	let adminEmojiEnabledCount = $derived(adminEmojis.filter((emoji) => emoji.enabled).length);
	let adminSettings = $state<AdminSettingGroup[]>([]);
	let adminSettingsConfigFile = $state('');
	let adminSettingDraft = $state<Record<string, string>>({});
	let adminSettingOriginal = $state<Record<string, string>>({});
	let adminSettingQuery = $state('');
	let adminSettingChangedOnly = $state(false);
	let adminSettingGroup = $state('');
	let adminSettingMobileDetail = $state(false);
	const ADMIN_SETTING_NAV: { title: string; groups: string[] }[] = [
		{ title: 'サーバー・データ', groups: ['サーバー・アクセス', '永続化', 'メディア'] },
		{ title: '認証・セキュリティ', groups: ['認証・投稿', 'CAPTCHA・ボット対策', 'スパム対策'] },
		{ title: '通知・連携', groups: ['メール・SMTP', '通知・Web Push', '連合・フィード', '外部サービス連携'] },
		{ title: '監視・運用', groups: ['監視・メトリクス'] }
	];
	let adminDiffPreviewOpen = $state(false);
	let adminSettingsBusy = $state(false);
	let maintenanceDraftMessage = $state('');
	let maintenanceBusy = $state(false);
	let adminBackupRestoreInput: HTMLInputElement | undefined = $state();
	let adminRestorePending = $state<{ name: string; data: unknown } | null>(null);
	let adminRestoreConfirmText = $state('');
	let adminBackupBusy = $state(false);
	let adminMediaStats = $state<AdminMediaStats | null>(null);
	let adminMediaStatsLoading = $state(false);
	let adminMediaCleanupOlderHours = $state('24');
	let adminMediaCleanupBusy = $state(false);
	let adminMediaItems = $state<AdminMediaItem[]>([]);
	let adminMediaTotal = $state(0);
	let adminMediaOrphanCount = $state(0);
	let adminMediaReferencedCount = $state(0);
	let adminMediaFilter = $state('all');
	let adminMediaKind = $state('');
	let adminMediaQuery = $state('');
	let adminMediaSort = $state('newest');
	let adminMediaLimit = $state(50);
	let adminMediaOffset = $state(0);
	let adminMediaListLoading = $state(false);
	let adminMediaSelectedIds = $state<string[]>([]);
	let adminMediaSelectedBusy = $state(false);
	let maintenanceBannerMode = $state(false);
	let adminRegistration = $state<AdminRegistrationResponse | null>(null);
	let adminRegistrationPolicy = $state('open');
	let adminRegistrationBusy = $state(false);
	let adminInviteNote = $state('');
	let adminInviteMaxUses = $state('1');
	let adminInviteExpiresHours = $state('');
	let adminFeedback = $state<FeedbackInfo[]>([]);
	let adminFeedbackOpenCount = $state(0);
	let adminFeedbackFilter = $state('all');
	let adminFeedbackCategoryFilter = $state('all');
	let adminFeedbackReplyDraft = $state<Record<string, string>>({});
	let adminAnnouncements = $state<AnnouncementInfo[]>([]);
	let announcementFormOpen = $state(false);
	let announcementEditingId = $state<string | null>(null);
	let announcementTitle = $state('');
	let announcementBody = $state('');
	let announcementExpires = $state('');
	let announcementActive = $state(true);
	let announcementPublishAt = $state('');
	let announcementBusy = $state(false);
	let adminReauthOpen = $state(false);
	let adminReauthPassword = $state('');
	let adminReauthError = $state('');
	let adminReauthBusy = $state(false);
	let adminReauthToken = $state('');
	let adminReauthExpiresAt = $state(0);
	let adminReauthResolve: ((ok: boolean) => void) | null = null;
	let adminSettingItemByKey = $derived.by(() => {
		const map: Record<string, { label: string; type: string; default: string; env: string }> = {};
		for (const g of adminSettings) {
			for (const item of g.items) {
				map[item.key] = { label: item.label, type: item.type, default: item.default, env: item.env };
			}
		}
		return map;
	});
	let adminChangedSettings = $derived.by(() => {
		const out: { key: string; label: string; type: string; from: string; to: string }[] = [];
		for (const key of Object.keys(adminSettingDraft)) {
			const from = adminSettingOriginal[key] ?? '';
			const to = adminSettingDraft[key] ?? '';
			if (from === to) continue;
			const meta = adminSettingItemByKey[key];
			out.push({ key, label: meta?.label ?? key, type: meta?.type ?? 'string', from, to });
		}
		return out.sort((a, b) => a.label.localeCompare(b.label, 'ja'));
	});
	let filteredAdminSettingGroups = $derived.by(() => {
		const q = adminSettingQuery.trim().toLowerCase();
		return adminSettings
			.map((group) => {
				const items = group.items.filter((item) => {
					const isModified = (adminSettingOriginal[item.key] ?? '') !== (item.default ?? '');
					const isEdited = (adminSettingDraft[item.key] ?? '') !== (adminSettingOriginal[item.key] ?? '');
					if (adminSettingChangedOnly && !isModified && !isEdited) return false;
					if (!q) return true;
					return (
						item.label.toLowerCase().includes(q) ||
						item.key.toLowerCase().includes(q) ||
						item.env.toLowerCase().includes(q) ||
						item.description.toLowerCase().includes(q)
					);
				});
				return { name: group.name, items };
			})
			.filter((g) => g.items.length > 0);
	});
	let adminSettingNav = $derived.by(() => {
		const known = new Set<string>();
		const sections = ADMIN_SETTING_NAV.map((section) => {
			const groups = section.groups
				.map((name) => adminSettings.find((group) => group.name === name))
				.filter((group): group is AdminSettingGroup => !!group);
			for (const group of groups) known.add(group.name);
			return { title: section.title, groups };
		}).filter((section) => section.groups.length > 0);
		const extra = adminSettings.filter((group) => !known.has(group.name));
		if (extra.length > 0) sections.push({ title: 'その他', groups: extra });
		return sections;
	});
	let selectedAdminSettingGroup = $derived.by(() => {
		if (adminSettings.length === 0) return null;
		return adminSettings.find((group) => group.name === adminSettingGroup) ?? adminSettings[0];
	});
	let adminSettingSearchActive = $derived(adminSettingQuery.trim() !== '' || adminSettingChangedOnly);
	let adminSettingGroupStats = $derived.by(() => {
		const stats: Record<string, { total: number; saved: number; edited: number }> = {};
		for (const group of adminSettings) {
			let saved = 0;
			let edited = 0;
			for (const item of group.items) {
				if ((item.value ?? '') !== (item.default ?? '')) saved++;
				if ((adminSettingDraft[item.key] ?? '') !== (adminSettingOriginal[item.key] ?? '')) edited++;
			}
			stats[group.name] = { total: group.items.length, saved, edited };
		}
		return stats;
	});
	let filteredAdminFeedback = $derived(
		adminFeedback.filter(
			(f) =>
				(adminFeedbackFilter === 'all' || f.status === adminFeedbackFilter) &&
				(adminFeedbackCategoryFilter === 'all' || f.category === adminFeedbackCategoryFilter)
		)
	);
	let relayProtocol = $state('nostr');
	let relayUrl = $state('');
	let relayLabel = $state('');
	type AdminAlertLevel = 'danger' | 'warn' | 'info';
	type AdminAlert = {
		key: string;
		level: AdminAlertLevel;
		title: string;
		count: number;
		description: string;
		actionLabel: string;
		action: () => void;
	};
	let adminAlerts = $derived.by(() => {
		const ov = adminOverview;
		const alerts: AdminAlert[] = [];
		if (!ov) return alerts;
		const canDeliveries = hasAdminScope('deliveries');
		const canRegistration = hasAdminScope('registration');
		const canReports = hasAdminScope('reports');
		const canFeedback = hasAdminScope('feedback');
		if (canDeliveries && ov.dead_letters > 0) {
			alerts.push({
				key: 'dead-letters',
				level: 'danger',
				title: 'デッドレター',
				count: ov.dead_letters,
				description: '再試行が打ち切られた配信があります。内容を確認してください。',
				actionLabel: 'デッドレターを確認',
				action: () => openAdminDeliveriesView('', true)
			});
		}
		if (canDeliveries && ov.failed_deliveries > 0) {
			alerts.push({
				key: 'failed-deliveries',
				level: 'warn',
				title: '失敗した配信',
				count: ov.failed_deliveries,
				description: '配送に失敗した配信があります。',
				actionLabel: '失敗した配信を確認',
				action: () => openAdminDeliveriesView('failed', false)
			});
		}
		if (canDeliveries && ov.pending_retries > 0) {
			alerts.push({
				key: 'pending-retries',
				level: 'warn',
				title: '再試行待ちの配信',
				count: ov.pending_retries,
				description: '再試行が予定されている配信があります。',
				actionLabel: '配信ログを確認',
				action: () => openAdminDeliveriesView('', false)
			});
		}
		if (canRegistration && (ov.pending_registrations ?? 0) > 0) {
			alerts.push({
				key: 'pending-registrations',
				level: 'warn',
				title: '承認待ちの登録',
				count: ov.pending_registrations ?? 0,
				description: '承認待ちの登録申請があります。',
				actionLabel: '登録・招待を開く',
				action: () => selectAdminTab('registration')
			});
		}
		if (canReports && (ov.reports_open ?? 0) > 0) {
			alerts.push({
				key: 'reports-open',
				level: 'warn',
				title: '未対応の通報',
				count: ov.reports_open ?? 0,
				description: '確認が必要な通報があります。',
				actionLabel: '通報を確認',
				action: () => openAdminReportsView()
			});
		}
		if (canFeedback && (ov.feedback_open ?? 0) > 0) {
			alerts.push({
				key: 'feedback-open',
				level: 'info',
				title: '未対応フィードバック',
				count: ov.feedback_open ?? 0,
				description: '未対応のフィードバックがあります。',
				actionLabel: 'フィードバックを確認',
				action: () => selectAdminTab('feedback')
			});
		}
		return alerts;
	});
	let filteredAdminUsers = $derived.by(() => {
		const q = adminUserQuery.trim().toLowerCase();
		const list = adminUsers.filter((u) => {
			if (adminUserRoleFilter !== 'all' && (u.role || 'user') !== adminUserRoleFilter) {
				return false;
			}
			if (adminUserStatusFilter === 'active' && u.disabled) return false;
			if (adminUserStatusFilter === 'disabled' && !u.disabled) return false;
			if (!q) return true;
			return (
				u.display_name.toLowerCase().includes(q) ||
				u.handle.toLowerCase().includes(q) ||
				u.username.toLowerCase().includes(q)
			);
		});
		return [...list].sort((a, b) => {
			switch (adminUserSort) {
				case 'created_asc':
					return new Date(a.created_at).getTime() - new Date(b.created_at).getTime();
				case 'name':
					return (a.display_name || a.handle).localeCompare(b.display_name || b.handle, 'ja');
				case 'last_login': {
					const at = a.last_login_at ? new Date(a.last_login_at).getTime() : 0;
					const bt = b.last_login_at ? new Date(b.last_login_at).getTime() : 0;
					return bt - at;
				}
				default:
					return new Date(b.created_at).getTime() - new Date(a.created_at).getTime();
			}
		});
	});

	let composerOpen = $state(false);
	let likeBreakdownFor = $state<string | null>(null);
	let composerEmojiOpen = $state(false);
	let composerEmojiGroup = $state('faces');
	let composerCustomQuery = $state('');
	let composerCustomCategory = $state('all');
	let composerRecentEmojis = $state<string[]>([]);
	let customEmojis = $state<{ shortcode: string; url: string }[]>([]);
	let serverEmojis = $state<CustomEmojiInfo[]>([]);
	let allCustomEmojis = $derived.by(() => {
		const seen = new Set<string>();
		const out: CustomEmojiInfo[] = [];
		for (const emoji of serverEmojis) {
			if (seen.has(emoji.shortcode)) continue;
			seen.add(emoji.shortcode);
			out.push(emoji);
		}
		for (const emoji of customEmojis) {
			if (seen.has(emoji.shortcode)) continue;
			seen.add(emoji.shortcode);
			out.push(emoji);
		}
		return out;
	});
	let newCustomEmojiCode = $state('');
	let newCustomEmojiUrl = $state('');
	let composerDragOver = $state(false);
	let composerPreviewOpen = $state(false);
	let composerDraftSavedAt = $state('');
	let composerAutoSaveTimer: ReturnType<typeof setTimeout> | undefined;
	let composerDraftRestoring = false;
	let composerText = $state('');
	let composerVisibility = $state('public');
	let composerDeliveries = $state<Delivery[]>([]);
	let failedDeliveries = $derived(
		composerDeliveries.filter((delivery) => delivery.status === 'failed' || delivery.status === 'refused')
	);
	let composerAttachments = $state<Attachment[]>([]);
	let composerUploading = $state(false);
	let composerEl: HTMLTextAreaElement | undefined = $state();
	let composerPollEnabled = $state(false);
	let composerPollOptions = $state<string[]>(['', '']);
	let composerPollMultiple = $state(false);
	let composerPollDuration = $state(0);
	let composerCwEnabled = $state(false);
	let composerContentWarning = $state('');
	let quotedPost = $state<PostView | null>(null);
	let pollSelections = $state<Record<string, string[]>>({});

	// Profile editing & inline post editing
	let profileDisplayName = $state('');
	let profileBio = $state('');
	let profileLinks = $state<ProfileLink[]>([]);
	let profileAvatarUrl = $state('');
	let profileSaving = $state(false);
	let profileUploading = $state(false);
	let profileNotice = $state('');
	let deleteAccountOpen = $state(false);
	let deleteAccountPassword = $state('');
	let deleteAccountConfirm = $state('');
	let deleteAccountBusy = $state(false);
	let emailStatus = $state<AccountEmailStatus | null>(null);
	let emailInput = $state('');
	let emailCode = $state('');
	let emailBusy = $state(false);
	let emailNotice = $state('');
	let emailError = $state('');
	let emailNotifyTypes = $state<Record<string, boolean>>({});
	let emailFrequency = $state('instant');
	let emailQuietHours = $state<EmailQuietHours>({
		enabled: false,
		start: '22:00',
		end: '07:00',
		timezone_offset_minutes: 0
	});
	let emailPrefsBusy = $state(false);
	let emailTestBusy = $state(false);
	let moveTarget = $state('');
	let movePassword = $state('');
	let moveBusy = $state(false);
	let ownMedia = $state<MediaListItem[]>([]);
	let mediaStorage = $state('');
	let mediaBusy = $state(false);
	let mediaLibraryNotice = $state('');
	let editingPostId = $state<string | null>(null);
	let editText = $state('');
	let editCw = $state('');
	let editBusy = $state(false);
	let revisionPostId = $state<string | null>(null);
	let postRevisions = $state<PostRevision[]>([]);
	let revisionsLoading = $state(false);
	let revisionsError = $state('');

	let replyingTo = $state<string | null>(null);
	let replyText = $state('');
	let replyVisibility = $state('public');
	let replyCwEnabled = $state(false);
	let replyContentWarning = $state('');
	let emojiPickerFor = $state<string | null>(null);
	let lastDeliveries = $state<Delivery[]>([]);

	let clockText = $state('');
	let dateText = $state('');
	let clockTimer: ReturnType<typeof setInterval> | undefined;
	let stream: EventSource | null = null;
	let refreshTimer: ReturnType<typeof setTimeout> | undefined;

	let unreadCount = $derived(notifications.filter((n) => !n.read).length);
	let activeTimelineView = $derived(
		activeViewId ? (timelineViews.find((v) => v.id === activeViewId) ?? null) : null
	);
	let linkedNostr = $derived(me?.linked_identities.find((li) => li.protocol === 'nostr') ?? null);
	let linkedAtproto = $derived(me?.linked_identities.find((li) => li.protocol === 'atproto') ?? null);
	let atprotoLoginIdentifier = $derived(
		atprotoIdentifier.trim().replace(/^@/, '') ||
			linkedAtproto?.display_handle ||
			linkedAtproto?.identifier ||
			''
	);
	let nostrReady = $derived((nip07Available || nip46Connected || nostrSecretHex !== '') && nostrPubkey !== '');
	let destinationOptions = $derived.by(() => {
		return DESTINATION_OPTIONS.map((option) => {
			let enabled = true;
			let hint = '';
			switch (option.value) {
				case 'knotia':
					hint = 'KNOTIA に投稿します（KNP 連合を含む）';
					break;
				case 'activitypub':
					hint = 'KNOTIA アカウントの ActivityPub Actor からフォロワー・リレーへ配信します';
					break;
				case 'nostr': {
					const personal = nostrReady && !!linkedNostr;
					const bridge = !!bridgeInfo?.nostr?.configured;
					enabled = personal || bridge;
					hint = personal
						? '設定済みのあなたの Nostr 鍵で署名してリレーへ配信します'
						: bridge
							? 'インスタンスの Nostr ブリッジ鍵で署名して配信します（設定不要・本文末尾に via KNOTIA 表記）'
							: 'Nostr ブリッジが未設定です';
					break;
				}
				case 'atproto': {
					const linked = !!linkedAtproto;
					const connected = !!atprotoSession?.connected;
					enabled = linked && connected;
					hint = !linked
						? '設定 → 連携・Identity で AT Protocol Identity をリンクし、PDS セッションを作成してください（ユーザーごとの設定）'
						: !connected
							? 'AT Protocol に未ログインです。設定 → 連携・Identity → AT Protocol から Bluesky でログインしてください（セッションはサーバー再起動で消えます）'
							: `あなたの AT Protocol アカウント（${atprotoSession?.handle || atprotoSession?.did || ''}${atprotoSession?.pds ? ` @ ${atprotoSession.pds}` : ''}）で投稿します（テキスト + 画像最大4枚・300 graphemes 上限）`;
					break;
				}
				case 'concrnt':
					enabled = concrntReady && !!concrntTargetCommunity;
					hint = enabled
						? '選択中の Concrnt コミュニティへ署名付きで投稿します'
						: '設定で Concrnt キーを設定し、Concrnt ページで投稿先コミュニティを選んでください';
					break;
				case 'matrix':
					enabled = !!matrixSession && !!matrixTargetRoom;
					hint = enabled
						? 'Matrix ページで選んだルームへブラウザーから直接投稿します'
						: '設定で Matrix に接続し、Matrix ページでホーム投稿先ルームを選んでください';
					break;
			}
			return { ...option, enabled, hint };
		});
	});
	let availableDestinationValues = $derived(
		destinationOptions.filter((option) => option.enabled).map((option) => option.value)
	);
	let selectedDestinationOptions = $derived(
		destinationOptions.filter(
			(option) => option.enabled && composerDestinations.includes(option.value)
		)
	);
	let allDestinationsSelected = $derived(
		availableDestinationValues.length > 0 &&
			availableDestinationValues.every((value) => composerDestinations.includes(value))
	);
	let profileMedia = $derived(collectProfileMedia(profilePosts));
	let userProfileMedia = $derived(collectProfileMedia(userProfilePosts));
	let pendingNewCount = $derived.by(() => {
		if (!pendingTimeline) return 0;
		const seen = new Set(timeline.map((post) => post.id));
		return pendingTimeline.filter((post) => !seen.has(post.id)).length;
	});
	let composerEmojiTabs = $derived([
		...(composerRecentEmojis.length > 0 ? [{ id: 'recent', label: '最近' }] : []),
		...COMPOSER_EMOJI_GROUPS.map((group) => ({ id: group.id, label: group.label })),
		...(allCustomEmojis.length > 0 ? [{ id: 'custom', label: 'カスタム' }] : [])
	]);
	let composerEmojiList = $derived.by(() => {
		if (composerEmojiGroup === 'recent') return composerRecentEmojis;
		if (composerEmojiGroup === 'custom') return [];
		return COMPOSER_EMOJI_GROUPS.find((group) => group.id === composerEmojiGroup)?.emojis ?? [];
	});
	let composerCustomCategories = $derived.by(() => {
		const cats = new Set<string>();
		let hasUncategorized = false;
		for (const emoji of allCustomEmojis) {
			const cat = (emoji.category ?? '').trim();
			if (cat) cats.add(cat);
			else hasUncategorized = true;
		}
		const out = [{ id: 'all', label: 'すべて' }];
		for (const cat of [...cats].sort((a, b) => a.localeCompare(b))) {
			out.push({ id: cat, label: cat });
		}
		if (hasUncategorized) out.push({ id: '__none__', label: 'その他' });
		return out;
	});
	let composerCustomEmojis = $derived.by(() => {
		const activeCategory = composerCustomCategories.some((cat) => cat.id === composerCustomCategory)
			? composerCustomCategory
			: 'all';
		const q = composerCustomQuery.trim().toLowerCase();
		return allCustomEmojis.filter((emoji) => {
			const cat = (emoji.category ?? '').trim();
			if (activeCategory === '__none__') {
				if (cat) return false;
			} else if (activeCategory !== 'all' && cat !== activeCategory) {
				return false;
			}
			if (!q) return true;
			return emoji.shortcode.toLowerCase().includes(q) || cat.toLowerCase().includes(q);
		});
	});
	let composerTextStats = $derived(textStats(composerText));
	let composerLimitMessages = $derived.by(() => {
		const messages: string[] = [];
		const targets = selectedDestinationOptions.map((option) => option.value);
		if (targets.includes('atproto')) {
			if (composerTextStats.graphemes > 300 || composerTextStats.bytes > 3000) {
				messages.push(
					`AT Protocol の上限を超えています（${composerTextStats.graphemes}/300 graphemes・${composerTextStats.bytes}/3000 bytes）`
				);
			}
			if (composerAttachments.some((att) => !(att.media_type ?? '').startsWith('image/'))) {
				messages.push(
					'AT Protocol は画像（JPEG / PNG / WebP / GIF）のみ添付できます。動画・音声は AT Protocol に投稿されません。'
				);
			}
		}
		if (targets.includes('nostr') && composerTextStats.bytes > 32 * 1024) {
			messages.push(`Nostr の上限を超えています（${composerTextStats.bytes}/32768 bytes）`);
		}
		return messages;
	});
	$effect(() => {
		const available = availableDestinationValues;
		if (!destinationsLoaded) return;
		if (composerSelectAllDestinations) {
			const same =
				composerDestinations.length === available.length &&
				available.every((value) => composerDestinations.includes(value));
			if (!same) composerDestinations = [...available];
			return;
		}
		const pruned = composerDestinations.filter((value) => available.includes(value));
		if (pruned.length !== composerDestinations.length) {
			composerDestinations = pruned.length > 0 ? pruned : [...available];
		}
	});
	let headerTitle = $derived(
		view === 'home'
			? 'ホーム'
			: view === 'notifications'
				? '通知'
				: view === 'messages'
					? 'メッセージ'
					: view === 'search'
						? '検索'
							: view === 'feeds'
								? 'フィード'
								: view === 'concrnt'
									? 'Concrnt'
									: view === 'matrix'
									? 'Matrix'
									: view === 'bookmarks'
								? 'ブックマーク'
								: view === 'lists'
									? 'リスト'
									: view === 'drafts'
										? '下書き・予約'
										: view === 'crossposts' ? 'クロスポスト' : view === 'tag' ? activeTag : view === 'connections' ? 'マイ連携' : view === 'feedback'
											? 'フィードバック'
											: view === 'thread'
												? 'スレッド'
												: view === 'user'
													? 'プロフィール'
													: view === 'profile'
												? 'プロフィール'
												: view === 'updates'
													? '更新履歴'
													: view === 'admin'
														? '管理'
														: '設定'
	);
	let sidebarNavItems = $derived(
		navConfig.sidebar
			.map((id) => NAV_ITEMS.find((item) => item.id === id))
			.filter((item): item is NavItemDef => Boolean(item))
	);
	let mobileNavItems = $derived(
		navConfig.mobile
			.map((id) => NAV_ITEMS.find((item) => item.id === id))
			.filter((item): item is NavItemDef => Boolean(item))
	);
	let availableSidebarNavItems = $derived(
		NAV_ITEMS.filter((item) => !navConfig.sidebar.includes(item.id))
	);
	let availableMobileNavItems = $derived(
		NAV_ITEMS.filter((item) => !navConfig.mobile.includes(item.id))
	);
	let navListTab = $derived<'sidebar' | 'mobile'>(
		navSettingsTab === 'mobile' ? 'mobile' : 'sidebar'
	);
	let editingNavItems = $derived(
		navListTab === 'sidebar' ? sidebarNavItems : mobileNavItems
	);
	let availableEditingNavItems = $derived(
		navListTab === 'sidebar' ? availableSidebarNavItems : availableMobileNavItems
	);
	let mobileDrawerNavItems = $derived(
		navConfig.mobileHideDuplicates
			? sidebarNavItems.filter((item) => !navConfig.mobile.includes(item.id))
			: sidebarNavItems
	);
	let displayedNotifications = $derived(notifications.slice(0, 4));
	let visibleNotifications = $derived(
		notifFilter ? notifications.filter((n) => n.actor.protocol === notifFilter) : notifications
	);
	let filteredNotifications = $derived(
		visibleNotifications.filter((n) => notificationMatchesType(n, notifTypeFilter))
	);
	let groupedNotifications = $derived(groupNotifications(filteredNotifications));
	let filteredFollowListItems = $derived.by(() => {
		const q = followListQuery.trim().toLowerCase();
		if (!q) return followListItems;
		return followListItems.filter((f) => {
			const person = followPerson(f);
			return `${person.display_name ?? ''} ${person.handle ?? ''} ${person.id}`.toLowerCase().includes(q);
		});
	});
	let profileDisplayPosts = $derived.by(() => {
		const pinned = me?.pinned_post_id;
		if (!pinned) return profilePosts;
		return [...profilePosts].sort((a, b) => (a.id === pinned ? -1 : b.id === pinned ? 1 : 0));
	});

	onMount(() => {
		const savedTheme = localStorage.getItem('knotia-theme') ?? 'dark';
		applyThemeMode(savedTheme === 'light' || savedTheme === 'auto' ? savedTheme : 'dark');
		if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
			systemThemeQuery = window.matchMedia('(prefers-color-scheme: dark)');
			systemThemeQuery.addEventListener('change', handleSystemThemeChange);
		}
		applyCompact(localStorage.getItem('knotia-compact') === '1');
		const savedMotion = localStorage.getItem('knotia-motion');
		const prefersReducedMotion =
			typeof window !== 'undefined' &&
			typeof window.matchMedia === 'function' &&
			window.matchMedia('(prefers-reduced-motion: reduce)').matches;
		applyAnimations(savedMotion === null ? !prefersReducedMotion : savedMotion === '1');
		loadNavConfig();
		loadChatUnreadStore();
		const savedFilter = localStorage.getItem('knotia-timeline-filter') ?? '';
		if (FILTERS.some((f) => f.value === savedFilter)) filterProtocol = savedFilter;
		const savedAccent = localStorage.getItem('knotia-accent') ?? 'violet';
		applyAccent(ACCENT_PRESETS.some((preset) => preset.id === savedAccent) ? savedAccent : 'violet');
		const savedFontSize = localStorage.getItem('knotia-font-size') ?? 'normal';
		applyFontSize(FONT_SIZES.some((size) => size.id === savedFontSize) ? savedFontSize : 'normal');
		loadEmojiPreferences();
		void loadServerEmojis();
		window.addEventListener('scroll', handleTimelineScroll, { passive: true });
		try {
			const rawDismissed = localStorage.getItem('knotia-dismissed-announcements');
			if (rawDismissed) {
				const parsed = JSON.parse(rawDismissed);
				if (Array.isArray(parsed)) {
					dismissedAnnouncementIds = parsed.filter((v): v is string => typeof v === 'string');
				}
			}
		} catch {
			dismissedAnnouncementIds = [];
		}
		updateClock();
		clockTimer = setInterval(updateClock, 20000);
		window.addEventListener('popstate', handlePopState);
		window.addEventListener('beforeinstallprompt', handleBeforeInstallPrompt);
		window.addEventListener('appinstalled', handleAppInstalled);
		window.addEventListener('message', handleIntegrationMessage);
		void loadCaptchaConfig();
		loadConcrntIdentity();
		loadMatrixIdentity();
		loadComposerDestinationPrefs();
		void loadBridgeInfo();
		void loadAtprotoSessionStatus();
		void initNostrKey();
		void init();
	});

	onDestroy(() => {
		closeStream();
		if (systemThemeQuery) systemThemeQuery.removeEventListener('change', handleSystemThemeChange);
		if (composerAutoSaveTimer) clearTimeout(composerAutoSaveTimer);
		window.removeEventListener('popstate', handlePopState);
		window.removeEventListener('beforeinstallprompt', handleBeforeInstallPrompt);
		window.removeEventListener('appinstalled', handleAppInstalled);
		window.removeEventListener('scroll', handleTimelineScroll);
		if (timelineScrollTimer) clearTimeout(timelineScrollTimer);
		if (clockTimer) clearInterval(clockTimer);
		stopAdminAutoRefresh();
		stopLinoaPolling();
		stopZulipPolling();
		stopChatWatch();
		window.removeEventListener('message', handleIntegrationMessage);
	});

	async function loadServerEmojis() {
		try {
			const res = await api.emojis();
			serverEmojis = res.emojis ?? [];
		} catch {
			// Keep the previous catalog; rendering falls back to local emojis.
		}
	}

	function loadEmojiPreferences() {
		try {
			const rawRecent = localStorage.getItem('knotia-emoji-history');
			if (rawRecent) {
				const parsed = JSON.parse(rawRecent);
				if (Array.isArray(parsed)) {
					composerRecentEmojis = parsed.filter((item): item is string => typeof item === 'string').slice(0, 24);
				}
			}
			const rawCustom = localStorage.getItem('knotia-custom-emojis');
			if (rawCustom) {
				const parsed = JSON.parse(rawCustom);
				if (Array.isArray(parsed)) {
					customEmojis = parsed
						.filter((item) => item && typeof item.shortcode === 'string' && typeof item.url === 'string')
						.map((item) => ({ shortcode: item.shortcode, url: item.url }))
						.slice(0, 60);
				}
			}
		} catch {
			// ignore malformed local emoji preferences
		}
	}

	function saveEmojiPreferences() {
		try {
			localStorage.setItem('knotia-emoji-history', JSON.stringify(composerRecentEmojis));
			localStorage.setItem('knotia-custom-emojis', JSON.stringify(customEmojis));
		} catch {
			// ignore storage errors
		}
	}

	function addCustomEmoji() {
		const code = newCustomEmojiCode.trim().replace(/^:+|:+$/g, '');
		const url = newCustomEmojiUrl.trim();
		if (!/^[\p{L}\p{N}_+-]{1,32}$/u.test(code)) {
			error = 'カスタム絵文字のショートコードは1〜32文字の文字・数字・_・+・-で入力してください。';
			return;
		}
		if (!url || !(url.startsWith('https://') || url.startsWith('http://') || url.startsWith('/media/'))) {
			error = 'カスタム絵文字の画像 URL は http(s) または /media/ を指定してください。';
			return;
		}
		customEmojis = [...customEmojis.filter((item) => item.shortcode !== code), { shortcode: code, url }].slice(0, 60);
		newCustomEmojiCode = '';
		newCustomEmojiUrl = '';
		error = '';
		saveEmojiPreferences();
	}

	function removeCustomEmoji(shortcode: string) {
		customEmojis = customEmojis.filter((item) => item.shortcode !== shortcode);
		saveEmojiPreferences();
	}

	function handleSystemThemeChange() {
		if (themeMode === 'auto') applyThemeMode('auto');
	}

	function applyThemeMode(mode: 'dark' | 'light' | 'auto') {
		themeMode = mode;
		const prefersDark =
			typeof window !== 'undefined' &&
			typeof window.matchMedia === 'function' &&
			window.matchMedia('(prefers-color-scheme: dark)').matches;
		const actual: 'dark' | 'light' = mode === 'auto' ? (prefersDark ? 'dark' : 'light') : mode;
		theme = actual;
		document.documentElement.dataset.theme = actual;
		document.documentElement.dataset.themeMode = mode;
		try {
			localStorage.setItem('knotia-theme', mode);
		} catch {
			// ignore storage errors
		}
	}

	function applyTheme(t: 'dark' | 'light') {
		applyThemeMode(t);
	}

	function applyCompact(enabled: boolean) {
		compactMode = enabled;
		document.documentElement.dataset.density = enabled ? 'compact' : 'comfortable';
		try {
			localStorage.setItem('knotia-compact', enabled ? '1' : '0');
		} catch {
			// ignore storage errors
		}
	}

	function applyAnimations(enabled: boolean) {
		animationsEnabled = enabled;
		document.documentElement.dataset.motion = enabled ? 'on' : 'off';
		try {
			localStorage.setItem('knotia-motion', enabled ? '1' : '0');
		} catch {
			// ignore storage errors
		}
	}

	function hexToRgba(hex: string, alpha: number): string {
		const clean = hex.replace('#', '');
		const value = clean.length === 3
			? clean.split('').map((ch) => ch + ch).join('')
			: clean.padEnd(6, '0').slice(0, 6);
		const r = parseInt(value.slice(0, 2), 16);
		const g = parseInt(value.slice(2, 4), 16);
		const b = parseInt(value.slice(4, 6), 16);
		return `rgba(${r}, ${g}, ${b}, ${alpha})`;
	}

	function applyAccent(id: string) {
		const preset = ACCENT_PRESETS.find((item) => item.id === id) ?? ACCENT_PRESETS[0];
		accentPreset = preset.id;
		const root = document.documentElement;
		root.style.setProperty('--accent', preset.accent);
		root.style.setProperty('--accent-2', preset.accent2);
		root.style.setProperty('--accent-soft', hexToRgba(preset.accent, 0.16));
		root.style.setProperty('--cover', `linear-gradient(135deg, ${preset.accent} 0%, ${preset.accent2} 60%, ${preset.accent2} 100%)`);
		try {
			localStorage.setItem('knotia-accent', preset.id);
		} catch {
			// ignore storage errors
		}
	}

	function applyFontSize(id: string) {
		const choice = FONT_SIZES.find((item) => item.id === id) ?? FONT_SIZES[1];
		fontSizeChoice = choice.id;
		document.documentElement.style.setProperty('--font-scale', choice.scale);
		document.documentElement.dataset.fontSize = choice.id;
		try {
			localStorage.setItem('knotia-font-size', choice.id);
		} catch {
			// ignore storage errors
		}
	}

	function textStats(text: string): { chars: number; graphemes: number; bytes: number } {
		let graphemes = Array.from(text).length;
		try {
			const Segmenter = (Intl as unknown as {
				Segmenter?: new (locales?: string, options?: { granularity: string }) => {
					segment: (input: string) => Iterable<{ segment: string }>;
				};
			}).Segmenter;
			if (Segmenter) {
				graphemes = Array.from(new Segmenter('ja', { granularity: 'grapheme' }).segment(text)).length;
			}
		} catch {
			// fallback to code points
		}
		const bytes = typeof TextEncoder !== 'undefined' ? new TextEncoder().encode(text).length : text.length;
		return { chars: text.length, graphemes, bytes };
	}

	function handleBeforeInstallPrompt(event: Event) {
		event.preventDefault();
		installPrompt = event as BeforeInstallPromptEvent;
	}

	function handleAppInstalled() {
		installPrompt = null;
		notice = 'KNOTIA をアプリとして追加しました';
	}

	async function installPwa() {
		const prompt = installPrompt;
		if (!prompt) return;
		try {
			await prompt.prompt();
			const choice = await prompt.userChoice;
			installPrompt = null;
			if (choice?.outcome === 'accepted') notice = 'KNOTIA をアプリとして追加しました';
		} catch (e) {
			error = e instanceof Error ? e.message : 'アプリのインストールを開始できませんでした';
		}
	}

	function openMobileMenuView(target: Parameters<typeof switchView>[0]) {
		mobileMenuOpen = false;
		void switchView(target);
	}

	function toggleTheme() {
		applyThemeMode(theme === 'dark' ? 'light' : 'dark');
	}

	// ---- Navigation customisation ----

	function cloneNavConfig(): NavConfig {
		return {
			sidebar: [...DEFAULT_NAV_CONFIG.sidebar],
			mobile: [...DEFAULT_NAV_CONFIG.mobile],
			mobileHideDuplicates: DEFAULT_NAV_CONFIG.mobileHideDuplicates,
			sidebarDisplay: DEFAULT_NAV_CONFIG.sidebarDisplay,
			chatServices: [...DEFAULT_NAV_CONFIG.chatServices]
		};
	}

	function sanitizeNavList(value: unknown, fallback: NavItemId[]): NavItemId[] {
		const valid = new Set<NavItemId>(NAV_ITEMS.map((item) => item.id));
		if (!Array.isArray(value)) return [...fallback];
		const result: NavItemId[] = [];
		for (const rawItem of value) {
			if (typeof rawItem !== 'string') continue;
			const id = rawItem as NavItemId;
			if (!valid.has(id) || result.includes(id)) continue;
			result.push(id);
		}
		return result;
	}

	function sanitizeChatServices(value: unknown): ChatServiceId[] {
		if (Array.isArray(value)) {
			const enabled = new Set(value.filter((item): item is string => typeof item === 'string'));
			const filtered = CHAT_SERVICES.map((service) => service.id).filter((id) => enabled.has(id));
			if (filtered.length > 0) return filtered;
		}
		return [...DEFAULT_CHAT_SERVICES];
	}

	function loadNavConfig() {
		if (typeof localStorage === 'undefined') return;
		const updatesMigrationDone = localStorage.getItem(NAV_UPDATES_MIGRATION_KEY) === '1';
		try {
			const rawValue = localStorage.getItem(NAV_CONFIG_STORAGE_KEY);
			if (!rawValue) {
				if (!updatesMigrationDone) localStorage.setItem(NAV_UPDATES_MIGRATION_KEY, '1');
				return;
			}
			const parsed = JSON.parse(rawValue) as Partial<NavConfig> | null;
			if (!parsed || typeof parsed !== 'object') return;
			const displayRaw = parsed.sidebarDisplay;
			const sidebarDisplay: SidebarDisplayMode =
				displayRaw === 'icon' || displayRaw === 'text' ? displayRaw : 'both';
			let sidebar = sanitizeNavList(parsed.sidebar, DEFAULT_NAV_CONFIG.sidebar);
			let migratedUpdates = false;
			// v0.8.54: 更新履歴 is no longer part of the default sidebar. Existing
			// saved configs are migrated once; users can re-add it from navigation settings.
			if (!updatesMigrationDone) {
				const filtered = sidebar.filter((id) => id !== 'updates');
				if (filtered.length !== sidebar.length) {
					sidebar = filtered;
					migratedUpdates = true;
				}
			}
			navConfig = {
				sidebar,
				mobile: sanitizeNavList(parsed.mobile, DEFAULT_NAV_CONFIG.mobile).slice(0, MOBILE_NAV_LIMIT),
				mobileHideDuplicates: parsed.mobileHideDuplicates === true,
				sidebarDisplay,
				chatServices: sanitizeChatServices(parsed.chatServices)
			};
			if (!updatesMigrationDone) localStorage.setItem(NAV_UPDATES_MIGRATION_KEY, '1');
			if (migratedUpdates) saveNavConfig();
			if (!navConfig.chatServices.includes(chatSource)) {
				chatSource = navConfig.chatServices[0] ?? 'local';
			}
		} catch {
			// ignore malformed navigation preferences
		}
	}

	function saveNavConfig() {
		if (typeof localStorage === 'undefined') return;
		try {
			localStorage.setItem(NAV_CONFIG_STORAGE_KEY, JSON.stringify(navConfig));
		} catch {
			// ignore storage errors
		}
	}

	function navItemActive(id: NavItemId): boolean {
		return view === id;
	}

	function navItemBadge(id: NavItemId): number {
		if (id === 'notifications') return unreadCount;
		if (id === 'messages') return dmUnreadCount + chatUnreadTotal;
		if (id === 'drafts') return drafts.length;
		return 0;
	}

	function openNavItem(id: NavItemId) {
		mobileMenuOpen = false;
		if (id === 'updates') {
			openUpdates();
			return;
		}
		void switchView(id);
	}

	function setNavSettingsTab(tab: 'sidebar' | 'mobile' | 'services') {
		navSettingsTab = tab;
		navAddOpen = false;
		navSettingsNotice = '';
	}

	function updateNavList(list: 'sidebar' | 'mobile', items: NavItemId[]) {
		navConfig = { ...navConfig, [list]: items };
		saveNavConfig();
	}

	function moveNavItem(list: 'sidebar' | 'mobile', id: NavItemId, direction: -1 | 1) {
		const items = [...navConfig[list]];
		const index = items.indexOf(id);
		const target = index + direction;
		if (index < 0 || target < 0 || target >= items.length) return;
		[items[index], items[target]] = [items[target], items[index]];
		updateNavList(list, items);
		navSettingsNotice = '';
	}

	function removeNavItem(list: 'sidebar' | 'mobile', id: NavItemId) {
		updateNavList(list, navConfig[list].filter((item) => item !== id));
		navSettingsNotice = '';
	}

	function addNavItem(list: 'sidebar' | 'mobile', id: NavItemId) {
		if (navConfig[list].includes(id)) return;
		if (list === 'mobile' && navConfig.mobile.length >= MOBILE_NAV_LIMIT) {
			navSettingsNotice = `モバイルナビゲーションに表示できる項目は最大 ${MOBILE_NAV_LIMIT} 件です。`;
			return;
		}
		updateNavList(list, [...navConfig[list], id]);
		navSettingsNotice = '';
	}

	function setMobileHideDuplicates(enabled: boolean) {
		navConfig = { ...navConfig, mobileHideDuplicates: enabled };
		saveNavConfig();
	}

	function setSidebarDisplayMode(mode: SidebarDisplayMode) {
		if (navConfig.sidebarDisplay === mode) return;
		navConfig = { ...navConfig, sidebarDisplay: mode };
		saveNavConfig();
		navSettingsNotice = '';
	}

	function chatServiceEnabled(id: ChatServiceId): boolean {
		return navConfig.chatServices.includes(id);
	}

	function ensureChatServiceVisible(id: ChatServiceId) {
		if (navConfig.chatServices.includes(id)) return;
		navConfig = {
			...navConfig,
			chatServices: CHAT_SERVICES.map((service) => service.id).filter(
				(sid) => sid === id || navConfig.chatServices.includes(sid)
			)
		};
		saveNavConfig();
	}

	function toggleChatService(id: ChatServiceId) {
		const label = CHAT_SERVICES.find((service) => service.id === id)?.label ?? id;
		const enabled = chatServiceEnabled(id);
		if (enabled && navConfig.chatServices.length <= 1) {
			navSettingsNotice = 'メッセージサービスは少なくとも1つ表示してください。';
			return;
		}
		const nextIds: ChatServiceId[] = enabled
			? navConfig.chatServices.filter((sid) => sid !== id)
			: CHAT_SERVICES.map((service) => service.id).filter(
					(sid) => sid === id || navConfig.chatServices.includes(sid)
				);
		navConfig = { ...navConfig, chatServices: nextIds };
		saveNavConfig();
		if (enabled && (id === 'linoa' || id === 'fluxer' || id === 'zulip')) {
			clearChatUnreadForProvider(id);
		}
		navSettingsNotice = enabled
			? label + ' をサービスレールから非表示にしました。'
			: label + ' をサービスレールに表示しました。';
		if (enabled && chatSource === id) {
			const fallback = nextIds[0] ?? 'local';
			if (view === 'messages') selectChatSource(fallback);
			else chatSource = fallback;
		}
	}

	function resetNavConfig() {
		navConfig = cloneNavConfig();
		saveNavConfig();
		navAddOpen = false;
		navSettingsNotice = 'ナビゲーションを初期設定に戻しました。';
	}

	function onNavDragStart(event: DragEvent, list: 'sidebar' | 'mobile', id: NavItemId) {
		navDrag = { list, id };
		if (event.dataTransfer) {
			event.dataTransfer.effectAllowed = 'move';
			event.dataTransfer.setData('text/plain', id);
		}
	}

	function onNavDrop(event: DragEvent, list: 'sidebar' | 'mobile', targetId: NavItemId) {
		event.preventDefault();
		const dragged = navDrag;
		navDrag = null;
		if (!dragged || dragged.list !== list || dragged.id === targetId) return;
		const items = [...navConfig[list]];
		const from = items.indexOf(dragged.id);
		const to = items.indexOf(targetId);
		if (from < 0 || to < 0) return;
		const [moved] = items.splice(from, 1);
		items.splice(to, 0, moved);
		updateNavList(list, items);
		navSettingsNotice = '';
	}

	function onNavDragEnd() {
		navDrag = null;
	}

	function updateClock() {
		const now = new Date();
		clockText = now.toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit' });
		dateText = now.toLocaleDateString('ja-JP', { month: 'long', day: 'numeric', weekday: 'long' });
	}

	// ---- Nostr client-side signing ----

	function hexToBytes(hex: string): Uint8Array {
		const out = new Uint8Array(hex.length / 2);
		for (let i = 0; i < out.length; i++) out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
		return out;
	}

	function bytesToHex(bytes: Uint8Array): string {
		return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
	}

	function normalizeNsecInput(input: string): string | null {
		const s = input.trim();
		if (!s) return null;
		if (s.startsWith('nsec1')) {
			try {
				const decoded = nip19.decode(s);
				if (decoded.type === 'nsec') {
					const data = decoded.data as unknown;
					return typeof data === 'string' ? data : bytesToHex(data as Uint8Array);
				}
			} catch {
				return null;
			}
		}
		if (/^[0-9a-fA-F]{64}$/.test(s)) return s.toLowerCase();
		return null;
	}

	function randomHex(bytes = 16): string {
		const arr = new Uint8Array(bytes);
		crypto.getRandomValues(arr);
		return bytesToHex(arr);
	}

	function npubToHex(identifier: string): string {
		const id = identifier.trim().replace(/^nostr:/, '');
		if (/^[0-9a-fA-F]{64}$/.test(id)) return id.toLowerCase();
		try {
			const decoded = nip19.decode(id);
			if (decoded.type === 'npub' && typeof decoded.data === 'string') return decoded.data.toLowerCase();
		} catch {
			return '';
		}
		return '';
	}

	function nip07(): Nip07Provider | undefined {
		return (window as unknown as { nostr?: Nip07Provider }).nostr;
	}

	async function initNostrKey() {
		if (typeof window === 'undefined') return;
		const provider = nip07();
		if (provider?.getPublicKey) {
			try {
				const pk = await provider.getPublicKey();
				if (pk) {
					nip07Available = true;
					nostrPubkey = pk;
					nostrStatus = 'NIP-07 拡張機能の鍵を使用します';
				}
			} catch {
				// permission not granted yet
			}
		}
		const saved = localStorage.getItem(NOSTR_KEY_STORAGE);
		if (saved) {
			const hex = normalizeNsecInput(saved);
			if (hex) {
				try {
					nostrSecretHex = hex;
					if (!nip07Available) {
						nostrPubkey = getPublicKey(hexToBytes(hex));
						nostrStatus = 'ブラウザーに保存された鍵を使用します';
					}
				} catch {
					nostrSecretHex = '';
				}
			}
		}
		const savedBunker = localStorage.getItem(NOSTR_BUNKER_STORAGE);
		if (savedBunker) {
			bunkerInput = savedBunker;
			if (!nip07Available) await connectNip46(savedBunker, true);
		}
	}

	async function connectNip46(input: string, silent = false) {
		const raw = input.trim();
		if (!raw) return;
		nip46Busy = true;
		if (!silent) {
			error = '';
			notice = '';
		}
		try {
			let clientHex = localStorage.getItem(NOSTR_CLIENT_KEY_STORAGE);
			if (!clientHex || !/^[0-9a-f]{64}$/.test(clientHex)) {
				clientHex = bytesToHex(generateSecretKey());
				localStorage.setItem(NOSTR_CLIENT_KEY_STORAGE, clientHex);
			}
			const bp = await parseBunkerInput(raw);
			if (!bp) throw new Error('bunker:// URL（または NIP-05）を解釈できませんでした');
			const pool = new SimplePool();
			const signer = BunkerSigner.fromBunker(hexToBytes(clientHex), bp, {
				pool,
				onauth: (url: string) => {
					nostrStatus = 'リモートサイナーの認証が必要です';
					window.open(url, '_blank', 'noopener');
				}
			});
			await signer.connect({ name: 'KNOTIA', url: window.location.origin });
			const pk = await signer.getPublicKey();
			bunkerSigner = signer;
			nip46Connected = true;
			nostrPubkey = pk;
			nostrNsecInput = '';
			localStorage.setItem(NOSTR_BUNKER_STORAGE, raw);
			nostrStatus = 'NIP-46 リモートサイナーに接続しました';
			if (!silent) notice = 'NIP-46 リモートサイナーに接続しました';
		} catch (e) {
			bunkerSigner = null;
			nip46Connected = false;
			if (!silent) error = describeError(e);
		} finally {
			nip46Busy = false;
		}
	}

	function disconnectNip46() {
		if (bunkerSigner) {
			void bunkerSigner.close().catch(() => {});
		}
		bunkerSigner = null;
		nip46Connected = false;
		localStorage.removeItem(NOSTR_BUNKER_STORAGE);
		if (!nip07Available && !nostrSecretHex) nostrPubkey = '';
		nostrStatus = '';
	}

	function saveLocalNostrKey(input: string): boolean {
		const hex = normalizeNsecInput(input);
		if (!hex) return false;
		try {
			const pk = getPublicKey(hexToBytes(hex));
			nostrSecretHex = hex;
			nostrPubkey = pk;
			localStorage.setItem(NOSTR_KEY_STORAGE, input.trim().startsWith('nsec1') ? input.trim() : hex);
			nostrNsecInput = '';
			nostrBackup = '';
			return true;
		} catch {
			return false;
		}
	}

	function generateNostrKey() {
		const sk = generateSecretKey();
		const hex = bytesToHex(sk);
		nostrSecretHex = hex;
		nostrPubkey = getPublicKey(sk);
		localStorage.setItem(NOSTR_KEY_STORAGE, hex);
		nostrBackup = nip19.nsecEncode(sk);
		nostrNsecInput = '';
		nostrStatus = '新しい鍵を生成しました。nsec を安全な場所にバックアップしてください（サーバーには送信されません）。';
	}

	function clearLocalNostrKey() {
		nostrSecretHex = '';
		nostrBackup = '';
		localStorage.removeItem(NOSTR_KEY_STORAGE);
		if (!nip07Available) nostrPubkey = '';
		nostrStatus = '';
	}

	async function signNostrEvent(kind: number, content: string, tags: string[][] = []): Promise<NostrSignedEvent | null> {
		const unsigned = { kind, created_at: Math.floor(Date.now() / 1000), tags, content };
		const provider = nip07();
		if (nip07Available && provider?.signEvent) {
			try {
				return await provider.signEvent(unsigned);
			} catch {
				throw new Error('NIP-07 での署名がキャンセルされました');
			}
		}
		if (bunkerSigner && nip46Connected) {
			return (await bunkerSigner.signEvent(unsigned)) as unknown as NostrSignedEvent;
		}
		if (nostrSecretHex) {
			return finalizeEvent(unsigned, hexToBytes(nostrSecretHex)) as unknown as NostrSignedEvent;
		}
		return null;
	}

	async function linkNostrIdentity() {
		if (!me || nostrBusy) return;
		nostrBusy = true;
		error = '';
		notice = '';
		try {
			if (!nip07Available && nostrNsecInput.trim()) {
				if (!saveLocalNostrKey(nostrNsecInput)) {
					error = 'nsec（または64桁hex）を正しく入力してください。';
					return;
				}
			}
			let pub = nostrPubkey;
			if (nip07Available && nip07()?.getPublicKey) {
				pub = await nip07()!.getPublicKey!();
				nostrPubkey = pub;
			}
			if (!pub) {
				error = 'Nostr の鍵を設定するか、NIP-07 拡張機能を有効にしてください。';
				return;
			}
			const challenge = 'knotia-verify-' + randomHex(16);
			const ev = await signNostrEvent(22242, challenge, [['relay', 'wss://relay.damus.io']]);
			if (!ev) {
				error = 'Nostr イベントに署名できませんでした。';
				return;
			}
			const npub = nip19.npubEncode(pub);
			await api.linkIdentity(me.id, {
				protocol: 'nostr',
				identifier: npub,
				proof: { method: 'nostr-signature', challenge, signature: JSON.stringify(ev) }
			});
			me = await api.me();
			nostrStatus = 'Nostr Identity をリンクしました';
			notice = 'Nostr Identity をリンクしました';
		} catch (e) {
			error = describeError(e);
		} finally {
			nostrBusy = false;
		}
	}

	async function linkAtprotoIdentity() {
		if (!me || atprotoBusy) return;
		const identifier = atprotoIdentifier.trim().replace(/^@/, '');
		if (!identifier) {
			error = 'ハンドル（例: alice.bsky.social）または DID を入力してください。';
			return;
		}
		atprotoBusy = true;
		error = '';
		notice = '';
		try {
			await api.linkIdentity(me.id, {
				protocol: 'atproto',
				identifier,
				proof: { method: 'atproto-did' }
			});
			me = await api.me();
			atprotoStatus = 'AT Protocol Identity を検証してリンクしました';
		} catch (e) {
			error = describeError(e);
		} finally {
			atprotoBusy = false;
		}
	}

	async function createAtprotoSession() {
		if (!me || atprotoBusy) return;
		const identifier = atprotoLoginIdentifier;
		if (!identifier || !atprotoPassword) {
			error = 'Bluesky のハンドル（または DID）とアプリパスワードを入力してください。';
			return;
		}
		atprotoBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.createATProtoSession(identifier, atprotoPassword);
			atprotoPassword = '';
			atprotoIdentifier = res.handle || identifier;
			atprotoStatus = `PDS セッションを作成しました: ${res.handle} (${res.pds})`;
			notice = 'AT Protocol にログインしました（Identity を自動リンク・トークンはサーバーメモリ内のみ）';
			await loadAtprotoSessionStatus();
			try {
				me = await api.me();
			} catch {
				// ignore profile refresh failure
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			atprotoBusy = false;
		}
	}

	async function startAtprotoOAuth() {
		if (!me || atprotoBusy) return;
		const identifier = atprotoLoginIdentifier;
		if (!identifier) {
			error = 'Bluesky のハンドル（例: alice.bsky.social）または DID を入力してください。';
			return;
		}
		atprotoBusy = true;
		error = '';
		notice = '';
		atprotoStatus = 'Bluesky のログイン画面へ移動しています…';
		try {
			const res = await api.startATProtoOAuth(identifier);
			window.location.assign(res.authorize_url);
		} catch (e) {
			atprotoStatus = '';
			atprotoBusy = false;
			error = describeError(e);
		}
	}

	async function logoutAtprotoSession() {
		if (!me || atprotoBusy) return;
		if (!window.confirm('AT Protocol のログインセッションを切断しますか？')) return;
		atprotoBusy = true;
		error = '';
		notice = '';
		try {
			await api.deleteATProtoSession();
			atprotoSession = {
				connected: false,
				oauth_available: atprotoSession?.oauth_available ?? false
			};
			atprotoStatus = 'AT Protocol のセッションを切断しました';
			notice = 'AT Protocol のセッションを切断しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			atprotoBusy = false;
		}
	}

	async function mirrorToNostr(
		content: string,
		target?: PostView,
		contentWarning?: string
	): Promise<{ message: string; eventId: string; pubkey: string } | null> {
		if (!me || !nostrReady || !linkedNostr || !nostrPubkey) return null;
		const linkedPub = npubToHex(linkedNostr.identifier);
		if (!linkedPub || linkedPub !== nostrPubkey.toLowerCase()) return null;
		const tags: string[][] = [];
		if (contentWarning) tags.push(['content-warning', contentWarning]);
		for (const m of content.matchAll(/#([\p{L}\p{N}_]+)/gu)) tags.push(['t', m[1].toLowerCase()]);
		if (target && target.source.protocol === 'nostr' && target.source.source_object_id) {
			tags.push(['e', target.source.source_object_id, '', 'reply']);
			tags.push(['p', target.author.id]);
		}
		const ev = await signNostrEvent(1, content, tags);
		if (!ev) return null;
		const res = await api.publishNostrEvent(ev as unknown as Record<string, unknown>);
		return {
			message: `Nostr: ${res.accepted_relays}/${res.total_relays} リレーに配信しました`,
			eventId: res.event_id,
			pubkey: res.pubkey || nostrPubkey.toLowerCase()
		};
	}

	async function registerCrosspostForPost(
		postId: string,
		protocol: 'nostr' | 'concrnt' | 'matrix',
		remoteId: string,
		target: string
	): Promise<string> {
		if (!remoteId) return '';
		try {
			if (postId) {
				await api.registerCrosspost(postId, { protocol, remote_id: remoteId, target });
			} else {
				await api.registerStandaloneCrosspost({ protocol, remote_id: remoteId, target });
			}
			return '';
		} catch (e) {
			return `（削除連携の登録に失敗: ${describeError(e)}）`;
		}
	}

	async function loadCrossposts() {
		if (!me) return;
		crosspostsLoading = true;
		error = '';
		try {
			const res = await api.crossposts();
			crossposts = res.crossposts ?? [];
		} catch (e) {
			crossposts = [];
			error = describeError(e);
		} finally {
			crosspostsLoading = false;
		}
	}

	async function openCrosspostPost(cp: CrosspostInfo) {
		if (!cp.post_id) return;
		try {
			const post = await api.post(cp.post_id);
			await openThread(post);
		} catch (e) {
			error = describeError(e);
		}
	}

	function crosspostLabel(cp: CrosspostInfo): string {
		if (cp.protocol === 'nostr') {
			return cp.target?.startsWith('bridge:') ? 'Nostr（ブリッジ）' : 'Nostr';
		}
		return protocolLabel(cp.protocol);
	}

	async function deleteCrosspostEntry(cp: CrosspostInfo) {
		if (!me || crosspostBusyId) return;
		const label = crosspostLabel(cp);
		const message = `${label} のクロスポストを削除しますか？\n${cp.remote_id}${cp.post_id ? '\n（元の KNOTIA 投稿は残ります）' : ''}`;
		if (!window.confirm(message)) return;
		crosspostBusyId = cp.id;
		error = '';
		try {
			if (cp.server_delete) {
				await api.deleteCrosspostRemote(cp.id);
			} else if (cp.protocol === 'nostr') {
				await deleteNostrCrosspost(cp.remote_id, cp.target ?? '');
				await api.deleteCrosspostEntry(cp.id);
			} else if (cp.protocol === 'concrnt') {
				await commitConcrntDelete(cp.remote_id);
				await api.deleteCrosspostEntry(cp.id);
			} else if (cp.protocol === 'matrix') {
				if (!matrixSession) {
					throw new Error('Matrix に接続されていません。設定 → 連携・Identity → Matrix で接続してください。');
				}
				const roomId = cp.target || '';
				if (!roomId) throw new Error('Matrix の対象ルームが記録されていません。');
				const client = new MatrixClient(matrixSession);
				await client.redactEvent(roomId, cp.remote_id);
				await api.deleteCrosspostEntry(cp.id);
			} else {
				throw new Error('このプロトコルのクロスポスト削除には対応していません。');
			}
			crossposts = crossposts.filter((item) => item.id !== cp.id);
		} catch (e) {
			error = describeError(e);
		} finally {
			crosspostBusyId = null;
		}
	}

	async function deleteNostrCrosspost(eventId: string, target: string): Promise<string> {
		if (!nostrReady || !nostrPubkey) throw new Error('Nostr 署名鍵が設定されていません');
		const expected = target.startsWith('personal:') ? target.slice('personal:'.length) : target;
		if (expected && expected.toLowerCase() !== nostrPubkey.toLowerCase()) {
			throw new Error('投稿時と同じ Nostr 署名鍵がこのブラウザーにありません');
		}
		const signed = await signNostrEvent(5, 'deleted from KNOTIA', [
			['e', eventId],
			['k', '1']
		]);
		if (!signed) throw new Error('Nostr 削除イベントに署名できませんでした');
		const res = await api.publishNostrEvent(signed as unknown as Record<string, unknown>);
		return `NIP-09 削除要求を配信 (${res.accepted_relays}/${res.total_relays} リレー)`;
	}

	// ---- Passkeys (WebAuthn) ----

	function base64urlToBytes(value: string): Uint8Array {
		const pad = '='.repeat((4 - (value.length % 4)) % 4);
		const base64 = (value + pad).replace(/-/g, '+').replace(/_/g, '/');
		const raw = atob(base64);
		const out = new Uint8Array(raw.length);
		for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
		return out;
	}

	function bytesToBase64url(value: ArrayBuffer | Uint8Array): string {
		const arr = value instanceof Uint8Array ? value : new Uint8Array(value);
		let binary = '';
		for (let i = 0; i < arr.length; i++) binary += String.fromCharCode(arr[i]);
		return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
	}

	// eslint-disable-next-line @typescript-eslint/no-explicit-any
	function decodeCreationOptions(options: any): PublicKeyCredentialCreationOptions {
		const pk = options.publicKey;
		return {
			...pk,
			challenge: base64urlToBytes(pk.challenge),
			user: { ...pk.user, id: base64urlToBytes(pk.user.id) },
			excludeCredentials: (pk.excludeCredentials ?? []).map((c: any) => ({ ...c, id: base64urlToBytes(c.id) }))
		};
	}

	// eslint-disable-next-line @typescript-eslint/no-explicit-any
	function decodeRequestOptions(options: any): PublicKeyCredentialRequestOptions {
		const pk = options.publicKey;
		return {
			...pk,
			challenge: base64urlToBytes(pk.challenge),
			allowCredentials: (pk.allowCredentials ?? []).map((c: any) => ({ ...c, id: base64urlToBytes(c.id) }))
		};
	}

	// eslint-disable-next-line @typescript-eslint/no-explicit-any
	function credentialToJSON(cred: any): Record<string, unknown> {
		if (typeof cred.toJSON === 'function') return cred.toJSON();
		const response = cred.response;
		const out: Record<string, unknown> = {
			id: cred.id,
			rawId: bytesToBase64url(cred.rawId),
			type: cred.type,
			clientExtensionResults: cred.getClientExtensionResults?.() ?? {}
		};
		if (response.attestationObject) {
			const resp: Record<string, unknown> = {
				clientDataJSON: bytesToBase64url(response.clientDataJSON),
				attestationObject: bytesToBase64url(response.attestationObject)
			};
			if (typeof response.getTransports === 'function') resp.transports = response.getTransports();
			out.response = resp;
		} else {
			out.response = {
				clientDataJSON: bytesToBase64url(response.clientDataJSON),
				authenticatorData: bytesToBase64url(response.authenticatorData),
				signature: bytesToBase64url(response.signature),
				userHandle: response.userHandle ? bytesToBase64url(response.userHandle) : null
			};
		}
		return out;
	}

	async function loginWithPasskey() {
		if (authBusy) return;
		error = '';
		notice = '';
		const username = authUsername.trim();
		if (!username) {
			error = 'パスキーログインにはユーザー名を入力してください。';
			return;
		}
		const needsCaptcha = captchaConfig.enabled;
		if (needsCaptcha && !captchaToken) {
			error = 'CAPTCHA 認証を完了してください。';
			return;
		}
		authBusy = true;
		try {
			if (!window.PublicKeyCredential || !navigator.credentials) {
				throw new Error('このブラウザーはパスキーに対応していません。');
			}
			const begin = await api.passkeyLoginBegin(username);
			const publicKey = decodeRequestOptions(begin.options);
			const cred = await navigator.credentials.get({ publicKey });
			if (!cred) throw new Error('パスキー認証がキャンセルされました。');
			const res = await api.passkeyLoginFinish(
				begin.state,
				credentialToJSON(cred),
				needsCaptcha ? captchaToken : undefined
			);
			await completeAuthentication(res.account);
		} catch (e) {
			error = describeError(e);
			if (needsCaptcha) resetCaptchaChallenge();
		} finally {
			authBusy = false;
		}
	}

	async function submitTwoFactor() {
		if (authBusy || !twoFactorChallenge) return;
		error = '';
		authNotice = '';
		const code = twoFactorCode.trim();
		if (!code) {
			error = '認証コードまたはリカバリーコードを入力してください。';
			return;
		}
		authBusy = true;
		try {
			const res = await api.loginTwoFactor(twoFactorChallenge.token, code);
			twoFactorChallenge = null;
			twoFactorCode = '';
			if (res.used_recovery_code) {
				notice = `リカバリーコードを使用しました（残り ${res.recovery_codes_remaining ?? 0} 件）`;
			}
			await completeAuthentication(res.account);
		} catch (e) {
			error = describeError(e);
		} finally {
			authBusy = false;
		}
	}

	function cancelTwoFactor() {
		twoFactorChallenge = null;
		twoFactorCode = '';
		resetCaptchaChallenge();
		error = '';
		authNotice = '';
	}

	async function loadTwoFactorStatus() {
		try {
			twoFactorStatus = await api.twoFactorStatus();
		} catch {
			twoFactorStatus = null;
		}
	}

	async function copyTwoFactorText(value: string, message: string) {
		try {
			await navigator.clipboard.writeText(value);
			twoFactorNotice = message;
		} catch {
			error = 'クリップボードにコピーできませんでした';
		}
	}

	async function startTwoFactorSetup() {
		if (twoFactorSetupBusy) return;
		twoFactorSetupBusy = true;
		error = '';
		twoFactorNotice = '';
		try {
			twoFactorSetupData = await api.twoFactorSetup();
			twoFactorSetupCode = '';
			twoFactorRecoveryCodes = [];
		} catch (e) {
			error = describeError(e);
		} finally {
			twoFactorSetupBusy = false;
		}
	}

	async function confirmTwoFactorSetup() {
		if (twoFactorSetupBusy) return;
		const code = twoFactorSetupCode.trim();
		if (!code) return;
		twoFactorSetupBusy = true;
		error = '';
		twoFactorNotice = '';
		try {
			const res = await api.twoFactorConfirm(code);
			twoFactorRecoveryCodes = res.recovery_codes ?? [];
			twoFactorSetupData = null;
			twoFactorSetupCode = '';
			twoFactorNotice = '2段階認証を有効にしました。リカバリーコードを安全な場所に保管してください。';
			await loadTwoFactorStatus();
		} catch (e) {
			error = describeError(e);
		} finally {
			twoFactorSetupBusy = false;
		}
	}

	async function disableTwoFactor() {
		if (twoFactorDisableBusy) return;
		twoFactorDisableBusy = true;
		error = '';
		twoFactorNotice = '';
		try {
			await api.twoFactorDisable(twoFactorDisablePassword, twoFactorDisableCode.trim());
			twoFactorDisablePassword = '';
			twoFactorDisableCode = '';
			twoFactorRecoveryCodes = [];
			twoFactorSetupData = null;
			twoFactorNotice = '2段階認証を無効にしました';
			await loadTwoFactorStatus();
		} catch (e) {
			error = describeError(e);
		} finally {
			twoFactorDisableBusy = false;
		}
	}

	async function regenerateRecoveryCodes() {
		if (twoFactorRegenBusy) return;
		const password = twoFactorRegenPassword;
		const code = twoFactorRegenCode.trim();
		if (!password || !code) {
			error = 'パスワードと認証コードを入力してください。';
			return;
		}
		twoFactorRegenBusy = true;
		error = '';
		twoFactorNotice = '';
		try {
			const res = await api.twoFactorRegenerateRecoveryCodes(password, code);
			twoFactorRecoveryCodes = res.recovery_codes ?? [];
			twoFactorRegenOpen = false;
			twoFactorRegenPassword = '';
			twoFactorRegenCode = '';
			twoFactorNotice = 'リカバリーコードを再発行しました。以前のコードは無効になりました。';
			await loadTwoFactorStatus();
		} catch (e) {
			error = describeError(e);
		} finally {
			twoFactorRegenBusy = false;
		}
	}

	async function loadPasskeys() {
		try {
			const res = await api.listPasskeys();
			passkeys = res.passkeys ?? [];
			passkeysEnabled = res.enabled;
		} catch {
			passkeys = [];
			passkeysEnabled = false;
		}
	}

	async function addPasskey() {
		if (!me || passkeyBusy) return;
		passkeyBusy = true;
		error = '';
		notice = '';
		try {
			if (!window.PublicKeyCredential || !navigator.credentials) {
				throw new Error('このブラウザーはパスキーに対応していません。');
			}
			const name = window.prompt('パスキーの名前（例: このデバイス）', 'Passkey');
			if (!name || !name.trim()) return;
			const begin = await api.passkeyRegisterBegin();
			const publicKey = decodeCreationOptions(begin.options);
			const cred = await navigator.credentials.create({ publicKey });
			if (!cred) throw new Error('パスキーの作成がキャンセルされました。');
			await api.passkeyRegisterFinish(begin.state, name.trim(), credentialToJSON(cred));
			await loadPasskeys();
			notice = 'パスキーを追加しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			passkeyBusy = false;
		}
	}

	async function removePasskey(id: string) {
		if (passkeyBusy) return;
		passkeyBusy = true;
		error = '';
		try {
			await api.deletePasskey(id);
			await loadPasskeys();
		} catch (e) {
			error = describeError(e);
		} finally {
			passkeyBusy = false;
		}
	}

	async function init() {
		error = '';
		void loadRegistrationInfo();
		void loadUpdates();
		try {
			const capRes = await api.capabilities();
			capabilities = capRes.capabilities;
			if (capRes.version) currentVersion = capRes.version;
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
				if (me.two_factor_enrollment_required) {
					twoFactorEnrollmentRequired = true;
					twoFactorNotice = '';
					await startTwoFactorSetup();
				} else {
					await afterLogin();
				}
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			checkingSession = false;
		}
	}

	async function completeAuthentication(account: Account) {
		me = account;
		authPassword = '';
		authUsername = '';
		authDisplayName = '';
		authInviteCode = '';
		view = 'home';
		if (account.two_factor_enrollment_required) {
			twoFactorEnrollmentRequired = true;
			twoFactorChallenge = null;
			twoFactorCode = '';
			twoFactorStatus = null;
			twoFactorSetupData = null;
			twoFactorSetupCode = '';
			twoFactorRecoveryCodes = [];
			twoFactorNotice = '';
			await startTwoFactorSetup();
			return;
		}
		twoFactorEnrollmentRequired = false;
		await afterLogin();
	}

	async function finishTwoFactorEnrollment() {
		twoFactorEnrollmentRequired = false;
		twoFactorRecoveryCodes = [];
		twoFactorSetupData = null;
		twoFactorSetupCode = '';
		twoFactorNotice = '';
		try {
			me = await api.me();
		} catch {
			// keep the current account; afterLogin will refresh views
		}
		view = 'home';
		await afterLogin();
	}

	async function afterLogin() {
		loading = true;
		try {
			syncProfileForm();
			restoreTimelineOnLoad = true;
			await Promise.all([
				loadTimelineViews(),
				loadTimeline(),
				loadNotifications(),
				loadTrends(),
				loadDMConversations(),
				loadIntegrations(),
				loadDrafts(),
				loadLists(),
				loadSavedSearches(),
				loadAnnouncements()
			]);
			connectStream();
			applyRouteFromLocation();
			if (isValidConcrntCredential(concrntIdentityKey)) void loadConcrntCommunities();
			await handleEntryActions();
			startChatWatch();
			void maybeOpenOnboarding();
		} finally {
			loading = false;
		}
	}

	async function handleEntryActions() {
		if (typeof window === 'undefined') return;
		const params = new URLSearchParams(window.location.search);
		const sharedText = [params.get('title'), params.get('text'), params.get('url')]
			.filter((value): value is string => !!value && value.trim() !== '')
			.join('\n')
			.trim();
		const isShareEntry = window.location.pathname === '/share' || params.has('text') || params.has('title') || params.has('url');
		if (isShareEntry) {
			if (sharedText) {
				composerOpen = true;
				composerText = sharedText;
				void tick().then(() => composerEl?.focus());
			}
			window.history.replaceState({}, '', '/');
		}
		const integrationParam = params.get('integration');
		if (integrationParam) {
			const status = params.get('status');
			const message = params.get('message');
			const label = integrationParam === 'linoa' ? 'Linoa' : integrationParam;
			window.history.replaceState({}, '', '/');
			if (status === 'connected') {
				integrationNotice = label + ' に接続しました';
				integrationError = '';
			} else {
				integrationNotice = '';
				integrationError = label + ' の接続に失敗しました: ' + (message || '不明なエラー');
			}
			await loadIntegrations();
			if (linoaConnected) void loadLinoaWorkspace();
			await openSettings('links', 'chats');
		}
		const atprotoParam = params.get('atproto');
		if (atprotoParam) {
			const message = params.get('message');
			window.history.replaceState({}, '', '/');
			if (atprotoParam === 'connected') {
				atprotoStatus = 'Bluesky / AT Protocol にログインしました';
				notice = 'AT Protocol にログインしました';
				error = '';
			} else {
				atprotoStatus = 'AT Protocol のログインに失敗しました';
				notice = '';
				error = 'AT Protocol のログインに失敗しました: ' + (message || '不明なエラー');
			}
			await loadAtprotoSessionStatus();
			try {
				me = await api.me();
			} catch {
				// ignore profile refresh failure
			}
			await openSettings('links', 'atproto');
		}
		if (params.get('view') === 'notifications') {
			window.history.replaceState({}, '', '/');
			await switchView('notifications');
		}
		const sharedUser = params.get('u');
		if (sharedUser) {
			window.history.replaceState({}, '', '/');
			try {
				const acct = await api.account(sharedUser);
				await openUserProfile({
					protocol: 'knotia',
					id: acct.id,
					handle: acct.handle,
					display_name: acct.display_name,
					avatar_url: acct.avatar_url,
					local_account_id: acct.id
				});
			} catch (e) {
				error = describeError(e);
			}
		}
	}

	// ---- Onboarding ----

	function onboardingStorageKey(): string {
		return `knotia-onboarded-v1:${me?.id ?? ''}`;
	}

	async function maybeOpenOnboarding() {
		if (!me || typeof localStorage === 'undefined') return;
		if (localStorage.getItem(onboardingStorageKey()) === '1') return;
		onboardingOpen = true;
		onboardingStep = 0;
		onboardingFollowing = [];
		onboardingProtocols = ['knotia', 'activitypub', 'nostr', 'atproto', 'concrnt', 'matrix'];
		try {
			const res = await api.accounts();
			onboardingAccounts = (res.accounts ?? []).filter((acct) => acct.id !== me?.id && !acct.disabled).slice(0, 6);
		} catch {
			onboardingAccounts = [];
		}
	}

	function toggleOnboardingProtocol(protocol: string) {
		onboardingProtocols = onboardingProtocols.includes(protocol)
			? onboardingProtocols.filter((item) => item !== protocol)
			: [...onboardingProtocols, protocol];
	}

	async function toggleOnboardingFollow(acct: Account) {
		if (!me || onboardingBusy) return;
		onboardingBusy = true;
		error = '';
		try {
			if (onboardingFollowing.includes(acct.id)) {
				const res = await api.following();
				const edge = (res.following ?? []).find((f) => f.followee.id === acct.id || f.followee.local_account_id === acct.id);
				if (edge) await api.unfollow(edge.id);
				onboardingFollowing = onboardingFollowing.filter((id) => id !== acct.id);
			} else {
				await api.follow('knotia:@' + acct.handle.replace(/^@/, ''));
				onboardingFollowing = [...onboardingFollowing, acct.id];
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			onboardingBusy = false;
		}
	}

	function finishOnboarding() {
		if (typeof localStorage !== 'undefined') {
			localStorage.setItem(onboardingStorageKey(), '1');
		}
		const available = availableDestinationValues;
		const selected = onboardingProtocols.filter((p) => available.includes(p));
		if (selected.length > 0) {
			composerSelectAllDestinations = available.every((value) => selected.includes(value));
			composerDestinations = selected;
			saveComposerDestinationPrefs();
		}
		onboardingOpen = false;
	}

	// ---- Tag page & connections dashboard ----

	async function loadTag() {
		const tag = activeTag.trim();
		if (!tag) return;
		tagLoading = true;
		error = '';
		try {
			const res = await api.tag(tag, tagSort);
			tagPosts = res.posts ?? [];
			tagData = {
				total: res.total ?? res.count ?? tagPosts.length,
				count: res.count ?? tagPosts.length,
				protocol_counts: res.protocol_counts ?? {},
				related_tags: res.related_tags ?? []
			};
		} catch (e) {
			error = describeError(e);
			tagPosts = [];
			tagData = null;
		} finally {
			tagLoading = false;
		}
	}

	async function setTagSort(sort: 'latest' | 'popular') {
		tagSort = sort;
		await loadTag();
	}

	function closeTag() {
		const target = tagReturnView || 'home';
		void switchView(target as Parameters<typeof switchView>[0]);
	}

	async function loadConnections() {
		if (!me) return;
		connectionsLoading = true;
		error = '';
		try {
			await Promise.all([
				loadBridgeInfo(),
				loadAtprotoSessionStatus(),
				refreshMe(),
				api.deliveries().then((res) => {
					connectionsDeliveries = (res.deliveries ?? []).slice(0, 10);
				}),
				api.crossposts().then((res) => {
					connectionsCrossposts = (res.crossposts ?? []).slice(0, 10);
				})
			]);
			loadConcrntIdentity();
			loadMatrixIdentity();
		} catch (e) {
			error = describeError(e);
		} finally {
			connectionsLoading = false;
		}
	}

	async function moveAccount() {
		if (!me || moveBusy || !moveTarget.trim() || !movePassword) return;
		if (
			!window.confirm(
				`アカウントを ${moveTarget.trim()} へ移行しますか？フォロワーの引き継ぎと Move の送信後、このアカウントからは投稿・編集・削除ができなくなります。`
			)
		)
			return;
		moveBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.moveAccount(moveTarget.trim(), movePassword);
			me = res.account;
			moveTarget = '';
			movePassword = '';
			const extra: string[] = [];
			if (res.result.media_moved) extra.push(`メディア ${res.result.media_moved} 件`);
			if (res.result.dm_conversations_moved) {
				extra.push(`DM ${res.result.dm_conversations_moved} 会話 / ${res.result.dm_messages_moved ?? 0} メッセージ`);
			}
			notice = `アカウントを ${res.result.target_handle} へ移行しました（フォロワー ${res.result.followers_moved} 件${extra.length ? `・${extra.join('・')}` : ''}を引き継ぎ）`;
			await loadTimeline();
		} catch (e) {
			error = describeError(e);
		} finally {
			moveBusy = false;
		}
	}

	function syncProfileForm() {
		profileDisplayName = me?.display_name ?? '';
		profileBio = me?.bio ?? '';
		profileLinks = (me?.links ?? []).map((link) => ({ ...link }));
		profileAvatarUrl = me?.avatar_url ?? '';
		profileHeaderUrl = me?.header_url ?? '';
		profileNotice = '';
	}

	function addProfileLink() {
		if (profileLinks.length >= 5) return;
		profileLinks = [...profileLinks, { label: '', url: '' }];
	}

	function removeProfileLink(index: number) {
		profileLinks = profileLinks.filter((_, i) => i !== index);
	}

	function profileLinkHost(raw: string) {
		try {
			return new URL(raw).host.replace(/^www\./, '');
		} catch {
			return raw;
		}
	}

	async function saveProfile() {
		if (!me || profileSaving || profileUploading) return;
		profileSaving = true;
		error = '';
		notice = '';
		profileNotice = '';
		try {
			const cleanedLinks = profileLinks
				.map((link) => ({ label: link.label.trim(), url: link.url.trim() }))
				.filter((link) => link.label !== '' || link.url !== '');
			const updated = await api.updateProfile({
				display_name: profileDisplayName.trim(),
				bio: profileBio.trim(),
				avatar_url: profileAvatarUrl,
				header_url: profileHeaderUrl,
				links: cleanedLinks
			});
			me = updated;
			syncProfileForm();
			profileNotice = 'プロフィールを更新しました';
			await loadTimeline();
			if (view === 'profile') await loadProfilePosts();
		} catch (e) {
			error = describeError(e);
		} finally {
			profileSaving = false;
		}
	}

	function openDeleteAccount() {
		deleteAccountOpen = true;
		deleteAccountPassword = '';
		deleteAccountConfirm = '';
		error = '';
		notice = '';
	}

	function cancelDeleteAccount() {
		deleteAccountOpen = false;
		deleteAccountPassword = '';
		deleteAccountConfirm = '';
	}

	async function deleteOwnAccount() {
		if (!me || deleteAccountBusy) return;
		if (deleteAccountConfirm.trim().toLowerCase() !== me.username.toLowerCase()) return;
		deleteAccountBusy = true;
		error = '';
		notice = '';
		try {
			await api.deleteAccount({
				password: deleteAccountPassword,
				confirm: deleteAccountConfirm.trim()
			});
			await logout();
			authNotice = 'アカウントを削除しました。ご利用ありがとうございました。';
		} catch (e) {
			error = describeError(e);
		} finally {
			deleteAccountBusy = false;
		}
	}

	function browserTimezoneOffsetMinutes(): number {
		return -new Date().getTimezoneOffset();
	}

	function emailTimezoneLabel(offsetMinutes: number): string {
		const sign = offsetMinutes >= 0 ? '+' : '-';
		const abs = Math.abs(offsetMinutes);
		const hours = String(Math.floor(abs / 60)).padStart(2, '0');
		const minutes = String(abs % 60).padStart(2, '0');
		return `UTC${sign}${hours}:${minutes}`;
	}

	async function loadAccountEmail() {
		try {
			emailStatus = await api.accountEmail();
			emailNotifyTypes = { ...(emailStatus.notify_types ?? {}) };
			emailFrequency = emailStatus.frequency || 'instant';
			const quiet = emailStatus.quiet_hours;
			emailQuietHours = {
				enabled: quiet?.enabled ?? false,
				start: quiet?.start || '22:00',
				end: quiet?.end || '07:00',
				timezone_offset_minutes: browserTimezoneOffsetMinutes()
			};
			if (!emailInput && emailStatus.email) emailInput = emailStatus.email;
		} catch {
			emailStatus = null;
		}
	}

	async function saveEmailNotifyPreferences() {
		if (!me || emailPrefsBusy) return;
		emailPrefsBusy = true;
		emailError = '';
		emailNotice = '';
		try {
			const res = await api.updateAccountEmailPreferences({
				types: emailNotifyTypes,
				frequency: emailFrequency,
				quiet_hours: {
					...emailQuietHours,
					timezone_offset_minutes: browserTimezoneOffsetMinutes()
				}
			});
			emailNotifyTypes = { ...(res.types ?? emailNotifyTypes) };
			emailFrequency = res.frequency || emailFrequency;
			if (res.quiet_hours) {
				emailQuietHours = {
					enabled: res.quiet_hours.enabled,
					start: res.quiet_hours.start,
					end: res.quiet_hours.end,
					timezone_offset_minutes: browserTimezoneOffsetMinutes()
				};
			}
			emailNotice = 'メール通知の設定を保存しました';
		} catch (e) {
			emailError = describeError(e);
		} finally {
			emailPrefsBusy = false;
		}
	}

	async function sendEmailTest() {
		if (!me || emailTestBusy) return;
		emailTestBusy = true;
		emailError = '';
		emailNotice = '';
		try {
			const res = await api.sendEmailTest();
			emailNotice = `テストメールを ${res.to} に送信しました。受信箱をご確認ください。`;
		} catch (e) {
			emailError = describeError(e);
		} finally {
			emailTestBusy = false;
		}
	}

	async function sendEmailVerification() {
		if (!me || emailBusy) return;
		const addr = emailInput.trim();
		if (!addr) return;
		emailBusy = true;
		emailError = '';
		emailNotice = '';
		try {
			const res = await api.setAccountEmail(addr);
			await loadAccountEmail();
			emailCode = '';
			emailNotice = `確認コードを ${res.pending_email || addr} に送信しました。メールをご確認ください。`;
		} catch (e) {
			emailError = describeError(e);
		} finally {
			emailBusy = false;
		}
	}

	async function verifyAccountEmailCode() {
		if (!me || emailBusy) return;
		const code = emailCode.trim();
		if (!code) return;
		emailBusy = true;
		emailError = '';
		emailNotice = '';
		try {
			const res = await api.verifyAccountEmail(code);
			emailStatus = res;
			emailNotifyTypes = { ...(res.notify_types ?? emailNotifyTypes) };
			emailInput = res.email || emailInput;
			emailCode = '';
			emailNotice = 'メールアドレスを確認しました。ログイン通知メールが有効になりました。';
		} catch (e) {
			emailError = describeError(e);
		} finally {
			emailBusy = false;
		}
	}

	async function removeAccountEmail() {
		if (!me || emailBusy) return;
		emailBusy = true;
		emailError = '';
		emailNotice = '';
		try {
			await api.deleteAccountEmail();
			emailStatus = { email: '', verified: false };
			emailNotifyTypes = {};
			emailInput = '';
			emailCode = '';
			emailNotice = 'メールアドレスを削除しました。';
		} catch (e) {
			emailError = describeError(e);
		} finally {
			emailBusy = false;
		}
	}

	async function onHeaderFile(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file || profileUploading) return;
		profileUploading = true;
		error = '';
		profileNotice = '';
		try {
			const res = await api.uploadMedia(file);
			profileHeaderUrl = res.url;
			profileNotice = 'ヘッダー画像をアップロードしました。「プロフィールを保存」で反映されます。';
		} catch (e) {
			error = describeError(e);
		} finally {
			profileUploading = false;
		}
	}

	async function togglePinnedPost(post: PostView) {
		if (!me || busy) return;
		const isPinned = me.pinned_post_id === post.id;
		busy = true;
		error = '';
		try {
			const updated = await api.setPinnedPost(isPinned ? '' : post.id);
			me = updated;
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function profileShareURL(): string {
		const base = typeof window !== 'undefined' ? window.location.origin : '';
		if (me?.id) return `${base}/?u=${encodeURIComponent(me.id)}`;
		return base;
	}

	async function openProfileQr() {
		profileQrOpen = true;
		profileQrBusy = true;
		profileQrCopied = false;
		error = '';
		try {
			profileQrDataUrl = await QRCode.toDataURL(profileShareURL(), { width: 320, margin: 1 });
		} catch {
			profileQrDataUrl = '';
			error = 'QR コードを生成できませんでした。';
		} finally {
			profileQrBusy = false;
		}
	}

	async function copyProfileShareLink() {
		try {
			await navigator.clipboard.writeText(profileShareURL());
			profileQrCopied = true;
		} catch {
			error = 'クリップボードへコピーできませんでした。';
		}
	}

	async function shareProfile() {
		const url = profileShareURL();
		const text = `${me?.display_name || me?.username || ''} (${me?.handle || ''}) — KNOTIA`;
		if (typeof navigator !== 'undefined' && typeof navigator.share === 'function') {
			try {
				await navigator.share({ title: 'KNOTIA', text, url });
				return;
			} catch {
				// fall back to copy
			}
		}
		try {
			await navigator.clipboard.writeText(`${text}\n${url}`);
			profileQrCopied = true;
			await openProfileQr();
		} catch {
			await openProfileQr();
		}
	}

	async function onAvatarFile(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file || profileUploading) return;
		profileUploading = true;
		error = '';
		profileNotice = '';
		try {
			const res = await api.uploadMedia(file);
			profileAvatarUrl = res.url;
			profileNotice = '画像をアップロードしました。「プロフィールを保存」で反映されます。';
		} catch (e) {
			error = describeError(e);
		} finally {
			profileUploading = false;
		}
	}

	async function uploadComposerFiles(files: File[]) {
		if (files.length === 0 || composerUploading) return;
		const remaining = 4 - composerAttachments.length;
		if (remaining <= 0) {
			error = 'メディアは1投稿につき4件までです。';
			return;
		}
		composerUploading = true;
		error = '';
		try {
			for (const file of files.slice(0, remaining)) {
				const res = await api.uploadMedia(file);
				composerAttachments = [
					...composerAttachments,
					{ url: res.url, media_type: res.media.content_type, description: '' }
				];
			}
			if (files.length > remaining) {
				notice = 'メディアは1投稿につき4件までです。超過分は追加されませんでした。';
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			composerUploading = false;
		}
	}

	async function onComposerFiles(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const files = Array.from(input.files ?? []);
		input.value = '';
		await uploadComposerFiles(files);
	}

	function composerMediaFiles(list: FileList | File[] | null | undefined): File[] {
		return Array.from(list ?? []).filter((file) => MEDIA_OPEN_TYPES.has(file.type));
	}

	function onComposerDragOver(event: DragEvent) {
		if (event.dataTransfer?.types?.includes('Files')) {
			event.preventDefault();
			composerDragOver = true;
		}
	}

	function onComposerDragLeave(event: DragEvent) {
		if (event.currentTarget === event.target) composerDragOver = false;
	}

	function onComposerDrop(event: DragEvent) {
		event.preventDefault();
		composerDragOver = false;
		const files = composerMediaFiles(event.dataTransfer?.files);
		if (files.length > 0) void uploadComposerFiles(files);
	}

	function onComposerPaste(event: ClipboardEvent) {
		const files = composerMediaFiles(event.clipboardData?.files);
		if (files.length === 0) return;
		event.preventDefault();
		void uploadComposerFiles(files);
	}

	function escapePreviewHtml(text: string): string {
		return text
			.replace(/&/g, '&amp;')
			.replace(/</g, '&lt;')
			.replace(/>/g, '&gt;')
			.replace(/"/g, '&quot;')
			.replace(/'/g, '&#39;');
	}

	function renderMfmToken(token: string, content: string): string {
		const parts = token.split('.');
		const type = parts[0];
		const attr = parts[1] ?? '';
		const eq = attr.indexOf('=');
		const attrName = eq >= 0 ? attr.slice(0, eq) : attr;
		const attrValue = eq >= 0 ? attr.slice(eq + 1) : '';
		switch (type) {
			case 'x2':
				return `<span class="mfm-x2">${content}</span>`;
			case 'x3':
				return `<span class="mfm-x3">${content}</span>`;
			case 'x4':
				return `<span class="mfm-x4">${content}</span>`;
			case 'spin':
				return `<span class="mfm-spin">${content}</span>`;
			case 'flip':
				return `<span class="mfm-flip">${content}</span>`;
			case 'shake':
				return `<span class="mfm-shake">${content}</span>`;
			case 'jump':
				return `<span class="mfm-jump">${content}</span>`;
			case 'tada':
				return `<span class="mfm-tada">${content}</span>`;
			case 'jelly':
				return `<span class="mfm-jelly">${content}</span>`;
			case 'twitch':
				return `<span class="mfm-twitch">${content}</span>`;
			case 'blur':
				return `<span class="mfm-blur">${content}</span>`;
			case 'fg':
				return attrName === 'color' && /^[0-9a-fA-F]{3,8}$/.test(attrValue)
					? `<span style="color: #${attrValue}">${content}</span>`
					: content;
			case 'bg':
				return attrName === 'color' && /^[0-9a-fA-F]{3,8}$/.test(attrValue)
					? `<span style="background: #${attrValue}; border-radius: 4px; padding: 0 3px">${content}</span>`
					: content;
			case 'font':
				if (attrName === 'serif') return `<span style="font-family: Georgia, serif">${content}</span>`;
				if (attrName === 'monospace') return `<span style="font-family: ui-monospace, monospace">${content}</span>`;
				if (attrName === 'cursive') return `<span style="font-family: cursive">${content}</span>`;
				return content;
			default:
				return content;
		}
	}

	function renderComposerPreview(text: string): string {
		let html = escapePreviewHtml(text);
		html = html.replace(/```([\s\S]*?)```/g, '<pre class="preview-code">$1</pre>');
		html = html.replace(/`([^`\n]+)`/g, '<code>$1</code>');
		html = html.replace(/~~([^~\n]+)~~/g, '<del>$1</del>');
		html = html.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
		html = html.replace(/\*([^*\n]+)\*/g, '<em>$1</em>');
		html = html.replace(/(https?:\/\/[^\s<]+)/g, '<a href="$1" target="_blank" rel="noreferrer">$1</a>');
		html = html.replace(/(^|\s)(#[\p{L}\p{N}_]+)/gu, '$1<span class="preview-tag">$2</span>');
		// MFM function syntax: $[type.attr=value content]
		html = html.replace(/\$\[([a-zA-Z0-9_]+(?:\.[a-zA-Z0-9_]+(?:=[^\s\]]+)?)?)\s+([^\]]+)\]/g, (_m, token: string, content: string) =>
			renderMfmToken(token, content)
		);
		// Custom emoji shortcodes (:name:).
		for (const custom of allCustomEmojis) {
			const token = `:${custom.shortcode}:`;
			if (html.includes(token) && isSafeEmojiURL(custom.url)) {
				html = html
					.split(token)
					.join(
						`<img class="preview-emoji" src="${escapePreviewHtml(custom.url)}" alt="${escapePreviewHtml(token)}" />`
					);
			}
		}
		html = html.replace(/\n/g, '<br />');
		return html;
	}

	// renderEmojiContent escapes post text and replaces catalog/local custom
	// emoji shortcodes with inline images (newlines are kept as-is for
	// pre-wrap post bodies).
	function isSafeEmojiURL(url: string): boolean {
		return /^https?:\/\//.test(url) || url.startsWith('/media/') || url.startsWith('/ap/media?');
	}

	function renderEmojiContent(text: string, extra?: Record<string, string>): string {
		let html = escapePreviewHtml(text);
		const extraKeys = extra ? Object.keys(extra) : [];
		if (allCustomEmojis.length === 0 && extraKeys.length === 0) return html;
		const emojis = new Map<string, string>();
		for (const custom of allCustomEmojis) {
			if (isSafeEmojiURL(custom.url)) emojis.set(custom.shortcode.toLowerCase(), custom.url);
		}
		if (extra) {
			for (const [code, url] of Object.entries(extra)) {
				if (url && isSafeEmojiURL(url)) emojis.set(code.toLowerCase(), url);
			}
		}
		for (const [code, url] of emojis) {
			const token = `:${code}:`;
			if (!html.includes(token)) continue;
			const safeToken = escapePreviewHtml(token);
			const img = `<img class="inline-emoji" src="${escapePreviewHtml(url)}" alt="${safeToken}" title="${safeToken}" loading="lazy" />`;
			html = html.split(token).join(img);
		}
		return html;
	}

	function toggleComposerEmoji() {
		composerEmojiOpen = !composerEmojiOpen;
	}

	function insertComposerText(value: string) {
		const el = composerEl;
		const text = composerText;
		const start = el?.selectionStart ?? text.length;
		const end = el?.selectionEnd ?? text.length;
		composerText = text.slice(0, start) + value + text.slice(end);
		const cursor = start + value.length;
		void tick().then(() => {
			if (!composerEl) return;
			composerEl.focus();
			composerEl.setSelectionRange(cursor, cursor);
		});
	}

	function insertComposerEmoji(emoji: string) {
		insertComposerText(emoji);
		if (!emoji.startsWith(':')) {
			composerRecentEmojis = [emoji, ...composerRecentEmojis.filter((item) => item !== emoji)].slice(0, 24);
			saveEmojiPreferences();
		}
	}

	function insertCustomEmoji(shortcode: string) {
		insertComposerText(`:${shortcode}:`);
	}

	function removeComposerAttachment(url: string) {
		composerAttachments = composerAttachments.filter((a) => a.url !== url);
	}

	function updateComposerAttachmentDescription(url: string, value: string) {
		composerAttachments = composerAttachments.map((a) =>
			a.url === url ? { ...a, description: value } : a
		);
	}

	function replacePost(updated: PostView) {
		timeline = timeline.map((p) => (p.id === updated.id ? updated : p));
		profilePosts = profilePosts.map((p) => (p.id === updated.id ? updated : p));
		feedPosts = feedPosts.map((p) => (p.id === updated.id ? updated : p));
		bookmarkedPosts = bookmarkedPosts.map((p) => (p.id === updated.id ? updated : p));
		if (searchResults !== null) {
			searchResults = searchResults.map((p) => (p.id === updated.id ? updated : p));
		}
	}

	function patchPostEverywhere(postId: string, patch: Partial<PostView>) {
		const apply = (list: PostView[]) => list.map((p) => (p.id === postId ? { ...p, ...patch } : p));
		timeline = apply(timeline);
		profilePosts = apply(profilePosts);
		feedPosts = apply(feedPosts);
		bookmarkedPosts = apply(bookmarkedPosts);
		if (searchResults !== null) searchResults = apply(searchResults);
		if (quotedPost?.id === postId) quotedPost = { ...quotedPost, ...patch };
	}

	async function toggleBookmark(post: PostView) {
		if (!me || busy) return;
		busy = true;
		error = '';
		notice = '';
		try {
			if (post.bookmarked) {
				await api.unbookmarkPost(post.id);
				patchPostEverywhere(post.id, { bookmarked: false, bookmark_folder: '' });
				if (view === 'bookmarks') await loadBookmarks();
			} else {
				const folder = view === 'bookmarks' && bookmarkFolderFilter ? bookmarkFolderFilter : undefined;
				await api.bookmarkPost(post.id, folder);
				patchPostEverywhere(post.id, { bookmarked: true, bookmark_folder: folder || '' });
				if (view === 'bookmarks') await loadBookmarks();
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function toggleThreadMute(post: PostView) {
		if (!me || safetyBusy) return;
		safetyBusy = true;
		error = '';
		notice = '';
		try {
			if (post.viewer_thread_muted && post.viewer_thread_mute_id) {
				await api.deleteMute(post.viewer_thread_mute_id);
				notice = '会話のミュートを解除しました';
			} else {
				await api.createMute({ kind: 'thread', post_id: post.id });
				notice = 'この会話をミュートしました';
			}
			await loadSafety();
			await reloadAfterSafetyChange();
		} catch (e) {
			error = describeError(e);
		} finally {
			safetyBusy = false;
		}
	}

	async function muteAuthor(post: PostView) {
		if (!me || busy) return;
		busy = true;
		error = '';
		notice = '';
		const author = post.author;
		try {
			await api.createMute({
				actor_id: author.id,
				local_account_id: author.local_account_id,
				handle: author.handle,
				display_name: author.display_name,
				protocol: author.protocol
			});
			await reloadAfterSafetyChange();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function blockAuthor(post: PostView) {
		if (!me || busy) return;
		const author = post.author;
		if (
			!window.confirm(
				`${author.display_name || author.handle || author.id} をブロックしますか？投稿が非表示になり、フォロー・返信・リアクションができなくなります。`
			)
		) {
			return;
		}
		busy = true;
		error = '';
		notice = '';
		try {
			await api.createBlock({
				actor_id: author.id,
				local_account_id: author.local_account_id,
				handle: author.handle,
				display_name: author.display_name,
				protocol: author.protocol
			});
			await reloadAfterSafetyChange();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function searchFilterParams() {
		return {
			from: searchFrom.trim() || undefined,
			has: searchHas || undefined,
			is: searchIs || undefined,
			since: searchSince || undefined,
			until: searchUntil || undefined,
			protocol: searchProtocol || undefined,
			sort: searchSort !== 'latest' ? searchSort : undefined
		};
	}

	function searchFilterCount(): number {
		return [searchFrom.trim(), searchHas, searchIs, searchSince, searchUntil, searchProtocol].filter(Boolean).length +
			(searchSort !== 'latest' ? 1 : 0);
	}

	function applySearchResponse(res: {
		posts?: PostView[];
		accounts?: Account[];
		tags?: { name: string; count: number }[];
		post_total?: number;
	}) {
		searchResults = res.posts ?? [];
		searchAccounts = res.accounts ?? [];
		searchTags = res.tags ?? [];
		searchTotal = res.post_total ?? searchResults.length;
	}

	function resetSearchFilters() {
		searchFrom = '';
		searchHas = '';
		searchIs = '';
		searchSince = '';
		searchUntil = '';
		searchProtocol = '';
		searchSort = 'latest';
		if (searchQuery.trim()) void doSearch();
	}

	async function reloadSearchResults() {
		const q = searchQuery.trim();
		if (!q) return;
		const res = await api.search(q, searchFilterParams());
		applySearchResponse(res);
	}

	async function reloadAfterSafetyChange() {
		try {
			const tasks: Promise<unknown>[] = [loadNotifications(), loadTrends()];
			if (view === 'home') tasks.push(loadTimeline());
			if (view === 'profile') tasks.push(loadProfilePosts());
			if (view === 'bookmarks') tasks.push(loadBookmarks());
			if (view === 'feeds') tasks.push(loadFeeds());
			if (view === 'search' && searchQuery.trim()) tasks.push(reloadSearchResults());
			if (view === 'thread' && threadPost) {
				tasks.push(
					api.thread(threadPost.id).then((threadRes) => {
						threadPost = threadRes.post;
						threadAncestors = threadRes.ancestors ?? [];
						threadReplies = threadRes.replies ?? [];
					})
				);
			}
			await Promise.all(tasks);
		} catch (e) {
			error = describeError(e);
		}
	}

	function toggleQuote(post: PostView) {
		if (quotedPost?.id === post.id) {
			quotedPost = null;
			return;
		}
		quotedPost = post;
		error = '';
		notice = '';
		composerOpen = true;
		void tick().then(() => composerEl?.focus());
	}

	function toggleComposerPoll() {
		composerPollEnabled = !composerPollEnabled;
		if (composerPollEnabled && composerPollOptions.length < 2) composerPollOptions = ['', ''];
	}

	function addPollOption() {
		if (composerPollOptions.length < 4) composerPollOptions = [...composerPollOptions, ''];
	}

	function removePollOption(index: number) {
		if (composerPollOptions.length > 2) {
			composerPollOptions = composerPollOptions.filter((_, i) => i !== index);
		}
	}

	function setPollOption(index: number, value: string) {
		composerPollOptions = composerPollOptions.map((o, i) => (i === index ? value : o));
	}

	function togglePollSelection(postId: string, optionId: string) {
		const current = pollSelections[postId] ?? [];
		pollSelections = {
			...pollSelections,
			[postId]: current.includes(optionId)
				? current.filter((id) => id !== optionId)
				: [...current, optionId]
		};
	}

	function pollMyVotes(post: PostView): string[] {
		return post.viewer_poll?.my_votes ?? [];
	}

	function pollExpired(post: PostView): boolean {
		return post.viewer_poll?.expired ?? false;
	}

	function pollTotal(post: PostView): number {
		return (
			post.viewer_poll?.total_votes ??
			(post.poll?.options.reduce((sum, o) => sum + o.votes, 0) ?? 0)
		);
	}

	function pollPct(post: PostView, votes: number): number {
		const total = pollTotal(post);
		return total > 0 ? Math.round((votes / total) * 100) : 0;
	}

	async function votePoll(post: PostView, optionIds: string[]) {
		if (!me || busy || optionIds.length === 0) return;
		busy = true;
		error = '';
		notice = '';
		try {
			const res = await api.votePoll(post.id, optionIds);
			replacePost(res.post);
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function closePoll(post: PostView) {
		if (!me || busy || !post.poll) return;
		busy = true;
		error = '';
		notice = '';
		try {
			const res = await api.updatePost(post.id, {
				content: post.content,
				content_warning: post.content_warning ?? '',
				attachments: post.attachments ?? [],
				poll: { close: true }
			});
			replacePost(res.post);
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function startEditPost(post: PostView) {
		editingPostId = post.id;
		editText = post.content;
		editCw = post.content_warning ?? '';
		replyingTo = null;
		emojiPickerFor = null;
	}

	async function saveEditPost(post: PostView) {
		if (editBusy) return;
		editBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.updatePost(post.id, {
				content: editText.trim(),
				content_warning: editCw.trim(),
				attachments: post.attachments ?? []
			});
			const updated = res.post;
			replacePost(updated);
			editingPostId = null;
			lastDeliveries = res.deliveries ?? [];
		} catch (e) {
			error = describeError(e);
		} finally {
			editBusy = false;
		}
	}

	async function toggleRevisions(post: PostView) {
		if (revisionPostId === post.id) {
			revisionPostId = null;
			return;
		}
		revisionPostId = post.id;
		postRevisions = [];
		revisionsError = '';
		revisionsLoading = true;
		try {
			const res = await api.postRevisions(post.id);
			postRevisions = res.revisions ?? [];
		} catch (e) {
			revisionsError = describeError(e);
		} finally {
			revisionsLoading = false;
		}
	}

	async function loadRegistrationInfo() {
		try {
			registrationInfo = await api.registrationInfo();
		} catch {
			// keep the permissive default if the public policy endpoint is unavailable
		}
	}

	async function loadCaptchaConfig() {
		try {
			captchaConfig = await api.captchaConfig();
		} catch {
			captchaConfig = { enabled: false, provider: '', site_key: '', recaptcha_mode: 'v2' };
		}
	}

	function resetCaptchaChallenge() {
		captchaToken = '';
		captchaError = '';
		captchaWidgetKey++;
	}

	function setAuthMode(mode: 'login' | 'register' | 'reset') {
		authMode = mode;
		twoFactorChallenge = null;
		twoFactorCode = '';
		authResetEmailBusy = false;
		resetCaptchaChallenge();
		error = '';
		authNotice = '';
		if (mode === 'register') void loadRegistrationInfo();
	}

	async function requestResetCodeByEmail() {
		if (authResetEmailBusy) return;
		const email = authResetEmail.trim();
		if (!email) {
			error = 'メールアドレスを入力してください。';
			return;
		}
		authResetEmailBusy = true;
		error = '';
		authNotice = '';
		try {
			const res = await api.requestPasswordResetEmail(email);
			authNotice =
				res.message ||
				'登録済みのメールアドレスにパスワード再設定コードを送信しました（該当するアカウントがある場合）。';
		} catch (e) {
			error = describeError(e);
		} finally {
			authResetEmailBusy = false;
		}
	}

	async function submitAuth() {
		if (authBusy) return;
		error = '';
		authNotice = '';
		notice = '';
		const username = authUsername.trim();
		if (!username || !authPassword) {
			error = 'ユーザー名とパスワードを入力してください。';
			return;
		}
		if (authMode === 'register') {
			if (registrationInfo.closed) {
				error = '現在、このサーバーは新規登録を受け付けていません。';
				return;
			}
			if (authPassword.length < 8) {
				error = 'パスワードは8文字以上にしてください。';
				return;
			}
			if (registrationInfo.invite_required && !authInviteCode.trim()) {
				error = '招待コードを入力してください。';
				return;
			}
		}
		if (authMode === 'reset') {
			if (!authResetCode.trim()) {
				error = '管理者から受け取った再設定コードを入力してください。';
				return;
			}
			if (authPassword.length < 8) {
				error = '新しいパスワードは8文字以上にしてください。';
				return;
			}
		}
		const needsCaptcha = captchaConfig.enabled && (authMode === 'login' || authMode === 'register');
		if (needsCaptcha && !captchaToken) {
			error = 'CAPTCHA 認証を完了してください。';
			return;
		}
		authBusy = true;
		try {
			if (authMode === 'reset') {
				const res = await api.resetPassword(username, authResetCode.trim(), authPassword);
				authResetCode = '';
				authPassword = '';
				authMode = 'login';
				authNotice = res.message || 'パスワードを再設定しました。新しいパスワードでログインしてください。';
				return;
			}
			if (authMode === 'login') {
				const res = await api.login(username, authPassword, needsCaptcha ? captchaToken : undefined);
				if (res.totp_required) {
					twoFactorChallenge = { token: res.challenge_token ?? '', expiresAt: res.expires_at };
					twoFactorCode = '';
					authPassword = '';
					return;
				}
				if (!res.account) {
					throw new Error('ログイン応答が不正です');
				}
				await completeAuthentication(res.account);
				return;
			}
			const res = await api.register({
				username,
				password: authPassword,
				display_name: authDisplayName.trim() || undefined,
				invite_code: authInviteCode.trim() || undefined,
				captcha_token: needsCaptcha ? captchaToken : undefined
			});
			if (!('account' in res)) {
				authPassword = '';
				authInviteCode = '';
				resetCaptchaChallenge();
				authMode = 'login';
				authNotice = res.message || '登録申請を受け付けました。管理者の承認後にログインできます。';
				return;
			}
			await completeAuthentication(res.account);
		} catch (e) {
			error = describeError(e);
			if (needsCaptcha) resetCaptchaChallenge();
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
		twoFactorEnrollmentRequired = false;
		twoFactorSetupData = null;
		twoFactorSetupCode = '';
		twoFactorRecoveryCodes = [];
		twoFactorRegenOpen = false;
		twoFactorRegenPassword = '';
		twoFactorRegenCode = '';
		twoFactorNotice = '';
		twoFactorStatus = null;
		timeline = [];
		notifications = [];
		trends = [];
		profilePosts = [];
		bookmarkedPosts = [];
		bookmarkFolders = [];
		bookmarkUnfiledCount = 0;
		bookmarkTotal = 0;
		bookmarkFolderFilter = null;
		bookmarkFolderBusy = false;
		dmConversations = [];
		dmUnreadCount = 0;
		activeDMId = null;
		activeDM = null;
		dmMessages = [];
		dmText = '';
		dmAttachments = [];
		dmComposeOpen = false;
		dmSearch = '';
		chatSource = 'local';
		stopLinoaPolling();
		stopZulipPolling();
		stopChatWatch();
		failedChatSend = null;
		chatUnreadStore = {
			read: {},
			unread: {},
			tracked: {},
			desktopNotify: chatUnreadStore.desktopNotify
		};
		saveChatUnreadStore();
		integrationsInfo = null;
		fluxerServerUrl = '';
		fluxerToken = '';
		fluxerTokenKind = 'bot';
		zulipServerUrl = '';
		zulipEmail = '';
		zulipApiKey = '';
		zulipOrg = null;
		zulipStreams = [];
		zulipOrgLoaded = false;
		zulipSelectedStreamId = null;
		zulipTopics = [];
		zulipSelectedTopic = '';
		zulipComposeTopic = 'general';
		zulipMessages = [];
		zulipMessageText = '';
		zulipStreamModalOpen = false;
		integrationNotice = '';
		integrationError = '';
		linoaUser = null;
		linoaCommunities = [];
		linoaSelectedCommunityId = null;
		linoaSelectedChannelId = null;
		linoaCommunityDetail = null;
		linoaChannelMessages = [];
		linoaInvites = [];
		linoaMembers = [];
		linoaCommunityModalOpen = false;
		linoaDiscoverOpen = false;
		linoaChannelModalOpen = false;
		drafts = [];
		editingDraftId = null;
		scheduleAt = '';
		lists = [];
		activeListId = null;
		activeList = null;
		listMembers = [];
		listPosts = [];
		listFormOpen = false;
		listMemberModalAuthor = null;
		listMemberModalLists = [];
		savedSearches = [];
		editingFeedId = null;
		announcements = [];
		myFeedback = [];
		feedbackSubject = '';
		feedbackMessage = '';
		adminFeedback = [];
		adminAnnouncements = [];
		announcementFormOpen = false;
		threadPost = null;
		threadAncestors = [];
		threadReplies = [];
		userProfile = null;
		userProfilePosts = [];
		followListModal = null;
		followListItems = [];
		mutedAccounts = [];
		mutedKeywords = [];
		mutedThreads = [];
		blockedAccounts = [];
		searchResults = null;
		searchAccounts = [];
		searchTags = [];
		searchTotal = 0;
		searchFrom = '';
		searchHas = '';
		searchIs = '';
		searchSince = '';
		searchUntil = '';
		searchProtocol = '';
		searchSort = 'latest';
		searchResultTab = 'all';
		composerDeliveries = [];
		composerAttachments = [];
		lastDeliveries = [];
		editingPostId = null;
		replyingTo = null;
		settingsOpen = false;
		adminOpen = false;
		deleteAccountOpen = false;
		deleteAccountPassword = '';
		deleteAccountConfirm = '';
		deleteAccountBusy = false;
		emailStatus = null;
		emailInput = '';
		emailCode = '';
		emailBusy = false;
		emailNotice = '';
		emailError = '';
		emailNotifyTypes = {};
		emailFrequency = 'instant';
		emailQuietHours = {
			enabled: false,
			start: '22:00',
			end: '07:00',
			timezone_offset_minutes: 0
		};
		emailPrefsBusy = false;
		emailTestBusy = false;
		timelineViews = [];
		activeViewId = null;
		viewFormOpen = false;
		viewName = '';
		viewProtocolSelection = [];
		searchQuery = '';
		filterProtocol = '';
		view = 'home';
		scope = 'home';
		updateDetailVersion = null;
		updatesReturnView = 'home';
		if (typeof window !== 'undefined' && window.location.pathname !== '/') {
			window.history.replaceState({}, '', '/');
		}
		error = '';
		notice = '';
		authResetEmail = '';
		authResetEmailBusy = false;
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
			if (view === 'home') {
				if (typeof window !== 'undefined' && window.scrollY > 140 && !composerOpen) {
					await loadPendingTimeline();
				} else {
					await loadTimeline();
				}
			}
			if (view === 'profile') await loadProfilePosts();
			if (view === 'notifications') await loadNotifications();
			if (view === 'messages') {
				if (activeDMId) await loadActiveDMMessages(true);
				else await loadDMConversations();
			} else {
				await loadDMConversations();
			}
			if (view === 'feeds') await loadFeeds();
			if (view === 'bookmarks') await loadBookmarks();
			await loadDrafts();
			await loadLists();
			await loadAnnouncements();
			if (view === 'lists' && activeListId) await loadActiveList();
			if (view === 'feedback') await loadMyFeedback();
			if (view === 'thread' && threadPost) {
				const threadRes = await api.thread(threadPost.id);
				threadPost = threadRes.post;
				threadAncestors = threadRes.ancestors ?? [];
				threadReplies = threadRes.replies ?? [];
			}
			if (settingsOpen) await loadTokens();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function loadTimelineViews() {
		try {
			const res = await api.timelineViews();
			timelineViews = res.views ?? [];
			if (activeViewId && !timelineViews.some((v) => v.id === activeViewId)) {
				activeViewId = null;
			}
		} catch {
			timelineViews = [];
		}
	}

	async function fetchTimelinePosts(offset = 0) {
		const active = activeTimelineView;
		return active
			? await api.timeline('global', undefined, active.protocols, undefined, { offset, limit: 50 })
			: await api.timeline(scope, filterProtocol || undefined, undefined, undefined, { offset, limit: 50 });
	}

	async function loadTimeline() {
		const res = await fetchTimelinePosts(0);
		timeline = res.posts ?? [];
		hasMoreTimeline = !!res.has_more;
		pendingTimeline = null;
		if (restoreTimelineOnLoad) {
			restoreTimelineOnLoad = false;
			void tick().then(() => requestAnimationFrame(() => restoreTimelinePosition()));
		}
	}

	function timelinePositionKey(): string {
		return `knotia-timeline-pos:${scope}:${filterProtocol || 'all'}:${activeViewId || 'default'}`;
	}

	function saveTimelinePosition() {
		if (typeof window === 'undefined' || view !== 'home' || timeline.length === 0) return;
		const elements = Array.from(document.querySelectorAll<HTMLElement>('.timeline .post[data-post-id]'));
		if (elements.length === 0) return;
		let anchor = elements[0];
		for (const element of elements) {
			const rect = element.getBoundingClientRect();
			if (rect.bottom > 80) {
				anchor = element;
				break;
			}
		}
		const postId = anchor.dataset.postId || '';
		if (!postId) return;
		try {
			localStorage.setItem(
				timelinePositionKey(),
				JSON.stringify({ postId, offset: Math.round(anchor.getBoundingClientRect().top), savedAt: Date.now() })
			);
		} catch {
			// ignore storage errors
		}
	}

	function restoreTimelinePosition() {
		if (typeof window === 'undefined') return;
		try {
			const raw = localStorage.getItem(timelinePositionKey());
			if (!raw) return;
			const saved = JSON.parse(raw) as { postId?: string; offset?: number };
			if (!saved.postId) return;
			const target = document.querySelector<HTMLElement>(`.timeline .post[data-post-id="${CSS.escape(saved.postId)}"]`);
			if (!target) return;
			const rect = target.getBoundingClientRect();
			const offset = typeof saved.offset === 'number' ? saved.offset : 0;
			const top = rect.top + window.scrollY - offset;
			if (top > 4) window.scrollTo({ top });
		} catch {
			// ignore invalid saved position
		}
	}

	function handleTimelineScroll() {
		if (view !== 'home') return;
		if (timelineScrollTimer) clearTimeout(timelineScrollTimer);
		timelineScrollTimer = setTimeout(() => saveTimelinePosition(), 250);
	}

	function onTimelineTouchStart(event: TouchEvent) {
		if (view !== 'home' || pullRefreshing || event.touches.length !== 1) return;
		if (typeof window === 'undefined' || window.scrollY > 4) return;
		pullStartY = event.touches[0].clientY;
		pullTracking = true;
		pullDistance = 0;
	}

	function onTimelineTouchMove(event: TouchEvent) {
		if (!pullTracking || event.touches.length !== 1) return;
		const dy = event.touches[0].clientY - pullStartY;
		if (dy > 0 && typeof window !== 'undefined' && window.scrollY <= 0) {
			pullDistance = Math.min(90, dy * 0.45);
			if (pullDistance > 6 && event.cancelable) event.preventDefault();
		} else {
			pullDistance = 0;
		}
	}

	async function onTimelineTouchEnd() {
		if (!pullTracking) return;
		pullTracking = false;
		const trigger = pullDistance >= 55;
		pullDistance = 0;
		if (!trigger) return;
		pullRefreshing = true;
		try {
			await refreshData();
		} finally {
			pullRefreshing = false;
		}
	}

	function onTimelineTouchCancel() {
		pullTracking = false;
		pullDistance = 0;
	}

	async function loadPendingTimeline() {
		try {
			const res = await fetchTimelinePosts(0);
			pendingTimeline = res.posts ?? [];
		} catch {
			// keep current timeline
		}
	}

	function applyPendingTimeline() {
		if (!pendingTimeline) return;
		timeline = pendingTimeline;
		pendingTimeline = null;
		if (typeof window !== 'undefined') {
			window.scrollTo({ top: 0, behavior: 'smooth' });
			try {
				localStorage.removeItem(timelinePositionKey());
			} catch {
				// ignore storage errors
			}
		}
	}

	async function loadMoreTimeline() {
		if (timelineLoadingMore || !hasMoreTimeline) return;
		timelineLoadingMore = true;
		try {
			const res = await fetchTimelinePosts(timeline.length);
			const seen = new Set(timeline.map((post) => post.id));
			const next = (res.posts ?? []).filter((post) => !seen.has(post.id));
			timeline = [...timeline, ...next];
			hasMoreTimeline = !!res.has_more;
		} catch (e) {
			error = describeError(e);
		} finally {
			timelineLoadingMore = false;
		}
	}

	function openViewForm() {
		editingViewId = null;
		viewName = '';
		viewProtocolSelection = [];
		viewManagerOpen = false;
		viewFormOpen = true;
		error = '';
	}

	function openViewEdit(v: TimelineViewInfo) {
		editingViewId = v.id;
		viewName = v.name;
		viewProtocolSelection = v.protocols.map((p) => String(p));
		viewManagerOpen = false;
		viewFormOpen = true;
		error = '';
	}

	function closeViewForm() {
		if (viewBusy) return;
		viewFormOpen = false;
		editingViewId = null;
		viewName = '';
		viewProtocolSelection = [];
	}

	function openViewManager() {
		viewManagerOpen = true;
		error = '';
	}

	function closeViewManager() {
		if (viewBusy) return;
		viewManagerOpen = false;
	}

	function toggleViewProtocol(protocol: string) {
		viewProtocolSelection = viewProtocolSelection.includes(protocol)
			? viewProtocolSelection.filter((p) => p !== protocol)
			: [...viewProtocolSelection, protocol];
	}

	async function saveTimelineView() {
		if (viewBusy) return;
		const name = viewName.trim();
		if (!name) {
			error = 'タブの名前を入力してください。';
			return;
		}
		if (viewProtocolSelection.length === 0) {
			error = '対象プロトコルを1つ以上選択してください。';
			return;
		}
		viewBusy = true;
		error = '';
		notice = '';
		try {
			if (editingViewId) {
				const res = await api.updateTimelineView(editingViewId, {
					name,
					protocols: viewProtocolSelection
				});
				timelineViews = timelineViews.map((v) => (v.id === res.view.id ? res.view : v));
				const wasActive = activeViewId === res.view.id;
				viewFormOpen = false;
				editingViewId = null;
				viewName = '';
				viewProtocolSelection = [];
				if (wasActive) {
					scope = 'global';
					filterProtocol = '';
					view = 'home';
					await loadTimeline();
				}
				notice = `カスタムタブ「${res.view.name}」を更新しました`;
			} else {
				const res = await api.createTimelineView(name, viewProtocolSelection);
				timelineViews = [...timelineViews, res.view];
				activeViewId = res.view.id;
				scope = 'global';
				filterProtocol = '';
				viewFormOpen = false;
				viewName = '';
				viewProtocolSelection = [];
				view = 'home';
				await loadTimeline();
				notice = `カスタムタブ「${res.view.name}」を保存しました`;
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			viewBusy = false;
		}
	}

	async function moveTimelineView(v: TimelineViewInfo, delta: number) {
		if (viewBusy) return;
		const index = timelineViews.findIndex((item) => item.id === v.id);
		const next = index + delta;
		if (index < 0 || next < 0 || next >= timelineViews.length) return;
		const reordered = [...timelineViews];
		[reordered[index], reordered[next]] = [reordered[next], reordered[index]];
		viewBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.reorderTimelineViews(reordered.map((item) => item.id));
			timelineViews = res.views ?? reordered;
			notice = 'タブの並び順を更新しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			viewBusy = false;
		}
	}

	async function activateTimelineView(v: TimelineViewInfo) {
		activeViewId = v.id;
		scope = 'global';
		filterProtocol = '';
		view = 'home';
		error = '';
		restoreTimelineOnLoad = true;
		try {
			await loadTimeline();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function removeTimelineView(v: TimelineViewInfo) {
		if (viewBusy) return;
		if (!window.confirm(`カスタムタブ「${v.name}」を削除しますか？`)) return;
		viewBusy = true;
		error = '';
		notice = '';
		try {
			await api.deleteTimelineView(v.id);
			timelineViews = timelineViews.filter((item) => item.id !== v.id);
			if (activeViewId === v.id) {
				activeViewId = null;
				scope = 'global';
				await loadTimeline();
			}
			notice = 'カスタムタブを削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			viewBusy = false;
		}
	}

	async function loadNotifications() {
		const res = await api.notifications();
		notifications = res.notifications ?? [];
	}

	function pushSupportedCheck(): boolean {
		return (
			typeof window !== 'undefined' &&
			'serviceWorker' in navigator &&
			'PushManager' in window &&
			'Notification' in window
		);
	}

	function urlBase64ToUint8Array(value: string): Uint8Array<ArrayBuffer> {
		const padding = '='.repeat((4 - (value.length % 4)) % 4);
		const base64 = (value + padding).replace(/-/g, '+').replace(/_/g, '/');
		const raw = atob(base64);
		const out = new Uint8Array(new ArrayBuffer(raw.length));
		for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
		return out;
	}

	function pushEndpointHost(endpoint: string): string {
		try {
			return new URL(endpoint).host;
		} catch {
			return endpoint.slice(0, 40);
		}
	}

	function pushPermissionLabel(): string {
		if (!pushSupported) return '非対応';
		if (pushPermission === 'granted') return '許可済み';
		if (pushPermission === 'denied') return '拒否';
		return '未許可';
	}

	async function currentPushSubscription(): Promise<PushSubscription | null> {
		if (!pushSupportedCheck()) return null;
		const reg = await navigator.serviceWorker.ready;
		return reg.pushManager.getSubscription();
	}

	async function loadPushSettings() {
		pushSupported = pushSupportedCheck();
		pushPermission = typeof Notification !== 'undefined' ? Notification.permission : 'denied';
		try {
			const [cfg, prefs, subs] = await Promise.all([
				api.pushConfig(),
				api.pushPreferences(),
				api.pushSubscriptions()
			]);
			pushConfig = cfg;
			pushPrefs = { ...prefs.types };
			pushSubscriptionsList = subs.subscriptions ?? [];
		} catch (e) {
			error = describeError(e);
		}
		if (pushSupported) {
			try {
				const sub = await currentPushSubscription();
				pushCurrentEndpoint = sub?.endpoint ?? '';
			} catch {
				pushCurrentEndpoint = '';
			}
		} else {
			pushCurrentEndpoint = '';
		}
	}

	async function enableWebPush() {
		if (pushBusy) return;
		pushBusy = true;
		error = '';
		notice = '';
		try {
			if (!pushSupportedCheck()) {
				throw new Error('このブラウザーは Web Push 通知に対応していません。');
			}
			const cfg = await api.pushConfig();
			pushConfig = cfg;
			if (!cfg.enabled || !cfg.public_key) {
				throw new Error('このインスタンスでは Web Push 通知が無効です。');
			}
			const permission = await Notification.requestPermission();
			pushPermission = permission;
			if (permission !== 'granted') {
				throw new Error('通知の許可が得られませんでした。ブラウザーの通知設定を確認してください。');
			}
			const reg = await navigator.serviceWorker.ready;
			let sub = await reg.pushManager.getSubscription();
			if (!sub) {
				sub = await reg.pushManager.subscribe({
					userVisibleOnly: true,
					applicationServerKey: urlBase64ToUint8Array(cfg.public_key)
				});
			}
			const json = sub.toJSON();
			const keys = json.keys as { p256dh?: string; auth?: string } | undefined;
			if (!json.endpoint || !keys?.p256dh || !keys?.auth) {
				throw new Error('プッシュ購読情報を取得できませんでした。');
			}
			await api.pushSubscribe({
				endpoint: json.endpoint,
				keys: { p256dh: keys.p256dh, auth: keys.auth },
				user_agent: navigator.userAgent
			});
			pushCurrentEndpoint = json.endpoint;
			const [subs, prefs] = await Promise.all([api.pushSubscriptions(), api.pushPreferences()]);
			pushSubscriptionsList = subs.subscriptions ?? [];
			pushPrefs = { ...prefs.types };
			notice = 'このデバイスで Web Push 通知を有効にしました';
		} catch (e) {
			error = describeError(e);
		} finally {
			pushBusy = false;
		}
	}

	async function disableWebPush() {
		if (pushBusy) return;
		pushBusy = true;
		error = '';
		notice = '';
		try {
			let endpoint = pushCurrentEndpoint;
			if (pushSupportedCheck()) {
				const reg = await navigator.serviceWorker.ready;
				const sub = await reg.pushManager.getSubscription();
				if (sub) {
					endpoint = sub.endpoint;
					await sub.unsubscribe();
				}
			}
			if (endpoint) {
				const current = await api.pushSubscriptions();
				for (const item of current.subscriptions ?? []) {
					if (item.endpoint === endpoint) await api.pushUnsubscribe(item.id);
				}
			}
			pushCurrentEndpoint = '';
			const subs = await api.pushSubscriptions();
			pushSubscriptionsList = subs.subscriptions ?? [];
			notice = 'このデバイスの Web Push 通知を解除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			pushBusy = false;
		}
	}

	async function removePushSubscription(sub: PushSubscriptionInfo) {
		if (pushBusy) return;
		pushBusy = true;
		error = '';
		notice = '';
		try {
			if (pushSupportedCheck() && sub.endpoint === pushCurrentEndpoint) {
				const reg = await navigator.serviceWorker.ready;
				const current = await reg.pushManager.getSubscription();
				if (current) await current.unsubscribe();
				pushCurrentEndpoint = '';
			}
			await api.pushUnsubscribe(sub.id);
			const subs = await api.pushSubscriptions();
			pushSubscriptionsList = subs.subscriptions ?? [];
			notice = '通知デバイスを削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			pushBusy = false;
		}
	}

	function togglePushPref(key: string, checked: boolean) {
		pushPrefs = { ...pushPrefs, [key]: checked };
	}

	async function savePushPreferences() {
		if (pushPrefsSaving) return;
		pushPrefsSaving = true;
		error = '';
		notice = '';
		try {
			const res = await api.pushUpdatePreferences(pushPrefs);
			pushPrefs = { ...res.types };
			notice = 'Web Push の通知設定を保存しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			pushPrefsSaving = false;
		}
	}

	async function sendTestPush() {
		if (pushBusy) return;
		pushBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.pushTest();
			if (res.subscriptions === 0) {
				notice = 'テスト通知を送信できる端末が登録されていません。先に「通知を有効にする」を実行してください。';
			} else {
				notice = `テスト通知を送信しました（成功 ${res.sent} / 失敗 ${res.failed}${res.removed > 0 ? ` / 無効な購読を削除 ${res.removed}` : ''}）`;
			}
			const subs = await api.pushSubscriptions();
			pushSubscriptionsList = subs.subscriptions ?? [];
		} catch (e) {
			error = describeError(e);
		} finally {
			pushBusy = false;
		}
	}

	async function loadTrends() {
		try {
			const res = await api.trends(5);
			trends = (res.tags ?? []).slice(0, 5);
		} catch {
			trends = [];
		}
	}

	async function loadProfilePosts() {
		if (!me) return;
		const res = await api.accountPosts(me.id, 100);
		profilePosts = res.posts ?? [];
	}

	async function loadBookmarks() {
		if (!me) return;
		bookmarksLoading = true;
		try {
			const res = await api.bookmarks(100, bookmarkFolderFilter === null ? undefined : bookmarkFolderFilter);
			bookmarkedPosts = res.posts ?? [];
			bookmarkFolders = res.folders ?? [];
			bookmarkUnfiledCount = res.unfiled_count ?? 0;
			bookmarkTotal = res.total ?? bookmarkedPosts.length;
		} catch (e) {
			error = describeError(e);
			bookmarkedPosts = [];
			bookmarkFolders = [];
			bookmarkUnfiledCount = 0;
			bookmarkTotal = 0;
		} finally {
			bookmarksLoading = false;
		}
	}

	function selectBookmarkFolder(folder: string | null) {
		bookmarkFolderFilter = folder;
		void loadBookmarks();
	}

	async function moveBookmarkToFolder(post: PostView, folder: string) {
		if (bookmarkFolderBusy) return;
		bookmarkFolderBusy = true;
		error = '';
		try {
			await api.updateBookmarkFolder(post.id, folder);
			await loadBookmarks();
		} catch (e) {
			error = describeError(e);
		} finally {
			bookmarkFolderBusy = false;
		}
	}

	async function createBookmarkFolderAndMove(post: PostView) {
		const raw = window.prompt('新しいフォルダ名（50文字以内）', '');
		if (raw === null) return;
		const name = raw.trim();
		if (!name) return;
		await moveBookmarkToFolder(post, name);
	}

	async function loadDMConversations() {
		if (!me) return;
		try {
			const res = await api.dmConversations();
			dmConversations = res.conversations ?? [];
			dmUnreadCount = res.total_unread ?? 0;
		} catch {
			// keep the previous conversation snapshot
		}
	}

	async function scrollDMMessagesIntoView() {
		await tick();
		if (dmMessagesEl) dmMessagesEl.scrollTop = dmMessagesEl.scrollHeight;
	}

	async function loadActiveDMMessages(markRead = true) {
		if (!activeDMId) return;
		dmLoading = dmMessages.length === 0;
		try {
			const res = await api.dmMessages(activeDMId, 100);
			activeDM = res.conversation;
			dmMessages = res.messages ?? [];
			if (markRead && res.conversation.unread_count > 0) {
				const readRes = await api.markDMRead(activeDMId);
				activeDM = readRes.conversation;
			}
			await loadDMConversations();
			await scrollDMMessagesIntoView();
		} catch (e) {
			error = describeError(e);
			activeDMId = null;
			activeDM = null;
			dmMessages = [];
		} finally {
			dmLoading = false;
		}
	}

	async function openDM(convOrId: DMConversation | string) {
		const id = typeof convOrId === 'string' ? convOrId : convOrId.id;
		if (typeof convOrId !== 'string') activeDM = convOrId;
		activeDMId = id;
		chatSource = 'local';
		view = 'messages';
		settingsOpen = false;
		adminOpen = false;
		dmText = '';
		dmAttachments = [];
		error = '';
		notice = '';
		await loadActiveDMMessages(true);
	}

	function closeDM() {
		activeDMId = null;
		activeDM = null;
		dmMessages = [];
		dmText = '';
		dmAttachments = [];
	}

	async function sendDM() {
		if (!activeDM || dmSending) return;
		const content = dmText.trim();
		if (!content && dmAttachments.length === 0) return;
		dmSending = true;
		error = '';
		notice = '';
		try {
			const res = await api.sendDM(activeDM.id, content, dmAttachments);
			dmMessages = [...dmMessages, res.message];
			activeDM = res.conversation;
			dmText = '';
			dmAttachments = [];
			await loadDMConversations();
			await scrollDMMessagesIntoView();
		} catch (e) {
			error = describeError(e);
		} finally {
			dmSending = false;
		}
	}

	async function onDMFile(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file || dmUploading) return;
		dmUploading = true;
		error = '';
		try {
			const res = await api.uploadMedia(file);
			dmAttachments = [
				...dmAttachments,
				{ url: res.url, media_type: res.media.content_type, description: '' }
			];
		} catch (e) {
			error = describeError(e);
		} finally {
			dmUploading = false;
		}
	}

	async function openDMCreate() {
		error = '';
		notice = '';
		dmSelectedParticipants = [];
		dmGroupTitle = '';
		try {
			const res = await api.accounts();
			dmAccounts = (res.accounts ?? []).filter((acc) => acc.id !== me?.id && !acc.disabled);
		} catch (e) {
			error = describeError(e);
			dmAccounts = [];
		}
		dmComposeOpen = true;
	}

	function toggleDMParticipant(id: string) {
		dmSelectedParticipants = dmSelectedParticipants.includes(id)
			? dmSelectedParticipants.filter((pid) => pid !== id)
			: [...dmSelectedParticipants, id];
		if (dmSelectedParticipants.length < 2) dmGroupTitle = '';
	}

	async function createDMConversation() {
		if (dmCreateBusy || dmSelectedParticipants.length === 0) return;
		dmCreateBusy = true;
		error = '';
		notice = '';
		try {
			const isGroup = dmSelectedParticipants.length > 1;
			const res = await api.createDMConversation(
				dmSelectedParticipants,
				isGroup ? dmGroupTitle.trim() || undefined : undefined
			);
			dmComposeOpen = false;
			dmSelectedParticipants = [];
			dmGroupTitle = '';
			await loadDMConversations();
			await openDM(res.conversation);
		} catch (e) {
			error = describeError(e);
		} finally {
			dmCreateBusy = false;
		}
	}

	async function deleteDM(msg: DirectMessage) {
		if (busy) return;
		if (!window.confirm('このメッセージを削除しますか？')) return;
		busy = true;
		error = '';
		try {
			await api.deleteDMMessage(msg.id);
			dmMessages = dmMessages.filter((m) => m.id !== msg.id);
			await loadDMConversations();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function integrationProviderById(id: string): IntegrationProviderInfo | undefined {
		return integrationsInfo?.providers?.find((p) => p.id === id);
	}

	async function loadIntegrations() {
		if (!me || integrationsLoading) return;
		integrationsLoading = true;
		try {
			const res = await api.integrations();
			integrationsInfo = res;
			const provider = res.providers.find((p) => p.id === 'linoa');
			if (!linoaServerUrl) linoaServerUrl = provider?.default_server_url || '';
			if (!linoaClientId) linoaClientId = provider?.default_client_id || '';
			const fluxerProvider = res.providers.find((p) => p.id === 'fluxer');
			if (!fluxerServerUrl) {
				fluxerServerUrl = fluxerProvider?.default_server_url || 'https://fluxer.com';
			}
			const zulipProvider = res.providers.find((p) => p.id === 'zulip');
			if (!zulipServerUrl) zulipServerUrl = zulipProvider?.default_server_url || '';
		} catch (e) {
			integrationError = describeError(e);
		} finally {
			integrationsLoading = false;
		}
	}

	async function loadLinoaWorkspace() {
		if (!activeExternalConnected) {
			linoaCommunities = [];
			linoaUser = null;
			return;
		}
		try {
			linoaUser =
				activeExternalProvider === 'linoa' ? await api.integrationMe('linoa') : null;
		} catch {
			linoaUser = null;
		}
		await refreshLinoaCommunities();
	}

	async function refreshLinoaCommunities() {
		if (!activeExternalConnected) return;
		linoaCommunitiesLoading = true;
		linoaWorkspaceError = '';
		try {
			const res = await api.integrationCommunities(activeExternalProvider);
			linoaCommunities = res.communities ?? [];
			if (
				linoaSelectedCommunityId &&
				!linoaCommunities.some((c) => c.community_id === linoaSelectedCommunityId)
			) {
				linoaSelectedCommunityId = null;
				linoaCommunityDetail = null;
				linoaSelectedChannelId = null;
			}
			if (linoaSelectedCommunityId) await loadLinoaCommunity(linoaSelectedCommunityId, false);
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			linoaCommunitiesLoading = false;
		}
	}

	function resetExternalWorkspace() {
		linoaCommunities = [];
		linoaSelectedCommunityId = null;
		linoaCommunityDetail = null;
		linoaSelectedChannelId = null;
		linoaChannelMessages = [];
		linoaInvites = [];
		linoaMembers = [];
		linoaCommunitySearch = '';
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		linoaCommunityModalOpen = false;
		linoaDiscoverOpen = false;
		linoaChannelModalOpen = false;
		stopLinoaPolling();
	}

	function resetZulipWorkspace() {
		zulipOrg = null;
		zulipStreams = [];
		zulipOrgLoaded = false;
		zulipSelectedStreamId = null;
		zulipTopics = [];
		zulipSelectedTopic = '';
		zulipComposeTopic = 'general';
		zulipMessages = [];
		zulipMessageText = '';
		zulipStreamSearch = '';
		zulipWorkspaceError = '';
		zulipWorkspaceNotice = '';
		zulipStreamModalOpen = false;
		stopZulipPolling();
	}

	// ---- External chat unread, notifications & retry ----

	function chatChannelKey(provider: ChatIntegrationId, channelId: string): string {
		return provider + ':' + channelId;
	}

	function chatChannelUnreadCount(provider: ChatIntegrationId, channelId: string): number {
		return chatUnreadStore.unread[chatChannelKey(provider, channelId)] ?? 0;
	}

	function chatMessageTime(message: LinoaChatMessage): number {
		if (!message.createdAt) return 0;
		const t = Date.parse(message.createdAt);
		return Number.isFinite(t) ? t : 0;
	}

	function chatActorIsMine(provider: ChatIntegrationId, actor: string): boolean {
		const handle = (actor || '').toLowerCase();
		if (!handle) return false;
		if (provider === 'zulip') {
			const mine = (zulipConnection?.external_handle || '').toLowerCase();
			return !!mine && handle === mine;
		}
		if (provider === 'linoa') {
			const mine = (linoaUser?.handle || linoaConnection?.external_handle || '').toLowerCase();
			return !!mine && handle === mine;
		}
		const mine = (fluxerConnection?.external_handle || '').toLowerCase();
		return !!mine && handle === mine;
	}

	function loadChatUnreadStore() {
		if (typeof localStorage === 'undefined') return;
		try {
			const rawValue = localStorage.getItem(CHAT_UNREAD_STORAGE_KEY);
			if (!rawValue) return;
			const parsed = JSON.parse(rawValue) as Partial<ChatUnreadStore> | null;
			if (!parsed || typeof parsed !== 'object') return;
			const read: Record<string, number> = {};
			if (parsed.read && typeof parsed.read === 'object') {
				for (const [key, value] of Object.entries(parsed.read)) {
					if (typeof value === 'number' && Number.isFinite(value) && value > 0) read[key] = value;
				}
			}
			const unread: Record<string, number> = {};
			if (parsed.unread && typeof parsed.unread === 'object') {
				for (const [key, value] of Object.entries(parsed.unread)) {
					if (typeof value === 'number' && Number.isFinite(value) && value > 0) {
						unread[key] = Math.floor(value);
					}
				}
			}
			const tracked: Partial<Record<ChatIntegrationId, ChatTrackedChannel[]>> = {};
			if (parsed.tracked && typeof parsed.tracked === 'object') {
				for (const provider of ['linoa', 'fluxer', 'zulip'] as const) {
					const rawList = (parsed.tracked as Record<string, unknown>)[provider];
					const entries = Array.isArray(rawList) ? rawList : rawList ? [rawList] : [];
					const valid: ChatTrackedChannel[] = [];
					for (const rawEntry of entries) {
						const entry = rawEntry as Partial<ChatTrackedChannel> | undefined;
						if (!entry || typeof entry.channelId !== 'string' || !entry.channelId) continue;
						const channelId = entry.channelId;
						if (valid.some((item) => item.channelId === channelId)) continue;
						valid.push({
							provider,
							channelId,
							channelName:
								typeof entry.channelName === 'string' && entry.channelName
									? entry.channelName
									: channelId,
							context: typeof entry.context === 'string' ? entry.context : '',
							updatedAt: typeof entry.updatedAt === 'number' ? entry.updatedAt : Date.now()
						});
						if (valid.length >= MAX_TRACKED_CHAT_CHANNELS) break;
					}
					if (valid.length > 0) tracked[provider] = valid;
				}
			}
			chatUnreadStore = {
				read,
				unread,
				tracked,
				desktopNotify: parsed.desktopNotify === true
			};
		} catch {
			// ignore malformed chat unread state
		}
	}

	function saveChatUnreadStore() {
		if (typeof localStorage === 'undefined') return;
		try {
			localStorage.setItem(CHAT_UNREAD_STORAGE_KEY, JSON.stringify(chatUnreadStore));
		} catch {
			// ignore storage errors
		}
	}

	function trackChatChannel(
		provider: ChatIntegrationId,
		channelId: string,
		channelName: string,
		context: string
	) {
		if (!channelId) return;
		const entry: ChatTrackedChannel = {
			provider,
			channelId,
			channelName: channelName || channelId,
			context: context || '',
			updatedAt: Date.now()
		};
		const existing = chatUnreadStore.tracked[provider] ?? [];
		const updated = [entry, ...existing.filter((item) => item.channelId !== channelId)].slice(
			0,
			MAX_TRACKED_CHAT_CHANNELS
		);
		chatUnreadStore = {
			...chatUnreadStore,
			tracked: { ...chatUnreadStore.tracked, [provider]: updated }
		};
		saveChatUnreadStore();
	}

	function clearChatUnreadForProvider(provider: ChatIntegrationId) {
		const read = { ...chatUnreadStore.read };
		const unread = { ...chatUnreadStore.unread };
		const prefix = provider + ':';
		for (const key of Object.keys(unread)) {
			if (key.startsWith(prefix)) delete unread[key];
		}
		const tracked = { ...chatUnreadStore.tracked };
		delete tracked[provider];
		chatUnreadStore = { ...chatUnreadStore, read, unread, tracked };
		saveChatUnreadStore();
	}

	function currentChatChannelVisible(provider: ChatIntegrationId, channelId: string): boolean {
		if (view !== 'messages' || chatSource !== provider) return false;
		if (provider === 'zulip') return zulipSelectedStreamId === channelId;
		return linoaSelectedChannelId === channelId;
	}

	function chatWindowFocused(): boolean {
		if (typeof document === 'undefined') return true;
		if (document.visibilityState !== 'visible') return false;
		return typeof document.hasFocus !== 'function' || document.hasFocus();
	}

	function setChatDesktopNotify(enabled: boolean) {
		if (enabled && typeof Notification !== 'undefined') {
			if (Notification.permission === 'granted') {
				chatUnreadStore = { ...chatUnreadStore, desktopNotify: true };
				saveChatUnreadStore();
				navSettingsNotice = '';
				return;
			}
			if (Notification.permission === 'denied') {
				navSettingsNotice =
					'ブラウザーで通知がブロックされています。ブラウザーの設定から許可してください。';
				chatUnreadStore = { ...chatUnreadStore, desktopNotify: false };
				saveChatUnreadStore();
				return;
			}
			void Notification.requestPermission().then((permission) => {
				const allowed = permission === 'granted';
				chatUnreadStore = { ...chatUnreadStore, desktopNotify: allowed };
				saveChatUnreadStore();
				navSettingsNotice = allowed ? '' : '通知が許可されませんでした。';
			});
			return;
		}
		if (enabled && typeof Notification === 'undefined') {
			navSettingsNotice = 'このブラウザーはデスクトップ通知に対応していません。';
		}
		chatUnreadStore = { ...chatUnreadStore, desktopNotify: false };
		saveChatUnreadStore();
	}

	function notifyChatNewMessages(
		provider: ChatIntegrationId,
		channelId: string,
		message: LinoaChatMessage
	) {
		const tracked = (chatUnreadStore.tracked[provider] ?? []).find(
			(item) => item.channelId === channelId
		);
		const providerLabel = provider === 'linoa' ? 'Linoa' : provider === 'fluxer' ? 'Fluxer' : 'Zulip';
		const channelName = tracked ? tracked.channelName : channelId;
		const channelLabel = '#' + channelName;
		const author = message.authorName || message.actor || '新しいメッセージ';
		const preview = (message.content || '').replace(/\s+/g, ' ').trim().slice(0, 120);
		notice = `${providerLabel} ${channelLabel} に新着: ${author}${preview ? ': ' + preview : ''}`;
		if (
			chatUnreadStore.desktopNotify &&
			typeof Notification !== 'undefined' &&
			Notification.permission === 'granted' &&
			typeof document !== 'undefined' &&
			document.visibilityState === 'hidden'
		) {
			try {
				const notification = new Notification(`${providerLabel} ${channelLabel}`, {
					body: `${author}${preview ? ': ' + preview : ''}`,
					tag: chatChannelKey(provider, channelId),
					icon: '/logo.png'
				});
				notification.onclick = () => {
					window.focus();
					notification.close();
				};
			} catch {
				// ignore Notification errors
			}
		}
	}

	function applyChatMessagesState(
		provider: ChatIntegrationId,
		channelId: string,
		messages: LinoaChatMessage[],
		options: { notify?: boolean } = {}
	) {
		if (!channelId) return;
		const key = chatChannelKey(provider, channelId);
		const prevRead = chatUnreadStore.read[key] ?? 0;
		const prevUnread = chatUnreadStore.unread[key] ?? 0;
		let latest = 0;
		for (const message of messages) {
			const t = chatMessageTime(message);
			if (t > latest) latest = t;
		}
		const now = Date.now();
		const viewed = currentChatChannelVisible(provider, channelId) && chatWindowFocused();
		let nextRead = prevRead;
		let nextUnread = prevUnread;
		let newestOther: LinoaChatMessage | null = null;
		if (prevRead === 0) {
			nextRead = latest || now;
			nextUnread = 0;
		} else if (viewed) {
			nextRead = Math.max(prevRead, latest || now);
			nextUnread = 0;
		} else {
			let count = 0;
			for (const message of messages) {
				if (chatActorIsMine(provider, message.actor)) continue;
				if (chatMessageTime(message) > prevRead) {
					count += 1;
					if (!newestOther || chatMessageTime(message) >= chatMessageTime(newestOther)) {
						newestOther = message;
					}
				}
			}
			nextUnread = count;
		}
		const read = { ...chatUnreadStore.read };
		const unread = { ...chatUnreadStore.unread };
		let changed = false;
		if (nextRead !== prevRead) {
			read[key] = nextRead;
			changed = true;
		}
		if (nextUnread !== prevUnread) {
			if (nextUnread > 0) unread[key] = nextUnread;
			else delete unread[key];
			changed = true;
		}
		if (changed) {
			chatUnreadStore = { ...chatUnreadStore, read, unread };
			saveChatUnreadStore();
		}
		if (options.notify && nextUnread > prevUnread && newestOther) {
			notifyChatNewMessages(provider, channelId, newestOther);
		}
	}

	async function pollTrackedChats() {
		if (chatWatchBusy || !me || typeof document === 'undefined') return;
		chatWatchBusy = true;
		try {
			for (const provider of ['linoa', 'fluxer', 'zulip'] as const) {
				const trackedList = chatUnreadStore.tracked[provider] ?? [];
				if (trackedList.length === 0) continue;
				if (!chatServiceEnabled(provider)) continue;
				if (provider === 'linoa' && !linoaConnection) continue;
				if (provider === 'fluxer' && !fluxerConnection) continue;
				if (provider === 'zulip' && !zulipConnection) continue;
				for (const tracked of trackedList) {
					if (currentChatChannelVisible(provider, tracked.channelId) && chatWindowFocused()) continue;
					try {
						const res = await api.integrationMessages(provider, tracked.channelId, { limit: 20 });
						const messages = parseLinoaMessages(res.events ?? []);
						applyChatMessagesState(provider, tracked.channelId, messages, { notify: true });
					} catch (e) {
						if (e instanceof ApiError && (e.status === 409 || e.status === 401)) {
							void loadIntegrations();
						}
					}
				}
			}
		} finally {
			chatWatchBusy = false;
		}
	}

	function handleChatFocus() {
		if (view !== 'messages' || !chatWindowFocused()) return;
		if ((chatSource === 'linoa' || chatSource === 'fluxer') && linoaSelectedChannelId) {
			applyChatMessagesState(chatSource, linoaSelectedChannelId, linoaChannelMessages);
		} else if (chatSource === 'zulip' && zulipSelectedStreamId) {
			applyChatMessagesState('zulip', zulipSelectedStreamId, zulipMessages);
		}
	}

	function startChatWatch() {
		stopChatWatch();
		if (typeof window === 'undefined') return;
		chatWatchTimer = setInterval(() => {
			void pollTrackedChats();
		}, 20000);
		window.addEventListener('focus', handleChatFocus);
		document.addEventListener('visibilitychange', handleChatFocus);
		void pollTrackedChats();
	}

	function stopChatWatch() {
		if (chatWatchTimer) {
			clearInterval(chatWatchTimer);
			chatWatchTimer = undefined;
		}
		if (typeof window !== 'undefined') {
			window.removeEventListener('focus', handleChatFocus);
		}
		if (typeof document !== 'undefined') {
			document.removeEventListener('visibilitychange', handleChatFocus);
		}
	}

	function chatSendErrorText(e: unknown): string {
		const text = describeError(e);
		if (e instanceof ApiError && e.status === 409) {
			void loadIntegrations();
			return text + ' — 設定 → 連携・Identity → チャット連携 から再接続してください。';
		}
		return text;
	}

	async function retryFailedChatSend() {
		if (!failedChatSend) return;
		const pending = failedChatSend;
		if (pending.provider === 'zulip') {
			if (!zulipSelectedStreamId || zulipSelectedStreamId !== pending.channelId || zulipSending) return;
			zulipMessageText = pending.content;
			if (pending.topic) zulipComposeTopic = pending.topic;
			await sendZulipMessage();
			return;
		}
		if ((chatSource !== 'linoa' && chatSource !== 'fluxer') || pending.provider !== chatSource) return;
		if (linoaSelectedChannelId !== pending.channelId || linoaSending) return;
		linoaMessageText = pending.content;
		await sendLinoaMessage();
	}

	function selectChatSource(source: 'local' | 'linoa' | 'fluxer' | 'zulip') {
		if (!navConfig.chatServices.includes(source)) {
			source = navConfig.chatServices[0] ?? 'local';
		}
		const previous = chatSource;
		chatSource = source;
		if (previous !== source) {
			resetExternalWorkspace();
			resetZulipWorkspace();
		}
		if (source === 'linoa' || source === 'fluxer') {
			linoaWorkspaceError = '';
			linoaWorkspaceNotice = '';
			void loadIntegrations().then(() => {
				if (activeExternalConnected && linoaCommunities.length === 0) void refreshLinoaCommunities();
				scheduleLinoaPoll();
			});
		} else if (source === 'zulip') {
			zulipWorkspaceError = '';
			zulipWorkspaceNotice = '';
			void loadIntegrations().then(async () => {
				if (zulipConnected && !zulipOrgLoaded) await loadZulipWorkspace();
				scheduleZulipPoll();
			});
		} else {
			stopLinoaPolling();
			stopZulipPolling();
			if (source === 'local') void loadDMConversations();
		}
	}

	function stopLinoaPolling() {
		if (linoaPollTimer) {
			clearTimeout(linoaPollTimer);
			linoaPollTimer = undefined;
		}
	}

	function scheduleLinoaPoll() {
		stopLinoaPolling();
		if (
			!linoaSelectedChannelId ||
			(chatSource !== 'linoa' && chatSource !== 'fluxer') ||
			view !== 'messages'
		)
			return;
		linoaPollTimer = setTimeout(async () => {
			if (
				view === 'messages' &&
				(chatSource === 'linoa' || chatSource === 'fluxer') &&
				linoaSelectedChannelId &&
				!linoaMessagesLoading
			) {
				await loadLinoaMessages(false);
			}
			scheduleLinoaPoll();
		}, 8000);
	}

	async function selectLinoaCommunity(communityId: string, load = true) {
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		linoaSelectedCommunityId = communityId || null;
		linoaSelectedChannelId = null;
		linoaCommunityDetail = null;
		linoaInvites = [];
		linoaMembers = [];
		linoaChannelMessages = [];
		stopLinoaPolling();
		if (!communityId) return;
		if (load) await loadLinoaCommunity(communityId);
	}

	async function loadLinoaCommunity(communityId: string, showLoading = true) {
		if (!activeExternalConnected || !communityId) return;
		if (showLoading) linoaCommunityLoading = true;
		const provider = activeExternalProvider;
		try {
			const [detail, invitesRes, membersRes] = await Promise.all([
				api.integrationCommunity(provider, communityId),
				api.integrationInvites(provider, communityId).catch(() => ({ invites: [] as LinoaInvite[] })),
				api.integrationMembers(provider, communityId, 100).catch(() => ({ members: [] as LinoaMember[] }))
			]);
			linoaCommunityDetail = detail;
			linoaInvites = invitesRes.invites ?? [];
			linoaMembers = membersRes.members ?? [];
			const idx = linoaCommunities.findIndex((c) => c.community_id === communityId);
			if (idx >= 0) {
				const merged = { ...linoaCommunities[idx], ...detail.community };
				linoaCommunities = [
					...linoaCommunities.slice(0, idx),
					merged,
					...linoaCommunities.slice(idx + 1)
				];
			}
			if (
				linoaSelectedChannelId &&
				!(detail.community.channels ?? []).some((c) => c.channel_id === linoaSelectedChannelId)
			) {
				linoaSelectedChannelId = null;
			}
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			linoaCommunityLoading = false;
		}
	}

	function linoaMessageIsMine(actor: string): boolean {
		const myHandle =
			(activeExternalProvider === 'linoa' ? linoaUser?.handle : '') ||
			activeExternalConnection?.external_handle ||
			(activeExternalProvider === 'linoa' ? linoaConnection?.external_handle : '') ||
			'';
		return !!myHandle && actor.toLowerCase() === myHandle.toLowerCase();
	}

	function linoaDisplayName(actor: string): string {
		const member = linoaMembers.find(
			(m) => (m.user.handle || '').toLowerCase() === (actor || '').toLowerCase()
		);
		if (member) return linoaMemberName(member);
		return actor ? actor.split('@')[0] : '不明';
	}

	function linoaMemberName(member: LinoaMember): string {
		return member.user.profile?.display_name || member.user.handle || member.user.user_id;
	}

	function linoaVisibilityLabel(value?: string): string {
		if (value === 'public') return '公開';
		if (value === 'unlisted') return '非公開（一覧外）';
		if (value === 'restricted') return '制限付き';
		return value || '-';
	}

	function linoaJoinPolicyLabel(value?: string): string {
		if (value === 'open') return '誰でも参加';
		if (value === 'invite') return '招待制';
		if (value === 'approval') return '承認制';
		return value || '-';
	}

	function parseLinoaMessages(events: LinoaEvent[]): LinoaChatMessage[] {
		const byId = new Map<string, LinoaChatMessage>();
		const order: string[] = [];
		for (const ev of events) {
			const payload = ev.payload ?? {};
			if (ev.type === 'message.created') {
				const item: LinoaChatMessage = {
					id: ev.event_id,
					actor: ev.actor || '',
					content: typeof payload.content === 'string' ? payload.content : '',
					createdAt: ev.created_at || '',
					seq: ev.seq,
					authorName: typeof payload.author_name === 'string' ? payload.author_name : undefined,
					topic: typeof payload.topic === 'string' ? payload.topic : undefined
				};
				if (!byId.has(item.id)) order.push(item.id);
				byId.set(item.id, item);
			} else if (ev.type === 'message.edited') {
				const target = typeof payload.target_event_id === 'string' ? payload.target_event_id : '';
				const existing = byId.get(target);
				if (existing) {
					if (typeof payload.content === 'string') existing.content = payload.content;
					existing.edited = true;
				}
			} else if (ev.type === 'message.deleted') {
				const target = typeof payload.target_event_id === 'string' ? payload.target_event_id : '';
				if (target) byId.delete(target);
			}
		}
		return order.filter((id) => byId.has(id)).map((id) => byId.get(id)!);
	}

	async function loadLinoaMessages(scroll = false) {
		if (!activeExternalConnected || !linoaSelectedChannelId) return;
		const provider = activeExternalProvider;
		const channelId = linoaSelectedChannelId;
		linoaMessagesLoading = true;
		try {
			const res = await api.integrationMessages(provider, channelId, {
				limit: 100
			});
			linoaChannelMessages = parseLinoaMessages(res.events ?? []);
			applyChatMessagesState(provider, channelId, linoaChannelMessages, { notify: true });
			linoaWorkspaceError = '';
			if (scroll) {
				await tick();
				if (linoaMessagesEl) linoaMessagesEl.scrollTop = linoaMessagesEl.scrollHeight;
			}
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			linoaMessagesLoading = false;
			scheduleLinoaPoll();
		}
	}

	function openLinoaCommunityOverview() {
		linoaSelectedChannelId = null;
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		stopLinoaPolling();
	}

	async function openLinoaChannel(channel: LinoaChannel) {
		if (linoaSelectedChannelId !== channel.channel_id) failedChatSend = null;
		linoaSelectedChannelId = channel.channel_id;
		trackChatChannel(
			activeExternalProvider,
			channel.channel_id,
			channel.name || channel.channel_id,
			linoaSelectedCommunity?.name || activeExternalLabel
		);
		linoaChannelMessages = [];
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		await loadLinoaMessages(true);
	}

	async function sendLinoaMessage() {
		if (!linoaSelectedChannelId || linoaSending) return;
		const provider = activeExternalProvider;
		const channelId = linoaSelectedChannelId;
		const content = linoaMessageText.trim();
		if (!content) return;
		linoaSending = true;
		linoaWorkspaceError = '';
		try {
			await api.integrationSendMessage(provider, channelId, content);
			linoaMessageText = '';
			if (
				failedChatSend &&
				failedChatSend.provider === provider &&
				failedChatSend.channelId === channelId
			) {
				failedChatSend = null;
			}
			await loadLinoaMessages(true);
		} catch (e) {
			linoaWorkspaceError = chatSendErrorText(e);
			failedChatSend = { provider, channelId, content };
		} finally {
			linoaSending = false;
		}
	}

	async function deleteLinoaMessage(msg: LinoaChatMessage) {
		if (busy) return;
		if (!window.confirm('このメッセージを ' + activeExternalLabel + ' から削除しますか？')) return;
		busy = true;
		linoaWorkspaceError = '';
		try {
			await api.integrationDeleteMessage(
				activeExternalProvider,
				msg.id,
				activeExternalProvider === 'fluxer' ? (linoaSelectedChannelId ?? undefined) : undefined
			);
			if (linoaSelectedChannelId) await loadLinoaMessages(false);
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			busy = false;
		}
	}

	function openLinoaCreateCommunity() {
		linoaCommunityEditingId = null;
		linoaCommunityName = '';
		linoaCommunityLocalpart = '';
		linoaCommunityDescription = '';
		linoaCommunityVisibility = 'public';
		linoaCommunityJoinPolicy = 'invite';
		linoaCommunityModalOpen = true;
	}

	function openLinoaEditCommunity(community: LinoaCommunity) {
		linoaCommunityEditingId = community.community_id;
		linoaCommunityName = community.name || '';
		linoaCommunityLocalpart = '';
		linoaCommunityDescription = community.description || '';
		linoaCommunityVisibility = community.visibility || 'public';
		linoaCommunityJoinPolicy = community.join_policy || 'invite';
		linoaCommunityModalOpen = true;
	}

	async function saveLinoaCommunity() {
		if (linoaCommunityBusy || !linoaCommunityName.trim()) return;
		linoaCommunityBusy = true;
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		try {
			if (linoaCommunityEditingId) {
				const res = await api.integrationUpdateCommunity(activeExternalProvider, linoaCommunityEditingId, {
					name: linoaCommunityName.trim(),
					description: linoaCommunityDescription.trim(),
					visibility: linoaCommunityVisibility,
					join_policy: linoaCommunityJoinPolicy
				});
				linoaCommunityModalOpen = false;
				await refreshLinoaCommunities();
				if (linoaSelectedCommunityId === linoaCommunityEditingId) {
					await loadLinoaCommunity(linoaCommunityEditingId);
				}
				linoaWorkspaceNotice = activeExternalCommunityLabel + '「' + (res.community?.name || linoaCommunityName.trim()) + '」を更新しました';
			} else {
				const body: Record<string, unknown> = {
					name: linoaCommunityName.trim(),
					description: linoaCommunityDescription.trim(),
					visibility: linoaCommunityVisibility,
					join_policy: linoaCommunityJoinPolicy
				};
				const localpart = linoaCommunityLocalpart.trim();
				if (localpart) body.localpart = localpart;
				const res = await api.integrationCreateCommunity(activeExternalProvider, body);
				linoaCommunityModalOpen = false;
				await refreshLinoaCommunities();
				if (res.community?.community_id) {
					await selectLinoaCommunity(res.community.community_id);
					linoaWorkspaceNotice = activeExternalCommunityLabel + '「' + res.community.name + '」を作成しました';
				}
			}
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			linoaCommunityBusy = false;
		}
	}

	async function deleteLinoaCommunity(community: LinoaCommunity) {
		if (busy) return;
		if (!window.confirm(activeExternalLabel + ' ' + activeExternalCommunityLabel + '「' + community.name + '」を削除しますか？この操作は取り消せません。')) return;
		busy = true;
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		try {
			await api.integrationDeleteCommunity(activeExternalProvider, community.community_id);
			if (linoaSelectedCommunityId === community.community_id) {
				linoaSelectedCommunityId = null;
				linoaSelectedChannelId = null;
				linoaCommunityDetail = null;
				linoaInvites = [];
				linoaMembers = [];
				stopLinoaPolling();
			}
			await refreshLinoaCommunities();
			linoaWorkspaceNotice = activeExternalCommunityLabel + '「' + community.name + '」を削除しました';
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function leaveLinoaCommunity(community: LinoaCommunity) {
		if (busy) return;
		if (!window.confirm(activeExternalLabel + ' ' + activeExternalCommunityLabel + '「' + community.name + '」から退出しますか？')) return;
		busy = true;
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		try {
			await api.integrationLeaveCommunity(activeExternalProvider, community.community_id);
			linoaSelectedCommunityId = null;
			linoaSelectedChannelId = null;
			linoaCommunityDetail = null;
			linoaInvites = [];
			linoaMembers = [];
			stopLinoaPolling();
			await refreshLinoaCommunities();
			linoaWorkspaceNotice = activeExternalCommunityLabel + '「' + community.name + '」から退出しました';
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function openLinoaDiscover() {
		linoaDiscoverOpen = true;
		linoaDiscoverQuery = '';
		linoaDiscoverResults = [];
		linoaDiscoverInviteCode = '';
		linoaDiscoverError = '';
		await searchLinoaDiscover();
	}

	async function searchLinoaDiscover() {
		if (!activeExternalConnected) return;
		linoaDiscoverLoading = true;
		linoaDiscoverError = '';
		try {
			const res = await api.integrationDiscover(activeExternalProvider, linoaDiscoverQuery.trim());
			linoaDiscoverResults = res.communities ?? [];
		} catch (e) {
			linoaDiscoverError = describeError(e);
			linoaDiscoverResults = [];
		} finally {
			linoaDiscoverLoading = false;
		}
	}

	async function joinLinoaCommunity(community: LinoaCommunity) {
		if (linoaDiscoverBusy) return;
		linoaDiscoverBusy = true;
		linoaDiscoverError = '';
		linoaWorkspaceNotice = '';
		try {
			const code = linoaDiscoverInviteCode.trim();
			const res = await api.integrationJoinCommunity(activeExternalProvider, community.community_id, {
				invite_code: code || null,
				message: null
			});
			linoaDiscoverOpen = false;
			await refreshLinoaCommunities();
			if (res.status === 'pending') {
				linoaWorkspaceNotice = '「' + community.name + '」への参加申請を送信しました（承認待ち）。';
			} else {
				await selectLinoaCommunity(community.community_id);
				linoaWorkspaceNotice = '「' + community.name + '」に参加しました。';
			}
		} catch (e) {
			linoaDiscoverError = describeError(e);
		} finally {
			linoaDiscoverBusy = false;
		}
	}

	function openLinoaCreateChannel() {
		linoaChannelEditingId = null;
		linoaChannelName = '';
		linoaChannelTopic = '';
		linoaChannelVisibility = 'public';
		linoaChannelSlowmode = '0';
		linoaChannelModalOpen = true;
	}

	function openLinoaEditChannel(channel: LinoaChannel) {
		linoaChannelEditingId = channel.channel_id;
		linoaChannelName = channel.name || '';
		linoaChannelTopic = channel.topic || '';
		linoaChannelVisibility = channel.visibility || 'public';
		linoaChannelSlowmode = String(channel.slowmode_seconds ?? 0);
		linoaChannelModalOpen = true;
	}

	async function saveLinoaChannel() {
		if (!linoaSelectedCommunityId || linoaChannelBusy || !linoaChannelName.trim()) return;
		linoaChannelBusy = true;
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		try {
			const slowmode = Math.max(0, Math.min(21600, parseInt(linoaChannelSlowmode || '0', 10) || 0));
			const payload = {
				name: linoaChannelName.trim(),
				topic: linoaChannelTopic.trim(),
				visibility: linoaChannelVisibility,
				slowmode_seconds: slowmode
			};
			if (linoaChannelEditingId) {
				await api.integrationUpdateChannel(activeExternalProvider, linoaChannelEditingId, payload);
				linoaWorkspaceNotice = 'チャンネル「' + payload.name + '」を更新しました';
			} else {
				await api.integrationCreateChannel(activeExternalProvider, linoaSelectedCommunityId, payload);
				linoaWorkspaceNotice = 'チャンネル「' + payload.name + '」を作成しました';
			}
			linoaChannelModalOpen = false;
			await loadLinoaCommunity(linoaSelectedCommunityId);
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			linoaChannelBusy = false;
		}
	}

	async function deleteLinoaChannel(channel: LinoaChannel) {
		if (!linoaSelectedCommunityId || busy) return;
		if (!window.confirm('チャンネル「#' + channel.name + '」を削除しますか？')) return;
		busy = true;
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		try {
			await api.integrationDeleteChannel(activeExternalProvider, channel.channel_id);
			if (linoaSelectedChannelId === channel.channel_id) {
				linoaSelectedChannelId = null;
				stopLinoaPolling();
			}
			await loadLinoaCommunity(linoaSelectedCommunityId);
			linoaWorkspaceNotice = 'チャンネル「#' + channel.name + '」を削除しました';
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function createLinoaInvite() {
		if (!linoaSelectedCommunityId || linoaInviteBusy) return;
		linoaInviteBusy = true;
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		try {
			const maxUses = Math.max(0, parseInt(linoaInviteMaxUses || '0', 10) || 0);
			const expiresAt = linoaInviteExpiresAt.trim() || null;
			await api.integrationCreateInvite(activeExternalProvider, linoaSelectedCommunityId, {
				max_uses: maxUses,
				expires_at: expiresAt
			});
			linoaInviteMaxUses = '0';
			linoaInviteExpiresAt = '';
			await loadLinoaCommunity(linoaSelectedCommunityId, false);
			linoaWorkspaceNotice = '招待コードを発行しました';
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			linoaInviteBusy = false;
		}
	}

	async function revokeLinoaInvite(invite: LinoaInvite) {
		if (!linoaSelectedCommunityId || busy) return;
		if (!window.confirm('この招待コードを失効させますか？')) return;
		busy = true;
		linoaWorkspaceError = '';
		linoaWorkspaceNotice = '';
		try {
			await api.integrationRevokeInvite(activeExternalProvider, linoaSelectedCommunityId, invite.invite_id);
			await loadLinoaCommunity(linoaSelectedCommunityId, false);
			linoaWorkspaceNotice = '招待コードを失効させました';
		} catch (e) {
			linoaWorkspaceError = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function copyLinoaInvite(invite: LinoaInvite) {
		try {
			await navigator.clipboard.writeText(invite.url || invite.code);
			linoaWorkspaceNotice = '招待リンクをコピーしました';
		} catch {
			linoaWorkspaceError = 'クリップボードにコピーできませんでした';
		}
	}

	async function copyToClipboard(text: string, noticeMessage = 'コピーしました') {
		try {
			await navigator.clipboard.writeText(text);
			integrationNotice = noticeMessage;
			integrationError = '';
		} catch {
			integrationError = 'クリップボードにコピーできませんでした';
		}
	}

	async function startLinoaConnect() {
		if (integrationBusy) return;
		integrationBusy = true;
		integrationError = '';
		integrationNotice = '';
		let popup: Window | null = null;
		try {
			try {
				popup = window.open('about:blank', 'knotia-linoa-oauth', 'width=560,height=720,menubar=no,toolbar=no');
			} catch {
				popup = null;
			}
			const serverUrl = linoaServerUrl.trim() || linoaProviderInfo?.default_server_url || '';
			const clientId = linoaClientId.trim() || linoaProviderInfo?.default_client_id || '';
			const res = await api.integrationConnect('linoa', {
				server_url: serverUrl,
				client_id: clientId,
				frontend_base: window.location.origin,
				popup: true
			});
			if (popup) {
				popup.location.href = res.authorize_url;
				integrationNotice = 'Linoa の認可画面でアクセスを許可してください。完了すると自動的に反映されます。';
			} else {
				window.location.href = res.authorize_url;
				return;
			}
		} catch (e) {
			if (popup) popup.close();
			integrationError = describeError(e);
		} finally {
			integrationBusy = false;
		}
	}

	async function disconnectLinoa() {
		if (integrationBusy) return;
		if (!window.confirm('Linoa との接続を解除しますか？KNOTIA から Linoa のコミュニティ管理・チャットにアクセスできなくなります。')) return;
		integrationBusy = true;
		integrationError = '';
		integrationNotice = '';
		try {
			await api.integrationDisconnect('linoa');
			integrationNotice = 'Linoa との接続を解除しました';
			linoaCommunities = [];
			linoaUser = null;
			linoaSelectedCommunityId = null;
			linoaSelectedChannelId = null;
			linoaCommunityDetail = null;
			linoaChannelMessages = [];
			linoaInvites = [];
			linoaMembers = [];
			stopLinoaPolling();
			integrationsInfo = null;
			await loadIntegrations();
		} catch (e) {
			integrationError = describeError(e);
		} finally {
			integrationBusy = false;
		}
	}

	async function startFluxerConnect() {
		if (fluxerBusy) return;
		fluxerBusy = true;
		integrationError = '';
		integrationNotice = '';
		try {
			const serverUrl = fluxerServerUrl.trim() || fluxerProviderInfo?.default_server_url || '';
			await api.integrationConnectCredentials('fluxer', {
				server_url: serverUrl,
				token: fluxerToken.trim(),
				token_kind: fluxerTokenKind
			});
			fluxerToken = '';
			integrationNotice = 'Fluxer に接続しました';
			integrationsInfo = null;
			await loadIntegrations();
			if (chatSource === 'fluxer') {
				resetExternalWorkspace();
				await refreshLinoaCommunities();
			}
		} catch (e) {
			integrationError = describeError(e);
		} finally {
			fluxerBusy = false;
		}
	}

	async function disconnectFluxer() {
		if (fluxerBusy) return;
		if (!window.confirm('Fluxer との接続を解除しますか？')) return;
		fluxerBusy = true;
		integrationError = '';
		integrationNotice = '';
		try {
			await api.integrationDisconnect('fluxer');
			integrationNotice = 'Fluxer との接続を解除しました';
			if (chatSource === 'fluxer') resetExternalWorkspace();
			integrationsInfo = null;
			await loadIntegrations();
		} catch (e) {
			integrationError = describeError(e);
		} finally {
			fluxerBusy = false;
		}
	}

	async function startZulipConnect() {
		if (zulipBusy) return;
		zulipBusy = true;
		integrationError = '';
		integrationNotice = '';
		try {
			const serverUrl = zulipServerUrl.trim() || zulipProviderInfo?.default_server_url || '';
			await api.integrationConnectCredentials('zulip', {
				server_url: serverUrl,
				email: zulipEmail.trim(),
				api_key: zulipApiKey.trim()
			});
			zulipApiKey = '';
			integrationNotice = 'Zulip に接続しました';
			integrationsInfo = null;
			await loadIntegrations();
			if (chatSource === 'zulip') {
				resetZulipWorkspace();
				await loadZulipWorkspace();
			}
		} catch (e) {
			integrationError = describeError(e);
		} finally {
			zulipBusy = false;
		}
	}

	async function disconnectZulip() {
		if (zulipBusy) return;
		if (!window.confirm('Zulip との接続を解除しますか？')) return;
		zulipBusy = true;
		integrationError = '';
		integrationNotice = '';
		try {
			await api.integrationDisconnect('zulip');
			integrationNotice = 'Zulip との接続を解除しました';
			if (chatSource === 'zulip') resetZulipWorkspace();
			integrationsInfo = null;
			await loadIntegrations();
		} catch (e) {
			integrationError = describeError(e);
		} finally {
			zulipBusy = false;
		}
	}

	function stopZulipPolling() {
		if (zulipPollTimer) {
			clearTimeout(zulipPollTimer);
			zulipPollTimer = undefined;
		}
	}

	function scheduleZulipPoll() {
		stopZulipPolling();
		if (!zulipSelectedStreamId || chatSource !== 'zulip' || view !== 'messages') return;
		zulipPollTimer = setTimeout(async () => {
			if (
				view === 'messages' &&
				chatSource === 'zulip' &&
				zulipSelectedStreamId &&
				!zulipMessagesLoading
			) {
				await loadZulipMessages(false);
			}
			scheduleZulipPoll();
		}, 8000);
	}

	async function loadZulipWorkspace() {
		if (!zulipConnected) {
			zulipOrg = null;
			zulipStreams = [];
			zulipOrgLoaded = false;
			zulipSelectedStreamId = null;
			zulipTopics = [];
			zulipMessages = [];
			return;
		}
		zulipStreamsLoading = true;
		zulipWorkspaceError = '';
		try {
			const res = await api.integrationCommunities('zulip');
			const org = res.communities?.[0] ?? null;
			zulipOrg = org;
			zulipStreams = org?.channels ?? [];
			zulipOrgLoaded = true;
			if (
				zulipSelectedStreamId &&
				!zulipStreams.some((stream) => stream.channel_id === zulipSelectedStreamId)
			) {
				zulipSelectedStreamId = null;
				zulipTopics = [];
				zulipMessages = [];
				stopZulipPolling();
			}
		} catch (e) {
			zulipWorkspaceError = describeError(e);
		} finally {
			zulipStreamsLoading = false;
		}
	}

	async function selectZulipStream(stream: LinoaChannel) {
		if (zulipSelectedStreamId !== stream.channel_id) failedChatSend = null;
		zulipSelectedStreamId = stream.channel_id;
		trackChatChannel('zulip', stream.channel_id, stream.name || stream.channel_id, 'Zulip');
		zulipSelectedTopic = '';
		zulipComposeTopic = 'general';
		zulipTopics = [];
		zulipMessages = [];
		zulipWorkspaceError = '';
		zulipWorkspaceNotice = '';
		await Promise.all([loadZulipTopics(stream.channel_id), loadZulipMessages(true)]);
	}

	async function loadZulipTopics(streamId: string) {
		try {
			const res = await api.integrationTopics('zulip', streamId);
			zulipTopics = res.topics ?? [];
		} catch {
			zulipTopics = [];
		}
	}

	async function loadZulipMessages(scroll = false) {
		if (!zulipConnected || !zulipSelectedStreamId) return;
		const streamId = zulipSelectedStreamId;
		zulipMessagesLoading = true;
		try {
			const res = await api.integrationMessages('zulip', streamId, {
				limit: 100,
				topic: zulipSelectedTopic || undefined
			});
			zulipMessages = parseLinoaMessages(res.events ?? []);
			applyChatMessagesState('zulip', streamId, zulipMessages, { notify: true });
			zulipWorkspaceError = '';
			if (scroll) {
				await tick();
				if (zulipMessagesEl) zulipMessagesEl.scrollTop = zulipMessagesEl.scrollHeight;
			}
		} catch (e) {
			zulipWorkspaceError = describeError(e);
		} finally {
			zulipMessagesLoading = false;
			scheduleZulipPoll();
		}
	}

	function zulipFilterTopic(topic: string) {
		zulipSelectedTopic = topic;
		if (topic) zulipComposeTopic = topic;
		void loadZulipMessages(true);
	}

	function zulipMessageIsMine(actor: string): boolean {
		const myHandle = zulipConnection?.external_handle || '';
		return !!myHandle && actor.toLowerCase() === myHandle.toLowerCase();
	}

	async function sendZulipMessage() {
		if (!zulipSelectedStreamId || zulipSending) return;
		const channelId = zulipSelectedStreamId;
		const content = zulipMessageText.trim();
		if (!content) return;
		const topic = zulipComposeTopic.trim() || 'general';
		zulipSending = true;
		zulipWorkspaceError = '';
		try {
			await api.integrationSendMessage('zulip', channelId, content, topic);
			zulipMessageText = '';
			if (
				failedChatSend &&
				failedChatSend.provider === 'zulip' &&
				failedChatSend.channelId === channelId
			) {
				failedChatSend = null;
			}
			if (zulipSelectedTopic && zulipSelectedTopic !== topic) zulipSelectedTopic = topic;
			await loadZulipMessages(true);
			if (!zulipTopics.some((item) => item.name === topic)) {
				void loadZulipTopics(channelId);
			}
		} catch (e) {
			zulipWorkspaceError = chatSendErrorText(e);
			failedChatSend = { provider: 'zulip', channelId, content, topic };
		} finally {
			zulipSending = false;
		}
	}

	async function deleteZulipMessage(msg: LinoaChatMessage) {
		if (busy) return;
		if (!window.confirm('このメッセージを Zulip から削除しますか？')) return;
		busy = true;
		zulipWorkspaceError = '';
		try {
			await api.integrationDeleteMessage('zulip', msg.id);
			if (zulipSelectedStreamId) await loadZulipMessages(false);
		} catch (e) {
			zulipWorkspaceError = describeError(e);
		} finally {
			busy = false;
		}
	}

	function openZulipCreateStream() {
		zulipStreamEditingId = null;
		zulipStreamName = '';
		zulipStreamDescription = '';
		zulipStreamModalOpen = true;
	}

	function openZulipEditStream(stream: LinoaChannel) {
		zulipStreamEditingId = stream.channel_id;
		zulipStreamName = stream.name || '';
		zulipStreamDescription = stream.topic || '';
		zulipStreamModalOpen = true;
	}

	async function saveZulipStream() {
		if (zulipStreamBusy || !zulipStreamName.trim()) return;
		zulipStreamBusy = true;
		zulipWorkspaceError = '';
		zulipWorkspaceNotice = '';
		try {
			const payload = {
				name: zulipStreamName.trim(),
				topic: zulipStreamDescription.trim()
			};
			if (zulipStreamEditingId) {
				const editingId = zulipStreamEditingId;
				await api.integrationUpdateChannel('zulip', editingId, payload);
				zulipStreamModalOpen = false;
				await loadZulipWorkspace();
				zulipWorkspaceNotice = 'チャンネル「' + payload.name + '」を更新しました';
				if (zulipSelectedStreamId === editingId) await loadZulipMessages(false);
			} else {
				const res = await api.integrationCreateChannel('zulip', 'org', payload);
				zulipStreamModalOpen = false;
				await loadZulipWorkspace();
				zulipWorkspaceNotice = 'チャンネル「' + payload.name + '」を作成しました';
				if (res.channel?.channel_id) await selectZulipStream(res.channel);
			}
		} catch (e) {
			zulipWorkspaceError = describeError(e);
		} finally {
			zulipStreamBusy = false;
		}
	}

	async function deleteZulipStream(stream: LinoaChannel) {
		if (zulipStreamBusy) return;
		if (!window.confirm('Zulip チャンネル「#' + stream.name + '」をアーカイブしますか？')) return;
		zulipStreamBusy = true;
		zulipWorkspaceError = '';
		zulipWorkspaceNotice = '';
		try {
			await api.integrationDeleteChannel('zulip', stream.channel_id);
			if (zulipSelectedStreamId === stream.channel_id) {
				zulipSelectedStreamId = null;
				zulipTopics = [];
				zulipMessages = [];
				stopZulipPolling();
			}
			zulipStreamModalOpen = false;
			await loadZulipWorkspace();
			zulipWorkspaceNotice = 'チャンネル「#' + stream.name + '」をアーカイブしました';
		} catch (e) {
			zulipWorkspaceError = describeError(e);
		} finally {
			zulipStreamBusy = false;
		}
	}

	function handleIntegrationMessage(event: MessageEvent) {
		const data = event.data as
			| { type?: string; provider?: string; status?: string; message?: string }
			| null
			| undefined;
		if (!data || data.type !== 'knotia-integration' || data.provider !== 'linoa') return;
		if (data.status === 'connected') {
			integrationError = '';
			integrationNotice = 'Linoa に接続しました';
			void loadIntegrations().then(() => {
				void loadLinoaWorkspace();
				if (settingsOpen) selectSettingsSection('links', 'chats');
				else if (view === 'messages') {
					ensureChatServiceVisible('linoa');
					chatSource = 'linoa';
					scheduleLinoaPoll();
				}
			});
		} else {
			integrationNotice = '';
			integrationError = 'Linoa への接続に失敗しました: ' + (data.message || '不明なエラー');
			if (settingsOpen) selectSettingsSection('links', 'chats');
		}
	}

	async function loadSafety() {
		try {
			const [m, b] = await Promise.all([api.mutes(), api.blocks()]);
			mutedAccounts = m.accounts ?? [];
			mutedKeywords = m.keywords ?? [];
			mutedThreads = m.threads ?? [];
			blockedAccounts = b.blocks ?? [];
		} catch {
			mutedAccounts = [];
			mutedKeywords = [];
			mutedThreads = [];
			blockedAccounts = [];
		}
	}

	async function addMuteKeyword() {
		const keyword = muteKeywordInput.trim();
		if (!keyword || !me || safetyBusy) return;
		safetyBusy = true;
		error = '';
		notice = '';
		try {
			await api.createMute({ kind: 'keyword', keyword });
			muteKeywordInput = '';
			await loadSafety();
			notice = `キーワード「${keyword}」をミュートしました`;
			await reloadAfterSafetyChange();
		} catch (e) {
			error = describeError(e);
		} finally {
			safetyBusy = false;
		}
	}

	async function removeMute(m: MuteInfo) {
		if (safetyBusy) return;
		safetyBusy = true;
		error = '';
		notice = '';
		try {
			await api.deleteMute(m.id);
			await loadSafety();
			notice =
				m.kind === 'keyword'
					? `キーワード「${m.keyword}」のミュートを解除しました`
					: m.kind === 'thread'
						? '会話のミュートを解除しました'
						: 'アカウントのミュートを解除しました';
			await reloadAfterSafetyChange();
		} catch (e) {
			error = describeError(e);
		} finally {
			safetyBusy = false;
		}
	}

	async function removeBlock(b: BlockInfo) {
		if (safetyBusy) return;
		safetyBusy = true;
		error = '';
		notice = '';
		try {
			await api.deleteBlock(b.id);
			await loadSafety();
			notice = 'ブロックを解除しました';
			await reloadAfterSafetyChange();
		} catch (e) {
			error = describeError(e);
		} finally {
			safetyBusy = false;
		}
	}

	async function loadFeeds() {
		try {
			const [list, items] = await Promise.all([api.feeds(), api.feedItems(50)]);
			feeds = list.feeds ?? [];
			feedPosts = items.posts ?? [];
		} catch {
			feeds = [];
			feedPosts = [];
		}
	}

	function refreshConcrntDetails() {
		concrntIdentityDetails = null;
		if (!isValidConcrntCredential(concrntIdentityKey)) return;
		try {
			const cred = parseConcrntCredential(concrntIdentityKey);
			const signed = signConcrntDocument(
				{
					kind: 'record',
					key: `cckv://${cred.ccid}/concrnt.world/profiles/main/posts/knotia-self-test`,
					value: { body: 'KNOTIA key self-test' }
				},
				cred
			);
			const recovered = recoverConcrntSigner(signed);
			const selfTest =
				/^[0-9a-f]{130}$/.test(signed.proof.signature) &&
				(cred.kind === 'subkey'
					? signed.proof.type === 'concrnt-ecrecover-subkey' &&
						signed.proof.key === `cckv://${cred.ccid}/keys/${cred.ckid}` &&
						recovered.ckid === cred.ckid
					: signed.proof.type === 'concrnt-ecrecover-direct' && recovered.ccid === cred.ccid);
			concrntIdentityDetails = {
				kind: cred.kind,
				ccid: cred.ccid,
				ckid: cred.kind === 'subkey' ? cred.ckid : undefined,
				domain: cred.kind === 'subkey' ? cred.domain : undefined,
				selfTest,
				proofType: signed.proof.type,
				keyURI: signed.proof.key
			};
		} catch {
			concrntIdentityDetails = null;
		}
	}

	function loadConcrntIdentity() {
		if (typeof localStorage === 'undefined') return;
		concrntIdentityCCID = localStorage.getItem('knotia-concrnt-ccid') ?? '';
		const storedKey = localStorage.getItem('knotia-concrnt-key') ?? '';
		concrntSavedKey = storedKey;
		concrntIdentityKey = storedKey;
		concrntIdentityKind = '';
		concrntTargetURI = localStorage.getItem('knotia-concrnt-community') ?? '';
		if (isValidConcrntCredential(concrntIdentityKey)) {
			try {
				const cred = parseConcrntCredential(concrntIdentityKey);
				concrntIdentityCCID = cred.ccid;
				concrntIdentityKind = cred.kind;
			} catch {
				// keep stored CCID
			}
		}
		refreshConcrntDetails();
	}

	function selectConcrntCommunity(community: CommunityInfo) {
		concrntTargetURI = community.uri;
		localStorage.setItem('knotia-concrnt-community', community.uri);
		concrntNotice = `「${community.name || community.shortname || community.uri}」を投稿先に設定しました。ホームの投稿欄からもこのコミュニティへ投稿できます。`;
	}

	function setConcrntTargetByURI(uri: string) {
		if (!uri) {
			concrntTargetURI = '';
			localStorage.removeItem('knotia-concrnt-community');
			return;
		}
		const community = concrntCommunities.find((item) => item.uri === uri) ?? { uri, protocol: 'concrnt' };
		selectConcrntCommunity(community);
	}

	function clearConcrntTarget() {
		concrntTargetURI = '';
		localStorage.removeItem('knotia-concrnt-community');
		concrntNotice = 'Concrnt の投稿先を解除しました。';
	}

	async function commitConcrntText(text: string, communityURI: string) {
		let cred: ConcrntCredential;
		try {
			cred = parseConcrntCredential(concrntIdentityKey);
		} catch (e) {
			throw new Error(e instanceof Error ? e.message : 'Concrnt のキーが無効です');
		}
		if (concrntIdentityCCID.trim() && concrntIdentityCCID.trim().toLowerCase() !== cred.ccid) {
			throw new Error('Concrnt Identity の CCID とキーが一致しません');
		}
		const ccid = cred.ccid;
		const timestamp = new Date();
		const postId = newConcrntCDID(text, timestamp);
		const document = {
			kind: 'record',
			key: `cckv://${ccid}/concrnt.world/profiles/main/posts/${postId}`,
			schema: 'https://schema.concrnt.world/m/markdown.json',
			value: { body: text, emojis: {} },
			author: ccid,
			distributes: [`cckv://${ccid}/concrnt.world/profiles/main/home-timeline`, communityURI],
			createdAt: timestamp.toISOString()
		};
		const signed = signConcrntDocument(document, cred);
		await api.concrntCommit(signed as unknown as Record<string, unknown>);
		return { postId, key: document.key };
	}

	async function commitConcrntDelete(targetKey: string) {
		let cred: ConcrntCredential;
		try {
			cred = parseConcrntCredential(concrntIdentityKey);
		} catch (e) {
			throw new Error(e instanceof Error ? e.message : 'Concrnt のキーが無効です');
		}
		if (concrntIdentityCCID.trim() && concrntIdentityCCID.trim().toLowerCase() !== cred.ccid) {
			throw new Error('Concrnt Identity の CCID とキーが一致しません');
		}
		if (!targetKey.startsWith(`cckv://${cred.ccid}/`)) {
			throw new Error('この Concrnt 投稿は現在の Concrnt キーのアカウントのものではありません');
		}
		const document = {
			kind: 'delete',
			author: cred.ccid,
			schema: 'https://schema.concrnt.net/delete.json',
			value: targetKey,
			createdAt: new Date().toISOString()
		};
		const signed = signConcrntDocument(document, cred);
		await api.concrntCommit(signed as unknown as Record<string, unknown>);
	}

	function maybeSaveConcrntIdentity() {
		if (concrntSaved || !concrntReady) return;
		saveConcrntIdentity();
	}

	function saveConcrntIdentity() {
		error = '';
		concrntIdentityNotice = '';
		let cred: ConcrntCredential;
		try {
			cred = parseConcrntCredential(concrntIdentityKey);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Concrnt のキーが無効です';
			return;
		}
		const entered = concrntIdentityCCID.trim().toLowerCase();
		if (entered && entered !== cred.ccid) {
			error = '入力された CCID とキーが一致しません';
			return;
		}
		// Store a canonical credential string so the key can be reloaded later.
		const raw = concrntIdentityKey.trim();
		const canonical =
			cred.kind === 'subkey'
				? `concrnt-subkey ${cred.privHex} ${cred.ccid}@${cred.domain} -`
				: /^(?:0x)?[0-9a-fA-F]{64}$/.test(raw)
					? cred.privHex
					: raw.normalize('NFKD').trim().replace(/\s+/g, ' ');
		concrntIdentityKey = canonical;
		concrntIdentityCCID = cred.ccid;
		concrntIdentityKind = cred.kind;
		localStorage.setItem('knotia-concrnt-ccid', cred.ccid);
		localStorage.setItem('knotia-concrnt-key', canonical);
		concrntSavedKey = canonical;
		concrntIdentityNotice =
			cred.kind === 'subkey'
				? 'Concrnt サブキーを保存しました（ブラウザ内のみ・サーバーには送信されません）'
				: 'Concrnt マスターキーを保存しました（ブラウザ内のみ・サーバーには送信されません）';
		refreshConcrntDetails();
	}

	function clearConcrntIdentity() {
		concrntIdentityCCID = '';
		concrntIdentityKey = '';
		concrntSavedKey = '';
		concrntIdentityKind = '';
		concrntIdentityNotice = '';
		concrntIdentityDetails = null;
		localStorage.removeItem('knotia-concrnt-ccid');
		localStorage.removeItem('knotia-concrnt-key');
	}

	async function loadBridgeInfo() {
		try {
			bridgeInfo = await api.bridges();
		} catch {
			bridgeInfo = null;
		}
	}

	async function loadAtprotoSessionStatus() {
		try {
			atprotoSession = await api.atprotoSessionStatus();
		} catch {
			atprotoSession = null;
		}
	}

	function loadMatrixIdentity() {
		const session = loadMatrixSession();
		matrixSession = session;
		if (session) matrixHomeserverInput = session.homeserver;
		const target = loadMatrixTargetRoom();
		matrixTargetRoom =
			target && session && target.homeserver === session.homeserver ? target : null;
	}

	function loadComposerDestinationPrefs() {
		if (typeof localStorage === 'undefined') return;
		destinationsLoaded = true;
		try {
			const raw = localStorage.getItem('knotia-composer-destinations');
			if (!raw) return;
			const saved = JSON.parse(raw) as { all?: boolean; targets?: string[] };
			if (saved && saved.all === false && Array.isArray(saved.targets)) {
				composerSelectAllDestinations = false;
				composerDestinations = saved.targets.filter((value): value is string => typeof value === 'string');
			}
		} catch {
			// ignore malformed prefs
		}
	}

	function saveComposerDestinationPrefs() {
		if (typeof localStorage === 'undefined') return;
		try {
			localStorage.setItem(
				'knotia-composer-destinations',
				JSON.stringify({
					all: composerSelectAllDestinations,
					targets: composerDestinations
				})
			);
		} catch {
			// ignore storage failures
		}
	}

	function selectAllDestinations() {
		composerSelectAllDestinations = true;
		composerDestinations = [...availableDestinationValues];
		saveComposerDestinationPrefs();
	}

	function toggleDestination(value: string) {
		const current = composerDestinations.filter((item) => availableDestinationValues.includes(item));
		const next = current.includes(value)
			? current.filter((item) => item !== value)
			: [...current, value];
		composerSelectAllDestinations =
			availableDestinationValues.length > 0 &&
			availableDestinationValues.every((item) => next.includes(item));
		composerDestinations = next;
		saveComposerDestinationPrefs();
	}

	async function saveMatrixIdentity() {
		matrixBusy = true;
		matrixNotice = '';
		error = '';
		try {
			const homeserver = normalizeMatrixHomeserver(matrixHomeserverInput);
			const token = matrixTokenInput.trim();
			if (!token) throw new Error('Matrix アクセストークンを入力してください');
			const probe = new MatrixClient({ homeserver, accessToken: token, userId: '' });
			const userId = await probe.whoami();
			const session: MatrixSession = { homeserver, accessToken: token, userId };
			saveMatrixSession(session);
			matrixSession = session;
			matrixHomeserverInput = homeserver;
			matrixTokenInput = '';
			matrixNotice = `Matrix に接続しました: ${userId} @ ${homeserver}（トークンはこのブラウザー内のみ保存）`;
		} catch (e) {
			error = matrixErrorText(e);
		} finally {
			matrixBusy = false;
		}
	}

	function clearMatrixIdentity() {
		clearMatrixSession();
		clearMatrixTargetRoom();
		matrixSession = null;
		matrixTargetRoom = null;
		matrixTokenInput = '';
		matrixNotice = 'Matrix 接続情報を削除しました（ブラウザー内）';
	}

	async function loadConcrntCommunities() {
		if (concrntLoading) return;
		concrntLoading = true;
		error = '';
		try {
			const res = await api.concrntCommunities();
			concrntCommunities = res.communities ?? [];
		} catch (e) {
			error = describeError(e);
		} finally {
			concrntLoading = false;
		}
	}

	async function openConcrntCommunity(community: CommunityInfo) {
		concrntSelected = community;
		concrntPosts = [];
		concrntNotice = '';
		concrntPostsLoading = true;
		error = '';
		try {
			const res = await api.timeline('global', 'concrnt', undefined, community.uri);
			concrntPosts = res.posts ?? [];
		} catch (e) {
			error = describeError(e);
		} finally {
			concrntPostsLoading = false;
		}
	}

	async function openConcrntCommunityFromPost(community?: CommunityInfo) {
		if (!community) return;
		if (view !== 'concrnt') {
			view = 'concrnt';
			settingsOpen = false;
			adminOpen = false;
			if (concrntCommunities.length === 0) {
				concrntCommunities = [community];
			}
		}
		if (!concrntCommunities.some((c) => c.uri === community.uri)) {
			concrntCommunities = [community, ...concrntCommunities];
		}
		await openConcrntCommunity(community);
	}

	async function submitConcrntPost() {
		const community = concrntSelected;
		const text = concrntComposerText.trim();
		if (!community || !text || concrntPostBusy) return;
		error = '';
		concrntNotice = '';
		if (!concrntReady) {
			error = '先に設定の「連携・Identity」で Concrnt のキーを設定してください';
			return;
		}
		concrntPostBusy = true;
		try {
			const committed = await commitConcrntText(text, community.uri);
			concrntComposerText = '';
			await openConcrntCommunity(community);
			concrntNotice = `「${community.name || community.shortname || community.uri}」に投稿しました（CDID: ${committed.postId} / CCID: ${concrntIdentityCCID || '(不明)'}）。`;
		} catch (e) {
			error = describeError(e);
		} finally {
			concrntPostBusy = false;
		}
	}

	async function addFeed() {
		if (!me || feedBusy || !feedUrl.trim()) return;
		feedBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.addFeed(feedUrl.trim());
			feedUrl = '';
			await loadFeeds();
			await loadTimeline();
			await loadTrends();
			notice = `フィードを購読しました: ${res.feed.title || res.feed.url}`;
		} catch (e) {
			error = describeError(e);
		} finally {
			feedBusy = false;
		}
	}

	async function refreshFeed(feed: FeedInfo) {
		if (feedBusy) return;
		feedBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.refreshFeed(feed.id);
			await loadFeeds();
			if (res.new_posts > 0) {
				await loadTimeline();
				await loadTrends();
			}
			notice = `${feed.title || feed.url}: ${res.new_posts} 件の新着を取り込みました`;
		} catch (e) {
			error = describeError(e);
			await loadFeeds();
		} finally {
			feedBusy = false;
		}
	}

	async function deleteFeed(id: string) {
		if (feedBusy) return;
		feedBusy = true;
		error = '';
		notice = '';
		try {
			await api.deleteFeed(id);
			await loadFeeds();
			notice = 'フィードを削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			feedBusy = false;
		}
	}

	async function exportFeedsOPML() {
		if (opmlBusy) return;
		opmlBusy = true;
		error = '';
		notice = '';
		try {
			const xml = await api.exportOPML();
			const blob = new Blob([xml], { type: 'text/x-opml;charset=utf-8' });
			const url = URL.createObjectURL(blob);
			const link = document.createElement('a');
			link.href = url;
			link.download = 'knotia-feeds.opml';
			link.click();
			URL.revokeObjectURL(url);
			notice = 'OPML をエクスポートしました';
		} catch (e) {
			error = describeError(e);
		} finally {
			opmlBusy = false;
		}
	}

	async function onImportOPML(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file || opmlBusy) return;
		opmlBusy = true;
		error = '';
		notice = '';
		try {
			const text = await file.text();
			const res = await api.importOPML(text);
			await loadFeeds();
			await loadTimeline();
			await loadTrends();
			notice = `OPML から ${res.imported} 件のフィードを追加しました${res.skipped ? `（${res.skipped} 件は購読済み）` : ''}`;
			if (res.errors?.length) {
				error = `一部のフィードを追加できませんでした: ${res.errors.slice(0, 3).join(' / ')}`;
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			opmlBusy = false;
		}
	}

	async function exportAccountData() {
		if (!me || exportBusy) return;
		exportBusy = true;
		error = '';
		notice = '';
		try {
			const doc = await api.exportAccount();
			const blob = new Blob([JSON.stringify(doc, null, 2)], { type: 'application/json' });
			const url = URL.createObjectURL(blob);
			const link = document.createElement('a');
			const date = new Date().toISOString().slice(0, 10).replace(/-/g, '');
			link.href = url;
			link.download = `knotia-export-${me.username}-${date}.json`;
			link.click();
			URL.revokeObjectURL(url);
			notice = 'アカウントデータをエクスポートしました';
		} catch (e) {
			error = describeError(e);
		} finally {
			exportBusy = false;
		}
	}

	async function onImportArchive(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file || importBusy) return;
		if (file.size > 96 * 1024 * 1024) {
			error = 'アーカイブが大きすぎます（最大 96 MiB）。';
			return;
		}
		if (
			!window.confirm(
				'アーカイブの内容（プロフィール・投稿・メディア・DM・フィード・カスタムタブ・フォロー）を現在のアカウントにインポートします。よろしいですか？'
			)
		) {
			return;
		}
		importBusy = true;
		error = '';
		notice = '';
		try {
			const archive = JSON.parse(await file.text());
			const res = await api.importAccount(archive);
			me = res.account;
			syncProfileForm();
			importUnmatchedPeers = res.dm_unmatched_peers ?? [];
			await Promise.all([loadTimelineViews(), loadFeeds(), loadTimeline(), loadNotifications(), loadTrends(), loadMediaLibrary(), loadDMConversations()]);
			const imp = res.imported;
			notice = `インポート完了: 投稿 ${imp.posts} 件 / メディア ${imp.media} 件 / DM ${imp.dm_conversations} 会話・${imp.dm_messages} メッセージ / フィード ${imp.feeds} 件 / カスタムタブ ${imp.timeline_views} 件 / フォロー ${imp.following} 件${imp.profile ? ' / プロフィール更新' : ''}`;
			if (res.errors?.length) {
				error = `一部スキップされました: ${res.errors.slice(0, 3).join(' / ')}`;
			}
		} catch (e) {
			if (e instanceof SyntaxError) {
				error = 'アーカイブの JSON を読み込めませんでした。';
			} else {
				error = describeError(e);
			}
		} finally {
			importBusy = false;
		}
	}

	async function runRemoteHandover() {
		if (!me || handoverBusy || !handoverSource.trim() || !handoverToken.trim()) return;
		if (
			!window.confirm(
				'旧インスタンスからアカウントデータ（プロフィール・投稿・メディア・DM・フィード・カスタムタブ・フォロー）を取得して現在のアカウントへインポートします。よろしいですか？'
			)
		) {
			return;
		}
		handoverBusy = true;
		error = '';
		notice = '';
		handoverResult = '';
		importUnmatchedPeers = [];
		try {
			const res = await api.importAccountRemote({
				source_url: handoverSource.trim(),
				token: handoverToken.trim()
			});
			me = res.account;
			syncProfileForm();
			handoverToken = '';
			importUnmatchedPeers = res.dm_unmatched_peers ?? [];
			await Promise.all([
				loadTimelineViews(),
				loadFeeds(),
				loadTimeline(),
				loadNotifications(),
				loadTrends(),
				loadMediaLibrary(),
				loadDMConversations()
			]);
			const imp = res.imported;
			handoverResult = `インポート完了: 投稿 ${imp.posts} 件 / メディア ${imp.media} 件 / DM ${imp.dm_conversations} 会話・${imp.dm_messages} メッセージ / フィード ${imp.feeds} 件 / カスタムタブ ${imp.timeline_views} 件 / フォロー ${imp.following} 件${imp.profile ? ' / プロフィール更新' : ''}`;
			if (res.errors?.length) {
				error = `一部スキップされました: ${res.errors.slice(0, 3).join(' / ')}`;
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			handoverBusy = false;
		}
	}

	async function loadTokens() {
		try {
			const res = await api.listTokens();
			tokens = res.tokens ?? [];
		} catch {
			tokens = [];
		}
	}

	async function loadSessions() {
		try {
			const res = await api.sessions();
			sessions = res.sessions ?? [];
		} catch {
			sessions = [];
		}
	}

	async function revokeSessionById(id: string) {
		if (sessionsBusy) return;
		if (!window.confirm('このセッションを失効させますか？')) return;
		sessionsBusy = true;
		error = '';
		notice = '';
		try {
			await api.revokeSession(id);
			notice = 'セッションを失効させました';
			await loadSessions();
		} catch (e) {
			error = describeError(e);
		} finally {
			sessionsBusy = false;
		}
	}

	async function toggleSessionTrust(sess: SessionInfo) {
		if (sessionsBusy) return;
		sessionsBusy = true;
		error = '';
		notice = '';
		try {
			if (sess.trusted) {
				await api.untrustSession(sess.id);
				notice = '端末の信頼を解除しました';
			} else {
				await api.trustSession(sess.id);
				notice = 'この端末を信頼済みにしました';
			}
			await loadSessions();
		} catch (e) {
			error = describeError(e);
		} finally {
			sessionsBusy = false;
		}
	}

	async function revokeOtherSessions() {
		if (sessionsBusy) return;
		const others = sessions.filter((sess) => !sess.current).length;
		if (others === 0) return;
		if (!window.confirm(`現在のセッション以外の ${others} 件を失効させますか？`)) return;
		sessionsBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.revokeOtherSessions();
			notice = `${res.revoked} 件のセッションを失効させました`;
			await loadSessions();
		} catch (e) {
			error = describeError(e);
		} finally {
			sessionsBusy = false;
		}
	}

	function sessionDeviceLabel(ua?: string): string {
		if (!ua) return '不明なデバイス';
		const browser = /Edg\//.test(ua)
			? 'Edge'
			: /Chrome\//.test(ua)
				? 'Chrome'
				: /Firefox\//.test(ua)
					? 'Firefox'
					: /Safari\//.test(ua)
						? 'Safari'
						: 'ブラウザー';
		const os = /Windows/.test(ua)
			? 'Windows'
			: /Android/.test(ua)
				? 'Android'
				: /iPhone|iPad/.test(ua)
					? 'iOS'
					: /Mac OS X/.test(ua)
						? 'macOS'
						: /Linux/.test(ua)
							? 'Linux'
							: '不明なOS';
		return `${browser}（${os}）`;
	}

	function tokenScopeLabel(scopes?: string[]): string {
		if (!scopes || scopes.length === 0) return 'フルアクセス（旧形式）';
		const labels: Record<string, string> = { read: '読み取り', write: '書き込み', admin: '管理API' };
		return scopes.map((scope) => labels[scope] ?? scope).join(' + ');
	}

	function tokenIsExpired(token: APITokenInfo): boolean {
		return !!token.expires_at && new Date(token.expires_at).getTime() <= Date.now();
	}

	async function switchView(
		target:
			| 'home'
			| 'notifications'
			| 'messages'
			| 'search'
			| 'feeds'
			| 'concrnt'
			| 'matrix'
		| 'matrix'
			| 'bookmarks'
		| 'lists'
		| 'drafts'
		| 'crossposts'
		| 'tag'
		| 'connections'
		| 'feedback'
		| 'profile'
		| 'settings'
		| 'admin'
	) {
		if (target === 'settings') {
			await openSettings();
			return;
		}
		if (target === 'admin') {
			await openAdmin();
			return;
		}
		if (view === 'updates' && typeof window !== 'undefined' && window.location.pathname !== '/') {
			window.history.pushState({}, '', '/');
		}
		view = target;
		updateDetailVersion = null;
		settingsOpen = false;
		adminOpen = false;
		error = '';
		notice = '';
		try {
			if (target === 'home') {
				restoreTimelineOnLoad = true;
				await loadTimeline();
			} else if (target === 'notifications') {
				await loadNotifications();
			} else if (target === 'messages') {
				if (!chatServiceEnabled(chatSource)) {
					chatSource = navConfig.chatServices[0] ?? 'local';
				}
				if (chatSource === 'local' && activeDMId) await loadActiveDMMessages(true);
				else if (chatSource === 'local') await loadDMConversations();
				await loadIntegrations();
				if (
					(chatSource === 'linoa' || chatSource === 'fluxer') &&
					activeExternalConnected &&
					linoaCommunities.length === 0
				) {
					await refreshLinoaCommunities();
				}
				if (chatSource === 'zulip' && zulipConnected && !zulipOrgLoaded) {
					await loadZulipWorkspace();
				}
			} else if (target === 'feeds') {
				await loadFeeds();
			} else if (target === 'concrnt') {
				concrntSelected = null;
				concrntPosts = [];
				concrntNotice = '';
				await loadConcrntCommunities();
			} else if (target === 'matrix') {
				loadMatrixIdentity();
			} else if (target === 'bookmarks') {
				await loadBookmarks();
			} else if (target === 'lists') {
				await loadLists();
				if (activeListId) await loadActiveList();
			} else if (target === 'drafts') {
				await loadDrafts();
			} else if (target === 'crossposts') {
				await loadCrossposts();
			} else if (target === 'tag') {
				await loadTag();
			} else if (target === 'connections') {
				await loadConnections();
			} else if (target === 'feedback') {
				await loadMyFeedback();
			} else if (target === 'profile') {
				await loadProfilePosts();
				me = await api.me();
			}
		} catch (e) {
			error = describeError(e);
		}
	}

	// ---- Update history / release notes ----

	function parseUpdatesPath(pathname: string): { detail: string | null } | null {
		const clean = pathname.replace(/\/+$/, '') || '/';
		if (clean === '/updates') return { detail: null };
		const match = clean.match(/^\/updates\/([^/]+)$/);
		if (!match) return null;
		try {
			return { detail: decodeURIComponent(match[1]) };
		} catch {
			return null;
		}
	}

	async function loadUpdates(force = false) {
		if (updatesLoading || (updatesLoaded && !force)) return;
		updatesLoading = true;
		updatesError = '';
		try {
			const res = await api.updates();
			updates = res.updates ?? [];
			currentVersion = res.version || currentVersion;
			updatesLoaded = true;
		} catch (e) {
			updatesError = describeError(e);
		} finally {
			updatesLoading = false;
		}
	}

	function applyRouteFromLocation() {
		const route = parseUpdatesPath(window.location.pathname);
		if (route && me) {
			if (view !== 'updates' && view !== 'settings' && view !== 'admin') {
				updatesReturnView = view;
			}
			view = 'updates';
			settingsOpen = false;
			adminOpen = false;
			updateDetailVersion = route.detail;
			if (route.detail && !expandedUpdates.includes(route.detail)) {
				expandedUpdates = [...expandedUpdates, route.detail];
			}
			void loadUpdates();
		} else if (!route && window.location.pathname !== '/' && me) {
			window.history.replaceState({}, '', '/');
		}
	}

	async function openUpdates(version?: string | null) {
		if (view !== 'updates' && view !== 'settings' && view !== 'admin') {
			updatesReturnView = view;
		}
		view = 'updates';
		settingsOpen = false;
		adminOpen = false;
		error = '';
		notice = '';
		updateDetailVersion = version ?? null;
		if (version && !expandedUpdates.includes(version)) {
			expandedUpdates = [...expandedUpdates, version];
		}
		const path = version ? `/updates/${encodeURIComponent(version)}` : '/updates';
		if (window.location.pathname !== path) window.history.pushState({}, '', path);
		await loadUpdates();
	}

	function openUpdateDetail(version: string) {
		updateDetailVersion = version;
		if (!expandedUpdates.includes(version)) {
			expandedUpdates = [...expandedUpdates, version];
		}
		const path = `/updates/${encodeURIComponent(version)}`;
		if (window.location.pathname !== path) window.history.pushState({}, '', path);
	}

	function showUpdatesList() {
		updateDetailVersion = null;
		if (window.location.pathname !== '/updates') {
			window.history.pushState({}, '', '/updates');
		}
	}

	function closeUpdates() {
		if (updateDetailVersion) {
			showUpdatesList();
			return;
		}
		view = updatesReturnView;
		updateDetailVersion = null;
		if (window.location.pathname !== '/') {
			window.history.pushState({}, '', '/');
		}
	}

	function toggleUpdate(version: string) {
		expandedUpdates = expandedUpdates.includes(version)
			? expandedUpdates.filter((v) => v !== version)
			: [...expandedUpdates, version];
	}

	function handlePopState() {
		const route = parseUpdatesPath(window.location.pathname);
		if (!me) return;
		if (route) {
			view = 'updates';
			settingsOpen = false;
			adminOpen = false;
			updateDetailVersion = route.detail;
			void loadUpdates();
		} else if (view === 'updates') {
			view = updatesReturnView;
			updateDetailVersion = null;
		}
	}

	function formatUpdateDate(iso: string): string {
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return iso;
		const pad = (n: number) => String(n).padStart(2, '0');
		return `${d.getFullYear()}/${pad(d.getMonth() + 1)}/${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
	}

	function settingsSubItems(section: string): { key: string; label: string }[] {
		return SETTINGS_SUBS[section] ?? [];
	}

	function settingsSectionLabel(section: SettingsSection): string {
		switch (section) {
			case 'profile':
				return 'プロフィール';
			case 'links':
				return '連携・Identity';
			case 'appearance':
				return '表示設定';
			case 'notifications':
				return '通知・Web Push';
			case 'security':
				return '認証・API';
			case 'safety':
				return 'ミュート・ブロック';
			case 'protocols':
				return 'プロトコル・配信';
			case 'media':
				return 'メディアライブラリ';
			case 'data':
				return 'データ・移行';
			case 'feedback':
				return 'フィードバック';
		}
	}

	async function selectSettingsSub(key: string) {
		settingsSub = key;
		await tick();
		settingsContentEl?.scrollTo({ top: 0 });
	}

	function selectSettingsSection(section: SettingsSection, sub?: string) {
		const sectionChanged = settingsSection !== section;
		settingsSection = section;
		mobileSettingsDetail = true;
		if (section === 'security') {
			void loadTwoFactorStatus();
			void loadSessions();
		}
		const items = settingsSubItems(section);
		if (items.length === 0) {
			settingsSub = '';
			if (section === 'feedback') void loadMyFeedback();
			if (section === 'notifications') void loadPushSettings();
		} else if (sub && items.some((item) => item.key === sub)) {
			settingsSub = sub;
		} else if (!items.some((item) => item.key === settingsSub)) {
			settingsSub = items[0].key;
		}
		if (sectionChanged || sub) {
			void tick().then(() => settingsContentEl?.scrollTo({ top: 0 }));
		}
	}

	async function openSettings(section?: SettingsSection, sub?: string) {
		if (section) {
			selectSettingsSection(section, sub);
		} else {
			mobileSettingsDetail = false;
			if (settingsSubItems(settingsSection).length > 0 && !settingsSub) {
				selectSettingsSection(settingsSection);
				mobileSettingsDetail = false;
			}
		}
		settingsOpen = true;
		adminOpen = false;
		navAddOpen = false;
		navSettingsNotice = '';
		if (settingsSection === 'feedback') void loadMyFeedback();
		if (settingsSection === 'notifications') void loadPushSettings();
		error = '';
		notice = '';
		adminNotice = '';
		mediaLibraryNotice = '';
		loadConcrntIdentity();
		loadMatrixIdentity();
		void loadIntegrations();
		void loadBridgeInfo();
		void loadAtprotoSessionStatus();
		if (concrntReady) void loadConcrntCommunities();
		try {
			await Promise.all([
				loadTokens(),
				loadSessions(),
				loadPasskeys(),
				loadTwoFactorStatus(),
				loadAccountEmail(),
				loadSafety(),
				loadMediaLibrary()
			]);
			me = await api.me();
			syncProfileForm();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function loadMediaLibrary() {
		try {
			const res = await api.listMedia();
			ownMedia = res.media;
			mediaStorage = res.storage;
		} catch {
			// The media section still renders an empty state if loading fails.
		}
	}

	function formatMediaSize(n: number) {
		if (n < 1024) return `${n} B`;
		const units = ['KB', 'MB', 'GB'];
		let value = n / 1024;
		let index = 0;
		while (value >= 1024 && index < units.length - 1) {
			value /= 1024;
			index++;
		}
		return `${value.toFixed(1)} ${units[index]}`;
	}

	function formatUptime(seconds: number) {
		const total = Math.max(0, Math.floor(seconds));
		const days = Math.floor(total / 86400);
		const hours = Math.floor((total % 86400) / 3600);
		const minutes = Math.floor((total % 3600) / 60);
		const secs = total % 60;
		if (days > 0) return `${days}日 ${hours}時間`;
		if (hours > 0) return `${hours}時間 ${minutes}分`;
		if (minutes > 0) return `${minutes}分 ${secs}秒`;
		return `${secs}秒`;
	}

	async function deleteOwnMedia(item: MediaListItem) {
		if (mediaBusy) return;
		if (
			!window.confirm(
				`「${item.filename || item.id}」を削除しますか？投稿やプロフィールから参照している場合、表示されなくなります。`
			)
		)
			return;
		mediaBusy = true;
		error = '';
		mediaLibraryNotice = '';
		try {
			await api.deleteMedia(item.id);
			ownMedia = ownMedia.filter((m) => m.id !== item.id);
			mediaLibraryNotice = 'メディアを削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			mediaBusy = false;
		}
	}

	function adminTabLabel(tab: AdminTab): string {
		switch (tab) {
			case 'overview':
				return '概要';
			case 'users':
				return 'ユーザー';
			case 'registration':
				return '登録・招待';
			case 'federation':
				return '連合ポリシー';
			case 'relays':
				return 'リレー';
			case 'plugins':
				return 'プラグイン';
			case 'emojis':
				return 'カスタム絵文字';
			case 'webhooks':
				return 'Webhook';
			case 'settings':
				return 'インスタンス設定';
			case 'announcements':
				return 'お知らせ';
			case 'deliveries':
				return '配信ログ';
			case 'reports':
				return '通報';
			case 'feedback':
				return 'フィードバック';
			case 'audit':
				return '監査ログ';
		}
	}

	function adminSubTabLabel(tab: AdminTab): string {
		const label = adminTabLabel(tab);
		if (tab === 'registration' && adminRegistration && adminRegistration.pending_count > 0) {
			return `${label} (${adminRegistration.pending_count})`;
		}
		if (tab === 'feedback' && adminFeedbackOpenCount > 0) {
			return `${label} (${adminFeedbackOpenCount})`;
		}
		const openReports = adminOverview?.reports_open ?? 0;
		if (tab === 'reports' && openReports > 0) {
			return `${label} (${openReports})`;
		}
		return label;
	}

	function loadAdminPageData(tabs: AdminTab[]) {
		if (tabs.includes('settings') && !adminMediaStats) void loadAdminMediaStats();
		if (tabs.includes('audit')) {
			void loadAdminAudit();
			void loadAdminLoginAttempts();
		}
		if (tabs.includes('webhooks')) void loadAdminWebhooks();
		if (tabs.includes('emojis')) void loadAdminEmojis();
	}

	function selectAdminTab(tab: AdminTab) {
		if (!adminTabAllowed(tab)) {
			error = 'この管理ページを表示する権限がありません。';
			return;
		}
		const changed = adminTab !== tab;
		adminTab = tab;
		mobileAdminDetail = true;
		loadAdminPageData(adminVisibleTabs(adminPageForTab(tab)));
		if (changed) void tick().then(() => adminContentEl?.scrollTo({ top: 0 }));
	}

	function selectAdminPage(page: AdminPage) {
		const tabs = adminVisibleTabs(page);
		if (tabs.length === 0) {
			error = 'この管理ページを表示する権限がありません。';
			return;
		}
		selectAdminTab(tabs[0]);
	}

	function adminUpdatedLabel(): string {
		if (!adminOverviewUpdatedAt) return '';
		return new Date(adminOverviewUpdatedAt).toLocaleTimeString('ja-JP', {
			hour: '2-digit',
			minute: '2-digit',
			second: '2-digit'
		});
	}

	function stopAdminAutoRefresh() {
		if (adminAutoRefreshTimer) {
			clearInterval(adminAutoRefreshTimer);
			adminAutoRefreshTimer = undefined;
		}
	}

	function startAdminAutoRefresh() {
		stopAdminAutoRefresh();
		adminAutoRefreshTimer = setInterval(() => {
			if (!adminOpen || adminTab !== 'overview') return;
			if (typeof document !== 'undefined' && document.hidden) return;
			void refreshAdminOverview();
		}, 30000);
	}

	async function refreshAdminOverview() {
		if (!adminOpen || adminOverviewRefreshing) return;
		if (typeof document !== 'undefined' && document.hidden) return;
		adminOverviewRefreshing = true;
		try {
			const [ov, sys] = await Promise.all([
				api.adminOverview(),
				api.adminSystem().catch(() => null)
			]);
			adminOverview = ov;
			if (sys) adminSystem = sys;
			adminOverviewUpdatedAt = Date.now();
		} catch {
			// Keep the last successful snapshot; background refresh failures stay silent.
		} finally {
			adminOverviewRefreshing = false;
		}
	}

	function openAdminDeliveriesView(status: string, deadOnly: boolean) {
		if (!hasAdminScope('deliveries')) return;
		adminFilterStatus = status;
		adminFilterDead = deadOnly;
		adminDeliveryDomainFilter = '';
		closeAdminDeliveryDetail();
		selectAdminTab('deliveries');
		void loadAdminDeliveries();
	}

	function openAdminReportsView() {
		if (!hasAdminScope('reports')) return;
		adminReportFilter = 'open';
		selectAdminTab('reports');
		void loadAdminReports();
	}

	async function openAdmin(tab?: AdminTab) {
		if (!me || !isAdminRole(me.role)) return;
		if (tab && adminTabAllowed(tab)) selectAdminTab(tab);
		else if (!tab) mobileAdminDetail = false;
		if (!adminTabAllowed(adminTab)) {
			adminTab = 'overview';
			mobileAdminDetail = false;
		}
		adminOpen = true;
		settingsOpen = false;
		error = '';
		notice = '';
		adminNotice = '';
		startAdminAutoRefresh();
		try {
			await loadAdmin();
		} catch (e) {
			error = describeError(e);
		}
	}

	function closeSettings() {
		settingsOpen = false;
		mobileSettingsDetail = false;
	}

	function mobileSettingsBackToList() {
		mobileSettingsDetail = false;
	}

	function mobileAdminBackToList() {
		mobileAdminDetail = false;
	}

	function closeAdmin() {
		adminOpen = false;
		mobileAdminDetail = false;
		closeAdminUserDetail();
		closeAdminDeliveryDetail();
		stopAdminAutoRefresh();
	}

	function handleWindowKeydown(e: KeyboardEvent) {
		if (lightbox) {
			if (e.key === 'Escape') {
				closeLightbox();
			} else if (e.key === 'ArrowLeft') {
				stepLightbox(-1);
			} else if (e.key === 'ArrowRight') {
				stepLightbox(1);
			} else if (e.key === '+' || e.key === '=') {
				zoomLightbox(0.25);
			} else if (e.key === '-') {
				zoomLightbox(-0.25);
			} else if (e.key === '0') {
				setLightboxZoom(1);
			}
			return;
		}
		if (e.key !== 'Escape') return;
		if (followListModal) {
			closeFollowList();
		} else if (listFormOpen) {
			closeListForm();
		} else if (listMemberModalAuthor) {
			closeListMembership();
		} else if (dmComposeOpen) {
			dmComposeOpen = false;
		} else if (viewFormOpen) {
			closeViewForm();
		} else if (viewManagerOpen) {
			closeViewManager();
		} else if (adminOpen) {
			if (mobileAdminDetail && window.matchMedia('(max-width: 760px)').matches) {
				mobileAdminBackToList();
			} else {
				closeAdmin();
			}
		} else if (settingsOpen) {
			if (mobileSettingsDetail && window.matchMedia('(max-width: 760px)').matches) {
				mobileSettingsBackToList();
			} else {
				closeSettings();
			}
		}
	}

	function applyAdminSettingsResponse(res: AdminSettingsResponse) {
		const groups = res.groups ?? [];
		adminSettings = groups;
		adminSettingsConfigFile = res.config_file ?? '';
		const values = res.values ?? {};
		adminSettingOriginal = { ...values };
		adminSettingDraft = { ...values };
		maintenanceDraftMessage = values['maintenance_message'] ?? '';
		maintenanceBannerMode = values['maintenance_mode'] === 'true';
		if (!groups.some((group) => group.name === adminSettingGroup)) {
			adminSettingGroup = groups[0]?.name ?? '';
			adminSettingMobileDetail = false;
		}
	}

	function applyAdminPluginsResponse(res: {
		path: string;
		plugins: PluginConfigInfo[];
		summary?: PluginHealthSummary;
	}) {
		adminPluginsPath = res.path ?? '';
		adminPlugins = res.plugins ?? [];
		adminPluginsSummary = res.summary ?? null;
		adminPluginDraft = adminPlugins.map((plugin) => ({
			protocol: plugin.protocol,
			display_name: plugin.display_name ?? '',
			base_url: plugin.base_url,
			token: '',
			token_set: plugin.token_set,
			clear_token: false,
			timeout_seconds: plugin.timeout_seconds ? String(plugin.timeout_seconds) : '',
			allow_private_network: !!plugin.allow_private_network,
			allowed_capabilities: (plugin.allowed_capabilities ?? []).join(', '),
			max_requests_per_minute: plugin.max_requests_per_minute ? String(plugin.max_requests_per_minute) : ''
		}));
	}

	function addAdminPluginRow() {
		adminPluginDraft = [
			...adminPluginDraft,
			{
				protocol: '',
				display_name: '',
				base_url: '',
				token: '',
				token_set: false,
				clear_token: false,
				timeout_seconds: '',
				allow_private_network: false,
				allowed_capabilities: '',
				max_requests_per_minute: ''
			}
		];
	}

	function removeAdminPluginRow(index: number) {
		adminPluginDraft = adminPluginDraft.filter((_, i) => i !== index);
	}

	async function saveAdminPlugins() {
		if (adminPluginsBusy) return;
		adminPluginsBusy = true;
		error = '';
		adminNotice = '';
		try {
			const payload = adminPluginDraft.map((plugin) => {
				const timeout = plugin.timeout_seconds.trim();
				const rpm = plugin.max_requests_per_minute.trim();
				const allowedCaps = plugin.allowed_capabilities
					.split(/[,\s]+/)
					.map((cap) => cap.trim().toLowerCase())
					.filter(Boolean);
				return {
					protocol: plugin.protocol.trim(),
					display_name: plugin.display_name.trim(),
					base_url: plugin.base_url.trim(),
					token: plugin.clear_token ? '' : plugin.token.trim(),
					clear_token: plugin.clear_token,
					timeout_seconds: timeout ? Number(timeout) : undefined,
					allow_private_network: plugin.allow_private_network,
					allowed_capabilities: allowedCaps.length > 0 ? allowedCaps : undefined,
					max_requests_per_minute: rpm ? Number(rpm) : undefined
				};
			});
			const res = await api.adminSavePlugins(payload);
			applyAdminPluginsResponse(res);
			adminNotice = `外部アダプタプラグインを保存しました（${res.count} 件・即時反映）`;
			await loadAdmin();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminPluginsBusy = false;
		}
	}

	function adminPluginStatusFor(protocol: string): PluginSandboxStatus | null {
		const key = protocol.trim().toLowerCase();
		if (!key) return null;
		return adminPlugins.find((plugin) => plugin.protocol === key)?.status ?? null;
	}

	function pluginStateLabel(state: string): string {
		if (state === 'healthy') return '正常';
		if (state === 'degraded') return '劣化';
		if (state === 'suspended') return '一時停止中';
		return state;
	}

	async function resetAdminPlugin(protocol: string) {
		if (adminPluginsBusy) return;
		adminPluginsBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminResetPlugin(protocol);
			const res = await api.adminPlugins();
			applyAdminPluginsResponse(res);
			adminNotice = `プラグイン ${protocol} のサンドボックス状態をリセットしました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminPluginsBusy = false;
		}
	}

	function auditTimeParam(raw: string): string | undefined {
		if (!raw) return undefined;
		const d = new Date(raw);
		return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
	}

	function adminAuditQueryString(includeFormat = ''): string {
		const query = new URLSearchParams();
		if (adminAuditQuery.trim()) query.set('q', adminAuditQuery.trim());
		if (adminAuditAction) query.set('action', adminAuditAction);
		if (adminAuditActor.trim()) query.set('actor', adminAuditActor.trim());
		const from = auditTimeParam(adminAuditFrom);
		const to = auditTimeParam(adminAuditTo);
		if (from) query.set('from', from);
		if (to) query.set('to', to);
		if (includeFormat) {
			query.set('format', includeFormat);
			query.set('limit', '5000');
		} else {
			query.set('limit', '200');
		}
		return query.toString();
	}

	function adminAuditParams() {
		return {
			q: adminAuditQuery.trim() || undefined,
			action: adminAuditAction || undefined,
			actor: adminAuditActor.trim() || undefined,
			from: auditTimeParam(adminAuditFrom),
			to: auditTimeParam(adminAuditTo),
			limit: 200
		};
	}

	async function loadAdminAudit() {
		if (adminAuditBusy || !hasAdminScope('audit')) return;
		adminAuditBusy = true;
		error = '';
		try {
			const res = await api.adminAudit(adminAuditParams());
			adminAudit = res.entries ?? [];
			adminAuditActions = res.actions ?? adminAuditActions;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminAuditBusy = false;
		}
	}

	async function loadAdminLoginAttempts(force = false) {
		if ((adminLoginAttemptsBusy && !force) || !hasAdminScope('audit')) return;
		adminLoginAttemptsBusy = true;
		try {
			const res = await api.adminLoginAttempts({ limit: 100, failed_only: adminLoginFailedOnly });
			adminLoginAttempts = res.attempts ?? [];
			adminLoginLockedIps = res.locked_ips ?? [];
			if (res.settings) adminLoginAttemptSettings = res.settings;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminLoginAttemptsBusy = false;
		}
	}

	async function clearAdminLoginAttempts() {
		if (adminLoginAttemptsBusy) return;
		if (!window.confirm('ログイン試行履歴と IP 単位の失敗カウンタをクリアしますか？')) return;
		adminLoginAttemptsBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminClearLoginAttempts();
			adminNotice = 'ログイン試行履歴と制限をクリアしました';
			await loadAdminLoginAttempts(true);
		} catch (e) {
			error = describeError(e);
		} finally {
			adminLoginAttemptsBusy = false;
		}
	}

	function resetAdminAuditFilters() {
		adminAuditQuery = '';
		adminAuditAction = '';
		adminAuditActor = '';
		adminAuditFrom = '';
		adminAuditTo = '';
		void loadAdminAudit();
	}

	async function downloadAdminAuditCsv() {
		adminAuditBusy = true;
		error = '';
		try {
			const qs = adminAuditQueryString('csv');
			const res = await fetch(`${API_BASE}/api/v1/admin/audit?${qs}`, { credentials: 'include' });
			if (!res.ok) {
				let message = `HTTP ${res.status}`;
				try {
					const body = await res.json();
					if (body?.error?.message) message = body.error.message;
				} catch {
					// ignore non-JSON error bodies
				}
				throw new Error(message);
			}
			const blob = await res.blob();
			const url = URL.createObjectURL(blob);
			const a = document.createElement('a');
			const stamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19);
			a.href = url;
			a.download = `knotia-audit-${stamp}.csv`;
			document.body.appendChild(a);
			a.click();
			a.remove();
			URL.revokeObjectURL(url);
			adminNotice = '監査ログを CSV でエクスポートしました';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminAuditBusy = false;
		}
	}

	function adminPluginTestFor(protocol: string): PluginTestOutcome | null {
		const key = protocol.trim().toLowerCase();
		if (!key) return null;
		return pluginTestResults[key] ?? null;
	}

	function pluginSuccessCount(status: PluginSandboxStatus | null): number {
		if (!status) return 0;
		return Math.max(0, (status.requests ?? 0) - (status.failures ?? 0));
	}

	function pluginSuccessRate(status: PluginSandboxStatus | null): string {
		if (!status || !status.requests) return '—';
		return `${Math.round((pluginSuccessCount(status) / status.requests) * 100)}%`;
	}

	async function testAdminPlugin(protocol: string) {
		const key = protocol.trim().toLowerCase();
		if (!key || pluginTesting) return;
		pluginTesting = key;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminTestPlugin(key);
			const outcome: PluginTestOutcome = {
				protocol: key,
				display_name: res.result.display_name,
				ok: res.ok,
				latency_ms: res.result.latency_ms,
				capabilities: res.result.capabilities,
				error: res.result.error,
				status: res.status
			};
			pluginTestResults = { ...pluginTestResults, [key]: outcome };
			const latest = await api.adminPlugins();
			applyAdminPluginsResponse(latest);
			adminNotice = res.ok
				? `プラグイン ${key} の疎通テストに成功しました（${res.result.latency_ms}ms）`
				: `プラグイン ${key} の疎通テストに失敗しました: ${res.result.error || '接続できませんでした'}`;
		} catch (e) {
			error = describeError(e);
		} finally {
			pluginTesting = null;
		}
	}

	async function testAllAdminPlugins() {
		if (pluginBulkTesting || adminPluginsBusy) return;
		pluginBulkTesting = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminTestAllPlugins();
			const next = { ...pluginTestResults };
			for (const item of res.results ?? []) {
				next[item.protocol] = item;
			}
			pluginTestResults = next;
			pluginBulkTestedAt = res.tested_at;
			const latest = await api.adminPlugins();
			applyAdminPluginsResponse(latest);
			adminNotice = `全プラグインの疎通テストを実行しました（成功 ${res.ok_count} / 失敗 ${res.failed_count}）`;
		} catch (e) {
			error = describeError(e);
		} finally {
			pluginBulkTesting = false;
		}
	}

	function webhookEventLabel(event: string): string {
		return WEBHOOK_EVENT_LABELS[event] ?? event;
	}

	function webhookEventsForDisplay(): string[] {
		return adminWebhookEvents.length > 0 ? adminWebhookEvents : WEBHOOK_EVENT_TYPES;
	}

	function webhookEventActive(events: string[], event: string): boolean {
		return events.includes('*') || events.includes(event);
	}

	function toggleWebhookEventSelection(events: string[], event: string, checked: boolean): string[] {
		if (event === '*') return checked ? ['*'] : [];
		if (checked) {
			if (events.includes('*')) return ['*'];
			return events.includes(event) ? events : [...events, event];
		}
		if (events.includes('*')) return webhookEventsForDisplay().filter((e) => e !== event);
		return events.filter((e) => e !== event);
	}

	function webhookDeliveryStatusLabel(status: string): string {
		if (status === 'delivered') return '成功';
		if (status === 'failed') return '失敗';
		return status;
	}

	function beginAdminWebhookEdit(wh: AdminWebhook) {
		adminWebhookEditId = wh.id;
		adminWebhookEdit = {
			name: wh.name,
			url: wh.url,
			events: [...wh.events],
			enabled: wh.enabled
		};
	}

	function cancelAdminWebhookEdit() {
		adminWebhookEditId = '';
	}

	async function loadAdminWebhookDeliveries() {
		try {
			const res = await api.adminWebhookDeliveries({
				webhook_id: adminWebhookFilterID || undefined,
				status: adminWebhookFilterStatus || undefined,
				limit: 50
			});
			adminWebhookDeliveries = res.deliveries ?? [];
			adminWebhookDeliverySummary = res.summary ?? null;
		} catch (e) {
			error = describeError(e);
		}
	}

	async function loadAdminWebhooks() {
		try {
			const res = await api.adminWebhooks();
			adminWebhooks = res.webhooks ?? [];
			adminWebhookEvents = res.events ?? [];
			adminWebhookSummary = res.summary ?? null;
			await loadAdminWebhookDeliveries();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function createAdminWebhook() {
		if (adminWebhooksBusy) return;
		adminWebhooksBusy = true;
		error = '';
		adminNotice = '';
		try {
			const body: { url: string; events: string[]; name?: string; secret?: string; enabled: boolean } = {
				url: adminWebhookNew.url.trim(),
				events: [...adminWebhookNew.events],
				enabled: adminWebhookNew.enabled
			};
			if (adminWebhookNew.name.trim()) body.name = adminWebhookNew.name.trim();
			if (adminWebhookNew.secret.trim()) body.secret = adminWebhookNew.secret.trim();
			const res = await api.adminCreateWebhook(body);
			adminWebhookRevealedSecret = { name: res.webhook.name, secret: res.secret };
			adminWebhookNew = { name: '', url: '', secret: '', events: ['*'], enabled: true };
			adminWebhookShowNew = false;
			adminNotice = `Webhook「${res.webhook.name}」を作成しました`;
			await loadAdminWebhooks();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminWebhooksBusy = false;
		}
	}

	async function updateAdminWebhook(
		wh: AdminWebhook,
		body: { name?: string; url?: string; events?: string[]; enabled?: boolean }
	) {
		if (adminWebhooksBusy) return;
		adminWebhooksBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminUpdateWebhook(wh.id, body);
			adminNotice = `Webhook「${res.webhook.name}」を更新しました`;
			await loadAdminWebhooks();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminWebhooksBusy = false;
		}
	}

	async function saveAdminWebhookEdit() {
		if (adminWebhooksBusy || !adminWebhookEditId) return;
		adminWebhooksBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminUpdateWebhook(adminWebhookEditId, {
				name: adminWebhookEdit.name.trim(),
				url: adminWebhookEdit.url.trim(),
				events: [...adminWebhookEdit.events],
				enabled: adminWebhookEdit.enabled
			});
			adminWebhookEditId = '';
			adminNotice = `Webhook「${res.webhook.name}」を更新しました`;
			await loadAdminWebhooks();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminWebhooksBusy = false;
		}
	}

	async function deleteAdminWebhook(wh: AdminWebhook) {
		if (adminWebhooksBusy) return;
		if (!window.confirm(`Webhook「${wh.name}」を削除しますか？`)) return;
		adminWebhooksBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminDeleteWebhook(wh.id);
			if (adminWebhookFilterID === wh.id) adminWebhookFilterID = '';
			if (adminWebhookEditId === wh.id) adminWebhookEditId = '';
			adminNotice = `Webhook「${wh.name}」を削除しました`;
			await loadAdminWebhooks();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminWebhooksBusy = false;
		}
	}

	async function rotateAdminWebhookSecret(wh: AdminWebhook) {
		if (adminWebhooksBusy) return;
		if (!window.confirm(`「${wh.name}」の署名シークレットを再生成しますか？ 外部連携側の設定も更新してください。`))
			return;
		adminWebhooksBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminRotateWebhookSecret(wh.id);
			adminWebhookRevealedSecret = { name: res.webhook.name, secret: res.secret };
			adminNotice = `「${res.webhook.name}」のシークレットを再生成しました`;
			await loadAdminWebhooks();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminWebhooksBusy = false;
		}
	}

	async function testAdminWebhook(wh: AdminWebhook) {
		if (adminWebhookTesting) return;
		adminWebhookTesting = wh.id;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminTestWebhook(wh.id);
			const d = res.delivery;
			if (d.status === 'delivered') {
				adminNotice = `テスト送信成功: ${wh.name}（HTTP ${d.response_code ?? 200}・${d.duration_ms}ms）`;
			} else {
				adminNotice = `テスト送信失敗: ${wh.name}（${d.error || d.response_code || 'エラー'}）`;
			}
			await loadAdminWebhooks();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminWebhookTesting = '';
		}
	}

	async function retryAdminWebhookDelivery(d: AdminWebhookDelivery) {
		if (adminWebhookRetrying) return;
		adminWebhookRetrying = d.id;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminRetryWebhookDelivery(d.id);
			const nd = res.delivery;
			if (nd.status === 'delivered') {
				adminNotice = `再送成功: ${nd.event}（HTTP ${nd.response_code ?? 200}・${nd.duration_ms}ms）`;
			} else {
				adminNotice = `再送失敗: ${nd.event}（${nd.error || nd.response_code || 'エラー'}）`;
			}
			await loadAdminWebhooks();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminWebhookRetrying = '';
		}
	}

	async function loadAdminEmojis() {
		try {
			const res = await api.adminEmojis();
			adminEmojis = res.emojis ?? [];
			adminEmojiCategories = res.categories ?? [];
			adminEmojiLimit = res.limit ?? 500;
			await loadServerEmojis();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function uploadAdminEmojiImage(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		adminEmojiUploading = true;
		error = '';
		try {
			const res = await api.uploadMedia(file);
			adminEmojiNew = { ...adminEmojiNew, url: res.url };
		} catch (e) {
			error = describeError(e);
		} finally {
			adminEmojiUploading = false;
			input.value = '';
		}
	}

	async function createAdminEmoji() {
		if (adminEmojiBusy) return;
		adminEmojiBusy = true;
		error = '';
		adminNotice = '';
		try {
			const body: { shortcode: string; url: string; category?: string; enabled: boolean } = {
				shortcode: adminEmojiNew.shortcode.trim(),
				url: adminEmojiNew.url.trim(),
				enabled: adminEmojiNew.enabled
			};
			if (adminEmojiNew.category.trim()) body.category = adminEmojiNew.category.trim();
			const res = await api.adminCreateEmoji(body);
			adminEmojiNew = { shortcode: '', url: '', category: '', enabled: true };
			adminNotice = `カスタム絵文字 :${res.emoji.shortcode}: を追加しました`;
			await loadAdminEmojis();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminEmojiBusy = false;
		}
	}

	function beginAdminEmojiEdit(emoji: AdminCustomEmoji) {
		adminEmojiEditCode = emoji.shortcode;
		adminEmojiEdit = {
			url: emoji.url,
			category: emoji.category ?? '',
			enabled: emoji.enabled
		};
	}

	function cancelAdminEmojiEdit() {
		adminEmojiEditCode = '';
	}

	async function saveAdminEmojiEdit() {
		if (adminEmojiBusy || !adminEmojiEditCode) return;
		adminEmojiBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminUpdateEmoji(adminEmojiEditCode, {
				url: adminEmojiEdit.url.trim(),
				category: adminEmojiEdit.category.trim(),
				enabled: adminEmojiEdit.enabled
			});
			adminEmojiEditCode = '';
			adminNotice = `カスタム絵文字 :${res.emoji.shortcode}: を更新しました`;
			await loadAdminEmojis();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminEmojiBusy = false;
		}
	}

	async function toggleAdminEmoji(emoji: AdminCustomEmoji) {
		if (adminEmojiBusy) return;
		adminEmojiBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminUpdateEmoji(emoji.shortcode, { enabled: !emoji.enabled });
			adminNotice = `カスタム絵文字 :${emoji.shortcode}: を${emoji.enabled ? '無効' : '有効'}にしました`;
			await loadAdminEmojis();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminEmojiBusy = false;
		}
	}

	async function deleteAdminEmoji(emoji: AdminCustomEmoji) {
		if (adminEmojiBusy) return;
		if (!window.confirm(`カスタム絵文字 :${emoji.shortcode}: を削除しますか？`)) return;
		adminEmojiBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminDeleteEmoji(emoji.shortcode);
			if (adminEmojiEditCode === emoji.shortcode) adminEmojiEditCode = '';
			adminNotice = `カスタム絵文字 :${emoji.shortcode}: を削除しました`;
			await loadAdminEmojis();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminEmojiBusy = false;
		}
	}

	async function loadAdmin() {
		const empty = Promise.resolve(null);
		const [ov, sys, users, fed, reports, audit, loginAttempts, relaysRes, feedbackRes, announcementsRes, settingsRes, pluginsRes, registrationRes] =
			await Promise.all([
				api.adminOverview(),
				hasAdminScope('overview') ? api.adminSystem() : empty,
				hasAdminScope('users.read') ? api.adminUsers() : empty,
				hasAdminScope('federation') ? api.adminFederation() : empty,
				hasAdminScope('reports') ? api.adminReports(adminReportFilter) : empty,
				hasAdminScope('audit') ? api.adminAudit(adminAuditParams()) : empty,
				hasAdminScope('audit') ? api.adminLoginAttempts({ limit: 100 }) : empty,
				hasAdminScope('federation') ? api.adminRelays() : empty,
				hasAdminScope('feedback') ? api.adminFeedback() : empty,
				hasAdminScope('announcements') ? api.adminAnnouncements() : empty,
				hasAdminScope('settings.read') ? api.adminSettings() : empty,
				hasAdminScope('settings.read') ? api.adminPlugins() : empty,
				hasAdminScope('registration') ? api.adminRegistration() : empty
			]);
		adminOverview = ov;
		if (sys) adminSystem = sys;
		adminOverviewUpdatedAt = Date.now();
		if (settingsRes) applyAdminSettingsResponse(settingsRes);
		if (registrationRes) {
			adminRegistration = registrationRes;
			adminRegistrationPolicy = registrationRes.policy;
		}
		if (users) adminUsers = users.users ?? [];
		if (fed) applyFederationPolicy(fed);
		if (reports) adminReports = reports.reports ?? [];
		if (audit) {
			adminAudit = audit.entries ?? [];
			adminAuditActions = audit.actions ?? adminAuditActions;
		}
		if (loginAttempts) {
			adminLoginAttempts = loginAttempts.attempts ?? [];
			adminLoginLockedIps = loginAttempts.locked_ips ?? [];
			if (loginAttempts.settings) adminLoginAttemptSettings = loginAttempts.settings;
		}
		if (relaysRes) adminRelays = relaysRes.relays ?? [];
		if (pluginsRes) applyAdminPluginsResponse(pluginsRes);
		if (feedbackRes) {
			adminFeedback = feedbackRes.feedback ?? [];
			adminFeedbackOpenCount = feedbackRes.open_count ?? 0;
			const drafts = { ...adminFeedbackReplyDraft };
			for (const f of adminFeedback) {
				if (!(f.id in drafts)) drafts[f.id] = f.admin_reply ?? '';
			}
			adminFeedbackReplyDraft = drafts;
		}
		if (announcementsRes) adminAnnouncements = announcementsRes.announcements ?? [];
		await loadAdminDeliveries();
	}

	async function saveRegistrationPolicy() {
		if (adminRegistrationBusy) return;
		adminRegistrationBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminUpdateRegistration(adminRegistrationPolicy);
			adminRegistration = res;
			adminRegistrationPolicy = res.policy;
			adminSettingOriginal = { ...adminSettingOriginal, registration_policy: res.policy };
			adminSettingDraft = { ...adminSettingDraft, registration_policy: res.policy };
			adminNotice = `新規登録ポリシーを「${registrationPolicyLabel(res.policy)}」に変更しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminRegistrationBusy = false;
		}
	}

	async function approvePendingRegistration(pending: PendingRegistrationInfo) {
		if (adminRegistrationBusy) return;
		adminRegistrationBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminApprovePending(pending.id);
			adminRegistration = await api.adminRegistration();
			adminRegistrationPolicy = adminRegistration.policy;
			adminUsers = (await api.adminUsers()).users ?? [];
			adminOverview = await api.adminOverview();
			adminNotice = `${res.account.display_name || res.account.username} さんの登録を承認しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminRegistrationBusy = false;
		}
	}

	async function rejectPendingRegistration(pending: PendingRegistrationInfo) {
		if (adminRegistrationBusy) return;
		if (!window.confirm(`${pending.display_name || pending.username} さんの登録申請を拒否しますか？`)) return;
		adminRegistrationBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminRejectPending(pending.id);
			adminRegistration = await api.adminRegistration();
			adminRegistrationPolicy = adminRegistration.policy;
			adminOverview = await api.adminOverview();
			adminNotice = `${pending.display_name || pending.username} さんの登録申請を拒否しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminRegistrationBusy = false;
		}
	}

	async function createInviteCode() {
		if (adminRegistrationBusy) return;
		const maxUses = Number.parseInt(adminInviteMaxUses.trim() || '1', 10);
		if (!Number.isFinite(maxUses) || maxUses < 0 || maxUses > 1000) {
			error = '最大使用回数は 0（無制限）〜1000 の整数で入力してください。';
			return;
		}
		let expiresInHours: number | undefined;
		if (adminInviteExpiresHours.trim()) {
			expiresInHours = Number.parseInt(adminInviteExpiresHours.trim(), 10);
			if (!Number.isFinite(expiresInHours) || expiresInHours < 1 || expiresInHours > 8760) {
				error = '有効期限は 1〜8760 時間の整数で入力してください。';
				return;
			}
		}
		adminRegistrationBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminCreateInvite({
				note: adminInviteNote.trim() || undefined,
				max_uses: maxUses,
				expires_in_hours: expiresInHours
			});
			adminInviteNote = '';
			adminInviteExpiresHours = '';
			adminRegistration = await api.adminRegistration();
			adminNotice = `招待コードを発行しました: ${res.invite.code}`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminRegistrationBusy = false;
		}
	}

	async function revokeInviteCode(invite: InviteInfo) {
		if (adminRegistrationBusy) return;
		if (!window.confirm('この招待コードを失効させますか？')) return;
		adminRegistrationBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminRevokeInvite(invite.id);
			adminRegistration = await api.adminRegistration();
			adminNotice = `招待コードを失効させました: ${invite.code}`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminRegistrationBusy = false;
		}
	}

	async function copyInviteCode(code: string) {
		try {
			await navigator.clipboard.writeText(code);
			adminNotice = `招待コードをコピーしました: ${code}`;
		} catch {
			adminNotice = `招待コード: ${code}`;
		}
	}

	async function saveAdminSettings() {
		if (adminBusy) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			const changed: Record<string, string> = {};
			for (const [key, value] of Object.entries(adminSettingDraft)) {
				if ((adminSettingOriginal[key] ?? '') !== value) changed[key] = value;
			}
			if (Object.keys(changed).length === 0) {
				adminNotice = '変更はありません';
				return;
			}
			const res = await api.adminUpdateSettings(changed);
			applyAdminSettingsResponse(res);
			adminDiffPreviewOpen = false;
			adminNotice = '設定を保存しました（要再起動の項目は次回起動時に反映されます）';
			void refreshAdminSettingsAndStatus();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function refreshAdminSettingsAndStatus() {
		try {
			const res = await api.adminSettings();
			applyAdminSettingsResponse(res);
			adminOverview = await api.adminOverview();
		} catch {
			// keep current state on background refresh failure
		}
	}

	function adminReauthEnabled(): boolean {
		const v = adminSettingOriginal['admin_reauth_required'];
		return v !== 'false' && v !== '0';
	}

	function adminReauthValid(): boolean {
		return !!adminReauthToken && Date.now() < adminReauthExpiresAt;
	}

	function requestAdminReauth(): Promise<boolean> {
		if (!adminReauthEnabled() || adminReauthValid()) return Promise.resolve(true);
		adminReauthPassword = '';
		adminReauthError = '';
		adminReauthOpen = true;
		return new Promise((resolve) => {
			adminReauthResolve = resolve;
		});
	}

	function closeAdminReauth(ok: boolean) {
		adminReauthOpen = false;
		adminReauthPassword = '';
		adminReauthError = '';
		const resolve = adminReauthResolve;
		adminReauthResolve = null;
		if (resolve) resolve(ok);
	}

	async function submitAdminReauth() {
		if (adminReauthBusy) return;
		if (!adminReauthPassword) {
			adminReauthError = 'パスワードを入力してください。';
			return;
		}
		adminReauthBusy = true;
		adminReauthError = '';
		try {
			const res = await api.adminReauth(adminReauthPassword);
			adminReauthToken = res.reauth_token;
			adminReauthExpiresAt = new Date(res.expires_at).getTime();
			closeAdminReauth(true);
		} catch (e) {
			adminReauthError = describeError(e);
		} finally {
			adminReauthBusy = false;
		}
	}

	function clearAdminReauthOnError(e: unknown) {
		if ((e as { code?: string })?.code === 'reauth_required') {
			adminReauthToken = '';
			adminReauthExpiresAt = 0;
		}
	}

	function resetSingleAdminSetting(key: string) {
		const def = adminSettingItemByKey[key]?.default ?? '';
		adminSettingDraft = { ...adminSettingDraft, [key]: def };
	}

	function resetAdminSettingsToDefaults(keys?: string[]) {
		const next = { ...adminSettingDraft };
		const targets = keys ?? Object.keys(next).filter((k) => k !== 'maintenance_mode');
		for (const key of targets) {
			const item = adminSettings.flatMap((g) => g.items).find((i) => i.key === key);
			if (item && item.required) continue;
			next[key] = item?.default ?? '';
		}
		adminSettingDraft = next;
		adminNotice = '編集中の値を既定値に戻しました。「設定を保存」または「差分を確認」で確定します。';
	}

	function selectAdminSettingGroup(name: string) {
		adminSettingGroup = name;
		adminSettingQuery = '';
		adminSettingChangedOnly = false;
		adminSettingMobileDetail = true;
	}

	function adminSettingGroupSummary(group: AdminSettingGroup) {
		const live = group.items.filter((item) => item.runtime).length;
		const restart = group.items.length - live;
		return `リアルタイム ${live} 件${restart > 0 ? ` ・ 要再起動 ${restart} 件` : ''}`;
	}

	async function applyAdminSettingResetsServerSide(keys: string[]) {
		if (keys.length === 0 || adminSettingsBusy) return;
		if (keys.length !== 1) {
			const ok = await requestAdminReauth();
			if (!ok) return;
		}
		adminSettingsBusy = true;
		error = '';
		try {
			const res = await api.adminResetSettings(keys, adminReauthToken);
			applyAdminSettingsResponse(res);
			adminOverview = await api.adminOverview();
			adminNotice = '選択した項目を既定値に戻しました';
		} catch (e) {
			clearAdminReauthOnError(e);
			error = describeError(e);
		} finally {
			adminSettingsBusy = false;
		}
	}

	async function exportAdminSettingsFile() {
		try {
			const res = await fetch(`${API_BASE}/api/v1/admin/settings/export`, { credentials: 'include' });
			if (!res.ok) throw new Error('export failed');
			const blob = await res.blob();
			const url = URL.createObjectURL(blob);
			const a = document.createElement('a');
			a.href = url;
			a.download = 'knotia-settings-export.json';
			document.body.appendChild(a);
			a.click();
			a.remove();
			URL.revokeObjectURL(url);
			adminNotice = '設定をエクスポートしました（パスワード類は除外されます）';
		} catch (e) {
			error = describeError(e);
		}
	}

	async function importAdminSettingsFile(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		try {
			const parsed = JSON.parse(await file.text()) as { values?: Record<string, unknown> } & Record<string, unknown>;
			const rawValues = (parsed.values && typeof parsed.values === 'object' ? parsed.values : parsed) as Record<string, unknown>;
			const values: Record<string, string> = {};
			for (const [k, v] of Object.entries(rawValues)) {
				if (k === 'format' || k === 'version' || k === 'exported_at' || k === 'excluded') continue;
				if (adminSettingItemByKey[k]?.type === 'password') continue;
				if (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean') {
					values[k] = String(v);
				}
			}
			if (Object.keys(values).length === 0) {
				error = 'インポートできる設定項目がありません。';
				return;
			}
			adminSettingsBusy = true;
			error = '';
			const res = await api.adminImportSettings(values);
			applyAdminSettingsResponse(res);
			adminOverview = await api.adminOverview();
			adminNotice = `設定をインポートしました（${res.imported} 件適用・${res.skipped_secret} 件の秘密項目はスキップ）`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminSettingsBusy = false;
			input.value = '';
		}
	}

	async function toggleMaintenanceMode(enable: boolean) {
		if (maintenanceBusy) return;
		if (enable && !window.confirm('メンテナンスモードを有効にしますか？\n一般ユーザーの投稿・編集・DMなどの書き込み操作が一時停止されます（閲覧とログインは可能です）。')) {
			return;
		}
		const reauthOk = await requestAdminReauth();
		if (!reauthOk) return;
		maintenanceBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminSetMaintenance(enable, maintenanceDraftMessage.trim(), adminReauthToken);
			maintenanceBannerMode = res.maintenance_mode;
			adminSettingOriginal = { ...adminSettingOriginal, maintenance_mode: res.maintenance_mode ? 'true' : 'false' };
			adminSettingDraft = { ...adminSettingDraft, maintenance_mode: res.maintenance_mode ? 'true' : 'false' };
			adminNotice = enable
				? 'メンテナンスモードを有効にしました。一般ユーザーの書き込みを停止しています。'
				: 'メンテナンスモードを解除しました。';
			await loadAnnouncements();
		} catch (e) {
			clearAdminReauthOnError(e);
			error = describeError(e);
		} finally {
			maintenanceBusy = false;
		}
	}

	async function downloadAdminBackup() {
		if (adminBackupBusy) return;
		adminBackupBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await fetch(`${API_BASE}/api/v1/admin/backup`, { credentials: 'include' });
			if (!res.ok) throw new Error('backup failed');
			const blob = await res.blob();
			const url = URL.createObjectURL(blob);
			const a = document.createElement('a');
			const stamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19);
			a.href = url;
			a.download = `knotia-backup-${stamp}.json`;
			document.body.appendChild(a);
			a.click();
			a.remove();
			URL.revokeObjectURL(url);
			adminNotice = 'バックアップ（スナップショット）をダウンロードしました。パスワードハッシュ等を含むため厳重に保管してください。';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBackupBusy = false;
		}
	}

	async function onAdminRestoreFileSelected(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		try {
			const text = await file.text();
			const data = JSON.parse(text) as unknown;
			adminRestorePending = { name: file.name, data };
			adminRestoreConfirmText = '';
		} catch {
			error = 'JSON ファイルの読み込みに失敗しました。';
		}
	}

	async function confirmAdminRestore() {
		if (!adminRestorePending || adminBackupBusy) return;
		if (adminRestoreConfirmText !== 'RESTORE') return;
		const reauthOk = await requestAdminReauth();
		if (!reauthOk) return;
		adminBackupBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminRestoreBackup(adminRestorePending.data, adminReauthToken);
			adminRestorePending = null;
			adminRestoreConfirmText = '';
			adminNotice = `スナップショットを復元しました（アカウント ${res.accounts} 件・投稿 ${res.posts} 件）。セッションが変わった場合は再ログインしてください。`;
			await loadAdmin();
			me = await api.me().catch(() => me);
		} catch (e) {
			clearAdminReauthOnError(e);
			error = describeError(e);
		} finally {
			adminBackupBusy = false;
		}
	}

	function mediaKindLabel(kind: string): string {
		switch (kind) {
			case 'image':
				return '画像';
			case 'video':
				return '動画';
			case 'audio':
				return '音声';
			default:
				return 'その他';
		}
	}

	async function loadAdminMediaList(resetOffset = false) {
		if (adminMediaListLoading || !hasAdminScope('settings.read')) return;
		if (resetOffset) adminMediaOffset = 0;
		adminMediaListLoading = true;
		try {
			const res = await api.adminMedia({
				filter: adminMediaFilter,
				kind: adminMediaKind || undefined,
				q: adminMediaQuery.trim() || undefined,
				sort: adminMediaSort,
				limit: adminMediaLimit,
				offset: adminMediaOffset
			});
			adminMediaItems = res.media ?? [];
			adminMediaTotal = res.total ?? 0;
			adminMediaOrphanCount = res.orphan_count ?? 0;
			adminMediaReferencedCount = res.referenced_count ?? 0;
			const visible = new Set(adminMediaItems.filter((m) => !m.referenced).map((m) => m.id));
			adminMediaSelectedIds = adminMediaSelectedIds.filter((id) => visible.has(id));
		} catch (e) {
			error = describeError(e);
		} finally {
			adminMediaListLoading = false;
		}
	}

	async function loadAdminMediaPage(direction: number) {
		const next = adminMediaOffset + direction * adminMediaLimit;
		if (next < 0 || next >= adminMediaTotal) return;
		adminMediaOffset = next;
		await loadAdminMediaList(false);
	}

	function resetAdminMediaFilters() {
		adminMediaFilter = 'all';
		adminMediaKind = '';
		adminMediaQuery = '';
		adminMediaSort = 'newest';
		void loadAdminMediaList(true);
	}

	function toggleAdminMediaSelected(id: string) {
		adminMediaSelectedIds = adminMediaSelectedIds.includes(id)
			? adminMediaSelectedIds.filter((x) => x !== id)
			: [...adminMediaSelectedIds, id];
	}

	async function loadAdminMediaStats() {
		if (adminMediaStatsLoading || !hasAdminScope('settings.read')) return;
		adminMediaStatsLoading = true;
		try {
			adminMediaStats = await api.adminMediaStats();
		} catch {
			// leave previous stats visible
		} finally {
			adminMediaStatsLoading = false;
		}
		await loadAdminMediaList(true);
	}

	async function runAdminMediaCleanup() {
		if (adminMediaCleanupBusy) return;
		const hours = Number.parseInt(adminMediaCleanupOlderHours || '0', 10);
		if (Number.isNaN(hours) || hours < 0) {
			error = '対象期間（時間）は0以上の整数で指定してください。';
			return;
		}
		const scope = hours === 0 ? 'すべての孤立メディア' : `最終アップロードから ${hours} 時間以上経過した孤立メディア`;
		if (!window.confirm(`${scope}を削除しますか？\nストレージ上のファイルとメタデータを削除します。この操作は取り消せません。`)) {
			return;
		}
		const reauthOk = await requestAdminReauth();
		if (!reauthOk) return;
		adminMediaCleanupBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminCleanupMedia({ olderThanHours: hours }, adminReauthToken);
			adminMediaStats = res.stats;
			adminMediaSelectedIds = [];
			adminNotice = `孤立メディアを ${res.deleted} 件削除し、${formatMediaSize(res.bytes_freed)} を解放しました`;
			await loadAdminMediaList(true);
		} catch (e) {
			clearAdminReauthOnError(e);
			error = describeError(e);
		} finally {
			adminMediaCleanupBusy = false;
		}
	}

	async function runAdminMediaSelectedCleanup() {
		if (adminMediaSelectedBusy || adminMediaSelectedIds.length === 0) return;
		const ids = [...adminMediaSelectedIds];
		if (
			!window.confirm(
				`選択した ${ids.length} 件の孤立メディアを削除しますか？\nストレージ上のファイルとメタデータを削除します。この操作は取り消せません。`
			)
		) {
			return;
		}
		const reauthOk = await requestAdminReauth();
		if (!reauthOk) return;
		adminMediaSelectedBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminCleanupMedia({ ids }, adminReauthToken);
			adminMediaStats = res.stats;
			adminMediaSelectedIds = [];
			const skipped = res.skipped ?? 0;
			adminNotice = `選択した孤立メディアを ${res.deleted} 件削除しました${skipped > 0 ? `（${skipped} 件は使用中または存在しないためスキップ）` : ''}（${formatMediaSize(res.bytes_freed)} を解放）`;
			await loadAdminMediaList(true);
		} catch (e) {
			clearAdminReauthOnError(e);
			error = describeError(e);
		} finally {
			adminMediaSelectedBusy = false;
		}
	}

	async function addRelay() {
		if (adminBusy || !relayUrl.trim()) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminAddRelay({
				protocol: relayProtocol,
				url: relayUrl.trim(),
				label: relayLabel.trim() || undefined
			});
			relayUrl = '';
			relayLabel = '';
			await loadAdmin();
			adminNotice = `リレーを追加しました: ${res.relay.url}`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function toggleRelay(relay: RelayInfo) {
		if (adminBusy) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminUpdateRelay(relay.id, !relay.enabled);
			await loadAdmin();
			adminNotice = `${relay.label || relay.url} を${relay.enabled ? '無効化' : '有効化'}しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function deleteRelay(id: string) {
		if (adminBusy) return;
		if (!window.confirm('このリレーを削除しますか？')) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminDeleteRelay(id);
			await loadAdmin();
			adminNotice = 'リレーを削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function loadAdminReports() {
		if (!hasAdminScope('reports')) return;
		const res = await api.adminReports(adminReportFilter);
		adminReports = res.reports ?? [];
	}

	async function resolveReport(report: ReportItem, action: 'resolved' | 'dismissed') {
		if (adminBusy) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminResolveReport(report.id, action);
			await loadAdmin();
			adminNotice = action === 'resolved' ? '通報を対応済みにしました' : '通報を却下しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function adminRemovePost(postId: string) {
		if (adminBusy) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminDeletePost(postId);
			await loadAdmin();
			adminNotice = '投稿を削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function reportPost(post: PostView) {
		if (!me) return;
		const reason = window.prompt('通報の理由を入力してください', '');
		if (!reason || !reason.trim()) return;
		error = '';
		notice = '';
		try {
			await api.createReport({ target_type: 'post', target_id: post.id, reason: reason.trim() });
			notice = '通報を送信しました。管理者が確認します。';
		} catch (e) {
			error = describeError(e);
		}
	}

	async function loadAdminDeliveries() {
		if (!hasAdminScope('deliveries')) return;
		const res = await api.adminDeliveries({
			status: adminFilterStatus || undefined,
			dead_letter: adminFilterDead,
			domain: adminDeliveryDomainFilter || undefined
		});
		adminDeliveriesList = res.deliveries ?? [];
		adminDeliverySummary = res.summary ?? null;
		adminDeliveryDomains = res.domains ?? [];
		if (adminDeliveryDetailId) {
			try {
				const detail = await api.adminDeliveryDetail(adminDeliveryDetailId);
				adminDeliveryDetail = detail.delivery;
				adminDeliveryDetailDomain = detail.domain;
				adminDeliveryDetailRetryable = detail.retryable;
			} catch {
				closeAdminDeliveryDetail();
			}
		}
	}

	function closeAdminDeliveryDetail() {
		adminDeliveryDetailId = null;
		adminDeliveryDetail = null;
		adminDeliveryDetailDomain = '';
		adminDeliveryDetailRetryable = false;
		adminDeliveryDetailLoading = false;
	}

	async function openAdminDeliveryDetail(id: string) {
		adminDeliveryDetailId = id;
		adminDeliveryDetailLoading = true;
		error = '';
		adminNotice = '';
		try {
			const detail = await api.adminDeliveryDetail(id);
			adminDeliveryDetail = detail.delivery;
			adminDeliveryDetailDomain = detail.domain;
			adminDeliveryDetailRetryable = detail.retryable;
		} catch (e) {
			error = describeError(e);
			closeAdminDeliveryDetail();
		} finally {
			adminDeliveryDetailLoading = false;
		}
	}

	function selectAdminDeliveryDomain(domain: string) {
		adminDeliveryDomainFilter = adminDeliveryDomainFilter === domain ? '' : domain;
		closeAdminDeliveryDetail();
		void loadAdminDeliveries();
	}

	async function retryAdminDelivery() {
		if (!adminDeliveryDetailId || adminDeliveryRetryBusy) return;
		const id = adminDeliveryDetailId;
		adminDeliveryRetryBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminRetryDelivery(id);
			const r = res.result;
			adminDeliveryDetail = res.delivery;
			adminDeliveryDetailRetryable = res.retryable;
			if (r.delivered) {
				adminNotice = '再送に成功しました';
			} else {
				adminNotice = `再送を試行しましたが配信に失敗しました: ${r.reason || res.delivery.reason || '不明なエラー'}`;
			}
			await loadAdminDeliveries();
			void refreshAdminOverview();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminDeliveryRetryBusy = false;
		}
	}

	async function retryAdminDeadLetters() {
		if (adminDeliveryRetryBusy) return;
		const count = adminDeliverySummary?.dead_letters ?? 0;
		if (count === 0) return;
		if (
			!window.confirm(
				`デッドレター ${count} 件を一括再送しますか？\n再送用データが保存された KNP 配信のみ再送され、それ以外はスキップされます。`
			)
		) {
			return;
		}
		adminDeliveryRetryBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminRetryDeliveries({ dead_letter: true });
			const parts = [`成功 ${res.delivered} 件`];
			if (res.failed > 0) parts.push(`失敗 ${res.failed} 件`);
			if (res.skipped > 0) parts.push(`スキップ ${res.skipped} 件`);
			if (res.truncated > 0) parts.push(`上限超過 ${res.truncated} 件`);
			adminNotice = `デッドレターを一括再送しました: ${parts.join(' / ')}`;
			await loadAdminDeliveries();
			void refreshAdminOverview();
		} catch (e) {
			error = describeError(e);
		} finally {
			adminDeliveryRetryBusy = false;
		}
	}

	async function blockDeliveryDomain() {
		if (!adminDeliveryDetailDomain || adminDeliveryRetryBusy) return;
		const domain = adminDeliveryDetailDomain;
		const reason = `配信ログからブロック: ${adminDeliveryDetail?.reason || '配信失敗'}`.slice(0, 500);
		if (!window.confirm(`${domain} を連合ブロックリストに追加しますか？`)) return;
		adminDeliveryRetryBusy = true;
		error = '';
		adminNotice = '';
		try {
			const policy = await api.adminFederationBlock(domain, reason);
			applyFederationPolicy(policy);
			adminOverview = await api.adminOverview();
			adminNotice = `${domain} をブロックリストに追加しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminDeliveryRetryBusy = false;
		}
	}

	function applyFederationPolicy(policy: FederationPolicy) {
		adminFederation = policy;
		adminMode = policy.mode === 'allowlist' ? 'allowlist' : 'open';
	}

	function federationEntriesFor(policy: FederationPolicy | null, kind: 'blocked' | 'allowed'): FederationEntry[] {
		if (!policy) return [];
		const listed = kind === 'blocked' ? policy.blocked_entries : policy.allowed_entries;
		if (listed && listed.length > 0) return listed;
		const names = kind === 'blocked' ? policy.blocked : policy.allowed;
		return (names ?? []).map((domain) => ({ domain }));
	}

	function normalizeFederationInput(raw: string): string {
		let d = raw.trim().toLowerCase();
		d = d.replace(/^https?:\/\//, '');
		d = d.replace(/\/+$/, '');
		return d;
	}

	function parseFederationDomains(text: string): string[] {
		return text
			.split(/[\s,]+/)
			.map(normalizeFederationInput)
			.filter((d) => d !== '' && !d.includes('/') && !d.includes('@'));
	}

	async function updateFederationPolicy(opts: {
		mode?: string;
		blockedEntries?: FederationEntry[];
		allowedEntries?: FederationEntry[];
		notice?: string;
	}): Promise<boolean> {
		if (adminBusy) return false;
		const base = adminFederation;
		const blockedEntries = opts.blockedEntries ?? federationEntriesFor(base, 'blocked');
		const allowedEntries = opts.allowedEntries ?? federationEntriesFor(base, 'allowed');
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			const policy = await api.adminFederationUpdate({
				mode: opts.mode ?? adminMode,
				blocked: blockedEntries.map((e) => e.domain),
				allowed: allowedEntries.map((e) => e.domain),
				blocked_entries: blockedEntries,
				allowed_entries: allowedEntries
			});
			applyFederationPolicy(policy);
			adminOverview = await api.adminOverview();
			adminNotice = opts.notice ?? '連合ポリシーを保存しました';
			return true;
		} catch (e) {
			error = describeError(e);
			return false;
		} finally {
			adminBusy = false;
		}
	}

	async function saveFederationMode() {
		await updateFederationPolicy({ mode: adminMode, notice: '連合モードを保存しました' });
	}

	async function submitFederationAdd(kind: 'blocked' | 'allowed') {
		const raw = kind === 'blocked' ? adminNewBlockedDomain : adminNewAllowedDomain;
		const reason = kind === 'blocked' ? adminNewBlockedReason : adminNewAllowedReason;
		const domains = parseFederationDomains(raw);
		if (domains.length === 0) {
			error = '追加するドメインを入力してください（例: example.com）。';
			return;
		}
		const entries = federationEntriesFor(adminFederation, kind);
		const existing = new Set(entries.map((e) => e.domain.toLowerCase()));
		const fresh = domains.filter((d) => !existing.has(d));
		if (fresh.length === 0) {
			error = '入力したドメインはすでにリストに存在します。';
			return;
		}
		const merged = [...entries, ...fresh.map((d) => ({ domain: d, reason: reason.trim() }))];
		const ok = await updateFederationPolicy({
			blockedEntries: kind === 'blocked' ? merged : undefined,
			allowedEntries: kind === 'allowed' ? merged : undefined,
			notice: `${fresh.length} 件のドメインを${kind === 'blocked' ? 'ブロック' : '許可'}リストに追加しました`
		});
		if (ok) {
			if (kind === 'blocked') {
				adminNewBlockedDomain = '';
				adminNewBlockedReason = '';
			} else {
				adminNewAllowedDomain = '';
				adminNewAllowedReason = '';
			}
		}
	}

	async function submitFederationBulk() {
		const kind = adminFederationBulkMode;
		if (!kind) return;
		const parsed = parseFederationDomains(adminFederationBulkText);
		if (parsed.length === 0) {
			error = '追加するドメインを1行に1つ（またはカンマ区切り）で入力してください。';
			return;
		}
		const entries = federationEntriesFor(adminFederation, kind);
		const existing = new Set(entries.map((e) => e.domain.toLowerCase()));
		const fresh = Array.from(new Set(parsed.filter((d) => !existing.has(d))));
		if (fresh.length === 0) {
			error = '入力したドメインはすべてリストに存在します。';
			return;
		}
		const merged = [...entries, ...fresh.map((d) => ({ domain: d, reason: adminFederationBulkReason.trim() }))];
		const ok = await updateFederationPolicy({
			blockedEntries: kind === 'blocked' ? merged : undefined,
			allowedEntries: kind === 'allowed' ? merged : undefined,
			notice: `${fresh.length} 件のドメインを${kind === 'blocked' ? 'ブロック' : '許可'}リストに追加しました`
		});
		if (ok) {
			adminFederationBulkText = '';
			adminFederationBulkReason = '';
			adminFederationBulkMode = null;
		}
	}

	async function removeFederationDomain(kind: 'blocked' | 'allowed', domain: string) {
		if (!window.confirm(`${domain} を${kind === 'blocked' ? 'ブロック' : '許可'}リストから削除しますか？`)) return;
		const entries = federationEntriesFor(adminFederation, kind).filter((e) => e.domain !== domain);
		await updateFederationPolicy({
			blockedEntries: kind === 'blocked' ? entries : undefined,
			allowedEntries: kind === 'allowed' ? entries : undefined,
			notice: `${domain} をリストから削除しました`
		});
	}

	function exportFederationPolicy() {
		if (!adminFederation) return;
		const blockedEntries = federationEntriesFor(adminFederation, 'blocked');
		const allowedEntries = federationEntriesFor(adminFederation, 'allowed');
		const payload = {
			mode: adminMode,
			blocked: blockedEntries.map((e) => e.domain),
			allowed: allowedEntries.map((e) => e.domain),
			blocked_entries: blockedEntries,
			allowed_entries: allowedEntries
		};
		const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' });
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = 'knotia-federation-policy.json';
		document.body.appendChild(a);
		a.click();
		a.remove();
		URL.revokeObjectURL(url);
		adminNotice = '連合ポリシーをエクスポートしました';
	}

	async function importFederationPolicy(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		try {
			const data = JSON.parse(await file.text()) as Partial<FederationPolicy>;
			const parseEntries = (entries: unknown, names: unknown): FederationEntry[] => {
				const out: FederationEntry[] = [];
				const seen = new Set<string>();
				const add = (domainRaw: string, reason: string) => {
					const d = normalizeFederationInput(domainRaw);
					if (!d || d.includes('/') || d.includes('@') || seen.has(d)) return;
					seen.add(d);
					out.push({ domain: d, reason });
				};
				if (Array.isArray(entries)) {
					for (const raw of entries) {
						if (raw && typeof raw === 'object') {
							const e = raw as Partial<FederationEntry>;
							add(String(e.domain ?? ''), String(e.reason ?? ''));
						}
					}
				}
				if (Array.isArray(names)) {
					for (const raw of names) add(String(raw ?? ''), '');
				}
				return out;
			};
			const blockedEntries = parseEntries(data.blocked_entries, data.blocked);
			const allowedEntries = parseEntries(data.allowed_entries, data.allowed);
			if (blockedEntries.length === 0 && allowedEntries.length === 0 && !data.mode) {
				error = 'インポートするポリシーが空か、形式が正しくありません。';
				return;
			}
			const mode = data.mode === 'allowlist' || data.mode === 'open' ? data.mode : adminMode;
			if (
				!window.confirm(
					`連合ポリシーをインポートして置き換えます（ブロック ${blockedEntries.length} 件 / 許可 ${allowedEntries.length} 件 / モード ${mode}）。よろしいですか？`
				)
			) {
				return;
			}
			const ok = await updateFederationPolicy({
				mode,
				blockedEntries,
				allowedEntries,
				notice: '連合ポリシーをインポートしました'
			});
			if (ok) {
				adminFederationBlockedQuery = '';
				adminFederationAllowedQuery = '';
			}
		} catch {
			error = 'JSON ファイルの読み込みに失敗しました。';
		} finally {
			input.value = '';
		}
	}

	async function rotateKNPKey() {
		if (adminBusy) return;
		if (!window.confirm('KNP インスタンス鍵をローテーションします。旧鍵は猶予期間中も検証に使われます。続けますか？')) {
			return;
		}
		const reauthOk = await requestAdminReauth();
		if (!reauthOk) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminRotateKNPKey(undefined, adminReauthToken);
			const rotation = res.rotation;
			adminNotice = `KNP 鍵をローテーションしました（新公開鍵: ${rotation.publicKey.slice(0, 16)}… / 旧鍵の猶予期限: ${new Date(rotation.grace_until).toLocaleString('ja-JP')}）`;
		} catch (e) {
			clearAdminReauthOnError(e);
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function loadAdminUsers() {
		if (!hasAdminScope('users.read')) return;
		const res = await api.adminUsers();
		adminUsers = res.users ?? [];
	}

	function resetAdminUserDetailForms() {
		adminSuspendFormOpen = false;
		adminSuspendReason = '';
		adminSuspendUntil = '';
		adminNoteDraft = '';
		adminResetCode = null;
		adminAnonymizeOpen = false;
		adminAnonymizeConfirm = '';
	}

	function closeAdminUserDetail() {
		adminUserDetailId = null;
		adminUserDetail = null;
		resetAdminUserDetailForms();
	}

	async function openAdminUserDetail(user: AdminUser) {
		adminUserDetailId = user.id;
		adminUserDetail = null;
		adminUserDetailLoading = true;
		adminSuspendFormOpen = false;
		adminSuspendReason = '';
		adminSuspendUntil = '';
		adminResetCode = null;
		adminAnonymizeOpen = false;
		adminAnonymizeConfirm = '';
		error = '';
		adminNotice = '';
		try {
			const detail = await api.adminUserDetail(user.id);
			adminUserDetail = detail;
			adminNoteDraft = detail.admin_note ?? '';
		} catch (e) {
			error = describeError(e);
			adminUserDetailId = null;
		} finally {
			adminUserDetailLoading = false;
		}
	}

	async function reloadAdminUserDetail() {
		if (!adminUserDetailId) return;
		const detail = await api.adminUserDetail(adminUserDetailId);
		adminUserDetail = detail;
		adminNoteDraft = detail.admin_note ?? '';
	}

	async function refreshAdminUserAfterAction(userId: string) {
		await loadAdminUsers();
		if (adminUserDetailId === userId) await reloadAdminUserDetail();
	}

	async function setUserRole(user: { id: string; handle: string; role?: string }, role: string) {
		if (adminBusy || adminUserActionBusy || !me) return;
		if (!hasAdminScope('users.role')) {
			error = 'ロールの変更にはフル管理者権限が必要です。';
			return;
		}
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminUpdateUser(user.id, { role });
			await refreshAdminUserAfterAction(user.id);
			adminNotice = `${user.handle} のロールを「${roleLabel(role)}」に変更しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function toggleUserDisabled(user: { id: string; handle: string; disabled?: boolean }) {
		if (adminBusy || adminUserActionBusy) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			const disabled = !user.disabled;
			await api.adminUpdateUser(user.id, { disabled });
			await refreshAdminUserAfterAction(user.id);
			adminNotice = `${user.handle} を${disabled ? '無効化' : '有効化'}しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function saveAdminUserNote() {
		if (!adminUserDetail || adminUserActionBusy) return;
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			const detail = adminUserDetail;
			await api.adminUpdateUser(detail.id, { admin_note: adminNoteDraft.trim() });
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = '管理者メモを保存しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function suspendAdminUser() {
		if (!adminUserDetail || adminUserActionBusy) return;
		let untilIso = '';
		if (adminSuspendUntil) {
			const parsed = new Date(adminSuspendUntil);
			if (Number.isNaN(parsed.getTime())) {
				error = '停止期限の日時が不正です。';
				return;
			}
			if (parsed.getTime() <= Date.now()) {
				error = '停止期限は現在より未来の日時を指定してください。';
				return;
			}
			untilIso = parsed.toISOString();
		}
		const detail = adminUserDetail;
		const reason = adminSuspendReason.trim();
		const scope = `「${reason || '理由なし'}」${untilIso ? `／期限 ${new Date(untilIso).toLocaleString('ja-JP')}` : '／無期限'}`;
		if (!window.confirm(`${detail.handle} を停止します（${scope}）。\n全セッションとAPIトークンが失効します。よろしいですか？`)) {
			return;
		}
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminUpdateUser(detail.id, {
				disabled: true,
				disabled_reason: reason,
				disabled_until: untilIso
			});
			adminSuspendFormOpen = false;
			adminSuspendReason = '';
			adminSuspendUntil = '';
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = `${detail.handle} を停止し、セッションとAPIトークンを失効させました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function unsuspendAdminUser() {
		if (!adminUserDetail || adminUserActionBusy) return;
		const detail = adminUserDetail;
		if (!window.confirm(`${detail.handle} の停止を解除して有効化しますか？`)) return;
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminUpdateUser(detail.id, { disabled: false });
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = `${detail.handle} の停止を解除しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function revokeAdminUserSessions() {
		if (!adminUserDetail || adminUserActionBusy) return;
		const detail = adminUserDetail;
		if (!window.confirm(`${detail.handle} の全ログインセッションを失効させますか？`)) return;
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminRevokeUserSessions(detail.id);
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = `${res.revoked} 件のセッションを失効させました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function revokeAdminUserTokens() {
		if (!adminUserDetail || adminUserActionBusy) return;
		const detail = adminUserDetail;
		if (!window.confirm(`${detail.handle} の API トークンをすべて失効させますか？`)) return;
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminRevokeUserTokens(detail.id);
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = `${res.revoked} 件の API トークンを失効させました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function revokeAdminUserToken(token: APITokenInfo) {
		if (!adminUserDetail || adminUserActionBusy) return;
		const detail = adminUserDetail;
		if (!window.confirm(`API トークン「${token.name || token.prefix}」を失効させますか？`)) return;
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminRevokeUserToken(detail.id, token.id);
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = `API トークン「${token.name || token.prefix}」を失効させました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function revokeAdminUserPasskey(passkey: { id: string; name?: string }) {
		if (!adminUserDetail || adminUserActionBusy) return;
		const detail = adminUserDetail;
		if (!window.confirm(`パスキー「${passkey.name || passkey.id}」を削除しますか？`)) return;
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminRevokeUserPasskey(detail.id, passkey.id);
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = `パスキー「${passkey.name || passkey.id}」を削除しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function resetAdminUserTwoFactor() {
		if (!adminUserDetail || adminUserActionBusy) return;
		const detail = adminUserDetail;
		if (
			!window.confirm(
				`${detail.handle} の 2段階認証（TOTP）をリセットしますか？\nTOTP シークレットとリカバリーコードを削除します。次回ログイン時に再登録が必要です。現在のセッションは失効しません。`
			)
		) {
			return;
		}
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminResetUserTwoFactor(detail.id);
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = res.was_enabled
				? `${detail.handle} の 2段階認証をリセットしました`
				: `${detail.handle} は 2段階認証を設定していません`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function createAdminPasswordReset() {
		if (!adminUserDetail || adminUserActionBusy) return;
		const detail = adminUserDetail;
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminCreatePasswordReset(detail.id);
			adminResetCode = { code: res.code, expires_at: res.expires_at, username: res.username };
			await reloadAdminUserDetail();
			adminNotice = 'パスワード再設定コードを発行しました（一度だけ表示されます）';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function anonymizeAdminUser() {
		if (!adminUserDetail || adminUserActionBusy) return;
		const detail = adminUserDetail;
		if (adminAnonymizeConfirm.trim().toLowerCase() !== detail.username.toLowerCase()) {
			error = '確認のためユーザー名を正しく入力してください。';
			return;
		}
		if (
			!window.confirm(
				`${detail.handle} を匿名化して無効化します。\nプロフィール情報を消去し、全セッション・APIトークン・パスキーを失効させます。既存の投稿は「削除済みユーザー」名義で残ります。この操作は取り消せません。よろしいですか？`
			)
		) {
			return;
		}
		const reauthOk = await requestAdminReauth();
		if (!reauthOk) return;
		adminUserActionBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminAnonymizeUser(detail.id, adminAnonymizeConfirm.trim(), adminReauthToken);
			adminAnonymizeOpen = false;
			adminAnonymizeConfirm = '';
			await refreshAdminUserAfterAction(detail.id);
			adminNotice = `${detail.handle} を匿名化して無効化しました`;
		} catch (e) {
			clearAdminReauthOnError(e);
			error = describeError(e);
		} finally {
			adminUserActionBusy = false;
		}
	}

	async function setScope(next: 'home' | 'local' | 'global') {
		scope = next;
		activeViewId = null;
		view = 'home';
		searchResults = null;
		error = '';
		restoreTimelineOnLoad = true;
		try {
			await loadTimeline();
		} catch (e) {
			error = describeError(e);
		}
	}

	async function setFilter(value: string) {
		filterProtocol = value;
		try {
			localStorage.setItem('knotia-timeline-filter', value);
		} catch {
			// ignore storage errors
		}
		activeViewId = null;
		error = '';
		restoreTimelineOnLoad = true;
		try {
			await loadTimeline();
		} catch (e) {
			error = describeError(e);
		}
	}

	function restoreComposerAutoDraft() {
		if (composerText.trim() || composerAttachments.length > 0 || quotedPost || editingDraftId) return;
		try {
			const raw = localStorage.getItem('knotia-composer-autodraft');
			if (!raw) return;
			const draft = JSON.parse(raw) as { text?: string; visibility?: string; attachments?: Attachment[]; saved_at?: string; cw_enabled?: boolean; cw?: string };
			if (!draft || typeof draft.text !== 'string') return;
			composerDraftRestoring = true;
			composerText = draft.text;
			composerCwEnabled = !!draft.cw_enabled;
			composerContentWarning = typeof draft.cw === 'string' ? draft.cw : '';
			if (draft.visibility && VISIBILITIES.includes(draft.visibility)) composerVisibility = draft.visibility;
			if (Array.isArray(draft.attachments)) composerAttachments = draft.attachments;
			composerDraftSavedAt = draft.saved_at
				? new Date(draft.saved_at).toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit' })
				: '';
			composerDraftRestoring = false;
		} catch {
			// ignore malformed local draft
		}
	}

	function focusComposer() {
		restoreComposerAutoDraft();
		composerOpen = true;
		error = '';
		if (concrntReady && concrntCommunities.length === 0) void loadConcrntCommunities();
		void tick().then(() => composerEl?.focus());
	}

	function closeComposer() {
		composerOpen = false;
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

	function resetComposer() {
		composerEmojiOpen = false;
		composerDragOver = false;
		composerText = '';
		composerAttachments = [];
		composerPollEnabled = false;
		composerPollOptions = ['', ''];
		composerPollMultiple = false;
		composerPollDuration = 0;
		composerCwEnabled = false;
		composerContentWarning = '';
		quotedPost = null;
		editingDraftId = null;
		scheduleAt = '';
	}

	function composerValidation(): string | null {
		if (composerPollEnabled) {
			const options = composerPollOptions.map((o) => o.trim()).filter(Boolean);
			if (options.length < 2) return '投票の選択肢を2つ以上入力してください。';
			if (options.some((o) => o.length > 80)) return '投票の選択肢は80文字以内にしてください。';
		}
		if (
			!composerText.trim() &&
			composerAttachments.length === 0 &&
			!composerPollEnabled &&
			!quotedPost
		) {
			return '投稿内容が空です。';
		}
		return null;
	}

	function composerDraftPayload(scheduledAt?: string) {
		const pollOptions = composerPollOptions.map((o) => o.trim()).filter(Boolean);
		const contentWarning = composerCwEnabled ? composerContentWarning.trim() : '';
		return {
			content: composerText.trim(),
			content_warning: contentWarning || undefined,
			visibility: composerVisibility,
			attachments: composerAttachments.length > 0 ? composerAttachments : undefined,
			quoted_post_id: quotedPost?.id,
			poll: composerPollEnabled
				? { options: pollOptions, multiple: composerPollMultiple, expires_in: composerPollDuration }
				: undefined,
			scheduled_at: scheduledAt ?? null
		};
	}

	function toDatetimeLocal(iso: string): string {
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '';
		const pad = (n: number) => String(n).padStart(2, '0');
		return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
	}

	async function loadDrafts() {
		if (!me) return;
		draftsLoading = true;
		try {
			const res = await api.drafts();
			drafts = res.drafts ?? [];
		} catch {
			// keep previous snapshot
		} finally {
			draftsLoading = false;
		}
	}

	async function saveComposerDraft(scheduled: boolean) {
		if (!me || draftBusy || busy || composerUploading) return;
		const validation = composerValidation();
		if (validation) {
			error = validation;
			return;
		}
		let scheduledAt: string | undefined;
		if (scheduled) {
			if (!scheduleAt) {
				error = '予約日時を指定してください。';
				return;
			}
			const date = new Date(scheduleAt);
			if (Number.isNaN(date.getTime()) || date.getTime() <= Date.now()) {
				error = '予約日時は未来の日時を指定してください。';
				return;
			}
			scheduledAt = date.toISOString();
		}
		draftBusy = true;
		error = '';
		notice = '';
		try {
			const payload = composerDraftPayload(scheduledAt);
			const res = editingDraftId
				? await api.updateDraft(editingDraftId, payload)
				: await api.createDraft(payload);
			const saved = res.draft;
			resetComposer();
			composerOpen = false;
			await loadDrafts();
			notice =
				saved.status === 'scheduled' && saved.scheduled_at
					? `予約投稿を登録しました（${new Date(saved.scheduled_at).toLocaleString('ja-JP')}）`
					: '下書きを保存しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			draftBusy = false;
		}
	}

	function cancelDraftEdit() {
		resetComposer();
		notice = '下書きの編集をやめました';
	}

	async function editDraft(draft: DraftInfo) {
		editingDraftId = draft.id;
		composerText = draft.content;
		composerCwEnabled = !!draft.content_warning;
		composerContentWarning = draft.content_warning ?? '';
		composerVisibility = draft.visibility;
		composerAttachments = draft.attachments ?? [];
		composerPollEnabled = !!draft.poll;
		composerPollOptions =
			draft.poll && draft.poll.options.length >= 2 ? [...draft.poll.options] : ['', ''];
		composerPollMultiple = draft.poll?.multiple ?? false;
		composerPollDuration = draft.poll?.expires_in ?? 0;
		scheduleAt = draft.scheduled_at ? toDatetimeLocal(draft.scheduled_at) : '';
		quotedPost = null;
		if (draft.quoted_post_id) {
			try {
				quotedPost = await api.post(draft.quoted_post_id);
			} catch {
				quotedPost = null;
			}
		}
		error = '';
		composerOpen = true;
		notice = '下書きを編集中です。保存または投稿してください。';
		void tick().then(() => composerEl?.focus());
	}

	async function publishDraftNow(draft: DraftInfo) {
		if (!me || busy) return;
		if (
			draft.scheduled_at &&
			!window.confirm(
				`予約投稿「${draft.content.slice(0, 40)}${draft.content.length > 40 ? '…' : ''}」を今すぐ公開しますか？`
			)
		) {
			return;
		}
		busy = true;
		error = '';
		notice = '';
		try {
			const res = await api.publishDraft(draft.id);
			drafts = drafts.filter((d) => d.id !== draft.id);
			if (editingDraftId === draft.id) resetComposer();
			lastDeliveries = res.deliveries ?? [];
			composerDeliveries = res.deliveries ?? [];
			await Promise.all([loadTimeline(), loadTrends(), refreshMe()]);
			if (view === 'profile') await loadProfilePosts();
			notice = '投稿を公開しました';
		} catch (e) {
			error = describeError(e);
			await loadDrafts();
		} finally {
			busy = false;
		}
	}

	async function removeDraft(draft: DraftInfo) {
		if (busy) return;
		if (!window.confirm('この下書き・予約投稿を削除しますか？')) return;
		busy = true;
		error = '';
		notice = '';
		try {
			await api.deleteDraft(draft.id);
			drafts = drafts.filter((d) => d.id !== draft.id);
			if (editingDraftId === draft.id) resetComposer();
			notice = '下書きを削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function loadLists() {
		if (!me) return;
		listsLoading = true;
		try {
			const res = await api.lists();
			lists = res.lists ?? [];
			if (activeListId && !lists.some((l) => l.id === activeListId)) {
				activeListId = null;
				activeList = null;
				listMembers = [];
				listPosts = [];
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			listsLoading = false;
		}
	}

	async function loadActiveList() {
		if (!activeListId) return;
		listTimelineLoading = true;
		try {
			const detail = await api.list(activeListId);
			activeList = detail.list;
			listMembers = detail.list.members ?? [];
			const timelineRes = await api.listTimeline(activeListId, 100);
			listPosts = timelineRes.posts ?? [];
			if (timelineRes.list) activeList = { ...activeList, ...timelineRes.list, members: listMembers };
		} catch (e) {
			error = describeError(e);
			activeListId = null;
			activeList = null;
			listMembers = [];
			listPosts = [];
		} finally {
			listTimelineLoading = false;
		}
	}

	async function openList(list: UserListInfo) {
		activeListId = list.id;
		activeList = list;
		error = '';
		notice = '';
		await loadActiveList();
	}

	async function backToLists() {
		activeListId = null;
		activeList = null;
		listMembers = [];
		listPosts = [];
		await loadLists();
	}

	function openListCreate() {
		listFormEditingId = null;
		listFormTitle = '';
		listFormDescription = '';
		listFormOpen = true;
		error = '';
	}

	function openListEdit(list: UserListInfo) {
		listFormEditingId = list.id;
		listFormTitle = list.title;
		listFormDescription = list.description ?? '';
		listFormOpen = true;
		error = '';
	}

	function closeListForm() {
		if (listFormBusy) return;
		listFormOpen = false;
		listFormEditingId = null;
		listFormTitle = '';
		listFormDescription = '';
	}

	async function saveListForm() {
		if (!me || listFormBusy) return;
		const title = listFormTitle.trim();
		if (!title) {
			error = 'リスト名を入力してください。';
			return;
		}
		listFormBusy = true;
		error = '';
		notice = '';
		try {
			if (listFormEditingId) {
				const res = await api.updateList(listFormEditingId, {
					title,
					description: listFormDescription.trim()
				});
				if (activeListId === res.list.id) {
					activeList = res.list;
					listMembers = res.list.members ?? listMembers;
				}
				closeListForm();
				await loadLists();
				notice = `リスト「${res.list.title}」を更新しました`;
			} else {
				const res = await api.createList(title, listFormDescription.trim());
				closeListForm();
				await loadLists();
				activeListId = res.list.id;
				activeList = res.list;
				listMembers = res.list.members ?? [];
				listPosts = [];
				notice = `リスト「${res.list.title}」を作成しました`;
			}
		} catch (e) {
			error = describeError(e);
		} finally {
			listFormBusy = false;
		}
	}

	async function deleteList(list: UserListInfo) {
		if (busy) return;
		if (!window.confirm(`リスト「${list.title}」を削除しますか？`)) return;
		busy = true;
		error = '';
		notice = '';
		try {
			await api.deleteList(list.id);
			if (activeListId === list.id) {
				activeListId = null;
				activeList = null;
				listMembers = [];
				listPosts = [];
			}
			await loadLists();
			notice = 'リストを削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function removeListMemberFromActive(member: ListMemberInfo) {
		if (!activeListId || busy) return;
		busy = true;
		error = '';
		notice = '';
		try {
			await api.removeListMember(activeListId, member.id);
			await Promise.all([loadActiveList(), loadLists()]);
			notice = 'メンバーをリストから削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function listActorQuery(author: Author) {
		return {
			protocol: author.protocol,
			id: author.id,
			handle: author.handle,
			local_account_id: author.local_account_id
		};
	}

	async function openListMembership(post: PostView) {
		if (!me) return;
		error = '';
		notice = '';
		listMemberBusy = true;
		try {
			const res = await api.lists(listActorQuery(post.author));
			listMemberModalLists = res.lists ?? [];
			listMemberModalAuthor = post.author;
		} catch (e) {
			error = describeError(e);
		} finally {
			listMemberBusy = false;
		}
	}

	function closeListMembership() {
		if (listMemberBusy) return;
		listMemberModalAuthor = null;
		listMemberModalLists = [];
	}

	async function toggleListMembership(item: UserListInfo) {
		const author = listMemberModalAuthor;
		if (!author || listMemberBusy) return;
		listMemberBusy = true;
		error = '';
		notice = '';
		try {
			if (item.contains_member_id) {
				await api.removeListMember(item.id, item.contains_member_id);
				notice = `リスト「${item.title}」から削除しました`;
			} else {
				await api.addListMember(item.id, {
					actor_id: author.id,
					local_account_id: author.local_account_id,
					handle: author.handle,
					display_name: author.display_name,
					avatar_url: author.avatar_url,
					instance: author.instance,
					protocol: author.protocol
				});
				notice = `リスト「${item.title}」に追加しました`;
			}
			const res = await api.lists(listActorQuery(author));
			listMemberModalLists = res.lists ?? [];
			await loadLists();
			if (activeListId) await loadActiveList();
		} catch (e) {
			error = describeError(e);
		} finally {
			listMemberBusy = false;
		}
	}

	async function loadSavedSearches() {
		if (!me) return;
		try {
			const res = await api.savedSearches();
			savedSearches = res.searches ?? [];
		} catch {
			savedSearches = [];
		}
	}

	function currentSearchSavedQuery(): string {
		const parts = [searchQuery.trim()];
		if (searchFrom.trim()) parts.push(`from:${searchFrom.trim()}`);
		if (searchHas) parts.push(`has:${searchHas}`);
		if (searchIs) parts.push(`is:${searchIs}`);
		if (searchSince) parts.push(`since:${searchSince}`);
		if (searchUntil) parts.push(`until:${searchUntil}`);
		if (searchProtocol) parts.push(`protocol:${searchProtocol}`);
		if (searchSort === 'oldest') parts.push('sort:oldest');
		return parts.filter(Boolean).join(' ').trim();
	}

	async function saveCurrentSearch() {
		const query = currentSearchSavedQuery();
		if (!query) return;
		if ([...query].length > 200) {
			error = '検索条件が長すぎます（保存できる検索は200文字までです）。';
			return;
		}
		error = '';
		notice = '';
		try {
			await api.createSavedSearch(query);
			await loadSavedSearches();
			notice = `検索「${query}」を保存しました`;
		} catch (e) {
			error = describeError(e);
		}
	}

	async function applySavedSearch(search: SavedSearchInfo) {
		searchFrom = '';
		searchHas = '';
		searchIs = '';
		searchSince = '';
		searchUntil = '';
		searchProtocol = '';
		searchSort = 'latest';
		searchQuery = search.query;
		await doSearch();
	}

	async function removeSavedSearch(search: SavedSearchInfo) {
		error = '';
		try {
			await api.deleteSavedSearch(search.id);
			await loadSavedSearches();
			notice = '保存した検索を削除しました';
		} catch (e) {
			error = describeError(e);
		}
	}

	function openFeedFilter(feed: FeedInfo) {
		editingFeedId = feed.id;
		feedIncludeText = (feed.include_keywords ?? []).join(', ');
		feedExcludeText = (feed.exclude_keywords ?? []).join(', ');
		feedRequireMedia = !!feed.require_media;
		error = '';
	}

	function cancelFeedFilter() {
		if (feedFilterBusy) return;
		editingFeedId = null;
	}

	function parseFeedKeywords(text: string): string[] {
		return text
			.split(/[,、\n]/)
			.map((v) => v.trim())
			.filter(Boolean);
	}

	function feedFilterSummary(feed: FeedInfo): string {
		const parts: string[] = [];
		if (feed.include_keywords?.length) parts.push(`含む: ${feed.include_keywords.join(', ')}`);
		if (feed.exclude_keywords?.length) parts.push(`除外: ${feed.exclude_keywords.join(', ')}`);
		if (feed.require_media) parts.push('メディア必須');
		return parts.join(' / ');
	}

	async function saveFeedFilter(feed: FeedInfo) {
		if (feedFilterBusy) return;
		feedFilterBusy = true;
		error = '';
		notice = '';
		try {
			const res = await api.updateFeed(feed.id, {
				include_keywords: parseFeedKeywords(feedIncludeText),
				exclude_keywords: parseFeedKeywords(feedExcludeText),
				require_media: feedRequireMedia
			});
			feeds = feeds.map((f) => (f.id === feed.id ? res.feed : f));
			editingFeedId = null;
			notice = 'フィードのフィルターを保存しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			feedFilterBusy = false;
		}
	}

	async function loadAnnouncements() {
		if (!me) return;
		try {
			const res = await api.announcements();
			announcements = res.announcements ?? [];
		} catch {
			announcements = [];
		}
		try {
			const info = await api.registrationInfo();
			maintenanceBannerMode = !!info.maintenance_mode;
		} catch {
			// keep last known maintenance state
		}
	}

	function dismissAnnouncement(id: string) {
		if (!dismissedAnnouncementIds.includes(id)) {
			dismissedAnnouncementIds = [...dismissedAnnouncementIds, id];
			try {
				localStorage.setItem('knotia-dismissed-announcements', JSON.stringify(dismissedAnnouncementIds));
			} catch {
				// ignore storage errors
			}
		}
	}

	async function loadMyFeedback() {
		if (!me) return;
		myFeedbackLoading = true;
		try {
			const res = await api.myFeedback();
			myFeedback = res.feedback ?? [];
		} catch (e) {
			error = describeError(e);
			myFeedback = [];
		} finally {
			myFeedbackLoading = false;
		}
	}

	async function submitFeedback() {
		if (!me || feedbackBusy) return;
		const message = feedbackMessage.trim();
		if (!message) {
			error = 'フィードバックの内容を入力してください。';
			return;
		}
		feedbackBusy = true;
		error = '';
		notice = '';
		try {
			await api.createFeedback({
				category: feedbackCategory,
				subject: feedbackSubject.trim(),
				message
			});
			feedbackSubject = '';
			feedbackMessage = '';
			await loadMyFeedback();
			notice = 'フィードバックを送信しました。ありがとうございます！';
		} catch (e) {
			error = describeError(e);
		} finally {
			feedbackBusy = false;
		}
	}

	async function openFeedbackView() {
		await openSettings('feedback');
	}

	function notificationMatchesType(n: NotificationItem, filter: string): boolean {
		switch (filter) {
			case 'all':
				return true;
			case 'unread':
				return !n.read;
			case 'like':
				return n.type === 'like' || n.type === 'reaction' || n.type === 'repost';
			case 'reply':
				return n.type === 'reply';
			case 'mention':
				return n.type === 'mention';
			case 'follow':
				return n.type === 'follow';
			case 'dm':
				return n.type === 'direct_message';
			default:
				return n.type === filter;
		}
	}

	function groupNotifications(list: NotificationItem[]): NotificationGroup[] {
		const out: NotificationGroup[] = [];
		const index = new Map<string, NotificationGroup>();
		for (const n of list) {
			const groupable = (n.type === 'like' || n.type === 'reaction' || n.type === 'repost') && !!n.post_id;
			const key = groupable ? `${n.type}:${n.post_id}` : n.id;
			let group = index.get(key);
			if (!group) {
				group = { key, items: [], primary: n, read: n.read, count: 0 };
				index.set(key, group);
				out.push(group);
			}
			group.items.push(n);
			group.count++;
			if (!n.read) group.read = false;
		}
		return out;
	}

	function notificationGroupActors(group: NotificationGroup): string {
		const names: string[] = [];
		for (const item of group.items) {
			const name = item.actor.display_name || item.actor.handle || item.actor.id;
			if (name && !names.includes(name)) names.push(name);
		}
		if (names.length <= 2) return names.join('、');
		return `${names.slice(0, 2).join('、')} 他${names.length - 2}人`;
	}

	function notificationGroupSummary(group: NotificationGroup): string {
		if (group.count <= 1) return group.primary.summary || group.primary.type;
		switch (group.primary.type) {
			case 'like':
				return `がいいねしました（${group.count}件）`;
			case 'reaction':
				return `がリアクションしました（${group.count}件）`;
			case 'repost':
				return `がリポストしました（${group.count}件）`;
			default:
				return group.primary.summary || group.primary.type;
		}
	}

	async function markNotificationRead(n: NotificationItem) {
		if (n.read) return;
		try {
			await api.notificationRead(n.id);
			notifications = notifications.map((item) =>
				item.id === n.id ? { ...item, read: true } : item
			);
		} catch (e) {
			error = describeError(e);
		}
	}

	async function markNotificationGroupRead(group: NotificationGroup) {
		const unread = group.items.filter((item) => !item.read);
		if (unread.length === 0) return;
		try {
			await Promise.all(unread.map((item) => api.notificationRead(item.id)));
			const ids = new Set(unread.map((item) => item.id));
			notifications = notifications.map((item) => (ids.has(item.id) ? { ...item, read: true } : item));
		} catch (e) {
			error = describeError(e);
		}
	}

	function feedbackCategoryLabel(category: string): string {
		if (category === 'bug') return '不具合報告';
		if (category === 'feature') return '改善要望';
		return 'その他';
	}

	function feedbackStatusLabel(status: string): string {
		const labels: Record<string, string> = {
			open: '未対応',
			in_progress: '対応中',
			resolved: '対応済み',
			dismissed: '却下'
		};
		return labels[status] ?? status;
	}

	async function setAdminFeedbackStatus(feedback: FeedbackInfo, status: string) {
		if (adminBusy) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminUpdateFeedback(feedback.id, { status });
			adminFeedback = adminFeedback.map((f) => (f.id === feedback.id ? res.feedback : f));
			adminFeedbackReplyDraft = {
				...adminFeedbackReplyDraft,
				[feedback.id]: res.feedback.admin_reply ?? ''
			};
			adminFeedbackOpenCount = adminFeedback.filter((f) => f.status === 'open').length;
			if (adminOverview) adminOverview = { ...adminOverview, feedback_open: adminFeedbackOpenCount };
			adminNotice = 'フィードバックのステータスを更新しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function saveAdminFeedbackReply(feedback: FeedbackInfo) {
		if (adminBusy) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			const reply = (adminFeedbackReplyDraft[feedback.id] ?? '').trim();
			const res = await api.adminUpdateFeedback(feedback.id, { admin_reply: reply });
			adminFeedback = adminFeedback.map((f) => (f.id === feedback.id ? res.feedback : f));
			adminFeedbackReplyDraft = { ...adminFeedbackReplyDraft, [feedback.id]: reply };
			adminNotice = '返信を保存しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	function openAnnouncementCreate() {
		announcementEditingId = null;
		announcementTitle = '';
		announcementBody = '';
		announcementPublishAt = '';
		announcementExpires = '';
		announcementActive = true;
		announcementFormOpen = true;
		error = '';
	}

	function openAnnouncementEdit(a: AnnouncementInfo) {
		announcementEditingId = a.id;
		announcementTitle = a.title;
		announcementBody = a.body;
		announcementPublishAt = a.publish_at ? toDatetimeLocal(a.publish_at) : '';
		announcementExpires = a.expires_at ? toDatetimeLocal(a.expires_at) : '';
		announcementActive = a.active;
		announcementFormOpen = true;
		error = '';
	}

	function closeAnnouncementForm() {
		if (announcementBusy) return;
		announcementFormOpen = false;
		announcementEditingId = null;
		announcementTitle = '';
		announcementBody = '';
		announcementPublishAt = '';
		announcementExpires = '';
		announcementActive = true;
	}

	function announcementState(a: AnnouncementInfo): 'draft' | 'scheduled' | 'expired' | 'active' {
		const now = Date.now();
		if (!a.active) return 'draft';
		if (a.expires_at && new Date(a.expires_at).getTime() <= now) return 'expired';
		if (a.publish_at && new Date(a.publish_at).getTime() > now) return 'scheduled';
		return 'active';
	}

	function announcementStateLabel(a: AnnouncementInfo): string {
		switch (announcementState(a)) {
			case 'draft':
				return '下書き';
			case 'scheduled':
				return '予約公開';
			case 'expired':
				return '期限切れ';
			default:
				return '公開中';
		}
	}

	async function saveAnnouncement() {
		if (announcementBusy) return;
		const title = announcementTitle.trim();
		const body = announcementBody.trim();
		if (!title || !body) {
			error = 'タイトルと本文を入力してください。';
			return;
		}
		let publishAt = '';
		if (announcementPublishAt) {
			const d = new Date(announcementPublishAt);
			if (Number.isNaN(d.getTime())) {
				error = '予約公開の日時が正しくありません。';
				return;
			}
			publishAt = d.toISOString();
		}
		let expiresAt = '';
		if (announcementExpires) {
			const d = new Date(announcementExpires);
			if (Number.isNaN(d.getTime())) {
				error = '有効期限の日時が正しくありません。';
				return;
			}
			expiresAt = d.toISOString();
		}
		if (publishAt && expiresAt && new Date(expiresAt).getTime() <= new Date(publishAt).getTime()) {
			error = '有効期限は予約公開日時より後にしてください。';
			return;
		}
		announcementBusy = true;
		error = '';
		adminNotice = '';
		try {
			if (announcementEditingId) {
				await api.adminUpdateAnnouncement(announcementEditingId, {
					title,
					body,
					active: announcementActive,
					publish_at: publishAt,
					expires_at: expiresAt
				});
				adminNotice = 'お知らせを更新しました';
			} else {
				await api.adminCreateAnnouncement({
					title,
					body,
					active: announcementActive,
					publish_at: publishAt,
					expires_at: expiresAt
				});
				adminNotice = 'お知らせを作成しました';
			}
			closeAnnouncementForm();
			await Promise.all([loadAdmin(), loadAnnouncements()]);
		} catch (e) {
			error = describeError(e);
		} finally {
			announcementBusy = false;
		}
	}

	async function toggleAdminAnnouncement(a: AnnouncementInfo) {
		if (adminBusy) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			const res = await api.adminUpdateAnnouncement(a.id, { active: !a.active });
			adminAnnouncements = adminAnnouncements.map((item) =>
				item.id === a.id ? res.announcement : item
			);
			await loadAnnouncements();
			adminNotice = `${a.title} を${res.announcement.active ? '有効化' : '無効化'}しました`;
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function deleteAdminAnnouncement(a: AnnouncementInfo) {
		if (adminBusy) return;
		if (!window.confirm(`お知らせ「${a.title}」を削除しますか？`)) return;
		adminBusy = true;
		error = '';
		adminNotice = '';
		try {
			await api.adminDeleteAnnouncement(a.id);
			adminAnnouncements = adminAnnouncements.filter((item) => item.id !== a.id);
			await loadAnnouncements();
			adminNotice = 'お知らせを削除しました';
		} catch (e) {
			error = describeError(e);
		} finally {
			adminBusy = false;
		}
	}

	async function openThread(post: PostView) {
		if (!me) return;
		if (view === 'user') {
			threadReturnView = 'user';
		} else if (view !== 'thread' && view !== 'settings' && view !== 'admin') {
			threadReturnView = view;
		}
		view = 'thread';
		settingsOpen = false;
		adminOpen = false;
		error = '';
		notice = '';
		threadPost = post;
		threadAncestors = [];
		threadReplies = [];
		threadLoading = true;
		try {
			const res = await api.thread(post.id);
			threadPost = res.post;
			threadAncestors = res.ancestors ?? [];
			threadReplies = res.replies ?? [];
		} catch (e) {
			error = describeError(e);
		} finally {
			threadLoading = false;
		}
	}

	function closeThread() {
		view = threadReturnView;
		threadPost = null;
		threadAncestors = [];
		threadReplies = [];
	}

	async function openUserProfile(author: Author) {
		if (!me) return;
		if (author.local_account_id && author.local_account_id === me.id) {
			await switchView('profile');
			return;
		}
		if (view !== 'thread' && view !== 'user' && view !== 'settings' && view !== 'admin') {
			userProfileReturnView = view;
		}
		if (view === 'thread') {
			userProfileReturnView = threadReturnView === 'user' ? userProfileReturnView : threadReturnView;
		}
		view = 'user';
		settingsOpen = false;
		adminOpen = false;
		error = '';
		notice = '';
		userProfileLoading = true;
		userProfileTab = 'posts';
		userProfilePosts = [];
		if (author.local_account_id) {
			userProfile = {
				id: author.local_account_id,
				protocol: 'knotia',
				handle: author.handle,
				display_name: author.display_name,
				avatar_url: author.avatar_url,
				local_account_id: author.local_account_id,
				is_remote: false
			};
			try {
				const [acct, postsRes] = await Promise.all([
					api.account(author.local_account_id),
					api.accountPosts(author.local_account_id, 50)
				]);
				userProfile = {
					id: acct.id,
					protocol: 'knotia',
					username: acct.username,
					handle: acct.handle,
					display_name: acct.display_name,
					bio: acct.bio,
					avatar_url: acct.avatar_url,
					header_url: acct.header_url,
					links: acct.links ?? [],
					local_account_id: acct.id,
					stats: acct.stats,
					is_following: acct.is_following,
					follow_id: acct.follow_id,
					moved_to_handle: acct.moved_to_handle,
					moved_to_account_id: acct.moved_to_account_id,
					is_remote: false
				};
				userProfilePosts = postsRes.posts ?? [];
			} catch (e) {
				error = describeError(e);
			}
		} else {
			userProfile = {
				id: author.id,
				protocol: author.protocol,
				handle: author.handle,
				display_name: author.display_name,
				avatar_url: author.avatar_url,
				instance: author.instance,
				is_remote: true,
				is_following: false
			};
			try {
				const res = await api.actorPosts({
					protocol: author.protocol,
					id: author.id,
					handle: author.handle,
					limit: 50
				});
				userProfilePosts = res.posts ?? [];
				if (userProfile) {
					userProfile = {
						...userProfile,
						is_following: !!res.is_following,
						follow_id: res.follow_id
					};
				}
			} catch (e) {
				error = describeError(e);
			}
			const identifier =
				author.protocol === 'knotia'
					? 'knotia:' + (author.handle || author.id)
					: author.protocol + ':' + (author.handle || author.id);
			try {
				const prof = await api.remoteProfile(identifier);
				if (userProfile && prof.profile) {
					userProfile = {
						...userProfile,
						display_name: prof.profile.display_name || userProfile.display_name,
						bio: prof.profile.bio || userProfile.bio,
						avatar_url: prof.profile.avatar_url || userProfile.avatar_url,
						handle: prof.profile.handle || userProfile.handle
					};
				}
			} catch {
				// keep the author snapshot from the post
			}
		}
		userProfileLoading = false;
	}

	function closeUserProfile() {
		view = userProfileReturnView;
		userProfile = null;
		userProfilePosts = [];
	}

	async function toggleUserFollow() {
		if (!userProfile || busy) return;
		busy = true;
		error = '';
		notice = '';
		lastDeliveries = [];
		try {
			if (userProfile.is_following && userProfile.follow_id) {
				await api.unfollow(userProfile.follow_id);
				userProfile = { ...userProfile, is_following: false, follow_id: undefined };
			} else {
				const raw = userProfile.handle || userProfile.id;
				const target =
					userProfile.protocol === 'knotia' &&
					!userProfile.local_account_id &&
					!raw.startsWith('knotia:')
						? 'knotia:' + raw
						: raw;
				const res = await api.follow(target);
				const follow = res.follow as { id?: string } | undefined;
				userProfile = { ...userProfile, is_following: true, follow_id: follow?.id };
				if (res.delivery) lastDeliveries = [res.delivery];
			}
			await refreshMe();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function startDMWithUser() {
		if (!userProfile?.local_account_id || busy) return;
		busy = true;
		error = '';
		notice = '';
		try {
			const res = await api.createDMConversation([userProfile.local_account_id]);
			await loadDMConversations();
			await openDM(res.conversation);
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function openFollowList(kind: 'following' | 'followers') {
		followListModal = kind;
		followListQuery = '';
		followListLoading = true;
		error = '';
		try {
			if (kind === 'following') {
				const res = await api.following();
				followListItems = res.following ?? [];
			} else {
				const res = await api.followers();
				followListItems = res.followers ?? [];
			}
		} catch (e) {
			error = describeError(e);
			followListItems = [];
		} finally {
			followListLoading = false;
		}
	}

	function closeFollowList() {
		if (busy) return;
		followListModal = null;
		followListItems = [];
		followListQuery = '';
	}

	function followSubject(follow: FollowInfo, kind: 'following' | 'followers'): Author {
		return kind === 'following' ? follow.followee : follow.follower;
	}

	function followPerson(follow: FollowInfo): Author {
		return followListModal === 'followers' ? follow.follower : follow.followee;
	}

	async function unfollowFromList(follow: FollowInfo) {
		if (busy) return;
		busy = true;
		error = '';
		notice = '';
		try {
			await api.unfollow(follow.id);
			followListItems = followListItems.filter((item) => item.id !== follow.id);
			await refreshMe();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function createPost() {
		if (!me || busy || composerUploading) return;
		const content = composerText.trim();
		const contentWarning = composerCwEnabled ? composerContentWarning.trim() : '';
		const pollEnabled = composerPollEnabled;
		const pollOptions = composerPollOptions.map((o) => o.trim()).filter(Boolean);
		const quoted = quotedPost;
		const visibility = composerVisibility;
		const draftToDelete = editingDraftId;
		const attachments = composerAttachments.length > 0 ? composerAttachments : [];
		const selectedTargets = selectedDestinationOptions.map((option) => option.value);
		if (selectedTargets.length === 0) {
			error = '投稿先を1つ以上選択してください。';
			return;
		}
		if (pollEnabled) {
			if (pollOptions.length < 2) {
				error = '投票の選択肢を2つ以上入力してください。';
				return;
			}
			if (pollOptions.some((o) => o.length > 80)) {
				error = '投票の選択肢は80文字以内にしてください。';
				return;
			}
		}
		if ([...contentWarning].length > 300) {
			error = 'コンテンツ警告は300文字以内にしてください。';
			return;
		}
		if (!content && attachments.length === 0 && !pollEnabled && !quoted) return;
		busy = true;
		error = '';
		notice = '';
		composerDeliveries = [];
		postResults = [];
		const results: { target: string; status: 'success' | 'error'; message: string }[] = [];
		const addResult = (target: string, status: 'success' | 'error', message: string) => {
			results.push({ target, status, message });
		};
		const targetLabel = (value: string) =>
			DESTINATION_OPTIONS.find((option) => option.value === value)?.label ?? value;
		const wants = new Set(selectedTargets);
		const hasRichContent = attachments.length > 0 || pollEnabled || !!quoted;
		let anySuccess = false;
		let nativePostId = '';
		try {
			const backendTargets = ['knotia', 'activitypub', 'atproto'].filter((value) => wants.has(value));
			if (backendTargets.length > 0) {
				try {
					const res = await api.createPost({
						content,
						content_warning: contentWarning || undefined,
						visibility,
						attachments: attachments.length > 0 ? attachments : undefined,
						quoted_post_id: quoted?.id,
						poll: pollEnabled
							? { options: pollOptions, multiple: composerPollMultiple, expires_in: composerPollDuration }
							: undefined,
						targets: backendTargets
					});
					anySuccess = true;
					nativePostId = res.post.id;
					composerDeliveries = res.deliveries ?? [];
					lastDeliveries = composerDeliveries;
					for (const target of backendTargets) {
						const deliveries = composerDeliveries.filter((delivery) => delivery.protocol === target);
						const failures = deliveries.filter(
							(delivery) => delivery.status === 'failed' || delivery.status === 'refused'
						);
						if (target === 'atproto') {
							if (deliveries.length === 0) {
								addResult(
									'AT Protocol',
									'error',
									'AT Protocol はユーザーごとの設定です。設定 → 連携・Identity で AT Protocol Identity をリンクし、PDS セッションを作成してください。'
								);
							} else if (failures.length > 0) {
								addResult(
									'AT Protocol',
									'error',
									failures.map((delivery) => delivery.reason || delivery.status).join(' / ')
								);
							} else {
								const note = deliveries.find((delivery) => delivery.reason)?.reason;
								const viaBridge = !linkedAtproto;
								addResult(
									'AT Protocol',
									'success',
									`${viaBridge ? 'AT Protocol（インスタンスブリッジ）' : 'AT Protocol'} に投稿しました${note ? `（${note}）` : ''}`
								);
							}
							continue;
						}
						if (failures.length > 0) {
							addResult(
								targetLabel(target),
								'error',
								failures.map((delivery) => delivery.reason || delivery.status).join(' / ')
							);
						} else if (target === 'activitypub') {
							const delivered = deliveries.filter((delivery) => delivery.status === 'delivered').length;
							addResult(
								'ActivityPub',
								'success',
								delivered > 0
									? `${delivered} 件へ配信しました`
									: '投稿を作成しました（配信先フォロワーなし）'
							);
						} else {
							addResult(
								'KNOTIA',
								'success',
								deliveries.length > 0
									? `${deliveries.length} 件の配送を処理しました`
									: '投稿しました'
							);
						}
					}
				} catch (e) {
					const detail = describeError(e);
					for (const target of backendTargets) addResult(targetLabel(target), 'error', detail);
				}
			}
			if (wants.has('nostr')) {
				if (!content || visibility !== 'public' || hasRichContent) {
					addResult(
						'Nostr',
						'error',
						'Nostr はテキストのみ・public 投稿のみ対応しています（メディア・投票・引用は不可）。'
					);
				} else if (nostrReady && linkedNostr) {
					try {
						const mirror = await mirrorToNostr(content, undefined, contentWarning);
						if (mirror) {
							anySuccess = true;
							const registerNote = await registerCrosspostForPost(
								nativePostId,
								'nostr',
								mirror.eventId,
								`personal:${mirror.pubkey}`
							);
							addResult('Nostr', 'success', mirror.message + registerNote);
						} else {
							addResult('Nostr', 'error', '署名鍵がリンク済みの Nostr Identity と一致しません。');
						}
					} catch (e) {
						addResult('Nostr', 'error', describeError(e));
					}
				} else {
					try {
						const res = await api.nostrBridgePost(content);
						anySuccess = true;
						const registerNote = await registerCrosspostForPost(
							nativePostId,
							'nostr',
							res.event_id,
							`bridge:${res.pubkey}`
						);
						addResult(
							'Nostr',
							'success',
							`インスタンスの Nostr ブリッジ (${res.npub || res.pubkey}) から配信しました (${res.accepted_relays}/${res.total_relays} リレー・本文末尾に via KNOTIA 表記)` +
								registerNote
						);
					} catch (e) {
						addResult('Nostr', 'error', describeError(e));
					}
				}
			}
			if (wants.has('concrnt')) {
				if (!content || visibility !== 'public' || hasRichContent) {
					addResult(
						'Concrnt',
						'error',
						'Concrnt はテキストのみ・public 投稿のみ対応しています（メディア・投票・引用は不可）。'
					);
				} else if (!concrntReady) {
					addResult('Concrnt', 'error', 'Concrnt キーが設定されていません。');
				} else if (!concrntTargetCommunity) {
					addResult('Concrnt', 'error', '投稿先の Concrnt コミュニティが未選択です。Concrnt ページで選択してください。');
				} else {
					try {
						const committed = await commitConcrntText(content, concrntTargetCommunity.uri);
						anySuccess = true;
						const registerNote = await registerCrosspostForPost(
							nativePostId,
							'concrnt',
							committed.key,
							concrntTargetCommunity.uri
						);
						const label =
							concrntTargetCommunity.name ||
							concrntTargetCommunity.shortname ||
							concrntTargetCommunity.uri;
						addResult(
							'Concrnt',
							'success',
							`「${label}」へ投稿しました（CDID: ${committed.postId} / CCID: ${concrntIdentityCCID || '(不明)'}）` +
								registerNote
						);
					} catch (e) {
						addResult('Concrnt', 'error', describeError(e));
					}
				}
			}
			if (wants.has('matrix')) {
				if (!content || visibility !== 'public' || hasRichContent) {
					addResult(
						'Matrix',
						'error',
						'ホーム投稿からの Matrix 送信はテキストのみ・public 投稿のみ対応しています（メディアは Matrix ページから送信できます）。'
					);
				} else if (!matrixSession) {
					addResult('Matrix', 'error', 'Matrix に接続されていません。');
				} else if (!matrixTargetRoom) {
					addResult('Matrix', 'error', 'Matrix の投稿先ルームが未選択です。Matrix ページで選択してください。');
				} else {
					try {
						const matrixClient = new MatrixClient(matrixSession);
						const matrixEventId = await matrixClient.sendText(matrixTargetRoom.room_id, content);
						anySuccess = true;
						const registerNote = await registerCrosspostForPost(
							nativePostId,
							'matrix',
							matrixEventId,
							matrixTargetRoom.room_id
						);
						addResult(
							'Matrix',
							'success',
							`「${matrixTargetRoom.name || matrixTargetRoom.room_id}」へ投稿しました` + registerNote
						);
					} catch (e) {
						addResult('Matrix', 'error', matrixErrorText(e));
					}
				}
			}
			const failures = results.filter((result) => result.status === 'error');
			postResults = failures;
			if (anySuccess) {
				resetComposer();
				if (draftToDelete) {
					try {
						await api.deleteDraft(draftToDelete);
						await loadDrafts();
					} catch {
						// draft cleanup is best-effort
					}
				}
				await loadTimeline();
				await loadTrends();
				await refreshMe();
				if (view === 'profile') await loadProfilePosts();
			}
			const failCount = failures.length;
			composerOpen = failCount > 0;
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
		replyCwEnabled = false;
		replyContentWarning = '';
	}

	async function submitReply(post: PostView) {
		if (!me || !replyText.trim() || busy) return;
		const content = replyText.trim();
		const contentWarning = replyCwEnabled ? replyContentWarning.trim() : '';
		if ([...contentWarning].length > 300) {
			error = 'コンテンツ警告は300文字以内にしてください。';
			return;
		}
		busy = true;
		error = '';
		notice = '';
		try {
			if (post.source.protocol === 'nostr') {
				if (replyVisibility !== 'public') throw new Error('Nostr は public の投稿のみ対応しています');
				const targetEventID = post.source.source_object_id || '';
				if (!targetEventID) throw new Error('Nostr イベント ID が不明です');
				if (!nostrReady || !linkedNostr || npubToHex(linkedNostr.identifier) !== nostrPubkey.toLowerCase()) {
					throw new Error('Nostr への返信には、設定でリンク済みの Nostr 署名鍵が必要です');
				}
				const tags: string[][] = [['e', targetEventID, '', 'reply'], ['p', post.author.id]];
				if (contentWarning) tags.push(['content-warning', contentWarning]);
				for (const m of content.matchAll(/#([\p{L}\p{N}_]+)/gu)) tags.push(['t', m[1].toLowerCase()]);
				const signed = await signNostrEvent(1, content, tags);
				if (!signed) throw new Error('Nostr イベントに署名できませんでした');
				await api.publishNostrEvent(signed as unknown as Record<string, unknown>);
				replyingTo = null;
				replyText = '';
				replyCwEnabled = false;
				replyContentWarning = '';
				return;
			}
			const res = await api.reply(post.id, {
				content,
				content_warning: contentWarning || undefined,
				visibility: replyVisibility
			});
			lastDeliveries = res.deliveries ?? [];
			replyingTo = null;
			replyText = '';
			replyCwEnabled = false;
			replyContentWarning = '';
			await loadTimeline();
			if (view === 'profile') await loadProfilePosts();
			if (view === 'thread' && threadPost) {
				const threadRes = await api.thread(threadPost.id);
				threadPost = threadRes.post;
				threadAncestors = threadRes.ancestors ?? [];
				threadReplies = threadRes.replies ?? [];
			}
			if (view === 'user' && userProfile) {
				const data = await api.actorPosts({
					protocol: userProfile.protocol,
					id: userProfile.id,
					handle: userProfile.handle,
					local_account_id: userProfile.local_account_id,
					limit: 50
				});
				userProfilePosts = data.posts ?? [];
			}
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
		notice = '';
		try {
			let crossposts: CrosspostInfo[] = [];
			try {
				crossposts = (await api.postCrossposts(postId)).crossposts ?? [];
			} catch {
				crossposts = [];
			}
			const res = await api.deletePost(postId);
			const results: { target: string; ok: boolean; message: string }[] = [];
			for (const d of res.deliveries ?? []) {
				if (d.capability !== 'delete') continue;
				const ok = d.status === 'delivered' || d.status === 'partial';
				results.push({
					target: protocolLabel(d.protocol),
					ok,
					message: ok ? d.reason || '削除しました' : d.reason || d.status
				});
			}
			for (const cp of crossposts) {
				if (cp.protocol === 'nostr') {
					if (cp.target?.startsWith('bridge:')) continue;
					try {
						const m = await deleteNostrCrosspost(cp.remote_id, cp.target ?? '');
						results.push({ target: 'Nostr', ok: true, message: m });
					} catch (e) {
						results.push({ target: 'Nostr', ok: false, message: describeError(e) });
					}
				} else if (cp.protocol === 'concrnt') {
					try {
						await commitConcrntDelete(cp.remote_id);
						results.push({ target: 'Concrnt', ok: true, message: 'delete ドキュメントを送信しました' });
					} catch (e) {
						results.push({ target: 'Concrnt', ok: false, message: describeError(e) });
					}
				} else if (cp.protocol === 'matrix') {
					if (!matrixSession) {
						results.push({ target: 'Matrix', ok: false, message: 'Matrix セッションがありません' });
						continue;
					}
					try {
						const matrixClient = new MatrixClient(matrixSession);
						await matrixClient.redactEvent(cp.target || '', cp.remote_id);
						results.push({ target: 'Matrix', ok: true, message: 'redaction を送信しました' });
					} catch (e) {
						results.push({ target: 'Matrix', ok: false, message: matrixErrorText(e) });
					}
				}
			}
			await loadTimeline();
			if (view === 'profile') await loadProfilePosts();
			await refreshMe();
			const failures = results.filter((r) => !r.ok);
			if (failures.length > 0) {
				notice = `削除に失敗した連携先があります — ${failures.map((f) => `${f.target}: ${f.message}`).join(' / ')}`;
			}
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
		replacePost(updated);
	}

	function knotiaLikeCount(post: PostView): number {
		const byProtocol = post.reactions.by_protocol;
		if (byProtocol && byProtocol.knotia) return byProtocol.knotia.likes ?? 0;
		if (byProtocol && Object.keys(byProtocol).length > 0) return 0;
		return post.reactions.likes ?? 0;
	}

	function likeBreakdownRows(post: PostView): { protocol: string; label: string; count: number }[] {
		const order = ['knotia', 'activitypub', 'nostr', 'concrnt', 'matrix', 'atproto'];
		const entries = Object.entries(post.reactions.by_protocol ?? {})
			.filter(([, value]) => (value.likes ?? 0) > 0)
			.map(([protocol, value]) => ({ protocol, label: protocolLabel(protocol), count: value.likes }));
		entries.sort((a, b) => {
			const ai = order.indexOf(a.protocol);
			const bi = order.indexOf(b.protocol);
			return (ai < 0 ? 99 : ai) - (bi < 0 ? 99 : bi);
		});
		return entries;
	}

	function emojiEntries(post: PostView): { emoji: string; count: number; url: string; title: string }[] {
		const urls = post.reactions.emoji_urls ?? {};
		const byProtocol = post.reactions.by_protocol ?? {};
		const entries = Object.entries(post.reactions.emojis ?? {}).map(([emoji, count]) => {
			const platforms: string[] = [];
			for (const [protocol, summary] of Object.entries(byProtocol)) {
				const n = summary.emojis?.[emoji] ?? 0;
				if (n > 0) platforms.push(`${protocolLabel(protocol)} ${n}`);
			}
			const mine = post.reactions.viewer_emojis?.includes(emoji);
			const base = `${emoji} ${count}`;
			const detail = platforms.length > 0 ? `（${platforms.join(' / ')}）` : '';
			const hint = mine ? 'クリックで取り消し' : 'クリックでリアクション';
			return {
				emoji,
				count,
				url: urls[emoji] ?? '',
				title: `${base}${detail} — ${hint}`
			};
		});
		entries.sort((a, b) => b.count - a.count || a.emoji.localeCompare(b.emoji));
		return entries;
	}

	function collectProfileMedia(posts: PostView[]): LightboxItem[] {
		const items: LightboxItem[] = [];
		for (const post of posts) {
			for (const att of post.attachments ?? []) {
				const type = att.media_type ?? '';
				if (type.startsWith('video/') || (!type && /\.(mp4|webm)(\?|$)/i.test(att.url))) {
					items.push({ url: att.url, media_type: type || 'video/mp4', description: att.description });
				} else if (type.startsWith('audio/')) {
					continue;
				} else {
					items.push({ url: att.url, media_type: type || 'image/*', description: att.description });
				}
			}
		}
		return items;
	}

	function openLightbox(items: LightboxItem[], index = 0) {
		if (items.length === 0) return;
		const safeIndex = Math.max(0, Math.min(index, items.length - 1));
		lightboxZoom = 1;
		lightbox = { items, index: safeIndex };
	}

	function closeLightbox() {
		lightboxZoom = 1;
		lightbox = null;
	}

	function stepLightbox(delta: number) {
		if (!lightbox) return;
		const count = lightbox.items.length;
		if (count <= 1) return;
		lightboxZoom = 1;
		lightbox = { ...lightbox, index: (lightbox.index + delta + count) % count };
	}

	function setLightboxZoom(next: number) {
		lightboxZoom = Math.max(1, Math.min(4, Math.round(next * 100) / 100));
	}

	function zoomLightbox(delta: number) {
		setLightboxZoom(lightboxZoom + delta);
	}

	function toggleLightboxZoom() {
		setLightboxZoom(lightboxZoom > 1.05 ? 1 : 2);
	}

	function handleLightboxWheel(event: WheelEvent) {
		if (!lightbox) return;
		event.preventDefault();
		if (event.deltaY < 0) setLightboxZoom(lightboxZoom + 0.15);
		else setLightboxZoom(lightboxZoom - 0.15);
	}

	function onLightboxTouchStart(event: TouchEvent) {
		if (!lightbox) return;
		if (event.touches.length === 2) {
			const [a, b] = [event.touches[0], event.touches[1]];
			lightboxPinchStartDist = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
			lightboxPinchStartZoom = lightboxZoom;
		} else if (event.touches.length === 1) {
			lightboxPinchStartDist = 0;
			lightboxTouchStartX = event.touches[0].clientX;
			lightboxTouchStartY = event.touches[0].clientY;
		}
	}

	function onLightboxTouchMove(event: TouchEvent) {
		if (!lightbox || event.touches.length !== 2 || lightboxPinchStartDist <= 0) return;
		const [a, b] = [event.touches[0], event.touches[1]];
		const dist = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
		if (dist > 0) setLightboxZoom(lightboxPinchStartZoom * (dist / lightboxPinchStartDist));
	}

	function onLightboxTouchEnd(event: TouchEvent) {
		if (!lightbox) return;
		if (lightboxPinchStartDist > 0) {
			if (event.touches.length < 2) lightboxPinchStartDist = 0;
			return;
		}
		const touch = event.changedTouches[0];
		if (!touch || lightboxZoom > 1.05) return;
		const dx = touch.clientX - lightboxTouchStartX;
		const dy = touch.clientY - lightboxTouchStartY;
		if (Math.abs(dx) > 55 && Math.abs(dx) > Math.abs(dy) * 1.2) {
			stepLightbox(dx < 0 ? 1 : -1);
		} else if (dy > 90 && Math.abs(dy) > Math.abs(dx)) {
			closeLightbox();
		}
	}

	function onLightboxTouchCancel() {
		lightboxPinchStartDist = 0;
	}

	function toggleLikeBreakdown(postId: string) {
		likeBreakdownFor = likeBreakdownFor === postId ? null : postId;
	}

	function toggleEmojiReaction(post: PostView, emoji: string) {
		const active = post.reactions.viewer_emojis?.includes(emoji) ?? false;
		void interact('react', post, emoji, active);
	}

	async function nostrInteract(
		kind: 'like' | 'react' | 'repost',
		post: PostView,
		emoji: string,
		removing = false
	) {
		const targetEventID = post.source.source_object_id || '';
		if (!targetEventID) throw new Error('Nostr イベント ID が不明です');
		if (!nostrReady || !linkedNostr || npubToHex(linkedNostr.identifier) !== nostrPubkey.toLowerCase()) {
			throw new Error('Nostr 投稿への操作には、設定でリンク済みの Nostr 署名鍵が必要です');
		}
		const tags = [
			['e', targetEventID],
			['p', post.author.id]
		];
		if (kind === 'react' && !removing) {
			const custom = allCustomEmojis.find(
				(item) => `:${item.shortcode}:` === emoji || item.shortcode === emoji
			);
			if (custom) {
				tags.push(['emoji', custom.shortcode, custom.url]);
				emoji = `:${custom.shortcode}:`;
			}
		}
		let signed: NostrSignedEvent | null;
		if (removing) {
			const reactionEventID =
				kind === 'like'
					? post.reactions.viewer_like_event_id
					: kind === 'react'
						? post.reactions.viewer_emoji_event_ids?.[emoji]
						: post.reactions.viewer_repost_event_id;
			if (!reactionEventID) {
				throw new Error('取り消し対象の Nostr リアクション ID が不明です');
			}
			signed = await signNostrEvent(5, '', [
				['e', reactionEventID],
				['k', kind === 'repost' ? '6' : '7'],
				['p', post.author.id]
			]);
		} else if (kind === 'like') {
			signed = await signNostrEvent(7, '+', tags);
		} else if (kind === 'react') {
			signed = await signNostrEvent(7, emoji, tags);
		} else {
			signed = await signNostrEvent(6, '', tags);
		}
		if (!signed) throw new Error('Nostr イベントに署名できませんでした');
		await api.publishNostrEvent(signed as unknown as Record<string, unknown>);
		// The server mirrors the client-signed event into its local store.
		const updated = await api.post(post.id);
		applyReactionUpdate(post.id, updated);
	}

	async function interact(
		kind: 'like' | 'react' | 'repost',
		post: PostView,
		emoji = '',
		removing = false
	) {
		if (!me || busy) return;
		busy = true;
		error = '';
		notice = '';
		emojiPickerFor = null;
		likeBreakdownFor = null;
		try {
			if (post.source.protocol === 'nostr') {
				await nostrInteract(kind, post, emoji, removing);
				return;
			}
			let res: InteractionResponse;
			if (kind === 'like') {
				res = removing || post.reactions.viewer_liked ? await api.unlike(post.id) : await api.like(post.id);
			} else if (kind === 'react') {
				res =
					removing || post.reactions.viewer_emojis?.includes(emoji)
						? await api.unreact(post.id, emoji)
						: await api.react(post.id, emoji);
			} else {
				res = removing || post.reactions.viewer_reposted ? await api.unrepost(post.id) : await api.repost(post.id);
			}
			if (res.delivery) lastDeliveries = [res.delivery];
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
			searchAccounts = [];
			searchTags = [];
			searchTotal = 0;
			return;
		}
		view = 'search';
		try {
			const res = await api.search(q, searchFilterParams());
			applySearchResponse(res);
			searchResultTab = 'all';
		} catch (e) {
			error = describeError(e);
		}
	}

	async function searchTag(tag: string) {
		const normalized = '#' + tag.trim().replace(/^[#＃]+/, '');
		if (normalized === '#') return;
		if (view !== 'tag') tagReturnView = view === 'updates' || view === 'settings' || view === 'admin' ? 'home' : view;
		activeTag = normalized;
		tagSort = 'latest';
		view = 'tag';
		settingsOpen = false;
		adminOpen = false;
		error = '';
		notice = '';
		await loadTag();
	}

	function clearSearch() {
		searchQuery = '';
		searchResults = null;
		searchAccounts = [];
		searchTags = [];
		searchTotal = 0;
		searchResultTab = 'all';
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
			const scopes =
				tokenScopesPreset === 'read'
					? ['read']
					: tokenScopesPreset === 'write'
						? ['read', 'write']
						: ['read', 'write', 'admin'];
			const days = Number(tokenExpiryDays);
			const allowedIPs = tokenAllowedIps
				.split(/[\s,]+/)
				.map((value) => value.trim())
				.filter(Boolean);
			const body: {
				name: string;
				scopes: string[];
				allowed_ips?: string[];
				expires_in_days?: number;
			} = {
				name: tokenName.trim() || 'API token',
				scopes
			};
			if (allowedIPs.length > 0) body.allowed_ips = allowedIPs;
			if (days > 0) body.expires_in_days = days;
			const res = await api.createToken(body);
			newToken = res.token;
			tokenName = '';
			tokenAllowedIps = '';
			await loadTokens();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	function tokenScopePreset(scopes?: string[]): string {
		if (!scopes || scopes.length === 0) return 'legacy';
		if (scopes.includes('admin')) return 'admin';
		if (scopes.includes('write')) return 'write';
		return 'read';
	}

	function startTokenEdit(t: APITokenInfo) {
		editingTokenId = t.id;
		editTokenName = t.name;
		editTokenScopes = tokenScopePreset(t.scopes);
		editTokenLegacy = !(t.scopes && t.scopes.length > 0);
		editTokenExpiry = 'keep';
		editTokenAllowedIps = (t.allowed_ips ?? []).join(', ');
		error = '';
		newToken = '';
	}

	function cancelTokenEdit() {
		editingTokenId = '';
		editTokenName = '';
		editTokenScopes = 'read';
		editTokenExpiry = 'keep';
		editTokenAllowedIps = '';
		editTokenLegacy = false;
	}

	async function saveTokenEdit(id: string) {
		if (!me || busy) return;
		busy = true;
		error = '';
		try {
			const allowedIPs = editTokenAllowedIps
				.split(/[\s,]+/)
				.map((value) => value.trim())
				.filter(Boolean);
			const body: {
				name?: string;
				scopes?: string[];
				allowed_ips?: string[];
				expires_in_days?: number;
			} = {
				name: editTokenName.trim() || 'API token',
				allowed_ips: allowedIPs
			};
			if (editTokenScopes !== 'legacy') {
				body.scopes =
					editTokenScopes === 'read'
						? ['read']
						: editTokenScopes === 'write'
							? ['read', 'write']
							: ['read', 'write', 'admin'];
			}
			if (editTokenExpiry !== 'keep') body.expires_in_days = Number(editTokenExpiry);
			await api.updateToken(id, body);
			await loadTokens();
			cancelTokenEdit();
		} catch (e) {
			error = describeError(e);
		} finally {
			busy = false;
		}
	}

	async function rotateToken(id: string, name: string) {
		if (!me || busy) return;
		if (
			!window.confirm(
				`API トークン「${name || 'API token'}」を再発行しますか？\n現在のトークンは直ちに失効し、同じ権限・有効期限の新しいトークンが発行されます。`
			)
		) {
			return;
		}
		busy = true;
		error = '';
		newToken = '';
		try {
			const res = await api.rotateToken(id);
			newToken = res.token;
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

	function postCollapseLimit(protocol?: string): number {
		return protocol === 'nostr' ? 280 : 500;
	}

	function shouldCollapsePost(content: string, protocol?: string): boolean {
		if (!content) return false;
		return content.length > postCollapseLimit(protocol) || content.split('\n').length > 10;
	}

	function collapsedPostContent(content: string, protocol?: string): string {
		const limit = postCollapseLimit(protocol);
		let out = content.length > limit ? content.slice(0, limit) : content;
		const lines = out.split('\n');
		if (lines.length > 10) out = lines.slice(0, 10).join('\n');
		return `${out.trimEnd()}…`;
	}

	function togglePostExpanded(key: string) {
		expandedPosts = { ...expandedPosts, [key]: !expandedPosts[key] };
	}

	function toggleCwReveal(key: string) {
		cwRevealed = { ...cwRevealed, [key]: !cwRevealed[key] };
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
	$effect(() => {
		const sentinel = timelineSentinel;
		if (!sentinel || view !== 'home' || !hasMoreTimeline) return;
		if (typeof IntersectionObserver === 'undefined') return;
		const observer = new IntersectionObserver(
			(entries) => {
				if (entries.some((entry) => entry.isIntersecting)) void loadMoreTimeline();
			},
			{ rootMargin: '320px 0px' }
		);
		observer.observe(sentinel);
		return () => observer.disconnect();
	});

	$effect(() => {
		// Auto-save the composer content to localStorage for offline/reload recovery.
		const open = composerOpen;
		const text = composerText;
		const visibility = composerVisibility;
		const attachments = composerAttachments;
		const cwEnabled = composerCwEnabled;
		const cw = composerContentWarning;
		if (!open || composerDraftRestoring) return;
		if (composerAutoSaveTimer) clearTimeout(composerAutoSaveTimer);
		composerAutoSaveTimer = setTimeout(() => {
			try {
				if (text.trim() || attachments.length > 0) {
					const savedAt = new Date().toISOString();
					localStorage.setItem(
						'knotia-composer-autodraft',
						JSON.stringify({ text, visibility, attachments, saved_at: savedAt, cw_enabled: cwEnabled, cw })
					);
					composerDraftSavedAt = new Date(savedAt).toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit' });
				} else {
					localStorage.removeItem('knotia-composer-autodraft');
					composerDraftSavedAt = '';
				}
			} catch {
				// ignore storage errors
			}
		}, 600);
	});
</script>

<svelte:head>
	<title>KNOTIA — One Platform. Every Protocol.</title>
</svelte:head>

<svelte:window onkeydown={handleWindowKeydown} />

{#snippet adminSettingField(item: AdminSettingItem)}
	<div class="field admin-setting-field {(item.value ?? '') !== (item.default ?? '') ? 'is-modified' : ''}" style="margin-bottom: 14px">
		<div class="admin-setting-label-row">
			<strong>{item.label}</strong>
			<span class="vis-tag">{item.runtime ? 'リアルタイム' : '要再起動'}</span>
			<span class="muted small">{item.env}</span>
			{#if item.source === 'config'}<span class="vis-tag">設定ファイル</span>{/if}
			{#if (item.value ?? '') !== (item.default ?? '')}<span class="vis-tag admin-modified-tag">既定値から変更</span>{/if}
			{#if (adminSettingDraft[item.key] ?? '') !== (adminSettingOriginal[item.key] ?? '')}<span class="vis-tag admin-unsaved-tag">未保存の変更</span>{/if}
			<span class="spacer"></span>
			<button
				class="link-btn admin-reset-item"
				onclick={() => resetSingleAdminSetting(item.key)}
				disabled={adminBusy || (adminSettingDraft[item.key] ?? '') === item.default}>
				既定に戻す
			</button>
			{#if item.source === 'config'}
				<button
					class="link-btn admin-reset-item"
					onclick={() => void applyAdminSettingResetsServerSide([item.key])}
					disabled={adminSettingsBusy || adminBusy}>
					保存分を削除
				</button>
			{/if}
		</div>
		<div class="muted small" style="margin: 2px 0 5px">{item.description}</div>
		{#if item.warning}<div class="cw" style="margin: 2px 0 5px">⚠ {item.warning}</div>{/if}
		{#if item.type === 'bool'}
			<label class="check-label">
				<input
					type="checkbox"
					checked={(adminSettingDraft[item.key] ?? '') === 'true'}
					onchange={(e) =>
						(adminSettingDraft = {
							...adminSettingDraft,
							[item.key]: (e.currentTarget as HTMLInputElement).checked ? 'true' : 'false'
						})} />
				有効
			</label>
		{:else if item.type === 'select'}
			<select
				value={adminSettingDraft[item.key] ?? ''}
				onchange={(e) =>
					(adminSettingDraft = {
						...adminSettingDraft,
						[item.key]: (e.currentTarget as HTMLSelectElement).value
					})}>
				{#each item.options ?? [] as opt (opt)}
					<option value={opt}>{item.key === 'registration_policy' ? registrationPolicyLabel(opt) : opt}</option>
				{/each}
			</select>
		{:else}
			<input
				type={item.type === 'password' ? 'password' : 'text'}
				value={adminSettingDraft[item.key] ?? ''}
				placeholder={item.default || '(空)'}
				autocomplete="off"
				oninput={(e) =>
					(adminSettingDraft = {
						...adminSettingDraft,
						[item.key]: (e.currentTarget as HTMLInputElement).value
					})} />
		{/if}
		<div class="muted small" style="margin-top: 3px">
			既定値: <code>{item.default || '(空)'}</code>
			{#if (item.value ?? '') !== (item.default ?? '')}<span class="admin-inline-default">・適用中: <code>{item.type === 'password' ? '******' : item.value || '(空)'}</code></span>{/if}
		</div>
	</div>
{/snippet}

{#snippet avatar(user: { display_name?: string; avatar_url?: string }, cls: string, proto?: string)}
	{#if user.avatar_url}
		<img class="avatar {cls} {proto ? 'proto-' + proto : ''}" src={user.avatar_url} alt="" loading="lazy" />
	{:else}
		<div class="avatar {cls} {proto ? 'proto-' + proto : ''}">{initial(user.display_name)}</div>
	{/if}
{/snippet}
{#snippet navIcon(item: NavItemDef, size = 20)}
	{#if item.id === 'concrnt'}
		<img class="nav-service-logo concrnt" src="/concrnt-logo.svg" alt="" width={size} height={size} loading="lazy" />
	{:else if item.id === 'matrix'}
		<img class="nav-service-logo matrix" src="/matrix-logo.svg" alt="" width={size} height={size} loading="lazy" />
	{:else}
		<Icon name={item.icon} size={size} />
	{/if}
{/snippet}
{#snippet feedbackPanel()}
	<div class="feedback-panel">
				<div class="settings-card">
					<h2><Icon name="feedback" size={16} /> フィードバックを送る</h2>
					<p class="muted small">
						不具合の報告、改善の要望、その他ご意見をお送りください。管理者が確認します。
					</p>
					<div class="chips" style="margin-bottom: 12px">
						{#each [{ value: 'feature', label: '改善要望' }, { value: 'bug', label: '不具合報告' }, { value: 'other', label: 'その他' }] as c (c.value)}
							<button
								class="chip mini {feedbackCategory === c.value ? 'active' : ''}"
								type="button"
								onclick={() => (feedbackCategory = c.value)}>
								{c.label}
							</button>
						{/each}
					</div>
					<label class="field">
						件名（任意）
						<input bind:value={feedbackSubject} maxlength="80" placeholder="例: タイムラインの表示が崩れる" />
					</label>
					<label class="field">
						内容
						<textarea
							bind:value={feedbackMessage}
							rows="5"
							maxlength="2000"
							placeholder="できるだけ具体的に書いてください"></textarea>
					</label>
					<div class="composer-row">
						<span class="muted small">{feedbackMessage.length} / 2000</span>
						<div class="spacer"></div>
						<button
							class="primary sm"
							onclick={submitFeedback}
							disabled={feedbackBusy || !feedbackMessage.trim()}>
							{feedbackBusy ? '送信中…' : '送信'}
						</button>
					</div>
				</div>
				<div class="section-bar">
					<span>送信履歴</span>
					<span class="spacer"></span>
					<button class="ghost sm" onclick={loadMyFeedback} disabled={myFeedbackLoading}>更新</button>
					<span>{myFeedback.length} 件</span>
				</div>
				{#if myFeedbackLoading && myFeedback.length === 0}
					<p class="empty">読み込み中…</p>
				{/if}
				{#if !myFeedbackLoading && myFeedback.length === 0}
					<p class="empty">まだフィードバックは送信されていません。</p>
				{/if}
				{#each myFeedback as f (f.id)}
					<article class="feedback-card">
						<div class="feedback-head">
							<span class="vis-tag">{feedbackCategoryLabel(f.category)}</span>
							<span class="feedback-status status-{f.status}">{feedbackStatusLabel(f.status)}</span>
							<span class="muted small">{new Date(f.created_at).toLocaleString('ja-JP')}</span>
						</div>
						{#if f.subject}<strong>{f.subject}</strong>{/if}
						<p class="feedback-message">{f.message}</p>
						{#if f.admin_reply}
							<div class="feedback-reply">
								<strong>管理者からの返信</strong>
								<p>{f.admin_reply}</p>
							</div>
						{/if}
					</article>
				{/each}

	</div>
{/snippet}


{#snippet postCard(post: PostView)}
	<article class="post" data-post-id={post.id}>
		<button
			class="avatar-btn"
			onclick={() => openUserProfile(post.author)}
			title="プロフィールを表示"
			aria-label="プロフィールを表示">
			{@render avatar(post.author, '', post.source.protocol)}
		</button>
		<div class="post-main">
			<div class="post-head">
				<div class="post-ident">
					<button
						class="link-btn post-author-btn"
						onclick={() => openUserProfile(post.author)}>
						{post.author.display_name || post.author.handle || post.author.id}
					</button>
					<span class="post-handle">{post.author.handle || ''}</span>
					{#if post.source.protocol !== 'knotia'}
						<span class="proto-pill proto-{post.source.protocol}">{protocolLabel(post.source.protocol)}</span>
					{:else if !post.author.local_account_id}
						<span class="proto-pill proto-knotia">KNOTIA</span>
					{/if}
				</div>
				<button class="link-btn post-time" onclick={() => openThread(post)} title="スレッドを表示">
					{timeAgo(post.created_at)}
				</button>
			</div>
			{#if post.community}
				<button
					class="link-btn community-chip"
					onclick={() => void openConcrntCommunityFromPost(post.community)}
					title="Concrnt コミュニティを開く">
					<Icon name="hash" size={13} />
					{post.community.shortname || post.community.name || post.community.uri}
				</button>
			{/if}
			{#if post.in_reply_to}
				<div class="reply-hint">返信</div>
			{/if}
			{#if editingPostId === post.id}
				<div class="edit-box">
					<input class="cw-input" bind:value={editCw} placeholder="コンテンツ警告（任意・300文字まで）" maxlength="300" />
					<textarea bind:value={editText} rows="3" placeholder="内容"></textarea>
					{#if post.attachments && post.attachments.length > 0}
						<div class="media-grid">
							{#each post.attachments as att (att.url)}
								<div class="media-item">
									<img src={att.url} alt={att.description ?? ''} loading="lazy" />
								</div>
							{/each}
						</div>
					{/if}
					<div class="composer-row">
						<div class="spacer"></div>
						<button class="ghost sm" onclick={() => (editingPostId = null)} disabled={editBusy}>キャンセル</button>
						<button
							class="primary sm"
							onclick={() => saveEditPost(post)}
							disabled={editBusy || (!editText.trim() && !(post.attachments && post.attachments.length > 0))}>
							{editBusy ? '保存中…' : '保存'}
						</button>
					</div>
				</div>
			{:else}
				{#if post.content_warning}
					<div class="cw-row">
						<div class="cw">CW: {post.content_warning}</div>
						<button class="ghost sm cw-toggle" type="button" onclick={() => toggleCwReveal(post.id)}>
							{cwRevealed[post.id] ? '内容を隠す' : '内容を表示'}
						</button>
					</div>
				{/if}
				{#if !post.content_warning || cwRevealed[post.id]}
				{#if post.content}
					<p class="post-content">
						{@html renderEmojiContent(
							shouldCollapsePost(post.content, post.source.protocol) && !expandedPosts[post.id]
								? collapsedPostContent(post.content, post.source.protocol)
								: post.content,
							post.emoji_urls
						)}
					</p>
					{#if shouldCollapsePost(post.content, post.source.protocol)}
						<button class="link-btn read-more" onclick={() => togglePostExpanded(post.id)}>
							{expandedPosts[post.id] ? '折りたたむ' : '続きを読む'}
						</button>
					{/if}
				{/if}
					{#if post.attachments && post.attachments.length > 0}
						<div class="media-grid">
							{#each post.attachments as att, attIndex (att.url)}
								<div class="media-item">
									{#if att.media_type?.startsWith('video/')}
										<!-- svelte-ignore a11y_media_has_caption -->
										<video controls preload="metadata" src={att.url}></video>
										<button
											class="media-expand"
											type="button"
											onclick={() => openLightbox(post.attachments ?? [], attIndex)}
											title="拡大表示"
											aria-label="拡大表示">
											<Icon name="search" size={15} />
										</button>
									{:else if att.media_type?.startsWith('audio/')}
										<audio controls src={att.url}></audio>
									{:else}
										<button
											class="media-open"
											type="button"
											onclick={() => openLightbox(post.attachments ?? [], attIndex)}
											title="拡大表示"
											aria-label="拡大表示">
											<img src={att.url} alt={att.description ?? ''} loading="lazy" />
										</button>
									{/if}
								</div>
							{/each}
						</div>
					{/if}
					{#if post.quoted_post}
						<div class="quote-card">
							<div class="quote-head">
								<strong>{post.quoted_post.author.display_name || post.quoted_post.author.handle || post.quoted_post.author.id}</strong>
								<span class="post-handle">{post.quoted_post.author.handle || ''}</span>
							</div>
							{#if post.quoted_post.content_warning}
								<div class="cw-row">
									<div class="cw">CW: {post.quoted_post.content_warning}</div>
									<button
										class="ghost sm cw-toggle"
										type="button"
										onclick={() => toggleCwReveal(`quote:${post.quoted_post?.id ?? ''}`)}>
										{cwRevealed[`quote:${post.quoted_post?.id ?? ''}`] ? '内容を隠す' : '内容を表示'}
									</button>
								</div>
							{/if}
							{#if !post.quoted_post.content_warning || cwRevealed[`quote:${post.quoted_post?.id ?? ''}`]}
							{#if post.quoted_post.content}
								<p class="quote-content">
									{@html renderEmojiContent(
										shouldCollapsePost(post.quoted_post.content, post.quoted_post.source.protocol) &&
											!expandedPosts[`quote:${post.quoted_post.id}`]
											? collapsedPostContent(post.quoted_post.content, post.quoted_post.source.protocol)
											: post.quoted_post.content,
										post.quoted_post.emoji_urls
									)}
								</p>
								{#if shouldCollapsePost(post.quoted_post.content, post.quoted_post.source.protocol)}
									<button
										class="link-btn read-more"
										onclick={() => togglePostExpanded(`quote:${post.quoted_post?.id ?? ''}`)}>
										{expandedPosts[`quote:${post.quoted_post.id}`] ? '折りたたむ' : '続きを読む'}
									</button>
								{/if}
							{/if}
							{/if}
						</div>
					{/if}
				{/if}
				{/if}
				{#if !post.content_warning || cwRevealed[post.id]}
				{#if post.poll}
					<div class="poll-box">
						{#if !pollExpired(post) && pollMyVotes(post).length === 0}
							{#if post.poll.multiple}
								{#each post.poll.options as opt (opt.id)}
									<label class="poll-option selectable">
										<input
											type="checkbox"
											checked={(pollSelections[post.id] ?? []).includes(opt.id)}
											onchange={() => togglePollSelection(post.id, opt.id)} />
										<span>{opt.text}</span>
									</label>
								{/each}
								<div class="composer-row">
									<button
										class="primary sm"
										onclick={() => votePoll(post, pollSelections[post.id] ?? [])}
										disabled={busy || !(pollSelections[post.id]?.length)}>
										投票
									</button>
								</div>
							{:else}
								{#each post.poll.options as opt (opt.id)}
									<button class="poll-option selectable" onclick={() => votePoll(post, [opt.id])} disabled={busy}>
										{opt.text}
									</button>
								{/each}
							{/if}
						{:else}
							{#each post.poll.options as opt (opt.id)}
								<div class="poll-result {pollMyVotes(post).includes(opt.id) ? 'voted' : ''}">
									<div class="poll-bar" style="width: {pollPct(post, opt.votes)}%"></div>
									<span class="poll-text">{opt.text}</span>
									<span class="poll-pct">{pollPct(post, opt.votes)}%（{opt.votes}）</span>
								</div>
							{/each}
						{/if}
						<div class="poll-meta">
							<span>{pollTotal(post)} 票</span>
							{#if post.poll.multiple}<span>複数選択可</span>{/if}
							{#if post.poll.expires_at}
								<span>{pollExpired(post) ? '終了' : '期限'}: {new Date(post.poll.expires_at).toLocaleString('ja-JP')}</span>
							{/if}
							{#if pollMyVotes(post).length > 0}<span>投票済み</span>{/if}
							{#if post.author.local_account_id === me?.id && !pollExpired(post)}
								<button class="link-btn" onclick={() => closePoll(post)} disabled={busy}>投票を締め切る</button>
							{/if}
						</div>
					</div>
				{/if}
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
				{#if me?.pinned_post_id === post.id}
					<span class="vis-tag pinned-tag"><Icon name="pin" size={11} /> ピン留め</span>
				{/if}
				{#if post.source.source_instance}
					<span>via {post.source.source_instance}</span>
				{/if}
				{#if post.edited}
					<button
						class="link-btn edited-tag"
						onclick={() => toggleRevisions(post)}
						title="編集履歴を表示">編集済み</button>
				{/if}
			</div>
			{#if revisionPostId === post.id}
				<div class="revision-box">
					{#if revisionsLoading}
						<p class="muted small">編集履歴を読み込み中…</p>
					{:else if revisionsError}
						<p class="small revision-error">{revisionsError}</p>
					{:else if postRevisions.length === 0}
						<p class="muted small">編集履歴はありません。</p>
					{:else}
						<div class="revision-title">編集履歴（{postRevisions.length} 件）</div>
						{#each postRevisions as rev, index (rev.id)}
							<div class="revision-item">
								<div class="revision-head">
									<strong>以前のバージョン {postRevisions.length - index}</strong>
									<span class="muted small">{new Date(rev.created_at).toLocaleString('ja-JP')}</span>
								</div>
								{#if rev.content_warning}<div class="cw">CW: {rev.content_warning}</div>{/if}
								{#if rev.content}<p class="revision-content">{rev.content}</p>{/if}
								{#if rev.attachments && rev.attachments.length > 0}
									<div class="revision-attachments">
										{#each rev.attachments as att (att.url)}
											<a href={att.url} target="_blank" rel="noopener">添付: {att.description || att.url}</a>
										{/each}
									</div>
								{/if}
							</div>
						{/each}
					{/if}
				</div>
			{/if}
			<div class="post-actions">
				<button
					class="icon-btn {replyingTo === post.id ? 'active' : ''}"
					onclick={() => toggleReply(post)}
					title="返信"
					aria-label="返信"
					aria-pressed={replyingTo === post.id ? 'true' : 'false'}>
					<Icon name="reply" size={18} />
				</button>
				<button
					class="icon-btn {quotedPost?.id === post.id ? 'active' : ''}"
					onclick={() => toggleQuote(post)}
					title="引用"
					aria-label="引用"
					aria-pressed={quotedPost?.id === post.id ? 'true' : 'false'}>
					<Icon name="quote" size={17} />
				</button>
				<span class="action-stat">
					<button
						class="icon-btn {post.reactions.viewer_reposted ? 'active' : ''}"
						onclick={() => interact('repost', post)}
						title={post.reactions.viewer_reposted ? 'リポストを取り消す' : 'リポスト'}
						aria-label={post.reactions.viewer_reposted ? 'リポストを取り消す' : 'リポスト'}
						aria-pressed={post.reactions.viewer_reposted ? 'true' : 'false'}>
						<Icon name="repost" size={18} />
					</button>
					{#if post.reactions.reposts > 0}
						<span class="action-count" aria-label={`リポスト ${post.reactions.reposts}`}>{post.reactions.reposts}</span>
					{/if}
				</span>
				<span class="action-stat like-wrap">
					<button
						class="icon-btn like-btn {post.reactions.viewer_liked ? 'active liked' : ''}"
						onclick={() => interact('like', post)}
						title={post.reactions.viewer_liked ? 'いいねを取り消す' : 'いいね'}
						aria-label={post.reactions.viewer_liked ? 'いいねを取り消す' : 'いいね'}
						aria-pressed={post.reactions.viewer_liked ? 'true' : 'false'}>
						<Icon name="star" size={18} />
					</button>
					{#if (post.reactions.likes ?? 0) > 0 || post.reactions.viewer_liked}
						<button
							class="action-count like-count"
							onclick={() => toggleLikeBreakdown(post.id)}
							title="プラットフォーム別のいいね数"
							aria-label="プラットフォーム別のいいね数">
							{knotiaLikeCount(post)}
						</button>
					{/if}
					<div class="like-breakdown {likeBreakdownFor === post.id ? 'open' : ''}" role="tooltip">
						<div class="like-breakdown-title">プラットフォーム別のいいね</div>
						{#if likeBreakdownRows(post).length > 0}
							{#each likeBreakdownRows(post) as row (row.protocol)}
								<div class="like-breakdown-row">
									<span>{row.label}</span>
									<strong>{row.count}</strong>
								</div>
							{/each}
						{:else}
							<div class="muted small">まだいいねはありません</div>
						{/if}
					</div>
				</span>
				<button
					class="icon-btn bookmark-btn {post.bookmarked ? 'active' : ''}"
					onclick={() => toggleBookmark(post)}
					title={post.bookmarked ? 'ブックマークを解除' : 'ブックマーク'}
					aria-label="ブックマーク">
					<Icon name="bookmark" size={18} />
				</button>
				{#if post.author.local_account_id !== me?.id}
					<button class="icon-btn" onclick={() => openListMembership(post)} title="リストに追加" aria-label="リストに追加">
						<Icon name="list" size={17} />
					</button>
				{/if}
				<button
					class="icon-btn {emojiPickerFor === post.id ? 'active' : ''}"
					onclick={() => toggleEmoji(post.id)}
					title="リアクション"
					aria-label="リアクション"
					aria-pressed={emojiPickerFor === post.id ? 'true' : 'false'}>
					<Icon name="smile" size={18} />
				</button>
				{#if !post.author.local_account_id}
					<button class="icon-btn" onclick={() => follow(post)} title="フォロー" aria-label="フォロー">
						<Icon name="plus" size={18} />
					</button>
				{/if}
				<button
					class="icon-btn {post.viewer_thread_muted ? 'active' : ''}"
					onclick={() => toggleThreadMute(post)}
					title={post.viewer_thread_muted ? 'この会話のミュートを解除' : 'この会話をミュート'}
					aria-label={post.viewer_thread_muted ? '会話のミュートを解除' : '会話をミュート'}
					aria-pressed={post.viewer_thread_muted ? 'true' : 'false'}>
					<Icon name="threadMute" size={18} />
				</button>
				{#if post.author.local_account_id !== me?.id}
					<button class="icon-btn" onclick={() => muteAuthor(post)} title="このアカウントをミュート" aria-label="ミュート">
						<Icon name="bellOff" size={18} />
					</button>
					<button class="icon-btn danger" onclick={() => blockAuthor(post)} title="このアカウントをブロック" aria-label="ブロック">
						<Icon name="shield" size={17} />
					</button>
				{/if}
				<button class="icon-btn" onclick={() => reportPost(post)} title="通報" aria-label="通報">
					<Icon name="flag" size={17} />
				</button>
				<span class="spacer"></span>
				{#if post.author.local_account_id === me?.id}
					<button
						class="icon-btn {me?.pinned_post_id === post.id ? 'active' : ''}"
						onclick={() => togglePinnedPost(post)}
						title={me?.pinned_post_id === post.id ? 'ピン留めを解除' : 'プロフィールにピン留め'}
						aria-label={me?.pinned_post_id === post.id ? 'ピン留めを解除' : 'プロフィールにピン留め'}
						aria-pressed={me?.pinned_post_id === post.id}>
						<Icon name="pin" size={16} />
					</button>
					<button
						class="icon-btn {editingPostId === post.id ? 'active' : ''}"
						onclick={() => startEditPost(post)}
						title="編集"
						aria-label="編集">
						<Icon name="pen" size={16} />
					</button>
					<button class="icon-btn danger" onclick={() => removePost(post.id)} title="削除" aria-label="削除">
						<Icon name="trash" size={17} />
					</button>
				{/if}
			</div>
			{#if emojiPickerFor === post.id}
				<div class="emoji-row">
					{#each EMOJIS as emoji}
						<button
							class="emoji-choice {post.reactions.viewer_emojis?.includes(emoji) ? 'active' : ''}"
							onclick={() => toggleEmojiReaction(post, emoji)}
							title={post.reactions.viewer_emojis?.includes(emoji) ? 'クリックで取り消し' : 'リアクション'}>
							{emoji}
						</button>
					{/each}
				</div>
				{#if allCustomEmojis.length > 0}
					<div class="emoji-row emoji-row-custom" aria-label="カスタム絵文字リアクション">
						{#each allCustomEmojis as custom (custom.shortcode)}
							<button
								class="emoji-choice emoji-custom {post.reactions.viewer_emojis?.includes(':' + custom.shortcode + ':') ? 'active' : ''}"
								onclick={() => toggleEmojiReaction(post, ':' + custom.shortcode + ':')}
								title={post.reactions.viewer_emojis?.includes(':' + custom.shortcode + ':')
									? 'クリックで取り消し'
									: `リアクション :${custom.shortcode}:`}
								aria-label={`:${custom.shortcode}: でリアクション`}>
								<img src={custom.url} alt={`:${custom.shortcode}:`} loading="lazy" />
							</button>
						{/each}
					</div>
				{/if}
			{/if}
			{#if emojiEntries(post).length > 0}
				<div class="reactions-row">
					{#each emojiEntries(post) as entry (entry.emoji)}
						<button
							class="reaction-pill {post.reactions.viewer_emojis?.includes(entry.emoji) ? 'active' : ''}"
							onclick={() => toggleEmojiReaction(post, entry.emoji)}
							title={entry.title}
							aria-label={entry.title}
							aria-pressed={post.reactions.viewer_emojis?.includes(entry.emoji) ?? false}>
							{#if entry.url}
								<img class="reaction-emoji-img" src={entry.url} alt={entry.emoji} loading="lazy" />
							{:else}
								<span class="reaction-emoji">{entry.emoji}</span>
							{/if}
							<span>{entry.count}</span>
						</button>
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
					<label class="check-label">
						<input type="checkbox" bind:checked={replyCwEnabled} /> コンテンツ警告 (CW) を付ける
					</label>
					{#if replyCwEnabled}
						<input
							class="cw-input"
							bind:value={replyContentWarning}
							maxlength="300"
							placeholder="コンテンツ警告（例: ネタバレ）"
							aria-label="コンテンツ警告" />
					{/if}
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
						<button class="primary sm" onclick={() => submitReply(post)} disabled={busy || !replyText.trim()}>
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
			<div class="logo big"><img src="/logo.png" alt="KNOTIA" /></div>
			<h1>KNOTIA</h1>
			<p>Beyond Protocol Boundaries. · One Platform. Every Protocol.</p>
		</div>
		<section class="auth-card">
			<div class="auth-tabs">
				{#if authMode === 'reset'}
					<button class="tab active" onclick={() => setAuthMode('reset')}>パスワード再設定</button>
				{:else}
					<button
						class="tab {authMode === 'login' ? 'active' : ''}"
						onclick={() => setAuthMode('login')}>
						ログイン
					</button>
					<button
						class="tab {authMode === 'register' ? 'active' : ''}"
						onclick={() => setAuthMode('register')}>
						新規登録
					</button>
				{/if}
			</div>
			{#if error}<div class="banner error" role="alert">{error}</div>{/if}
			{#if authNotice}<div class="banner info" role="status">{authNotice}</div>{/if}
			{#if twoFactorChallenge}
				<div class="banner info" role="status">
					2段階認証が必要です。認証アプリの6桁コード、またはリカバリーコードを入力してください。
				</div>
				<form
					onsubmit={(e) => {
						e.preventDefault();
						void submitTwoFactor();
					}}>
					<label class="field">
						認証コード / リカバリーコード
						<input
							bind:value={twoFactorCode}
							autocomplete="one-time-code"
							placeholder="123456 または ABCDE-FGHIJ"
							spellcheck="false" />
					</label>
					<button class="primary auth-submit" type="submit" disabled={authBusy}>
						{authBusy ? '確認中…' : '認証してログイン'}
					</button>
				</form>
				<button class="ghost auth-submit" type="button" onclick={cancelTwoFactor} disabled={authBusy}>
					ログインに戻る
				</button>
			{:else if authMode === 'register' && registrationInfo.closed}
				<div class="banner info" role="status">
					現在、このサーバーは新規登録を受け付けていません。既存のアカウントでログインしてください。
				</div>
			{:else}
				{#if authMode === 'register' && registrationInfo.approval_required}
					<div class="banner info" role="status">
						このサーバーは承認制です。登録申請後、管理者の承認が完了するとログインできます。
					</div>
				{/if}
				{#if authMode === 'reset'}
					<div class="auth-email-reset">
						<label class="field">
							登録済みメールアドレス
							<input
								type="email"
								bind:value={authResetEmail}
								placeholder="you@example.com"
								autocomplete="email" />
						</label>
						<button
							class="ghost sm"
							type="button"
							onclick={() => void requestResetCodeByEmail()}
							disabled={authResetEmailBusy || !authResetEmail.trim()}>
							{authResetEmailBusy ? '送信中…' : 'メールで再設定コードを送信'}
						</button>
						<p class="muted small">
							確認済みメールアドレスを登録している場合、再設定コード（kpr_…）が届きます。下のユーザー名・再設定コード欄に入力してください。
						</p>
					</div>
				{/if}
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
					{#if authMode === 'reset'}
						<label class="field">
							再設定コード
							<input
								bind:value={authResetCode}
								autocomplete="one-time-code"
								placeholder="kpr_…"
								spellcheck="false" />
						</label>
					{/if}
					<label class="field">
						{authMode === 'reset' ? '新しいパスワード' : 'パスワード'}
						<input
							type="password"
							bind:value={authPassword}
							autocomplete={authMode === 'login' ? 'current-password' : 'new-password'}
							placeholder="8文字以上" />
					</label>
					{#if authMode === 'register' && registrationInfo.invite_required}
						<label class="field">
							招待コード
							<input
								bind:value={authInviteCode}
								placeholder="knotia-invite-…"
								autocomplete="off"
								spellcheck="false" />
						</label>
					{/if}
					{#if captchaConfig.enabled && (authMode === 'login' || authMode === 'register')}
						<div class="captcha-wrap">
							{#if captchaConfig.site_key && captchaConfig.provider}
								{#key `${captchaWidgetKey}:${authMode}`}
									<CaptchaWidget
										provider={captchaConfig.provider}
										siteKey={captchaConfig.site_key}
										mode={captchaConfig.recaptcha_mode || 'v2'}
										action={authMode}
										onToken={(token) => {
											captchaToken = token;
											if (token) captchaError = '';
										}}
										onError={(message) => (captchaError = message)} />
								{/key}
							{:else}
								<div class="captcha-error" role="alert">CAPTCHA の設定が完了していません。</div>
							{/if}
							{#if captchaError}<div class="captcha-error" role="alert">{captchaError}</div>{/if}
						</div>
					{/if}
					<button class="primary auth-submit" type="submit" disabled={authBusy}>
						{authBusy ? '処理中…' : authMode === 'login' ? 'ログイン' : authMode === 'reset' ? 'パスワードを再設定' : 'アカウント作成'}
					</button>
				</form>
				{#if authMode === 'login'}
					<button class="ghost auth-submit" type="button" onclick={loginWithPasskey} disabled={authBusy}>
						パスキーでログイン
					</button>
					<button
						class="link-btn auth-reset-link"
						type="button"
						onclick={() => setAuthMode('reset')}>
						パスワードを再設定（メール / 管理者発行コード）
					</button>
				{:else if authMode === 'reset'}
					<p class="muted small">
						メールで受け取った再設定コード、または管理者から受け取った再設定コードと、新しいパスワードを入力してください。再設定すると既存のセッションとAPIトークンは失効します。
					</p>
					<button
						class="link-btn auth-reset-link"
						type="button"
						onclick={() => setAuthMode('login')}>
						ログインに戻る
					</button>
				{/if}
				{#if authMode === 'register'}
					{#if registrationInfo.bootstrap}
						<p class="muted small">最初に登録したアカウントがインスタンスの管理者になります。</p>
					{:else if registrationInfo.invite_required}
						<p class="muted small">招待コードは管理者から受け取ってください。</p>
					{:else if registrationInfo.approval_required}
						<p class="muted small">承認されるまでログインできません。承認後に登録したユーザー名とパスワードでログインしてください。</p>
					{/if}
				{/if}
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
{:else if twoFactorEnrollmentRequired}
	<div class="twofactor-gate-screen">
		<div class="twofactor-gate-card" role="dialog" aria-modal="true" aria-labelledby="twofactor-gate-title">
			<div class="twofactor-gate-brand">
				<div class="logo"><img src="/logo.png" alt="" /></div>
				<span>KNOTIA</span>
			</div>
			<h2 id="twofactor-gate-title">2段階認証の登録が必要です</h2>
			<p class="muted small">
				このインスタンスでは 2段階認証（TOTP）の登録が必須です。認証アプリで QR コードを読み取り、表示された6桁コードを入力してください。
			</p>
			{#if error}<div class="banner error" role="alert">{error}</div>{/if}
			{#if twoFactorNotice}
				<div class="banner info" role="status">{twoFactorNotice}</div>
			{/if}
			{#if twoFactorRecoveryCodes.length > 0}
				<div class="twofactor-recovery-box">
					<strong>リカバリーコード（この画面でのみ表示されます）</strong>
					<p class="muted small">
						認証アプリを紛失した場合に1回ずつ使用できます。安全な場所に保存してください。
					</p>
					<div class="twofactor-code-grid">
						{#each twoFactorRecoveryCodes as recoveryCode (recoveryCode)}
							<code>{recoveryCode}</code>
						{/each}
					</div>
					<div class="composer-row" style="gap: 8px; margin-top: 8px; flex-wrap: wrap">
						<button
							class="ghost sm"
							type="button"
							onclick={() =>
								void copyTwoFactorText(
									twoFactorRecoveryCodes.join('\n'),
									'リカバリーコードをコピーしました'
								)}>
							すべてコピー
						</button>
					</div>
				</div>
				<button
					class="primary auth-submit"
					type="button"
					onclick={() => void finishTwoFactorEnrollment()}
					disabled={twoFactorSetupBusy}>
					アプリを開く
				</button>
			{:else if twoFactorSetupData}
				<div class="twofactor-setup">
					<p class="muted small">
						QR コードを読み取るか、シークレット / otpauth URI を認証アプリへ登録してください（有効期限:
						{new Date(twoFactorSetupData.expires_at).toLocaleString('ja-JP')}）。
					</p>
					{#if twoFactorSetupData.qr_svg}
						<div class="twofactor-qr" aria-label="TOTP QR コード">{@html twoFactorSetupData.qr_svg}</div>
					{/if}
					<div class="field">
						シークレット
						<div class="twofactor-copy-row">
							<code>{twoFactorSetupData.secret}</code>
							<button
								class="ghost sm"
								type="button"
								onclick={() =>
									void copyTwoFactorText(
										twoFactorSetupData?.secret ?? '',
										'シークレットをコピーしました'
									)}>
								コピー
							</button>
						</div>
					</div>
					<div class="field">
						otpauth URI
						<div class="twofactor-copy-row">
							<code class="twofactor-uri">{twoFactorSetupData.otpauth_url}</code>
							<button
								class="ghost sm"
								type="button"
								onclick={() =>
									void copyTwoFactorText(
										twoFactorSetupData?.otpauth_url ?? '',
										'otpauth URI をコピーしました'
									)}>
								コピー
							</button>
						</div>
					</div>
					<label class="field">
						認証アプリに表示された6桁コード
						<input
							bind:value={twoFactorSetupCode}
							maxlength="6"
							inputmode="numeric"
							autocomplete="one-time-code"
							placeholder="123456" />
					</label>
					<div class="composer-row" style="gap: 8px; flex-wrap: wrap">
						<button
							class="primary sm"
							type="button"
							onclick={() => void confirmTwoFactorSetup()}
							disabled={twoFactorSetupBusy || !twoFactorSetupCode.trim()}>
							{twoFactorSetupBusy ? '確認中…' : '確認して登録'}
						</button>
						<button
							class="ghost sm"
							type="button"
							onclick={() => void startTwoFactorSetup()}
							disabled={twoFactorSetupBusy}>
							QR を再発行
						</button>
					</div>
				</div>
			{:else}
				<div class="twofactor-status-row">
					<span class="muted small">
						{twoFactorSetupBusy ? 'セットアップを準備しています…' : 'セットアップ情報を読み込めませんでした。'}
					</span>
				</div>
				<button
					class="primary auth-submit"
					type="button"
					onclick={() => void startTwoFactorSetup()}
					disabled={twoFactorSetupBusy}>
					{twoFactorSetupBusy ? '準備中…' : 'セットアップを開始'}
				</button>
			{/if}
			<div class="twofactor-gate-footer">
				<button class="ghost sm" type="button" onclick={() => void logout()} disabled={authBusy}>
					ログアウト
				</button>
				<span class="muted small">{me.handle}</span>
			</div>
		</div>
	</div>
{:else}
	<div class="shell {view === 'messages' ? 'shell-chat' : ''} {navConfig.sidebarDisplay === 'icon' ? 'shell-nav-icon' : navConfig.sidebarDisplay === 'text' ? 'shell-nav-text' : ''}">
		<aside class="nav {navConfig.sidebarDisplay === 'icon' ? 'nav-display-icon' : navConfig.sidebarDisplay === 'text' ? 'nav-display-text' : ''}">
			<div class="nav-brand">
				<div class="logo"><img src="/logo.png" alt="" /></div>
				<span>KNOTIA</span>
			</div>
			<nav class="nav-list nav-list-desktop" aria-label="メインナビゲーション">
				{#each sidebarNavItems as item (item.id)}
					<button
						class="nav-item {navItemActive(item.id) ? 'active' : ''}"
						onclick={() => openNavItem(item.id)}
						title={item.label}>
						{@render navIcon(item)}<span>{item.label}</span>
						{#if navItemBadge(item.id) > 0}<span class="nav-badge">{navItemBadge(item.id)}</span>{/if}
					</button>
				{/each}
				{#if sidebarNavItems.length === 0}
					<p class="nav-empty-hint">設定 → 表示設定 → ナビゲーションから項目を追加できます。</p>
				{/if}
				<button class="nav-item {settingsOpen ? 'active' : ''}" onclick={() => openSettings()} title="設定" aria-label="設定">
					<Icon name="settings" /><span>設定</span>
				</button>
				{#if isAdminRole(me.role)}
					<button class="nav-item {adminOpen ? 'active' : ''}" onclick={() => openAdmin()} title="管理" aria-label="管理">
						<Icon name="shield" /><span>管理</span>
					</button>
				{/if}
			</nav>
			<nav class="nav-list nav-list-mobile" aria-label="モバイルナビゲーション">
				{#each mobileNavItems as item (item.id)}
					<button
						class="nav-item {navItemActive(item.id) ? 'active' : ''}"
						onclick={() => openNavItem(item.id)}
						title={item.label}>
						{@render navIcon(item)}<span>{item.label}</span>
						{#if navItemBadge(item.id) > 0}<span class="nav-badge">{navItemBadge(item.id)}</span>{/if}
					</button>
				{/each}
				<button class="nav-item mobile-only-menu" onclick={() => (mobileMenuOpen = true)} aria-label="メニューを開く">
					<Icon name="menu" /><span>メニュー</span>
				</button>
			</nav>
			<div class="nav-spacer"></div>
			<button class="compose-btn" onclick={focusComposer} title="投稿" aria-label="投稿">
				<Icon name="pen" size={18} /><span>投稿</span>
			</button>
			<div class="nav-account">
				{@render avatar(me, 'sm')}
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
					{#if view === 'updates' || view === 'thread' || view === 'user' || view === 'tag'}
						<button
							class="icon-btn header-back"
							onclick={() => {
								if (view === 'updates') closeUpdates();
								else if (view === 'thread') closeThread();
								else if (view === 'tag') closeTag();
								else closeUserProfile();
							}}
							title="戻る"
							aria-label="戻る">
							<Icon name="arrowLeft" size={18} />
						</button>
					{/if}
					<h1>{headerTitle}</h1>
					{#if view === 'home'}
						<div class="header-actions">
							<button
								class="icon-btn"
								onclick={openViewForm}
								title="カスタム連合タブを追加"
								aria-label="カスタム連合タブを追加">
								<Icon name="plus" size={18} />
							</button>
							<button
								class="icon-btn"
								onclick={openViewManager}
								title="カスタムタブを管理"
								aria-label="カスタムタブを管理">
								<Icon name="settings" size={18} />
							</button>
							<button class="icon-btn" onclick={() => refreshData()} title="更新" aria-label="更新">
								<Icon name="refresh" size={18} />
							</button>
						</div>
					{/if}
				</div>
				{#if view === 'home'}
					<div class="scope-tabs">
						{#each SCOPES as s}
							<button
								class="scope-tab {!activeViewId && scope === s.value ? 'active' : ''}"
								onclick={() => setScope(s.value)}>
								{s.label}
							</button>
						{/each}
						{#each timelineViews as v (v.id)}
							<span class="scope-tab-wrap">
								<button
									class="scope-tab {activeViewId === v.id ? 'active' : ''}"
									onclick={() => activateTimelineView(v)}
									title={v.protocols.map(protocolLabel).join(' / ')}>
									{v.name}
								</button>
								<button
									class="scope-tab-remove"
									onclick={() => removeTimelineView(v)}
									title="タブを削除"
									aria-label="{v.name} を削除"
									disabled={viewBusy}>
									×
								</button>
							</span>
						{/each}
					</div>
				{/if}
			</header>

			{#if error}<div class="banner error" role="alert">{error}</div>{/if}
			{#if notice}<div class="banner info">{notice}</div>{/if}
			{#if maintenanceBannerMode}
				<div class="announcement-banner maintenance-banner">
					<div class="announcement-main">
						<strong>メンテナンスモード中</strong>
						<p>現在メンテナンスモードが有効です。投稿・編集・DMなどの書き込みは一時的に制限されています（閲覧は可能です）。</p>
					</div>
				</div>
			{/if}
			{#each visibleAnnouncements as a (a.id)}
				<div class="announcement-banner">
					<div class="announcement-main">
						<strong>{a.title}</strong>
						<p>{a.body}</p>
					</div>
					<button
						class="icon-btn"
						onclick={() => dismissAnnouncement(a.id)}
						title="お知らせを閉じる"
						aria-label="お知らせを閉じる">
						<Icon name="close" size={16} />
					</button>
				</div>
			{/each}

			{#if viewFormOpen}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) closeViewForm();
					}}>
					<div
						class="modal-card"
						role="dialog"
						aria-modal="true"
						aria-label={editingViewId ? 'カスタム連合タブを編集' : 'カスタム連合タブを追加'}>
						<h2>{editingViewId ? 'カスタム連合タブを編集' : 'カスタム連合タブを追加'}</h2>
						<p class="muted small">
							連合タイムラインで表示するプロトコルを選択し、タブの名前を付けて保存します。
						</p>
						<label class="field">
							タブの名前
							<input bind:value={viewName} maxlength="40" placeholder="例: 技術者ミックス" />
						</label>
						<div class="view-protocol-grid">
							{#each VIEW_PROTOCOLS as p (p.value)}
								<label class="check-label view-protocol-item">
									<input
										type="checkbox"
										checked={viewProtocolSelection.includes(p.value)}
										onchange={() => toggleViewProtocol(p.value)} />
									<span>{p.label}</span>
								</label>
							{/each}
						</div>
						<div class="composer-row">
							<div class="spacer"></div>
							<button class="ghost sm" onclick={closeViewForm} disabled={viewBusy}>
								キャンセル
							</button>
							<button
								class="primary sm"
								onclick={saveTimelineView}
								disabled={viewBusy || !viewName.trim() || viewProtocolSelection.length === 0}>
								{viewBusy ? '保存中…' : editingViewId ? '更新' : '保存'}
							</button>
						</div>
					</div>
				</div>
			{/if}

			{#if viewManagerOpen}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) closeViewManager();
					}}>
					<div class="modal-card view-manager" role="dialog" aria-modal="true" aria-label="カスタムタブを管理">
						<h2>カスタムタブを管理</h2>
						{#if timelineViews.length === 0}
							<p class="muted small">保存されたカスタムタブはありません。</p>
						{:else}
							<div class="view-manager-list">
								{#each timelineViews as v, index (v.id)}
									<div class="view-manager-row">
										<div class="view-manager-main">
											<strong>{v.name}</strong>
											<span class="muted small">{v.protocols.map(protocolLabel).join(' / ')}</span>
										</div>
										<button
											class="icon-btn"
											onclick={() => moveTimelineView(v, -1)}
											disabled={viewBusy || index === 0}
											title="上へ移動"
											aria-label="{v.name} を上へ移動">
											↑
										</button>
										<button
											class="icon-btn"
											onclick={() => moveTimelineView(v, 1)}
											disabled={viewBusy || index === timelineViews.length - 1}
											title="下へ移動"
											aria-label="{v.name} を下へ移動">
											↓
										</button>
										<button
											class="icon-btn"
											onclick={() => openViewEdit(v)}
											disabled={viewBusy}
											title="編集"
											aria-label="{v.name} を編集">
											<Icon name="pen" size={16} />
										</button>
										<button
											class="icon-btn danger"
											onclick={() => removeTimelineView(v)}
											disabled={viewBusy}
											title="削除"
											aria-label="{v.name} を削除">
											<Icon name="trash" size={16} />
										</button>
									</div>
								{/each}
							</div>
						{/if}
						<div class="composer-row">
							<button class="ghost sm" onclick={openViewForm} disabled={viewBusy}>+ 新しいタブ</button>
							<div class="spacer"></div>
							<button class="ghost sm" onclick={closeViewManager} disabled={viewBusy}>閉じる</button>
						</div>
					</div>
				</div>
			{/if}

			{#if dmComposeOpen}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) dmComposeOpen = false;
					}}>
					<div class="modal-card dm-compose-modal" role="dialog" aria-modal="true" aria-label="新しいメッセージ">
						<h2>新しいメッセージ</h2>
						<p class="muted small">
							同じ KNOTIA インスタンスのローカルアカウントに送信できます。2人以上選ぶとグループDMになります。
						</p>
						<label class="field">
							グループ名（任意）
							<input
								bind:value={dmGroupTitle}
								maxlength="80"
								placeholder="例: 開発チーム"
								disabled={dmSelectedParticipants.length < 2} />
						</label>
						<div class="dm-account-list">
							{#each dmAccounts as acc (acc.id)}
								<label class="check-label dm-account-item">
									<input
										type="checkbox"
										checked={dmSelectedParticipants.includes(acc.id)}
										onchange={() => toggleDMParticipant(acc.id)} />
									{@render avatar(acc, 'xs')}
									<span>
										<strong>{acc.display_name}</strong>
										<span class="muted small">{acc.handle}</span>
									</span>
								</label>
							{/each}
							{#if dmAccounts.length === 0}
								<p class="muted small">他のローカルアカウントがいません。</p>
							{/if}
						</div>
						<div class="composer-row">
							<span class="muted small">{dmSelectedParticipants.length} 人選択</span>
							<div class="spacer"></div>
							<button class="ghost sm" onclick={() => (dmComposeOpen = false)} disabled={dmCreateBusy}>
								キャンセル
							</button>
							<button
								class="primary sm"
								onclick={createDMConversation}
								disabled={dmCreateBusy || dmSelectedParticipants.length === 0}>
								{dmCreateBusy
									? '作成中…'
									: dmSelectedParticipants.length > 1
										? 'グループDMを作成'
										: '会話を開く'}
							</button>
						</div>
					</div>
				</div>
			{/if}

			{#if linoaCommunityModalOpen}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) linoaCommunityModalOpen = false;
					}}>
					<div class="modal-card" role="dialog" aria-modal="true" aria-label="{activeExternalLabel} {activeExternalCommunityLabel}">
						<h2>{linoaCommunityEditingId ? activeExternalLabel + ' ' + activeExternalCommunityLabel + 'を編集' : activeExternalLabel + ' ' + activeExternalCommunityLabel + 'を作成'}</h2>
						<p class="muted small">
							{linoaCommunityEditingId
								? (activeExternalProvider === 'fluxer'
									? 'サーバー名を変更します。変更は Fluxer に即時反映されます。'
									: '名前・説明・公開範囲・参加方式を変更します。変更は Linoa に即時反映されます。')
								: (activeExternalProvider === 'fluxer'
									? 'Fluxer 上に新しいサーバー（ギルド）を作成します（ユーザーセッショントークンが必要です）。'
									: 'Linoa サーバー上に新しいコミュニティを作成します（既定の general チャンネルが自動作成されます）。')}
						</p>
						<label class="field">
							{activeExternalCommunityLabel}名
							<input bind:value={linoaCommunityName} maxlength="100" placeholder="例: KNOTIA 開発者" />
						</label>
						{#if !linoaCommunityEditingId && activeExternalProvider === 'linoa'}
							<label class="field">
								ローカルパート（任意）
								<input bind:value={linoaCommunityLocalpart} maxlength="32" placeholder="例: knotia-dev（空欄で自動生成）" />
							</label>
						{/if}
						{#if activeExternalProvider === 'linoa'}
							<label class="field">
								説明
								<textarea bind:value={linoaCommunityDescription} rows="3" maxlength="1000" placeholder="コミュニティの説明"></textarea>
							</label>
							<div class="linoa-form-grid">
								<label class="field">
									公開範囲
									<select bind:value={linoaCommunityVisibility}>
										<option value="public">公開（ディレクトリに表示）</option>
										<option value="unlisted">非公開（一覧外）</option>
									</select>
								</label>
								<label class="field">
									参加方式
									<select bind:value={linoaCommunityJoinPolicy}>
										<option value="invite">招待制</option>
										<option value="open">誰でも参加</option>
										<option value="approval">承認制</option>
									</select>
								</label>
							</div>
						{/if}
						<div class="composer-row">
							<div class="spacer"></div>
							<button class="ghost sm" onclick={() => (linoaCommunityModalOpen = false)} disabled={linoaCommunityBusy}>
								キャンセル
							</button>
							<button class="primary sm" onclick={() => void saveLinoaCommunity()} disabled={linoaCommunityBusy || !linoaCommunityName.trim()}>
								{linoaCommunityBusy ? '保存中…' : linoaCommunityEditingId ? '更新' : '作成'}
							</button>
						</div>
					</div>
				</div>
			{/if}

			{#if linoaDiscoverOpen}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) linoaDiscoverOpen = false;
					}}>
					<div class="modal-card linoa-discover-modal" role="dialog" aria-modal="true" aria-label="{activeExternalLabel} {activeExternalCommunityLabel}を探す">
						<div class="section-bar">
							<h2>{activeExternalLabel} {activeExternalCommunityLabel}を探す</h2>
							<span class="spacer"></span>
							<button class="icon-btn" onclick={() => (linoaDiscoverOpen = false)} aria-label="閉じる" title="閉じる">
								<Icon name="close" size={18} />
							</button>
						</div>
						<div class="dm-panel-search">
							<Icon name="search" size={15} />
							<input
								bind:value={linoaDiscoverQuery}
								placeholder="{activeExternalCommunityLabel}名・IDで検索"
								onkeydown={(e) => {
									if (e.key === 'Enter') {
										e.preventDefault();
										void searchLinoaDiscover();
									}
								}} />
							<button class="primary sm" onclick={() => void searchLinoaDiscover()} disabled={linoaDiscoverLoading}>
								{linoaDiscoverLoading ? '検索中…' : '検索'}
							</button>
						</div>
						{#if linoaDiscoverError}<div class="banner error">{linoaDiscoverError}</div>{/if}
						<label class="field">
							招待コード / 招待リンク（必要な場合。Fluxer は招待コード、Linoa は招待コードまたは URL）
							<input bind:value={linoaDiscoverInviteCode} placeholder="招待コード / 招待 URL のコード" autocomplete="off" />
						</label>
						<div class="linoa-discover-list">
							{#if !linoaDiscoverLoading && linoaDiscoverResults.length === 0}
								<p class="muted small">該当する公開{activeExternalCommunityLabel}はありません。</p>
							{/if}
							{#each linoaDiscoverResults as community (community.community_id)}
								<div class="linoa-discover-row">
									<span class="linoa-avatar">{(community.name || '?').slice(0, 1).toUpperCase()}</span>
									<div class="linoa-member-main">
										<strong>{community.name}</strong>
										<span class="muted small">
											{community.handle || community.community_id}{community.member_count ? ` · ${community.member_count} 人` : ''}{community.join_policy ? ` · ${linoaJoinPolicyLabel(community.join_policy)}` : ''}
										</span>
										{#if community.description}<span class="muted small">{community.description}</span>{/if}
									</div>
									<button class="primary sm" onclick={() => void joinLinoaCommunity(community)} disabled={linoaDiscoverBusy}>
										参加
									</button>
								</div>
							{/each}
						</div>
					</div>
				</div>
			{/if}

			{#if linoaChannelModalOpen}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) linoaChannelModalOpen = false;
					}}>
					<div class="modal-card" role="dialog" aria-modal="true" aria-label="{activeExternalLabel} チャンネル">
						<h2>{linoaChannelEditingId ? activeExternalLabel + ' チャンネルを編集' : activeExternalLabel + ' チャンネルを作成'}</h2>
						<label class="field">
							チャンネル名
							<input bind:value={linoaChannelName} maxlength="64" placeholder="例: announcements" />
						</label>
						<label class="field">
							トピック（任意）
							<textarea bind:value={linoaChannelTopic} rows="2" maxlength="300" placeholder="チャンネルの説明"></textarea>
						</label>
						<div class="linoa-form-grid">
							{#if activeExternalProvider === 'linoa'}
								<label class="field">
									公開範囲
									<select bind:value={linoaChannelVisibility}>
										<option value="public">公開（全メンバー）</option>
										<option value="restricted">制限付き（ロール限定）</option>
									</select>
								</label>
							{/if}
							<label class="field">
								スローモード（秒・0 = オフ）
								<input type="number" min="0" max="21600" bind:value={linoaChannelSlowmode} />
							</label>
						</div>
						<div class="composer-row">
							<div class="spacer"></div>
							<button class="ghost sm" onclick={() => (linoaChannelModalOpen = false)} disabled={linoaChannelBusy}>
								キャンセル
							</button>
							<button class="primary sm" onclick={() => void saveLinoaChannel()} disabled={linoaChannelBusy || !linoaChannelName.trim()}>
								{linoaChannelBusy ? '保存中…' : linoaChannelEditingId ? '更新' : '作成'}
							</button>
						</div>
					</div>
				</div>
			{/if}

			{#if zulipStreamModalOpen}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) zulipStreamModalOpen = false;
					}}>
					<div class="modal-card" role="dialog" aria-modal="true" aria-label="Zulip チャンネル">
						<h2>{zulipStreamEditingId ? 'Zulip チャンネルを編集' : 'Zulip チャンネルを作成'}</h2>
						<p class="muted small">
							{zulipStreamEditingId
								? 'チャンネル名と説明を変更します。変更は Zulip に反映されます。'
								: 'Zulip に新しいチャンネル（ストリーム）を作成します。'}
						</p>
						<label class="field">
							チャンネル名
							<input bind:value={zulipStreamName} maxlength="60" placeholder="例: general" />
						</label>
						<label class="field">
							説明（任意）
							<textarea bind:value={zulipStreamDescription} rows="2" maxlength="300" placeholder="チャンネルの説明"></textarea>
						</label>
						<div class="composer-row">
							{#if zulipStreamEditingId && zulipSelectedStream && zulipSelectedStream.channel_id === zulipStreamEditingId}
								<button class="ghost sm danger" onclick={() => void deleteZulipStream(zulipSelectedStream!)} disabled={zulipStreamBusy}>アーカイブ</button>
							{/if}
							<div class="spacer"></div>
							<button class="ghost sm" onclick={() => (zulipStreamModalOpen = false)} disabled={zulipStreamBusy}>キャンセル</button>
							<button class="primary sm" onclick={() => void saveZulipStream()} disabled={zulipStreamBusy || !zulipStreamName.trim()}>
								{zulipStreamBusy ? '保存中…' : zulipStreamEditingId ? '更新' : '作成'}
							</button>
						</div>
					</div>
				</div>
			{/if}

			{#if listFormOpen}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) closeListForm();
					}}>
					<div class="modal-card" role="dialog" aria-modal="true" aria-label="リスト">
						<h2>{listFormEditingId ? 'リストを編集' : '新しいリスト'}</h2>
						<label class="field">
							リスト名
							<input bind:value={listFormTitle} maxlength="40" placeholder="例: 技術者" />
						</label>
						<label class="field">
							説明（任意）
							<textarea bind:value={listFormDescription} rows="2" maxlength="200" placeholder="このリストのメモ"></textarea>
						</label>
						<div class="composer-row">
							<div class="spacer"></div>
							<button class="ghost sm" onclick={closeListForm} disabled={listFormBusy}>キャンセル</button>
							<button class="primary sm" onclick={saveListForm} disabled={listFormBusy || !listFormTitle.trim()}>
								{listFormBusy ? '保存中…' : listFormEditingId ? '更新' : '作成'}
							</button>
						</div>
					</div>
				</div>
			{/if}

			{#if listMemberModalAuthor}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) closeListMembership();
					}}>
					<div class="modal-card" role="dialog" aria-modal="true" aria-label="リストに追加">
						<h2>リストに追加</h2>
						<p class="muted small">
							<strong>{listMemberModalAuthor.display_name || listMemberModalAuthor.handle || listMemberModalAuthor.id}</strong>
							を追加するリストを選択してください。
						</p>
						{#if listMemberModalLists.length === 0}
							<p class="muted small">リストがありません。先に「リスト」画面からリストを作成してください。</p>
						{:else}
							<div class="list-pick-list">
								{#each listMemberModalLists as item (item.id)}
									<label class="check-label dm-account-item">
										<input
											type="checkbox"
											checked={!!item.contains_member_id}
											onchange={() => toggleListMembership(item)}
											disabled={listMemberBusy} />
										<span>
											<strong>{item.title}</strong>
											<span class="muted small"> · {item.member_count} 人</span>
										</span>
									</label>
								{/each}
							</div>
						{/if}
						<div class="composer-row">
							<div class="spacer"></div>
							<button class="ghost sm" onclick={closeListMembership} disabled={listMemberBusy}>閉じる</button>
						</div>
					</div>
				</div>
			{/if}

			{#if followListModal}
				<div
					class="modal-backdrop"
					role="presentation"
					onclick={(e) => {
						if (e.target === e.currentTarget) closeFollowList();
					}}>
					<div class="modal-card follow-list-modal" role="dialog" aria-modal="true" aria-label="フォロー一覧">
						<h2>{followListModal === 'following' ? 'フォロー中' : 'フォロワー'}（{filteredFollowListItems.length}）</h2>
						<input
							class="follow-list-search"
							bind:value={followListQuery}
							placeholder="名前・ハンドルで絞り込み"
							autocomplete="off" />
						{#if followListLoading}
							<p class="muted small">読み込み中…</p>
						{/if}
						{#if !followListLoading && followListItems.length === 0}
							<p class="muted small">該当するアカウントはいません。</p>
						{:else if !followListLoading && filteredFollowListItems.length === 0}
							<p class="muted small">「{followListQuery}」に一致するアカウントはいません。</p>
						{/if}
						<div class="follow-list-items">
							{#each filteredFollowListItems as f (f.id)}
								<div class="admin-row">
									{@render avatar(followPerson(f), 'sm', followPerson(f).protocol)}
									<div class="admin-row-main">
										<div>
											<strong>{followPerson(f).display_name || followPerson(f).handle || followPerson(f).id}</strong>
											<span class="proto-pill proto-{followPerson(f).protocol}">{protocolLabel(followPerson(f).protocol)}</span>
										</div>
										<div class="muted small">{followPerson(f).handle || followPerson(f).id}</div>
									</div>
									<button
										class="ghost sm"
										onclick={() => {
											const author = followPerson(f);
											followListModal = null;
											void openUserProfile(author);
										}}>
										プロフィール
									</button>
									{#if followListModal === 'following'}
										<button class="ghost sm" onclick={() => unfollowFromList(f)} disabled={busy}>
											フォロー解除
										</button>
									{/if}
								</div>
							{/each}
						</div>
						<div class="composer-row">
							<div class="spacer"></div>
							<button class="ghost sm" onclick={closeFollowList} disabled={busy}>閉じる</button>
						</div>
					</div>
				</div>
			{/if}

			{#if view === 'home'}
				<section
					class="timeline"
					role="feed"
					aria-label="タイムライン"
					ontouchstart={onTimelineTouchStart}
					ontouchmove={onTimelineTouchMove}
					ontouchend={onTimelineTouchEnd}
					ontouchcancel={onTimelineTouchCancel}>
					{#if pullDistance > 0 || pullRefreshing}
						<div
							class="pull-refresh-indicator"
							style="height: {pullRefreshing ? 34 : Math.round(pullDistance)}px">
							{pullRefreshing ? '更新中…' : pullDistance >= 55 ? '離して更新' : '引っ張って更新'}
						</div>
					{/if}
					{#if pendingNewCount > 0 && pendingTimeline}
						<button class="new-posts-pill" type="button" onclick={applyPendingTimeline}>
							新着 {pendingNewCount} 件
						</button>
					{/if}
					{#if loading}<p class="empty">読み込み中…</p>{/if}
					{#each timeline as post (post.id)}
						{@render postCard(post)}
					{/each}
					{#if !loading && timeline.length === 0}
						<p class="empty">まだ投稿がありません。</p>
					{/if}
					{#if hasMoreTimeline}
						<div class="timeline-more" bind:this={timelineSentinel}>
							<button class="ghost sm" type="button" onclick={loadMoreTimeline} disabled={timelineLoadingMore}>
								{timelineLoadingMore ? '読み込み中…' : 'もっと読み込む'}
							</button>
						</div>
					{/if}
				</section>
			{:else if view === 'tag'}
				<section class="list-page tag-page">
					<div class="tag-header">
						<div class="tag-title-row">
							<span class="tag-hash">#</span>
							<h2>{activeTag.replace(/^[#＃]+/, '')}</h2>
						</div>
						<div class="muted small">{tagData?.total ?? tagPosts.length} 件の投稿</div>
						<div class="chips" style="margin-top: 10px">
							<button class="chip mini {tagSort === 'latest' ? 'active' : ''}" onclick={() => void setTagSort('latest')}>最新</button>
							<button class="chip mini {tagSort === 'popular' ? 'active' : ''}" onclick={() => void setTagSort('popular')}>人気</button>
						</div>
						{#if tagData && Object.keys(tagData.protocol_counts).length > 0}
							<div class="chips" style="margin-top: 8px">
								{#each Object.entries(tagData.protocol_counts) as [proto, count] (proto)}
									<span class="proto-pill proto-{proto}">{protocolLabel(proto)} {count}</span>
								{/each}
							</div>
						{/if}
						{#if tagData?.related_tags?.length}
							<div class="tag-related">
								<span class="muted small">関連タグ:</span>
								{#each tagData.related_tags as rel (rel.name)}
									<button class="chip mini" onclick={() => void searchTag(rel.name)}>
										{rel.name} <span class="muted">{rel.count}</span>
									</button>
								{/each}
							</div>
						{/if}
					</div>
					{#if tagLoading}<p class="empty">読み込み中…</p>{/if}
					{#each tagPosts as post (post.id)}
						{@render postCard(post)}
					{/each}
					{#if !tagLoading && tagPosts.length === 0}
						<p class="empty">このタグの投稿はまだありません。</p>
					{/if}
				</section>
			{:else if view === 'connections'}
				<section class="list-page connections-page">
					<div class="section-bar">
						<span>マイ連携</span>
						<span class="spacer"></span>
						<button class="ghost sm" onclick={loadConnections} disabled={connectionsLoading}>
							{connectionsLoading ? '読み込み中…' : '更新'}
						</button>
					</div>
					<div class="connection-grid">
						<div class="settings-card connection-card">
							<h2><span class="proto-pill proto-knotia">KNOTIA</span> アカウント</h2>
							<div class="muted small">{me.display_name} · {me.handle}</div>
							{#if me.actor_url}<div class="muted small connection-meta">Actor: <code>{me.actor_url}</code></div>{/if}
							<div class="muted small">リンク済み Identity: {me.linked_identities.length} 件</div>
							<div class="composer-row"><button class="ghost sm" onclick={() => void switchView('profile')}>プロフィール</button></div>
						</div>
						<div class="settings-card connection-card">
							<h2><span class="proto-pill proto-nostr">Nostr</span></h2>
							{#if linkedNostr}
								<div class="muted small">Identity: {displayHandle(linkedNostr.display_handle, linkedNostr.identifier)}</div>
							{:else}
								<div class="muted small">リンク済み Identity なし</div>
							{/if}
							<div class="muted small">
								ブラウザー署名: {nip07Available ? 'NIP-07 利用可能' : bunkerSigner ? 'NIP-46 接続中' : nostrSecretHex ? 'ローカル鍵保存済み' : '未設定'}
							</div>
							<div class="muted small">
								ブリッジ: {bridgeInfo?.nostr?.configured ? `稼働中 (${bridgeInfo.nostr.npub || bridgeInfo.nostr.pubkey})` : '未設定'}
							</div>
							<div class="composer-row"><button class="ghost sm" onclick={() => void openSettings('links', 'nostr')}>設定を開く</button></div>
						</div>
						<div class="settings-card connection-card">
							<h2><span class="proto-pill proto-atproto">AT Protocol</span></h2>
							{#if linkedAtproto}
								<div class="muted small">Identity: {displayHandle(linkedAtproto.display_handle, linkedAtproto.identifier)}</div>
							{:else}
								<div class="muted small">リンク済み Identity なし</div>
							{/if}
							<div class="muted small">
								PDS セッション: {atprotoSession?.connected ? `${atprotoSession.handle || atprotoSession.did} @ ${atprotoSession.pds || ''}` : '未作成'}
							</div>
							<div class="composer-row"><button class="ghost sm" onclick={() => void openSettings('links', 'atproto')}>設定を開く</button></div>
						</div>
						<div class="settings-card connection-card">
							<h2><span class="proto-pill proto-concrnt">Concrnt</span></h2>
							<div class="muted small">
								署名鍵: {concrntSaved ? `保存済み（${concrntIdentityCCID || 'CCID 計算中'}）` : concrntReady ? '入力あり（未保存）' : '未設定'}
							</div>
							<div class="muted small">
								投稿先コミュニティ: {concrntTargetCommunity ? (concrntTargetCommunity.name || concrntTargetCommunity.shortname || concrntTargetCommunity.uri) : '未選択'}
							</div>
							<div class="composer-row"><button class="ghost sm" onclick={() => void openSettings('links', 'concrnt')}>設定を開く</button></div>
						</div>
						<div class="settings-card connection-card">
							<h2><span class="proto-pill proto-matrix">Matrix</span></h2>
							<div class="muted small">
								{#if matrixSession}
									接続中: {matrixSession.userId || '(ユーザー不明)'} @ {matrixSession.homeserver}
								{:else}
									未接続
								{/if}
							</div>
							<div class="muted small">
								投稿先ルーム: {matrixTargetRoom ? (matrixTargetRoom.name || matrixTargetRoom.room_id) : '未選択'}
							</div>
							<div class="composer-row"><button class="ghost sm" onclick={() => void openSettings('links', 'matrix')}>設定を開く</button></div>
						</div>
					</div>
					<div class="settings-card" style="margin: 12px 16px">
						<h2>最近の配信</h2>
						{#if connectionsDeliveries.length === 0}
							<p class="muted small">配信履歴はありません。</p>
						{:else}
							<div class="delivery-log">
								{#each connectionsDeliveries as d (d.id)}
									<div class="log-item {d.status}">
										<div>
											<strong>{protocolLabel(d.protocol)}</strong>
											<span class="muted"> · {d.capability} · {statusLabel(d.status)} · {timeAgo(d.created_at)}</span>
											<span class="vis-tag">{d.status}</span>
										</div>
										{#if d.reason}<div class="muted small">{d.reason}</div>{/if}
									</div>
								{/each}
							</div>
						{/if}
					</div>
					<div class="settings-card" style="margin: 12px 16px">
						<div class="composer-row">
							<h2 style="margin: 0">最近のクロスポスト</h2>
							<span class="spacer"></span>
							<button class="ghost sm" onclick={() => void switchView('crossposts')}>クロスポスト管理</button>
						</div>
						{#if connectionsCrossposts.length === 0}
							<p class="muted small">登録されたクロスポストはありません。</p>
						{:else}
							{#each connectionsCrossposts as cp (cp.id)}
								<div class="admin-row">
									<span class="proto-pill proto-{cp.protocol}">{protocolLabel(cp.protocol)}</span>
									<div class="admin-row-main">
										<div class="crosspost-remote" style="margin: 0">{cp.remote_id}</div>
										<div class="muted small">{cp.target || ''} · {timeAgo(cp.created_at)}</div>
									</div>
								</div>
							{/each}
						{/if}
					</div>
				</section>
			{:else if view === 'notifications'}
				<section class="list-page notifications-page">
					<div class="section-bar" style="flex-wrap: wrap; gap: 8px">
						<div class="chips">
							{#each [
								{ key: 'all', label: 'すべて' },
								{ key: 'unread', label: '未読' },
								{ key: 'like', label: 'いいね' },
								{ key: 'reply', label: '返信' },
								{ key: 'mention', label: 'メンション' },
								{ key: 'follow', label: 'フォロー' },
								{ key: 'dm', label: 'DM' },
								{ key: 'login_alert', label: 'セキュリティ' }
							] as typeFilter (typeFilter.key)}
								<button
									class="chip mini {notifTypeFilter === typeFilter.key ? 'active' : ''}"
									onclick={() => (notifTypeFilter = typeFilter.key)}>
									{typeFilter.label}
								</button>
							{/each}
						</div>
						<span class="spacer"></span>
						<span>{groupedNotifications.length} 件</span>
						<button class="ghost sm" onclick={() => void openSettings('notifications')}>通知設定</button>
						<button class="ghost sm" onclick={markAllRead} disabled={busy || notifications.length === 0}>
							すべて既読
						</button>
					</div>
					<div class="section-bar" style="padding-top: 0; flex-wrap: wrap; gap: 8px">
						<span class="muted small">プロトコル:</span>
						<div class="chips">
							<button class="chip mini {notifFilter === '' ? 'active' : ''}" onclick={() => (notifFilter = '')}>すべて</button>
							{#each ['knotia', 'activitypub', 'nostr', 'atproto', 'concrnt', 'matrix'] as proto}
								<button class="chip mini {notifFilter === proto ? 'active' : ''}" onclick={() => (notifFilter = proto)}>
									{protocolLabel(proto)}
								</button>
							{/each}
						</div>
					</div>
					{#each groupedNotifications as group (group.key)}
						<div class="notif-row notif-group {group.read ? '' : 'unread'}">
							{@render avatar(group.primary.actor, 'sm', group.primary.actor.protocol)}
							<div class="notif-body">
								<div>
									{#if group.count > 1}
										<strong>{notificationGroupActors(group)}</strong>
										<span class="muted"> {notificationGroupSummary(group)}</span>
									{:else}
										<strong>{group.primary.actor.display_name || group.primary.actor.handle || group.primary.actor.id}</strong>
										<span class="muted"> {notificationGroupSummary(group)}</span>
									{/if}
									{#if group.count > 1}<span class="vis-tag notif-count">×{group.count}</span>{/if}
									{#if group.primary.type === 'login_alert' && (group.primary.summary || '').includes('新しい端末')}
										<span class="vis-tag session-tag-warn">新しい端末</span>
									{/if}
								</div>
								<div class="muted small">
									{timeAgo(group.primary.created_at)} · <span class="vis-tag">{protocolLabel(group.primary.actor.protocol)}</span>
									{#if group.count > 1}
										· {#each group.items.slice(0, 4) as item, i}{#if i > 0}、{/if}{protocolLabel(item.actor.protocol)}{/each}
									{/if}
								</div>
							</div>
							{#if group.primary.type === 'direct_message' && group.primary.conversation_id}
								<button class="ghost sm" onclick={() => openDM(group.primary.conversation_id!)}>開く</button>
							{:else if group.primary.type === 'feedback_update'}
								<button class="ghost sm" onclick={() => openFeedbackView()}>開く</button>
							{:else if group.primary.type === 'login_alert'}
								<button class="ghost sm" onclick={() => void openSettings('security', 'sessions')}>
									セッションを確認
								</button>
							{/if}
							{#if !group.read}
								<button class="link-btn" onclick={() => void markNotificationGroupRead(group)}>既読</button>
							{/if}
						</div>
					{/each}
					{#if groupedNotifications.length === 0}
						<p class="empty">該当する通知はありません。</p>
					{/if}
				</section>
{:else if view === 'messages'}
				<div class="dm-workspace {chatSource === 'local' && activeDMId ? 'local-active' : ''} {(chatSource === 'linoa' || chatSource === 'fluxer') && linoaSelectedCommunityId ? 'linoa-active' : ''} {chatSource === 'zulip' && zulipSelectedStreamId ? 'zulip-active' : ''}" aria-label="メッセージ">
					<aside class="dm-rail" aria-label="チャットサービス">
						<div class="dm-rail-brand" title="KNOTIA メッセージ">
							<img src="/logo.png" alt="" />
						</div>
						{#if chatServiceEnabled('local')}
						<button
							class="dm-rail-btn {chatSource === 'local' ? 'active' : ''}"
							onclick={() => selectChatSource('local')}
							title="KNOTIA DM"
							aria-label="KNOTIA DM">
							<Icon name="mail" size={20} />
							{#if dmUnreadCount > 0}<span class="dm-rail-badge">{dmUnreadCount > 99 ? '99+' : dmUnreadCount}</span>{/if}
						</button>
						{/if}
						{#if chatServiceEnabled('linoa')}
						<button
							class="dm-rail-btn {chatSource === 'linoa' ? 'active' : ''}"
							onclick={() => selectChatSource('linoa')}
							title="Linoa"
							aria-label="Linoa">
							<span class="dm-rail-glyph linoa">L</span>
							{#if chatProviderUnread.linoa > 0}<span class="dm-rail-badge">{chatProviderUnread.linoa > 99 ? '99+' : chatProviderUnread.linoa}</span>{:else if linoaConnection?.needs_reconnect}<span class="dm-rail-dot" title="再接続が必要"></span>{/if}
						</button>
						{/if}
						{#if chatServiceEnabled('fluxer')}
						<button
							class="dm-rail-btn {chatSource === 'fluxer' ? 'active' : ''}"
							onclick={() => selectChatSource('fluxer')}
							title="Fluxer"
							aria-label="Fluxer">
							<span class="dm-rail-glyph fluxer">F</span>
							{#if chatProviderUnread.fluxer > 0}<span class="dm-rail-badge">{chatProviderUnread.fluxer > 99 ? '99+' : chatProviderUnread.fluxer}</span>{:else if fluxerConnection?.needs_reconnect}<span class="dm-rail-dot" title="再接続が必要"></span>{/if}
						</button>
						{/if}
						{#if chatServiceEnabled('zulip')}
						<button
							class="dm-rail-btn {chatSource === 'zulip' ? 'active' : ''}"
							onclick={() => selectChatSource('zulip')}
							title="Zulip"
							aria-label="Zulip">
							<span class="dm-rail-glyph zulip">Z</span>
							{#if chatProviderUnread.zulip > 0}<span class="dm-rail-badge">{chatProviderUnread.zulip > 99 ? '99+' : chatProviderUnread.zulip}</span>{:else if zulipConnection?.needs_reconnect}<span class="dm-rail-dot" title="再接続が必要"></span>{/if}
						</button>
						{/if}
						<div class="dm-rail-spacer"></div>
						<button
							class="dm-rail-btn"
							onclick={() => void openSettings('links', 'chats')}
							title="チャット連携の設定"
							aria-label="チャット連携の設定">
							<Icon name="settings" size={19} />
						</button>
						<button
							class="dm-rail-avatar"
							onclick={() => void openSettings('profile')}
							title="プロフィール設定"
							aria-label="プロフィール設定">
							{@render avatar(me, 'sm')}
						</button>
					</aside>

					{#if chatSource === 'local'}
						<aside class="dm-side-panel {activeDMId ? 'mobile-hide' : ''}">
							<div class="dm-panel-head">
								<h2>メッセージ</h2>
								<button class="icon-btn" onclick={openDMCreate} title="新しいメッセージ" aria-label="新しいメッセージ">
									<Icon name="plus" size={18} />
								</button>
							</div>
							<div class="dm-panel-search">
								<Icon name="search" size={15} />
								<input bind:value={dmSearch} placeholder="検索" aria-label="会話を検索" />
								{#if dmSearch}<button class="link-btn" onclick={() => (dmSearch = '')} aria-label="検索をクリア">×</button>{/if}
							</div>
							<div class="dm-panel-list">
								{#if dmFilteredConversations.length === 0}
									<p class="dm-panel-empty">{dmSearch ? '一致する会話はありません。' : 'まだ会話はありません。'}</p>
								{/if}
								{#each dmFilteredConversations as conv (conv.id)}
									<button class="dm-conv-item {activeDMId === conv.id ? 'active' : ''}" onclick={() => openDM(conv)}>
										{@render avatar({ display_name: conv.display_title, avatar_url: conv.other_participants?.[0]?.avatar_url }, 'sm')}
										<div class="dm-conv-main">
											<div class="dm-conv-top">
												<strong>{conv.display_title}</strong>
												{#if conv.kind === 'group'}<span class="vis-tag">グループ</span>{/if}
												<span class="muted tiny dm-conv-time">{timeAgo(conv.updated_at)}</span>
											</div>
											<div class="dm-conv-preview">
												<span class="muted small">
													{#if conv.last_message}
														{conv.last_message.sender_id === me?.id ? '自分: ' : ''}{conv.last_message.content || '添付ファイル'}
													{:else}
														メッセージはまだありません
													{/if}
												</span>
												{#if conv.unread_count > 0}<span class="dm-unread-badge">{conv.unread_count}</span>{/if}
											</div>
										</div>
									</button>
								{/each}
							</div>
						</aside>
						<section class="dm-main-panel">
							{#if activeDMId}
								<header class="dm-thread-head">
									<button class="icon-btn dm-mobile-back" onclick={closeDM} title="会話一覧へ" aria-label="会話一覧へ">
										<Icon name="arrowLeft" size={18} />
									</button>
									{@render avatar({ display_name: activeDM?.display_title, avatar_url: activeDM?.other_participants?.[0]?.avatar_url }, 'sm')}
									<div class="dm-thread-title">
										<strong>{activeDM?.display_title || 'メッセージ'}</strong>
										{#if activeDM?.kind === 'group'}
											<span class="muted small">
												{activeDM.participants.length} 人 ·
												{activeDM.participants.map((p) => p.display_name || p.handle).join(' / ')}
											</span>
										{:else if activeDM?.other_participants?.[0]}
											<span class="muted small">{activeDM.other_participants[0].handle}</span>
										{/if}
									</div>
									<div class="spacer"></div>
									<button class="icon-btn" onclick={() => void loadActiveDMMessages(true)} title="更新" aria-label="更新">
										<Icon name="refresh" size={16} />
									</button>
								</header>
								<div class="dm-messages" bind:this={dmMessagesEl}>
									{#if dmLoading}
										<p class="empty">読み込み中…</p>
									{/if}
									{#if !dmLoading && dmMessages.length === 0}
										<p class="empty">まだメッセージはありません。最初のメッセージを送ってみましょう。</p>
									{/if}
									{#each dmMessages as msg (msg.id)}
										<div class="dm-message {msg.sender_id === me.id ? 'mine' : ''}">
											{#if msg.sender_id !== me.id}
												{@render avatar({ display_name: msg.sender.display_name, avatar_url: msg.sender.avatar_url }, 'xs')}
											{/if}
											<div class="dm-bubble-wrap">
												{#if activeDM?.kind === 'group' && msg.sender_id !== me.id}
													<div class="dm-sender">{msg.sender.display_name || msg.sender.handle || msg.sender.id}</div>
												{/if}
												<div class="dm-bubble">
													{#if msg.content}<div class="dm-content">{msg.content}</div>{/if}
													{#if msg.attachments && msg.attachments.length > 0}
														<div class="dm-attachments">
															{#each msg.attachments as att (att.url)}
																{#if att.media_type?.startsWith('image/')}
																	<a href={att.url} target="_blank" rel="noreferrer">
																		<img src={att.url} alt={att.description ?? ''} loading="lazy" />
																	</a>
																{:else if att.media_type?.startsWith('video/')}
																	<!-- svelte-ignore a11y_media_has_caption -->
																	<video controls preload="metadata" src={att.url}></video>
																{:else if att.media_type?.startsWith('audio/')}
																	<audio controls src={att.url}></audio>
																{:else}
																	<a href={att.url} target="_blank" rel="noreferrer">{att.description || att.url}</a>
																{/if}
															{/each}
														</div>
													{/if}
												</div>
												<div class="dm-meta">
													<span>{new Date(msg.created_at).toLocaleString('ja-JP')}</span>
													{#if msg.sender_id === me.id}
														<button class="link-btn" onclick={() => deleteDM(msg)} disabled={busy}>削除</button>
													{/if}
												</div>
											</div>
										</div>
									{/each}
								</div>
								<div class="dm-composer">
									{#if dmAttachments.length > 0}
										<div class="dm-attachment-preview">
											{#each dmAttachments as att (att.url)}
												<span class="dm-attachment-chip">
													{att.media_type?.startsWith('image/')
														? '画像'
														: att.media_type?.startsWith('video/')
															? '動画'
															: att.media_type?.startsWith('audio/')
																? '音声'
																: '添付'}
													<button
														class="link-btn"
														onclick={() => (dmAttachments = dmAttachments.filter((a) => a.url !== att.url))}
														aria-label="添付を削除">×</button>
												</span>
											{/each}
										</div>
									{/if}
									<div class="dm-composer-row">
										<label class="icon-btn dm-media-btn" title="メディアを添付">
											<Icon name="plus" size={18} />
											<input
												type="file"
												accept="image/png,image/jpeg,image/gif,image/webp,video/mp4,video/webm,audio/mpeg"
												onchange={onDMFile}
												disabled={dmUploading} />
										</label>
										<textarea
											bind:value={dmText}
											rows="1"
											maxlength="4000"
											placeholder="メッセージを入力…（Enter で送信 / Shift+Enter で改行）"
											onkeydown={(e) => {
												if (e.key === 'Enter' && !e.shiftKey) {
													e.preventDefault();
													void sendDM();
												}
											}}></textarea>
										<button
											class="primary sm"
											onclick={sendDM}
											disabled={dmSending || dmUploading || (!dmText.trim() && dmAttachments.length === 0)}>
											{dmSending ? '送信中…' : '送信'}
										</button>
									</div>
								</div>
							{:else}
								<div class="dm-empty-main">
									<div class="dm-empty-icon"><Icon name="mail" size={30} /></div>
									<h2>新しいチャット（プレビュー）</h2>
									<p>左の一覧から会話を選ぶか、新しい会話を始めてください。</p>
									<button class="primary sm" onclick={openDMCreate}><Icon name="plus" size={15} /> 新しいメッセージ</button>
								</div>
							{/if}
						</section>
					{:else if chatSource === 'linoa' || chatSource === 'fluxer'}
						<aside class="dm-side-panel {linoaSelectedCommunityId ? 'mobile-hide' : ''}">
							<div class="dm-panel-head">
								<h2>{activeExternalLabel}</h2>
								{#if activeExternalCanSelfService}
									<div class="dm-panel-head-actions">
										<button class="icon-btn" onclick={openLinoaDiscover} title="{activeExternalCommunityLabel}を探す" aria-label="{activeExternalCommunityLabel}を探す" disabled={!activeExternalConnected}>
											<Icon name="search" size={17} />
										</button>
										<button class="icon-btn" onclick={openLinoaCreateCommunity} title="{activeExternalCommunityLabel}を作成" aria-label="{activeExternalCommunityLabel}を作成" disabled={!activeExternalConnected}>
											<Icon name="plus" size={18} />
										</button>
									</div>
								{/if}
							</div>
							{#if !activeExternalConnected}
								<div class="dm-linoa-connect">
									<div class="dm-empty-icon"><span class="dm-rail-glyph {chatSource} large">{activeExternalProvider === 'fluxer' ? 'F' : 'L'}</span></div>
									<h3>{activeExternalLabel} に接続</h3>
									<p class="muted small">
										{activeExternalProvider === 'fluxer'
											? 'Fluxer の Bot トークンまたはユーザーセッショントークンで接続すると、KNOTIA からサーバー・チャンネル・招待・メッセージを管理できます。'
											: 'Linoa アカウントでログインすると、KNOTIA から Linoa のコミュニティ・チャンネル・招待・メッセージを管理できます。'}
									</p>
									{#if activeExternalConnection?.needs_reconnect}
										<p class="banner error small">認証の有効期限が切れました。再接続してください。</p>
									{/if}
									<button class="primary sm" onclick={() => void openSettings('links', 'chats')}>接続設定を開く</button>
								</div>
							{:else}
								<div class="dm-panel-search">
									<Icon name="search" size={15} />
									<input bind:value={linoaCommunitySearch} placeholder="{activeExternalCommunityLabel}・チャンネルを検索" aria-label="{activeExternalLabel} を検索" />
									{#if linoaCommunitySearch}<button class="link-btn" onclick={() => (linoaCommunitySearch = '')} aria-label="検索をクリア">×</button>{/if}
								</div>
								{#if activeExternalConnection?.needs_reconnect}
									<button class="banner error small dm-reconnect-banner" onclick={() => void openSettings('links', 'chats')}>再接続が必要です — 設定を開く</button>
								{/if}
								<div class="dm-panel-list">
									{#if linoaCommunitiesLoading && linoaCommunities.length === 0}
										<p class="dm-panel-empty">読み込み中…</p>
									{:else if linoaFilteredCommunities.length === 0}
										<p class="dm-panel-empty">{linoaCommunitySearch ? '一致する項目はありません。' : activeExternalLabel + ' の' + activeExternalCommunityLabel + 'はまだありません。'}</p>
									{/if}
									{#each linoaFilteredCommunities as community (community.community_id)}
										<div class="linoa-community-item">
											<button class="dm-conv-item linoa-community-row {linoaSelectedCommunityId === community.community_id ? 'active' : ''}" onclick={() => void selectLinoaCommunity(community.community_id)}>
												<span class="linoa-avatar">{(community.name || '?').slice(0, 1).toUpperCase()}</span>
												<div class="dm-conv-main">
													<div class="dm-conv-top">
														<strong>{community.name}</strong>
													</div>
													<div class="dm-conv-preview">
														<span class="muted small">{community.handle || community.community_id}{community.member_count ? ` · ${community.member_count} 人` : ''}</span>
													</div>
												</div>
											</button>
											{#if linoaSelectedCommunityId === community.community_id && linoaCommunityDetail?.community.community_id === community.community_id}
												<div class="linoa-channel-list">
													<button class="linoa-channel-row {linoaSelectedChannelId === null ? 'active' : ''}" onclick={() => openLinoaCommunityOverview()}>
														<Icon name="settings" size={14} /><span>{activeExternalCommunityLabel}管理</span>
													</button>
													{#each sortedLinoaChannels as channel (channel.channel_id)}
														<button class="linoa-channel-row {linoaSelectedChannelId === channel.channel_id ? 'active' : ''}" onclick={() => void openLinoaChannel(channel)}>
															<span class="linoa-channel-hash">#</span>
															<span>{channel.name}</span>
															{#if channel.visibility === 'restricted'}<Icon name="lock" size={12} />{/if}
															{#if chatChannelUnreadCount(activeExternalProvider, channel.channel_id) > 0}
																<span class="linoa-channel-unread">{chatChannelUnreadCount(activeExternalProvider, channel.channel_id) > 99 ? '99+' : chatChannelUnreadCount(activeExternalProvider, channel.channel_id)}</span>
															{/if}
														</button>
													{/each}
													<button class="linoa-channel-row add" onclick={openLinoaCreateChannel}><Icon name="plus" size={14} /><span>チャンネルを追加</span></button>
												</div>
											{/if}
										</div>
									{/each}
									{#if linoaCommunities.length === 0 && !linoaCommunitiesLoading && activeExternalCanSelfService}
										<div class="linoa-sidebar-actions">
											<button class="ghost sm" onclick={openLinoaDiscover}><Icon name="search" size={14} /> {activeExternalCommunityLabel}を探す</button>
											<button class="ghost sm" onclick={openLinoaCreateCommunity}><Icon name="plus" size={14} /> 作成する</button>
										</div>
									{/if}
								</div>
								<div class="dm-panel-footer">
									<span class="muted small linoa-account">{activeExternalConnection?.external_display_name || activeExternalConnection?.external_handle || activeExternalLabel}</span>
									<button class="link-btn small" onclick={() => void refreshLinoaCommunities()} disabled={linoaCommunitiesLoading}>
										<Icon name="refresh" size={13} /> 更新
									</button>
								</div>
							{/if}
						</aside>
						<section class="dm-main-panel">
							{#if !activeExternalConnected}
								<div class="dm-empty-main">
									<div class="dm-empty-icon"><span class="dm-rail-glyph {chatSource} large">{activeExternalProvider === 'fluxer' ? 'F' : 'L'}</span></div>
									<h2>{activeExternalLabel} と連携</h2>
									<p>
										{activeExternalProvider === 'fluxer'
											? 'Fluxer の Bot / ユーザーセッショントークンで接続し、サーバーとチャンネルの会話を KNOTIA から管理。'
											: 'Linoa にログインして、KNOTIA からコミュニティ・チャンネル・招待・メッセージをまとめて管理。'}
									</p>
									<button class="primary sm" onclick={() => void openSettings('links', 'chats')}>{activeExternalLabel} に接続する</button>
								</div>
							{:else if linoaSelectedChannelId && linoaSelectedChannel}
								<header class="dm-thread-head">
									<button class="icon-btn dm-mobile-back" onclick={() => (linoaSelectedChannelId = null)} title="{activeExternalCommunityLabel}管理へ" aria-label="{activeExternalCommunityLabel}管理へ">
										<Icon name="arrowLeft" size={18} />
									</button>
									<div class="dm-thread-title">
										<strong><span class="linoa-channel-hash">#</span> {linoaSelectedChannel.name}</strong>
										<span class="muted small">{linoaSelectedCommunity?.name}{linoaSelectedChannel.topic ? ` · ${linoaSelectedChannel.topic}` : ''}</span>
									</div>
									<div class="spacer"></div>
									<button class="ghost sm" onclick={() => openLinoaCommunityOverview()}>
										<Icon name="settings" size={14} /> 管理
									</button>
									<button class="icon-btn" onclick={() => void loadLinoaMessages(true)} title="更新" aria-label="更新" disabled={linoaMessagesLoading}>
										<Icon name="refresh" size={16} />
									</button>
								</header>
								{#if linoaWorkspaceError}
								<div class="banner error dm-main-banner">
									<span>{linoaWorkspaceError}</span>
									{#if failedChatSend && failedChatSend.provider === chatSource && failedChatSend.channelId === linoaSelectedChannelId && linoaSelectedChannelId}
										<button class="link-btn" style="margin-left: 8px" onclick={() => void retryFailedChatSend()} disabled={linoaSending || zulipSending}>再送</button>
									{/if}
								</div>
							{/if}
								{#if linoaWorkspaceNotice}<div class="banner info dm-main-banner">{linoaWorkspaceNotice}</div>{/if}
								<div class="dm-messages" bind:this={linoaMessagesEl}>
									{#if linoaMessagesLoading && linoaChannelMessages.length === 0}
										<p class="empty">読み込み中…</p>
									{/if}
									{#if !linoaMessagesLoading && linoaChannelMessages.length === 0}
										<p class="empty">まだメッセージはありません。最初のメッセージを送ってみましょう。</p>
									{/if}
									{#each linoaChannelMessages as msg (msg.id)}
										<div class="dm-message {linoaMessageIsMine(msg.actor) ? 'mine' : ''}">
											{#if !linoaMessageIsMine(msg.actor)}
												{@render avatar({ display_name: msg.authorName || linoaDisplayName(msg.actor), avatar_url: undefined }, 'xs')}
											{/if}
											<div class="dm-bubble-wrap">
												<div class="dm-sender">{msg.authorName || linoaDisplayName(msg.actor)} <span class="muted tiny">{msg.actor}</span></div>
												<div class="dm-bubble"><div class="dm-content">{msg.content}</div></div>
												<div class="dm-meta">
													<span>{msg.createdAt ? new Date(msg.createdAt).toLocaleString('ja-JP') : ''}</span>
													{#if msg.edited}<span>編集済み</span>{/if}
													{#if linoaMessageIsMine(msg.actor)}
														<button class="link-btn" onclick={() => void deleteLinoaMessage(msg)} disabled={busy}>削除</button>
													{/if}
												</div>
											</div>
										</div>
									{/each}
								</div>
								<div class="dm-composer">
									<div class="dm-composer-row">
										<textarea
											bind:value={linoaMessageText}
											rows="1"
											maxlength="8000"
											placeholder="#{linoaSelectedChannel.name} にメッセージを送信…（Enter で送信 / Shift+Enter で改行）"
											onkeydown={(e) => {
												if (e.key === 'Enter' && !e.shiftKey) {
													e.preventDefault();
													void sendLinoaMessage();
												}
											}}></textarea>
										<button class="primary sm" onclick={() => void sendLinoaMessage()} disabled={linoaSending || !linoaMessageText.trim()}>
											{linoaSending ? '送信中…' : '送信'}
										</button>
									</div>
									<p class="muted tiny">{activeExternalLabel} のチャンネルへ送信します（KNOTIA には保存されません）。</p>
								</div>
							{:else if linoaSelectedCommunity}
								<div class="linoa-manage-scroll">
									<header class="dm-thread-head">
										<button class="icon-btn dm-mobile-back" onclick={() => void selectLinoaCommunity('')} title="一覧へ" aria-label="一覧へ">
											<Icon name="arrowLeft" size={18} />
										</button>
										<div class="dm-thread-title">
											<strong>{linoaSelectedCommunity.name}</strong>
											<span class="muted small">{linoaSelectedCommunity.handle || linoaSelectedCommunity.community_id}</span>
										</div>
										<div class="spacer"></div>
										<button class="icon-btn" onclick={() => void loadLinoaCommunity(linoaSelectedCommunity.community_id)} title="更新" aria-label="更新">
											<Icon name="refresh" size={16} />
										</button>
									</header>
									{#if linoaCommunityLoading}<p class="empty">読み込み中…</p>{/if}
									{#if linoaWorkspaceError}
								<div class="banner error dm-main-banner">
									<span>{linoaWorkspaceError}</span>
									{#if failedChatSend && failedChatSend.provider === chatSource && failedChatSend.channelId === linoaSelectedChannelId && linoaSelectedChannelId}
										<button class="link-btn" style="margin-left: 8px" onclick={() => void retryFailedChatSend()} disabled={linoaSending || zulipSending}>再送</button>
									{/if}
								</div>
							{/if}
									{#if linoaWorkspaceNotice}<div class="banner info dm-main-banner">{linoaWorkspaceNotice}</div>{/if}
									<div class="linoa-manage-body">
										<div class="settings-card">
											<div class="linoa-manage-head">
												<div>
													<h2>{linoaSelectedCommunity.name}</h2>
													<p class="muted small">{linoaSelectedCommunity.description || '説明はありません。'}</p>
												</div>
												<div class="linoa-manage-actions">
													<button class="ghost sm" onclick={() => openLinoaEditCommunity(linoaSelectedCommunity)}><Icon name="pen" size={14} /> 編集</button>
													<button class="ghost sm danger" onclick={() => void deleteLinoaCommunity(linoaSelectedCommunity)} disabled={busy}><Icon name="trash" size={14} /> 削除</button>
												</div>
											</div>
											<div class="linoa-meta-grid">
												<div><span class="muted tiny">{activeExternalCommunityLabel} ID</span><strong>{linoaSelectedCommunity.community_id}</strong></div>
												<div><span class="muted tiny">オーナー</span><strong>{linoaSelectedCommunity.owner || '-'}</strong></div>
												<div><span class="muted tiny">公開範囲</span><strong>{linoaVisibilityLabel(linoaSelectedCommunity.visibility)}</strong></div>
												<div><span class="muted tiny">参加方式</span><strong>{linoaJoinPolicyLabel(linoaSelectedCommunity.join_policy)}</strong></div>
												<div><span class="muted tiny">メンバー</span><strong>{linoaSelectedCommunity.member_count ?? '-'} 人</strong></div>
												<div><span class="muted tiny">権限</span><strong>{linoaSelectedCommunity.permissions?.length ? linoaSelectedCommunity.permissions?.join(', ') : '一般メンバー'}</strong></div>
											</div>
											<div class="composer-row" style="margin-top: 10px; flex-wrap: wrap">
												{#if chatSource === 'linoa'}
													<button class="ghost sm" onclick={() => void leaveLinoaCommunity(linoaSelectedCommunity)} disabled={busy}>コミュニティから退出</button>
													{#if linoaSelectedCommunity.handle}<span class="muted small">Linoa ハンドル: <code>{linoaSelectedCommunity.handle}</code></span>{/if}
												{:else}
													<span class="muted small">Fluxer Bot ではサーバー退出はできません（必要なら Fluxer 側で実行してください）。</span>
												{/if}
											</div>
										</div>

										<div class="settings-card">
											<div class="section-bar">
												<h2><Icon name="hash" size={16} /> チャンネル</h2>
												<span class="spacer"></span>
												<button class="primary sm" onclick={openLinoaCreateChannel}><Icon name="plus" size={14} /> 追加</button>
											</div>
											{#each sortedLinoaChannels as channel (channel.channel_id)}
												<div class="linoa-channel-manage-row">
													<div class="linoa-channel-manage-main">
														<strong># {channel.name}</strong>
														<span class="muted small">{channel.topic || 'トピックなし'} · {linoaVisibilityLabel(channel.visibility)}{(channel.slowmode_seconds ?? 0) > 0 ? ` · スローモード ${channel.slowmode_seconds}s` : ''}</span>
													</div>
													<button class="ghost sm" onclick={() => void openLinoaChannel(channel)}>開く</button>
													<button class="icon-btn" onclick={() => openLinoaEditChannel(channel)} title="編集" aria-label="編集"><Icon name="pen" size={15} /></button>
													<button class="icon-btn danger" onclick={() => void deleteLinoaChannel(channel)} title="削除" aria-label="削除" disabled={busy}><Icon name="trash" size={15} /></button>
												</div>
											{/each}
											{#if sortedLinoaChannels.length === 0}<p class="muted small">チャンネルはありません。</p>{/if}
										</div>

										<div class="settings-card">
											<div class="section-bar">
												<h2><Icon name="link" size={16} /> 招待コード</h2>
												<span class="spacer"></span>
											</div>
											<div class="linoa-invite-form">
												<label class="field">
													<span>最大使用回数（0 = 無制限）</span>
													<input type="number" min="0" bind:value={linoaInviteMaxUses} />
												</label>
												<label class="field">
													<span>有効期限（任意・RFC3339 UTC）</span>
													<input bind:value={linoaInviteExpiresAt} placeholder="2027-01-01T00:00:00Z" />
												</label>
												<button class="primary sm" onclick={() => void createLinoaInvite()} disabled={linoaInviteBusy}>
													{linoaInviteBusy ? '発行中…' : '招待コードを発行'}
												</button>
											</div>
											{#each linoaInvites as invite (invite.invite_id)}
												<div class="linoa-invite-row">
													<div class="linoa-invite-main">
														<code>{invite.code}</code>
														<span class="muted small">
															使用 {invite.uses ?? 0}{invite.max_uses ? ` / ${invite.max_uses}` : ' / 無制限'}
															{invite.expires_at ? ` · 期限 ${invite.expires_at}` : ''}
															{invite.revoked ? ' · 失効' : ''}
														</span>
													</div>
													<button class="ghost sm" onclick={() => void copyLinoaInvite(invite)}>コピー</button>
													<button class="icon-btn danger" onclick={() => void revokeLinoaInvite(invite)} title="失効" aria-label="失効" disabled={busy || invite.revoked}>
														<Icon name="trash" size={15} />
													</button>
												</div>
											{/each}
											{#if linoaInvites.length === 0}<p class="muted small">発行済みの招待コードはありません。</p>{/if}
										</div>

										<div class="settings-card">
											<div class="section-bar">
												<h2><Icon name="users" size={16} /> メンバー（{linoaMembers.length}）</h2>
												<span class="spacer"></span>
												<button class="ghost sm" onclick={() => void loadLinoaCommunity(linoaSelectedCommunity.community_id)}>更新</button>
											</div>
											<div class="linoa-member-list">
												{#each linoaMembers as member (member.user.user_id)}
													<div class="linoa-member-row">
														<span class="linoa-avatar small">{(linoaMemberName(member) || '?').slice(0, 1).toUpperCase()}</span>
														<div class="linoa-member-main">
															<strong>{linoaMemberName(member)}</strong>
															<span class="muted small">{member.user.handle}{member.home_server ? ` · ${member.home_server}` : ''}</span>
														</div>
														{#if member.timed_out_until}<span class="vis-tag">タイムアウト中</span>{/if}
													</div>
												{/each}
												{#if linoaMembers.length === 0}<p class="muted small">メンバーを取得できませんでした。</p>{/if}
											</div>
										</div>
									</div>
								</div>
							{:else}
								{#if linoaWorkspaceError}
								<div class="banner error dm-main-banner">
									<span>{linoaWorkspaceError}</span>
									{#if failedChatSend && failedChatSend.provider === chatSource && failedChatSend.channelId === linoaSelectedChannelId && linoaSelectedChannelId}
										<button class="link-btn" style="margin-left: 8px" onclick={() => void retryFailedChatSend()} disabled={linoaSending || zulipSending}>再送</button>
									{/if}
								</div>
							{/if}
								{#if linoaWorkspaceNotice}<div class="banner info dm-main-banner">{linoaWorkspaceNotice}</div>{/if}
								<div class="dm-empty-main">
									<div class="dm-empty-icon"><span class="dm-rail-glyph {chatSource} large">{activeExternalProvider === 'fluxer' ? 'F' : 'L'}</span></div>
									<h2>新しいチャット（プレビュー）</h2>
									<p>
										{linoaCommunities.length > 0
											? '左の一覧から' + activeExternalCommunityLabel + 'とチャンネルを選んでください。'
											: activeExternalCanSelfService
												? activeExternalLabel + ' の' + activeExternalCommunityLabel + 'を作成するか、公開' + activeExternalCommunityLabel + 'を探して参加しましょう。'
												: activeExternalLabel + ' の' + activeExternalCommunityLabel + '一覧を読み込んでいます。左の一覧から選択してください。'}
									</p>
									{#if activeExternalCanSelfService}
										<div class="composer-row" style="justify-content: center">
											<button class="primary sm" onclick={openLinoaCreateCommunity}><Icon name="plus" size={14} /> {activeExternalCommunityLabel}を作成</button>
											<button class="ghost sm" onclick={openLinoaDiscover}><Icon name="search" size={14} /> {activeExternalCommunityLabel}を探す</button>
										</div>
									{/if}
								</div>
							{/if}
						</section>
					{:else if chatSource === 'zulip'}
						<aside class="dm-side-panel {zulipSelectedStreamId ? 'mobile-hide' : ''}">
							<div class="dm-panel-head">
								<h2>Zulip</h2>
								<div class="dm-panel-head-actions">
									<button class="icon-btn" onclick={openZulipCreateStream} title="チャンネルを作成" aria-label="チャンネルを作成" disabled={!zulipConnected}>
										<Icon name="plus" size={18} />
									</button>
								</div>
							</div>
							{#if !zulipConnected}
								<div class="dm-linoa-connect">
									<div class="dm-empty-icon"><span class="dm-rail-glyph zulip large">Z</span></div>
									<h3>Zulip に接続</h3>
									<p class="muted small">Zulip のメールアドレスと API キーで接続すると、KNOTIA からチャンネルとトピックのメッセージを管理できます。</p>
									{#if zulipConnection?.needs_reconnect}
										<p class="banner error small">認証が必要です。再接続してください。</p>
									{/if}
									<button class="primary sm" onclick={() => void openSettings('links', 'chats')}>接続設定を開く</button>
								</div>
							{:else}
								<div class="dm-panel-search">
									<Icon name="search" size={15} />
									<input bind:value={zulipStreamSearch} placeholder="チャンネルを検索" aria-label="Zulip チャンネルを検索" />
									{#if zulipStreamSearch}<button class="link-btn" onclick={() => (zulipStreamSearch = '')} aria-label="検索をクリア">×</button>{/if}
								</div>
								{#if zulipConnection?.needs_reconnect}
									<button class="banner error small dm-reconnect-banner" onclick={() => void openSettings('links', 'chats')}>再接続が必要です — 設定を開く</button>
								{/if}
								<div class="dm-panel-list">
									{#if zulipStreamsLoading && zulipStreams.length === 0}
										<p class="dm-panel-empty">読み込み中…</p>
									{:else if zulipFilteredStreams.length === 0}
										<p class="dm-panel-empty">{zulipStreamSearch ? '一致するチャンネルはありません。' : 'Zulip のチャンネルはまだありません。'}</p>
									{/if}
									{#each zulipFilteredStreams as stream (stream.channel_id)}
										<button class="dm-conv-item {zulipSelectedStreamId === stream.channel_id ? 'active' : ''}" onclick={() => void selectZulipStream(stream)}>
											<span class="linoa-avatar zulip-avatar">#</span>
											<div class="dm-conv-main">
												<div class="dm-conv-top">
													<strong>{stream.name}</strong>
													{#if stream.visibility === 'private'}<Icon name="lock" size={12} />{/if}
												</div>
												<div class="dm-conv-preview"><span class="muted small">{stream.topic || '説明なし'}</span></div>
											</div>
											{#if chatChannelUnreadCount('zulip', stream.channel_id) > 0}
												<span class="dm-unread-badge">{chatChannelUnreadCount('zulip', stream.channel_id) > 99 ? '99+' : chatChannelUnreadCount('zulip', stream.channel_id)}</span>
											{/if}
										</button>
									{/each}
								</div>
								<div class="dm-panel-footer">
									<span class="muted small linoa-account">{zulipConnection?.external_display_name || zulipConnection?.external_handle || 'Zulip'}</span>
									<button class="link-btn small" onclick={() => void loadZulipWorkspace()} disabled={zulipStreamsLoading}>
										<Icon name="refresh" size={13} /> 更新
									</button>
								</div>
							{/if}
						</aside>
						<section class="dm-main-panel">
							{#if !zulipConnected}
								<div class="dm-empty-main">
									<div class="dm-empty-icon"><span class="dm-rail-glyph zulip large">Z</span></div>
									<h2>Zulip と連携</h2>
									<p>Zulip のメールアドレスと API キーで接続し、チャンネルとトピックの会話を KNOTIA から扱えます。</p>
									<button class="primary sm" onclick={() => void openSettings('links', 'chats')}>Zulip に接続する</button>
								</div>
							{:else if zulipSelectedStream}
								<header class="dm-thread-head">
									<button class="icon-btn dm-mobile-back" onclick={() => { zulipSelectedStreamId = null; stopZulipPolling(); }} title="チャンネル一覧へ" aria-label="チャンネル一覧へ">
										<Icon name="arrowLeft" size={18} />
									</button>
									<div class="dm-thread-title">
										<strong><span class="linoa-channel-hash">#</span> {zulipSelectedStream.name}</strong>
										<span class="muted small">{zulipSelectedStream.topic || zulipConnection?.server_url || 'Zulip'}</span>
									</div>
									<div class="spacer"></div>
									<button class="ghost sm" onclick={() => openZulipEditStream(zulipSelectedStream)}><Icon name="settings" size={14} /> 管理</button>
									<button class="icon-btn" onclick={() => void loadZulipMessages(true)} title="更新" aria-label="更新" disabled={zulipMessagesLoading}>
										<Icon name="refresh" size={16} />
									</button>
								</header>
								<div class="zulip-topic-bar" aria-label="トピック">
									<button class="chip mini {zulipSelectedTopic === '' ? 'active' : ''}" onclick={() => zulipFilterTopic('')}>すべてのトピック</button>
									{#each zulipTopics as topic (topic.name)}
										<button class="chip mini {zulipSelectedTopic === topic.name ? 'active' : ''}" onclick={() => zulipFilterTopic(topic.name)} title={topic.name}>{topic.name}</button>
									{/each}
								</div>
								{#if zulipWorkspaceError}
								<div class="banner error dm-main-banner">
									<span>{zulipWorkspaceError}</span>
									{#if failedChatSend && failedChatSend.provider === 'zulip' && failedChatSend.channelId === zulipSelectedStreamId && zulipSelectedStreamId}
										<button class="link-btn" style="margin-left: 8px" onclick={() => void retryFailedChatSend()} disabled={zulipSending || linoaSending}>再送</button>
									{/if}
								</div>
							{/if}
								{#if zulipWorkspaceNotice}<div class="banner info dm-main-banner">{zulipWorkspaceNotice}</div>{/if}
								<div class="dm-messages" bind:this={zulipMessagesEl}>
									{#if zulipMessagesLoading && zulipMessages.length === 0}
										<p class="empty">読み込み中…</p>
									{/if}
									{#if !zulipMessagesLoading && zulipMessages.length === 0}
										<p class="empty">まだメッセージはありません。トピックを入力して最初のメッセージを送ってみましょう。</p>
									{/if}
									{#each zulipMessages as msg (msg.id)}
										<div class="dm-message {zulipMessageIsMine(msg.actor) ? 'mine' : ''}">
											{#if !zulipMessageIsMine(msg.actor)}
												{@render avatar({ display_name: msg.authorName || msg.actor, avatar_url: undefined }, 'xs')}
											{/if}
											<div class="dm-bubble-wrap">
												<div class="dm-sender">
													{msg.authorName || msg.actor} <span class="muted tiny">{msg.actor}</span>
													{#if msg.topic}<span class="vis-tag zulip-topic-tag">#{msg.topic}</span>{/if}
												</div>
												<div class="dm-bubble"><div class="dm-content">{msg.content}</div></div>
												<div class="dm-meta">
													<span>{msg.createdAt ? new Date(msg.createdAt).toLocaleString('ja-JP') : ''}</span>
													{#if zulipMessageIsMine(msg.actor)}
														<button class="link-btn" onclick={() => void deleteZulipMessage(msg)} disabled={busy}>削除</button>
													{/if}
												</div>
											</div>
										</div>
									{/each}
								</div>
								<div class="dm-composer">
									<div class="dm-composer-row zulip-composer-row">
										<input class="zulip-topic-input" bind:value={zulipComposeTopic} maxlength="60" placeholder="トピック（例: general）" aria-label="送信先トピック" />
										<textarea
											bind:value={zulipMessageText}
											rows="1"
											maxlength="8000"
											placeholder="#{zulipSelectedStream.name} にメッセージを送信…（Enter で送信 / Shift+Enter で改行）"
											onkeydown={(e) => {
												if (e.key === 'Enter' && !e.shiftKey) {
													e.preventDefault();
													void sendZulipMessage();
												}
											}}></textarea>
										<button class="primary sm" onclick={() => void sendZulipMessage()} disabled={zulipSending || !zulipMessageText.trim()}>
											{zulipSending ? '送信中…' : '送信'}
										</button>
									</div>
									<p class="muted tiny">Zulip の #{zulipSelectedStream.name} チャンネル（トピック: {zulipComposeTopic.trim() || 'general'}）へ送信します（KNOTIA には保存されません）。</p>
								</div>
							{:else}
								{#if zulipWorkspaceError}
								<div class="banner error dm-main-banner">
									<span>{zulipWorkspaceError}</span>
									{#if failedChatSend && failedChatSend.provider === 'zulip' && failedChatSend.channelId === zulipSelectedStreamId && zulipSelectedStreamId}
										<button class="link-btn" style="margin-left: 8px" onclick={() => void retryFailedChatSend()} disabled={zulipSending || linoaSending}>再送</button>
									{/if}
								</div>
							{/if}
								{#if zulipWorkspaceNotice}<div class="banner info dm-main-banner">{zulipWorkspaceNotice}</div>{/if}
								<div class="dm-empty-main">
									<div class="dm-empty-icon"><span class="dm-rail-glyph zulip large">Z</span></div>
									<h2>新しいチャット（プレビュー）</h2>
									<p>{zulipStreams.length > 0 ? '左の一覧から Zulip チャンネルを選んでください。' : 'Zulip のチャンネルを作成して会話を始めましょう。'}</p>
									<button class="primary sm" onclick={openZulipCreateStream}><Icon name="plus" size={14} /> チャンネルを作成</button>
								</div>
							{/if}
						</section>
					{/if}
				</div>
								{:else if view === 'bookmarks'}
					<section class="list-page">
						<div class="section-bar" style="flex-wrap: wrap; gap: 8px">
							<span>保存した投稿</span>
							<span class="spacer"></span>
							<span>{bookmarkedPosts.length} / {bookmarkTotal} 件</span>
						</div>
						<div class="section-bar bookmark-folder-bar">
							<div class="chips">
								<button
									class="chip mini {bookmarkFolderFilter === null ? 'active' : ''}"
									onclick={() => selectBookmarkFolder(null)}>
									すべて ({bookmarkTotal})
								</button>
								<button
									class="chip mini {bookmarkFolderFilter === '' ? 'active' : ''}"
									onclick={() => selectBookmarkFolder('')}>
									未分類 ({bookmarkUnfiledCount})
								</button>
								{#each bookmarkFolders as folder (folder.name)}
									<button
										class="chip mini {bookmarkFolderFilter === folder.name ? 'active' : ''}"
										onclick={() => selectBookmarkFolder(folder.name)}>
										{folder.name} ({folder.count})
									</button>
								{/each}
							</div>
						</div>
						{#if bookmarksLoading && bookmarkedPosts.length === 0}
							<p class="empty">読み込み中…</p>
						{/if}
						{#each bookmarkedPosts as post (post.id)}
							<div class="bookmark-item">
								{@render postCard(post)}
								<div class="bookmark-folder-row">
									<span class="muted small">フォルダ</span>
									<select
										value={post.bookmark_folder || ''}
										aria-label="ブックマークのフォルダ"
										disabled={bookmarkFolderBusy}
										onchange={(e) => {
											const select = e.currentTarget;
											const value = select.value;
											if (value === '__new__') {
												select.value = post.bookmark_folder || '';
												void createBookmarkFolderAndMove(post);
											} else {
												void moveBookmarkToFolder(post, value);
											}
										}}>
										<option value="">未分類</option>
										{#if post.bookmark_folder && !bookmarkFolders.some((f) => f.name === post.bookmark_folder)}
											<option value={post.bookmark_folder}>{post.bookmark_folder}</option>
										{/if}
										{#each bookmarkFolders as folder (folder.name)}
											<option value={folder.name}>{folder.name}</option>
										{/each}
										<option value="__new__">＋ 新しいフォルダを作成…</option>
									</select>
								</div>
							</div>
						{/each}
						{#if !bookmarksLoading && bookmarkedPosts.length === 0}
							<p class="empty">
								{bookmarkFolderFilter === ''
									? '未分類のブックマークはありません。'
									: bookmarkFolderFilter
										? `フォルダ「${bookmarkFolderFilter}」にブックマークはありません。`
										: 'ブックマークした投稿はありません。'}
							</p>
						{/if}
					</section>
				{:else if view === 'crossposts'}
					<section class="list-page crossposts-page">
						<div class="section-bar">
							<span>クロスポスト</span>
							<span class="spacer"></span>
							<button class="ghost sm" onclick={loadCrossposts} disabled={crosspostsLoading}>
								{crosspostsLoading ? '読み込み中…' : '更新'}
							</button>
							<span>{crossposts.length} 件</span>
						</div>
						<p class="muted small" style="padding: 0 16px 8px">
							ホームの投稿画面から Nostr・Concrnt・Matrix へ投稿したクロスポストの一覧です。KNOTIA にネイティブ投稿を作らなかった単独クロスポストもここから削除できます（Nostr 個人鍵・Concrnt はブラウザー署名、Nostr ブリッジはサーバー署名、Matrix はブラウザーのアクセストークンを使用）。
						</p>
						{#if crosspostsLoading && crossposts.length === 0}
							<p class="empty">読み込み中…</p>
						{/if}
						{#each crossposts as cp (cp.id)}
							<div class="crosspost-row">
								<div class="crosspost-main">
									<div>
										<span class="proto-pill proto-{cp.protocol}">{crosspostLabel(cp)}</span>
										<strong class="crosspost-remote">{cp.remote_id}</strong>
									</div>
									<div class="muted small">
										{#if cp.target}宛先: {cp.target} · {/if}
										{#if cp.post_id}KNOTIA 投稿にリンク{/if}
										{cp.created_at ? ` · ${timeAgo(cp.created_at)}` : ''}
									</div>
								</div>
								{#if cp.post_id}
									<button class="ghost sm" onclick={() => void openCrosspostPost(cp)}>元の投稿</button>
								{/if}
								<button
									class="ghost sm"
									onclick={() => void deleteCrosspostEntry(cp)}
									disabled={crosspostBusyId === cp.id}>
									{crosspostBusyId === cp.id ? '削除中…' : '削除'}
								</button>
							</div>
						{/each}
						{#if !crosspostsLoading && crossposts.length === 0}
							<p class="empty">登録されたクロスポストはありません。</p>
						{/if}
					</section>
				{:else if view === 'lists'}
					<section class="list-page lists-page">
						{#if activeListId && activeList}
							<div class="section-bar" style="flex-wrap: wrap; gap: 8px">
								<button class="ghost sm" onclick={backToLists}>← リスト一覧</button>
								<strong>{activeList.title}</strong>
								<span class="muted small">{listMembers.length} 人</span>
								<span class="spacer"></span>
								<button class="ghost sm" onclick={() => openListEdit(activeList!)} disabled={busy}>編集</button>
								<button class="ghost sm" onclick={() => deleteList(activeList!)} disabled={busy}>削除</button>
							</div>
							{#if activeList.description}
								<p class="muted small lists-description">{activeList.description}</p>
							{/if}
							<div class="list-members">
								{#each listMembers as m (m.id)}
									<span class="list-member-chip">
										{@render avatar(m.author, 'xs', m.author.protocol)}
										<span>{m.author.display_name || m.author.handle || m.author.id}</span>
										<button
											class="link-btn"
											onclick={() => removeListMemberFromActive(m)}
											disabled={busy}
											aria-label="メンバーを削除">×</button>
									</span>
								{/each}
								{#if listMembers.length === 0}
									<span class="muted small">メンバーがいません。投稿のリストボタンから追加できます。</span>
								{/if}
							</div>
							{#if listTimelineLoading}
								<p class="empty">読み込み中…</p>
							{/if}
							{#each listPosts as post (post.id)}
								{@render postCard(post)}
							{/each}
							{#if !listTimelineLoading && listPosts.length === 0}
								<p class="empty">このリストのメンバーの投稿はまだありません。</p>
							{/if}
						{:else}
							<div class="section-bar">
								<span>リスト</span>
								<span class="spacer"></span>
								<button class="primary sm" onclick={openListCreate}>+ 新しいリスト</button>
							</div>
							{#if lists.length === 0 && !listsLoading}
								<p class="empty">リストはまだありません。アカウントをまとめた専用タイムラインを作れます。</p>
							{/if}
							{#each lists as l (l.id)}
								<button class="list-row" onclick={() => openList(l)}>
									<div class="list-row-main">
										<strong>{l.title}</strong>
										{#if l.description}<span class="muted small">{l.description}</span>{/if}
									</div>
									<span class="muted small">{l.member_count} 人</span>
								</button>
							{/each}
						{/if}
					</section>
				{:else if view === 'drafts'}
					<section class="list-page drafts-page">
					<div class="section-bar">
						<span>下書き・予約投稿</span>
						<span class="spacer"></span>
						<button class="ghost sm" onclick={loadDrafts} disabled={draftsLoading}>更新</button>
						<span>{drafts.length} 件</span>
					</div>
					{#if draftsLoading && drafts.length === 0}
						<p class="empty">読み込み中…</p>
					{/if}
					{#if !draftsLoading && drafts.length === 0}
						<p class="empty">下書きや予約投稿はありません。投稿ボタンから開く投稿画面の「下書き保存」「予約投稿」で作成できます。</p>
					{/if}
					{#each drafts as d (d.id)}
						<article class="draft-card">
							<div class="draft-head">
								<span class="vis-tag">
									{d.status === 'scheduled' ? '予約済み' : d.status === 'failed' ? '公開失敗' : '下書き'}
								</span>
								{#if d.scheduled_at}
									<span class="muted small">予約: {new Date(d.scheduled_at).toLocaleString('ja-JP')}</span>
								{/if}
								<span class="muted small">更新: {timeAgo(d.updated_at)}</span>
							</div>
							{#if d.content_warning}<div class="cw">CW: {d.content_warning}</div>{/if}
							{#if d.content}<p class="draft-content">{d.content}</p>{/if}
							{#if d.attachments && d.attachments.length > 0}
								<div class="muted small">添付: {d.attachments.length} 件</div>
							{/if}
							{#if d.poll}
								<div class="muted small">投票: {d.poll.options.join(' / ')}</div>
							{/if}
							{#if d.quoted_post_id}
								<div class="muted small">引用投稿あり</div>
							{/if}
							{#if d.error}
								<div class="delivery-reason">↳ {d.error}</div>
							{/if}
							<div class="composer-row">
								<span class="muted small">公開範囲: {d.visibility}</span>
								<div class="spacer"></div>
								<button class="primary sm" onclick={() => publishDraftNow(d)} disabled={busy}>
									{d.scheduled_at ? '今すぐ公開' : '公開'}
								</button>
								<button class="ghost sm" onclick={() => editDraft(d)} disabled={busy}>編集</button>
								<button class="ghost sm" onclick={() => removeDraft(d)} disabled={busy}>削除</button>
							</div>
						</article>
					{/each}
				</section>
			{:else if view === 'feedback'}
				<section class="list-page">
					{@render feedbackPanel()}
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
						<input
							bind:value={searchQuery}
							placeholder="投稿・ユーザー・タグを検索（演算子対応）"
							aria-label="検索" />
						<button class="primary sm" type="submit">検索</button>
					</form>
					<div class="search-filter-bar">
						<button
							class="ghost sm {searchFiltersOpen ? 'active' : ''}"
							type="button"
							onclick={() => (searchFiltersOpen = !searchFiltersOpen)}>
							<Icon name="sliders" size={14} /> 絞り込み{searchFilterCount() > 0 ? `（${searchFilterCount()}）` : ''}
						</button>
						{#if searchFilterCount() > 0}
							<span class="muted small">条件を適用中</span>
							<button class="link-btn" type="button" onclick={resetSearchFilters}>条件をクリア</button>
						{/if}
					</div>
					{#if searchFiltersOpen}
						<div class="search-filters-card">
							<div class="search-filter-grid">
								<label class="field">
									投稿者
									<input bind:value={searchFrom} placeholder="username または @user@domain" autocomplete="off" />
								</label>
								<label class="field">
									種類
									<select bind:value={searchHas}>
										<option value="">すべて</option>
										<option value="media">メディアあり</option>
										<option value="image">画像</option>
										<option value="video">動画</option>
										<option value="audio">音声</option>
										<option value="poll">投票</option>
										<option value="quote">引用</option>
										<option value="cw">CW あり</option>
									</select>
								</label>
								<label class="field">
									投稿タイプ
									<select bind:value={searchIs}>
										<option value="">すべて</option>
										<option value="original">オリジナル</option>
										<option value="reply">返信</option>
										<option value="quote">引用</option>
									</select>
								</label>
								<label class="field">
									プロトコル
									<select bind:value={searchProtocol}>
										<option value="">すべて</option>
										{#each ['knotia', 'activitypub', 'nostr', 'atproto', 'concrnt', 'matrix'] as proto}
											<option value={proto}>{protocolLabel(proto)}</option>
										{/each}
									</select>
								</label>
								<label class="field">
									開始日
									<input type="date" bind:value={searchSince} />
								</label>
								<label class="field">
									終了日
									<input type="date" bind:value={searchUntil} />
								</label>
								<label class="field">
									並び順
									<select bind:value={searchSort}>
										<option value="latest">新しい順</option>
										<option value="oldest">古い順</option>
									</select>
								</label>
							</div>
							<div class="composer-row">
								<span class="spacer"></span>
								<button class="ghost sm" type="button" onclick={resetSearchFilters}>条件をクリア</button>
								<button class="primary sm" type="button" onclick={() => void doSearch()} disabled={!searchQuery.trim()}>
									条件で検索
								</button>
							</div>
							<p class="muted small search-operator-hint">
								演算子も使えます:
								<code>from:user</code>
								<code>has:media</code>
								<code>has:image</code>
								<code>has:poll</code>
								<code>is:reply</code>
								<code>is:original</code>
								<code>since:2026-01-01</code>
								<code>until:2026-12-31</code>
								<code>protocol:nostr</code>
								<code>-除外語</code>
								<code>"フレーズ"</code>
							</p>
						</div>
					{/if}
					{#if savedSearches.length > 0 || searchQuery.trim()}
						<div class="saved-search-bar">
							{#if savedSearches.length > 0}
								<span class="muted small">保存した検索:</span>
								{#each savedSearches as s (s.id)}
									<span class="saved-search-chip">
										<button class="link-btn" onclick={() => applySavedSearch(s)}>{s.query}</button>
										<button
											class="link-btn"
											onclick={() => removeSavedSearch(s)}
											aria-label="{s.query} を削除">×</button>
									</span>
								{/each}
							{/if}
							{#if searchQuery.trim()}
								<button class="ghost sm" onclick={saveCurrentSearch}>この検索を保存</button>
							{/if}
						</div>
					{/if}
					{#if searchResults !== null}
						<div class="section-bar">
							<span>
								「{searchQuery}」の検索結果 — 投稿 {searchTotal} 件 / アカウント {searchAccounts.length} 件 / タグ {searchTags.length} 件
								{#if searchTotal > searchResults.length}（{searchResults.length} 件を表示）{/if}
							</span>
							<button class="ghost sm" onclick={clearSearch}>クリア</button>
						</div>
						<div class="search-result-tabs chips" role="tablist" aria-label="検索結果の種類">
							<button
								class="chip mini {searchResultTab === 'all' ? 'active' : ''}"
								role="tab"
								aria-selected={searchResultTab === 'all'}
								onclick={() => (searchResultTab = 'all')}>すべて</button>
							<button
								class="chip mini {searchResultTab === 'posts' ? 'active' : ''}"
								role="tab"
								aria-selected={searchResultTab === 'posts'}
								onclick={() => (searchResultTab = 'posts')}>投稿 {searchTotal}</button>
							<button
								class="chip mini {searchResultTab === 'accounts' ? 'active' : ''}"
								role="tab"
								aria-selected={searchResultTab === 'accounts'}
								onclick={() => (searchResultTab = 'accounts')}>アカウント {searchAccounts.length}</button>
							<button
								class="chip mini {searchResultTab === 'tags' ? 'active' : ''}"
								role="tab"
								aria-selected={searchResultTab === 'tags'}
								onclick={() => (searchResultTab = 'tags')}>タグ {searchTags.length}</button>
						</div>
						{#if (searchResultTab === 'all' || searchResultTab === 'tags') && searchTags.length > 0}
							<div class="settings-card" style="margin: 12px 16px 0">
								<h2>タグ</h2>
								<div class="chips">
									{#each searchTags as tag (tag.name)}
										<button class="chip mini" type="button" onclick={() => searchTag(tag.name)}>
											{tag.name} <span class="muted">{tag.count}</span>
										</button>
									{/each}
								</div>
							</div>
						{/if}
						{#if (searchResultTab === 'all' || searchResultTab === 'accounts') && searchAccounts.length > 0}
							<div class="settings-card" style="margin: 12px 16px 0">
								<h2>アカウント</h2>
								{#each searchAccounts as acc (acc.id)}
									<div class="admin-row">
										{@render avatar(acc, 'sm')}
										<div class="admin-row-main">
											<div><strong>{acc.display_name}</strong> <span class="muted small">{acc.handle}</span></div>
											<div class="muted small">投稿 {acc.stats?.posts ?? 0} · フォロワー {acc.stats?.followers ?? 0}</div>
										</div>
									</div>
								{/each}
							</div>
						{/if}
						{#if searchResultTab === 'all' || searchResultTab === 'posts'}
							{#each searchResults as post (post.id)}
								{@render postCard(post)}
							{/each}
							{#if searchResults.length === 0 && searchResultTab === 'posts'}
								<p class="empty">該当する投稿はありません。</p>
							{/if}
						{/if}
						{#if searchResultTab === 'accounts' && searchAccounts.length === 0}
							<p class="empty">該当するアカウントはありません。</p>
						{/if}
						{#if searchResultTab === 'tags' && searchTags.length === 0}
							<p class="empty">該当するタグはありません。</p>
						{/if}
						{#if searchResults.length === 0 && searchAccounts.length === 0 && searchTags.length === 0}
							<p class="empty">該当する結果はありません。</p>
						{/if}
					{:else}
						<p class="empty">キーワードを入力して検索してください。</p>
					{/if}
				</section>
			{:else if view === 'concrnt'}
				<section class="list-page">
					{#if concrntNotice}<div class="banner info">{concrntNotice}</div>{/if}
					{#if concrntTargetCommunity}
						<div class="settings-card concrnt-target-banner">
							<div class="composer-row">
								<span class="proto-pill proto-concrnt">現在の投稿先</span>
								<strong>{concrntTargetCommunity.name || concrntTargetCommunity.shortname || concrntTargetCommunity.uri}</strong>
								<span class="spacer"></span>
								<button class="ghost sm" type="button" onclick={clearConcrntTarget}>投稿先を解除</button>
							</div>
						</div>
					{/if}
					{#if !concrntSelected}
						<div class="settings-card">
							<h2><Icon name="hash" size={16} /> Concrnt コミュニティ</h2>
							<p class="muted small">
								接続中の Concrnt サーバーで公開されているコミュニティです。投稿は選んだコミュニティのタイムラインへ配信されます。
								プロトコル仕様: <a href="https://square.concrnt.net/protocol/" target="_blank" rel="noopener">Concrnt Protocol (CIP)</a>。
							</p>
							<div class="composer-row concrnt-search-row" style="margin-bottom: 10px; flex-wrap: wrap; gap: 8px">
								<input
									bind:value={concrntQuery}
									placeholder="コミュニティを検索（例: arrival lounge）"
									autocomplete="off" />
								{#if concrntQuery}
									<button class="ghost sm" type="button" onclick={() => (concrntQuery = '')}>クリア</button>
								{/if}
								<button class="ghost sm" onclick={() => void loadConcrntCommunities()} disabled={concrntLoading}>
									{concrntLoading ? '読み込み中…' : '更新'}
								</button>
								<span class="muted small">{concrntFilteredCommunities.length} / {concrntCommunities.length} 件</span>
							</div>
							{#if concrntLoading && concrntCommunities.length === 0}
								<p class="muted small">コミュニティを取得中…</p>
							{/if}
							<div class="concrnt-community-grid">
								{#each concrntFilteredCommunities as c (c.uri)}
									<div class="concrnt-community-card {concrntTargetURI === c.uri ? 'selected' : ''}">
										<button class="concrnt-community-open" type="button" onclick={() => void openConcrntCommunity(c)}>
											{#if c.banner}
												<img class="concrnt-community-banner" src={c.banner} alt="" loading="lazy" />
											{/if}
											<div class="concrnt-community-body">
												<div class="concrnt-community-title">
													{#if c.icon}
														<img class="concrnt-community-icon" src={c.icon} alt="" loading="lazy" />
													{/if}
													<strong>{c.name || c.shortname || c.uri}</strong>
													{#if concrntTargetURI === c.uri}<span class="vis-tag concrnt-selected-badge">投稿先</span>{/if}
												</div>
												{#if c.shortname}<div class="muted small">#{c.shortname}</div>{/if}
												{#if c.description}
													<div class="muted small" style="margin-top: 4px">{c.description}</div>
												{/if}
												<div class="muted small" style="margin-top: 6px">{c.server || ''}</div>
											</div>
										</button>
										<div class="concrnt-community-actions">
											{#if concrntTargetURI === c.uri}
												<span class="vis-tag">投稿先に設定済み</span>
											{:else}
												<button class="ghost sm" type="button" onclick={() => selectConcrntCommunity(c)}>
													投稿先にする
												</button>
											{/if}
											<span class="spacer"></span>
											<button class="ghost sm" type="button" onclick={() => void openConcrntCommunity(c)}>
												開く
											</button>
										</div>
									</div>
								{/each}
							</div>
							{#if !concrntLoading && concrntFilteredCommunities.length === 0}
								<p class="muted small">コミュニティが見つかりません。</p>
							{/if}
						</div>
					{:else}
						<div class="settings-card">
							<div class="composer-row">
								<button
									class="ghost sm"
									onclick={() => {
										concrntSelected = null;
										concrntPosts = [];
										concrntNotice = '';
									}}>
									← コミュニティ一覧
								</button>
								<span class="spacer"></span>
								<button
									class="ghost sm"
									onclick={() => concrntSelected && void openConcrntCommunity(concrntSelected)}
									disabled={concrntPostsLoading}>
									更新
								</button>
							</div>
							{#if concrntSelected.banner}
								<img
									src={concrntSelected.banner}
									alt=""
									style="width: 100%; max-height: 150px; object-fit: cover; border-radius: 10px; margin-top: 10px" />
							{/if}
							<h2 style="margin-top: 10px">
								{concrntSelected.name || concrntSelected.shortname || concrntSelected.uri}
							</h2>
							<p class="muted small">
								{#if concrntSelected.shortname} #{concrntSelected.shortname} · {/if}
								{concrntSelected.server || ''} · {concrntSelected.uri}
							</p>
							{#if concrntSelected.description}
								<p>{concrntSelected.description}</p>
							{/if}
							<div class="composer-row" style="margin-top: 10px; flex-wrap: wrap">
								{#if concrntTargetURI === concrntSelected.uri}
									<span class="vis-tag">投稿先に設定済み</span>
								{:else}
									<button
										class="primary sm"
										onclick={() => concrntSelected && selectConcrntCommunity(concrntSelected)}>
										このコミュニティを投稿先にする
									</button>
								{/if}
								<span class="spacer"></span>
								<button class="ghost sm" onclick={() => void switchView('home')}>
									ホームに戻って投稿
								</button>
							</div>
						</div>
						<div class="settings-card">
							<h2>Concrnt に投稿</h2>
							{#if !concrntReady}
								<p class="muted small">
									コミュニティへ投稿するには Concrnt の秘密鍵（secp256k1 64桁 hex）を設定する必要があります。
									秘密鍵はブラウザの localStorage にのみ保存され、KNOTIA サーバーには送信されません。
								</p>
								<button class="primary sm" onclick={() => void openSettings('links', 'concrnt')}>
									設定の「連携・Identity」で Concrnt キーを設定
								</button>
							{:else}
								<p class="muted small">
									投稿者 CCID: <code>{concrntIdentityCCID || '(計算中)'}</code>
									<button class="link-btn" onclick={() => void openSettings('links', 'concrnt')}>キーを変更</button>
								</p>
								<label class="field">
									「{concrntSelected.name || concrntSelected.shortname || 'コミュニティ'}」への投稿
									<textarea
										bind:value={concrntComposerText}
										rows="3"
										placeholder="コミュニティに投稿…"></textarea>
								</label>
								<div class="composer-row">
									<span class="spacer"></span>
									<button
										class="primary sm"
										onclick={submitConcrntPost}
										disabled={concrntPostBusy || !concrntComposerText.trim()}>
										{concrntPostBusy ? '署名・送信中…' : '投稿'}
									</button>
								</div>
							{/if}
						</div>
						{#if concrntPostsLoading}
							<p class="empty">コミュニティの投稿を読み込み中…</p>
						{/if}
						{#each concrntPosts as post (post.id)}
							{@render postCard(post)}
						{/each}
						{#if !concrntPostsLoading && concrntPosts.length === 0}
							<p class="empty">このコミュニティの投稿はまだ取り込まれていません。</p>
						{/if}
					{/if}
				</section>
			{:else if view === 'matrix'}
				<MatrixView
					session={matrixSession}
					targetRoom={matrixTargetRoom}
					onOpenSettings={() => void openSettings('links', 'matrix')}
					onSessionChange={(session) => {
						matrixSession = session;
						if (!session) matrixTargetRoom = null;
					}}
					onTargetChange={(target) => {
						matrixTargetRoom = target;
					}} />
			{:else if view === 'feeds'}
				<section class="list-page">
					<div class="settings-card">
						<h2><Icon name="globe" size={16} /> RSS / Atom フィード</h2>
						<p class="muted small">
							サイトの URL またはフィード URL を入力すると購読できます（RSS 2.0 / Atom 1.0、自動検出対応）。
							取得した投稿はタイムラインに取り込まれます。
						</p>
						<div class="composer-row" style="margin-bottom: 10px; flex-wrap: wrap">
							<button class="ghost sm" onclick={exportFeedsOPML} disabled={opmlBusy}>OPML エクスポート</button>
							<label class="ghost sm media-add">
								<input
									type="file"
									accept=".opml,.xml,text/x-opml,application/xml,text/xml"
									onchange={onImportOPML}
									disabled={opmlBusy} />
								{opmlBusy ? '処理中…' : 'OPML インポート'}
							</label>
							<span class="muted small">他の RSS リーダーと購読リストをやり取りできます</span>
						</div>
						<form
							class="token-form"
							onsubmit={(e) => {
								e.preventDefault();
								void addFeed();
							}}>
							<input
								bind:value={feedUrl}
								placeholder="https://example.com/feed.xml またはサイト URL"
								autocomplete="off" />
							<button class="primary sm" type="submit" disabled={feedBusy || !feedUrl.trim()}>
								{feedBusy ? '処理中…' : '購読'}
							</button>
						</form>
						{#each feeds as feed (feed.id)}
							<div class="feed-block">
								<div class="admin-row">
									<div class="admin-row-main">
										<div>
											<span class="proto-pill proto-{feed.protocol}">{protocolLabel(feed.protocol)}</span>
											<strong>{feed.title || feed.url}</strong>
											{#if feed.websub_active}
												<span class="vis-tag websub-badge" title={feed.hub_url ? `WebSub hub: ${feed.hub_url}` : 'WebSub'}>WebSub</span>
											{:else if feed.hub_url}
												<span class="vis-tag" title="WebSub の検証待ち / 失敗">WebSub 未確認</span>
											{/if}
											{#if feedFilterSummary(feed)}
												<span class="vis-tag" title={feedFilterSummary(feed)}>フィルタ</span>
											{/if}
										</div>
										<div class="muted small">
											{feed.url} · 最終取得: {feed.last_fetched_at ? timeAgo(feed.last_fetched_at) : '未取得'}
											{#if feed.websub_active} · リアルタイム更新受信中{/if}
										</div>
										{#if feedFilterSummary(feed)}
											<div class="muted small">フィルター: {feedFilterSummary(feed)}</div>
										{/if}
										{#if feed.last_status === 'error' && feed.last_error}
											<div class="delivery-reason">↳ {feed.last_error}</div>
										{/if}
									</div>
									<button class="ghost sm" onclick={() => openFeedFilter(feed)} disabled={feedBusy}>フィルタ</button>
									<button class="ghost sm" onclick={() => refreshFeed(feed)} disabled={feedBusy}>更新</button>
									<button class="ghost sm" onclick={() => deleteFeed(feed.id)} disabled={feedBusy}>削除</button>
								</div>
								{#if editingFeedId === feed.id}
									<div class="feed-filter-editor">
										<label class="field">
											含めるキーワード（カンマ区切り、いずれかを含む投稿のみ取り込み）
											<input bind:value={feedIncludeText} placeholder="例: go, rust" />
										</label>
										<label class="field">
											除外キーワード（カンマ区切り、含む投稿をスキップ）
											<input bind:value={feedExcludeText} placeholder="例: beta, sponsored" />
										</label>
										<label class="check-label">
											<input type="checkbox" bind:checked={feedRequireMedia} /> メディア添付のある投稿だけ取り込む
										</label>
										<div class="composer-row">
											<div class="spacer"></div>
											<button class="ghost sm" onclick={cancelFeedFilter} disabled={feedFilterBusy}>キャンセル</button>
											<button class="primary sm" onclick={() => saveFeedFilter(feed)} disabled={feedFilterBusy}>
												{feedFilterBusy ? '保存中…' : '保存'}
											</button>
										</div>
									</div>
								{/if}
							</div>
						{/each}
						{#if feeds.length === 0}
							<p class="muted small">購読中のフィードはまだありません。</p>
						{/if}
					</div>
					<div class="section-bar">
						<span>最新のフィード投稿</span>
						<span class="spacer"></span>
						<span>{feedPosts.length} 件</span>
					</div>
					{#each feedPosts as post (post.id)}
						{@render postCard(post)}
					{/each}
					{#if feedPosts.length === 0}
						<p class="empty">フィードの投稿はまだありません。</p>
					{/if}
				</section>
			{:else if view === 'thread'}
				<section class="list-page thread-page">
					{#if threadLoading}
						<p class="empty">スレッドを読み込み中…</p>
					{/if}
					{#if threadPost}
						{#each threadAncestors as ancestor (ancestor.id)}
							<div class="thread-ancestor">{@render postCard(ancestor)}</div>
						{/each}
						<div class="thread-focus">{@render postCard(threadPost)}</div>
						<div class="thread-replies">
							{#each threadReplies as reply (reply.post.id)}
								<div
									class="thread-reply"
									style="margin-left: {Math.min(reply.depth - 1, 4) * 14}px">
									{@render postCard(reply.post)}
								</div>
							{/each}
							{#if !threadLoading && threadReplies.length === 0}
								<p class="empty">返信はまだありません。</p>
							{/if}
						</div>
					{:else if !threadLoading}
						<p class="empty">投稿を読み込めませんでした。</p>
					{/if}
				</section>
			{:else if view === 'user'}
				<section class="list-page user-profile-page">
					{#if userProfile}
						<div class="profile-hero">
							<div class="profile-cover" style={userProfile.header_url ? `background-image: url(${JSON.stringify(userProfile.header_url)});` : ''}></div>
							<div class="profile-hero-body">
								{@render avatar({ display_name: userProfile.display_name || userProfile.handle, avatar_url: userProfile.avatar_url }, 'xl', userProfile.protocol)}
								<div class="profile-hero-name">
									<h2>{userProfile.display_name || userProfile.handle || userProfile.id}</h2>
									<span>{userProfile.handle || userProfile.id}</span>
								</div>
								{#if userProfile.moved_to_handle}
									<div class="banner info" style="margin: 8px 0">
										このアカウントは <strong>{userProfile.moved_to_handle}</strong> へ移行しました。
									</div>
								{/if}
								<div class="profile-user-actions">
									{#if userProfile.is_following}
										<button class="ghost sm" onclick={toggleUserFollow} disabled={busy}>フォロー解除</button>
									{:else}
										<button class="primary sm" onclick={toggleUserFollow} disabled={busy}>フォロー</button>
									{/if}
									{#if !userProfile.is_remote && userProfile.local_account_id && userProfile.local_account_id !== me.id}
										<button class="ghost sm" onclick={startDMWithUser} disabled={busy}>メッセージ</button>
									{/if}
								</div>
								{#if userProfile.bio}<p class="bio">{userProfile.bio}</p>{/if}
								{#if userProfile.links?.length}
									<div class="profile-links" aria-label="プロフィールリンク">
										{#each userProfile.links as link (link.url)}
											<a class="profile-link" href={link.url} target="_blank" rel="noopener noreferrer nofollow">
												<Icon name="link" size={14} />
												<span class="profile-link-label">{link.label}</span>
												<span class="profile-link-host">{profileLinkHost(link.url)}</span>
											</a>
										{/each}
									</div>
								{/if}
								{#if userProfile.stats}
									<div class="profile-stats">
										<div><strong>{userProfile.stats.posts}</strong><span>投稿</span></div>
										<div><strong>{userProfile.stats.following}</strong><span>フォロー中</span></div>
										<div><strong>{userProfile.stats.followers}</strong><span>フォロワー</span></div>
									</div>
								{/if}
								<div class="profile-badges">
									<span class="badge proto-{userProfile.protocol || 'knotia'}">
										{protocolLabel(userProfile.protocol || 'knotia')}
									</span>
									{#if userProfile.is_remote}<span class="vis-tag">リモート</span>{/if}
								</div>
							</div>
						</div>
					{/if}
					<div class="profile-tabs" role="tablist" aria-label="プロフィール表示">
						<button
							class="profile-tab {userProfileTab === 'posts' ? 'active' : ''}"
							role="tab"
							aria-selected={userProfileTab === 'posts'}
							onclick={() => (userProfileTab = 'posts')}>
							投稿 {userProfilePosts.length}
						</button>
						<button
							class="profile-tab {userProfileTab === 'media' ? 'active' : ''}"
							role="tab"
							aria-selected={userProfileTab === 'media'}
							onclick={() => (userProfileTab = 'media')}>
							メディア {userProfileMedia.length}
						</button>
					</div>
					{#if userProfileTab === 'posts'}
						{#if userProfileLoading}
							<p class="empty">読み込み中…</p>
						{/if}
						{#each userProfilePosts as post (post.id)}
							{@render postCard(post)}
						{/each}
						{#if !userProfileLoading && userProfilePosts.length === 0}
							<p class="empty">まだ投稿がありません。</p>
						{/if}
					{:else}
						<section class="profile-media-section">
							{#if userProfileMedia.length === 0}
								<p class="empty">メディア付きの投稿はまだありません。</p>
							{/if}
							<div class="profile-media-grid">
								{#each userProfileMedia as item, index (item.url + ':' + index)}
									<button
										class="profile-media-cell"
										type="button"
										onclick={() => openLightbox(userProfileMedia, index)}
										title="拡大表示"
										aria-label="拡大表示">
										{#if item.media_type?.startsWith('video/')}
											<video src={item.url} muted preload="metadata"></video>
											<span class="media-play-badge">▶</span>
										{:else}
											<img src={item.url} alt={item.description ?? ''} loading="lazy" />
										{/if}
									</button>
								{/each}
							</div>
						</section>
					{/if}
				</section>
			{:else if view === 'profile'}
				<section class="profile-hero">
					<div class="profile-cover" style={me.header_url ? `background-image: url(${JSON.stringify(me.header_url)});` : ''}></div>
					<div class="profile-hero-body">
						{@render avatar(me, 'xl')}
						<div class="profile-hero-name">
							<h2>{me.display_name}</h2>
							<span>{me.handle}</span>
						</div>
						{#if me.moved_to_handle}
							<div class="banner info" style="margin: 8px 0">
								このアカウントは <strong>{me.moved_to_handle}</strong> へ移行しました。新規投稿などは移行先アカウントで行ってください。
							</div>
						{:else}
							<div class="profile-action-buttons">
								<button class="ghost sm" onclick={() => openSettings('profile')}>プロフィールを編集</button>
								<button class="ghost sm" onclick={() => void shareProfile()}>
									<Icon name="share" size={15} /> 共有
								</button>
								<button class="ghost sm" onclick={() => void openProfileQr()}>
									<Icon name="grid" size={15} /> QR
								</button>
							</div>
						{/if}
						{#if me.bio}<p class="bio">{me.bio}</p>{/if}
						{#if me.links?.length}
							<div class="profile-links" aria-label="プロフィールリンク">
								{#each me.links as link (link.url)}
									<a class="profile-link" href={link.url} target="_blank" rel="noopener noreferrer nofollow">
										<Icon name="link" size={14} />
										<span class="profile-link-label">{link.label}</span>
										<span class="profile-link-host">{profileLinkHost(link.url)}</span>
									</a>
								{/each}
							</div>
						{/if}
						<div class="profile-stats">
							<div><strong>{me.stats?.posts ?? 0}</strong><span>投稿</span></div>
							<button class="profile-stat-btn" onclick={() => openFollowList('following')}>
								<strong>{me.stats?.following ?? 0}</strong><span>フォロー中</span>
							</button>
							<button class="profile-stat-btn" onclick={() => openFollowList('followers')}>
								<strong>{me.stats?.followers ?? 0}</strong><span>フォロワー</span>
							</button>
						</div>
						<div class="profile-badges">
							<span class="badge proto-knotia">KNOTIA</span>
							<span class="vis-tag">{isAdminRole(me.role) ? roleLabel(me.role) : 'Native'}</span>
						</div>
					</div>
				</section>
				<div class="profile-tabs" role="tablist" aria-label="プロフィール表示">
					<button
						class="profile-tab {profileTab === 'posts' ? 'active' : ''}"
						role="tab"
						aria-selected={profileTab === 'posts'}
						onclick={() => (profileTab = 'posts')}>
						投稿
					</button>
					<button
						class="profile-tab {profileTab === 'media' ? 'active' : ''}"
						role="tab"
						aria-selected={profileTab === 'media'}
						onclick={() => (profileTab = 'media')}>
						メディア
						{#if profileMedia.length > 0}<span class="tab-count">{profileMedia.length}</span>{/if}
					</button>
				</div>
				{#if profileTab === 'posts'}
					<section class="timeline">
						{#each profileDisplayPosts as post (post.id)}
							{@render postCard(post)}
						{/each}
						{#if profilePosts.length === 0}
							<p class="empty">まだ投稿がありません。</p>
						{/if}
					</section>
				{:else}
					<section class="profile-media-section">
						{#if profileMedia.length === 0}
							<p class="empty">メディア付きの投稿はまだありません。</p>
						{/if}
						<div class="profile-media-grid">
							{#each profileMedia as item, index (item.url + ':' + index)}
								<button
									class="profile-media-cell"
									type="button"
									onclick={() => openLightbox(profileMedia, index)}
									title="拡大表示"
									aria-label="拡大表示">
									{#if item.media_type?.startsWith('video/')}
										<video src={item.url} muted preload="metadata"></video>
										<span class="media-play-badge">▶</span>
									{:else}
										<img src={item.url} alt={item.description ?? ''} loading="lazy" />
									{/if}
								</button>
							{/each}
						</div>
					</section>
				{/if}
			{:else if view === 'updates'}
				<section class="list-page updates-page">
					{#if updatesError}<div class="banner error" role="alert">{updatesError}</div>{/if}
					{#if updateDetailVersion}
						{#if updateDetail}
							<article class="update-detail">
								<div class="update-detail-head">
									<span class="update-detail-kicker">KNOTIA</span>
									<h2>KNOTIA {updateDetail.version}</h2>
									<div class="muted small">{formatUpdateDate(updateDetail.released_at)}</div>
									<h3>{updateDetail.title}</h3>
									{#if updateDetail.summary}<p class="update-summary">{updateDetail.summary}</p>{/if}
								</div>
								{#each updateDetail.sections as section (section.title)}
									<div class="update-section">
										<h4>{section.title}</h4>
										<ul>
											{#each section.items as item}
												<li>{item}</li>
											{/each}
										</ul>
									</div>
								{/each}
								<div class="update-detail-footer">
									<button class="ghost sm" onclick={showUpdatesList}>← 更新履歴に戻る</button>
								</div>
							</article>
						{:else if updatesLoading}
							<p class="empty">読み込み中…</p>
						{:else}
							<div class="update-missing">
								<p class="empty">バージョン {updateDetailVersion} の更新情報は見つかりません。</p>
								<button class="ghost sm" onclick={showUpdatesList}>← 更新履歴に戻る</button>
							</div>
						{/if}
					{:else if updatesLoading && updates.length === 0}
						<p class="empty">読み込み中…</p>
					{:else if updates.length === 0}
						<p class="empty">更新履歴はまだありません。</p>
					{:else}
						<div class="updates-list">
							{#each updates as rel (rel.version)}
								<article class="update-row {expandedUpdates.includes(rel.version) ? 'open' : ''}">
									<div class="update-head">
										<button
											class="update-toggle"
											onclick={() => toggleUpdate(rel.version)}
											aria-expanded={expandedUpdates.includes(rel.version)}>
											<span class="update-chevron">
												<Icon
													name={expandedUpdates.includes(rel.version) ? 'chevronDown' : 'chevronRight'}
													size={16} />
											</span>
											<span class="update-version">KNOTIA {rel.version}</span>
											<span class="update-date">· {formatUpdateDate(rel.released_at)}</span>
										</button>
										<a
											class="icon-btn update-link"
											href="/updates/{rel.version}"
											title="専用ページを開く"
											aria-label="{rel.version} の専用ページ"
											onclick={(e) => {
												e.preventDefault();
												openUpdateDetail(rel.version);
											}}>
											<Icon name="link" size={16} />
										</a>
									</div>
									{#if expandedUpdates.includes(rel.version)}
										<div class="update-body">
											{#if rel.title}<h3>{rel.title}</h3>{/if}
											{#if rel.summary}<p class="update-summary">{rel.summary}</p>{/if}
											{#each rel.sections as section (section.title)}
												<div class="update-section">
													<h4>{section.title}</h4>
													<ul>
														{#each section.items as item}
															<li>{item}</li>
														{/each}
													</ul>
												</div>
											{/each}
										</div>
									{/if}
								</article>
							{/each}
						</div>
					{/if}
				</section>
			{/if}
			</main>

		<aside class="rightbar">
			<section class="card profile-mini">
				<div class="profile-cover small"></div>
				<div class="profile-mini-body">
					{@render avatar(me, 'lg')}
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
						{@render avatar(n.actor, 'xs', n.actor.protocol)}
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

			<section class="card notice-card">
				<div class="card-title"><span><Icon name="history" size={15} /> お知らせ</span></div>
				{#if latestUpdate}
					<div class="notice-version">KNOTIA {latestUpdate.version}</div>
					<p class="notice-title">{latestUpdate.title}</p>
				{/if}
				<p class="muted small">最新のアップデート情報を確認できます。</p>
				<button class="ghost sm full" onclick={() => openUpdates()}>更新履歴</button>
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
				KNOTIA v{currentVersion} · AGPL-3.0<br />
				<button class="link-btn" onclick={() => openUpdates()}>更新履歴</button> ·
				<button class="link-btn" onclick={() => switchView('settings')}>設定</button> ·
				<a class="link-btn" href="/feed.xml">RSS</a> ·
				<a class="link-btn" href="/atom.xml">Atom</a> ·
				<a class="link-btn" href="/api/docs" target="_blank" rel="noopener">API</a><br />
				<span>{apiBaseLabel()}</span>
			</div>
		</aside>
		{#if mobileMenuOpen}
			<div class="mobile-drawer-backdrop" role="presentation" onclick={() => (mobileMenuOpen = false)}></div>
			<div class="mobile-drawer" role="dialog" aria-modal="true" aria-label="メニュー">
				<div class="mobile-drawer-head">
					<div class="nav-brand" style="padding: 0">
						<div class="logo"><img src="/logo.png" alt="" /></div>
						<span>KNOTIA</span>
					</div>
					<button class="icon-btn" onclick={() => (mobileMenuOpen = false)} aria-label="閉じる" title="閉じる">
						<Icon name="close" size={18} />
					</button>
				</div>
				<div class="mobile-drawer-scroll">
					<div class="mobile-drawer-label">メニュー</div>
					{#each mobileDrawerNavItems as item (item.id)}
						<button class="mobile-drawer-item" onclick={() => openNavItem(item.id)}>
							{@render navIcon(item, 18)}<span>{item.label}</span>
							{#if navItemBadge(item.id) > 0}<span class="nav-badge">{navItemBadge(item.id)}</span>{/if}
						</button>
					{/each}
					<div class="mobile-drawer-label">アカウント</div>
					<button
						class="mobile-drawer-item"
						onclick={() => {
							mobileMenuOpen = false;
							void openSettings();
						}}>
						<Icon name="settings" size={18} /><span>設定</span>
					</button>
					{#if isAdminRole(me.role)}
						<button
							class="mobile-drawer-item"
							onclick={() => {
								mobileMenuOpen = false;
								void openAdmin();
							}}>
							<Icon name="shield" size={18} /><span>管理</span>
						</button>
					{/if}
					{#if installPrompt}
						<button class="mobile-drawer-item" onclick={() => void installPwa()}>
							<Icon name="download" size={18} /><span>アプリとして追加</span>
						</button>
					{/if}
				</div>
				<div class="mobile-drawer-footer">
					<button
						class="primary mobile-drawer-compose"
						onclick={() => {
							mobileMenuOpen = false;
							focusComposer();
						}}>
						<Icon name="pen" size={17} /> 投稿する
					</button>
					<div class="mobile-drawer-account">
						{@render avatar(me, 'sm')}
						<div class="nav-account-text">
							<strong>{me.display_name}</strong>
							<span>{me.handle}</span>
						</div>
						<button class="icon-btn" onclick={logout} title="ログアウト" aria-label="ログアウト">
							<Icon name="logout" size={18} />
						</button>
					</div>
				</div>
			</div>
		{/if}
		{#if !settingsOpen && !adminOpen && !composerOpen}
			<button class="mobile-fab" onclick={focusComposer} aria-label="投稿" title="投稿">
				<Icon name="pen" size={20} />
			</button>
		{/if}
	</div>
	{#if adminReauthOpen}
		<div
			class="modal-backdrop"
			role="presentation"
			onclick={(e) => {
				if (e.target === e.currentTarget) closeAdminReauth(false);
			}}>
			<div
				class="modal-card"
				role="dialog"
				aria-modal="true"
				aria-label="管理者パスワードで再認証">
				<h2>管理者パスワードで再認証</h2>
				<p class="muted small">
					この操作はインスタンスに大きな影響を与えるため、続行するには管理者アカウントのパスワードを入力してください。
					再認証は15分間有効です。
				</p>
				{#if adminReauthError}
					<div class="muted small" style="color: var(--err)">{adminReauthError}</div>
				{/if}
				<label class="field">
					パスワード
					<input
						type="password"
						bind:value={adminReauthPassword}
						autocomplete="current-password"
						onkeydown={(e) => {
							if (e.key === 'Enter') {
								e.preventDefault();
								void submitAdminReauth();
							}
						}} />
				</label>
				<div class="composer-row">
					<div class="spacer"></div>
					<button class="ghost sm" type="button" onclick={() => closeAdminReauth(false)} disabled={adminReauthBusy}>
						キャンセル
					</button>
					<button
						class="primary sm"
						type="button"
						onclick={() => void submitAdminReauth()}
						disabled={adminReauthBusy || !adminReauthPassword}>
						{adminReauthBusy ? '確認中…' : '認証して続行'}
					</button>
				</div>
			</div>
		</div>
	{/if}
	{#if profileQrOpen}
		<div
			class="modal-backdrop"
			role="presentation"
			onclick={(e) => {
				if (e.target === e.currentTarget) profileQrOpen = false;
			}}>
			<div class="modal-card qr-modal" role="dialog" aria-modal="true" aria-label="プロフィール QR 共有">
				<div class="composer-row">
					<h2 style="margin: 0">プロフィールを共有</h2>
					<span class="spacer"></span>
					<button class="icon-btn" onclick={() => (profileQrOpen = false)} aria-label="閉じる" title="閉じる">
						<Icon name="close" size={18} />
					</button>
				</div>
				{#if profileQrBusy}
					<p class="muted small">QR コードを生成中…</p>
				{/if}
				{#if profileQrDataUrl}
					<img class="qr-image" src={profileQrDataUrl} alt="プロフィール QR コード" width="280" height="280" />
				{/if}
				<p class="muted small qr-url">{profileShareURL()}</p>
				<div class="composer-row">
					<button class="ghost sm" type="button" onclick={() => void copyProfileShareLink()}>
						{profileQrCopied ? 'コピーしました' : 'リンクをコピー'}
					</button>
					<span class="spacer"></span>
					<button class="primary sm" type="button" onclick={() => (profileQrOpen = false)}>閉じる</button>
				</div>
			</div>
		</div>
	{/if}
	{#if onboardingOpen}
		<div class="modal-backdrop onboarding-backdrop" role="presentation">
			<div class="modal-card onboarding-modal" role="dialog" aria-modal="true" aria-label="KNOTIA へようこそ">
				<div class="onboarding-head">
					<span class="window-kicker">WELCOME TO KNOTIA</span>
					<h2>Beyond Protocol Boundaries.</h2>
					<span class="muted small">ステップ {onboardingStep + 1} / 3</span>
				</div>
				{#if onboardingStep === 0}
					<p class="muted small">
						KNOTIA は独自の SNS ネットワークと、ActivityPub・Nostr・AT Protocol・Concrnt・Matrix を
						ひとつのタイムラインで扱える分散型プラットフォームです。よく使う投稿先を選んでください（あとで変更できます）。
					</p>
					<div class="chips" style="margin: 8px 0">
						{#each VIEW_PROTOCOLS as proto (proto.value)}
							<button
								class="chip mini {onboardingProtocols.includes(proto.value) ? 'active' : ''}"
								type="button"
								onclick={() => toggleOnboardingProtocol(proto.value)}>
								{proto.label}
							</button>
						{/each}
					</div>
					<div class="composer-row">
						<span class="spacer"></span>
						<button class="primary sm" type="button" onclick={() => (onboardingStep = 1)}>次へ</button>
					</div>
				{:else if onboardingStep === 1}
					<p class="muted small">フォローするとタイムラインがにぎやかになります。おすすめアカウントをフォローしましょう。</p>
					{#if onboardingAccounts.length === 0}
						<p class="muted small">おすすめできるアカウントはまだありません。</p>
					{/if}
					<div class="onboarding-accounts">
						{#each onboardingAccounts as acct (acct.id)}
							<div class="admin-row">
								{@render avatar(acct, 'sm')}
								<div class="admin-row-main">
									<strong>{acct.display_name || acct.username}</strong>
									<div class="muted small">{acct.handle}</div>
								</div>
								<button
									class="ghost sm {onboardingFollowing.includes(acct.id) ? 'active' : ''}"
									type="button"
									onclick={() => void toggleOnboardingFollow(acct)}
									disabled={onboardingBusy}>
									{onboardingFollowing.includes(acct.id) ? 'フォロー中' : 'フォロー'}
								</button>
							</div>
						{/each}
					</div>
					<div class="composer-row">
						<button class="ghost sm" type="button" onclick={() => (onboardingStep = 0)}>戻る</button>
						<span class="spacer"></span>
						<button class="primary sm" type="button" onclick={() => (onboardingStep = 2)}>次へ</button>
					</div>
				{:else}
					<p class="muted small">
						外部サービスの連携設定は任意です。スキップしても KNOTIA の機能はそのまま使えます。
					</p>
					<div class="onboarding-links">
						<button class="ghost sm" type="button" onclick={() => { finishOnboarding(); void openSettings('links', 'nostr'); }}>Nostr を設定</button>
						<button class="ghost sm" type="button" onclick={() => { finishOnboarding(); void openSettings('links', 'atproto'); }}>AT Protocol を設定</button>
						<button class="ghost sm" type="button" onclick={() => { finishOnboarding(); void openSettings('links', 'concrnt'); }}>Concrnt を設定</button>
						<button class="ghost sm" type="button" onclick={() => { finishOnboarding(); void openSettings('links', 'matrix'); }}>Matrix を設定</button>
					</div>
					<div class="composer-row">
						<button class="ghost sm" type="button" onclick={() => (onboardingStep = 1)}>戻る</button>
						<span class="spacer"></span>
						<button class="primary sm" type="button" onclick={finishOnboarding}>はじめる</button>
					</div>
				{/if}
			</div>
		</div>
	{/if}
	{#if lightbox}
		<div
			class="lightbox-backdrop"
			role="presentation"
			onclick={(e) => {
				if (e.target === e.currentTarget) closeLightbox();
			}}>
			<div class="lightbox-viewer" role="dialog" aria-modal="true" aria-label="メディアビューア">
				<div class="lightbox-top">
					<span class="lightbox-counter">{lightbox.index + 1} / {lightbox.items.length}</span>
					<span class="lightbox-zoom-controls">
						<button class="icon-btn" type="button" onclick={() => zoomLightbox(-0.25)} title="縮小" aria-label="縮小">−</button>
						<button
							class="lightbox-zoom-label"
							type="button"
							onclick={() => setLightboxZoom(1)}
							title="100% に戻す">
							{Math.round(lightboxZoom * 100)}%
						</button>
						<button class="icon-btn" type="button" onclick={() => zoomLightbox(0.25)} title="拡大" aria-label="拡大">＋</button>
					</span>
					<span class="spacer"></span>
					{#if lightbox.items[lightbox.index].description}
						<span class="lightbox-top-desc">{lightbox.items[lightbox.index].description}</span>
					{/if}
					<a
						class="icon-btn"
						href={lightbox.items[lightbox.index].url}
						target="_blank"
						rel="noreferrer"
						download
						title="ダウンロード"
						aria-label="ダウンロード">
						<Icon name="download" size={18} />
					</a>
					<button class="icon-btn" onclick={closeLightbox} title="閉じる" aria-label="閉じる">
						<Icon name="close" size={20} />
					</button>
				</div>
				<div
					class="lightbox-stage"
					role="application"
					aria-label="メディア表示（拡大・移動）"
					onwheel={handleLightboxWheel}
					ondblclick={toggleLightboxZoom}
					ontouchstart={onLightboxTouchStart}
					ontouchmove={onLightboxTouchMove}
					ontouchend={onLightboxTouchEnd}
					ontouchcancel={onLightboxTouchCancel}>
					{#if lightbox.items.length > 1}
						<button class="lightbox-nav prev" type="button" onclick={() => stepLightbox(-1)} aria-label="前へ" title="前へ">
							<Icon name="chevronRight" size={26} />
						</button>
					{/if}
					{#if lightbox.items[lightbox.index].media_type?.startsWith('video/')}
						<!-- svelte-ignore a11y_media_has_caption -->
						<video
							src={lightbox.items[lightbox.index].url}
							controls
							style={lightboxZoom > 1 ? `transform: scale(${lightboxZoom});` : ''}></video>
					{:else if lightbox.items[lightbox.index].media_type?.startsWith('audio/')}
						<audio src={lightbox.items[lightbox.index].url} controls></audio>
					{:else}
						<img
							class="lightbox-image {lightboxZoom > 1 ? 'zoomed' : ''}"
							src={lightbox.items[lightbox.index].url}
							alt={lightbox.items[lightbox.index].description ?? ''}
							style={lightboxZoom > 1 ? `transform: scale(${lightboxZoom});` : ''} />
					{/if}
					{#if lightbox.items.length > 1}
						<button class="lightbox-nav next" type="button" onclick={() => stepLightbox(1)} aria-label="次へ" title="次へ">
							<Icon name="chevronRight" size={26} />
						</button>
					{/if}
				</div>
				{#if lightbox.items[lightbox.index].description}
					<div class="lightbox-caption">{lightbox.items[lightbox.index].description}</div>
				{/if}
				<div class="lightbox-help muted tiny">
					ピンチ／ホイール／ダブルクリックで拡大、スワイプで移動・下方向で閉じる
				</div>
			</div>
		</div>
	{/if}
	{#if composerOpen}
		<div
			class="modal-backdrop composer-backdrop"
			role="presentation"
			onclick={(e) => {
				if (e.target === e.currentTarget) closeComposer();
			}}>
			<div
				class="modal-card composer-modal {composerDragOver ? 'dragging' : ''}"
				role="dialog"
				tabindex="-1"
				aria-modal="true"
				aria-label="投稿"
				ondragover={onComposerDragOver}
				ondragleave={onComposerDragLeave}
				ondrop={onComposerDrop}>
				{#if composerDragOver}
					<div class="composer-drop-overlay">ここにドロップしてメディアを追加</div>
				{/if}
				<div class="composer-modal-head">
					<h2>投稿</h2>
					<button class="icon-btn" onclick={closeComposer} aria-label="閉じる" title="閉じる">
						<Icon name="close" size={18} />
					</button>
				</div>
				<section class="composer-card">
					<div class="composer-top">
						{@render avatar(me, 'sm')}
						<textarea
							bind:this={composerEl}
							bind:value={composerText}
							rows="2"
							placeholder="いまどうしてる？"
							onpaste={onComposerPaste}>
						</textarea>
					</div>
					{#if composerCwEnabled}
						<div class="cw-editor">
							<input
								bind:value={composerContentWarning}
								maxlength="300"
								placeholder="コンテンツ警告（例: ネタバレ、センシティブな内容）"
								aria-label="コンテンツ警告" />
							<span class="muted tiny">CW は KNOTIA と ActivityPub に反映されます（他のプロトコルは未対応）</span>
						</div>
					{/if}
					{#if composerEmojiOpen}
						<div class="composer-emoji-panel">
							<div class="composer-emoji-tabs">
								{#each composerEmojiTabs as group (group.id)}
									<button
										class="chip mini {composerEmojiGroup === group.id ? 'active' : ''}"
										type="button"
										onclick={() => (composerEmojiGroup = group.id)}>
										{group.label}
									</button>
								{/each}
							</div>
							{#if composerEmojiGroup === 'custom'}
								{#if allCustomEmojis.length === 0}
									<p class="muted small">
										カスタム絵文字がありません。管理コンソールの「カスタム絵文字」または設定 → プロフィール → 外観 から追加できます。
									</p>
								{:else}
									<div class="composer-emoji-search-row">
										<input
											class="composer-emoji-search"
											bind:value={composerCustomQuery}
											placeholder="カスタム絵文字を検索（shortcode・カテゴリ）"
											aria-label="カスタム絵文字を検索"
											autocomplete="off" />
										<span class="muted tiny">{composerCustomEmojis.length} 件</span>
									</div>
									{#if composerCustomCategories.length > 1}
										<div class="composer-emoji-tabs composer-emoji-custom-cats">
											{#each composerCustomCategories as cat (cat.id)}
												<button
													class="chip mini {composerCustomCategory === cat.id ? 'active' : ''}"
													type="button"
													onclick={() => (composerCustomCategory = cat.id)}>
													{cat.label}
												</button>
											{/each}
										</div>
									{/if}
									{#if composerCustomEmojis.length === 0}
										<p class="muted small">一致するカスタム絵文字がありません。</p>
									{/if}
									<div class="composer-emoji-grid">
										{#each composerCustomEmojis as custom (custom.shortcode)}
											<button
												class="emoji-choice emoji-custom"
												type="button"
												title=":{custom.shortcode}:"
												onclick={() => insertCustomEmoji(custom.shortcode)}>
												<img src={custom.url} alt=":{custom.shortcode}:" loading="lazy" />
											</button>
										{/each}
									</div>
								{/if}
							{:else}
								<div class="composer-emoji-grid">
									{#each composerEmojiList as emoji}
										<button class="emoji-choice" type="button" onclick={() => insertComposerEmoji(emoji)}>
											{emoji}
										</button>
									{/each}
								</div>
							{/if}
						</div>
					{/if}
					{#if composerPreviewOpen}
						<div class="composer-preview">
							<div class="muted tiny">プレビュー（Markdown / MFM）</div>
							{#if composerText.trim()}
								<div class="preview-body">{@html renderComposerPreview(composerText)}</div>
							{:else}
								<p class="muted small">内容を入力するとプレビューが表示されます。</p>
							{/if}
						</div>
					{/if}
					{#if quotedPost}
						<div class="quote-preview">
							<div class="quote-head">
								<strong>{quotedPost.author.display_name || quotedPost.author.handle || quotedPost.author.id}</strong>
								<span class="post-handle">{quotedPost.author.handle || ''}</span>
							</div>
							{#if quotedPost.content}
								<p class="quote-content">{@html renderEmojiContent(quotedPost.content, quotedPost.emoji_urls)}</p>
							{/if}
							<button class="ghost sm" type="button" onclick={() => (quotedPost = null)}>引用を解除</button>
						</div>
					{/if}
					{#if composerPollEnabled}
						<div class="poll-editor">
							{#each composerPollOptions as _, i}
								<div class="poll-editor-row">
									<input
										value={composerPollOptions[i]}
										maxlength="80"
										placeholder={`選択肢 ${i + 1}`}
										oninput={(e) => setPollOption(i, (e.currentTarget as HTMLInputElement).value)} />
									{#if composerPollOptions.length > 2}
										<button
											class="ghost sm"
											type="button"
											onclick={() => removePollOption(i)}
											aria-label="選択肢を削除"
											title="選択肢を削除">
											×
										</button>
									{/if}
								</div>
							{/each}
							{#if composerPollOptions.length < 4}
								<button class="ghost sm" type="button" onclick={addPollOption}>+ 選択肢を追加</button>
							{/if}
							<div class="composer-row">
								<label class="check-label">
									<input type="checkbox" bind:checked={composerPollMultiple} /> 複数選択を許可
								</label>
								<label class="vis">
									期間
									<select bind:value={composerPollDuration}>
										<option value={0}>無期限</option>
										<option value={86400}>1日</option>
										<option value={259200}>3日</option>
										<option value={604800}>1週間</option>
										<option value={2592000}>30日</option>
									</select>
								</label>
							</div>
						</div>
					{/if}
					{#if composerAttachments.length > 0 || composerUploading}
						<div class="composer-media">
							{#each composerAttachments as att (att.url)}
								<div class="media-preview">
									{#if att.media_type?.startsWith('video/')}
										<!-- svelte-ignore a11y_media_has_caption -->
										<video controls preload="metadata" src={att.url}></video>
									{:else if att.media_type?.startsWith('audio/')}
										<audio controls src={att.url}></audio>
									{:else}
										<img src={att.url} alt={att.description ?? ''} />
									{/if}
										<div class="media-alt-field">
											<div class="media-alt-head">
												<span class="media-alt-label">ALT</span>
												<span class="muted tiny">{(att.description ?? '').length}/300</span>
											</div>
											<textarea
												value={att.description ?? ''}
												rows="2"
												placeholder="画像の説明（スクリーンリーダーや代替テキスト）"
												maxlength="300"
												aria-label="メディアの代替テキスト"
												oninput={(e) =>
													updateComposerAttachmentDescription(
														att.url,
														(e.currentTarget as HTMLTextAreaElement).value
													)}></textarea>
										</div>
									<button
										class="ghost sm"
										type="button"
										onclick={() => removeComposerAttachment(att.url)}
										aria-label="メディアを削除"
										title="メディアを削除">
										×
									</button>
								</div>
							{/each}
							{#if composerUploading}<span class="muted small">アップロード中…</span>{/if}
						</div>
					{/if}
					<div class="composer-row" style="margin-top: 8px; flex-wrap: wrap; gap: 6px; align-items: center">
						<span class="muted small">投稿先（複数選択可）:</span>
						<div class="chips">
							<button
								class="chip mini {allDestinationsSelected ? 'active' : ''}"
								type="button"
								title="利用可能なすべての投稿先を選択"
								onclick={selectAllDestinations}>
								すべて
							</button>
							{#each destinationOptions as option (option.value)}
								<button
									class="chip mini {composerDestinations.includes(option.value) ? 'active' : ''}"
									type="button"
									disabled={!option.enabled}
									title={option.hint}
									style={!option.enabled ? 'opacity: 0.45; cursor: not-allowed' : ''}
									onclick={() => toggleDestination(option.value)}>
									{option.label}
								</button>
							{/each}
						</div>
						{#if concrntReady}
							<label class="composer-community-select">
								<span class="muted small">Concrnt:</span>
								<select
									value={concrntTargetURI}
									onchange={(e) => setConcrntTargetByURI((e.currentTarget as HTMLSelectElement).value)}
									aria-label="Concrnt 投稿先コミュニティ">
									<option value="">コミュニティを選択…</option>
									{#each concrntCommunities as c (c.uri)}
										<option value={c.uri}>{c.name || c.shortname || c.uri}</option>
									{/each}
								</select>
							</label>
						{:else if concrntTargetCommunity}
							<span class="muted small">
								Concrnt: {concrntTargetCommunity.name || concrntTargetCommunity.shortname || concrntTargetCommunity.uri}
							</span>
						{/if}
						{#if matrixTargetRoom}
							<span class="muted small">Matrix: {matrixTargetRoom.name || matrixTargetRoom.room_id}</span>
						{/if}
					</div>
					{#if destinationOptions.some((option) => !option.enabled)}
						<div class="muted small" style="margin-top: 4px">
							無効な投稿先は設定・連携ページから有効化できます。
							{#if concrntReady && !concrntTargetCommunity}
								<button class="link-btn" type="button" onclick={() => void switchView('concrnt')}>
									Concrnt の投稿先コミュニティを選ぶ
								</button>
							{/if}
							{#if matrixSession && !matrixTargetRoom}
								<button class="link-btn" type="button" onclick={() => void switchView('matrix')}>
									Matrix の投稿先ルームを選ぶ
								</button>
							{/if}
						</div>
					{/if}
					<div class="composer-stats-row">
						<span class="muted small">{composerTextStats.graphemes} 文字 · {composerTextStats.bytes} bytes</span>
						{#if composerDraftSavedAt}
							<span class="muted small">自動保存 {composerDraftSavedAt}</span>
						{/if}
						<span class="muted small">画像・動画はドラッグ＆ドロップ／貼り付けでも追加できます</span>
						{#if selectedDestinationOptions.some((option) => option.value === 'atproto')}
							<span class="small {composerTextStats.graphemes > 300 || composerTextStats.bytes > 3000 ? 'limit-warn' : 'muted'}">
								AT Protocol: {composerTextStats.graphemes}/300 graphemes · {composerTextStats.bytes}/3000 bytes
							</span>
						{/if}
						{#if selectedDestinationOptions.some((option) => option.value === 'nostr')}
							<span class="small {composerTextStats.bytes > 32768 ? 'limit-warn' : 'muted'}">
								Nostr: {composerTextStats.bytes}/32768 bytes
							</span>
						{/if}
						{#if selectedDestinationOptions.some((option) => option.value === 'concrnt')}
							<span class="muted small">Concrnt: {composerTextStats.graphemes} 文字</span>
						{/if}
					</div>
					{#each composerLimitMessages as message}
						<div class="limit-warn small">⚠ {message}</div>
					{/each}
					<div class="composer-actions">
						<div class="spacer"></div>
						<button
							class="ghost sm {composerCwEnabled ? 'active' : ''}"
							type="button"
							onclick={() => (composerCwEnabled = !composerCwEnabled)}
							title="コンテンツ警告 (CW) を付ける">
							CW
						</button>
						<button
							class="ghost sm {composerEmojiOpen ? 'active' : ''}"
							type="button"
							onclick={toggleComposerEmoji}
							title="絵文字を挿入">
							<Icon name="smile" size={15} /> 絵文字
						</button>
						<button
							class="ghost sm {composerPreviewOpen ? 'active' : ''}"
							type="button"
							onclick={() => (composerPreviewOpen = !composerPreviewOpen)}>
							プレビュー
						</button>
						<button class="ghost sm" type="button" onclick={toggleComposerPoll}>
							{composerPollEnabled ? '投票を解除' : '投票'}
						</button>
						<label class="ghost sm media-add" title="メディアを追加">
							<input
								type="file"
								accept="image/png,image/jpeg,image/gif,image/webp,video/mp4,video/webm,audio/mpeg"
								multiple
								onchange={onComposerFiles}
								disabled={composerUploading || composerAttachments.length >= 4} />
							メディア
						</label>
						<label class="vis">
							公開範囲
							<select bind:value={composerVisibility}>
								{#each VISIBILITIES as v}
									<option value={v}>{v}</option>
								{/each}
							</select>
						</label>
						<button
							class="primary sm"
							onclick={createPost}
							disabled={busy || composerUploading || (!composerText.trim() && composerAttachments.length === 0 && !composerPollEnabled && !quotedPost)}>
							投稿
						</button>
					</div>
					<div class="composer-schedule-row">
						{#if editingDraftId}
							<span class="vis-tag">下書きを編集中</span>
							<button class="link-btn" type="button" onclick={cancelDraftEdit} disabled={draftBusy}>
								編集をやめる
							</button>
						{/if}
						<label class="vis">
							予約日時
							<input type="datetime-local" bind:value={scheduleAt} />
						</label>
						<span class="spacer"></span>
						<button
							class="ghost sm"
							type="button"
							onclick={() => saveComposerDraft(false)}
							disabled={draftBusy || busy || composerUploading}>
							下書き保存
						</button>
						<button
							class="ghost sm"
							type="button"
							onclick={() => saveComposerDraft(true)}
							disabled={draftBusy || busy || composerUploading || !scheduleAt}>
							{draftBusy ? '保存中…' : '予約投稿'}
						</button>
					</div>
					{#if failedPostResults.length > 0}
						<div class="post-results" style="margin-top: 8px; display: flex; flex-direction: column; gap: 4px">
							<strong class="small">投稿結果（失敗）</strong>
							{#each failedPostResults as result}
								<div class="post-result error" style="display: flex; align-items: baseline; gap: 6px; flex-wrap: wrap">
									<span class="delivery failed">{result.target}: 失敗</span>
									{#if result.message}<span class="muted small">{result.message}</span>{/if}
								</div>
							{/each}
						</div>
					{:else if failedDeliveries.length > 0}
						<div class="deliveries">
							{#each failedDeliveries as d (d.id)}
								<span class="delivery {d.status}">
									{protocolLabel(d.protocol)}: {statusLabel(d.status)}{d.lossy ? ' · lossy' : ''}
								</span>
							{/each}
						</div>
						{#each failedDeliveries.filter((d) => d.reason) as d (d.id)}
							<div class="delivery-reason">↳ {protocolLabel(d.protocol)}: {d.reason}</div>
						{/each}
					{/if}
				</section>
			</div>
		</div>
	{/if}
	{#if settingsOpen}
		<div
			class="window-backdrop"
			role="presentation"
			onclick={(e) => {
				if (e.target === e.currentTarget) closeSettings();
			}}>
		<div
			class="app-window settings-window {mobileSettingsDetail ? 'settings-detail' : 'settings-list'}"
			role="dialog"
			aria-modal="true"
			aria-label="設定">
			<header class="window-head">
				<button
					class="icon-btn window-back-btn"
					onclick={mobileSettingsBackToList}
					aria-label="設定一覧に戻る"
					title="設定一覧に戻る">
					<Icon name="arrowLeft" size={18} />
				</button>
				<div class="window-head-title">
					<span class="window-kicker window-kicker-default">KNOTIA</span>
					<span class="window-kicker window-kicker-section">設定</span>
					<h2 class="window-title-default">設定</h2>
					<h2 class="window-title-section">{settingsSectionLabel(settingsSection)}</h2>
				</div>
				<div class="window-head-actions">
					<button class="icon-btn" onclick={closeSettings} aria-label="閉じる" title="閉じる">
						<Icon name="close" size={18} />
					</button>
				</div>
			</header>
			<div class="window-body">
				<nav class="window-side" aria-label="設定メニュー">
					{#if me}
						<button
							class="settings-mobile-profile"
							onclick={() => selectSettingsSection('profile')}
							aria-label="プロフィールを編集">
							{@render avatar(me, 'sm')}
							<span class="settings-mobile-profile-text">
								<strong>{me.display_name || me.handle}</strong>
								<small>{me.handle}</small>
							</span>
							<Icon name="pen" size={16} />
						</button>
					{/if}
					<div class="window-side-label">アカウント</div>
					<button class="window-tab window-tab-profile {settingsSection === 'profile' ? 'active' : ''}" onclick={() => selectSettingsSection('profile')}>
						<Icon name="user" size={16} /><span>プロフィール</span><Icon name="chevronRight" size={16} />
					</button>
					<button class="window-tab {settingsSection === 'links' ? 'active' : ''}" onclick={() => selectSettingsSection('links')}>
						<Icon name="key" size={16} /><span>連携・Identity</span><Icon name="chevronRight" size={16} />
					</button>
					{#if settingsSection === 'links'}
						<div class="window-sublist">
							{#each SETTINGS_SUBS.links as sub (sub.key)}
								<button class="window-subtab {settingsSub === sub.key ? 'active' : ''}" onclick={() => selectSettingsSection('links', sub.key)}>
									{sub.label}
								</button>
							{/each}
						</div>
					{/if}
					<div class="window-side-label">表示</div>
					<button class="window-tab {settingsSection === 'appearance' ? 'active' : ''}" onclick={() => selectSettingsSection('appearance')}>
						<Icon name="sliders" size={16} /><span>表示設定</span><Icon name="chevronRight" size={16} />
					</button>
					{#if settingsSection === 'appearance'}
						<div class="window-sublist">
							{#each SETTINGS_SUBS.appearance as sub (sub.key)}
								<button class="window-subtab {settingsSub === sub.key ? 'active' : ''}" onclick={() => selectSettingsSection('appearance', sub.key)}>
									{sub.label}
								</button>
							{/each}
						</div>
					{/if}
					<div class="window-side-label">通知</div>
					<button class="window-tab {settingsSection === 'notifications' ? 'active' : ''}" onclick={() => selectSettingsSection('notifications')}>
						<Icon name="bell" size={16} /><span>通知・Web Push</span><Icon name="chevronRight" size={16} />
					</button>
					<div class="window-side-label">セキュリティ</div>
					<button class="window-tab {settingsSection === 'security' ? 'active' : ''}" onclick={() => selectSettingsSection('security')}>
						<Icon name="lock" size={16} /><span>認証・API</span><Icon name="chevronRight" size={16} />
					</button>
					{#if settingsSection === 'security'}
						<div class="window-sublist">
							{#each SETTINGS_SUBS.security as sub (sub.key)}
								<button class="window-subtab {settingsSub === sub.key ? 'active' : ''}" onclick={() => selectSettingsSection('security', sub.key)}>
									{sub.label}
								</button>
							{/each}
						</div>
					{/if}
					<div class="window-side-label">安全</div>
					<button class="window-tab {settingsSection === 'safety' ? 'active' : ''}" onclick={() => selectSettingsSection('safety')}>
						<Icon name="shield" size={16} /><span>ミュート・ブロック</span><Icon name="chevronRight" size={16} />
					</button>
					{#if settingsSection === 'safety'}
						<div class="window-sublist">
							{#each SETTINGS_SUBS.safety as sub (sub.key)}
								<button class="window-subtab {settingsSub === sub.key ? 'active' : ''}" onclick={() => selectSettingsSection('safety', sub.key)}>
									{sub.label}
								</button>
							{/each}
						</div>
					{/if}
					<div class="window-side-label">連合</div>
					<button class="window-tab {settingsSection === 'protocols' ? 'active' : ''}" onclick={() => selectSettingsSection('protocols')}>
						<Icon name="globe" size={16} /><span>プロトコル・配信</span><Icon name="chevronRight" size={16} />
					</button>
					{#if settingsSection === 'protocols'}
						<div class="window-sublist">
							{#each SETTINGS_SUBS.protocols as sub (sub.key)}
								<button class="window-subtab {settingsSub === sub.key ? 'active' : ''}" onclick={() => selectSettingsSection('protocols', sub.key)}>
									{sub.label}
								</button>
							{/each}
						</div>
					{/if}
					<div class="window-side-label">データ</div>
					<button class="window-tab {settingsSection === 'media' ? 'active' : ''}" onclick={() => selectSettingsSection('media')}>
						<Icon name="image" size={16} /><span>メディアライブラリ</span><Icon name="chevronRight" size={16} />
					</button>
					<button class="window-tab {settingsSection === 'data' ? 'active' : ''}" onclick={() => selectSettingsSection('data')}>
						<Icon name="download" size={16} /><span>データ・移行</span><Icon name="chevronRight" size={16} />
					</button>
					{#if settingsSection === 'data'}
						<div class="window-sublist">
							{#each SETTINGS_SUBS.data as sub (sub.key)}
								<button class="window-subtab {settingsSub === sub.key ? 'active' : ''}" onclick={() => selectSettingsSection('data', sub.key)}>
									{sub.label}
								</button>
							{/each}
						</div>
					{/if}
					<div class="window-side-label">サポート</div>
					<button class="window-tab {settingsSection === 'feedback' ? 'active' : ''}" onclick={() => selectSettingsSection('feedback')}>
						<Icon name="feedback" size={16} /><span>フィードバック</span><Icon name="chevronRight" size={16} />
					</button>
					<div class="window-side-spacer"></div>
					{#if installPrompt}
						<button class="window-tab window-install-btn" onclick={() => void installPwa()} title="アプリとしてインストール">
							<Icon name="download" size={16} /><span>アプリを追加</span>
						</button>
					{/if}
				</nav>
				<div class="window-content" bind:this={settingsContentEl}>
					{#if settingsSubItems(settingsSection).length > 0}
						<div class="settings-subtabs" role="tablist" aria-label="サブ項目">
							{#each settingsSubItems(settingsSection) as sub (sub.key)}
								<button
									class="chip mini {settingsSub === sub.key ? 'active' : ''}"
									role="tab"
									aria-selected={settingsSub === sub.key}
									onclick={() => void selectSettingsSub(sub.key)}>
									{sub.label}
								</button>
							{/each}
						</div>
					{/if}
					{#if error}<div class="banner error" role="alert">{error}</div>{/if}
					{#if notice}<div class="banner info">{notice}</div>{/if}
					{#if settingsSection === 'profile'}
						<div class="window-section">
								<div class="settings-card">
									<h2>プロフィール</h2>
									{#if profileNotice}<div class="banner info" style="margin-bottom: 10px">{profileNotice}</div>{/if}
									<div class="profile-edit-avatar">
										{@render avatar({ display_name: profileDisplayName || me.display_name, avatar_url: profileAvatarUrl }, 'lg')}
										<label class="ghost sm media-add">
											<input
												type="file"
												accept="image/png,image/jpeg,image/gif,image/webp"
												onchange={onAvatarFile}
												disabled={profileUploading} />
											{profileUploading ? 'アップロード中…' : '画像をアップロード'}
										</label>
										{#if profileAvatarUrl}
											<button class="ghost sm" onclick={() => (profileAvatarUrl = '')} disabled={profileUploading}>削除</button>
										{/if}
									</div>
									<div class="profile-edit-header">
										<div class="profile-cover header-preview" style={profileHeaderUrl ? `background-image: url(${JSON.stringify(profileHeaderUrl)});` : ''}></div>
										<div class="composer-row" style="margin-top: 6px">
											<label class="ghost sm media-add">
												<input
													type="file"
													accept="image/png,image/jpeg,image/gif,image/webp"
													onchange={onHeaderFile}
													disabled={profileUploading} />
												{profileUploading ? 'アップロード中…' : 'ヘッダー画像をアップロード'}
											</label>
											{#if profileHeaderUrl}
												<button class="ghost sm" onclick={() => (profileHeaderUrl = '')} disabled={profileUploading}>ヘッダーを削除</button>
											{/if}
										</div>
									</div>
									<label class="field">
										ヘッダー画像 URL（任意）
										<input bind:value={profileHeaderUrl} placeholder="https://example.com/header.jpg または /media/..." />
									</label>
									<label class="field">
										表示名
										<input bind:value={profileDisplayName} maxlength="80" placeholder={me.username} />
									</label>
									<label class="field">
										自己紹介
										<textarea bind:value={profileBio} rows="3" maxlength="500" placeholder="自己紹介（500文字まで）"></textarea>
									</label>
									<div class="field profile-links-field">
										<span>プロフィールリンク（最大5件）</span>
										{#each profileLinks as link, index (index)}
											<div class="profile-link-row">
												<input
													bind:value={link.label}
													maxlength="30"
													placeholder="ラベル（例: ウェブサイト）"
													aria-label="リンクのラベル" />
												<input
													bind:value={link.url}
													maxlength="500"
													placeholder="https://example.com"
													aria-label="リンク URL"
													inputmode="url" />
												<button
													type="button"
													class="ghost sm"
													onclick={() => removeProfileLink(index)}
													aria-label="リンクを削除"
													disabled={profileSaving || profileUploading}>
													削除
												</button>
											</div>
										{/each}
										{#if profileLinks.length < 5}
											<button type="button" class="ghost sm" onclick={addProfileLink} disabled={profileSaving || profileUploading}>
												＋ リンクを追加
											</button>
										{/if}
										<span class="muted small">http:// または https:// で始まる URL を最大5件まで掲載できます。</span>
									</div>
									<div class="composer-row">
										<span class="muted small">{me.handle} · {roleLabel(me.role)}</span>
										<div class="spacer"></div>
										<button class="primary sm" onclick={saveProfile} disabled={profileSaving || profileUploading}>
											{profileSaving ? '保存中…' : 'プロフィールを保存'}
										</button>
									</div>
								</div>
								<div class="settings-card admin-danger-zone">
									<h2>アカウントの削除</h2>
									<p class="muted small">
										アカウントを削除すると、プロフィール情報（表示名・自己紹介・リンク・画像）を消去してアカウントを無効化し、全セッション・API トークン・パスキーを失効させます。既存の投稿は「削除済みユーザー」名義で残ります。この操作は取り消せません。
									</p>
									<div class="account-delete-actions">
										<button
											class="ghost sm"
											type="button"
											onclick={exportAccountData}
											disabled={exportBusy || profileSaving || profileUploading}>
											{exportBusy ? '準備中…' : '先にデータをエクスポート'}
										</button>
										{#if !deleteAccountOpen}
											<button
												class="ghost sm danger"
												type="button"
												onclick={openDeleteAccount}
												disabled={profileSaving || profileUploading || deleteAccountBusy}>
												アカウントを削除…
											</button>
										{/if}
									</div>
									{#if deleteAccountOpen}
										<div class="account-delete-panel">
											<label class="field">
												パスワード
												<input type="password" bind:value={deleteAccountPassword} autocomplete="current-password" />
											</label>
											<label class="field">
												確認のためユーザー名 <code>{me.username}</code> を入力してください
												<input
													bind:value={deleteAccountConfirm}
													placeholder={me.username}
													autocomplete="off"
													spellcheck="false" />
											</label>
											<div class="composer-row">
												<span class="spacer"></span>
												<button class="ghost sm" type="button" onclick={cancelDeleteAccount} disabled={deleteAccountBusy}>
													キャンセル
												</button>
												<button
													class="primary sm danger"
													type="button"
													onclick={() => void deleteOwnAccount()}
													disabled={deleteAccountBusy || !deleteAccountPassword || deleteAccountConfirm.trim().toLowerCase() !== me.username.toLowerCase()}>
													{deleteAccountBusy ? '削除中…' : 'アカウントを削除'}
												</button>
											</div>
										</div>
									{/if}
								</div>
						</div>
					{:else if settingsSection === 'appearance'}
						<div class="window-section">
							<div class="settings-card {settingsSub === 'theme' ? '' : 'subpage-hidden'}">
								<h2><Icon name="image" size={16} /> テーマ・外観</h2>
									<p class="muted small">表示設定はこのブラウザー（localStorage）に保存されます。</p>
									<div class="field">
										テーマ
										<div class="chips">
											<button
												class="chip mini {themeMode === 'dark' ? 'active' : ''}"
												type="button"
												onclick={() => applyThemeMode('dark')}>
												ダーク
											</button>
											<button
												class="chip mini {themeMode === 'light' ? 'active' : ''}"
												type="button"
												onclick={() => applyThemeMode('light')}>
												ライト
											</button>
											<button
												class="chip mini {themeMode === 'auto' ? 'active' : ''}"
												type="button"
												onclick={() => applyThemeMode('auto')}>
												自動（システム）
											</button>
										</div>
										<label class="check-label" style="margin-top: 6px">
											<input
												type="checkbox"
												checked={compactMode}
												onchange={(e) => applyCompact((e.currentTarget as HTMLInputElement).checked)} />
											コンパクト表示（投稿の余白を詰める）
										</label>
										<label class="check-label" style="margin-top: 6px">
											<input
												type="checkbox"
												checked={animationsEnabled}
												onchange={(e) => applyAnimations((e.currentTarget as HTMLInputElement).checked)} />
											アニメーション効果（画面遷移・ホバーなどに控えめな動きを付ける）
										</label>
										<p class="muted small" style="margin: 4px 0 0">
											オフにするとアニメーションとトランジションをすべて無効化します。OS の「動きを減らす」設定は未指定時に自動で尊重されます。
										</p>
									</div>
									<div class="field">
										アクセントカラー
										<div class="accent-swatches">
											{#each ACCENT_PRESETS as preset (preset.id)}
												<button
													class="accent-swatch {accentPreset === preset.id ? 'active' : ''}"
													type="button"
													style="--swatch: {preset.accent}; --swatch2: {preset.accent2}"
													title={preset.label}
													aria-label={preset.label}
													aria-pressed={accentPreset === preset.id}
													onclick={() => applyAccent(preset.id)}></button>
											{/each}
										</div>
										<span class="muted small">
											現在: {ACCENT_PRESETS.find((preset) => preset.id === accentPreset)?.label ?? accentPreset}
										</span>
									</div>
									<div class="field">
										文字サイズ
										<div class="chips">
											{#each FONT_SIZES as size (size.id)}
												<button
													class="chip mini {fontSizeChoice === size.id ? 'active' : ''}"
													type="button"
													onclick={() => applyFontSize(size.id)}>
													{size.label}
												</button>
											{/each}
										</div>
									</div>
									<div class="field">
										ローカルカスタム絵文字（このブラウザー専用・絵文字ピッカーとプレビューに表示。インスタンス共通の絵文字は管理コンソールの「カスタム絵文字」で管理します）
										<div class="custom-emoji-add">
											<input
												bind:value={newCustomEmojiCode}
												placeholder="shortcode（例: blobcat）"
												maxlength="32"
												autocomplete="off" />
											<input
												bind:value={newCustomEmojiUrl}
												placeholder="画像 URL（https://... または /media/...）"
												autocomplete="off" />
											<button
												class="ghost sm"
												type="button"
												onclick={addCustomEmoji}
												disabled={!newCustomEmojiCode.trim() || !newCustomEmojiUrl.trim()}>
												追加
											</button>
										</div>
										{#if customEmojis.length > 0}
											<div class="custom-emoji-list">
												{#each customEmojis as custom (custom.shortcode)}
													<span class="custom-emoji-chip">
														<img src={custom.url} alt="" loading="lazy" />
														:{custom.shortcode}:
														<button
															class="link-btn"
															type="button"
															onclick={() => removeCustomEmoji(custom.shortcode)}
															aria-label="{custom.shortcode} を削除">
															×
														</button>
													</span>
												{/each}
											</div>
										{/if}
									</div>
								</div>
							<div class="settings-card {settingsSub === 'navigation' ? '' : 'subpage-hidden'}">
								<h2><Icon name="sliders" size={16} /> ナビゲーション</h2>
								<p class="muted small">
									サイドバーとモバイルの下部バーに表示する項目の並び替え・追加・削除と、メッセージ画面のサービスレールに表示するサービスの切り替えができます。変更はこのブラウザー（localStorage）に保存されます。
								</p>
								{#if navSettingsNotice}
									<div class="banner info" style="margin-bottom: 10px">{navSettingsNotice}</div>
								{/if}
								<div class="nav-settings-tabs" role="tablist" aria-label="ナビゲーション設定">
									<button
										class="nav-settings-tab {navSettingsTab === 'sidebar' ? 'active' : ''}"
										type="button"
										role="tab"
										aria-selected={navSettingsTab === 'sidebar'}
										onclick={() => setNavSettingsTab('sidebar')}>
										サイドバー
									</button>
									<button
										class="nav-settings-tab {navSettingsTab === 'mobile' ? 'active' : ''}"
										type="button"
										role="tab"
										aria-selected={navSettingsTab === 'mobile'}
										onclick={() => setNavSettingsTab('mobile')}>
										モバイルナビゲーション
									</button>
									<button
										class="nav-settings-tab {navSettingsTab === 'services' ? 'active' : ''}"
										type="button"
										role="tab"
										aria-selected={navSettingsTab === 'services'}
										onclick={() => setNavSettingsTab('services')}>
										チャットサービス
									</button>
								</div>
								{#if navSettingsTab === 'sidebar'}
									<div class="nav-display-setting">
										<span class="nav-display-setting-label">サイドバーの表示形式</span>
										<div class="nav-display-options" role="radiogroup" aria-label="サイドバーの表示形式">
											<button
												class="nav-display-option {navConfig.sidebarDisplay === 'both' ? 'active' : ''}"
												type="button"
												role="radio"
												aria-checked={navConfig.sidebarDisplay === 'both'}
												onclick={() => setSidebarDisplayMode('both')}>
												文字付
												</button>
											<button
												class="nav-display-option {navConfig.sidebarDisplay === 'icon' ? 'active' : ''}"
												type="button"
												role="radio"
												aria-checked={navConfig.sidebarDisplay === 'icon'}
												onclick={() => setSidebarDisplayMode('icon')}>
												アイコンのみ
												</button>
											<button
												class="nav-display-option {navConfig.sidebarDisplay === 'text' ? 'active' : ''}"
												type="button"
												role="radio"
												aria-checked={navConfig.sidebarDisplay === 'text'}
												onclick={() => setSidebarDisplayMode('text')}>
												文字のみ
											</button>
										</div>
										<p class="muted small">
											{navConfig.sidebarDisplay === 'icon'
												? 'アイコンのみ: サイドバーを幅の狭いアイコン列にして表示します（ホバーで項目名を表示）。'
												: navConfig.sidebarDisplay === 'text'
													? '文字のみ: アイコンを隠して項目名だけを表示します。'
													: '文字付: アイコンと項目名の両方を表示します。'}
										</p>
									</div>
								{/if}
								{#if navSettingsTab === 'services'}
									<p class="muted small nav-settings-hint">
										メッセージ画面の左レールに表示するサービスです。オフにしたサービスはレールから隠れ、メッセージ画面を開いたときの選択対象からも外れます。
									</p>
									<div class="chat-service-list" role="list">
										{#each CHAT_SERVICES as service (service.id)}
											<div class="chat-service-row" role="listitem">
												<span class="chat-service-icon {service.id}">
													{#if service.id === 'local'}
														<Icon name="mail" size={15} />
													{:else}
														{service.id === 'linoa' ? 'L' : service.id === 'fluxer' ? 'F' : 'Z'}
													{/if}
												</span>
												<span class="chat-service-main">
													<strong>{service.label}</strong>
													<span class="muted small">{service.description}</span>
												</span>
												<button
													class="toggle-switch {chatServiceEnabled(service.id) ? 'on' : ''}"
													type="button"
													role="switch"
													aria-checked={chatServiceEnabled(service.id)}
													aria-label="{service.label} をサービスレールに表示"
													onclick={() => toggleChatService(service.id)}>
													<span class="toggle-switch-knob"></span>
												</button>
											</div>
										{/each}
									</div>
									<p class="muted small chat-service-count">
										{navConfig.chatServices.length} / {CHAT_SERVICES.length} 件のサービスを表示中
									</p>
									<label class="check-label" style="margin-top: 12px">
										<input
											type="checkbox"
											checked={chatUnreadStore.desktopNotify}
											onchange={(e) => setChatDesktopNotify((e.currentTarget as HTMLInputElement).checked)} />
										外部チャットの新着をデスクトップ通知で知らせる
									</label>
									<p class="muted small">
											ページを開いている間、最近開いたチャンネル（各サービス最大3件）を定期的に確認し、新着があれば未読バッジと通知で知らせます（ページを閉じている間は通知しません）。
									</p>
								{:else}
								<p class="muted small nav-settings-hint">
									{navSettingsTab === 'sidebar'
										? 'サイドバーに表示する項目です。ドラッグハンドルまたは矢印ボタンで並び替えできます。'
										: `モバイルの下部バーに表示する項目です（最大 ${MOBILE_NAV_LIMIT} 件）。その他の項目はメニュー（ドロワー）から開けます。`}
								</p>
								<div class="nav-settings-list" role="list">
									{#each editingNavItems as item, index (item.id)}
										<div
											class="nav-settings-row {navDrag?.id === item.id ? 'dragging' : ''}"
											draggable="true"
											ondragstart={(e) => onNavDragStart(e, navListTab, item.id)}
											ondragover={(e) => e.preventDefault()}
											ondrop={(e) => onNavDrop(e, navListTab, item.id)}
											ondragend={onNavDragEnd}
											role="listitem">
											<span class="nav-drag-handle" aria-hidden="true"><Icon name="grip" size={16} /></span>
											<span class="nav-settings-icon">{@render navIcon(item, 16)}</span>
											<span class="nav-settings-label">{item.label}</span>
											{#if navItemBadge(item.id) > 0}
												<span class="nav-settings-badge">{navItemBadge(item.id)}</span>
											{/if}
											<span class="nav-settings-actions">
												<button
													class="icon-btn"
													type="button"
													onclick={() => moveNavItem(navListTab, item.id, -1)}
													disabled={index === 0}
													title="上へ移動"
													aria-label="{item.label} を上へ移動">
													<Icon name="arrowUp" size={15} />
												</button>
												<button
													class="icon-btn"
													type="button"
													onclick={() => moveNavItem(navListTab, item.id, 1)}
													disabled={index === editingNavItems.length - 1}
													title="下へ移動"
													aria-label="{item.label} を下へ移動">
													<Icon name="arrowDown" size={15} />
												</button>
												<button
													class="icon-btn nav-remove-btn"
													type="button"
													onclick={() => removeNavItem(navListTab, item.id)}
													title="非表示にする"
													aria-label="{item.label} を非表示にする">
													<Icon name="close" size={15} />
												</button>
											</span>
										</div>
									{/each}
									{#if editingNavItems.length === 0}
										<p class="muted small nav-settings-empty">表示中の項目はありません。</p>
									{/if}
								</div>
								<div class="nav-settings-add">
									<button
										class="ghost sm"
										type="button"
										onclick={() => (navAddOpen = !navAddOpen)}
										disabled={navSettingsTab === 'mobile' && navConfig.mobile.length >= MOBILE_NAV_LIMIT && !navAddOpen}>
										<Icon name="plus" size={14} />
										項目を追加
									</button>
									<span class="muted small">
										{navSettingsTab === 'sidebar'
											? `${navConfig.sidebar.length} 件を表示中`
											: `${navConfig.mobile.length} / ${MOBILE_NAV_LIMIT} 件を表示中`}
									</span>
								</div>
								{#if navAddOpen}
									<div class="nav-add-panel">
										{#each availableEditingNavItems as item (item.id)}
											<button
												class="nav-add-item"
												type="button"
												onclick={() => addNavItem(navListTab, item.id)}>
												{@render navIcon(item, 15)}
												<span>{item.label}</span>
												<Icon name="plus" size={13} />
											</button>
										{/each}
										{#if availableEditingNavItems.length === 0}
											<p class="muted small">追加できる項目はありません。</p>
										{/if}
									</div>
								{/if}
								{/if}
								{#if navSettingsTab === 'mobile'}
									<label class="check-label" style="margin-top: 12px">
										<input
											type="checkbox"
											checked={navConfig.mobileHideDuplicates}
											onchange={(e) => setMobileHideDuplicates((e.currentTarget as HTMLInputElement).checked)} />
										モバイルナビゲーションにある項目をドロワーから省く
									</label>
								{/if}
								<div class="composer-row" style="margin-top: 14px">
									<span class="muted small">変更はすぐに反映されます。</span>
									<div class="spacer"></div>
									<button class="ghost sm" type="button" onclick={resetNavConfig}>
										<Icon name="refresh" size={14} />
										初期設定に戻す
									</button>
								</div>
							</div>
						</div>
					{:else if settingsSection === 'feedback'}
						<div class="window-section">
							{@render feedbackPanel()}
						</div>
					{:else if settingsSection === 'links'}
						<div class="window-section">
								<div class="settings-card {settingsSub === 'identity' ? '' : 'subpage-hidden'}">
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
								<div class="settings-card {settingsSub === 'nostr' ? '' : 'subpage-hidden'}">
									<h2><Icon name="key" size={16} /> Nostr 署名鍵（クライアント保持）</h2>
									<p class="muted small">
										秘密鍵（nsec）はサーバーに送信されず、このブラウザー（localStorage）または NIP-07
										拡張機能の中だけで使われます。
									</p>
									{#if nip07Available}
										<p class="small">
											<span class="vis-tag">NIP-07</span>
											{nostrPubkey ? nip19.npubEncode(nostrPubkey) : '拡張機能の鍵を使用します'}
										</p>
									{:else if nostrSecretHex}
										<p class="small">ブラウザー保存鍵: <code>{nip19.npubEncode(nostrPubkey)}</code></p>
									{/if}
									{#if nostrBackup}
										<div class="token-reveal">
											<p>生成した nsec（この画面でのみ表示されます）:</p>
											<code>{nostrBackup}</code>
										</div>
									{/if}
									<div class="token-form">
										<input
											type="password"
											bind:value={nostrNsecInput}
											placeholder="nsec1… または 64桁 hex"
											autocomplete="off" />
										<button
											class="ghost sm"
											disabled={nostrBusy}
											onclick={() => {
												if (saveLocalNostrKey(nostrNsecInput)) {
													nostrStatus = '鍵を読み込みました（このブラウザー内のみ）';
													error = '';
												} else {
													error = 'nsec（または64桁hex）を正しく入力してください。';
												}
											}}>
											読み込み
										</button>
									</div>
									<div class="composer-row">
										<button class="ghost sm" onclick={generateNostrKey} disabled={nostrBusy}>新しい鍵を生成</button>
										{#if nostrSecretHex}
											<button class="ghost sm" onclick={clearLocalNostrKey} disabled={nostrBusy}>鍵を削除</button>
										{/if}
										<span class="spacer"></span>
										<button
											class="primary sm"
											onclick={linkNostrIdentity}
											disabled={nostrBusy || (!nostrPubkey && !nostrNsecInput.trim())}>
											Nostr Identity をリンク
										</button>
									</div>
									<div class="token-form" style="margin-top: 10px">
										<input bind:value={bunkerInput} placeholder="bunker://… または user@domain（NIP-46）" autocomplete="off" />
										<button class="ghost sm" onclick={() => connectNip46(bunkerInput)} disabled={nip46Busy}>
											{nip46Busy ? '接続中…' : '接続'}
										</button>
										{#if nip46Connected}
											<button class="ghost sm" onclick={disconnectNip46} disabled={nip46Busy}>切断</button>
										{/if}
									</div>
									{#if nip46Connected}
										<p class="small"><span class="vis-tag">NIP-46</span> リモートサイナーに接続中: <code>{nip19.npubEncode(nostrPubkey)}</code></p>
									{/if}
									{#if nostrStatus}<p class="muted small">{nostrStatus}</p>{/if}
									{#if linkedNostr}
										<p class="small">
											リンク済み: <strong>{linkedNostr.display_handle || linkedNostr.identifier}</strong>
										</p>
									{/if}
									<p class="muted small">
										公開（public）投稿を作成すると、リンク済みの Nostr 鍵で kind 1
										イベントに署名してリレーへも配信します。
									</p>
									<p class="muted small">
										インスタンスの Nostr ブリッジ:
										{#if bridgeInfo?.nostr?.configured}
											<code>{bridgeInfo.nostr.npub}</code>（Nostr 鍵未設定のユーザーはこのインスタンス鍵で自動投稿します。本文末尾に via KNOTIA 表記が付きます）
										{:else}
											未設定（このサーバーでは個人の Nostr 鍵が必要です）
										{/if}
									</p>
								</div>
								<div class="settings-card {settingsSub === 'atproto' ? '' : 'subpage-hidden'}">
									<h2><Icon name="globe" size={16} /> AT Protocol（Bluesky / PDS）</h2>
									<p class="muted small">
										Bluesky または任意の AT Protocol アカウントでログインすると、Identity のリンクと PDS セッションの作成が自動で完了します。
										Bluesky の bsky.social に限らず、Blacksky や自前 PDS、独自ドメインハンドル（例: <code>alice.example.com</code>）にも対応しています。
									</p>
									{#if linkedAtproto}
										<p class="small">
											リンク済み Identity: <strong>{linkedAtproto.display_handle || linkedAtproto.identifier}</strong>
										</p>
									{/if}
									<div class="atproto-status-card">
										{#if atprotoSession?.connected}
											<div class="atproto-status-row">
												<span class="vis-tag">ログイン中</span>
												<div class="atproto-status-main">
													<strong>{atprotoSession.handle || atprotoSession.did}</strong>
													<span class="muted small">
														{atprotoSession.did}{atprotoSession.pds ? ` · ${atprotoSession.pds}` : ''}
														· {atprotoSession.auth_method === 'oauth' ? 'Bluesky OAuth（DPoP + PKCE）' : 'アプリパスワード'}
														{#if atprotoSession.auth_method === 'oauth'}
															· {atprotoSession.persisted ? '再起動後もログインを維持' : 'サーバーメモリ内（再起動で再ログイン）'}
														{:else}
															· サーバーメモリ内（再起動で再ログイン）
														{/if}
													</span>
												</div>
												<button class="ghost sm danger" onclick={() => void logoutAtprotoSession()} disabled={atprotoBusy}>ログアウト</button>
											</div>
										{:else}
											<div class="atproto-status-row">
												<span class="vis-tag">未ログイン</span>
												<span class="muted small">Bluesky / AT Protocol にログインすると、投稿先「AT Protocol」が有効になります。</span>
											</div>
										{/if}
									</div>
									{#if !atprotoSession?.connected}
										<div class="atproto-login-box">
											<label class="field">
												Bluesky ハンドル / カスタムドメイン / DID
												<input
													bind:value={atprotoIdentifier}
													placeholder={linkedAtproto ? (linkedAtproto.display_handle || linkedAtproto.identifier) : 'alice.bsky.social / alice.example.com / did:plc:…'}
													autocomplete="username" />
											</label>
											{#if atprotoSession?.oauth_available}
												<div class="composer-row" style="flex-wrap: wrap; align-items: center">
													<button class="primary sm" onclick={() => void startAtprotoOAuth()} disabled={atprotoBusy || !atprotoLoginIdentifier}>
														<Icon name="globe" size={14} /> Bluesky でログイン
													</button>
													<span class="muted small">Bluesky / AT Protocol の認可画面が開き、承認後に KNOTIA へ戻ります。</span>
												</div>
												<p class="muted small">
													{atprotoSession?.persist_enabled
														? 'OAuth ログインはサーバー側に保存され、KNOTIA を再起動しても自動で復元・更新されます。'
														: '現在は管理設定により OAuth セッションは保存されません（再起動後は再ログインが必要です）。'}
												</p>
											{:else}
												<p class="banner info small">
													OAuth ログインは HTTPS の公開インスタンスで利用できます。ローカル開発では下のアプリパスワードでログインしてください。
												</p>
											{/if}
											<details class="integration-help" open={atprotoSession?.oauth_available === false}>
												<summary>アプリパスワードでログイン</summary>
												<div class="token-form">
													<input
														type="password"
														bind:value={atprotoPassword}
														placeholder="PDS パスワード / アプリパスワード"
														autocomplete="current-password" />
													<button class="ghost sm" onclick={createAtprotoSession} disabled={atprotoBusy || !atprotoPassword || !atprotoLoginIdentifier}>
														ログイン
													</button>
												</div>
												<p class="muted small">
													Bluesky では「設定 → アプリパスワード」で発行したパスワードを推奨します。ログイン時に Identity のリンクと PDS セッション作成が自動で行われます。
													トークンはサーバーメモリ内のみで保持され、KNOTIA サーバーの再起動で消えます。
												</p>
											</details>
										</div>
									{/if}
									{#if atprotoStatus}<p class="muted small">{atprotoStatus}</p>{/if}
									<p class="muted small">
										ログイン後は、公開（public）投稿が AT Protocol（PDS）にもクロスポストされ、AT Protocol 投稿への返信・いいね・リポストも行えます。
										投稿先の「AT Protocol」は、リンク済み Identity と PDS セッションが両方有効な場合のみ選択できます。
										テキストは 300 graphemes / 3000 bytes 上限、画像は最大4枚（各2MBまで・ALTテキスト対応）を投稿できます。AT Protocol 投稿の引用（embed）と画像との併用（recordWithMedia）に対応し、動画・音声・投票は未対応です。
									</p>
								</div>
								<div class="settings-card {settingsSub === 'concrnt' ? '' : 'subpage-hidden'}">
									<h2><Icon name="hash" size={16} /> Concrnt</h2>
									<p class="muted small">
										Concrnt クライアントのログイン情報をこのブラウザー（localStorage）にのみ保存します。
										KNOTIA サーバーへは送信されません。対応形式:
										<strong>concrnt-subkey で始まるサブキー文字列</strong>（旧 <code>concurrent-subkey</code> も可・通常はこちらを推奨）、
										<strong>12語のリカバリーフレーズ</strong>（英語 / 日本語）、または旧形式の 64桁 hex マスターキー。
									</p>
									<p class="muted small">
										マスターキーはアカウントのルート鍵です。ActivityPub / Bluesky ブリッジ用の Private Key は
										サーバー運営者がブリッジ用アカウントを作るためのもので、通常ユーザーの投稿には使いません。
										サブキーで署名する場合は <code>concrnt-ecrecover-subkey</code>、マスターキーでは
										<code>concrnt-ecrecover-direct</code> として送信します。
									</p>
									{#if concrntSaved}
										<p class="small">
											<span class="vis-tag">{concrntIdentityKind === 'subkey' ? 'サブキー' : 'マスターキー'}</span>
											設定済み CCID: <code>{concrntIdentityCCID}</code>
											<button class="link-btn" onclick={clearConcrntIdentity}>キーを削除</button>
										</p>
										{#if concrntIdentityDetails}
											<p class="muted small">
												署名形式: <code>{concrntIdentityDetails.proofType}</code>
												{#if concrntIdentityDetails.ckid} · CKID: <code>{concrntIdentityDetails.ckid}</code>{/if}
												{#if concrntIdentityDetails.domain} · domain: <code>{concrntIdentityDetails.domain}</code>{/if}
												· セルフテスト: <span class="vis-tag">{concrntIdentityDetails.selfTest ? 'OK（署名生成）' : 'NG'}</span>
											</p>
										{/if}
										<p class="muted small">このキーはブラウザーに保存済みです（再読み込み後も維持されます）。</p>
									{:else}
										<label class="field">
											Concrnt キー（サブキー / リカバリーフレーズ / 64 hex）
											<input
												type="password"
												bind:value={concrntIdentityKey}
												oninput={() => refreshConcrntDetails()}
												onblur={() => maybeSaveConcrntIdentity()}
												placeholder="concrnt-subkey … / 12語リカバリーフレーズ / 64 hex"
												autocomplete="off" />
										</label>
										<label class="field">
											CCID（空欄ならトークン / キーから取得。サブキーはトークン内のアカウント CCID を使用）
											<input bind:value={concrntIdentityCCID} placeholder="con1..." autocomplete="off" />
										</label>
										<button class="primary sm" onclick={saveConcrntIdentity}>Concrnt キーを保存</button>
										{#if concrntReady}
											<div class="banner info" style="margin-top: 8px">
												キー形式は有効ですが、まだブラウザーに保存されていません。「Concrnt キーを保存」を押すか、入力欄からフォーカスを外すと保存されます。
											</div>
											{#if concrntIdentityDetails}
												<p class="muted small">
													プレビュー — 署名形式: <code>{concrntIdentityDetails.proofType}</code>
													{#if concrntIdentityDetails.ckid} · CKID: <code>{concrntIdentityDetails.ckid}</code>{/if}
													{#if concrntIdentityDetails.domain} · domain: <code>{concrntIdentityDetails.domain}</code>{/if}
													· セルフテスト: <span class="vis-tag">{concrntIdentityDetails.selfTest ? 'OK（署名生成）' : 'NG'}</span>
												</p>
											{/if}
										{/if}
									{/if}
									{#if concrntIdentityNotice}
										<div class="banner info" style="margin-top: 8px">{concrntIdentityNotice}</div>
									{/if}
									<div class="composer-row" style="margin-top: 12px; flex-wrap: wrap">
										<span class="small">
											<strong>投稿先コミュニティ:</strong>
											{concrntTargetCommunity
												? concrntTargetCommunity.name ||
													concrntTargetCommunity.shortname ||
													concrntTargetCommunity.uri
												: '未選択'}
										</span>
										<span class="spacer"></span>
										<button class="ghost sm" onclick={() => void switchView('concrnt')}>
											Concrnt ページで選ぶ
										</button>
									</div>
									{#if concrntTargetCommunity}
										<p class="muted small">{concrntTargetCommunity.uri}</p>
									{/if}
									<p class="muted small">
										コミュニティを選ぶと、ホームの投稿欄から公開投稿をそのコミュニティにも投稿できます。
									</p>
								</div>
								<div class="settings-card {settingsSub === 'matrix' ? '' : 'subpage-hidden'}">
									<h2><Icon name="grid" size={16} /> Matrix（クライアント保持）</h2>
									<p class="muted small">
										Matrix のホームサーバー URL とアクセストークンをこのブラウザー（localStorage）にのみ保存します。
										KNOTIA サーバーには送信されず、ブラウザーから Matrix ホームサーバーへ直接接続します（CORS 必須）。
										公開ルーム・参加済みルームの閲覧、ルーム参加、テキスト／返信／メディア送信に対応します。
										E2EE ルームの復号とフル同期は未対応です。
									</p>
									{#if matrixSession}
										<p class="small">
											<span class="vis-tag">接続済み</span>
											<code>{matrixSession.userId || '(whoami 未取得)'}</code> @ {matrixSession.homeserver}
											<button class="link-btn" onclick={clearMatrixIdentity}>接続を削除</button>
										</p>
										{#if matrixTargetRoom}
											<p class="small">
												ホーム投稿先ルーム: <strong>{matrixTargetRoom.name || matrixTargetRoom.room_id}</strong>
												<span class="muted small">({matrixTargetRoom.room_id})</span>
											</p>
										{:else}
											<p class="muted small">ホーム投稿から Matrix にも投稿するには、Matrix ページでルームを開き「ホームの投稿先にする」を押してください。</p>
										{/if}
									{:else}
										<label class="field">
											Matrix ホームサーバー URL
											<input bind:value={matrixHomeserverInput} placeholder="https://matrix.org" autocomplete="off" />
										</label>
										<label class="field">
											Matrix アクセストークン
											<input
												type="password"
												bind:value={matrixTokenInput}
												placeholder="syt_… / access token"
												autocomplete="off" />
										</label>
										<button class="primary sm" onclick={() => void saveMatrixIdentity()} disabled={matrixBusy}>
											{matrixBusy ? '確認中…' : '接続して保存'}
										</button>
									{/if}
									{#if matrixNotice}
										<div class="banner info" style="margin-top: 8px">{matrixNotice}</div>
									{/if}
									<div class="composer-row" style="margin-top: 12px; flex-wrap: wrap">
										<span class="muted small">アクセストークンは Matrix クライアントのログイン情報から取得できます。</span>
										<span class="spacer"></span>
										<button class="ghost sm" onclick={() => void switchView('matrix')}>Matrix ページを開く</button>
									</div>
								</div>
						</div>
								<div class="settings-card {settingsSub === 'chats' ? '' : 'subpage-hidden'}">
									<h2><Icon name="feedback" size={16} /> チャット連携（Linoa / Fluxer / Zulip）</h2>
									<p class="muted small">
										Linoa などの外部チャットサービスに OAuth でログインし、KNOTIA からコミュニティ・チャンネル・招待・メッセージを管理できます。
										Fluxer / Zulip は将来の連携に向けてプロバイダーを予約済みです。
									</p>
									{#if integrationError}<div class="banner error" role="alert">{integrationError}</div>{/if}
									{#if integrationNotice}<div class="banner info">{integrationNotice}</div>{/if}
									{#if integrationsLoading && !integrationsInfo}
										<p class="muted small">読み込み中…</p>
									{/if}
									{#if linoaProviderInfo}
										<div class="integration-card">
											<div class="integration-head">
												<div class="dm-rail-glyph linoa">L</div>
												<div class="integration-head-main">
													<strong>{linoaProviderInfo.name}</strong>
													<span class="muted small">OAuth 2.0 PKCE · {linoaProviderInfo.scopes?.join(' ') || 'profile read write'}</span>
												</div>
												{#if linoaConnected}<span class="vis-tag">接続済み</span>{:else}<span class="vis-tag">未接続</span>{/if}
											</div>
											<p class="muted small">{linoaProviderInfo.description}</p>
											{#if linoaConnected && linoaConnection}
												<div class="integration-connected">
													<div><span class="muted tiny">アカウント</span><strong>{linoaConnection.external_display_name || linoaConnection.external_handle || '-'}</strong></div>
													<div><span class="muted tiny">ハンドル</span><strong>{linoaConnection.external_handle || '-'}</strong></div>
													<div><span class="muted tiny">サーバー</span><strong>{linoaConnection.server_url}</strong></div>
													<div><span class="muted tiny">スコープ</span><strong>{linoaConnection.scope || '-'}</strong></div>
												</div>
												{#if linoaConnection.needs_reconnect}
													<div class="banner error small">認証の有効期限が切れました。下の「再接続」を押してください。</div>
												{/if}
												<div class="composer-row" style="flex-wrap: wrap; margin-top: 10px">
													<button
														class="primary sm"
														onclick={() => {
															ensureChatServiceVisible('linoa');
															view = 'messages';
															chatSource = 'linoa';
															settingsOpen = false;
															void refreshLinoaCommunities();
														}}>
														Linoa を開く
													</button>
													<button class="ghost sm" onclick={() => void startLinoaConnect()} disabled={integrationBusy}>
														{integrationBusy ? '接続中…' : '再接続'}
													</button>
													<button class="ghost sm danger" onclick={() => void disconnectLinoa()} disabled={integrationBusy}>
														接続を解除
													</button>
												</div>
												<details class="integration-help">
													<summary>別のクライアント / サーバーで再接続する</summary>
													<div class="linoa-connect-form">
														<label class="field">
															Linoa サーバー URL
															<input bind:value={linoaServerUrl} placeholder="https://linoa.example" autocomplete="off" />
														</label>
														<label class="field">
															OAuth クライアント ID
															<input bind:value={linoaClientId} placeholder="cid_…" autocomplete="off" />
														</label>
														{#if linoaProviderInfo.redirect_uri}
															<div class="integration-redirect">
																<span class="muted small">Linoa アプリに登録するリダイレクト URI（完全一致）</span>
																<code>{linoaProviderInfo.redirect_uri}</code>
																<button class="link-btn" onclick={() => void copyToClipboard(linoaProviderInfo?.redirect_uri || '', 'リダイレクト URI をコピーしました')}>コピー</button>
															</div>
														{/if}
													</div>
												</details>
											{:else}
												<div class="linoa-connect-form">
													<label class="field">
														Linoa サーバー URL
														<input bind:value={linoaServerUrl} placeholder="https://linoa.example" autocomplete="off" />
													</label>
													<label class="field">
														OAuth クライアント ID
														<input bind:value={linoaClientId} placeholder="cid_…（Linoa の Developer apps で発行）" autocomplete="off" />
													</label>
													{#if linoaProviderInfo.redirect_uri}
														<div class="integration-redirect">
															<span class="muted small">Linoa アプリに登録するリダイレクト URI（完全一致）</span>
															<code>{linoaProviderInfo.redirect_uri}</code>
															<button class="link-btn" onclick={() => void copyToClipboard(linoaProviderInfo?.redirect_uri || '', 'リダイレクト URI をコピーしました')}>コピー</button>
														</div>
													{/if}
													<div class="composer-row" style="flex-wrap: wrap">
														<button
															class="primary sm"
															onclick={() => void startLinoaConnect()}
															disabled={integrationBusy || !(linoaServerUrl.trim() || linoaProviderInfo.default_server_url) || !(linoaClientId.trim() || linoaProviderInfo.default_client_id)}>
															{integrationBusy ? '接続中…' : 'Linoa にログインして接続'}
														</button>
														{#if linoaProviderInfo.docs_url}
															<a class="ghost sm" href={linoaProviderInfo.docs_url} target="_blank" rel="noreferrer">アプリ登録のドキュメント</a>
														{/if}
													</div>
													<p class="muted small">
														1. Linoa の「Developer apps」で public クライアントを作成（リダイレクト URI は上記を完全一致で登録、スコープは profile / read / write）。
														2. client_id を入力して接続を押すと Linoa の認可画面が開きます。ポップアップがブロックされた場合は同じウィンドウで続行します。
													</p>
													{#if linoaProviderInfo.notes}<p class="muted small">{linoaProviderInfo.notes}</p>{/if}
												</div>
											{/if}
										</div>
									{/if}
									{#if fluxerProviderInfo}
										<div class="integration-card">
											<div class="integration-head">
												<div class="dm-rail-glyph fluxer">F</div>
												<div class="integration-head-main">
													<strong>{fluxerProviderInfo.name}</strong>
													<span class="muted small">Bot トークン / ユーザーセッショントークン</span>
												</div>
												{#if fluxerConnection}<span class="vis-tag">接続済み</span>{:else}<span class="vis-tag">未接続</span>{/if}
											</div>
											<p class="muted small">{fluxerProviderInfo.description}</p>
											{#if fluxerConnection}
												<div class="integration-connected">
													<div><span class="muted tiny">アカウント</span><strong>{fluxerConnection.external_display_name || fluxerConnection.external_handle || '-'}</strong></div>
													<div><span class="muted tiny">ハンドル</span><strong>{fluxerConnection.external_handle || '-'}</strong></div>
													<div><span class="muted tiny">サーバー</span><strong>{fluxerConnection.server_url}</strong></div>
													<div><span class="muted tiny">認証</span><strong>{fluxerConnection.token_kind === 'user' ? 'ユーザーセッション' : 'Bot トークン'}</strong></div>
												</div>
												{#if fluxerConnection.needs_reconnect}
													<div class="banner error small">認証が切れました。トークンを再入力して再接続してください。</div>
												{/if}
												<div class="composer-row" style="flex-wrap: wrap; margin-top: 10px">
													<button
														class="primary sm"
														onclick={() => {
															ensureChatServiceVisible('fluxer');
															view = 'messages';
															chatSource = 'fluxer';
															resetExternalWorkspace();
															settingsOpen = false;
															void loadIntegrations().then(async () => {
																if (activeExternalConnected) await refreshLinoaCommunities();
																scheduleLinoaPoll();
															});
														}}>
														Fluxer を開く
													</button>
													<button class="ghost sm danger" onclick={() => void disconnectFluxer()} disabled={fluxerBusy}>
														接続を解除
													</button>
												</div>
												<details class="integration-help">
													<summary>別のトークン / サーバーで再接続する</summary>
													<div class="linoa-connect-form">
														<label class="field">
															Fluxer サーバー URL
															<input bind:value={fluxerServerUrl} placeholder="https://fluxer.com" autocomplete="off" />
														</label>
														<label class="field">
															トークン種別
															<select bind:value={fluxerTokenKind}>
																<option value="bot">Bot トークン（推奨）</option>
																<option value="user">ユーザーセッショントークン</option>
															</select>
														</label>
														<label class="field">
															Fluxer トークン
															<input type="password" bind:value={fluxerToken} placeholder="<application_id>.<secret>" autocomplete="off" />
														</label>
														<button class="primary sm" onclick={() => void startFluxerConnect()} disabled={fluxerBusy || !fluxerToken.trim()}>
															{fluxerBusy ? '接続中…' : '再接続'}
														</button>
													</div>
												</details>
											{:else}
												<div class="linoa-connect-form">
													<label class="field">
														Fluxer サーバー URL
														<input bind:value={fluxerServerUrl} placeholder="https://fluxer.com" autocomplete="off" />
													</label>
													<label class="field">
														トークン種別
														<select bind:value={fluxerTokenKind}>
															<option value="bot">Bot トークン（推奨）</option>
															<option value="user">ユーザーセッショントークン</option>
														</select>
													</label>
													<label class="field">
														Fluxer トークン
														<input type="password" bind:value={fluxerToken} placeholder="<application_id>.<secret>" autocomplete="off" />
													</label>
													<div class="composer-row" style="flex-wrap: wrap">
														<button
															class="primary sm"
															onclick={() => void startFluxerConnect()}
															disabled={fluxerBusy || !fluxerServerUrl.trim() || !fluxerToken.trim()}>
															{fluxerBusy ? '接続中…' : 'Fluxer に接続'}
														</button>
														{#if fluxerProviderInfo.docs_url}
															<a class="ghost sm" href={fluxerProviderInfo.docs_url} target="_blank" rel="noreferrer">Fluxer API ドキュメント</a>
														{/if}
													</div>
													<p class="muted small">
														Bot トークンは Fluxer の Developer 設定でアプリを作成して取得します（形式: <code>&lt;application_id&gt;.&lt;secret&gt;</code>）。Bot を対象サーバーに招待してください。
														サーバー作成・招待からの参加にはユーザーセッショントークンが必要です。
													</p>
													{#if fluxerProviderInfo.notes}<p class="muted small">{fluxerProviderInfo.notes}</p>{/if}
												</div>
											{/if}
										</div>
									{/if}
									{#if zulipProviderInfo}
										<div class="integration-card">
											<div class="integration-head">
												<div class="dm-rail-glyph zulip">Z</div>
												<div class="integration-head-main">
													<strong>{zulipProviderInfo.name}</strong>
													<span class="muted small">メールアドレス + API キー（Basic 認証）</span>
												</div>
												{#if zulipConnection}<span class="vis-tag">接続済み</span>{:else}<span class="vis-tag">未接続</span>{/if}
											</div>
											<p class="muted small">{zulipProviderInfo.description}</p>
											{#if zulipConnection}
												<div class="integration-connected">
													<div><span class="muted tiny">アカウント</span><strong>{zulipConnection.external_display_name || zulipConnection.external_handle || '-'}</strong></div>
													<div><span class="muted tiny">メール</span><strong>{zulipConnection.external_handle || '-'}</strong></div>
													<div><span class="muted tiny">サーバー</span><strong>{zulipConnection.server_url}</strong></div>
												</div>
												{#if zulipConnection.needs_reconnect}
													<div class="banner error small">認証が必要です。メールと API キーを再入力してください。</div>
												{/if}
												<div class="composer-row" style="flex-wrap: wrap; margin-top: 10px">
													<button
														class="primary sm"
														onclick={() => {
															ensureChatServiceVisible('zulip');
															view = 'messages';
															chatSource = 'zulip';
															resetZulipWorkspace();
															settingsOpen = false;
															void loadIntegrations().then(async () => {
																if (zulipConnected) await loadZulipWorkspace();
																scheduleZulipPoll();
															});
														}}>
														Zulip を開く
													</button>
													<button class="ghost sm danger" onclick={() => void disconnectZulip()} disabled={zulipBusy}>
														接続を解除
													</button>
												</div>
												<details class="integration-help">
													<summary>別のアカウント / サーバーで再接続する</summary>
													<div class="linoa-connect-form">
														<label class="field">
															Zulip サーバー URL
															<input bind:value={zulipServerUrl} placeholder="https://your-org.zulipchat.com" autocomplete="off" />
														</label>
														<label class="field">
															メールアドレス
															<input bind:value={zulipEmail} placeholder="bot@your-org.zulipchat.com" autocomplete="off" />
														</label>
														<label class="field">
															API キー
															<input type="password" bind:value={zulipApiKey} placeholder="Zulip API キー" autocomplete="off" />
														</label>
														<button class="primary sm" onclick={() => void startZulipConnect()} disabled={zulipBusy || !zulipEmail.trim() || !zulipApiKey.trim()}>
															{zulipBusy ? '接続中…' : '再接続'}
														</button>
													</div>
												</details>
											{:else}
												<div class="linoa-connect-form">
													<label class="field">
														Zulip サーバー URL
														<input bind:value={zulipServerUrl} placeholder="https://your-org.zulipchat.com" autocomplete="off" />
													</label>
													<label class="field">
														メールアドレス（ユーザーまたは Bot）
														<input bind:value={zulipEmail} placeholder="bot@your-org.zulipchat.com" autocomplete="off" />
													</label>
													<label class="field">
														API キー
														<input type="password" bind:value={zulipApiKey} placeholder="Zulip API キー" autocomplete="off" />
													</label>
													<div class="composer-row" style="flex-wrap: wrap">
														<button
															class="primary sm"
															onclick={() => void startZulipConnect()}
															disabled={zulipBusy || !zulipServerUrl.trim() || !zulipEmail.trim() || !zulipApiKey.trim()}>
															{zulipBusy ? '接続中…' : 'Zulip に接続'}
														</button>
														{#if zulipProviderInfo.docs_url}
															<a class="ghost sm" href={zulipProviderInfo.docs_url} target="_blank" rel="noreferrer">Zulip API ドキュメント</a>
														{/if}
													</div>
													<p class="muted small">
														API キーは Zulip の「設定 → アカウントとプライバシー → API キー」で取得できます。
														Bot を使う場合は Bot のメールアドレスと API キーを入力してください。
													</p>
													{#if zulipProviderInfo.notes}<p class="muted small">{zulipProviderInfo.notes}</p>{/if}
												</div>
											{/if}
										</div>
									{/if}
									{#each integrationsInfo?.providers?.filter((p) => p.status === 'planned') ?? [] as provider (provider.id)}
										<div class="integration-card planned">
											<div class="integration-head">
												<div class="dm-rail-glyph {provider.id}">{provider.name.slice(0, 1)}</div>
												<div class="integration-head-main">
													<strong>{provider.name}</strong>
													<span class="muted small">{provider.auth_type || '準備中'}</span>
												</div>
												<span class="vis-tag">準備中</span>
											</div>
											<p class="muted small">{provider.description}</p>
											{#if provider.planned_capabilities?.length}
												<div class="chips">
													{#each provider.planned_capabilities as cap}<span class="chip mini">{cap}</span>{/each}
												</div>
											{/if}
											{#if provider.notes}<p class="muted small">{provider.notes}</p>{/if}
										</div>
									{/each}
								</div>
					{:else if settingsSection === 'security'}
						<div class="window-section">
								<div class="settings-card {settingsSub === 'twofactor' ? '' : 'subpage-hidden'}">
									<h2><Icon name="shield" size={16} /> 2段階認証（TOTP）</h2>
									<p class="muted small">
										認証アプリ（Google Authenticator、1Password など）の6桁コードをパスワードログイン時に要求します。
										パスキーでログインする場合は追加のコードは不要です。
									</p>
									{#if twoFactorNotice}
										<div class="banner info" style="margin: 8px 0" role="status">{twoFactorNotice}</div>
									{/if}
									{#if twoFactorRecoveryCodes.length > 0}
										<div class="twofactor-recovery-box">
											<strong>リカバリーコード（この画面でのみ表示されます）</strong>
											<p class="muted small">
												認証アプリを紛失した場合に1回ずつ使用できます。安全な場所に保存してください。
											</p>
											<div class="twofactor-code-grid">
												{#each twoFactorRecoveryCodes as recoveryCode (recoveryCode)}
													<code>{recoveryCode}</code>
												{/each}
											</div>
											<div class="composer-row" style="gap: 8px; margin-top: 8px; flex-wrap: wrap">
												<button
													class="ghost sm"
													type="button"
													onclick={() =>
														void copyTwoFactorText(
															twoFactorRecoveryCodes.join('\n'),
															'リカバリーコードをコピーしました'
														)}>
													すべてコピー
												</button>
												<button class="ghost sm" type="button" onclick={() => (twoFactorRecoveryCodes = [])}>
													閉じる
												</button>
											</div>
										</div>
									{/if}
									{#if twoFactorStatus?.totp_enabled}
										<div class="twofactor-status-row">
											<span class="vis-tag webhook-enabled">有効</span>
											<span class="muted small">
												残りリカバリーコード: {twoFactorStatus.recovery_codes_remaining} 件
											</span>
										</div>
										<p class="muted small">
											無効にするにはパスワードと、現在の認証コードまたはリカバリーコードを入力してください。
										</p>
										<div class="twofactor-disable-form">
											<label class="field">
												パスワード
												<input
													type="password"
													bind:value={twoFactorDisablePassword}
													autocomplete="current-password" />
											</label>
											<label class="field">
												認証コード / リカバリーコード
												<input
													bind:value={twoFactorDisableCode}
													autocomplete="one-time-code"
													placeholder="123456 または ABCDE-FGHIJ"
													spellcheck="false" />
											</label>
											<button
												class="ghost sm"
												type="button"
												onclick={() => void disableTwoFactor()}
												disabled={twoFactorDisableBusy ||
													!twoFactorDisablePassword ||
													!twoFactorDisableCode.trim()}>
												{twoFactorDisableBusy ? '無効化中…' : '2段階認証を無効にする'}
											</button>
										</div>
										<div class="twofactor-regen-section">
											<p class="muted small">
												リカバリーコードを再発行すると、以前のコードはすべて無効になります。パスワードと現在の認証コードまたはリカバリーコードで確認します。
											</p>
											{#if twoFactorRegenOpen}
												<div class="twofactor-disable-form">
													<label class="field">
														パスワード
														<input
															type="password"
															bind:value={twoFactorRegenPassword}
															autocomplete="current-password" />
													</label>
													<label class="field">
														認証コード / リカバリーコード
														<input
															bind:value={twoFactorRegenCode}
															autocomplete="one-time-code"
															placeholder="123456 または ABCDE-FGHIJ"
															spellcheck="false" />
													</label>
												</div>
												<div class="twofactor-regen-actions">
													<button
														class="ghost sm"
														type="button"
														onclick={() => void regenerateRecoveryCodes()}
														disabled={twoFactorRegenBusy ||
															!twoFactorRegenPassword ||
															!twoFactorRegenCode.trim()}>
														{twoFactorRegenBusy ? '再発行中…' : 'リカバリーコードを再発行'}
													</button>
													<button
														class="ghost sm"
														type="button"
														onclick={() => {
															twoFactorRegenOpen = false;
															twoFactorRegenPassword = '';
															twoFactorRegenCode = '';
														}}
														disabled={twoFactorRegenBusy}>
														キャンセル
													</button>
												</div>
											{:else}
												<button
													class="ghost sm"
													type="button"
													onclick={() => {
														twoFactorRegenOpen = true;
														twoFactorNotice = '';
													}}>
													リカバリーコードを再発行…
												</button>
											{/if}
										</div>
									{:else if twoFactorSetupData}
										<div class="twofactor-setup">
											<p class="muted small">
												認証アプリに次のシークレットを登録するか、otpauth URI をインポートしてください（有効期限:
												{new Date(twoFactorSetupData.expires_at).toLocaleString('ja-JP')}）。
											</p>
											{#if twoFactorSetupData.qr_svg}
												<div class="twofactor-qr" aria-label="TOTP QR コード">{@html twoFactorSetupData.qr_svg}</div>
											{/if}
											<div class="field">
												シークレット
												<div class="twofactor-copy-row">
													<code>{twoFactorSetupData.secret}</code>
													<button
														class="ghost sm"
														type="button"
														onclick={() =>
															void copyTwoFactorText(
																twoFactorSetupData?.secret ?? '',
																'シークレットをコピーしました'
															)}>
														コピー
													</button>
												</div>
											</div>
											<div class="field">
												otpauth URI
												<div class="twofactor-copy-row">
													<code class="twofactor-uri">{twoFactorSetupData.otpauth_url}</code>
													<button
														class="ghost sm"
														type="button"
														onclick={() =>
															void copyTwoFactorText(
																twoFactorSetupData?.otpauth_url ?? '',
																'otpauth URI をコピーしました'
															)}>
														コピー
													</button>
												</div>
											</div>
											<label class="field">
												認証アプリに表示された6桁コード
												<input
													bind:value={twoFactorSetupCode}
													maxlength="6"
													inputmode="numeric"
													autocomplete="one-time-code"
													placeholder="123456" />
											</label>
											<div class="composer-row" style="gap: 8px; flex-wrap: wrap">
												<button
													class="primary sm"
													type="button"
													onclick={() => void confirmTwoFactorSetup()}
													disabled={twoFactorSetupBusy || !twoFactorSetupCode.trim()}>
													{twoFactorSetupBusy ? '確認中…' : '確認して有効にする'}
												</button>
												<button
													class="ghost sm"
													type="button"
													onclick={() => {
														twoFactorSetupData = null;
														twoFactorSetupCode = '';
													}}
													disabled={twoFactorSetupBusy}>
													キャンセル
												</button>
											</div>
										</div>
									{:else}
										<div class="twofactor-status-row">
											<span class="vis-tag webhook-disabled">無効</span>
											{#if twoFactorStatus?.setup_pending}
												<span class="muted small">セットアップ途中</span>
											{/if}
										</div>
										<button
											class="primary sm"
											type="button"
											onclick={() => void startTwoFactorSetup()}
											disabled={twoFactorSetupBusy}>
											{twoFactorSetupBusy ? '準備中…' : '2段階認証をセットアップ'}
										</button>
									{/if}
								</div>
								<div class="settings-card {settingsSub === 'sessions' ? '' : 'subpage-hidden'}">
									<h2><Icon name="shield" size={16} /> セッション・端末</h2>
									<p class="muted small">
										このアカウントでログイン中のセッション一覧です。新しい端末からのログインには「新しい端末」、信頼した端末には「信頼済み」が表示されます。見覚えのないセッションは失効させてください。
									</p>
									<div class="session-toolbar">
										<button class="ghost sm" type="button" onclick={() => void loadSessions()} disabled={sessionsBusy}>
											更新
										</button>
										<button
											class="ghost sm"
											type="button"
											onclick={() => void revokeOtherSessions()}
											disabled={sessionsBusy || sessions.filter((sess) => !sess.current).length === 0}>
											他のセッションをすべて失効
										</button>
									</div>
									{#if sessions.length === 0}
										<p class="muted small">セッション情報を取得できませんでした。</p>
									{/if}
									{#each sessions as sess (sess.id)}
										<div class="session-row {sess.current ? 'current' : ''}">
											<div class="session-row-main">
												<div class="session-title">
													<strong>{sessionDeviceLabel(sess.user_agent)}</strong>
													{#if sess.current}
														<span class="vis-tag webhook-enabled">現在のセッション</span>
													{/if}
													{#if sess.trusted}
														<span class="vis-tag webhook-enabled">信頼済み</span>
													{/if}
													{#if sess.new_device && !sess.trusted}
														<span class="vis-tag session-tag-warn">新しい端末</span>
													{/if}
												</div>
												<div class="muted small session-meta">
													IP: {sess.ip || '不明'} · 作成: {new Date(sess.created_at).toLocaleString('ja-JP')}
													{#if sess.last_used_at}
														· 最終利用: {new Date(sess.last_used_at).toLocaleString('ja-JP')}
													{/if}
													· 期限: {new Date(sess.expires_at).toLocaleString('ja-JP')}
												</div>
												{#if sess.user_agent}
													<div class="muted tiny session-ua">{sess.user_agent}</div>
												{/if}
											</div>
											<div class="session-row-actions">
												<button
													class="ghost sm"
													type="button"
													onclick={() => void toggleSessionTrust(sess)}
													disabled={sessionsBusy}>
													{sess.trusted ? '信頼を解除' : '信頼済みにする'}
												</button>
												{#if !sess.current}
													<button
														class="ghost sm"
														type="button"
														onclick={() => void revokeSessionById(sess.id)}
														disabled={sessionsBusy}>
														失効
													</button>
												{/if}
											</div>
										</div>
									{/each}
								</div>
								<div class="settings-card {settingsSub === 'passkeys' ? '' : 'subpage-hidden'}">
									<h2><Icon name="lock" size={16} /> パスキー（WebAuthn）</h2>
									{#if !passkeysEnabled}
										<p class="muted small">
											サーバーでパスキーが有効化されていません（`KNOTIA_RPID` / `KNOTIA_RP_ORIGINS` を確認）。
										</p>
									{:else}
										<p class="muted small">
											Face ID / Touch ID / Windows Hello / セキュリティキーでログインできます。パスワードと併用可能です。
										</p>
										{#each passkeys as pk (pk.id)}
											<div class="admin-row">
												<div class="admin-row-main">
													<div><strong>{pk.name || 'Passkey'}</strong></div>
													<div class="muted small">登録: {timeAgo(pk.created_at)}</div>
												</div>
												<button class="ghost sm" onclick={() => removePasskey(pk.id)} disabled={passkeyBusy}>削除</button>
											</div>
										{/each}
										{#if passkeys.length === 0}
											<p class="muted small">登録済みのパスキーはありません。</p>
										{/if}
										<button class="primary sm" onclick={addPasskey} disabled={passkeyBusy} style="margin-top: 10px">
											パスキーを追加
										</button>
									{/if}
								</div>
								<div class="settings-card {settingsSub === 'email' ? '' : 'subpage-hidden'}">
									<h2><Icon name="mail" size={16} /> メールアドレス</h2>
									<p class="muted small">
										メールアドレスを登録・確認すると、ログイン成功時にログイン通知メールを受け取れます。確認コードは登録したアドレスに送信されます（SMTP 設定は管理者が行います）。
									</p>
									{#if emailNotice}<div class="banner info" style="margin-bottom: 10px">{emailNotice}</div>{/if}
									{#if emailError}<div class="banner error" role="alert" style="margin-bottom: 10px">{emailError}</div>{/if}
									{#if emailStatus?.verified && emailStatus.email}
										<div class="identity-row">
											<span>
												<strong>{emailStatus.email}</strong>
												<span class="vis-tag">確認済み</span>
											</span>
											<button class="ghost sm danger" type="button" onclick={() => void removeAccountEmail()} disabled={emailBusy}>
												削除
											</button>
										</div>
										{#if emailStatus.pending_email}
											<p class="muted small">変更待ち: {emailStatus.pending_email}（確認コードを入力してください）</p>
										{/if}
										<div class="email-notify-section">
											<h3>メール通知</h3>
											<p class="muted small">
												確認済みメールアドレスに、選択したイベントの通知メールを送信します。ログイン通知メールもここで切り替えられます。
											</p>
											<label class="field email-frequency-field">
												配信頻度
												<select bind:value={emailFrequency}>
													<option value="instant">即時（通知ごとに送信）</option>
													<option value="hourly">1時間ごとにまとめる</option>
													<option value="daily">1日ごとにまとめる</option>
												</select>
												<span class="muted small">
													まとめ配信では、最初の通知から設定時間が経過したときに一覧を1通で送信します。ログイン通知は常に即時送信されます。
												</span>
											</label>
											<div class="email-quiet-section">
												<label class="check-label email-notify-item">
													<input type="checkbox" bind:checked={emailQuietHours.enabled} />
													<span>
														<strong>おやすみ時間（静音時間帯）</strong>
														<span class="muted small">
															指定した時間帯は通知メールを送信せず、終了後にまとめて送信します。
														</span>
													</span>
												</label>
												<div class="email-quiet-times">
													<label class="field">
														開始
														<input
															type="time"
															bind:value={emailQuietHours.start}
															disabled={!emailQuietHours.enabled} />
													</label>
													<span class="email-quiet-sep">〜</span>
													<label class="field">
														終了
														<input
															type="time"
															bind:value={emailQuietHours.end}
															disabled={!emailQuietHours.enabled} />
													</label>
													<span class="muted small email-quiet-tz">
														タイムゾーン: {emailTimezoneLabel(browserTimezoneOffsetMinutes())}
													</span>
												</div>
												<p class="muted small">
													ログイン通知メールはおやすみ時間中も即時送信されます。まとめ配信と併用する場合は、まとめ時間とおやすみ時間の両方が過ぎてから送信されます。
												</p>
											</div>
											<h3>メール通知するイベント</h3>
											<div class="email-notify-grid">
												{#each PUSH_PREF_TYPES as pref (pref.key)}
													<label class="check-label email-notify-item">
														<input
															type="checkbox"
															checked={emailNotifyTypes[pref.key] ?? false}
															onchange={(e) =>
																(emailNotifyTypes = {
																	...emailNotifyTypes,
																	[pref.key]: (e.currentTarget as HTMLInputElement).checked
																})} />
														<span>
															<strong>{pref.label}</strong>
															<span class="muted small">{pref.description}</span>
														</span>
													</label>
												{/each}
											</div>
											<div class="email-notify-actions">
												<button
													class="primary sm"
													type="button"
													onclick={() => void saveEmailNotifyPreferences()}
													disabled={emailPrefsBusy}>
													{emailPrefsBusy ? '保存中…' : 'メール通知設定を保存'}
												</button>
												<button
													class="ghost sm"
													type="button"
													onclick={() => void sendEmailTest()}
													disabled={emailTestBusy}>
													{emailTestBusy ? '送信中…' : 'テストメールを送信'}
												</button>
											</div>
										</div>
									{:else if emailStatus?.pending_email}
										<p class="muted small">確認待ち: <strong>{emailStatus.pending_email}</strong> — 届いた6桁の確認コードを入力してください。</p>
									{:else}
										<p class="muted small">メールアドレスは登録されていません。</p>
									{/if}
									<div class="email-form">
										<label class="field">
											メールアドレス
											<input type="email" bind:value={emailInput} placeholder="you@example.com" autocomplete="email" />
										</label>
										<button class="primary sm" type="button" onclick={() => void sendEmailVerification()} disabled={emailBusy || !emailInput.trim()}>
											{emailBusy ? '送信中…' : '確認コードを送信'}
										</button>
									</div>
									{#if emailStatus?.pending_email}
										<div class="email-form">
											<label class="field">
												確認コード（6桁）
												<input bind:value={emailCode} maxlength="6" inputmode="numeric" placeholder="123456" autocomplete="one-time-code" />
											</label>
											<button class="primary sm" type="button" onclick={() => void verifyAccountEmailCode()} disabled={emailBusy || emailCode.trim().length === 0}>
												確認する
											</button>
										</div>
									{/if}
									<p class="muted small">
										ログイン通知メールは、確認済みのメールアドレスがある場合にログイン成功時へ送信されます。メールアドレスは公開プロフィールには表示されません。
									</p>
								</div>
								<div class="settings-card {settingsSub === 'tokens' ? '' : 'subpage-hidden'}">
									<h2><Icon name="key" size={16} /> API トークン</h2>
									<p class="muted small">
										トークンには読み取り専用・読み書き・フルアクセス（管理API含む）の権限と有効期限を設定できます。
										トークンからは認証情報の管理（トークン・パスキー・2段階認証・セッション）は行えません。
									</p>
									<div class="token-form token-form-extended">
										<input bind:value={tokenName} placeholder="トークン名（例: cli）" />
										<select bind:value={tokenScopesPreset} aria-label="トークン権限">
											<option value="read">読み取り専用 (read)</option>
											<option value="write">読み書き (read + write)</option>
											{#if me?.role === 'admin' || me?.role === 'moderator' || me?.role === 'operator'}
												<option value="admin">フルアクセス（管理API含む）</option>
											{/if}
										</select>
										<select bind:value={tokenExpiryDays} aria-label="トークン有効期限">
											<option value="30">30日</option>
											<option value="90">90日</option>
											<option value="365">1年</option>
											<option value="0">無期限</option>
										</select>
										<input
											class="token-ip-input"
											bind:value={tokenAllowedIps}
											placeholder="許可 IP / CIDR（任意・カンマ区切り）"
											aria-label="許可 IP / CIDR"
											spellcheck="false" />
										<button class="primary sm" onclick={createToken} disabled={busy}>作成</button>
									</div>
									<p class="muted small token-ip-hint">
										許可 IP / CIDR を指定すると、その範囲からのリクエストのみトークンを利用できます（例:
										203.0.113.0/24, 198.51.100.7）。空欄ならどこからでも利用できます。
									</p>
									{#if newToken}
										<div class="token-reveal">
											<p>このトークンは一度だけ表示されます。安全な場所に保管してください。</p>
											<code>{newToken}</code>
										</div>
									{/if}
									{#each tokens as t (t.id)}
										<div class="token-item">
											<div class="identity-row token-row">
												<div class="token-row-main">
													<span>
														<strong>{t.name}</strong>
														<span class="muted small">{t.prefix}…</span>
													</span>
													<span class="muted small">
														権限: {tokenScopeLabel(t.scopes)}
														{#if t.expires_at}
															· 期限: {new Date(t.expires_at).toLocaleString('ja-JP')}{#if tokenIsExpired(t)}（期限切れ）{/if}
														{/if}
														{#if t.allowed_ips?.length}
															· IP制限: {t.allowed_ips.join(', ')}
														{/if}
														{#if t.last_used_at}
															· 最終利用: {timeAgo(t.last_used_at)}
														{/if}
													</span>
												</div>
												<div class="token-row-actions">
													<button
														class="ghost sm"
														type="button"
														onclick={() => startTokenEdit(t)}
														disabled={busy || editingTokenId === t.id}>
														編集
													</button>
													<button
														class="ghost sm"
														onclick={() => void rotateToken(t.id, t.name)}
														disabled={busy}>
														再発行
													</button>
													<button class="ghost sm" onclick={() => void revokeToken(t.id)} disabled={busy}>
														失効
													</button>
												</div>
											</div>
											{#if editingTokenId === t.id}
												<div class="token-edit-panel">
													<div class="token-form token-form-extended">
														<input bind:value={editTokenName} placeholder="トークン名" aria-label="トークン名" />
														<select bind:value={editTokenScopes} aria-label="トークン権限">
															<option value="read">読み取り専用 (read)</option>
															<option value="write">読み書き (read + write)</option>
															{#if me?.role === 'admin' || me?.role === 'moderator' || me?.role === 'operator'}
																<option value="admin">フルアクセス（管理API含む）</option>
															{/if}
															{#if editTokenLegacy}
																<option value="legacy">フルアクセス（旧形式・scopes なし）</option>
															{/if}
														</select>
														<select bind:value={editTokenExpiry} aria-label="有効期限の変更">
															<option value="keep">有効期限を変更しない</option>
															<option value="30">30日後に更新</option>
															<option value="90">90日後に更新</option>
															<option value="365">1年後に更新</option>
															<option value="0">無期限にする</option>
														</select>
														<input
															class="token-ip-input"
															bind:value={editTokenAllowedIps}
															placeholder="許可 IP / CIDR（任意・カンマ区切り）"
															aria-label="編集: 許可 IP / CIDR"
															spellcheck="false" />
													</div>
													<div class="token-edit-actions">
														<button
															class="primary sm"
															type="button"
															onclick={() => void saveTokenEdit(t.id)}
															disabled={busy}>
															{busy ? '保存中…' : '変更を保存'}
														</button>
														<button
															class="ghost sm"
															type="button"
															onclick={() => cancelTokenEdit()}
															disabled={busy}>
															キャンセル
														</button>
													</div>
												</div>
											{/if}
										</div>
									{/each}
									{#if tokens.length === 0}
										<p class="muted small">API トークンはありません。</p>
									{/if}
								</div>
						</div>
					{:else if settingsSection === 'safety'}
						<div class="window-section">
							<div class="settings-card {settingsSub === 'mute-keywords' ? '' : 'subpage-hidden'}">
								<h2><Icon name="bellOff" size={16} /> ミュートしたキーワード</h2>
								<p class="muted small">
									投稿本文またはコンテンツ警告にキーワードを含む投稿を、タイムライン・検索・通知・ブックマークから非表示にします（ローカル設定）。
								</p>
								<form
									class="token-form"
									onsubmit={(e) => {
										e.preventDefault();
										void addMuteKeyword();
									}}>
									<input bind:value={muteKeywordInput} maxlength="100" placeholder="ミュートするキーワード" />
									<button class="primary sm" type="submit" disabled={safetyBusy || !muteKeywordInput.trim()}>
										追加
									</button>
								</form>
								{#each mutedKeywords as m (m.id)}
									<div class="identity-row">
										<span>{m.keyword}</span>
										<button class="ghost sm" onclick={() => removeMute(m)} disabled={safetyBusy}>解除</button>
									</div>
								{/each}
								{#if mutedKeywords.length === 0}
									<p class="muted small">ミュートしたキーワードはありません。</p>
								{/if}
							</div>
							<div class="settings-card {settingsSub === 'mute-threads' ? '' : 'subpage-hidden'}">
								<h2><Icon name="threadMute" size={16} /> ミュートした会話</h2>
								<p class="muted small">
									投稿の会話ミュートボタンから追加できます。会話のルート投稿と返信は、タイムライン・検索・通知・ブックマークから非表示になります（ローカル設定）。
								</p>
								{#each mutedThreads as m (m.id)}
									<div class="identity-row">
										<span>
											<strong>{m.post_preview || m.post_id}</strong>
											<span class="muted small">会話 ID: {m.post_id}</span>
										</span>
										<button class="ghost sm" onclick={() => removeMute(m)} disabled={safetyBusy}>解除</button>
									</div>
								{/each}
								{#if mutedThreads.length === 0}
									<p class="muted small">ミュートした会話はありません。</p>
								{/if}
							</div>
							<div class="settings-card {settingsSub === 'mute-accounts' ? '' : 'subpage-hidden'}">
								<h2><Icon name="bellOff" size={16} /> ミュートしたアカウント</h2>
								<p class="muted small">
									投稿のミュートボタンから追加できます。ミュートしたアカウントの投稿は一覧に表示されなくなります。
								</p>
								{#each mutedAccounts as m (m.id)}
									<div class="identity-row">
										<span>
											<strong>{m.display_name || m.handle || m.target_id}</strong>
											<span class="muted small">{m.handle || m.target_id}</span>
										</span>
										<button class="ghost sm" onclick={() => removeMute(m)} disabled={safetyBusy}>解除</button>
									</div>
								{/each}
								{#if mutedAccounts.length === 0}
									<p class="muted small">ミュートしたアカウントはありません。</p>
								{/if}
							</div>
							<div class="settings-card {settingsSub === 'blocks' ? '' : 'subpage-hidden'}">
								<h2><Icon name="shield" size={16} /> ブロックしたアカウント</h2>
								<p class="muted small">
									ブロックは双方向に投稿を非表示にし、フォロー・返信・リアクション・投票を拒否します（ローカル設定。相手のインスタンスには通知されません）。
								</p>
								{#each blockedAccounts as b (b.id)}
									<div class="identity-row">
										<span>
											<strong>{b.display_name || b.handle || b.target_id}</strong>
											<span class="muted small">{b.handle || b.target_id}</span>
										</span>
										<button class="ghost sm" onclick={() => removeBlock(b)} disabled={safetyBusy}>解除</button>
									</div>
								{/each}
								{#if blockedAccounts.length === 0}
									<p class="muted small">ブロックしたアカウントはありません。</p>
								{/if}
							</div>
						</div>
					{:else if settingsSection === 'protocols'}
						<div class="window-section">
								<div class="settings-card {settingsSub === 'timeline' ? '' : 'subpage-hidden'}">
									<h2><Icon name="globe" size={16} /> タイムライン表示</h2>
									<p class="muted small">
										ホームのタイムラインに表示する投稿のプロトコルを絞り込みます。カスタム連合タブを開いている間は、そのタブの設定が優先されます。
									</p>
									<div class="chips">
										{#each FILTERS as f}
											<button
												class="chip mini {filterProtocol === f.value ? 'active' : ''}"
												onclick={() => void setFilter(f.value)}>
												{f.label}
											</button>
										{/each}
									</div>
									<p class="muted small" style="margin-top: 8px">
										現在: {FILTERS.find((f) => f.value === filterProtocol)?.label ?? 'すべて'}
									</p>
								</div>
								<div class="settings-card {settingsSub === 'capabilities' ? '' : 'subpage-hidden'}">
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
									<div class="settings-card {settingsSub === 'deliveries' ? '' : 'subpage-hidden'}">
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
							</div>
					{:else if settingsSection === 'notifications'}
						<div class="window-section">
							<div class="settings-card">
								<h2><Icon name="bell" size={16} /> Web Push 通知</h2>
								<p class="muted small">
									KNOTIA を閉じていても、スマートフォンや PC のブラウザー／PWA に通知を届けます。
									通知の購読状態とブラウザーの許可は端末ごとに管理されます。
								</p>
								{#if !pushSupported}
									<p class="muted small">このブラウザーは Web Push 通知に対応していません。</p>
								{:else if pushConfig && !pushConfig.enabled}
									<p class="muted small">このインスタンスでは Web Push 通知が無効になっています。</p>
								{:else}
									<div class="push-status-grid">
										<div>
											<span class="muted small">ブラウザーの通知許可</span>
											<strong>{pushPermissionLabel()}</strong>
										</div>
										<div>
											<span class="muted small">このデバイス</span>
											<strong>{pushCurrentEndpoint ? '通知登録済み' : '未登録'}</strong>
										</div>
									</div>
									<div class="composer-row" style="flex-wrap: wrap; gap: 8px">
										{#if pushCurrentEndpoint}
											<button class="primary sm" onclick={() => void sendTestPush()} disabled={pushBusy}>
												{pushBusy ? '送信中…' : 'テスト通知を送信'}
											</button>
											<button class="ghost sm danger" onclick={() => void disableWebPush()} disabled={pushBusy}>
												このデバイスの通知を解除
											</button>
										{:else}
											<button class="primary sm" onclick={() => void enableWebPush()} disabled={pushBusy || !pushConfig?.enabled}>
												{pushBusy ? '設定中…' : '通知を有効にする'}
											</button>
										{/if}
										<button class="ghost sm" onclick={() => void loadPushSettings()} disabled={pushBusy}>
											状態を更新
										</button>
									</div>
									<p class="muted small">
										iPhone / iPad ではホーム画面に追加した KNOTIA（iOS 16.4 以降）で通知を利用できます。
										通知許可を一度拒否した場合は、ブラウザーのサイト設定から許可に戻してください。
									</p>
								{/if}
							</div>

							<div class="settings-card">
								<h2>通知するイベント</h2>
								<p class="muted small">Web Push で通知するイベントを選択します。アプリ内の通知一覧には設定に関係なくすべて記録されます。</p>
								<div class="push-type-grid">
									{#each PUSH_PREF_TYPES as pref (pref.key)}
										<label class="check-label push-type-item">
											<input
												type="checkbox"
												checked={pushPrefs[pref.key] !== false}
												onchange={(e) => togglePushPref(pref.key, e.currentTarget.checked)} />
											<span>
												<strong>{pref.label}</strong>
												<span class="muted small">{pref.description}</span>
											</span>
										</label>
									{/each}
								</div>
								<div class="composer-row">
									<span class="spacer"></span>
									<button class="primary sm" onclick={() => void savePushPreferences()} disabled={pushPrefsSaving}>
										{pushPrefsSaving ? '保存中…' : '通知設定を保存'}
									</button>
								</div>
							</div>

							<div class="settings-card">
								<h2>登録済みのデバイス（{pushSubscriptionsList.length}）</h2>
								{#each pushSubscriptionsList as sub (sub.id)}
									<div class="admin-row push-device-row">
										<div class="admin-row-main">
											<div>
												<strong>{pushEndpointHost(sub.endpoint)}</strong>
												{#if sub.endpoint === pushCurrentEndpoint}<span class="vis-tag">このデバイス</span>{/if}
												{#if (sub.failure_count ?? 0) > 0}<span class="vis-tag admin-tag-danger">失敗 {sub.failure_count}</span>{/if}
											</div>
											<div class="muted small">
												登録: {new Date(sub.created_at).toLocaleString('ja-JP')}
												{#if sub.last_used_at} · 最終配信: {new Date(sub.last_used_at).toLocaleString('ja-JP')}{/if}
											</div>
											{#if sub.user_agent}<div class="muted small push-ua">{sub.user_agent}</div>{/if}
										</div>
										<button class="ghost sm danger" onclick={() => void removePushSubscription(sub)} disabled={pushBusy}>
											削除
										</button>
									</div>
								{:else}
									<p class="muted small">登録されているデバイスはありません。</p>
								{/each}
							</div>
						</div>
										{:else if settingsSection === 'media'}
						<div class="window-section">
							<div class="settings-card">
								<h2><Icon name="image" size={16} /> メディアライブラリ</h2>
								<p class="muted small">
									アップロードした画像・動画・音声の一覧です。ストレージ:
									{mediaStorage === 's3'
										? 'S3 互換オブジェクトストレージ'
										: mediaStorage === 'local'
											? 'ローカルディスク'
											: '未設定'}。
								</p>
								{#if mediaLibraryNotice}<div class="banner info" style="margin-bottom: 10px">{mediaLibraryNotice}</div>{/if}
								{#each ownMedia as item (item.id)}
									<div class="admin-row">
										<div class="admin-row-main">
											{#if item.content_type.startsWith('image/')}
												<img
													src={item.url}
													alt={item.filename || item.id}
													style="width: 64px; height: 64px; object-fit: cover; border-radius: 8px; flex-shrink: 0" />
											{:else if item.content_type.startsWith('video/')}
												<video
													src={item.url}
													muted
													style="width: 64px; height: 64px; object-fit: cover; border-radius: 8px; flex-shrink: 0"></video>
											{:else if item.content_type.startsWith('audio/')}
												<audio src={item.url} controls style="max-width: 180px"></audio>
											{/if}
											<div>
												<strong>{item.filename || item.id}</strong>
												<div class="muted small">
													{item.content_type} · {formatMediaSize(item.size)}{item.width
														? ` · ${item.width}×${item.height}`
														: ''} · {timeAgo(item.created_at)}
												</div>
												<div class="muted small">
													<a href={item.url} target="_blank" rel="noopener">{item.url}</a>
												</div>
											</div>
										</div>
										<button class="ghost sm" onclick={() => deleteOwnMedia(item)} disabled={mediaBusy}>削除</button>
									</div>
								{/each}
								{#if ownMedia.length === 0}
									<p class="muted small">まだアップロードしたメディアはありません。</p>
								{/if}
							</div>
						</div>
					{:else if settingsSection === 'data'}
						<div class="window-section">
							<div class="settings-card {settingsSub === 'move' ? '' : 'subpage-hidden'}">
								<h2><Icon name="user" size={16} /> アカウント移行（Move）</h2>
								{#if me.moved_to_handle}
									<p class="muted small">
										このアカウントは <strong>{me.moved_to_handle}</strong> へ移行済みです。
										移行先アカウントで投稿・操作を続けてください。
									</p>
								{:else}
									<p class="muted small">
										別の KNOTIA アカウントまたは ActivityPub アカウントへアカウントを移行します。
										同一インスタンスの KNOTIA アカウントへ移行する場合、フォロワーに加えてアップロード済みメディアと
										ローカル DM（会話・メッセージ・既読状態）も移行先へ引き継ぎます。
										リモートフォロワーには Move アクティビティを送信します。リモート KNOTIA・ActivityPub へのメディア/DM の移行はできません。
										別インスタンスへ移る場合は、移行先アカウントで先に「リモート引き継ぎ」を実行してデータを復元してから Move してください。
										移行後、このアカウントからは新規投稿・返信・編集・削除ができなくなります。
									</p>
									{#if me.actor_url}
										<p class="muted small">
											このアカウントの ActivityPub Actor URL:
											<code>{me.actor_url}</code>
											<br />
											ActivityPub へ移行する場合は、移行先アカウントのプロフィールの
											<code>alsoKnownAs</code> にこの URL を事前に登録してください（未登録の場合は移行を拒否します）。
										</p>
									{/if}
									<label class="field">
										移行先（例: 同一インスタンスは <code>@new@example.com</code>、リモート KNOTIA は <code>knotia:@new@other.example</code>、ActivityPub は <code>@new@mastodon.example</code>）
										<input
											bind:value={moveTarget}
											placeholder="@new@example.com"
											autocomplete="off" />
									</label>
									<label class="field">
										現在のパスワード（確認）
										<input
											type="password"
											bind:value={movePassword}
											autocomplete="current-password" />
									</label>
									<button
										class="primary sm"
										onclick={moveAccount}
										disabled={moveBusy || !moveTarget.trim() || !movePassword}>
										{moveBusy ? '移行中…' : 'このアカウントを移行する'}
									</button>
								{/if}
							</div>
							<div class="settings-card {settingsSub === 'handover' ? '' : 'subpage-hidden'}">
								<h2><Icon name="download" size={16} /> リモート引き継ぎ（旧インスタンスからインポート）</h2>
								<p class="muted small">
									別の KNOTIA インスタンスにある旧アカウントのデータを、現在のアカウントへ直接取り込みます。
									旧インスタンスで API トークンを作成し、下に入力してください。サーバーが旧インスタンスの
									<code>/api/v1/accounts/me/export</code> を一度だけ取得し、既存のインポート処理と同じように復元します
									（プロフィール・投稿・メディアファイル・DM・フィード・カスタムタブ・フォロー）。
									トークンはこのリクエストのためだけに使用され、保存・ログ出力されません。
								</p>
								<label class="field">
									旧インスタンスの URL（例: <code>https://knotia.example</code>）
									<input
										bind:value={handoverSource}
										placeholder="https://old-knotia.example"
										autocomplete="off" />
								</label>
								<label class="field">
									旧アカウントの API トークン（旧インスタンスの 設定 → 認証・API → API トークン で作成）
									<input
										type="password"
										bind:value={handoverToken}
										placeholder="ks_..."
										autocomplete="off" />
								</label>
								<p class="muted small">
									DM は相手アカウントが現在のインスタンスに存在する会話のみ復元されます。自分自身はインポート先アカウントへ対応付けられます。
									プライベート/ループバックアドレスへの接続は既定で拒否されます（自己ホストの検証時のみ <code>KNOTIA_HANDOVER_ALLOW_PRIVATE=1</code>）。
								</p>
								<button
									class="primary sm"
									onclick={runRemoteHandover}
									disabled={handoverBusy || !handoverSource.trim() || !handoverToken.trim()}>
									{handoverBusy ? '取得・インポート中…' : '旧インスタンスからインポート'}
								</button>
								{#if handoverResult}
									<div class="banner info" style="margin-top: 10px">{handoverResult}</div>
								{/if}
								{#if importUnmatchedPeers.length > 0}
									<div class="dm-unmatched-hint">
										<strong>DM の相手が見つからずスキップされた会話があります</strong>
										<p class="muted small">
											次の相手を現在のインスタンスに作成・移行してから、もう一度インポートすると会話を復元できます:
											{importUnmatchedPeers.join(', ')}
										</p>
									</div>
								{/if}
							</div>
							<div class="settings-card {settingsSub === 'export' ? '' : 'subpage-hidden'}">
								<h2><Icon name="download" size={16} /> アカウントデータのエクスポート</h2>
								<p class="muted small">
									プロフィール、ネイティブ投稿、アップロード済みメディア（ファイルデータを含む）、ローカル DM（会話・メッセージ・添付）、
									購読フィード、カスタムタブ、フォロー中のアカウントを JSON アーカイブとしてダウンロードします。
									パスワード・セッション・API トークン・パスキー・リンク済み Identity の証明は含まれません。
									メディアを多く含む場合はアーカイブが大きくなります（インポート上限 96 MiB）。
								</p>
								<button class="primary sm" onclick={exportAccountData} disabled={exportBusy}>
									{exportBusy ? '準備中…' : 'エクスポートをダウンロード'}
								</button>
							</div>
							<div class="settings-card {settingsSub === 'import' ? '' : 'subpage-hidden'}">
								<h2><Icon name="upload" size={16} /> アーカイブのインポート（移行・復元）</h2>
								<p class="muted small">
									別の KNOTIA インスタンス、または以前のエクスポートを現在のアカウントに復元します。
									ユーザー名・パスワードは変更されません。インポートした投稿は新しいネイティブ投稿として保存され、連合配信は行われません。
									メディアは新しい ID で復元され、投稿・DM の添付 URL も自動で付け替えられます。
									DM は参加者が現在のインスタンスに存在する会話のみ復元されます（自分自身はインポート先アカウントへ対応付け）。
									重複する投稿・メディア・DM メッセージ・フィード・タブ・フォローはスキップされます（v1 アーカイブもインポート可能）。
								</p>
								<label class="ghost sm media-add">
									<input
										type="file"
										accept="application/json,.json"
										onchange={onImportArchive}
										disabled={importBusy} />
									<Icon name="upload" size={15} />
									{importBusy ? 'インポート中…' : 'JSON アーカイブを選択'}
								</label>
								{#if importUnmatchedPeers.length > 0}
									<div class="dm-unmatched-hint">
										<strong>DM の相手が見つからずスキップされた会話があります</strong>
										<p class="muted small">
											次の相手を現在のインスタンスに作成・移行してから、もう一度インポートすると会話を復元できます:
											{importUnmatchedPeers.join(', ')}
										</p>
									</div>
								{/if}
							</div>
						</div>
					{/if}
					</div>
				</div>
			</div>
		</div>
		{/if}

		{#if adminOpen && isAdminRole(me.role)}
		<div
			class="window-backdrop"
			role="presentation"
			onclick={(e) => {
				if (e.target === e.currentTarget) closeAdmin();
			}}>
		<div
			class="app-window admin-window {mobileAdminDetail ? 'admin-detail' : 'admin-list'}"
			role="dialog"
			aria-modal="true"
			aria-label="管理コンソール">
			<header class="window-head">
				<button
					class="icon-btn window-back-btn"
					onclick={mobileAdminBackToList}
					aria-label="管理メニュー一覧に戻る"
					title="管理メニュー一覧に戻る">
					<Icon name="arrowLeft" size={18} />
				</button>
				<div class="window-head-title">
					<span class="window-kicker window-kicker-default">KNOTIA</span>
					<span class="window-kicker window-kicker-section">管理コンソール</span>
					<h2 class="window-title-default">管理コンソール</h2>
					<h2 class="window-title-section">{adminPageLabel(adminPageForTab(adminTab))}</h2>
				</div>
				<div class="window-head-actions">
					{#if adminOverview}<span class="window-instance muted small">{adminOverview.instance}</span>{/if}
					<button class="ghost sm" onclick={() => loadAdmin()} disabled={adminBusy}>更新</button>
					<button class="icon-btn" onclick={closeAdmin} aria-label="閉じる" title="閉じる">
						<Icon name="close" size={18} />
					</button>
				</div>
			</header>
			<div class="window-body">
				<nav class="window-side" aria-label="管理メニュー">
					<button
						class="settings-mobile-profile admin-mobile-profile"
						onclick={() => selectAdminPage('overview')}
						aria-label="管理コンソール概要を開く">
						<span class="admin-mobile-profile-icon"><Icon name="shield" size={18} /></span>
						<span class="settings-mobile-profile-text">
							<strong>管理コンソール</strong>
							<small>{adminOverview?.instance ?? 'インスタンス管理'}</small>
						</span>
						<Icon name="chevronRight" size={16} />
					</button>
					{#each ADMIN_NAV as section (section.label)}
						{#if section.pages.some((page) => adminPageVisible(page.key))}
							<div class="window-side-label">{section.label}</div>
							{#each section.pages as page (page.key)}
								{#if adminPageVisible(page.key)}
									<button
										class="window-tab {adminPageForTab(adminTab) === page.key ? 'active' : ''}"
										aria-current={adminPageForTab(adminTab) === page.key ? 'page' : undefined}
										onclick={() => selectAdminPage(page.key)}>
										<Icon name={page.icon} size={16} /><span>{page.label}</span><Icon name="chevronRight" size={16} />
									</button>
									{#if adminPageForTab(adminTab) === page.key && adminVisibleTabs(page.key).length > 1}
										<div class="window-sublist">
											{#each adminVisibleTabs(page.key) as tab (tab)}
												<button
													class="window-subtab {adminTab === tab ? 'active' : ''}"
													onclick={() => selectAdminTab(tab)}>
													{adminSubTabLabel(tab)}
												</button>
											{/each}
										</div>
									{/if}
								{/if}
							{/each}
						{/if}
					{/each}
				</nav>
				<div class="window-content admin-main" bind:this={adminContentEl}>
					{#if adminVisibleTabs(adminPageForTab(adminTab)).length > 1}
						<div class="settings-subtabs admin-subtabs" role="tablist" aria-label="管理サブ項目">
							{#each adminVisibleTabs(adminPageForTab(adminTab)) as tab (tab)}
								<button
									class="chip mini {adminTab === tab ? 'active' : ''}"
									role="tab"
									aria-selected={adminTab === tab}
									onclick={() => selectAdminTab(tab)}>
									{adminSubTabLabel(tab)}
								</button>
							{/each}
						</div>
					{/if}
					{#if error}<div class="banner error" role="alert">{error}</div>{/if}
					{#if adminNotice}<div class="banner info" style="margin: 0">{adminNotice}</div>{/if}
					{#if adminPageForTab(adminTab) === 'overview'}
						{#if adminTab === 'overview' && hasAdminScope('overview')}
							<div class="admin-panel-anchor" id="admin-anchor-overview" data-admin-sub="overview">
						{#if adminOverview}
							<div class="admin-dashboard-head">
								<div>
									<h2>運用状況</h2>
									<p class="muted small">
										{#if adminOverviewUpdatedAt}最終更新: {adminUpdatedLabel()} ・ {/if}30秒ごとに自動更新
									</p>
									{#if me}
										<p class="muted small">
											権限: <span class="vis-tag">{roleLabel(me.role)}</span> {adminScopeSummary()}
										</p>
									{/if}
								</div>
								<button
									class="ghost sm"
									onclick={() => void refreshAdminOverview()}
									disabled={adminOverviewRefreshing}>
									{adminOverviewRefreshing ? '更新中…' : '最新情報に更新'}
								</button>
							</div>

							{#if adminAlerts.length > 0}
								<div class="settings-card admin-alerts-card">
									<h2>
										対応が必要な項目
										<span class="admin-alert-count">{adminAlerts.length}</span>
									</h2>
									<div class="admin-alert-list">
										{#each adminAlerts as alert (alert.key)}
											<div class="admin-alert {alert.level}">
												<div class="admin-alert-main">
													<strong>
														{alert.title}
														<span class="admin-alert-badge">{alert.count}</span>
													</strong>
													<span class="muted small">{alert.description}</span>
												</div>
												<button class="ghost sm" onclick={alert.action}>
													{alert.actionLabel} →
												</button>
											</div>
										{/each}
									</div>
								</div>
							{:else}
								<div class="admin-alert-ok">
									<Icon name="shield" size={16} />
									<span>対応が必要な項目はありません</span>
								</div>
							{/if}

							<div class="stat-grid">
								{#if hasAdminScope('users.read')}
									<button
										type="button"
										class="stat-card stat-card-link"
										onclick={() => selectAdminTab('users')}
										title="ユーザー管理を開く">
										<strong>{adminOverview.accounts}</strong><span>アカウント</span>
									</button>
								{/if}
								<div class="stat-card"><strong>{adminOverview.posts}</strong><span>投稿</span></div>
								{#if hasAdminScope('deliveries')}
									<button
										type="button"
										class="stat-card stat-card-link"
										onclick={() => openAdminDeliveriesView('', false)}
										title="配信ログを開く">
										<strong>{adminOverview.deliveries}</strong><span>配信</span>
									</button>
									<button
										type="button"
										class="stat-card stat-card-link {adminOverview.failed_deliveries > 0 ? 'warn' : ''}"
										onclick={() => openAdminDeliveriesView('failed', false)}
										title="失敗した配信を開く">
										<strong>{adminOverview.failed_deliveries}</strong><span>失敗</span>
									</button>
									<button
										type="button"
										class="stat-card stat-card-link {adminOverview.pending_retries > 0 ? 'warn' : ''}"
										onclick={() => openAdminDeliveriesView('', false)}
										title="配信ログを開く">
										<strong>{adminOverview.pending_retries}</strong><span>再試行待ち</span>
									</button>
									<button
										type="button"
										class="stat-card stat-card-link {adminOverview.dead_letters > 0 ? 'danger' : ''}"
										onclick={() => openAdminDeliveriesView('', true)}
										title="デッドレターを開く">
										<strong>{adminOverview.dead_letters}</strong><span>デッドレター</span>
									</button>
								{/if}
								{#if hasAdminScope('feedback')}
									<button
										type="button"
										class="stat-card stat-card-link {(adminOverview.feedback_open ?? 0) > 0 ? 'warn' : ''}"
										onclick={() => selectAdminTab('feedback')}
										title="フィードバックを開く">
										<strong>{adminOverview.feedback_open ?? 0}</strong><span>未対応フィードバック</span>
									</button>
								{/if}
								{#if hasAdminScope('registration')}
									<button
										type="button"
										class="stat-card stat-card-link {(adminOverview.pending_registrations ?? 0) > 0 ? 'warn' : ''}"
										onclick={() => selectAdminTab('registration')}
										title="登録・招待を開く">
										<strong>{adminOverview.pending_registrations ?? 0}</strong><span>承認待ち登録</span>
									</button>
								{/if}
								{#if hasAdminScope('reports')}
									<button
										type="button"
										class="stat-card stat-card-link {(adminOverview.reports_open ?? 0) > 0 ? 'warn' : ''}"
										onclick={() => openAdminReportsView()}
										title="未対応の通報を開く">
										<strong>{adminOverview.reports_open ?? 0}</strong><span>未対応通報</span>
									</button>
								{/if}
							</div>
							<div class="settings-card">
								<h2>インスタンス</h2>
								<dl class="kv">
									<dt>ドメイン</dt><dd>{adminOverview.instance}</dd>
									<dt>連合モード</dt><dd>{adminOverview.federation.mode === 'allowlist' ? '許可リスト' : 'オープン'}</dd>
									<dt>新規登録</dt><dd>{registrationPolicyLabel(adminOverview.registration_policy ?? 'open')}</dd>
									<dt>ブロック</dt><dd>{adminOverview.federation.blocked.length} 件</dd>
									<dt>許可</dt><dd>{adminOverview.federation.allowed.length} 件</dd>
								</dl>
							</div>
							{#if adminSystem}
								<div class="settings-card admin-system-card">
									<div class="admin-system-head">
										<h2>システム状態</h2>
										<a class="ghost sm" href="/metrics" target="_blank" rel="noopener">/metrics を開く ↗</a>
									</div>
									<div class="admin-system-meta">
										<span class="vis-tag">v{adminSystem.version}</span>
										<span class="vis-tag">{adminSystem.go_version}</span>
										<span class="vis-tag">{adminSystem.os}/{adminSystem.arch}</span>
										<span class="vis-tag">稼働 {formatUptime(adminSystem.uptime_seconds)}</span>
										{#if !adminSystem.metrics_enabled}
											<span class="vis-tag admin-tag-danger">メトリクス無効</span>
										{:else if adminSystem.metrics_token_required}
											<span class="vis-tag">メトリクス認証あり</span>
										{:else}
											<span class="vis-tag">メトリクス公開</span>
										{/if}
									</div>
									<div class="system-summary-grid">
										<div><strong>{adminSystem.goroutines}</strong><span>Goroutines</span></div>
										<div><strong>{adminSystem.sse_clients}</strong><span>SSE クライアント</span></div>
										<div>
											<strong>{formatMediaSize(adminSystem.memory.alloc_bytes)}</strong>
											<span>メモリ Alloc</span>
										</div>
										<div>
											<strong>{formatMediaSize(adminSystem.memory.sys_bytes)}</strong>
											<span>メモリ Sys</span>
										</div>
										<div>
											<strong>{adminSystem.memory.heap_objects.toLocaleString('ja-JP')}</strong>
											<span>ヒープオブジェクト</span>
										</div>
										<div><strong>{adminSystem.memory.gc_cycles}</strong><span>GC 回数</span></div>
										<div>
											<strong>{(adminSystem.memory.gc_pause_seconds * 1000).toFixed(1)} ms</strong>
											<span>GC 一時停止合計</span>
										</div>
										<div>
											<strong>{adminSystem.store.media_count}</strong>
											<span>メディア（{formatMediaSize(adminSystem.store.media_bytes)}）</span>
										</div>
										<div class={adminSystem.store.media_orphans > 0 ? 'warn' : ''}>
											<strong>{adminSystem.store.media_orphans}</strong>
											<span>孤立メディア（{formatMediaSize(adminSystem.store.media_orphan_bytes)}）</span>
										</div>
										<div>
											<strong>{adminSystem.store.pending_retries}</strong><span>再試行待ち</span>
										</div>
										<div class={adminSystem.store.dead_letters > 0 ? 'danger' : ''}>
											<strong>{adminSystem.store.dead_letters}</strong><span>デッドレター</span>
										</div>
										<div class={adminSystem.plugins.failures > 0 ? 'warn' : ''}>
											<strong>{adminSystem.plugins.healthy}/{adminSystem.plugins.total}</strong>
											<span>プラグイン正常</span>
										</div>
									</div>
									{#if adminSystem.plugins.total > 0}
										<p class="muted small admin-system-note">
											プラグイン: 正常 {adminSystem.plugins.healthy} ・ 劣化 {adminSystem.plugins.degraded} ・
											停止 {adminSystem.plugins.suspended} ・ 不明 {adminSystem.plugins.unknown} ／
											リクエスト {adminSystem.plugins.requests.toLocaleString('ja-JP')} ・
											成功 {adminSystem.plugins.successful.toLocaleString('ja-JP')} ・
											失敗 {adminSystem.plugins.failures.toLocaleString('ja-JP')}
										</p>
									{/if}
									<p class="muted small admin-system-note">
										起動: {new Date(adminSystem.started_at).toLocaleString('ja-JP')} ・
										取得: {new Date(adminSystem.server_time).toLocaleString('ja-JP')}
									</p>
								</div>
							{/if}
						{:else}
							<p class="muted small">運用状況を読み込んでいます…</p>
						{/if}
							</div>
						{/if}
					{/if}
					{#if adminPageForTab(adminTab) === 'accounts'}
						{#if adminTab === 'users' && hasAdminScope('users.read')}
							<div class="admin-panel-anchor" id="admin-anchor-users" data-admin-sub="users">
						{#if adminUserDetailId}
							<div class="admin-user-detail-head">
								<button class="ghost sm" onclick={closeAdminUserDetail}>
									<Icon name="arrowLeft" size={15} /> ユーザー一覧に戻る
								</button>
								<button
									class="ghost sm"
									onclick={() => void reloadAdminUserDetail()}
									disabled={adminUserActionBusy || adminUserDetailLoading}>
									最新情報に更新
								</button>
							</div>
							{#if adminUserDetailLoading && !adminUserDetail}
								<p class="muted small">ユーザー情報を読み込んでいます…</p>
							{:else if adminUserDetail}
								<div class="settings-card admin-user-profile-card">
									<div class="admin-user-profile-top">
										{@render avatar(adminUserDetail, 'sm')}
										<div class="admin-user-profile-main">
											<div class="admin-user-name-row">
												<h2>{adminUserDetail.display_name}</h2>
												<span class="vis-tag">{roleLabel(adminUserDetail.role)}</span>
												{#if adminUserDetail.disabled}
													<span class="vis-tag admin-tag-danger">
														{adminUserDetail.disabled_reason === '匿名化（管理者操作）'
															? '匿名化済み'
															: adminUserDetail.disabled_until
																? '停止中（期限付き）'
																: '停止中'}
													</span>
												{/if}
											</div>
											<div class="muted small">{adminUserDetail.handle} · @{adminUserDetail.username}</div>
											<div class="muted small">
												登録: {new Date(adminUserDetail.created_at).toLocaleString('ja-JP')}
												{#if adminUserDetail.last_login_at}
													· 最終ログイン: {new Date(adminUserDetail.last_login_at).toLocaleString('ja-JP')}
												{/if}
												{#if adminUserDetail.last_post_at}
													· 最終投稿: {new Date(adminUserDetail.last_post_at).toLocaleString('ja-JP')}
												{/if}
											</div>
										</div>
									</div>
									{#if adminUserDetail.bio}
										<p class="admin-user-bio">{adminUserDetail.bio}</p>
									{/if}
									<div class="admin-user-stats">
										<div><strong>{adminUserDetail.stats?.posts ?? 0}</strong><span>投稿</span></div>
										<div><strong>{adminUserDetail.stats?.followers ?? 0}</strong><span>フォロワー</span></div>
										<div><strong>{adminUserDetail.stats?.following ?? 0}</strong><span>フォロー中</span></div>
										<div><strong>{adminUserDetail.session_count}</strong><span>セッション</span></div>
										<div><strong>{adminUserDetail.token_count}</strong><span>APIトークン</span></div>
										<div><strong>{adminUserDetail.passkey_count}</strong><span>パスキー</span></div>
										<div>
											<strong>{adminUserDetail.media_count}</strong>
											<span>メディア（{formatMediaSize(adminUserDetail.media_bytes)}）</span>
										</div>
									</div>
									{#if adminUserDetail.role === 'admin' && me?.role !== 'admin' && adminUserDetail.id !== me?.id}
										<div class="banner info" style="margin: 0">
											フル管理者アカウントは閲覧のみ可能です。
										</div>
									{/if}
									<div class="composer-row" style="flex-wrap: wrap; gap: 8px">
										{#if hasAdminScope('users.role') && adminUserDetail.id !== me?.id}
											<label class="vis">
												ロール
												<select
													value={adminUserDetail.role ?? 'user'}
													aria-label="ロールを変更"
													disabled={adminUserActionBusy}
													onchange={(e) => void setUserRole(adminUserDetail!, e.currentTarget.value)}>
													<option value="user">ユーザー</option>
													<option value="moderator">モデレーター</option>
													<option value="operator">オペレーター</option>
													<option value="admin">管理者</option>
												</select>
											</label>
										{/if}
										{#if hasAdminScope('users.write') && canManageAdminTarget(adminUserDetail)}
										{#if adminUserDetail.disabled}
											<button
												class="primary sm"
												onclick={() => void unsuspendAdminUser()}
												disabled={adminUserActionBusy}>
												停止を解除して有効化
											</button>
										{:else}
											<button
												class="ghost sm danger"
												onclick={() => (adminSuspendFormOpen = !adminSuspendFormOpen)}
												disabled={adminUserActionBusy || adminUserDetail.id === me?.id}>
												{adminSuspendFormOpen ? '停止フォームを閉じる' : 'アカウントを停止…'}
											</button>
										{/if}
										{/if}
									</div>
									{#if hasAdminScope('users.write') && canManageAdminTarget(adminUserDetail) && adminSuspendFormOpen && !adminUserDetail.disabled}
										<div class="admin-danger-box">
											<strong>アカウント停止</strong>
											<label class="field">
												理由（任意）
												<textarea
													rows="2"
													maxlength="500"
													bind:value={adminSuspendReason}
													placeholder="例: 規約違反の調査"></textarea>
											</label>
											<label class="field">
												停止期限（任意・空なら無期限）
												<input type="datetime-local" bind:value={adminSuspendUntil} />
											</label>
											<p class="muted small">
												停止すると全セッションと API トークンが失効します。期限付きの場合は期限経過後に自動で有効化されます。
											</p>
											<div class="composer-row">
												<span class="spacer"></span>
												<button class="ghost sm" onclick={() => (adminSuspendFormOpen = false)}>キャンセル</button>
												<button
													class="primary sm danger"
													onclick={() => void suspendAdminUser()}
													disabled={adminUserActionBusy}>
													停止してセッションを失効
												</button>
											</div>
										</div>
									{/if}
									{#if adminUserDetail.disabled}
										<div class="admin-suspended-info">
											<strong>停止情報</strong>
											<dl class="kv">
												<dt>理由</dt>
												<dd>{adminUserDetail.disabled_reason || '理由なし'}</dd>
												{#if adminUserDetail.disabled_at}
													<dt>停止日時</dt>
													<dd>{new Date(adminUserDetail.disabled_at).toLocaleString('ja-JP')}</dd>
												{/if}
												<dt>期限</dt>
												<dd>
													{adminUserDetail.disabled_until
														? new Date(adminUserDetail.disabled_until).toLocaleString('ja-JP')
														: '無期限'}
												</dd>
											</dl>
										</div>
									{/if}
								</div>

								<div class="settings-card">
									<h2>管理者メモ</h2>
									<label class="field">
										<textarea
											rows="3"
											maxlength="2000"
											bind:value={adminNoteDraft}
											disabled={!hasAdminScope('users.write') || !canManageAdminTarget(adminUserDetail)}
											placeholder="対応メモ・注意事項（管理者のみ閲覧）"></textarea>
									</label>
									<div class="composer-row">
										<span class="muted small">管理者のみ閲覧できます。公開プロフィールには表示されません。</span>
										<span class="spacer"></span>
										{#if hasAdminScope('users.write') && canManageAdminTarget(adminUserDetail)}
											<button
												class="primary sm"
												onclick={() => void saveAdminUserNote()}
												disabled={adminUserActionBusy}>
												メモを保存
											</button>
										{/if}
									</div>
								</div>

								<div class="settings-card">
									<h2>2段階認証（TOTP）</h2>
									<div class="composer-row" style="flex-wrap: wrap; gap: 8px">
										<span class="vis-tag {adminUserDetail.two_factor_enabled ? 'webhook-enabled' : 'webhook-disabled'}">
											{adminUserDetail.two_factor_enabled ? '有効' : '無効'}
										</span>
										{#if adminUserDetail.two_factor_enabled}
											<span class="muted small">
												残りリカバリーコード: {adminUserDetail.recovery_codes_remaining ?? 0} 件
											</span>
										{/if}
										<span class="spacer"></span>
										{#if hasAdminScope('users.reset') && canManageAdminTarget(adminUserDetail) && adminUserDetail.id !== me?.id}
											<button
												class="ghost sm danger"
												type="button"
												onclick={() => void resetAdminUserTwoFactor()}
												disabled={adminUserActionBusy || !adminUserDetail.two_factor_enabled}>
												2段階認証をリセット
											</button>
										{/if}
									</div>
									<p class="muted small">
										リセットすると対象ユーザーの TOTP シークレットとリカバリーコードを削除します。次回ログイン時に再登録が必要です。現在のセッションは失効しません。
										{#if adminUserDetail.id === me?.id}
											自分の 2段階認証は 設定 → 認証・API から無効にしてください。
										{/if}
									</p>
								</div>

								{#if hasAdminScope('users.reset') && canManageAdminTarget(adminUserDetail)}
								<div class="settings-card">
									<h2>パスワード再設定</h2>
									<p class="muted small">
										ワンタイムの再設定コードを発行します（有効期限30分）。ユーザーはログイン画面の「パスワードを再設定」からユーザー名・コード・新しいパスワードを入力します。再設定すると既存のセッションと API トークンは失効します。
									</p>
									<button
										class="ghost sm"
										onclick={() => void createAdminPasswordReset()}
										disabled={adminUserActionBusy}>
										再設定コードを発行
									</button>
									{#if adminResetCode}
										<div class="admin-reset-code">
											<div><strong>ユーザー名</strong> <code>{adminResetCode.username}</code></div>
											<div class="admin-reset-code-row">
												<strong>再設定コード</strong>
												<code class="admin-code-value">{adminResetCode.code}</code>
												<button
													class="ghost sm"
													onclick={() => copyToClipboard(adminResetCode!.code, '再設定コードをコピーしました')}>
													コピー
												</button>
											</div>
											<div class="muted small">
												有効期限: {new Date(adminResetCode.expires_at).toLocaleString('ja-JP')} ・ このコードは一度だけ表示されます
											</div>
										</div>
									{/if}
								</div>
								{/if}

								<div class="settings-card">
									<h2>ログインセッション（{adminUserDetail.sessions.length}）</h2>
									<div class="composer-row">
										<span class="muted small">全デバイスからログアウトさせます。</span>
										<span class="spacer"></span>
										{#if hasAdminScope('users.revoke') && canManageAdminTarget(adminUserDetail)}
											<button
												class="ghost sm danger"
												onclick={() => void revokeAdminUserSessions()}
												disabled={adminUserActionBusy || adminUserDetail.sessions.length === 0}>
												全セッションを失効
											</button>
										{/if}
									</div>
									{#each adminUserDetail.sessions as sess (sess.id)}
										<div class="log-item">
											<div><strong>{sess.id}</strong></div>
											<div class="muted small">
												開始: {new Date(sess.created_at).toLocaleString('ja-JP')} ・ 期限: {new Date(sess.expires_at).toLocaleString('ja-JP')}
											</div>
										</div>
									{:else}
										<p class="muted small">アクティブなセッションはありません。</p>
									{/each}
								</div>

								<div class="settings-card">
									<h2>API トークン（{adminUserDetail.tokens.length}）</h2>
									<div class="composer-row">
										<span class="muted small">長期間有効なトークンを失効させます。</span>
										<span class="spacer"></span>
										{#if hasAdminScope('users.revoke') && canManageAdminTarget(adminUserDetail)}
											<button
												class="ghost sm danger"
												onclick={() => void revokeAdminUserTokens()}
												disabled={adminUserActionBusy || adminUserDetail.tokens.length === 0}>
												全トークンを失効
											</button>
										{/if}
									</div>
									{#each adminUserDetail.tokens as token (token.id)}
										<div class="admin-row">
											<div class="admin-row-main">
												<div><strong>{token.name || 'API token'}</strong> <code>{token.prefix}…</code></div>
												<div class="muted small">
													作成: {new Date(token.created_at).toLocaleString('ja-JP')}
													{token.last_used_at ? ` ・ 最終使用: ${new Date(token.last_used_at).toLocaleString('ja-JP')}` : ' ・ 未使用'}
												</div>
											</div>
											{#if hasAdminScope('users.revoke') && canManageAdminTarget(adminUserDetail)}
												<button
													class="ghost sm danger"
													onclick={() => void revokeAdminUserToken(token)}
													disabled={adminUserActionBusy}>
													失効
												</button>
											{/if}
										</div>
									{:else}
										<p class="muted small">API トークンはありません。</p>
									{/each}
								</div>

								<div class="settings-card">
									<h2>パスキー（{adminUserDetail.passkeys.length}）</h2>
									{#each adminUserDetail.passkeys as passkey (passkey.id)}
										<div class="admin-row">
											<div class="admin-row-main">
												<div><strong>{passkey.name || 'パスキー'}</strong> <span class="muted small">{passkey.id}</span></div>
												<div class="muted small">
													登録: {new Date(passkey.created_at).toLocaleString('ja-JP')}
													{passkey.last_used_at ? ` ・ 最終使用: ${new Date(passkey.last_used_at).toLocaleString('ja-JP')}` : ' ・ 未使用'}
												</div>
											</div>
											{#if hasAdminScope('users.revoke') && canManageAdminTarget(adminUserDetail)}
												<button
													class="ghost sm danger"
													onclick={() => void revokeAdminUserPasskey(passkey)}
													disabled={adminUserActionBusy}>
													削除
												</button>
											{/if}
										</div>
									{:else}
										<p class="muted small">パスキーは登録されていません。</p>
									{/each}
								</div>

								<div class="settings-card">
									<h2>連携 Identity（{adminUserDetail.linked_identities.length}）</h2>
									{#each adminUserDetail.linked_identities as li (li.id)}
										<div class="admin-row">
											<div class="admin-row-main">
												<div>
													<strong>{protocolLabel(li.protocol)}</strong>
													<span class="muted small">{li.display_handle || li.identifier}</span>
													{#if li.verified}<span class="vis-tag">検証済み</span>{/if}
												</div>
												{#if li.instance}<div class="muted small">{li.instance}</div>{/if}
											</div>
										</div>
									{:else}
										<p class="muted small">連携済み Identity はありません。</p>
									{/each}
								</div>

								<div class="settings-card">
									<h2>最近の管理履歴</h2>
									{#each adminUserDetail.recent_audit as entry (entry.id)}
										<div class="log-item">
											<div><strong>{entry.action}</strong> <span class="muted small"> · {entry.actor_handle || entry.actor_id}</span></div>
											{#if entry.detail}<div class="muted small">{entry.detail}</div>{/if}
											<div class="muted small">{new Date(entry.created_at).toLocaleString('ja-JP')}</div>
										</div>
									{:else}
										<p class="muted small">このアカウントに対する管理履歴はまだありません。</p>
									{/each}
								</div>

								{#if hasAdminScope('users.anonymize') && canManageAdminTarget(adminUserDetail)}
								<div class="settings-card admin-danger-zone">
									<h2>危険な操作</h2>
									<p class="muted small">
										アカウントを匿名化して無効化します。プロフィール情報を消去し、全セッション・API トークン・パスキーを失効させます。既存の投稿は「削除済みユーザー」名義で残ります。この操作は取り消せません。
									</p>
									{#if adminUserDetail.id === me?.id}
										<p class="muted small">自分自身のアカウントは匿名化できません。</p>
									{:else if !adminAnonymizeOpen}
										<button
											class="ghost sm danger"
											onclick={() => (adminAnonymizeOpen = true)}
											disabled={adminUserActionBusy}>
											このアカウントを匿名化…
										</button>
									{:else}
										<div class="admin-danger-box">
											<label class="field">
												確認のためユーザー名 <code>{adminUserDetail.username}</code> を入力してください
												<input
													bind:value={adminAnonymizeConfirm}
													placeholder={adminUserDetail.username}
													autocomplete="off"
													spellcheck="false" />
											</label>
											<div class="composer-row">
												<span class="spacer"></span>
												<button
													class="ghost sm"
													onclick={() => {
														adminAnonymizeOpen = false;
														adminAnonymizeConfirm = '';
													}}>
													キャンセル
												</button>
												<button
													class="primary sm danger"
													onclick={() => void anonymizeAdminUser()}
													disabled={adminUserActionBusy || adminAnonymizeConfirm.trim().toLowerCase() !== adminUserDetail.username.toLowerCase()}>
													匿名化して無効化
												</button>
											</div>
										</div>
									{/if}
								</div>
								{/if}
							{/if}
						{:else}
							<div class="settings-card">
								<div class="admin-user-toolbar">
									<div>
										<h2>ユーザー（{filteredAdminUsers.length} / {adminUsers.length}）</h2>
										<p class="muted small">行を選択すると詳細・停止・セッション失効などを管理できます。</p>
									</div>
									<button class="ghost sm" onclick={() => void loadAdminUsers()} disabled={adminBusy}>再読み込み</button>
								</div>
								<div class="admin-user-filters">
									<label class="field admin-user-search">
										<span class="sr-only">ユーザーを検索</span>
										<input
											type="search"
											bind:value={adminUserQuery}
											placeholder="表示名・ハンドル・ユーザー名で検索"
											aria-label="ユーザーを検索" />
									</label>
									<label class="vis">
										ロール
										<select bind:value={adminUserRoleFilter}>
											<option value="all">すべて</option>
											<option value="admin">管理者</option>
											<option value="moderator">モデレーター</option>
											<option value="operator">オペレーター</option>
											<option value="user">ユーザー</option>
										</select>
									</label>
									<label class="vis">
										状態
										<select bind:value={adminUserStatusFilter}>
											<option value="all">すべて</option>
											<option value="active">有効</option>
											<option value="disabled">停止中</option>
										</select>
									</label>
									<label class="vis">
										並び順
										<select bind:value={adminUserSort}>
											<option value="created_desc">登録が新しい順</option>
											<option value="created_asc">登録が古い順</option>
											<option value="name">名前順</option>
											<option value="last_login">最終ログインが新しい順</option>
										</select>
									</label>
								</div>
								{#each filteredAdminUsers as u (u.id)}
									<div class="admin-row admin-user-row">
										{@render avatar(u, 'sm')}
										<button
											type="button"
											class="admin-row-main admin-user-open"
											onclick={() => void openAdminUserDetail(u)}>
											<div class="admin-user-row-name">
												<strong>{u.display_name}</strong>
												<span class="muted small">{u.handle}</span>
											</div>
											<div class="muted small">
												投稿 {u.stats?.posts ?? 0} · フォロワー {u.stats?.followers ?? 0} · セッション {u.session_count} · メディア {u.media_count}
											</div>
											<div class="muted small">
												{u.username} · 登録 {new Date(u.created_at).toLocaleDateString('ja-JP')}
												{#if u.last_login_at} · 最終ログイン {timeAgo(u.last_login_at)}{/if}
											</div>
										</button>
										<div class="admin-user-row-tags">
											<span class="vis-tag">{roleLabel(u.role)}</span>
											{#if u.two_factor_enabled}
												<span class="vis-tag webhook-enabled">2FA</span>
											{/if}
											{#if u.disabled}
												<span class="vis-tag admin-tag-danger">
													{u.disabled_reason === '匿名化（管理者操作）'
														? '匿名化'
														: u.disabled_until
															? '停止中（期限付き）'
															: '停止中'}
												</span>
											{/if}
											{#if u.admin_note}<span class="vis-tag">メモ</span>{/if}
										</div>
										<Icon name="chevronRight" size={16} />
									</div>
								{:else}
									<p class="muted small">条件に一致するユーザーはいません。</p>
								{/each}
							</div>
						{/if}
							</div>
						{/if}
						{#if adminTab === 'registration' && hasAdminScope('registration')}
							<div class="admin-panel-anchor" id="admin-anchor-registration" data-admin-sub="registration">
						{#if adminRegistration}
							<div class="settings-card">
								<h2><Icon name="userPlus" size={16} /> 新規登録ポリシー</h2>
								<p class="muted small">
									この KNOTIA サーバーで新規登録をどのように受け付けるかを選択します。保存すると即時に反映されます。
								</p>
								{#if adminRegistration.bootstrap}
									<div class="banner info" role="status">最初のアカウント作成前は、管理者を作成するためオープン状態で固定されます。</div>
								{/if}
								<div class="reg-policy-grid" role="radiogroup" aria-label="新規登録ポリシー">
									{#each REGISTRATION_POLICIES as option (option.value)}
										<button
											type="button"
											class="reg-policy-card {adminRegistrationPolicy === option.value ? 'active' : ''}"
											role="radio"
											aria-checked={adminRegistrationPolicy === option.value}
											disabled={adminRegistrationBusy || adminRegistration.bootstrap}
											onclick={() => (adminRegistrationPolicy = option.value)}>
											<strong>{option.label}</strong>
											<span>{option.desc}</span>
										</button>
									{/each}
								</div>
								<div class="composer-row">
									<span class="muted small">現在の設定: {registrationPolicyLabel(adminRegistration.policy)}</span>
									<div class="spacer"></div>
									<button
										class="primary sm"
										onclick={() => void saveRegistrationPolicy()}
										disabled={adminRegistrationBusy || adminRegistration.bootstrap || adminRegistrationPolicy === adminRegistration.policy}>
										{adminRegistrationBusy ? '保存中…' : 'ポリシーを保存'}
									</button>
								</div>
							</div>

							<div class="settings-card">
								<h2><Icon name="users" size={16} /> 承認待ちの登録（{adminRegistration.pending_count}）</h2>
								<p class="muted small">
									承認制のとき、ここに登録申請が表示されます。承認するとアカウントが有効になり、拒否すると申請が削除されます。
								</p>
								{#each adminRegistration.pending as pending (pending.id)}
									<div class="reg-pending-row">
										<div class="reg-pending-main">
											<div><strong>{pending.display_name}</strong> <span class="muted small">@{pending.username} · {pending.handle}</span></div>
											<div class="muted small">申請日時: {new Date(pending.created_at).toLocaleString('ja-JP')}</div>
											{#if pending.bio}<div class="muted small">{pending.bio}</div>{/if}
										</div>
										<div class="reg-row-actions">
											<button class="primary sm" onclick={() => void approvePendingRegistration(pending)} disabled={adminRegistrationBusy}>承認</button>
											<button class="ghost sm" onclick={() => void rejectPendingRegistration(pending)} disabled={adminRegistrationBusy}>拒否</button>
										</div>
									</div>
								{/each}
								{#if adminRegistration.pending.length === 0}
									<p class="muted small">承認待ちの登録はありません。</p>
								{/if}
							</div>

							<div class="settings-card">
								<h2><Icon name="key" size={16} /> 招待コード（{adminRegistration.invites_count}）</h2>
								<p class="muted small">
									招待制のときに使うコードを発行します。最大使用回数 0 は無制限、有効期限は空欄で無期限です。
								</p>
								<div class="reg-invite-form">
									<label class="field">
										メモ（任意）
										<input bind:value={adminInviteNote} maxlength="200" placeholder="例: 友人向け" />
									</label>
									<label class="field">
										最大使用回数
										<input type="text" bind:value={adminInviteMaxUses} inputmode="numeric" placeholder="1" />
									</label>
									<label class="field">
										有効期限（時間）
										<input type="text" bind:value={adminInviteExpiresHours} inputmode="numeric" placeholder="無期限" />
									</label>
									<button class="primary sm" onclick={() => void createInviteCode()} disabled={adminRegistrationBusy}>
										{adminRegistrationBusy ? '処理中…' : '発行'}
									</button>
								</div>
								{#each adminRegistration.invites as invite (invite.id)}
									<div class="reg-invite-row">
										<div class="reg-invite-main">
											<code class="reg-invite-code">{invite.code}</code>
											<div class="muted small">
												{#if invite.note}{invite.note} · {/if}
												使用 {invite.used_count} / {invite.max_uses === 0 ? '∞' : invite.max_uses}
												{#if invite.expires_at} · 期限 {new Date(invite.expires_at).toLocaleString('ja-JP')}{/if}
											</div>
										</div>
										<span class="vis-tag reg-invite-status status-{invite.status}">{inviteStatusLabel(invite.status)}</span>
										<button class="ghost sm" onclick={() => void copyInviteCode(invite.code)}>コピー</button>
										{#if invite.active}
											<button class="ghost sm" onclick={() => void revokeInviteCode(invite)} disabled={adminRegistrationBusy}>失効</button>
										{/if}
									</div>
								{/each}
								{#if adminRegistration.invites.length === 0}
									<p class="muted small">発行済みの招待コードはありません。</p>
								{/if}
							</div>
						{:else}
							<p class="muted small">登録設定を読み込み中…</p>
						{/if}
							</div>
						{/if}
					{/if}
					{#if adminPageForTab(adminTab) === 'moderation'}
						{#if adminTab === 'reports' && hasAdminScope('reports')}
							<div class="admin-panel-anchor" id="admin-anchor-reports" data-admin-sub="reports">
						<div class="settings-card">
							<h2>通報（{adminReports.length}）</h2>
							<div class="composer-row" style="margin-bottom: 10px">
								<label class="vis">
									状態
									<select bind:value={adminReportFilter} onchange={() => loadAdminReports()}>
										<option value="all">すべて</option>
										<option value="open">未対応</option>
										<option value="resolved">対応済み</option>
										<option value="dismissed">却下</option>
									</select>
								</label>
								<span class="spacer"></span>
								<button class="ghost sm" onclick={() => loadAdminReports()} disabled={adminBusy}>再読み込み</button>
							</div>
							{#each adminReports as r (r.id)}
								<div class="log-item {r.status === 'open' ? 'failed' : 'delivered'}" style="margin-bottom: 8px">
									<div>
										<strong>{r.target_type}</strong>
										<span class="muted small">: {r.target_id}</span>
										<span class="vis-tag" style="margin-left: 6px">{r.status}</span>
									</div>
									<div class="small">理由: {r.reason}</div>
									<div class="muted small">by {r.reporter_account_id} · {timeAgo(r.created_at)}</div>
									{#if r.resolution_note}<div class="muted small">メモ: {r.resolution_note}</div>{/if}
									{#if r.status === 'open'}
										<div class="composer-row">
											<button class="ghost sm" onclick={() => resolveReport(r, 'resolved')} disabled={adminBusy}>対応済み</button>
											<button class="ghost sm" onclick={() => resolveReport(r, 'dismissed')} disabled={adminBusy}>却下</button>
											{#if r.target_type === 'post'}
												<button class="ghost sm" onclick={() => adminRemovePost(r.target_id)} disabled={adminBusy}>投稿を削除</button>
											{/if}
										</div>
									{/if}
								</div>
							{/each}
							{#if adminReports.length === 0}
								<p class="muted small">該当する通報はありません。</p>
							{/if}
						</div>
							</div>
						{/if}
						{#if adminTab === 'feedback' && hasAdminScope('feedback')}
							<div class="admin-panel-anchor" id="admin-anchor-feedback" data-admin-sub="feedback">
						<div class="settings-card">
							<h2>フィードバック（{filteredAdminFeedback.length} / 未対応 {adminFeedbackOpenCount}）</h2>
							<div class="composer-row" style="margin-bottom: 12px; flex-wrap: wrap">
								<label class="vis">
									状態
									<select bind:value={adminFeedbackFilter}>
										<option value="all">すべて</option>
										<option value="open">未対応</option>
										<option value="in_progress">対応中</option>
										<option value="resolved">対応済み</option>
										<option value="dismissed">却下</option>
									</select>
								</label>
								<label class="vis">
									種別
									<select bind:value={adminFeedbackCategoryFilter}>
										<option value="all">すべて</option>
										<option value="bug">不具合報告</option>
										<option value="feature">改善要望</option>
										<option value="other">その他</option>
									</select>
								</label>
								<span class="spacer"></span>
								<button class="ghost sm" onclick={() => loadAdmin()} disabled={adminBusy}>再読み込み</button>
							</div>
							{#each filteredAdminFeedback as f (f.id)}
								<div class="admin-feedback-item">
									<div class="feedback-head">
										<span class="vis-tag">{feedbackCategoryLabel(f.category)}</span>
										<span class="feedback-status status-{f.status}">{feedbackStatusLabel(f.status)}</span>
										<span class="muted small">{new Date(f.created_at).toLocaleString('ja-JP')}</span>
										<span class="spacer"></span>
										{#if f.reporter}
											<span class="muted small">
												{f.reporter.display_name || f.reporter.username || f.reporter.id}
												{#if f.reporter.handle}<span> ({f.reporter.handle})</span>{/if}
											</span>
										{/if}
									</div>
									{#if f.subject}<strong>{f.subject}</strong>{/if}
									<p class="feedback-message">{f.message}</p>
									<div class="composer-row">
										<label class="vis">
											ステータス
											<select
												value={f.status}
												onchange={(e) => setAdminFeedbackStatus(f, e.currentTarget.value)}
												disabled={adminBusy}>
												<option value="open">未対応</option>
												<option value="in_progress">対応中</option>
												<option value="resolved">対応済み</option>
												<option value="dismissed">却下</option>
											</select>
										</label>
									</div>
									<label class="field" style="margin-top: 8px">
										管理者からの返信（送信者に通知されます）
										<textarea
											rows="2"
											maxlength="2000"
											value={adminFeedbackReplyDraft[f.id] ?? ''}
											oninput={(e) =>
												(adminFeedbackReplyDraft = {
													...adminFeedbackReplyDraft,
													[f.id]: e.currentTarget.value
												})}
											placeholder="返信・対応メモ"></textarea>
									</label>
									<div class="composer-row">
										<div class="spacer"></div>
										<button class="primary sm" onclick={() => saveAdminFeedbackReply(f)} disabled={adminBusy}>
											返信を保存
										</button>
									</div>
								</div>
							{/each}
							{#if filteredAdminFeedback.length === 0}
								<p class="muted small">該当するフィードバックはありません。</p>
							{/if}
						</div>
							</div>
						{/if}
						{#if adminTab === 'audit' && hasAdminScope('audit')}
							<div class="admin-panel-anchor" id="admin-anchor-audit" data-admin-sub="audit">
						<div class="settings-card">
							<h2>監査ログ（{adminAudit.length}{adminAuditBusy ? '・読込中…' : ''}）</h2>
							<div class="admin-audit-toolbar">
								<input
									type="search"
									placeholder="検索（操作・実行者・対象・詳細）"
									bind:value={adminAuditQuery}
									onkeydown={(e) => {
										if (e.key === 'Enter') void loadAdminAudit();
									}} />
								<select bind:value={adminAuditAction} onchange={() => void loadAdminAudit()} aria-label="操作で絞り込み">
									<option value="">すべての操作</option>
									{#each adminAuditActions as action (action)}
										<option value={action}>{action}</option>
									{/each}
								</select>
								<input type="text" placeholder="実行者" bind:value={adminAuditActor} aria-label="実行者で絞り込み" />
								<label class="admin-audit-date">
									<span class="muted small">開始</span>
									<input type="datetime-local" bind:value={adminAuditFrom} />
								</label>
								<label class="admin-audit-date">
									<span class="muted small">終了</span>
									<input type="datetime-local" bind:value={adminAuditTo} />
								</label>
								<button class="primary sm" onclick={() => void loadAdminAudit()} disabled={adminAuditBusy}>絞り込み</button>
								<button class="ghost sm" onclick={resetAdminAuditFilters} disabled={adminAuditBusy}>条件をクリア</button>
								<span class="spacer"></span>
								<button class="ghost sm" onclick={() => void downloadAdminAuditCsv()} disabled={adminAuditBusy}>CSV エクスポート</button>
							</div>
							<div class="delivery-log">
								{#each adminAudit as a (a.id)}
									<div class="log-item">
										<div>
											<strong>{a.action}</strong>
											<span class="muted small"> · {a.actor_handle || a.actor_id}</span>
										</div>
										<div class="muted small">
											{a.target_type || ''} {a.target_id || ''} · {timeAgo(a.created_at)}
										</div>
										{#if a.detail}<div class="muted small">{a.detail}</div>{/if}
									</div>
								{/each}
								{#if adminAudit.length === 0}
									<p class="muted small">{adminAuditBusy ? '読み込み中…' : '該当する監査ログはありません。'}</p>
								{/if}
							</div>
						</div>
						<div class="settings-card" style="margin-top: 14px">
							<h2>ログイン試行（{adminLoginAttempts.length}{adminLoginAttemptsBusy ? '・読込中…' : ''}）</h2>
							<p class="muted small">
								最近のログイン成功・失敗（IP・ユーザー名・理由）。同一 IP で失敗が {adminLoginAttemptSettings.ip_failure_limit} 回 / {adminLoginAttemptSettings.window_minutes} 分に達すると一時的にログインが制限されます。
							</p>
							{#if adminLoginLockedIps.length > 0}
								<div class="banner error" style="margin-bottom: 10px">
									ログイン制限中の IP:
									{adminLoginLockedIps.map((item) => `${item.ip}（${item.failures}回・あと${item.retry_after_seconds}秒）`).join(' / ')}
								</div>
							{/if}
							<div class="admin-audit-toolbar">
								<label class="check-label">
									<input
										type="checkbox"
										checked={adminLoginFailedOnly}
										onchange={(e) => {
											adminLoginFailedOnly = (e.currentTarget as HTMLInputElement).checked;
											void loadAdminLoginAttempts();
										}} />
									失敗のみ
								</label>
								<button class="primary sm" onclick={() => void loadAdminLoginAttempts()} disabled={adminLoginAttemptsBusy}>更新</button>
								<span class="spacer"></span>
								<button class="ghost sm danger" onclick={() => void clearAdminLoginAttempts()} disabled={adminLoginAttemptsBusy}>
									試行履歴と制限をクリア
								</button>
							</div>
							<div class="delivery-log">
								{#each adminLoginAttempts as a (a.id)}
									<div class="log-item">
										<div>
											<strong>{a.success ? '成功' : '失敗'}</strong>
											<span class="muted small"> · {a.username || '(ユーザー名なし)'} · {a.reason || ''}</span>
										</div>
										<div class="muted small">IP: {a.ip} · {timeAgo(a.created_at)}</div>
										{#if a.user_agent}<div class="muted tiny session-ua">{a.user_agent}</div>{/if}
									</div>
								{/each}
								{#if adminLoginAttempts.length === 0}
									<p class="muted small">{adminLoginAttemptsBusy ? '読み込み中…' : 'ログイン試行はありません。'}</p>
								{/if}
							</div>
						</div>
							</div>
						{/if}
					{/if}
					{#if adminPageForTab(adminTab) === 'delivery'}
						{#if adminTab === 'deliveries' && hasAdminScope('deliveries')}
							<div class="admin-panel-anchor" id="admin-anchor-deliveries" data-admin-sub="deliveries">
						<div class="settings-card">
							<div class="admin-section-head">
								<div>
									<h2>配信ログ / デッドレター</h2>
									<p class="muted small">配信の詳細確認、再送、デッドレターの一括再送、問題ドメインのブロックができます。</p>
								</div>
								<div class="admin-delivery-actions">
									<button
										class="primary sm danger"
										onclick={() => void retryAdminDeadLetters()}
										disabled={adminDeliveryRetryBusy || (adminDeliverySummary?.dead_letters ?? 0) === 0}>
										{adminDeliveryRetryBusy
											? '処理中…'
											: `デッドレターを一括再送（${adminDeliverySummary?.dead_letters ?? 0}）`}
									</button>
									<button
										class="ghost sm"
										onclick={() => loadAdminDeliveries()}
										disabled={adminBusy || adminDeliveryRetryBusy}>
										再読み込み
									</button>
								</div>
							</div>
							{#if adminDeliverySummary}
								<div class="admin-delivery-summary">
									<div><strong>{adminDeliverySummary.total}</strong><span>合計</span></div>
									<div><strong>{adminDeliverySummary.delivered}</strong><span>配信済み</span></div>
									<div class={adminDeliverySummary.failed > 0 ? 'warn' : ''}>
										<strong>{adminDeliverySummary.failed}</strong><span>失敗</span>
									</div>
									<div class={adminDeliverySummary.dead_letters > 0 ? 'danger' : ''}>
										<strong>{adminDeliverySummary.dead_letters}</strong><span>デッドレター</span>
									</div>
									<div class={adminDeliverySummary.pending_retries > 0 ? 'warn' : ''}>
										<strong>{adminDeliverySummary.pending_retries}</strong><span>再試行待ち</span>
									</div>
								</div>
							{/if}

							{#if adminDeliveryDetailId}
								<div class="admin-delivery-detail">
									{#if adminDeliveryDetailLoading && !adminDeliveryDetail}
										<p class="muted small">配信詳細を読み込んでいます…</p>
									{:else if adminDeliveryDetail}
										<div class="admin-delivery-detail-head">
											<h3>配信詳細</h3>
											<button class="ghost sm" onclick={closeAdminDeliveryDetail}>閉じる</button>
										</div>
										<dl class="kv">
											<dt>ID</dt>
											<dd><code>{adminDeliveryDetail.id}</code></dd>
											<dt>状態</dt>
											<dd>
												{statusLabel(adminDeliveryDetail.status)}
												{#if adminDeliveryDetail.dead_letter}<span class="vis-tag admin-tag-danger">デッドレター</span>{/if}
											</dd>
											<dt>プロトコル / 機能</dt>
											<dd>{protocolLabel(adminDeliveryDetail.protocol)} · {adminDeliveryDetail.capability}</dd>
											<dt>対象</dt>
											<dd>
												<span class="admin-delivery-target">{adminDeliveryDetail.target || '-'}</span>
												{#if adminDeliveryDetailDomain}
													<span class="vis-tag">ドメイン: {adminDeliveryDetailDomain}</span>
												{/if}
											</dd>
											<dt>試行回数</dt>
											<dd>{adminDeliveryDetail.attempts ?? 0}</dd>
											{#if adminDeliveryDetail.next_attempt_at}
												<dt>次回再試行</dt>
												<dd>{new Date(adminDeliveryDetail.next_attempt_at).toLocaleString('ja-JP')}</dd>
											{/if}
											{#if adminDeliveryDetail.account_id}
												<dt>アカウント</dt>
												<dd><code>{adminDeliveryDetail.account_id}</code></dd>
											{/if}
											{#if adminDeliveryDetail.post_id}
												<dt>投稿 ID</dt>
												<dd><code>{adminDeliveryDetail.post_id}</code></dd>
											{/if}
											{#if adminDeliveryDetail.remote_object_id}
												<dt>リモート ID</dt>
												<dd><code>{adminDeliveryDetail.remote_object_id}</code></dd>
											{/if}
											<dt>作成日時</dt>
											<dd>{new Date(adminDeliveryDetail.created_at).toLocaleString('ja-JP')}</dd>
											{#if adminDeliveryDetail.reason}
												<dt>理由</dt>
												<dd class="admin-delivery-reason">{adminDeliveryDetail.reason}</dd>
											{/if}
										</dl>
										<div class="composer-row">
											{#if adminDeliveryDetail.status !== 'delivered'}
												<button
													class="primary sm"
													onclick={() => void retryAdminDelivery()}
													disabled={adminDeliveryRetryBusy || !adminDeliveryDetailRetryable}
													title={!adminDeliveryDetailRetryable ? '再送用データが保存されていません' : ''}>
													{adminDeliveryRetryBusy ? '再送中…' : 'この配信を再送'}
												</button>
												{#if !adminDeliveryDetailRetryable}
													<span class="muted small">
														再送用データが保存されていません（0.8.59 以降に失敗した KNP 配信のみ再送可能）
													</span>
												{/if}
											{/if}
											{#if adminDeliveryDetailDomain}
												<button
													class="ghost sm danger"
													onclick={() => void blockDeliveryDomain()}
													disabled={adminDeliveryRetryBusy}>
													このドメインをブロック
												</button>
											{/if}
											<span class="spacer"></span>
											<button class="ghost sm" onclick={closeAdminDeliveryDetail}>閉じる</button>
										</div>
									{/if}
								</div>
							{/if}

							<div class="composer-row admin-delivery-filters">
								<label class="vis">
									状態
									<select bind:value={adminFilterStatus} onchange={() => loadAdminDeliveries()}>
										<option value="">すべて</option>
										<option value="delivered">delivered</option>
										<option value="failed">failed</option>
										<option value="partial">partial</option>
										<option value="refused">refused</option>
									</select>
								</label>
								<label class="vis">
									<input type="checkbox" bind:checked={adminFilterDead} onchange={() => loadAdminDeliveries()} /> デッドレターのみ
								</label>
								{#if adminDeliveryDomainFilter}
									<span class="vis-tag admin-domain-filter">
										ドメイン: {adminDeliveryDomainFilter}
										<button class="link-btn" onclick={() => selectAdminDeliveryDomain(adminDeliveryDomainFilter)}>解除</button>
									</span>
								{/if}
								<span class="spacer"></span>
								<span class="muted small">表示 {adminDeliveriesList.length} 件</span>
							</div>
							<div class="delivery-log" style="margin-top: 12px">
								{#each adminDeliveriesList as d (d.id)}
									<button
										type="button"
										class="log-item admin-delivery-row {d.status}"
										onclick={() => void openAdminDeliveryDetail(d.id)}>
										<div>
											<strong>{protocolLabel(d.protocol)}</strong>
											<span class="muted"> · {d.capability} · {statusLabel(d.status)}</span>
											{#if d.attempts}<span class="muted"> · attempts {d.attempts}</span>{/if}
											{#if d.dead_letter}<span class="vis-tag" style="margin-left: 6px">デッドレター</span>{/if}
										</div>
										<div class="muted small">{d.target} · {timeAgo(d.created_at)}</div>
										{#if d.reason}<div class="muted small admin-delivery-row-reason">{d.reason}</div>{/if}
									</button>
								{:else}
									<p class="muted small">該当する配信はありません。</p>
								{/each}
							</div>
						</div>

						<div class="settings-card">
							<h2>ドメイン別の配信状況（{adminDeliveryDomains.length}）</h2>
							<p class="muted small">ドメインを選択すると、そのドメインの配信だけに絞り込みます。</p>
							<label class="field admin-domain-search">
								<span class="sr-only">ドメインを検索</span>
								<input
									type="search"
									bind:value={adminDomainQuery}
									placeholder="ドメインで検索"
									aria-label="ドメインを検索" />
							</label>
							<div class="admin-domain-list">
								{#each adminDeliveryDomains.filter((d) => !adminDomainQuery.trim() || d.domain.includes(adminDomainQuery.trim().toLowerCase())) as dom (dom.domain)}
									<button
										type="button"
										class="admin-domain-row {adminDeliveryDomainFilter === dom.domain ? 'active' : ''}"
										onclick={() => selectAdminDeliveryDomain(dom.domain)}>
										<span class="admin-domain-main">
											<strong>{dom.domain}</strong>
											{#if dom.last_delivery_at}
												<span class="muted small">最終: {timeAgo(dom.last_delivery_at)}</span>
											{/if}
										</span>
										<span class="admin-domain-nums">
											<span>計 {dom.total}</span>
											<span class="ok">成功 {dom.delivered}</span>
											{#if dom.failed > 0}<span class="err">失敗 {dom.failed}</span>{/if}
											{#if dom.dead_letters > 0}<span class="err">DL {dom.dead_letters}</span>{/if}
											{#if dom.pending_retries > 0}<span class="warn">再試行待ち {dom.pending_retries}</span>{/if}
											{#if dom.refused > 0}<span class="muted">拒否 {dom.refused}</span>{/if}
										</span>
									</button>
								{:else}
									<p class="muted small">集計できるドメイン配信はありません。</p>
								{/each}
							</div>
						</div>
							</div>
						{/if}
						{#if adminTab === 'federation' && hasAdminScope('federation')}
							<div class="admin-panel-anchor" id="admin-anchor-federation" data-admin-sub="federation">
						<div class="settings-card">
							<div class="admin-section-head">
								<div>
									<h2>連合ポリシー</h2>
									<p class="muted small">
										「許可リスト」モードでは、許可リストに載っているインスタンスとの連合のみ許可します。ブロックリストは常に拒否されます。
									</p>
								</div>
								<div class="admin-federation-actions">
									<button class="ghost sm" onclick={exportFederationPolicy} disabled={!adminFederation}>エクスポート</button>
									<label class="ghost sm admin-file-button">
										インポート
										<input type="file" accept="application/json,.json" onchange={importFederationPolicy} />
									</label>
								</div>
							</div>
							<div class="composer-row admin-federation-mode">
								<label class="vis">
									モード
									<select bind:value={adminMode}>
										<option value="open">オープン（ブロックリスト以外を許可）</option>
										<option value="allowlist">許可リスト（allowed のみ許可）</option>
									</select>
								</label>
								<span class="spacer"></span>
								<button class="primary sm" onclick={() => void saveFederationMode()} disabled={adminBusy}>モードを保存</button>
							</div>
						</div>

						<div class="settings-card">
							<h2>ブロックリスト（{federationEntriesFor(adminFederation, 'blocked').length}）</h2>
							<p class="muted small">ブロックしたドメインとの連合は常に拒否されます。理由と追加日時を記録できます。</p>
							<div class="admin-federation-toolbar">
								<input
									type="search"
									bind:value={adminFederationBlockedQuery}
									placeholder="ドメイン・理由で検索"
									aria-label="ブロックリストを検索" />
								<button
									class="ghost sm"
									onclick={() => (adminFederationBulkMode = adminFederationBulkMode === 'blocked' ? null : 'blocked')}>
									{adminFederationBulkMode === 'blocked' ? '一括追加を閉じる' : 'テキストで一括追加'}
								</button>
							</div>
							{#if adminFederationBulkMode === 'blocked'}
								<div class="admin-federation-bulk">
									<label class="field">
										ドメイン（1行に1つ、またはカンマ区切り）
										<textarea
											rows="4"
											bind:value={adminFederationBulkText}
											placeholder="evil.example&#10;spam.example"></textarea>
									</label>
									<label class="field">
										理由（任意・共通）
										<input bind:value={adminFederationBulkReason} maxlength="300" placeholder="例: スパム配信" />
									</label>
									<div class="composer-row">
										<span class="spacer"></span>
										<button
											class="ghost sm"
											onclick={() => {
												adminFederationBulkMode = null;
												adminFederationBulkText = '';
												adminFederationBulkReason = '';
											}}>
											キャンセル
										</button>
										<button
											class="primary sm"
											onclick={() => void submitFederationBulk()}
											disabled={adminBusy || !adminFederationBulkText.trim()}>
											まとめて追加
										</button>
									</div>
								</div>
							{/if}
							<div class="composer-row admin-federation-add">
								<label class="field">
									<span class="sr-only">ブロックするドメイン</span>
									<input
										bind:value={adminNewBlockedDomain}
										placeholder="example.com"
										autocomplete="off"
										spellcheck="false"
										aria-label="ブロックするドメイン" />
								</label>
								<label class="field">
									<span class="sr-only">ブロック理由</span>
									<input
										bind:value={adminNewBlockedReason}
										maxlength="300"
										placeholder="理由（任意）"
										aria-label="ブロック理由" />
								</label>
								<button
									class="primary sm"
									onclick={() => void submitFederationAdd('blocked')}
									disabled={adminBusy || !adminNewBlockedDomain.trim()}>
									追加
								</button>
							</div>
							<div class="admin-federation-list">
								{#each federationEntriesFor(adminFederation, 'blocked').filter((e) => { const q = adminFederationBlockedQuery.trim().toLowerCase(); return !q || e.domain.toLowerCase().includes(q) || (e.reason ?? '').toLowerCase().includes(q); }) as entry (entry.domain)}
									<div class="admin-federation-row">
										<div class="admin-row-main">
											<strong>{entry.domain}</strong>
											{#if entry.reason}<div class="muted small">{entry.reason}</div>{/if}
											{#if entry.added_at}
												<div class="muted small">追加: {new Date(entry.added_at).toLocaleString('ja-JP')}</div>
											{/if}
										</div>
										<button
											class="ghost sm danger"
											onclick={() => void removeFederationDomain('blocked', entry.domain)}
											disabled={adminBusy}>
											削除
										</button>
									</div>
								{:else}
									<p class="muted small">
										{adminFederationBlockedQuery.trim() ? '一致するドメインはありません。' : 'ブロックリストは空です。'}
									</p>
								{/each}
							</div>
						</div>

						<div class="settings-card">
							<h2>許可リスト（{federationEntriesFor(adminFederation, 'allowed').length}）</h2>
							<p class="muted small">「許可リスト」モードで連合を許可するドメインです。オープンモードでは参照のみ使われません。</p>
							<div class="admin-federation-toolbar">
								<input
									type="search"
									bind:value={adminFederationAllowedQuery}
									placeholder="ドメイン・理由で検索"
									aria-label="許可リストを検索" />
								<button
									class="ghost sm"
									onclick={() => (adminFederationBulkMode = adminFederationBulkMode === 'allowed' ? null : 'allowed')}>
									{adminFederationBulkMode === 'allowed' ? '一括追加を閉じる' : 'テキストで一括追加'}
								</button>
							</div>
							{#if adminFederationBulkMode === 'allowed'}
								<div class="admin-federation-bulk">
									<label class="field">
										ドメイン（1行に1つ、またはカンマ区切り）
										<textarea
											rows="4"
											bind:value={adminFederationBulkText}
											placeholder="friend.example&#10;trusted.example"></textarea>
									</label>
									<label class="field">
										理由（任意・共通）
										<input bind:value={adminFederationBulkReason} maxlength="300" placeholder="例: 信頼済みインスタンス" />
									</label>
									<div class="composer-row">
										<span class="spacer"></span>
										<button
											class="ghost sm"
											onclick={() => {
												adminFederationBulkMode = null;
												adminFederationBulkText = '';
												adminFederationBulkReason = '';
											}}>
											キャンセル
										</button>
										<button
											class="primary sm"
											onclick={() => void submitFederationBulk()}
											disabled={adminBusy || !adminFederationBulkText.trim()}>
											まとめて追加
										</button>
									</div>
								</div>
							{/if}
							<div class="composer-row admin-federation-add">
								<label class="field">
									<span class="sr-only">許可するドメイン</span>
									<input
										bind:value={adminNewAllowedDomain}
										placeholder="friend.example"
										autocomplete="off"
										spellcheck="false"
										aria-label="許可するドメイン" />
								</label>
								<label class="field">
									<span class="sr-only">許可理由</span>
									<input
										bind:value={adminNewAllowedReason}
										maxlength="300"
										placeholder="理由（任意）"
										aria-label="許可理由" />
								</label>
								<button
									class="primary sm"
									onclick={() => void submitFederationAdd('allowed')}
									disabled={adminBusy || !adminNewAllowedDomain.trim()}>
									追加
								</button>
							</div>
							<div class="admin-federation-list">
								{#each federationEntriesFor(adminFederation, 'allowed').filter((e) => { const q = adminFederationAllowedQuery.trim().toLowerCase(); return !q || e.domain.toLowerCase().includes(q) || (e.reason ?? '').toLowerCase().includes(q); }) as entry (entry.domain)}
									<div class="admin-federation-row">
										<div class="admin-row-main">
											<strong>{entry.domain}</strong>
											{#if entry.reason}<div class="muted small">{entry.reason}</div>{/if}
											{#if entry.added_at}
												<div class="muted small">追加: {new Date(entry.added_at).toLocaleString('ja-JP')}</div>
											{/if}
										</div>
										<button
											class="ghost sm danger"
											onclick={() => void removeFederationDomain('allowed', entry.domain)}
											disabled={adminBusy}>
											削除
										</button>
									</div>
								{:else}
									<p class="muted small">
										{adminFederationAllowedQuery.trim() ? '一致するドメインはありません。' : '許可リストは空です。'}
									</p>
								{/each}
							</div>
						</div>
						{#if hasAdminScope('settings.danger')}
							<div class="settings-card">
								<h2>KNP インスタンス鍵</h2>
								<p class="muted small">
									インスタンス署名鍵（Ed25519）をローテーションします。旧公開鍵は猶予期間（既定 7 日）中も検証に使われ、期限後に無効になります。
								</p>
								<button class="ghost sm" onclick={rotateKNPKey} disabled={adminBusy}>鍵をローテーション</button>
							</div>
						{/if}
							</div>
						{/if}
						{#if adminTab === 'relays' && hasAdminScope('federation')}
							<div class="admin-panel-anchor" id="admin-anchor-relays" data-admin-sub="relays">
						<div class="settings-card">
							<h2>リレー / 外部サービス</h2>
							<p class="muted small">
								<strong>Nostr</strong>: 読み取り・イベント配信・同期に使う WebSocket リレー（未登録時は既定リレーを使用）。公開ノートは Identity リンクなしでも定期取り込みします。
								<strong>ActivityPub</strong>: Mastodon / Misskey 形式のリレー Inbox URL（例: <code>https://relay.example/inbox</code>）。公開投稿のみ送信し、Actor URL を入力した場合は Inbox URL に自動変換します。
								<strong>AT Protocol</strong>: AppView（http/https）はプロフィール・投稿の読み取り、Jetstream（ws/wss）は公開投稿のリアルタイム受信に使用します（Jetstream 未登録時は公式 Jetstream）。
								<strong>Concrnt</strong>: 公開コミュニティタイムラインの読み取りに使う Concrnt サーバー URL（例: <code>https://ariake.concrnt.net</code>）。読み取り専用で、プロフィール・投稿・コミュニティを定期取り込みします。仕様: <a href="https://square.concrnt.net/protocol/" target="_blank" rel="noopener">Concrnt Protocol (CIP)</a>。
								<strong>Matrix</strong>: 公開ルーム一覧・メッセージ読み取りに使う Matrix ホームサーバー URL（例: <code>https://matrix.org</code>）。メッセージ読み取りには設定の Matrix アクセストークン（またはホームサーバーが許可するゲスト登録）を使用します（読み取り専用）。
							</p>
							<div class="composer-row" style="align-items: flex-end; flex-wrap: wrap">
								<label class="vis">
									プロトコル
									<select bind:value={relayProtocol}>
										<option value="nostr">Nostr（WebSocket リレー）</option>
										<option value="activitypub">ActivityPub（リレー Inbox URL）</option>
										<option value="atproto">AT Protocol（AppView / Jetstream URL）</option>
										<option value="concrnt">Concrnt（サーバー URL）</option>
										<option value="matrix">Matrix（Homeserver URL）</option>
									</select>
								</label>
								<label class="field" style="flex: 1; min-width: 220px; margin: 0">
									リレー URL
									<input
										bind:value={relayUrl}
										placeholder={relayProtocol === 'nostr'
											? 'wss://relay.example'
											: relayProtocol === 'activitypub'
												? 'https://relay.example/inbox'
												: relayProtocol === 'concrnt'
													? 'https://ariake.concrnt.net'
													: relayProtocol === 'matrix'
														? 'https://matrix.org'
														: 'https://public.api.bsky.app'}
										autocomplete="off" />
								</label>
								<label class="field" style="min-width: 140px; margin: 0">
									ラベル（任意）
									<input bind:value={relayLabel} maxlength="60" placeholder="My relay" />
								</label>
								<button class="primary sm" onclick={addRelay} disabled={adminBusy || !relayUrl.trim()}>追加</button>
							</div>
								{#each [{ protocol: 'nostr', label: 'Nostr リレー' }, { protocol: 'activitypub', label: 'ActivityPub リレー' }, { protocol: 'atproto', label: 'AT Protocol リレー / AppView / Jetstream' }, { protocol: 'concrnt', label: 'Concrnt サーバー' }, { protocol: 'matrix', label: 'Matrix ホームサーバー' }] as group (group.protocol)}
								<h3 style="margin: 18px 0 6px; font-size: 13px">{group.label}</h3>
								{#each adminRelays.filter((r) => r.protocol === group.protocol) as relay (relay.id)}
									<div class="admin-row">
										<div class="admin-row-main">
											<div>
												<strong>{relay.label || relay.url}</strong>
												{#if !relay.enabled}<span class="vis-tag">無効</span>{/if}
												{#if relay.protocol === 'activitypub' && relay.enabled}
													{#if relay.accepted_at}
														<span class="vis-tag" title={`承認日時: ${relay.accepted_at}`}>購読承認済み</span>
													{:else if relay.follow_sent_at}
														<span class="vis-tag" title={`送信日時: ${relay.follow_sent_at}`}>購読承認待ち</span>
													{:else}
														<span class="vis-tag">未購読</span>
													{/if}
												{/if}
											</div>
											<div class="muted small">{relay.url}</div>
										</div>
										<button class="ghost sm" onclick={() => toggleRelay(relay)} disabled={adminBusy}>
											{relay.enabled ? '無効化' : '有効化'}
										</button>
										<button class="ghost sm" onclick={() => deleteRelay(relay.id)} disabled={adminBusy}>削除</button>
									</div>
								{/each}
								{#if adminRelays.filter((r) => r.protocol === group.protocol).length === 0}
									<p class="muted small">登録なし（既定の設定を使用）</p>
								{/if}
							{/each}
						</div>
							</div>
						{/if}
					{/if}
					{#if adminPageForTab(adminTab) === 'extensions'}
						{#if adminTab === 'plugins' && hasAdminScope('settings.read')}
							<div class="admin-panel-anchor" id="admin-anchor-plugins" data-admin-sub="plugins">
						<div class="settings-card">
							<h2><Icon name="link" size={16} /> 外部アダプタプラグイン（カスタムプロトコル）</h2>
							<p class="muted small">
								HTTP/JSON 契約を話す外部アダプターを登録すると、KNOTIA を再コンパイルせずにカスタムプロトコルを追加できます。
								保存すると設定ファイルへ書き込み、実行中のアダプターを即時入れ替えます（再起動不要）。
								保存先: <code>{adminPluginsPath || '(未設定)'}</code>
							</p>
							<p class="muted small">
								protocol は小文字英数字・_・-（2〜32文字、knotia と組み込みプロトコルは不可）、base_url は http(s) URL。
								timeout_seconds は省略時 15 秒（最大 120 秒）。トークンを空欄のまま保存すると既存のトークンを維持します。
								サンドボックス: プライベート／ループバック宛先は既定で拒否（ローカル開発時のみ「プライベートネットワークを許可」）、
								許可ケイパビリティで公開機能を制限可能、レート上限（既定 120 回/分）、連続 5 回失敗で 30 秒一時停止します。
							</p>
							<div class="plugin-health-row">
								{#if adminPluginsSummary}
									<div class="plugin-health-tile"><strong>{adminPluginsSummary.total}</strong><span>登録</span></div>
									<div class="plugin-health-tile is-ok"><strong>{adminPluginsSummary.healthy}</strong><span>正常</span></div>
									<div class="plugin-health-tile is-warn"><strong>{adminPluginsSummary.degraded}</strong><span>劣化</span></div>
									<div class="plugin-health-tile is-err"><strong>{adminPluginsSummary.suspended}</strong><span>一時停止</span></div>
									<div class="plugin-health-tile"><strong>{adminPluginsSummary.requests}</strong><span>リクエスト</span></div>
									<div class="plugin-health-tile is-ok"><strong>{adminPluginsSummary.successful}</strong><span>成功</span></div>
									<div class="plugin-health-tile is-err"><strong>{adminPluginsSummary.failures}</strong><span>失敗</span></div>
								{/if}
								<span class="spacer"></span>
								<button
									class="ghost sm"
									onclick={() => void testAllAdminPlugins()}
									disabled={adminPluginsBusy || pluginBulkTesting || adminPlugins.length === 0}>
									{pluginBulkTesting ? '一括テスト中…' : 'すべて疎通テスト'}
								</button>
							</div>
							{#if pluginBulkTestedAt}
								<p class="muted small">
									最終一括テスト: {new Date(pluginBulkTestedAt).toLocaleString('ja-JP')} · 成功 {pluginTestSummary.ok} / 失敗 {pluginTestSummary.failed}
								</p>
							{/if}
							{#if adminPluginDraft.length === 0}
								<p class="muted small">登録されているプラグインはありません。</p>
							{/if}
							{#each adminPluginDraft as plugin, index (index)}
								<div class="plugin-admin-card">
									<div class="composer-row" style="margin-bottom: 4px">
										<strong>プラグイン #{index + 1}</strong>
										{#if plugin.token_set}<span class="vis-tag">トークン設定済み</span>{/if}
										<span class="spacer"></span>
										<button class="ghost sm" onclick={() => removeAdminPluginRow(index)} disabled={adminPluginsBusy}>削除</button>
									</div>
									<div class="plugin-admin-grid">
										<label class="field">
											protocol
											<input bind:value={plugin.protocol} placeholder="custom" autocomplete="off" />
										</label>
										<label class="field">
											display_name（任意）
											<input bind:value={plugin.display_name} placeholder="Custom Network" autocomplete="off" />
										</label>
										<label class="field" style="grid-column: 1 / -1">
											base_url（http/https）
											<input bind:value={plugin.base_url} placeholder="https://plugin.example/adapter" autocomplete="off" />
										</label>
										<label class="field">
											Bearer トークン（任意）
											<input
												type="password"
												bind:value={plugin.token}
												placeholder={plugin.token_set ? '空欄なら既存のトークンを維持' : '任意'}
												autocomplete="off" />
										</label>
										<label class="field">
											timeout_seconds（任意・15〜120）
											<input bind:value={plugin.timeout_seconds} placeholder="15" inputmode="numeric" autocomplete="off" />
										</label>
										<label class="field">
											max_requests_per_minute（任意・既定 120、最大 6000）
											<input bind:value={plugin.max_requests_per_minute} placeholder="120" inputmode="numeric" autocomplete="off" />
										</label>
										<label class="field">
											許可ケイパビリティ（任意・カンマ区切り。空欄=すべて）
											<input
												bind:value={plugin.allowed_capabilities}
												placeholder="fetch_profile, fetch_post, publish, delete"
												autocomplete="off" />
										</label>
									</div>
									<label class="check-label" style="margin-top: 6px">
										<input type="checkbox" bind:checked={plugin.allow_private_network} />
										プライベート／ローカルネットワークへの接続を許可（ローカル開発用・既定は拒否）
									</label>
									{#if plugin.token_set}
										<label class="check-label">
											<input type="checkbox" bind:checked={plugin.clear_token} /> 保存時に既存のトークンを削除する
										</label>
									{/if}
									{#if adminPluginStatusFor(plugin.protocol)}
										<div class="plugin-sandbox-status">
											<div class="composer-row" style="flex-wrap: wrap; gap: 6px">
												<span class="vis-tag plugin-state-{adminPluginStatusFor(plugin.protocol)?.state ?? ''}">
													サンドボックス: {pluginStateLabel(adminPluginStatusFor(plugin.protocol)?.state ?? '')}
												</span>
												<span class="muted small">
													リクエスト {adminPluginStatusFor(plugin.protocol)?.requests ?? 0} · 成功 {pluginSuccessCount(adminPluginStatusFor(plugin.protocol))} · 失敗 {adminPluginStatusFor(plugin.protocol)?.failures ?? 0}（成功率 {pluginSuccessRate(adminPluginStatusFor(plugin.protocol))}） · 連続失敗 {adminPluginStatusFor(plugin.protocol)?.consecutive_failures ?? 0} · 上限 {adminPluginStatusFor(plugin.protocol)?.max_requests_per_minute ?? 0}/分
												</span>
												{#if adminPluginStatusFor(plugin.protocol)?.suspended_until}
													<span class="muted small">解除予定: {new Date(adminPluginStatusFor(plugin.protocol)?.suspended_until ?? '').toLocaleString('ja-JP')}</span>
												{/if}
											</div>
											{#if adminPluginStatusFor(plugin.protocol)?.recent_errors?.length}
												<div class="plugin-error-history">
													<div class="muted small">直近のエラー（{adminPluginStatusFor(plugin.protocol)?.recent_errors?.length}件）</div>
													{#each adminPluginStatusFor(plugin.protocol)?.recent_errors ?? [] as err, i (i)}
														<div class="plugin-error-row">
															<span class="muted small">{new Date(err.at).toLocaleString('ja-JP')}{#if err.op} · {err.op}{/if}</span>
															<span class="delivery-reason">{err.message}</span>
														</div>
													{/each}
												</div>
											{:else if adminPluginStatusFor(plugin.protocol)?.last_error}
												<div class="delivery-reason">↳ {adminPluginStatusFor(plugin.protocol)?.last_error}</div>
											{/if}
											{#if adminPluginStatusFor(plugin.protocol)?.last_success_at}
												<div class="muted small">
													最終成功: {new Date(adminPluginStatusFor(plugin.protocol)?.last_success_at ?? '').toLocaleString('ja-JP')}
													{#if adminPluginStatusFor(plugin.protocol)?.last_latency_ms !== undefined}
														· レイテンシ {adminPluginStatusFor(plugin.protocol)?.last_latency_ms}ms
													{/if}
												</div>
											{/if}
											{#if adminPluginStatusFor(plugin.protocol)?.last_failure_at}
												<div class="muted small">最終失敗: {new Date(adminPluginStatusFor(plugin.protocol)?.last_failure_at ?? '').toLocaleString('ja-JP')}</div>
											{/if}
											<div class="composer-row" style="margin-top: 6px; flex-wrap: wrap; gap: 6px">
												<button
													class="ghost sm"
													onclick={() => void testAdminPlugin(plugin.protocol)}
													disabled={adminPluginsBusy || pluginTesting === plugin.protocol.trim().toLowerCase()}>
													{pluginTesting === plugin.protocol.trim().toLowerCase() ? 'テスト中…' : '疎通テスト'}
												</button>
												<button
													class="ghost sm"
													onclick={() => void resetAdminPlugin(plugin.protocol.trim().toLowerCase())}
													disabled={adminPluginsBusy}>
													サンドボックス状態をリセット
												</button>
											</div>
											{#if adminPluginTestFor(plugin.protocol)}
												<div class="plugin-test-result {adminPluginTestFor(plugin.protocol)?.ok ? 'is-ok' : 'is-ng'}">
													{#if adminPluginTestFor(plugin.protocol)?.ok}
														疎通テスト成功 · {adminPluginTestFor(plugin.protocol)?.latency_ms}ms
														{#if adminPluginTestFor(plugin.protocol)?.display_name} · {adminPluginTestFor(plugin.protocol)?.display_name}{/if}
														{#if adminPluginTestFor(plugin.protocol)?.capabilities?.length}
															· 対応: {adminPluginTestFor(plugin.protocol)?.capabilities?.join(', ')}
														{/if}
													{:else}
														疎通テスト失敗: {adminPluginTestFor(plugin.protocol)?.error || '接続できませんでした'}
													{/if}
												</div>
											{/if}
										</div>
									{/if}
								</div>
							{/each}
							<div class="composer-row" style="margin-top: 10px; flex-wrap: wrap">
								<button class="ghost sm" onclick={addAdminPluginRow} disabled={adminPluginsBusy}>+ プラグインを追加</button>
								<span class="spacer"></span>
								<button class="primary sm" onclick={() => void saveAdminPlugins()} disabled={adminPluginsBusy}>
									{adminPluginsBusy ? '保存中…' : '保存して即時反映'}
								</button>
							</div>
							</div>
							</div>
						{/if}
						{#if adminTab === 'emojis' && hasAdminScope('settings.read')}
							<div class="admin-panel-anchor" id="admin-anchor-emojis" data-admin-sub="emojis">
						<div class="settings-card">
							<div class="admin-section-head">
								<div>
									<h2><Icon name="smile" size={16} /> カスタム絵文字</h2>
									<p class="muted small">
										インスタンス共通のカスタム絵文字カタログ（最大 {adminEmojiLimit} 件）。有効な絵文字は全ユーザーの投稿・引用・プレビュー・絵文字ピッカーで
										<code>:shortcode:</code> として描画されます。ローカル絵文字（このブラウザー専用）も引き続き利用できます。
									</p>
								</div>
								<button class="ghost sm" onclick={() => void loadAdminEmojis()}>最新情報に更新</button>
							</div>
							<div class="webhook-summary-row">
								<div class="plugin-health-tile"><strong>{adminEmojis.length}</strong><span>登録</span></div>
								<div class="plugin-health-tile is-ok"><strong>{adminEmojiEnabledCount}</strong><span>有効</span></div>
								<div class="plugin-health-tile"><strong>{adminEmojiCategories.length}</strong><span>カテゴリ</span></div>
								<div class="plugin-health-tile"><strong>{adminEmojiLimit}</strong><span>上限</span></div>
							</div>
							{#if hasAdminScope('settings.write')}
								<div class="emoji-admin-card emoji-admin-new">
									<h3>絵文字を追加</h3>
									<div class="webhook-form-grid">
										<label class="field">
											shortcode（1〜32文字・小文字英数字 / _ + -）
											<input
												bind:value={adminEmojiNew.shortcode}
												placeholder="blobcat"
												maxlength="32"
												autocomplete="off" />
										</label>
										<label class="field">
											カテゴリ（任意）
											<input
												bind:value={adminEmojiNew.category}
												placeholder="cats"
												maxlength="40"
												list="admin-emoji-categories"
												autocomplete="off" />
										</label>
										<label class="field" style="grid-column: 1 / -1">
											画像 URL（http/https またはアップロードした /media/ URL）
											<input
												bind:value={adminEmojiNew.url}
												placeholder="https://... または /media/..."
												autocomplete="off" />
										</label>
										<label class="field" style="grid-column: 1 / -1">
											画像をアップロード（任意・画像ファイル）
											<input
												type="file"
												accept="image/*"
												onchange={(e) => void uploadAdminEmojiImage(e)}
												disabled={adminEmojiUploading || adminEmojiBusy} />
										</label>
									</div>
									<datalist id="admin-emoji-categories">
										{#each adminEmojiCategories as cat (cat)}
											<option value={cat}></option>
										{/each}
									</datalist>
									<div class="composer-row" style="margin-top: 8px; flex-wrap: wrap; gap: 8px; align-items: center">
										<label class="check-label">
											<input type="checkbox" bind:checked={adminEmojiNew.enabled} /> 有効にする
										</label>
										{#if adminEmojiUploading}<span class="muted small">アップロード中…</span>{/if}
										{#if adminEmojiNew.url}
											<img class="emoji-admin-new-preview" src={adminEmojiNew.url} alt="プレビュー" />
										{/if}
										<span class="spacer"></span>
										<button
											class="primary sm"
											onclick={() => void createAdminEmoji()}
											disabled={adminEmojiBusy ||
												adminEmojiUploading ||
												!adminEmojiNew.shortcode.trim() ||
												!adminEmojiNew.url.trim()}>
											{adminEmojiBusy ? '追加中…' : 'カスタム絵文字を追加'}
										</button>
									</div>
								</div>
							{/if}
							<div class="emoji-admin-toolbar">
								<input
									bind:value={adminEmojiQuery}
									placeholder="shortcode・カテゴリ・URL を検索"
									aria-label="カスタム絵文字を検索"
									autocomplete="off" />
								<span class="muted small">{adminEmojiFiltered.length} / {adminEmojis.length} 件</span>
							</div>
							{#if adminEmojiFiltered.length === 0}
								<p class="muted small">
									{adminEmojis.length === 0
										? '登録されているカスタム絵文字はありません。'
										: '条件に一致するカスタム絵文字はありません。'}
								</p>
							{/if}
							<div class="emoji-admin-list">
								{#each adminEmojiFiltered as emoji (emoji.shortcode)}
									<div class="emoji-admin-card {emoji.enabled ? '' : 'is-disabled'}">
										{#if adminEmojiEditCode === emoji.shortcode}
											<div class="emoji-admin-edit">
												<div class="emoji-admin-edit-head">
													<img class="emoji-admin-preview" src={emoji.url} alt=":{emoji.shortcode}:" />
													<code>:{emoji.shortcode}:</code>
												</div>
												<div class="webhook-form-grid">
													<label class="field">
														画像 URL
														<input bind:value={adminEmojiEdit.url} autocomplete="off" />
													</label>
													<label class="field">
														カテゴリ（任意）
														<input bind:value={adminEmojiEdit.category} maxlength="40" autocomplete="off" />
													</label>
												</div>
												<div class="composer-row" style="margin-top: 8px; flex-wrap: wrap; gap: 8px; align-items: center">
													<label class="check-label">
														<input type="checkbox" bind:checked={adminEmojiEdit.enabled} /> 有効にする
													</label>
													<span class="spacer"></span>
													<button class="ghost sm" onclick={cancelAdminEmojiEdit} disabled={adminEmojiBusy}>
														キャンセル
													</button>
													<button class="primary sm" onclick={() => void saveAdminEmojiEdit()} disabled={adminEmojiBusy}>
														{adminEmojiBusy ? '保存中…' : '保存'}
													</button>
												</div>
											</div>
										{:else}
											<div class="emoji-admin-main">
												<img
													class="emoji-admin-preview"
													src={emoji.url}
													alt=":{emoji.shortcode}:"
													loading="lazy" />
												<div class="emoji-admin-info">
													<div class="emoji-admin-title">
														<code>:{emoji.shortcode}:</code>
														{#if emoji.category}<span class="vis-tag">{emoji.category}</span>{/if}
														<span class="vis-tag {emoji.enabled ? 'webhook-enabled' : 'webhook-disabled'}">
															{emoji.enabled ? '有効' : '無効'}
														</span>
													</div>
													<div class="muted small emoji-admin-url">{emoji.url}</div>
												</div>
												{#if hasAdminScope('settings.write')}
													<div class="emoji-admin-actions">
														<button
															class="ghost sm"
															onclick={() => void toggleAdminEmoji(emoji)}
															disabled={adminEmojiBusy}>
															{emoji.enabled ? '無効にする' : '有効にする'}
														</button>
														<button
															class="ghost sm"
															onclick={() => beginAdminEmojiEdit(emoji)}
															disabled={adminEmojiBusy}>
															編集
														</button>
														<button
															class="ghost sm webhook-delete"
															onclick={() => void deleteAdminEmoji(emoji)}
															disabled={adminEmojiBusy}>
															削除
														</button>
													</div>
												{/if}
											</div>
										{/if}
									</div>
								{/each}
							</div>
						</div>
							</div>
						{/if}
						{#if adminTab === 'webhooks' && hasAdminScope('settings.read')}
							<div class="admin-panel-anchor" id="admin-anchor-webhooks" data-admin-sub="webhooks">
						<div class="settings-card">
							<div class="admin-section-head">
								<div>
									<h2><Icon name="share" size={16} /> Webhook（イベント通知）</h2>
									<p class="muted small">
										投稿・アカウント登録・通報・フィードバックなどのイベントを、署名付き HTTP POST で外部サービスへ通知します。
										<code>X-Knotia-Signature</code> は <code>sha256=HMAC-SHA256(secret, timestamp + "." + body)</code> 形式です。
									</p>
								</div>
								<div class="composer-row" style="gap: 8px; flex-wrap: wrap">
									<button class="ghost sm" onclick={() => void loadAdminWebhooks()}>最新情報に更新</button>
									{#if hasAdminScope('settings.write')}
										<button class="primary sm" onclick={() => (adminWebhookShowNew = !adminWebhookShowNew)}>
											{adminWebhookShowNew ? '閉じる' : '+ Webhook を追加'}
										</button>
									{/if}
								</div>
							</div>
							{#if adminWebhookSummary}
								<div class="webhook-summary-row">
									<div class="plugin-health-tile"><strong>{adminWebhookSummary.total}</strong><span>登録</span></div>
									<div class="plugin-health-tile is-ok"><strong>{adminWebhookSummary.enabled}</strong><span>有効</span></div>
									<div class="plugin-health-tile"><strong>{adminWebhookSummary.deliveries}</strong><span>配信</span></div>
									<div class="plugin-health-tile is-ok"><strong>{adminWebhookSummary.delivered}</strong><span>成功</span></div>
									<div class="plugin-health-tile is-err"><strong>{adminWebhookSummary.failed}</strong><span>失敗</span></div>
								</div>
							{/if}
							{#if adminWebhookRevealedSecret}
								<div class="banner info webhook-secret-banner" role="status">
									<div class="webhook-secret-body">
										<strong>「{adminWebhookRevealedSecret.name}」の署名シークレット</strong>
										<span class="muted small">このシークレットは今だけ表示されます。安全な場所に保管してください。</span>
										<code>{adminWebhookRevealedSecret.secret}</code>
									</div>
									<button class="ghost sm" onclick={() => (adminWebhookRevealedSecret = null)}>閉じる</button>
								</div>
							{/if}
							{#if adminWebhookShowNew && hasAdminScope('settings.write')}
								<div class="webhook-card webhook-new-card">
									<h3>新規 Webhook</h3>
									<div class="webhook-form-grid">
										<label class="field">
											名前（任意）
											<input bind:value={adminWebhookNew.name} placeholder="Ops 通知" autocomplete="off" />
										</label>
										<label class="field" style="grid-column: 1 / -1">
											URL（http/https）
											<input bind:value={adminWebhookNew.url} placeholder="https://hooks.example/knotia" autocomplete="off" />
										</label>
										<label class="field" style="grid-column: 1 / -1">
											署名シークレット（任意・8文字以上。空欄で自動生成）
											<input type="password" bind:value={adminWebhookNew.secret} placeholder="空欄で自動生成" autocomplete="off" />
										</label>
									</div>
									<div class="webhook-event-list">
										<label class="check-label">
											<input
												type="checkbox"
												checked={webhookEventActive(adminWebhookNew.events, '*')}
												onchange={(e) =>
													(adminWebhookNew.events = toggleWebhookEventSelection(
														adminWebhookNew.events,
														'*',
														e.currentTarget.checked
													))}
											/>
											すべてのイベント
										</label>
										{#each webhookEventsForDisplay() as ev (ev)}
											<label class="check-label">
												<input
													type="checkbox"
													checked={webhookEventActive(adminWebhookNew.events, ev)}
													onchange={(e) =>
														(adminWebhookNew.events = toggleWebhookEventSelection(
															adminWebhookNew.events,
															ev,
															e.currentTarget.checked
														))}
												/>
												{webhookEventLabel(ev)} <code>{ev}</code>
											</label>
										{/each}
									</div>
									<label class="check-label">
										<input type="checkbox" bind:checked={adminWebhookNew.enabled} /> 有効にする
									</label>
									<div class="composer-row" style="margin-top: 10px; flex-wrap: wrap">
										<span class="spacer"></span>
										<button class="ghost sm" onclick={() => (adminWebhookShowNew = false)} disabled={adminWebhooksBusy}>
											キャンセル
										</button>
										<button class="primary sm" onclick={() => void createAdminWebhook()} disabled={adminWebhooksBusy}>
											{adminWebhooksBusy ? '作成中…' : 'Webhook を作成'}
										</button>
									</div>
								</div>
							{/if}
							{#if adminWebhooks.length === 0}
								<p class="muted small">登録されている Webhook はありません。</p>
							{/if}
							{#each adminWebhooks as wh (wh.id)}
								<div class="webhook-card">
									{#if adminWebhookEditId === wh.id}
										<div class="webhook-edit-form">
											<div class="webhook-form-grid">
												<label class="field">
													名前
													<input bind:value={adminWebhookEdit.name} autocomplete="off" />
												</label>
												<label class="field" style="grid-column: 1 / -1">
													URL（http/https）
													<input bind:value={adminWebhookEdit.url} autocomplete="off" />
												</label>
											</div>
											<div class="webhook-event-list">
												<label class="check-label">
													<input
														type="checkbox"
														checked={webhookEventActive(adminWebhookEdit.events, '*')}
														onchange={(e) =>
															(adminWebhookEdit.events = toggleWebhookEventSelection(
																adminWebhookEdit.events,
																'*',
																e.currentTarget.checked
															))}
													/>
													すべてのイベント
												</label>
												{#each webhookEventsForDisplay() as ev (ev)}
													<label class="check-label">
														<input
															type="checkbox"
															checked={webhookEventActive(adminWebhookEdit.events, ev)}
															onchange={(e) =>
																(adminWebhookEdit.events = toggleWebhookEventSelection(
																	adminWebhookEdit.events,
																	ev,
																	e.currentTarget.checked
																))}
														/>
														{webhookEventLabel(ev)} <code>{ev}</code>
													</label>
												{/each}
											</div>
											<label class="check-label">
												<input type="checkbox" bind:checked={adminWebhookEdit.enabled} /> 有効にする
											</label>
											<div class="composer-row" style="margin-top: 10px; flex-wrap: wrap">
												<span class="spacer"></span>
												<button class="ghost sm" onclick={cancelAdminWebhookEdit} disabled={adminWebhooksBusy}>
													キャンセル
												</button>
												<button class="primary sm" onclick={() => void saveAdminWebhookEdit()} disabled={adminWebhooksBusy}>
													{adminWebhooksBusy ? '保存中…' : '保存'}
												</button>
											</div>
										</div>
									{:else}
										<div class="webhook-card-head">
											<div class="webhook-card-title">
												<strong>{wh.name}</strong>
												<span class="vis-tag {wh.enabled ? 'webhook-enabled' : 'webhook-disabled'}">
													{wh.enabled ? '有効' : '無効'}
												</span>
												{#if wh.secret_set}
													<span class="vis-tag">シークレット {wh.secret_hint}</span>
												{/if}
											</div>
											{#if hasAdminScope('settings.write')}
												<div class="webhook-actions">
													<button
														class="ghost sm"
														onclick={() => void testAdminWebhook(wh)}
														disabled={adminWebhookTesting === wh.id || adminWebhooksBusy}>
														{adminWebhookTesting === wh.id ? 'テスト中…' : 'テスト送信'}
													</button>
													<button
														class="ghost sm"
														onclick={() => updateAdminWebhook(wh, { enabled: !wh.enabled })}
														disabled={adminWebhooksBusy}>
														{wh.enabled ? '無効にする' : '有効にする'}
													</button>
													<button class="ghost sm" onclick={() => beginAdminWebhookEdit(wh)} disabled={adminWebhooksBusy}>
														編集
													</button>
													<button
														class="ghost sm"
														onclick={() => void rotateAdminWebhookSecret(wh)}
														disabled={adminWebhooksBusy}>
														シークレット再生成
													</button>
													<button
														class="ghost sm webhook-delete"
														onclick={() => void deleteAdminWebhook(wh)}
														disabled={adminWebhooksBusy}>
														削除
													</button>
												</div>
											{/if}
										</div>
										<div class="webhook-url"><code>{wh.url}</code></div>
										<div class="webhook-events-row">
											{#each wh.events as ev (ev)}
												<span class="vis-tag">{webhookEventLabel(ev)} <code>{ev}</code></span>
											{/each}
										</div>
										<div class="muted small webhook-meta">
											作成: {new Date(wh.created_at).toLocaleString('ja-JP')} · 配信 {wh.delivery_count - wh.failure_count} 成功 / {wh.failure_count} 失敗
											{#if wh.last_delivery_at}
												· 最終配信: {new Date(wh.last_delivery_at).toLocaleString('ja-JP')}（{webhookDeliveryStatusLabel(
													wh.last_delivery_status ?? ''
												)}{#if wh.last_delivery_code} · HTTP {wh.last_delivery_code}{/if}）
											{/if}
										</div>
									{/if}
								</div>
							{/each}
							<div class="webhook-deliveries">
								<div class="admin-section-head">
									<h3>配信ログ</h3>
									<div class="composer-row" style="gap: 8px; flex-wrap: wrap">
										<select
											bind:value={adminWebhookFilterID}
											onchange={() => void loadAdminWebhookDeliveries()}
											aria-label="Webhook で絞り込み">
											<option value="">すべての Webhook</option>
											{#each adminWebhooks as wh (wh.id)}
												<option value={wh.id}>{wh.name}</option>
											{/each}
										</select>
										<select
											bind:value={adminWebhookFilterStatus}
											onchange={() => void loadAdminWebhookDeliveries()}
											aria-label="結果で絞り込み">
											<option value="">すべての結果</option>
											<option value="delivered">成功</option>
											<option value="failed">失敗</option>
										</select>
										<button class="ghost sm" onclick={() => void loadAdminWebhookDeliveries()}>更新</button>
									</div>
								</div>
								{#if adminWebhookDeliveries.length === 0}
									<p class="muted small">配信履歴はありません。</p>
								{:else}
									<div class="webhook-delivery-list">
										{#each adminWebhookDeliveries as d (d.id)}
											<div class="webhook-delivery-row">
												<div class="webhook-delivery-main">
													<span class="vis-tag {d.status === 'delivered' ? 'webhook-enabled' : 'webhook-disabled'}">
														{webhookDeliveryStatusLabel(d.status)}
													</span>
													<strong>{d.event}</strong>
													<span class="muted small">{d.webhook_name || d.webhook_id}</span>
													<span class="muted small">{new Date(d.created_at).toLocaleString('ja-JP')}</span>
													<span class="muted small">HTTP {d.response_code || '—'} · {d.duration_ms}ms</span>
													{#if d.retry_of}<span class="vis-tag">再送</span>{/if}
												</div>
												{#if d.error}
													<div class="delivery-reason">{d.error}</div>
												{/if}
												{#if hasAdminScope('settings.write') && d.status !== 'delivered'}
													<div class="webhook-delivery-actions">
														<button
															class="ghost sm"
															onclick={() => void retryAdminWebhookDelivery(d)}
															disabled={adminWebhookRetrying === d.id || adminWebhooksBusy}>
															{adminWebhookRetrying === d.id ? '再送中…' : '再送'}
														</button>
													</div>
												{/if}
											</div>
										{/each}
									</div>
								{/if}
							</div>
						</div>
							</div>
						{/if}
					{/if}
					{#if adminPageForTab(adminTab) === 'settings'}
						{#if adminTab === 'settings' && hasAdminScope('settings.read')}
							<div class="admin-panel-anchor" id="admin-anchor-settings" data-admin-sub="settings">
						<div class="settings-card">
							<div class="admin-section-head">
								<div>
									<h2><Icon name="settings" size={16} /> インスタンス設定</h2>
									<p class="muted small">
										環境変数で設定できる値を管理画面から変更できます。保存先:
										<code>{adminSettingsConfigFile || '(メモリのみ)'}</code>。
										「リアルタイム」は保存直後に反映、「要再起動」は次回起動時に反映されます。
									</p>
								</div>
								<div class="admin-federation-actions">
									<button class="ghost sm" onclick={exportAdminSettingsFile}>設定をエクスポート</button>
									<label class="ghost sm admin-file-button">
										設定をインポート
										<input type="file" accept="application/json,.json" onchange={importAdminSettingsFile} />
									</label>
								</div>
							</div>
							<div class="admin-settings-toolbar">
								<input
									type="search"
									bind:value={adminSettingQuery}
									oninput={() => (adminSettingMobileDetail = true)}
									placeholder="設定名・キー・環境変数名で検索"
									aria-label="インスタンス設定を検索" />
								<label class="check-label">
									<input
										type="checkbox"
										bind:checked={adminSettingChangedOnly}
										onchange={() => {
											if (adminSettingChangedOnly) adminSettingMobileDetail = true;
										}} /> 既定値から変更ありのみ
								</label>
							</div>
							<div class="composer-row admin-settings-bulk-bar">
								<span class="muted small">編集中の変更: {adminChangedSettings.length} 件</span>
								<button
									class="ghost sm"
									onclick={() => resetAdminSettingsToDefaults()}
									disabled={adminBusy || adminSettings.length === 0}>
									編集中の値をすべて既定値に戻す
								</button>
								<button
									class="ghost sm"
									onclick={() => void applyAdminSettingResetsServerSide(Object.keys(adminSettingOriginal).filter((k) => k !== 'maintenance_mode'))}
									disabled={adminSettingsBusy}>
									保存済みの設定を既定値に戻す
								</button>
							</div>

							{#if adminChangedSettings.length > 0}
								<div class="admin-diff-box">
									<div class="composer-row">
										<strong>変更差分（{adminChangedSettings.length}件）</strong>
										<span class="spacer"></span>
										<button class="ghost sm" onclick={() => (adminDiffPreviewOpen = !adminDiffPreviewOpen)}>
											{adminDiffPreviewOpen ? '差分を隠す' : '差分を確認'}
										</button>
									</div>
									{#if adminDiffPreviewOpen}
										<div class="admin-diff-list">
											{#each adminChangedSettings as change (change.key)}
												<div class="admin-diff-row">
													<strong>{change.label}</strong>
													<span class="admin-diff-values">
														<code>{change.type === 'password' ? (change.from ? '設定済み' : '(空)') : change.from || '(空)'}</code>
														→
														<code>{change.type === 'password' ? (change.to ? '変更後の値あり' : '(空)') : change.to || '(空)'}</code>
													</span>
												</div>
											{/each}
										</div>
									{/if}
								</div>
							{/if}

							{#if adminSettings.length === 0}
								<p class="muted small">設定を読み込み中…</p>
							{:else}
								<div class="admin-settings-layout {adminSettingMobileDetail ? 'detail-open' : ''}">
									<aside class="admin-settings-nav" aria-label="設定カテゴリー">
										{#each adminSettingNav as section (section.title)}
											<div class="admin-settings-nav-section">{section.title}</div>
											{#each section.groups as group (group.name)}
												<button
													type="button"
													class="admin-settings-nav-item {!adminSettingSearchActive && selectedAdminSettingGroup?.name === group.name ? 'active' : ''}"
													onclick={() => selectAdminSettingGroup(group.name)}>
													<span>{group.name}</span>
													<span class="admin-settings-nav-meta">
														{#if adminSettingGroupStats[group.name]?.edited}<span class="vis-tag admin-unsaved-tag" title="未保存の変更">{adminSettingGroupStats[group.name].edited}</span>{/if}
														{#if adminSettingGroupStats[group.name]?.saved}<span class="vis-tag admin-modified-tag" title="既定値から変更">{adminSettingGroupStats[group.name].saved}</span>{/if}
														<span class="muted small">{group.items.length}</span>
													</span>
												</button>
											{/each}
										{/each}
									</aside>
									<div class="admin-settings-detail">
										<button class="ghost sm admin-settings-back" onclick={() => (adminSettingMobileDetail = false)}>
											← カテゴリー一覧
										</button>
										{#if adminSettingSearchActive}
											<div class="admin-settings-search-head">
												<strong>検索結果</strong>
												<span class="muted small">
													{filteredAdminSettingGroups.reduce((count, group) => count + group.items.length, 0)} 件
												</span>
											</div>
											{#if filteredAdminSettingGroups.length === 0}
												<p class="muted small">条件に一致する設定項目はありません。</p>
											{/if}
											{#each filteredAdminSettingGroups as group (group.name)}
												<div class="admin-setting-group-head"><strong>{group.name}（{group.items.length}）</strong></div>
												{#each group.items as item (item.key)}
													{@render adminSettingField(item)}
												{/each}
											{/each}
										{:else if selectedAdminSettingGroup}
											<div class="admin-settings-detail-head">
												<div>
													<h3>{selectedAdminSettingGroup.name}</h3>
													<p class="muted small">
														{selectedAdminSettingGroup.items.length} 項目 ・ {adminSettingGroupSummary(selectedAdminSettingGroup)}
													</p>
												</div>
											</div>
											{#each selectedAdminSettingGroup.items as item (item.key)}
												{@render adminSettingField(item)}
											{/each}
										{/if}
									</div>
								</div>
							{/if}
							<div class="composer-row admin-sticky-save" style="margin-top: 10px">
								<button
									class="ghost sm"
									onclick={() => {
										adminSettingDraft = { ...adminSettingOriginal };
										adminNotice = '';
									}}
									disabled={adminBusy || adminChangedSettings.length === 0}>
									変更を破棄
								</button>
								<span class="spacer"></span>
								<button
									class="ghost sm"
									onclick={() => (adminDiffPreviewOpen = true)}
									disabled={adminBusy || adminChangedSettings.length === 0}>
									差分を確認（{adminChangedSettings.length}）
								</button>
								<button class="primary sm" onclick={saveAdminSettings} disabled={adminBusy || adminChangedSettings.length === 0}>
									{adminBusy ? '保存中…' : '設定を保存'}
								</button>
							</div>
						</div>

						<div class="settings-card {maintenanceBannerMode ? 'maintenance-active-card' : ''}">
							<h2>メンテナンスモード</h2>
							<p class="muted small">
								有効にすると一般ユーザーの書き込み操作（投稿・編集・DMなど）を 503 で一時停止します。閲覧とログイン、管理者の全操作は引き続き利用できます。
							</p>
							<label class="field">
								案内文（任意・最大300文字）
								<input
									bind:value={maintenanceDraftMessage}
									maxlength="300"
									placeholder="現在メンテナンス中です。しばらくしてから再度アクセスしてください。" />
							</label>
							<div class="composer-row">
								<span class="vis-tag {maintenanceBannerMode ? 'admin-tag-danger' : ''}">
									現在: {maintenanceBannerMode ? 'メンテナンス中' : '通常運用'}
								</span>
								<span class="spacer"></span>
								{#if maintenanceBannerMode}
									<button class="primary sm" onclick={() => void toggleMaintenanceMode(false)} disabled={maintenanceBusy}>
										メンテナンスを解除
									</button>
								{:else}
									<button class="primary sm danger" onclick={() => void toggleMaintenanceMode(true)} disabled={maintenanceBusy}>
										メンテナンスを開始
									</button>
								{/if}
							</div>
						</div>

						{#if hasAdminScope('settings.danger')}
						<div class="settings-card">
							<h2>バックアップ・復元</h2>
							<p class="muted small">
								アカウント・投稿・DM・設定・連携情報などのサーバー状態スナップショットを JSON として保存・復元します。アップロード済みメディアファイル本体は別途 <code>var/media</code> 等のバックアップが必要です。
							</p>
							<div class="cw">
								⚠ バックアップにはパスワードハッシュ・トークンハッシュ・AT Protocol の OAuth セッション情報が含まれます。アクセス制限された安全な場所に保管してください。
							</div>
							<div class="composer-row">
								<button class="ghost sm" onclick={() => void downloadAdminBackup()} disabled={adminBackupBusy}>
									{adminBackupBusy ? '処理中…' : 'バックアップをダウンロード'}
								</button>
								<button
									class="ghost sm danger"
									onclick={() => adminBackupRestoreInput?.click()}
									disabled={adminBackupBusy}>
									バックアップから復元…
								</button>
								<input
									type="file"
									accept="application/json,.json"
									bind:this={adminBackupRestoreInput}
									style="display:none"
									onchange={onAdminRestoreFileSelected} />
							</div>
							{#if adminRestorePending}
								<div class="admin-danger-box">
									<strong>バックアップからの復元（全データ置き換え）</strong>
									<p class="muted small">
										ファイル: <code>{adminRestorePending.name}</code>。現在のサーバー上のデータはこのバックアップの内容で上書きされます。実行前に最新のバックアップをダウンロードしておくことを強くおすすめします。
									</p>
									<label class="field">
										確認のため <code>RESTORE</code> と入力してください
										<input
											bind:value={adminRestoreConfirmText}
											placeholder="RESTORE"
											autocomplete="off"
											spellcheck="false" />
									</label>
									<div class="composer-row">
										<span class="spacer"></span>
										<button class="ghost sm" onclick={() => (adminRestorePending = null)}>キャンセル</button>
										<button
											class="primary sm danger"
											onclick={() => void confirmAdminRestore()}
											disabled={adminBackupBusy || adminRestoreConfirmText !== 'RESTORE'}>
											{adminBackupBusy ? '復元中…' : '復元を実行'}
										</button>
									</div>
								</div>
							{/if}
						</div>
						{/if}

						<div class="settings-card">
							<div class="admin-section-head">
								<div>
									<h2>メディア使用量・孤立メディア</h2>
									<p class="muted small">投稿・DM・下書き・プロフィール・編集履歴のどこからも参照されていないアップロードを整理します。</p>
								</div>
								<button
									class="ghost sm"
									onclick={() => void loadAdminMediaStats()}
									disabled={adminMediaStatsLoading}>
									{adminMediaStatsLoading ? '確認中…' : '使用量を更新'}
								</button>
							</div>
							{#if adminMediaStats}
								<div class="admin-delivery-summary">
									<div><strong>{adminMediaStats.count}</strong><span>総メディア数</span></div>
									<div><strong>{formatMediaSize(adminMediaStats.total_bytes)}</strong><span>総容量</span></div>
									<div><strong>{adminMediaStats.referenced_count}</strong><span>使用中</span></div>
									<div class={adminMediaStats.orphan_count > 0 ? 'warn' : ''}>
										<strong>{adminMediaStats.orphan_count}</strong><span>孤立</span>
									</div>
									<div class={adminMediaStats.orphan_count > 0 ? 'warn' : ''}>
										<strong>{formatMediaSize(adminMediaStats.orphan_bytes)}</strong><span>解放可能</span>
									</div>
								</div>
								<p class="muted small">ストレージ種別: {adminMediaStats.storage || '(未設定)'}</p>
								{#if adminMediaStats.types?.length}
									<div class="admin-media-types">
										{#each adminMediaStats.types as t (t.kind)}
											<span class="vis-tag admin-media-type-chip">
												{mediaKindLabel(t.kind)} {t.count}件 · {formatMediaSize(t.bytes)}
											</span>
										{/each}
									</div>
								{/if}
								<div class="composer-row admin-media-cleanup-row">
									<label class="vis">
										対象
										<select bind:value={adminMediaCleanupOlderHours}>
											<option value="0">すべての孤立メディア</option>
											<option value="24">24時間以上前の孤立メディア</option>
											<option value="168">7日以上前の孤立メディア</option>
										</select>
									</label>
									<span class="spacer"></span>
									<button
										class="primary sm danger"
										onclick={() => void runAdminMediaCleanup()}
										disabled={adminMediaCleanupBusy || adminMediaStats.orphan_count === 0}>
										{adminMediaCleanupBusy ? '削除中…' : '孤立メディアを削除'}
									</button>
								</div>
								<div class="admin-media-library-head">
									<h3>メディアライブラリ（{adminMediaTotal}件）</h3>
									<span class="muted small">孤立 {adminMediaOrphanCount} · 使用中 {adminMediaReferencedCount}</span>
								</div>
								<div class="admin-audit-toolbar admin-media-toolbar">
									<input
										type="search"
										placeholder="ファイル名・ID・所有者で検索"
										bind:value={adminMediaQuery}
										onkeydown={(e) => {
											if (e.key === 'Enter') void loadAdminMediaList(true);
										}}
										aria-label="メディアを検索" />
									<select bind:value={adminMediaFilter} onchange={() => void loadAdminMediaList(true)} aria-label="参照状態で絞り込み">
										<option value="all">すべて</option>
										<option value="orphan">孤立のみ</option>
										<option value="referenced">使用中のみ</option>
									</select>
									<select bind:value={adminMediaKind} onchange={() => void loadAdminMediaList(true)} aria-label="種類で絞り込み">
										<option value="">すべての種類</option>
										<option value="image">画像</option>
										<option value="video">動画</option>
										<option value="audio">音声</option>
										<option value="other">その他</option>
									</select>
									<select bind:value={adminMediaSort} onchange={() => void loadAdminMediaList(true)} aria-label="並び順">
										<option value="newest">新しい順</option>
										<option value="oldest">古い順</option>
										<option value="largest">容量が大きい順</option>
										<option value="smallest">容量が小さい順</option>
									</select>
									<button class="primary sm" onclick={() => void loadAdminMediaList(true)} disabled={adminMediaListLoading}>検索</button>
									<button class="ghost sm" onclick={resetAdminMediaFilters} disabled={adminMediaListLoading}>条件をクリア</button>
								</div>
								{#if adminMediaSelectedIds.length > 0}
									<div class="admin-media-selection-bar">
										<span class="muted small">{adminMediaSelectedIds.length} 件の孤立メディアを選択中</span>
										<span class="spacer"></span>
										<button class="ghost sm" onclick={() => (adminMediaSelectedIds = [])} disabled={adminMediaSelectedBusy}>選択解除</button>
										<button
											class="primary sm danger"
											onclick={() => void runAdminMediaSelectedCleanup()}
											disabled={adminMediaSelectedBusy}>
											{adminMediaSelectedBusy ? '削除中…' : `選択した ${adminMediaSelectedIds.length} 件を削除`}
										</button>
									</div>
								{/if}
								{#if adminMediaListLoading && adminMediaItems.length === 0}
									<p class="muted small">メディアを読み込んでいます…</p>
								{:else if adminMediaItems.length === 0}
									<p class="muted small">条件に一致するメディアはありません。</p>
								{:else}
									<div class="admin-media-list">
										{#each adminMediaItems as m (m.id)}
											<div class="admin-media-row {m.referenced ? '' : 'is-orphan'}">
												{#if !m.referenced}
													<input
														type="checkbox"
														checked={adminMediaSelectedIds.includes(m.id)}
														onchange={() => toggleAdminMediaSelected(m.id)}
														aria-label={`${m.filename || m.id} を選択`} />
												{:else}
													<span class="admin-media-check-placeholder" aria-hidden="true"></span>
												{/if}
												<div class="admin-media-thumb">
													{#if m.kind === 'image'}
														<img src={m.url} alt="" loading="lazy" />
													{:else}
														<span class="admin-media-kind-icon">{mediaKindLabel(m.kind)}</span>
													{/if}
												</div>
												<div class="admin-row-main">
													<div>
														<strong>{m.filename || m.id}</strong>
														<span class="vis-tag {m.referenced ? '' : 'admin-tag-danger'}">{m.referenced ? '使用中' : '孤立'}</span>
														<span class="vis-tag">{mediaKindLabel(m.kind)}</span>
														{#if m.width && m.height}<span class="muted small">{m.width}×{m.height}</span>{/if}
													</div>
													<div class="muted small">
														{formatMediaSize(m.size)} · {m.content_type} · 所有者 {m.account_handle || m.account_username || m.account_id}
													</div>
													<div class="muted small">
														{new Date(m.created_at).toLocaleString('ja-JP')} ·
														<a href={m.url} target="_blank" rel="noopener">開く</a>
													</div>
												</div>
											</div>
										{/each}
									</div>
									<div class="admin-media-pager">
										<span class="muted small">
											{adminMediaOffset + 1}–{Math.min(adminMediaOffset + adminMediaLimit, adminMediaTotal)} / {adminMediaTotal} 件
										</span>
										<span class="spacer"></span>
										<button
											class="ghost sm"
											onclick={() => void loadAdminMediaPage(-1)}
											disabled={adminMediaListLoading || adminMediaOffset === 0}>前へ</button>
										<button
											class="ghost sm"
											onclick={() => void loadAdminMediaPage(1)}
											disabled={adminMediaListLoading || adminMediaOffset + adminMediaLimit >= adminMediaTotal}>次へ</button>
									</div>
								{/if}
							{:else}
								<p class="muted small">使用量を読み込んでいます…</p>
							{/if}
						</div>
							</div>
						{/if}
					{/if}
					{#if adminPageForTab(adminTab) === 'announcements'}
						{#if adminTab === 'announcements' && hasAdminScope('announcements')}
							<div class="admin-panel-anchor" id="admin-anchor-announcements" data-admin-sub="announcements">
						<div class="settings-card">
							<h2>お知らせ管理</h2>
							<div class="composer-row" style="margin-bottom: 12px">
								<span class="muted small">公開中のお知らせはログインユーザーの画面にバナー表示されます。下書き（無効）と予約公開（指定日時以降に自動公開）に対応しています。</span>
								<span class="spacer"></span>
								<button class="primary sm" onclick={openAnnouncementCreate} disabled={adminBusy}>+ 新しいお知らせ</button>
							</div>
							{#if announcementFormOpen}
								<div class="feed-filter-editor" style="margin: 0 0 14px">
									<label class="field">
										タイトル
										<input bind:value={announcementTitle} maxlength="80" placeholder="例: メンテナンスのお知らせ" />
									</label>
									<label class="field">
										本文
										<textarea
											bind:value={announcementBody}
											rows="3"
											maxlength="1000"
											placeholder="お知らせの内容（1000文字まで）"></textarea>
									</label>
									<label class="field">
										予約公開（任意・空なら即時公開。指定日時までは下書き同様に非表示）
										<input type="datetime-local" bind:value={announcementPublishAt} />
									</label>
									<label class="field">
										有効期限（任意・空なら無期限）
										<input type="datetime-local" bind:value={announcementExpires} />
									</label>
									<label class="check-label">
										<input type="checkbox" bind:checked={announcementActive} /> 有効にする（ユーザーに表示）
									</label>
									<div class="composer-row">
										<div class="spacer"></div>
										<button class="ghost sm" onclick={closeAnnouncementForm} disabled={announcementBusy}>キャンセル</button>
										<button
											class="primary sm"
											onclick={saveAnnouncement}
											disabled={announcementBusy || !announcementTitle.trim() || !announcementBody.trim()}>
											{announcementBusy ? '保存中…' : announcementEditingId ? '更新' : '作成'}
										</button>
									</div>
								</div>
							{/if}
							{#each adminAnnouncements as a (a.id)}
								<div class="announcement-admin-row">
									<div class="admin-row-main">
										<div>
											<strong>{a.title}</strong>
											<span class="vis-tag announcement-state-{announcementState(a)}" style="margin-left: 6px">{announcementStateLabel(a)}</span>
										</div>
										<div class="muted small">
											作成 {new Date(a.created_at).toLocaleString('ja-JP')}
											{#if a.publish_at} · 予約公開 {new Date(a.publish_at).toLocaleString('ja-JP')}{/if}
											{#if a.expires_at} · 期限 {new Date(a.expires_at).toLocaleString('ja-JP')}{/if}
										</div>
										<div class="small announcement-body-preview">{a.body}</div>
									</div>
									<button class="ghost sm" onclick={() => toggleAdminAnnouncement(a)} disabled={adminBusy}>
										{a.active ? '無効化' : '有効化'}
									</button>
									<button class="ghost sm" onclick={() => openAnnouncementEdit(a)} disabled={adminBusy}>編集</button>
									<button class="ghost sm" onclick={() => deleteAdminAnnouncement(a)} disabled={adminBusy}>削除</button>
								</div>
							{/each}
							{#if adminAnnouncements.length === 0}
								<p class="muted small">お知らせはまだありません。</p>
							{/if}
						</div>
							</div>
						{/if}
					{/if}
				</div>
			</div>
		</div>
	</div>
	{/if}

{/if}
