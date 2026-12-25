// Package api implements the KNOTIA HTTP REST API (v1).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	captchapkg "github.com/knotia-project/knotia/server/captcha"
	feedssvc "github.com/knotia-project/knotia/server/feeds"
	"github.com/knotia-project/knotia/server/integration"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/knp"
	matrixsync "github.com/knotia-project/knotia/server/matrix"
	mediapkg "github.com/knotia-project/knotia/server/media"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/release"
	settingspkg "github.com/knotia-project/knotia/server/settings"
	"github.com/knotia-project/knotia/server/store"
	"github.com/knotia-project/knotia/server/webhooks"
	"github.com/nbd-wtf/go-nostr/nip19"
)

const maxRequestBody = 1 << 20 // 1 MiB

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{1,29}$`)

// RouteRegistrar is implemented by subsystems that mount their own HTTP routes
// on the server mux (for example the KNP service).
type RouteRegistrar interface {
	Register(mux *http.ServeMux)
}

// NostrPublisher validates client-signed Nostr events and broadcasts them to
// relays. Implemented by adapters/nostr.
type NostrPublisher interface {
	ParseSignedEventInfo(raw []byte) (eventID, pubkey string, err error)
	PublishSignedEventInfo(ctx context.Context, raw []byte) (accepted, total int, err error)
	IdentityPubKeyHex(ctx context.Context, identifier string) (string, error)
}

// ConcrntService exposes Concrnt community discovery and client-signed
// document commit (implemented by adapters/concrnt).
type ConcrntService interface {
	DiscoverCommunities(ctx context.Context) ([]model.CommunityInfo, error)
	Commit(ctx context.Context, signedDocument []byte) ([]byte, error)
}

// ATProtoSessionManager creates in-memory PDS sessions for linked AT Protocol
// identities (implemented by adapters/atproto).
type ATProtoSessionManager interface {
	CreateSession(ctx context.Context, accountID, identifier, appPassword string) (did, handle, pds string, err error)
	DeleteSession(accountID string)
}

// KNPKeyRotator rotates the KNP instance key (implemented by server/knp).
type KNPKeyRotator interface {
	RotateKey(grace time.Duration) (*knp.RotationResult, error)
}

// KNPObjectFetcher fetches a public object from a remote KNOTIA instance on
// demand (implemented by server/knp).
type KNPObjectFetcher interface {
	FetchRemoteObject(ctx context.Context, domain, id string) (*model.Post, error)
}

// DeliveryRetrier retries failed or dead-lettered deliveries immediately
// (implemented by server/knp).
type DeliveryRetrier interface {
	RetryDelivery(ctx context.Context, deliveryID string) (*model.Delivery, error)
	DeliveryRetryable(deliveryID string) bool
}

// RelayHooks pushes updated relay configurations to protocol adapters/services
// when an admin adds, toggles or removes a relay. Each hook receives the full
// list of stored relays for its protocol (including disabled entries).
type RelayHooks struct {
	Nostr       func(relays []model.Relay)
	ActivityPub func(relays []model.Relay)
	ATProto     func(relays []model.Relay)
	Concrnt     func(relays []model.Relay)
	Matrix      func(relays []model.Relay)
}

// Server wires the HTTP API to the store and interoperability layer.
type Server struct {
	store             *store.Memory
	router            *interop.Router
	caps              *interop.CapabilityManager
	resolver          *interop.IdentityResolver
	domain            string
	corsMu            sync.RWMutex
	corsOrigin        string
	logger            *slog.Logger
	clock             func() time.Time
	registrars        []RouteRegistrar
	webDir            string
	hub               *eventHub
	nostrPub          NostrPublisher
	atprotoSessions   ATProtoSessionManager
	concrntService    ConcrntService
	passkeys          *passkeyService
	loginLimiter      *rateLimiter
	twoFactorLimiter  *rateLimiter
	registerLimiter   *rateLimiter
	feedbackLimiter   *rateLimiter
	emailLimiter      *rateLimiter
	emailDigestMu     sync.Mutex
	captchaVerifier   CaptchaVerifier
	loginAttempts     *loginAttemptTracker
	mediaStorage      mediapkg.Storage
	feeds             *feedssvc.Service
	instanceURL       string
	knpKeys           KNPKeyRotator
	knpFetcher        KNPObjectFetcher
	deliveryRetrier   DeliveryRetrier
	relayHooks        RelayHooks
	editWindow        time.Duration
	settingsStore     *settingspkg.Store
	settingsDefaults  map[string]string
	settingsApply     func(values map[string]string) error
	statePersister    StatePersister
	accountMover      AccountMover
	matrixService     *matrixsync.Service
	integrations      *integration.Service
	concrntIngester   ConcrntIngester
	nostrBridge       NostrBridge
	pluginManager     PluginManager
	announcedMu       sync.Mutex
	announcedSched    map[string]bool
	reauthMu          sync.Mutex
	reauthTokens      map[string]adminReauthGrant
	pushMu            sync.Mutex
	startedAt         time.Time
	webhookDispatcher *webhooks.Dispatcher
	totpMu            sync.Mutex
	totpChallenges    map[string]totpChallenge
	postRateMu        sync.Mutex
	postRateTimes     map[string][]time.Time
}

// SetCORSOrigin changes the allowed browser origin at runtime.
func (s *Server) SetCORSOrigin(origin string) {
	s.corsMu.Lock()
	s.corsOrigin = strings.TrimSpace(origin)
	s.corsMu.Unlock()
}

// SetSettings configures the persisted admin settings store, the effective
// env/default values used when a key is not overridden, and the runtime apply
// hook invoked after settings are saved.
func (s *Server) SetSettings(st *settingspkg.Store, defaults map[string]string, apply func(values map[string]string) error) {
	s.settingsStore = st
	s.settingsDefaults = defaults
	s.settingsApply = apply
}

// SetCaptchaVerifier overrides the CAPTCHA verifier (used by tests).
func (s *Server) SetCaptchaVerifier(v CaptchaVerifier) {
	s.captchaVerifier = v
}

// SetRelayHooks installs runtime hooks applied after admin relay changes.
func (s *Server) SetRelayHooks(hooks RelayHooks) {
	s.relayHooks = hooks
}

// SetConcrntService enables Concrnt community discovery and client-signed
// commit endpoints.
func (s *Server) SetConcrntService(service ConcrntService) {
	s.concrntService = service
}

// SetMatrixService enables Matrix public room and room message read endpoints.
func (s *Server) SetMatrixService(service *matrixsync.Service) {
	s.matrixService = service
}

// ConcrntIngester stores newly committed Concrnt documents in the local
// timeline immediately (implemented by server/concrnt.Service).
type ConcrntIngester interface {
	IngestCommitted(ctx context.Context, signedDocument []byte) (*model.Post, error)
	RemoveCommitted(ctx context.Context, signedDocument []byte) (*model.Post, error)
}

// SetConcrntIngester enables immediate local ingestion of Concrnt commits.
func (s *Server) SetConcrntIngester(ingester ConcrntIngester) {
	s.concrntIngester = ingester
}

// SetKNPKeyRotator enables admin KNP key rotation.
func (s *Server) SetKNPKeyRotator(r KNPKeyRotator) {
	s.knpKeys = r
}

// SetKNPObjectFetcher enables on-demand fetching of remote KNP objects.
func (s *Server) SetKNPObjectFetcher(f KNPObjectFetcher) {
	s.knpFetcher = f
}

// SetDeliveryRetrier enables manual retry of failed/dead-lettered deliveries.
func (s *Server) SetDeliveryRetrier(r DeliveryRetrier) {
	s.deliveryRetrier = r
}

// SetMediaDir enables media storage on the local filesystem under dir.
func (s *Server) SetMediaDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		s.mediaStorage = nil
		return
	}
	s.mediaStorage = mediapkg.NewLocal(dir)
}

// SetMediaStorage installs a custom media backend (for example S3-compatible
// object storage). Passing nil disables media uploads.
func (s *Server) SetMediaStorage(storage mediapkg.Storage) {
	s.mediaStorage = storage
}

// SetEditWindow limits how long after creation a native post may be edited.
// Zero disables the limit.
func (s *Server) SetEditWindow(window time.Duration) {
	if window < 0 {
		window = 0
	}
	s.editWindow = window
}

// SetFeeds enables RSS/Atom feed subscriptions and outbound feeds.
func (s *Server) SetFeeds(service *feedssvc.Service) {
	s.feeds = service
}

// SetInstanceURL sets the public base URL used in outbound feed links.
func (s *Server) SetInstanceURL(instanceURL string) {
	s.instanceURL = strings.TrimRight(strings.TrimSpace(instanceURL), "/")
}

// SetNostrPublisher enables client-signed Nostr event broadcasting via
// POST /api/v1/nostr/events.
func (s *Server) SetNostrPublisher(p NostrPublisher) {
	s.nostrPub = p
}

// SetNostrBridge enables instance-signed Nostr note publishing for users
// without a personal Nostr key.
func (s *Server) SetNostrBridge(b NostrBridge) {
	s.nostrBridge = b
}

// SetATProtoSessionManager enables PDS session creation via
// POST /api/v1/atproto/session.
func (s *Server) SetATProtoSessionManager(m ATProtoSessionManager) {
	s.atprotoSessions = m
}

// SetKNP registers the KNP HTTP endpoints (discovery, keys, inbox, users,
// objects, followers) alongside the REST API.
func (s *Server) SetKNP(r RouteRegistrar) {
	s.AddRoutes(r)
}

// AddRoutes mounts an additional subsystem's HTTP routes (for example KNP or
// ActivityPub endpoints) alongside the REST API.
func (s *Server) AddRoutes(r RouteRegistrar) {
	if r != nil {
		s.registrars = append(s.registrars, r)
	}
}

// SetWebDir enables serving the built SvelteKit web client (SPA with fallback
// to index.html) from dir. API, KNP and discovery routes take precedence.
func (s *Server) SetWebDir(dir string) {
	s.webDir = dir
}

// New creates an API server.
func New(
	st *store.Memory,
	router *interop.Router,
	caps *interop.CapabilityManager,
	resolver *interop.IdentityResolver,
	domain, corsOrigin string,
	logger *slog.Logger,
	clock func() time.Time,
) *Server {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	srv := &Server{
		store:             st,
		router:            router,
		caps:              caps,
		resolver:          resolver,
		domain:            domain,
		corsOrigin:        corsOrigin,
		logger:            logger,
		clock:             clock,
		hub:               newEventHub(),
		startedAt:         clock().UTC(),
		webhookDispatcher: webhooks.NewDispatcher(st, domain, logger, clock),
		totpChallenges:    make(map[string]totpChallenge),
		loginLimiter:      newRateLimiter(5, 5*time.Minute),
		twoFactorLimiter:  newRateLimiter(10, 5*time.Minute),
		registerLimiter:   newRateLimiter(10, time.Hour),
		feedbackLimiter:   newRateLimiter(10, time.Hour),
		emailLimiter:      newRateLimiter(10, time.Hour),
		captchaVerifier:   captchapkg.New(),
		loginAttempts:     newLoginAttemptTracker(),
		postRateTimes:     make(map[string][]time.Time),
	}
	if st != nil {
		st.SetNotificationHook(srv.handleNotificationPush)
	}
	return srv
}

// Handler returns the HTTP handler with all routes and middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /api/v1/meta", s.handleAPIMeta)
	mux.HandleFunc("GET /api/docs", s.handleAPIDocs)
	mux.HandleFunc("GET /api/openapi.json", s.handleOpenAPI)
	mux.HandleFunc("GET /api/v1/capabilities", s.handleCapabilities)
	s.registerEmojiRoutes(mux)
	s.registerSafetyRoutes(mux)
	s.registerDMRoutes(mux)
	s.registerDraftRoutes(mux)
	s.registerListRoutes(mux)
	s.registerSavedSearchRoutes(mux)
	s.registerFeedbackRoutes(mux)
	s.registerAnnouncementRoutes(mux)
	s.registerSocialRoutes(mux)
	s.registerIntegrationRoutes(mux)
	mux.HandleFunc("PATCH /api/v1/feeds/{id}", s.handleUpdateFeed)
	mux.HandleFunc("GET /api/v1/updates", s.handleListUpdates)
	mux.HandleFunc("GET /api/v1/updates/{version}", s.handleGetUpdate)

	mux.HandleFunc("POST /api/v1/auth/register", s.handleRegister)
	mux.HandleFunc("GET /api/v1/auth/registration", s.handleRegistrationInfo)
	mux.HandleFunc("GET /api/v1/auth/captcha", s.handleCaptchaConfig)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	s.registerTwoFactorRoutes(mux)
	s.registerSessionRoutes(mux)
	mux.HandleFunc("POST /api/v1/auth/password-reset", s.handlePasswordReset)
	mux.HandleFunc("POST /api/v1/auth/password-reset/email", s.handleRequestPasswordResetEmail)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/me", s.handleMe)
	mux.HandleFunc("GET /api/v1/auth/tokens", s.handleListTokens)
	mux.HandleFunc("POST /api/v1/auth/tokens", s.handleCreateToken)
	mux.HandleFunc("GET /api/v1/auth/passkeys", s.handleListPasskeys)
	mux.HandleFunc("POST /api/v1/auth/passkeys/register/begin", s.handlePasskeyRegisterBegin)
	mux.HandleFunc("POST /api/v1/auth/passkeys/register/finish", s.handlePasskeyRegisterFinish)
	mux.HandleFunc("POST /api/v1/auth/passkeys/login/begin", s.handlePasskeyLoginBegin)
	mux.HandleFunc("POST /api/v1/auth/passkeys/login/finish", s.handlePasskeyLoginFinish)
	mux.HandleFunc("DELETE /api/v1/auth/passkeys/{id}", s.handleDeletePasskey)
	mux.HandleFunc("POST /api/v1/auth/tokens/{id}/rotate", s.handleRotateToken)
	mux.HandleFunc("PATCH /api/v1/auth/tokens/{id}", s.handleUpdateToken)
	mux.HandleFunc("DELETE /api/v1/auth/tokens/{id}", s.handleRevokeToken)
	mux.HandleFunc("GET /api/v1/stream", s.handleStream)
	mux.HandleFunc("GET /api/v1/feeds", s.handleListFeeds)
	mux.HandleFunc("POST /api/v1/feeds", s.handleAddFeed)
	mux.HandleFunc("GET /api/v1/feeds/items", s.handleFeedItems)
	mux.HandleFunc("GET /api/v1/feeds/opml", s.handleExportOPML)
	mux.HandleFunc("POST /api/v1/feeds/opml", s.handleImportOPML)
	mux.HandleFunc("GET /api/v1/feeds/websub/callback/{token}", s.handleWebSubCallbackVerify)
	mux.HandleFunc("POST /api/v1/feeds/websub/callback/{token}", s.handleWebSubCallbackPush)
	mux.HandleFunc("DELETE /api/v1/feeds/{id}", s.handleDeleteFeed)
	mux.HandleFunc("POST /api/v1/feeds/{id}/refresh", s.handleRefreshFeed)
	mux.HandleFunc("GET /feed.xml", s.handleRSSFeed)
	mux.HandleFunc("GET /atom.xml", s.handleAtomFeed)
	mux.HandleFunc("GET /users/{username}/feed.xml", s.handleRSSFeed)
	mux.HandleFunc("GET /users/{username}/atom.xml", s.handleAtomFeed)

	mux.HandleFunc("GET /api/v1/accounts", s.handleListAccounts)
	mux.HandleFunc("POST /api/v1/accounts", s.handleRegister)
	mux.HandleFunc("GET /api/v1/accounts/{id}", s.handleGetAccount)
	mux.HandleFunc("GET /api/v1/accounts/{id}/posts", s.handleAccountPosts)
	mux.HandleFunc("GET /api/v1/accounts/{id}/identities", s.handleListIdentities)
	mux.HandleFunc("POST /api/v1/accounts/{id}/identities", s.handleLinkIdentity)
	mux.HandleFunc("PATCH /api/v1/accounts/me", s.handleUpdateProfile)
	mux.HandleFunc("DELETE /api/v1/accounts/me", s.handleDeleteOwnAccount)
	mux.HandleFunc("GET /api/v1/accounts/me/email", s.handleGetAccountEmail)
	mux.HandleFunc("PUT /api/v1/accounts/me/email", s.handleSetAccountEmail)
	mux.HandleFunc("POST /api/v1/accounts/me/email/verify", s.handleVerifyAccountEmail)
	mux.HandleFunc("DELETE /api/v1/accounts/me/email", s.handleDeleteAccountEmail)
	mux.HandleFunc("GET /api/v1/accounts/me/email/preferences", s.handleGetEmailPreferences)
	mux.HandleFunc("PUT /api/v1/accounts/me/email/preferences", s.handleUpdateEmailPreferences)
	mux.HandleFunc("POST /api/v1/accounts/me/email/test", s.handleSendTestEmail)
	mux.HandleFunc("PUT /api/v1/accounts/me/pinned-post", s.handleSetPinnedPost)
	mux.HandleFunc("POST /api/v1/accounts/me/move", s.handleMoveAccount)
	mux.HandleFunc("GET /api/v1/accounts/me/export", s.handleExportAccount)
	mux.HandleFunc("POST /api/v1/accounts/me/import", s.handleImportAccount)
	mux.HandleFunc("POST /api/v1/accounts/me/import/remote", s.handleRemoteImportAccount)
	mux.HandleFunc("GET /api/v1/media", s.handleListOwnMedia)
	mux.HandleFunc("POST /api/v1/media", s.handleUploadMedia)
	mux.HandleFunc("DELETE /api/v1/media/{id}", s.handleDeleteMedia)
	mux.HandleFunc("GET /media/{id}", s.handleGetMedia)

	mux.HandleFunc("GET /api/v1/timeline", s.handleTimeline)
	mux.HandleFunc("GET /api/v1/timeline/views", s.handleListTimelineViews)
	mux.HandleFunc("POST /api/v1/timeline/views", s.handleCreateTimelineView)
	mux.HandleFunc("POST /api/v1/timeline/views/reorder", s.handleReorderTimelineViews)
	mux.HandleFunc("PATCH /api/v1/timeline/views/{id}", s.handleUpdateTimelineView)
	mux.HandleFunc("DELETE /api/v1/timeline/views/{id}", s.handleDeleteTimelineView)
	mux.HandleFunc("POST /api/v1/posts", s.handleCreatePost)
	mux.HandleFunc("GET /api/v1/posts/{id}", s.handleGetPost)
	mux.HandleFunc("GET /api/v1/posts/{id}/revisions", s.handlePostRevisions)
	mux.HandleFunc("PATCH /api/v1/posts/{id}", s.handleEditPost)
	mux.HandleFunc("DELETE /api/v1/posts/{id}", s.handleDeletePost)
	mux.HandleFunc("GET /api/v1/posts/{id}/crossposts", s.handleListPostCrossposts)
	mux.HandleFunc("POST /api/v1/posts/{id}/crossposts", s.handleRegisterCrosspost)
	mux.HandleFunc("GET /api/v1/crossposts", s.handleListCrossposts)
	mux.HandleFunc("POST /api/v1/crossposts", s.handleRegisterStandaloneCrosspost)
	mux.HandleFunc("DELETE /api/v1/crossposts/{id}", s.handleDeleteCrosspost)
	mux.HandleFunc("POST /api/v1/crossposts/{id}/delete", s.handleDeleteCrosspostRemote)
	mux.HandleFunc("POST /api/v1/posts/{id}/reply", s.handleReply)
	mux.HandleFunc("POST /api/v1/posts/{id}/like", s.handleLike)
	mux.HandleFunc("DELETE /api/v1/posts/{id}/like", s.handleUnlike)
	mux.HandleFunc("POST /api/v1/posts/{id}/react", s.handleReact)
	mux.HandleFunc("DELETE /api/v1/posts/{id}/react", s.handleUnreact)
	mux.HandleFunc("POST /api/v1/posts/{id}/repost", s.handleRepost)
	mux.HandleFunc("DELETE /api/v1/posts/{id}/repost", s.handleUnrepost)
	mux.HandleFunc("POST /api/v1/posts/{id}/poll/vote", s.handleVotePoll)

	mux.HandleFunc("POST /api/v1/follows", s.handleFollow)
	mux.HandleFunc("GET /api/v1/search", s.handleSearch)
	mux.HandleFunc("GET /api/v1/trends", s.handleTrends)
	mux.HandleFunc("GET /api/v1/tags/{tag}", s.handleTagTimeline)
	mux.HandleFunc("POST /api/v1/nostr/events", s.handleNostrEvent)
	mux.HandleFunc("POST /api/v1/nostr/bridge/post", s.handleNostrBridgePost)
	mux.HandleFunc("GET /api/v1/bridges", s.handleBridges)
	mux.HandleFunc("POST /api/v1/atproto/session", s.handleATProtoSession)
	mux.HandleFunc("GET /api/v1/atproto/session", s.handleATProtoSessionStatus)
	mux.HandleFunc("DELETE /api/v1/atproto/session", s.handleATProtoSessionDelete)
	mux.HandleFunc("GET /api/v1/atproto/oauth/client-metadata.json", s.handleATProtoOAuthClientMetadata)
	mux.HandleFunc("POST /api/v1/atproto/oauth/start", s.handleATProtoOAuthStart)
	mux.HandleFunc("GET /api/v1/atproto/oauth/callback", s.handleATProtoOAuthCallback)
	mux.HandleFunc("GET /api/v1/concrnt/communities", s.handleConcrntCommunities)
	mux.HandleFunc("POST /api/v1/concrnt/commit", s.handleConcrntCommit)
	mux.HandleFunc("GET /api/v1/matrix/rooms", s.handleMatrixRooms)
	mux.HandleFunc("GET /api/v1/matrix/rooms/{roomID}/messages", s.handleMatrixRoomMessages)
	mux.HandleFunc("GET /api/v1/notifications", s.handleNotifications)
	mux.HandleFunc("POST /api/v1/notifications/read", s.handleNotificationsRead)
	s.registerPushRoutes(mux)
	mux.HandleFunc("GET /api/v1/deliveries", s.handleDeliveries)

	mux.HandleFunc("GET /api/v1/admin/login-attempts", s.handleAdminLoginAttempts)
	mux.HandleFunc("DELETE /api/v1/admin/login-attempts", s.handleAdminClearLoginAttempts)
	mux.HandleFunc("GET /api/v1/admin/overview", s.handleAdminOverview)
	mux.HandleFunc("GET /api/v1/admin/system", s.handleAdminSystem)
	s.registerWebhookRoutes(mux)
	mux.HandleFunc("GET /api/v1/admin/users", s.handleAdminUsers)
	mux.HandleFunc("GET /api/v1/admin/users/{id}", s.handleAdminUserDetail)
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}", s.handleAdminUpdateUser)
	mux.HandleFunc("POST /api/v1/admin/users/{id}/password-reset", s.handleAdminUserPasswordReset)
	mux.HandleFunc("POST /api/v1/admin/users/{id}/2fa/reset", s.handleAdminResetUserTwoFactor)
	mux.HandleFunc("POST /api/v1/admin/users/{id}/revoke-sessions", s.handleAdminRevokeUserSessions)
	mux.HandleFunc("POST /api/v1/admin/users/{id}/revoke-tokens", s.handleAdminRevokeUserTokens)
	mux.HandleFunc("DELETE /api/v1/admin/users/{id}/tokens/{tokenId}", s.handleAdminRevokeUserToken)
	mux.HandleFunc("DELETE /api/v1/admin/users/{id}/passkeys/{passkeyId}", s.handleAdminRevokeUserPasskey)
	mux.HandleFunc("POST /api/v1/admin/users/{id}/anonymize", s.handleAdminAnonymizeUser)
	mux.HandleFunc("GET /api/v1/admin/settings", s.handleAdminGetSettings)
	mux.HandleFunc("PATCH /api/v1/admin/settings", s.handleAdminUpdateSettings)
	mux.HandleFunc("POST /api/v1/admin/settings/reset", s.handleAdminResetSettings)
	mux.HandleFunc("GET /api/v1/admin/settings/export", s.handleAdminExportSettings)
	mux.HandleFunc("POST /api/v1/admin/settings/import", s.handleAdminImportSettings)
	mux.HandleFunc("POST /api/v1/admin/maintenance", s.handleAdminSetMaintenance)
	mux.HandleFunc("GET /api/v1/admin/backup", s.handleAdminBackupDownload)
	mux.HandleFunc("POST /api/v1/admin/restore", s.handleAdminBackupRestore)
	mux.HandleFunc("GET /api/v1/admin/media", s.handleAdminListMedia)
	mux.HandleFunc("GET /api/v1/admin/media/stats", s.handleAdminMediaStats)
	mux.HandleFunc("POST /api/v1/admin/media/cleanup", s.handleAdminCleanupOrphanMedia)
	mux.HandleFunc("GET /api/v1/admin/registration", s.handleAdminRegistration)
	mux.HandleFunc("PUT /api/v1/admin/registration", s.handleAdminUpdateRegistration)
	mux.HandleFunc("POST /api/v1/admin/registration/pending/{id}/approve", s.handleAdminApprovePending)
	mux.HandleFunc("POST /api/v1/admin/registration/pending/{id}/reject", s.handleAdminRejectPending)
	mux.HandleFunc("GET /api/v1/admin/invites", s.handleAdminListInvites)
	mux.HandleFunc("POST /api/v1/admin/invites", s.handleAdminCreateInvite)
	mux.HandleFunc("DELETE /api/v1/admin/invites/{id}", s.handleAdminRevokeInvite)
	mux.HandleFunc("GET /api/v1/admin/federation", s.handleAdminFederation)
	mux.HandleFunc("PUT /api/v1/admin/federation", s.handleAdminFederationUpdate)
	mux.HandleFunc("POST /api/v1/admin/federation/block", s.handleAdminFederationBlock)
	mux.HandleFunc("GET /api/v1/admin/deliveries", s.handleAdminDeliveries)
	mux.HandleFunc("GET /api/v1/admin/deliveries/{id}", s.handleAdminDeliveryDetail)
	mux.HandleFunc("POST /api/v1/admin/deliveries/retry", s.handleAdminDeliveriesRetry)
	mux.HandleFunc("POST /api/v1/admin/deliveries/{id}/retry", s.handleAdminDeliveryRetry)
	mux.HandleFunc("GET /api/v1/admin/reports", s.handleAdminReports)
	mux.HandleFunc("POST /api/v1/admin/reports/{id}/resolve", s.handleAdminResolveReport)
	mux.HandleFunc("DELETE /api/v1/admin/posts/{id}", s.handleAdminDeletePost)
	mux.HandleFunc("GET /api/v1/admin/audit", s.handleAdminAudit)
	mux.HandleFunc("POST /api/v1/admin/reauth", s.handleAdminReauth)
	mux.HandleFunc("POST /api/v1/admin/knp/rotate-key", s.handleAdminRotateKNPKey)
	mux.HandleFunc("GET /api/v1/admin/plugins", s.handleAdminListPlugins)
	mux.HandleFunc("PUT /api/v1/admin/plugins", s.handleAdminUpdatePlugins)
	mux.HandleFunc("POST /api/v1/admin/plugins/{protocol}/reset", s.handleAdminResetPlugin)
	mux.HandleFunc("POST /api/v1/admin/plugins/{protocol}/test", s.handleAdminTestPlugin)
	mux.HandleFunc("POST /api/v1/admin/plugins/test-all", s.handleAdminTestPlugins)
	mux.HandleFunc("GET /api/v1/admin/relays", s.handleAdminListRelays)
	mux.HandleFunc("POST /api/v1/admin/relays", s.handleAdminAddRelay)
	mux.HandleFunc("PATCH /api/v1/admin/relays/{id}", s.handleAdminUpdateRelay)
	mux.HandleFunc("DELETE /api/v1/admin/relays/{id}", s.handleAdminDeleteRelay)
	mux.HandleFunc("POST /api/v1/reports", s.handleCreateReport)
	mux.HandleFunc("GET /api/v1/remote/profile", s.handleRemoteProfile)
	mux.HandleFunc("GET /api/v1/remote/post", s.handleRemotePost)

	for _, r := range s.registrars {
		r.Register(mux)
	}
	if s.webDir != "" {
		mux.Handle("/", staticHandler(s.webDir))
	}

	return s.middleware(mux)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.corsMu.RLock()
		corsOrigin := s.corsOrigin
		s.corsMu.RUnlock()
		if corsOrigin != "" {
			w.Header().Set("Access-Control-Allow-Origin", corsOrigin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.handleMaintenanceCheck(w, r, next)
	})
}

// ---- DTOs ----

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorResponse struct {
	Error errorDetail `json:"error"`
}

type accountStats struct {
	Posts     int `json:"posts"`
	Following int `json:"following"`
	Followers int `json:"followers"`
}

type accountView struct {
	*model.Account
	LinkedIdentities            []model.LinkedIdentity `json:"linked_identities"`
	Stats                       accountStats           `json:"stats"`
	IsFollowing                 bool                   `json:"is_following,omitempty"`
	FollowID                    string                 `json:"follow_id,omitempty"`
	ActorURL                    string                 `json:"actor_url,omitempty"`
	AdminScopes                 []string               `json:"admin_scopes,omitempty"`
	TwoFactorEnrollmentRequired bool                   `json:"two_factor_enrollment_required,omitempty"`
}

type pollView struct {
	TotalVotes int      `json:"total_votes"`
	Expired    bool     `json:"expired"`
	MyVotes    []string `json:"my_votes,omitempty"`
}

type postView struct {
	model.Post
	Reactions          model.ReactionSummary `json:"reactions"`
	QuotedPost         *postView             `json:"quoted_post,omitempty"`
	ViewerPoll         *pollView             `json:"viewer_poll,omitempty"`
	Bookmarked         bool                  `json:"bookmarked,omitempty"`
	BookmarkFolder     string                `json:"bookmark_folder,omitempty"`
	ThreadRootID       string                `json:"thread_root_id,omitempty"`
	ViewerThreadMuted  bool                  `json:"viewer_thread_muted,omitempty"`
	ViewerThreadMuteID string                `json:"viewer_thread_mute_id,omitempty"`
}

// ---- Handlers ----

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "knotia",
		"version": release.CurrentVersion,
		"time":    s.clock().UTC(),
	})
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	matrix, err := s.caps.Matrix(r.Context())
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"capabilities": matrix,
		"version":      release.CurrentVersion,
	})
}

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	accounts := s.store.ListAccounts()
	views := make([]accountView, 0, len(accounts))
	for i := range accounts {
		views = append(views, s.accountView(&accounts[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": views,
		"count":    len(views),
		"domain":   s.domain,
	})
}

func (s *Server) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	account, err := s.findAccount(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	view := s.accountView(account)
	if viewerID := s.optionalAccountID(r); viewerID != "" && viewerID != account.ID {
		if follow := s.findFollow(viewerID, model.AuthorFromAccount(account)); follow != nil {
			view.IsFollowing = true
			view.FollowID = follow.ID
		}
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleListIdentities(w http.ResponseWriter, r *http.Request) {
	account, err := s.findAccount(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	identities := s.store.ListIdentities(account.ID)
	writeJSON(w, http.StatusOK, map[string]any{"identities": identities, "count": len(identities)})
}

func (s *Server) handleLinkIdentity(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	account, err := s.findAccount(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if account.ID != current.ID && current.Role != model.RoleAdmin {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	var req struct {
		Protocol   string      `json:"protocol"`
		Identifier string      `json:"identifier"`
		Proof      model.Proof `json:"proof"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	protocol := model.Protocol(strings.ToLower(strings.TrimSpace(req.Protocol)))
	if protocol == "" || protocol == model.ProtocolKnotia {
		s.writeError(w, fmt.Errorf("%w: protocol must be an external protocol", interop.ErrInvalidInput))
		return
	}
	if strings.TrimSpace(req.Identifier) == "" {
		s.writeError(w, fmt.Errorf("%w: identifier is required", interop.ErrInvalidInput))
		return
	}
	a, ok := s.registryAdapter(protocol)
	if !ok {
		s.writeError(w, &interop.CapabilityError{Protocol: protocol, Reason: "no adapter registered for this protocol"})
		return
	}
	verifier, ok := a.(adapter.ProofVerifier)
	if !ok {
		s.writeError(w, fmt.Errorf("%w: proof verification for %s is not available in this build", adapter.ErrNotImplemented, protocol.DisplayName()))
		return
	}
	if err := verifier.VerifyOwnership(r.Context(), req.Identifier, req.Proof); err != nil {
		s.writeError(w, fmt.Errorf("%w: ownership proof failed: %v", interop.ErrInvalidInput, err))
		return
	}
	now := s.clock().UTC()
	li := &model.LinkedIdentity{
		ID:            model.NewID("identity"),
		AccountID:     account.ID,
		Protocol:      protocol,
		Identifier:    req.Identifier,
		DisplayHandle: req.Identifier,
		Proof:         req.Proof,
		Verified:      true,
		CreatedAt:     now,
		VerifiedAt:    &now,
	}
	if parsed, err := s.resolver.Parse(req.Identifier); err == nil {
		li.Instance = parsed.Instance
		if parsed.Handle != "" {
			li.DisplayHandle = parsed.Handle
		}
	}
	if err := s.store.AddIdentity(li); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "identities"})
	writeJSON(w, http.StatusCreated, li)
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50, 1, 200)
	var protocolFilter map[model.Protocol]bool
	if rawList := strings.TrimSpace(r.URL.Query().Get("protocols")); rawList != "" {
		protocolFilter = make(map[model.Protocol]bool)
		for _, part := range strings.Split(rawList, ",") {
			p := model.Protocol(strings.ToLower(strings.TrimSpace(part)))
			if p == "" {
				continue
			}
			if !p.Valid() {
				if _, ok := s.router.Adapter(p); !ok {
					s.writeError(w, fmt.Errorf("%w: unknown protocol %q", interop.ErrInvalidInput, p))
					return
				}
			}
			protocolFilter[p] = true
		}
		if len(protocolFilter) == 0 {
			s.writeError(w, fmt.Errorf("%w: protocols must contain at least one protocol", interop.ErrInvalidInput))
			return
		}
	} else {
		protocol := model.Protocol(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("protocol"))))
		if protocol != "" {
			if !protocol.Valid() {
				if _, ok := s.router.Adapter(protocol); !ok {
					s.writeError(w, fmt.Errorf("%w: unknown protocol %q", interop.ErrInvalidInput, protocol))
					return
				}
			}
			protocolFilter = map[model.Protocol]bool{protocol: true}
		}
	}
	viewerID := s.optionalAccountID(r)
	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	var posts []model.Post
	switch scope {
	case "home":
		current, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		viewerID = current.ID
		posts = s.store.ListHomeTimeline(current.ID, 0, "")
	case "local":
		posts = s.store.ListLocalTimeline(0, "")
	case "", "global", "federated":
		posts = s.store.ListTimeline(0, "")
	default:
		s.writeError(w, fmt.Errorf("%w: unknown timeline scope %q", interop.ErrInvalidInput, scope))
		return
	}
	if len(protocolFilter) > 0 {
		filtered := make([]model.Post, 0, len(posts))
		for _, p := range posts {
			if protocolFilter[p.Source.Protocol] {
				filtered = append(filtered, p)
			}
		}
		posts = filtered
	}
	community := strings.TrimSpace(r.URL.Query().Get("community"))
	if community != "" {
		filtered := make([]model.Post, 0, len(posts))
		for _, p := range posts {
			if p.Community != nil && strings.EqualFold(p.Community.URI, community) {
				filtered = append(filtered, p)
			}
		}
		posts = filtered
	}
	posts = s.filterPostsForViewer(posts, viewerID)
	total := len(posts)
	offset := queryInt(r, "offset", 0, 0, 100000)
	if offset > len(posts) {
		offset = len(posts)
	}
	posts = posts[offset:]
	if len(posts) > limit {
		posts = posts[:limit]
	}
	views := s.postViewsFor(posts, viewerID)
	writeJSON(w, http.StatusOK, map[string]any{
		"posts": views, "count": len(views), "scope": scope,
		"total": total, "has_more": offset+len(views) < total,
	})
}

func (s *Server) handleAccountPosts(w http.ResponseWriter, r *http.Request) {
	account, err := s.findAccount(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	limit := queryInt(r, "limit", 50, 1, 200)
	viewerID := s.optionalAccountID(r)
	posts := s.store.ListPostsByAuthor(account.ID, 0)
	posts = s.filterPostsForViewer(posts, viewerID)
	if len(posts) > limit {
		posts = posts[:limit]
	}
	views := s.postViewsFor(posts, viewerID)
	writeJSON(w, http.StatusOK, map[string]any{"posts": views, "count": len(views)})
}

type trendTag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (s *Server) handleTrends(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 10, 1, 50)
	posts := s.filterPostsForViewer(s.store.ListTimeline(300, ""), s.optionalAccountID(r))
	counts := make(map[string]int)
	names := make(map[string]string)
	for _, p := range posts {
		for _, tag := range p.Tags {
			if tag.Type != "" && tag.Type != "hashtag" {
				continue
			}
			name := strings.TrimSpace(tag.Name)
			if name == "" {
				continue
			}
			if !strings.HasPrefix(name, "#") {
				name = "#" + name
			}
			key := strings.ToLower(name)
			counts[key]++
			if _, ok := names[key]; !ok {
				names[key] = name
			}
		}
	}
	tags := make([]trendTag, 0, len(counts))
	for key, count := range counts {
		tags = append(tags, trendTag{Name: names[key], Count: count})
	}
	sort.Slice(tags, func(i, j int) bool {
		if tags[i].Count != tags[j].Count {
			return tags[i].Count > tags[j].Count
		}
		return tags[i].Name < tags[j].Name
	})
	if len(tags) > limit {
		tags = tags[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags, "count": len(tags)})
}

func (s *Server) handleCreatePost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	var req struct {
		AccountID      string             `json:"account_id"`
		Content        string             `json:"content"`
		ContentWarning string             `json:"content_warning"`
		Visibility     string             `json:"visibility"`
		Attachments    []model.Attachment `json:"attachments"`
		Tags           []model.Tag        `json:"tags"`
		Mentions       []string           `json:"mentions"`
		QuotedPostID   string             `json:"quoted_post_id"`
		Poll           *pollRequest       `json:"poll"`
		Targets        []string           `json:"targets"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.AccountID == "" {
		req.AccountID = current.ID
	}
	if req.AccountID != current.ID {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	if !s.enforcePostingPolicy(w, current, req.Content, req.ContentWarning) {
		return
	}
	var poll *model.Poll
	if req.Poll != nil {
		built, buildErr := buildPoll(req.Poll, s.clock().UTC())
		if buildErr != nil {
			s.writeError(w, buildErr)
			return
		}
		poll = built
	}
	res, err := s.router.CreatePost(r.Context(), req.AccountID, interop.PublishInput{
		Content:        req.Content,
		ContentWarning: req.ContentWarning,
		Visibility:     model.Visibility(req.Visibility),
		Attachments:    req.Attachments,
		Tags:           req.Tags,
		Mentions:       req.Mentions,
		QuotedPostID:   req.QuotedPostID,
		Poll:           poll,
		Targets:        req.Targets,
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.recordPosting(current.ID, s.clock().UTC())
	s.emitWebhookEvent(model.WebhookEventPostCreated, map[string]any{
		"post_id": res.Post.ID, "account_id": res.Post.Author.LocalAccountID,
		"author_handle": res.Post.Author.Handle, "author_display_name": res.Post.Author.DisplayName,
		"content": res.Post.Content, "visibility": string(res.Post.Visibility),
		"protocol": string(res.Post.Source.Protocol), "in_reply_to": res.Post.InReplyTo,
		"created_at": res.Post.CreatedAt,
	})
	s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"post":       s.postViewFor(res.Post, current.ID),
		"deliveries": res.Deliveries,
	})
}

func (s *Server) handleGetPost(w http.ResponseWriter, r *http.Request) {
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if post.Deleted {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	viewerID := s.optionalAccountID(r)
	if s.isBlockedBetween(viewerID, post.Author) {
		s.writeBlockedError(w)
		return
	}
	writeJSON(w, http.StatusOK, s.postViewFor(*post, viewerID))
}

func (s *Server) handleDeletePost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	var req struct {
		AccountID string `json:"account_id"`
	}
	if r.ContentLength != 0 {
		if err := s.decodeJSON(r, &req); err != nil {
			s.writeError(w, err)
			return
		}
	}
	if req.AccountID == "" {
		req.AccountID = current.ID
	}
	if req.AccountID != current.ID {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	postID := r.PathValue("id")
	if r.URL.Query().Get("results") == "1" {
		deliveries, err := s.router.DeletePostWithDeliveries(r.Context(), req.AccountID, postID)
		if err != nil {
			s.writeError(w, err)
			return
		}
		s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": current.ID})
		writeJSON(w, http.StatusOK, map[string]any{
			"post_id": postID, "deleted": true, "deliveries": deliveries,
		})
		return
	}
	if err := s.router.DeletePost(r.Context(), req.AccountID, postID); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReply(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	var req struct {
		AccountID      string `json:"account_id"`
		Content        string `json:"content"`
		ContentWarning string `json:"content_warning"`
		Visibility     string `json:"visibility"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.AccountID == "" {
		req.AccountID = current.ID
	}
	if req.AccountID != current.ID {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	if parent, err := s.store.GetPost(r.PathValue("id")); err == nil && s.isBlockedBetween(current.ID, parent.Author) {
		s.writeBlockedError(w)
		return
	}
	if !s.enforcePostingPolicy(w, current, req.Content, req.ContentWarning) {
		return
	}
	res, err := s.router.ReplyWithWarning(r.Context(), req.AccountID, r.PathValue("id"), req.Content, req.Visibility, req.ContentWarning)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.recordPosting(current.ID, s.clock().UTC())
	s.emitWebhookEvent(model.WebhookEventPostCreated, map[string]any{
		"post_id": res.Post.ID, "account_id": res.Post.Author.LocalAccountID,
		"author_handle": res.Post.Author.Handle, "author_display_name": res.Post.Author.DisplayName,
		"content": res.Post.Content, "visibility": string(res.Post.Visibility),
		"protocol": string(res.Post.Source.Protocol), "in_reply_to": res.Post.InReplyTo,
		"created_at": res.Post.CreatedAt,
	})
	s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"post":       s.postViewFor(res.Post, current.ID),
		"deliveries": res.Deliveries,
	})
}

type interactionRequest struct {
	AccountID string `json:"account_id"`
	Emoji     string `json:"emoji,omitempty"`
}

func (s *Server) handleLike(w http.ResponseWriter, r *http.Request) {
	s.handleInteraction(w, r, "like")
}

func (s *Server) handleReact(w http.ResponseWriter, r *http.Request) {
	s.handleInteraction(w, r, "react")
}

func (s *Server) handleRepost(w http.ResponseWriter, r *http.Request) {
	s.handleInteraction(w, r, "repost")
}

func (s *Server) handleUnlike(w http.ResponseWriter, r *http.Request) {
	s.handleReactionRemoval(w, r, "like")
}

func (s *Server) handleUnreact(w http.ResponseWriter, r *http.Request) {
	s.handleReactionRemoval(w, r, "react")
}

func (s *Server) handleUnrepost(w http.ResponseWriter, r *http.Request) {
	s.handleReactionRemoval(w, r, "repost")
}

func (s *Server) handleReactionRemoval(w http.ResponseWriter, r *http.Request, kind string) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	postID := r.PathValue("id")
	if post, err := s.store.GetPost(postID); err == nil && s.isBlockedBetween(current.ID, post.Author) {
		s.writeBlockedError(w)
		return
	}
	var (
		res *interop.InteractionResult
		err error
	)
	switch kind {
	case "like":
		res, err = s.router.Unlike(r.Context(), current.ID, postID)
	case "react":
		emoji := strings.TrimSpace(r.URL.Query().Get("emoji"))
		if emoji == "" {
			s.writeError(w, newInvalidInput("emoji query parameter is required"))
			return
		}
		res, err = s.router.Unreact(r.Context(), current.ID, postID, emoji)
	case "repost":
		res, err = s.router.Unrepost(r.Context(), current.ID, postID)
	default:
		err = interop.ErrInvalidInput
	}
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "interactions", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{
		"reaction": res.Reaction,
		"delivery": res.Delivery,
		"removed":  res.Removed,
		"summary":  s.reactionSummaryFor(postID, current.ID),
	})
}

func (s *Server) handleInteraction(w http.ResponseWriter, r *http.Request, kind string) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req interactionRequest
	if r.ContentLength != 0 {
		if err := s.decodeJSON(r, &req); err != nil {
			s.writeError(w, err)
			return
		}
	}
	if req.AccountID == "" {
		req.AccountID = current.ID
	}
	if req.AccountID != current.ID {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	postID := r.PathValue("id")
	if post, err := s.store.GetPost(postID); err == nil && s.isBlockedBetween(current.ID, post.Author) {
		s.writeBlockedError(w)
		return
	}
	if kind == "react" {
		req.Emoji = strings.TrimSpace(req.Emoji)
		if req.Emoji == "" {
			s.writeError(w, newInvalidInput("emoji is required"))
			return
		}
		if looksLikeCustomEmojiToken(req.Emoji) {
			code := normalizeCustomEmojiShortcode(req.Emoji)
			entry, gerr := s.store.GetCustomEmoji(code)
			if gerr != nil || !entry.Enabled {
				s.writeError(w, newInvalidInput("unknown or disabled custom emoji"))
				return
			}
		}
	}
	var (
		res *interop.InteractionResult
		err error
	)
	switch kind {
	case "like":
		res, err = s.router.Like(r.Context(), req.AccountID, postID)
	case "react":
		res, err = s.router.React(r.Context(), req.AccountID, postID, req.Emoji)
	case "repost":
		res, err = s.router.Repost(r.Context(), req.AccountID, postID)
	default:
		err = interop.ErrInvalidInput
	}
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "interactions", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{
		"reaction": res.Reaction,
		"delivery": res.Delivery,
		"summary":  s.reactionSummaryFor(postID, current.ID),
	})
}

func (s *Server) handleFollow(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		AccountID string `json:"account_id"`
		Target    string `json:"target"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.AccountID == "" {
		req.AccountID = current.ID
	}
	if req.AccountID != current.ID {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	if s.followTargetBlocked(current.ID, req.Target) {
		s.writeBlockedError(w)
		return
	}
	res, err := s.router.Follow(r.Context(), req.AccountID, req.Target)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "follows", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"follow":   res.Follow,
		"delivery": res.Delivery,
	})
}

type searchTagCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	filters, err := parseSearchFilters(strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query())
	if err != nil {
		s.writeError(w, err)
		return
	}
	limit := queryInt(r, "limit", 50, 1, 200)
	protocol := filters.Protocol
	if protocol != "" && !protocol.Valid() {
		if _, ok := s.router.Adapter(protocol); !ok {
			s.writeError(w, fmt.Errorf("%w: unknown protocol %q", interop.ErrInvalidInput, protocol))
			return
		}
	}
	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope != "" && scope != "all" && scope != "local" {
		s.writeError(w, fmt.Errorf("%w: unknown search scope %q", interop.ErrInvalidInput, scope))
		return
	}
	viewerID := s.optionalAccountID(r)
	posts := make([]model.Post, 0)
	totalMatches := 0
	if !filters.isBlank() {
		all := s.store.ListTimeline(0, "")
		matched := make([]model.Post, 0)
		for _, p := range all {
			if protocol != "" && p.Source.Protocol != protocol {
				continue
			}
			if scope == "local" && p.Author.LocalAccountID == "" {
				continue
			}
			if !filters.matchesPost(p) {
				continue
			}
			matched = append(matched, p)
		}
		matched = s.filterPostsForViewer(matched, viewerID)
		totalMatches = len(matched)
		sortSearchPosts(matched, filters.Sort)
		if len(matched) > limit {
			matched = matched[:limit]
		}
		posts = matched
	}
	views := s.postViewsFor(posts, viewerID)
	viewerFilter := s.buildViewerFilter(viewerID)
	accountViews := make([]accountView, 0)
	if seed := filters.accountSeed(); seed != "" {
		candidates := s.store.SearchAccounts(seed, 0)
		for i := range candidates {
			acct := &candidates[i]
			if viewerFilter.active() && authorMatchesKeys(model.AuthorFromAccount(acct), viewerFilter.actorKeys) {
				continue
			}
			if !filters.matchesAccount(*acct) {
				continue
			}
			accountViews = append(accountViews, s.accountView(acct))
			if len(accountViews) >= limit {
				break
			}
		}
	}
	tagCounts := make(map[string]int)
	tagNames := make(map[string]string)
	for _, p := range posts {
		for _, tag := range p.Tags {
			name := strings.TrimSpace(tag.Name)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			tagCounts[key]++
			if _, ok := tagNames[key]; !ok {
				tagNames[key] = name
			}
		}
	}
	tags := make([]searchTagCount, 0, len(tagCounts))
	for key, count := range tagCounts {
		tags = append(tags, searchTagCount{Name: tagNames[key], Count: count})
	}
	sort.Slice(tags, func(i, j int) bool {
		if tags[i].Count != tags[j].Count {
			return tags[i].Count > tags[j].Count
		}
		return tags[i].Name < tags[j].Name
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"query":         filters.Raw,
		"text":          strings.Join(filters.Terms, " "),
		"scope":         scope,
		"protocol":      protocol,
		"sort":          filters.Sort,
		"posts":         views,
		"count":         len(views),
		"post_total":    totalMatches,
		"accounts":      accountViews,
		"account_count": len(accountViews),
		"tags":          tags,
		"parsed":        filters.parsedJSON(protocol),
	})
}

func (s *Server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	accountID := strings.TrimSpace(r.URL.Query().Get("account_id"))
	if accountID == "" {
		accountID = current.ID
	}
	if accountID != current.ID {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	all := s.filterNotificationsForViewer(s.store.ListNotifications(accountID), accountID)
	groups := make(map[string]map[string]int)
	for _, n := range all {
		key := string(n.Actor.Protocol)
		if groups[key] == nil {
			groups[key] = map[string]int{"total": 0, "unread": 0}
		}
		groups[key]["total"]++
		if !n.Read {
			groups[key]["unread"]++
		}
	}
	filtered := all
	if protocol := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("protocol"))); protocol != "" {
		filtered = make([]model.Notification, 0, len(all))
		for _, n := range all {
			if string(n.Actor.Protocol) == protocol {
				filtered = append(filtered, n)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"notifications": filtered,
		"count":         len(filtered),
		"total":         len(all),
		"groups":        groups,
	})
}

func (s *Server) handleNotificationsRead(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		AccountID string `json:"account_id"`
	}
	if r.ContentLength != 0 {
		if err := s.decodeJSON(r, &req); err != nil {
			s.writeError(w, err)
			return
		}
	}
	if req.AccountID == "" {
		req.AccountID = current.ID
	}
	if req.AccountID != current.ID {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	s.store.MarkNotificationsRead(req.AccountID)
	s.hub.publish("refresh", map[string]any{"topic": "notifications", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeliveries(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	accountID := strings.TrimSpace(r.URL.Query().Get("account_id"))
	if accountID == "" {
		if current.Role == model.RoleAdmin {
			accountID = ""
		} else {
			accountID = current.ID
		}
	} else if accountID != current.ID && current.Role != model.RoleAdmin {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	deliveries := s.store.ListDeliveries(accountID)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	deadLetter := r.URL.Query().Get("dead_letter") == "1" || r.URL.Query().Get("dead_letter") == "true"
	if status != "" || deadLetter {
		filtered := make([]model.Delivery, 0, len(deliveries))
		for _, d := range deliveries {
			if status != "" && d.Status != status {
				continue
			}
			if deadLetter && !d.DeadLetter {
				continue
			}
			filtered = append(filtered, d)
		}
		deliveries = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deliveries": deliveries,
		"count":      len(deliveries),
	})
}

// ---- Helpers ----

func (s *Server) registryAdapter(p model.Protocol) (adapter.Adapter, bool) {
	return s.router.Adapter(p)
}

func (s *Server) accountView(a *model.Account) accountView {
	identities := s.store.ListIdentities(a.ID)
	if identities == nil {
		identities = []model.LinkedIdentity{}
	}
	actorURL := ""
	if base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/"); base != "" && a != nil && a.Username != "" {
		actorURL = base + "/users/" + a.Username
	}
	view := accountView{
		Account:          a,
		LinkedIdentities: identities,
		Stats: accountStats{
			Posts:     len(s.store.ListPostsByAuthor(a.ID, 0)),
			Following: len(s.store.ListFollowing(a.ID)),
			Followers: len(s.store.ListFollowers(a.ID)),
		},
		ActorURL: actorURL,
	}
	if a != nil && model.IsAdminRole(a.Role) {
		view.AdminScopes = model.AdminScopes(a.Role)
	}
	return view
}

// accountViewWithAuthState adds instance-policy fields relevant only to the
// signed-in account's own auth responses.
func (s *Server) accountViewWithAuthState(a *model.Account) accountView {
	view := s.accountView(a)
	view.TwoFactorEnrollmentRequired = s.accountRequiresTwoFactorEnrollment(a)
	return view
}

func (s *Server) findAccount(idOrHandle string) (*model.Account, error) {
	v := strings.TrimSpace(idOrHandle)
	if strings.HasPrefix(v, "urn:knotia:") {
		return s.store.GetAccount(v)
	}
	return s.store.GetAccountByHandle(v)
}

func (s *Server) optionalAccountID(r *http.Request) string {
	if r == nil {
		return ""
	}
	if acct, err := s.authenticate(r); err == nil {
		return acct.ID
	}
	return ""
}

func (s *Server) postView(p model.Post) postView {
	return s.postViewFor(p, "")
}

// reactionSummaryFor summarises reactions and annotates viewer state for
// viewerID. Viewer reactions are matched by local account ID or by a verified
// linked identity's actor ID (for example a Nostr pubkey or Concrnt CCID).
func (s *Server) reactionSummaryFor(postID, viewerID string) model.ReactionSummary {
	summary := s.store.SummarizeReactions(postID)
	if viewerID == "" {
		return summary
	}
	actorIDs := map[string]bool{viewerID: true}
	for _, li := range s.store.ListIdentities(viewerID) {
		if !li.Verified {
			continue
		}
		switch li.Protocol {
		case model.ProtocolNostr:
			id := strings.TrimSpace(li.Identifier)
			if prefix, value, err := nip19.Decode(id); err == nil && prefix == "npub" {
				if hex, ok := value.(string); ok && hex != "" {
					actorIDs[hex] = true
				}
			} else if id != "" {
				actorIDs[id] = true
			}
		case model.ProtocolConcrnt:
			id := strings.TrimPrefix(strings.TrimSpace(li.Identifier), "concrnt:")
			if id != "" {
				actorIDs[id] = true
			}
		}
	}
	for _, rec := range s.store.ListReactions(postID) {
		if rec.Actor.LocalAccountID != viewerID && !actorIDs[rec.Actor.ID] {
			continue
		}
		switch rec.Kind {
		case model.ReactionKindLike:
			if !summary.ViewerLiked {
				summary.ViewerLiked = true
				summary.ViewerLikeEventID = rec.SourceObjectID
			}
		case model.ReactionKindRepost:
			if !summary.ViewerReposted {
				summary.ViewerReposted = true
				summary.ViewerRepostEventID = rec.SourceObjectID
			}
		case model.ReactionKindEmoji:
			seen := false
			for _, existing := range summary.ViewerEmojis {
				if existing == rec.Emoji {
					seen = true
					break
				}
			}
			if !seen {
				summary.ViewerEmojis = append(summary.ViewerEmojis, rec.Emoji)
			}
			if rec.SourceObjectID != "" {
				if summary.ViewerEmojiEventIDs == nil {
					summary.ViewerEmojiEventIDs = make(map[string]string)
				}
				summary.ViewerEmojiEventIDs[rec.Emoji] = rec.SourceObjectID
			}
		}
	}
	return summary
}

func (s *Server) postViewFor(p model.Post, viewerID string) postView {
	v := postView{
		Post:       p,
		Reactions:  s.reactionSummaryFor(p.ID, viewerID),
		Bookmarked: viewerID != "" && s.store.IsBookmarked(viewerID, p.ID),
	}
	v.ThreadRootID = s.threadRootID(p.ID)
	if viewerID != "" && v.ThreadRootID != "" {
		for _, m := range s.store.ListMutes(viewerID) {
			if m.Kind == model.MuteKindThread && strings.TrimSpace(m.PostID) == v.ThreadRootID {
				v.ViewerThreadMuted = true
				v.ViewerThreadMuteID = m.ID
				break
			}
		}
	}
	if p.QuotedPostID != "" {
		if qp, err := s.store.GetPost(p.QuotedPostID); err == nil && !qp.Deleted {
			qv := s.postViewFor(*qp, viewerID)
			v.QuotedPost = &qv
		}
	}
	if v.QuotedPost == nil && p.QuotedSnapshot != nil {
		snap := *p.QuotedSnapshot
		snap.QuotedSnapshot = nil
		qv := s.postViewFor(snap, viewerID)
		v.QuotedPost = &qv
	}
	if p.Poll != nil {
		pv := &pollView{TotalVotes: p.Poll.TotalVotes(), Expired: p.Poll.Expired(s.clock())}
		if viewerID != "" {
			pv.MyVotes = s.store.PollVotes(p.ID, viewerID)
		}
		v.ViewerPoll = pv
	}
	return v
}

func (s *Server) postViews(posts []model.Post) []postView {
	return s.postViewsFor(posts, "")
}

func (s *Server) postViewsFor(posts []model.Post, viewerID string) []postView {
	out := make([]postView, 0, len(posts))
	for _, p := range posts {
		out = append(out, s.postViewFor(p, viewerID))
	}
	return out
}

func (s *Server) postViewForRequest(p model.Post, r *http.Request) postView {
	return s.postViewFor(p, s.optionalAccountID(r))
}

func (s *Server) postViewsForRequest(posts []model.Post, r *http.Request) []postView {
	return s.postViewsFor(posts, s.optionalAccountID(r))
}

func (s *Server) decodeJSON(r *http.Request, dst any) error {
	body := io.LimitReader(r.Body, maxRequestBody)
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%w: request body is empty", interop.ErrInvalidInput)
		}
		return fmt.Errorf("%w: invalid JSON body: %v", interop.ErrInvalidInput, err)
	}
	return nil
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"

	var capErr *interop.CapabilityError
	var apiErr *apiError
	switch {
	case errors.As(err, &apiErr):
		status, code = apiErr.status, apiErr.code
	case errors.Is(err, errUnauthenticated):
		status, code = http.StatusUnauthorized, "unauthorized"
	case errors.Is(err, interop.ErrPrivacy), errors.Is(err, adapter.ErrVisibilityUnsupported):
		status, code = http.StatusUnprocessableEntity, "privacy_restricted"
	case errors.As(err, &capErr), errors.Is(err, adapter.ErrCapabilityUnsupported):
		status, code = http.StatusUnprocessableEntity, "capability_unsupported"
	case errors.Is(err, adapter.ErrNotImplemented):
		status, code = http.StatusNotImplemented, "not_implemented"
	case errors.Is(err, adapter.ErrUnauthorized):
		status, code = http.StatusBadGateway, "adapter_unauthorized"
	case errors.Is(err, adapter.ErrNotFound), errors.Is(err, store.ErrNotFound), errors.Is(err, interop.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, store.ErrConflict), errors.Is(err, interop.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, store.ErrForbidden), errors.Is(err, interop.ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, interop.ErrInvalidInput), errors.Is(err, interop.ErrLocal):
		status, code = http.StatusBadRequest, "invalid_input"
	default:
		s.logger.Error("unhandled API error", "err", err)
	}
	writeJSON(w, status, errorResponse{Error: errorDetail{Code: code, Message: err.Error()}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func queryInt(r *http.Request, key string, def, min, max int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}
