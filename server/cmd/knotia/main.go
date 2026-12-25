// Command knotia runs the KNOTIA API server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/adapters/concrnt"
	feedsadapter "github.com/knotia-project/knotia/adapters/feeds"
	"github.com/knotia-project/knotia/adapters/matrix"
	"github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/apub"
	atprotosync "github.com/knotia-project/knotia/server/atproto"
	concrntsync "github.com/knotia-project/knotia/server/concrnt"
	"github.com/knotia-project/knotia/server/demo"
	feedssvc "github.com/knotia-project/knotia/server/feeds"
	"github.com/knotia-project/knotia/server/integration"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/knp"
	matrixsync "github.com/knotia-project/knotia/server/matrix"
	mediapkg "github.com/knotia-project/knotia/server/media"
	"github.com/knotia-project/knotia/server/migration"
	"github.com/knotia-project/knotia/server/model"
	nostrsync "github.com/knotia-project/knotia/server/nostr"
	"github.com/knotia-project/knotia/server/plugins"
	settingspkg "github.com/knotia-project/knotia/server/settings"
	"github.com/knotia-project/knotia/server/store"
)

func main() {
	demoFlag := flag.Bool("demo", envOr("KNOTIA_DEMO", "") == "1", "seed simulated demo data")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	clock := time.Now

	configPath := envOr("KNOTIA_CONFIG_FILE", filepath.Join("var", "settings.json"))
	settingsStore, err := settingspkg.Load(configPath)
	if err != nil {
		logger.Error("failed to load instance settings", "path", configPath, "err", err)
		os.Exit(1)
	}

	// Defaults come from environment variables; the settings file overrides
	// them. The admin console edits the same settings file.
	defaultAddr := envOr("KNOTIA_LISTEN_ADDR", "127.0.0.1:8787")
	defaultDomain := envOr("KNOTIA_DOMAIN", "social.example")
	defaultCors := envOr("KNOTIA_CORS_ORIGIN", "http://127.0.0.1:5173")
	defaultInstanceURL := strings.TrimRight(envOr("KNOTIA_INSTANCE_URL", defaultInstanceURL(defaultAddr)), "/")
	defaultMediaDir := envOr("KNOTIA_MEDIA_DIR", filepath.Join("var", "media"))
	defaultWebDir := envOr("KNOTIA_WEB_DIR", "")
	if defaultWebDir == "" {
		if info, err := os.Stat(filepath.Join("web", "build")); err == nil && info.IsDir() {
			defaultWebDir = filepath.Join("web", "build")
		}
	}
	defaultS3Endpoint := envOr("KNOTIA_S3_ENDPOINT", "")
	defaultMediaStorage := envOr("KNOTIA_MEDIA_STORAGE", "")
	if defaultMediaStorage == "" {
		if defaultS3Endpoint != "" {
			defaultMediaStorage = "s3"
		} else {
			defaultMediaStorage = "local"
		}
	}
	defaults := map[string]string{
		"listen_addr":                     defaultAddr,
		"domain":                          defaultDomain,
		"instance_url":                    defaultInstanceURL,
		"cors_origin":                     defaultCors,
		"web_dir":                         defaultWebDir,
		"knp_key_file":                    envOr("KNOTIA_KNP_KEY_FILE", filepath.Join("var", "knp-key.json")),
		"state_file":                      envOr("KNOTIA_STATE_FILE", filepath.Join("var", "state.json")),
		"database_url":                    envOr("KNOTIA_DATABASE_URL", ""),
		"media_storage":                   defaultMediaStorage,
		"media_dir":                       defaultMediaDir,
		"s3_endpoint":                     defaultS3Endpoint,
		"s3_bucket":                       envOr("KNOTIA_S3_BUCKET", ""),
		"s3_access_key":                   envOr("KNOTIA_S3_ACCESS_KEY", ""),
		"s3_secret_key":                   envOr("KNOTIA_S3_SECRET_KEY", ""),
		"s3_region":                       envOr("KNOTIA_S3_REGION", "us-east-1"),
		"s3_prefix":                       envOr("KNOTIA_S3_PREFIX", "knotia/"),
		"nostr_relays":                    envOr("KNOTIA_NOSTR_RELAYS", ""),
		"atproto_jetstream":               envOr("KNOTIA_ATPROTO_JETSTREAM", atprotosync.DefaultJetstreamEndpoint),
		"atproto_persist_sessions":        boolString(boolSetting(envOr("KNOTIA_ATPROTO_PERSIST_SESSIONS", "1"))),
		"concrnt_servers":                 envOr("KNOTIA_CONCRNT_SERVERS", concrnt.DefaultServerURL),
		"matrix_homeserver":               envOr("KNOTIA_MATRIX_HOMESERVER", matrix.DefaultHomeserver),
		"matrix_access_token":             envOr("KNOTIA_MATRIX_ACCESS_TOKEN", ""),
		"feeds_allow_private":             boolString(envOr("KNOTIA_FEEDS_ALLOW_PRIVATE", "") == "1"),
		"adapter_plugins":                 envOr("KNOTIA_ADAPTER_PLUGINS", ""),
		"demo":                            boolString(*demoFlag),
		"maintenance_mode":                boolString(envOr("KNOTIA_MAINTENANCE_MODE", "0") == "1" || envOr("KNOTIA_MAINTENANCE_MODE", "") == "true"),
		"maintenance_message":             envOr("KNOTIA_MAINTENANCE_MESSAGE", ""),
		"admin_reauth_required":           boolString(boolSetting(envOr("KNOTIA_ADMIN_REAUTH_REQUIRED", "1"))),
		"web_push_enabled":                boolString(boolSetting(envOr("KNOTIA_WEB_PUSH_ENABLED", "1"))),
		"web_push_vapid_subject":          envOr("KNOTIA_WEB_PUSH_SUBJECT", ""),
		"metrics_enabled":                 boolString(boolSetting(envOr("KNOTIA_METRICS_ENABLED", "1"))),
		"metrics_token":                   envOr("KNOTIA_METRICS_TOKEN", ""),
		"registration_policy":             model.NormalizeRegistrationPolicy(envOr("KNOTIA_REGISTRATION_POLICY", model.RegistrationPolicyOpen)),
		"two_factor_policy":               model.NormalizeTwoFactorPolicy(envOr("KNOTIA_TWO_FACTOR_POLICY", model.TwoFactorPolicyOff)),
		"two_factor_accept_passkey":       boolString(boolSetting(envOr("KNOTIA_TWO_FACTOR_ACCEPT_PASSKEY", "0"))),
		"rpid":                            envOr("KNOTIA_RPID", defaultDomain),
		"rp_origins":                      envOr("KNOTIA_RP_ORIGINS", defaultInstanceURL),
		"edit_window":                     envOr("KNOTIA_EDIT_WINDOW", ""),
		"post_rate_limit_per_hour":        envOr("KNOTIA_POST_RATE_LIMIT_HOUR", "60"),
		"duplicate_post_window_minutes":   envOr("KNOTIA_DUPLICATE_POST_WINDOW_MINUTES", "10"),
		"new_account_link_days":           envOr("KNOTIA_NEW_ACCOUNT_LINK_DAYS", "0"),
		"login_ip_failure_limit":          envOr("KNOTIA_LOGIN_IP_FAILURE_LIMIT", "30"),
		"login_ip_failure_window_minutes": envOr("KNOTIA_LOGIN_IP_FAILURE_WINDOW_MINUTES", "15"),
		"captcha_provider":                envOr("KNOTIA_CAPTCHA_PROVIDER", "none"),
		"captcha_recaptcha_mode":          envOr("KNOTIA_CAPTCHA_RECAPTCHA_MODE", "v2"),
		"captcha_site_key":                envOr("KNOTIA_CAPTCHA_SITE_KEY", ""),
		"captcha_secret_key":              envOr("KNOTIA_CAPTCHA_SECRET_KEY", ""),
		"captcha_min_score":               envOr("KNOTIA_CAPTCHA_MIN_SCORE", "0.5"),
		"smtp_enabled":                    boolString(boolSetting(envOr("KNOTIA_SMTP_ENABLED", "0"))),
		"smtp_host":                       envOr("KNOTIA_SMTP_HOST", ""),
		"smtp_port":                       envOr("KNOTIA_SMTP_PORT", "587"),
		"smtp_security":                   envOr("KNOTIA_SMTP_SECURITY", "starttls"),
		"smtp_username":                   envOr("KNOTIA_SMTP_USERNAME", ""),
		"smtp_password":                   envOr("KNOTIA_SMTP_PASSWORD", ""),
		"smtp_from":                       envOr("KNOTIA_SMTP_FROM", ""),
		"linoa_client_id":                 envOr("KNOTIA_LINOA_CLIENT_ID", ""),
		"linoa_default_server":            envOr("KNOTIA_LINOA_DEFAULT_SERVER", ""),
		"linoa_redirect_uri":              envOr("KNOTIA_LINOA_REDIRECT_URI", ""),
		"fluxer_default_server":           envOr("KNOTIA_FLUXER_DEFAULT_SERVER", "https://fluxer.com"),
		"zulip_default_server":            envOr("KNOTIA_ZULIP_DEFAULT_SERVER", ""),
	}
	cfg := func(key string) string {
		if v, ok := settingsStore.Get(key); ok {
			return v
		}
		return defaults[key]
	}
	cfgBool := func(key string) bool { return boolSetting(cfg(key)) }

	addr := cfg("listen_addr")
	domain := cfg("domain")
	corsOrigin := cfg("cors_origin")
	instanceURL := strings.TrimRight(cfg("instance_url"), "/")
	mediaDir := cfg("media_dir")
	webDir := cfg("web_dir")
	// Keep dependent defaults aligned with the effective domain/instance URL
	// when they were not explicitly configured.
	if _, ok := settingsStore.Get("rpid"); !ok && os.Getenv("KNOTIA_RPID") == "" {
		defaults["rpid"] = domain
	}
	if _, ok := settingsStore.Get("rp_origins"); !ok && os.Getenv("KNOTIA_RP_ORIGINS") == "" {
		defaults["rp_origins"] = instanceURL
	}

	mediaStorage, err := buildMediaStorage(cfg)
	if err != nil {
		logger.Error("invalid media storage configuration", "err", err)
		os.Exit(1)
	}
	var mediaStorageMu sync.RWMutex
	activeMediaStorage := mediaStorage
	currentMediaStorage := func() mediapkg.Storage {
		mediaStorageMu.RLock()
		defer mediaStorageMu.RUnlock()
		return activeMediaStorage
	}
	setMediaStorage := func(storage mediapkg.Storage) {
		mediaStorageMu.Lock()
		activeMediaStorage = storage
		mediaStorageMu.Unlock()
	}
	if mediaStorage != nil && mediaStorage.Name() == "s3" {
		logger.Info("media storage backend: S3-compatible", "endpoint", cfg("s3_endpoint"),
			"bucket", cfg("s3_bucket"), "prefix", cfg("s3_prefix"))
	}

	st := store.NewMemory()
	statePath := cfg("state_file")
	databaseURL := cfg("database_url")
	var pgPool *pgxpool.Pool
	if databaseURL != "" {
		pool, err := pgxpool.New(context.Background(), databaseURL)
		if err != nil {
			logger.Error("invalid KNOTIA_DATABASE_URL", "err", err)
			os.Exit(1)
		}
		pingCtx, cancelPing := context.WithTimeout(context.Background(), 10*time.Second)
		err = pool.Ping(pingCtx)
		cancelPing()
		if err != nil {
			logger.Error("failed to connect to PostgreSQL", "err", err)
			os.Exit(1)
		}
		loadCtx, cancelLoad := context.WithTimeout(context.Background(), 30*time.Second)
		err = st.LoadFromPostgres(loadCtx, pool)
		cancelLoad()
		if err != nil {
			logger.Error("failed to load state from PostgreSQL", "err", err)
			os.Exit(1)
		}
		pgPool = pool
		logger.Info("persistence backend: PostgreSQL snapshot table knotia_state")
	} else if statePath != "" {
		if err := st.LoadFromFile(statePath); err != nil {
			logger.Error("failed to load persisted state", "path", statePath, "err", err)
			os.Exit(1)
		}
	}
	nostrAdapter := nostr.NewWithOptions(splitRelays(cfg("nostr_relays")), nil, clock)
	nostrBridgePath := envOr("KNOTIA_NOSTR_BRIDGE_KEY_FILE", filepath.Join("var", "nostr-bridge-key.json"))
	nostrBridgeKey, bridgeKeyErr := nostr.LoadOrCreateBridgeKey(nostrBridgePath)
	if bridgeKeyErr != nil {
		logger.Warn("Nostr bridge key file unavailable; generating an ephemeral bridge key", "path", nostrBridgePath, "err", bridgeKeyErr)
		nostrBridgeKey, bridgeKeyErr = nostr.GenerateBridgeKey()
	}
	if bridgeKeyErr != nil {
		logger.Error("failed to initialize Nostr bridge key", "err", bridgeKeyErr)
		os.Exit(1)
	}
	if err := nostrAdapter.SetBridgePrivateKey(nostrBridgeKey.PrivateKey); err != nil {
		logger.Error("failed to install Nostr bridge key", "err", err)
		os.Exit(1)
	}
	logger.Info("nostr bridge identity ready", "npub", nostrBridgeKey.Npub, "key_file", nostrBridgePath)
	atprotoAdapter := atproto.New()
	atprotoAdapter.SetAttachmentLoader(func(ctx context.Context, rawURL string) ([]byte, string, error) {
		if !strings.HasPrefix(rawURL, "/media/") {
			return nil, "", fmt.Errorf("unsupported media URL")
		}
		id := strings.TrimPrefix(rawURL, "/media/")
		if id == "" || strings.ContainsAny(id, "/\\?#") {
			return nil, "", fmt.Errorf("invalid media URL")
		}
		media, err := st.GetMedia(id)
		if err != nil {
			return nil, "", fmt.Errorf("media not found")
		}
		storage := currentMediaStorage()
		if storage == nil {
			return nil, "", fmt.Errorf("media storage is disabled")
		}
		data, err := storage.Get(ctx, mediapkg.ObjectKey(media.ID, media.ContentType))
		if err != nil {
			return nil, "", fmt.Errorf("load media: %w", err)
		}
		return data, media.ContentType, nil
	})
	atprotoAdapter.SetSessionPersistence(st)
	atprotoAdapter.SetPersistSessions(cfgBool("atproto_persist_sessions"))
	restoreCtx, cancelRestore := context.WithTimeout(context.Background(), 15*time.Second)
	if restored, err := atprotoAdapter.RestoreSessions(restoreCtx); err != nil {
		logger.Warn("AT Protocol OAuth session restore completed with errors", "restored", restored, "err", err)
	} else if restored > 0 {
		logger.Info("AT Protocol OAuth sessions restored", "count", restored)
	}
	cancelRestore()
	concrntAdapter := concrnt.NewWithBases(nil, splitRelays(cfg("concrnt_servers")))
	matrixHomeservers := splitRelays(cfg("matrix_homeserver"))
	if len(matrixHomeservers) == 0 {
		matrixHomeservers = []string{matrix.DefaultHomeserver}
	}
	matrixAdapter := matrix.NewWithOptions(nil, matrixHomeservers[0])
	matrixAdapter.SetBaseURLs(matrixHomeservers)
	matrixAdapter.SetAccessToken(cfg("matrix_access_token"))
	adapterList := []adapter.Adapter{
		activitypub.New(),
		nostrAdapter,
		atprotoAdapter,
		concrntAdapter,
		matrixAdapter,
		feedsadapter.NewRSS(),
		feedsadapter.NewAtom(),
	}
	builtinProtocols := make([]model.Protocol, 0, len(adapterList))
	for _, a := range adapterList {
		builtinProtocols = append(builtinProtocols, a.Protocol())
	}
	registry := adapter.NewRegistry(adapterList...)
	pluginPath := cfg("adapter_plugins")
	effectivePluginPath := pluginPath
	if effectivePluginPath == "" {
		effectivePluginPath = filepath.Join("var", "adapter-plugins.json")
	}
	pluginManager := plugins.NewManager(registry, effectivePluginPath, builtinProtocols, logger)
	if err := pluginManager.LoadInitial(); err != nil {
		if pluginPath != "" {
			logger.Error("failed to load external adapter plugins", "path", effectivePluginPath, "err", err)
			os.Exit(1)
		}
		logger.Warn("external adapter plugins config ignored", "path", effectivePluginPath, "err", err)
	} else if loaded := pluginManager.Configs(); len(loaded) > 0 {
		logger.Info("external adapter plugins loaded", "count", len(loaded), "path", effectivePluginPath)
	}
	caps := interop.NewCapabilityManager(registry)
	resolver := interop.NewIdentityResolver(registry, domain)
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, registry, caps, resolver, mapper, domain, clock)

	// KNOTIA Network Protocol (KNP): instance key + federation service.
	keyPath := cfg("knp_key_file")
	key, err := knp.LoadOrCreateKey(keyPath, instanceURL+"/knp/v1/keys/main")
	if err != nil {
		logger.Error("failed to load KNP instance key", "path", keyPath, "err", err)
		os.Exit(1)
	}
	knpService := knp.NewService(st, key, domain, instanceURL, clock, logger)
	knpService.SetKeyFile(keyPath)
	protocols := []string{"knotia"}
	for _, p := range registry.Protocols() {
		protocols = append(protocols, string(p))
	}
	knpService.SetProtocols(protocols)
	router.SetNativeFederation(knpService)
	pluginManager.SetOnChange(func() {
		next := []string{"knotia"}
		for _, p := range registry.Protocols() {
			next = append(next, string(p))
		}
		knpService.SetProtocols(next)
	})

	// ActivityPub federation for native accounts (WebFinger, actor, inbox).
	apubService := apub.NewService(st, instanceURL, domain, clock, logger)
	router.SetActivityPubFederation(apubService)

	// RSS / Atom feed subscriptions (inbound) and outbound feeds.
	feedService := feedssvc.NewService(st, clock, logger)
	feedService.SetInstanceURL(instanceURL)
	feedService.SetAllowPrivate(cfgBool("feeds_allow_private"))

	if cfgBool("demo") {
		if err := demo.Seed(st, mapper, domain, clock()); err != nil {
			logger.Error("failed to seed demo data", "err", err)
			os.Exit(1)
		}
		logger.Info("demo data seeded", "account", "@suiren@"+domain, "username", demo.DemoAccount, "password", demo.DemoPassword)
	}

	apiServer := api.New(st, router, caps, resolver, domain, corsOrigin, logger, clock)
	if rawWindow := cfg("edit_window"); rawWindow != "" {
		if window, err := parseEditWindow(rawWindow); err != nil {
			logger.Warn("invalid edit_window ignored; post edits unlimited", "value", rawWindow, "err", err)
		} else if window > 0 {
			apiServer.SetEditWindow(window)
			logger.Info("post edit window enabled", "window", window.String())
		}
	}
	apiServer.SetKNP(knpService)
	apiServer.SetKNPKeyRotator(knpService)
	apiServer.SetKNPObjectFetcher(knpService)
	apiServer.SetDeliveryRetrier(knpService)
	apiServer.AddRoutes(apubService)
	apiServer.SetPluginManager(pluginManager)
	apiServer.SetNostrPublisher(nostrAdapter)
	apiServer.SetNostrBridge(nostrAdapter)
	apiServer.SetATProtoSessionManager(atprotoAdapter)
	apiServer.SetConcrntService(concrntAdapter)
	apiServer.SetAccountMover(migration.NewService(st, knpService, apubService, resolver, domain, clock, logger))
	if mediaStorage != nil {
		apiServer.SetMediaStorage(mediaStorage)
	} else {
		apiServer.SetMediaDir(mediaDir)
	}
	apiServer.SetFeeds(feedService)
	apiServer.SetInstanceURL(instanceURL)
	// AT Protocol Jetstream ingestion (inbound public posts). Admin ws/wss
	// relays override the default public Jetstream endpoint.
	atprotoSync := atprotosync.NewService(st, atprotoAdapter, mapper, clock, logger)
	atprotoSync.SetDefaultEndpoint(cfg("atproto_jetstream"))
	concrntSync := concrntsync.NewService(st, concrntAdapter, mapper, clock, logger)
	apiServer.SetConcrntIngester(concrntSync)
	matrixSync := matrixsync.NewService(st, matrixAdapter, mapper, clock, logger)
	apiServer.SetMatrixService(matrixSync)
	apiServer.SetIntegrationService(integration.NewService(st, logger, clock))
	relayHooks := api.RelayHooks{
		Nostr: func(relays []model.Relay) {
			if len(relays) == 0 {
				configured := splitRelays(cfg("nostr_relays"))
				if len(configured) == 0 {
					configured = append([]string(nil), nostr.DefaultRelays...)
				}
				nostrAdapter.SetRelays(configured)
				return
			}
			urls := make([]string, 0, len(relays))
			for _, r := range relays {
				if r.Enabled {
					urls = append(urls, r.URL)
				}
			}
			nostrAdapter.SetRelays(urls)
		},
		ATProto: func(relays []model.Relay) {
			appViews := make([]string, 0, len(relays))
			jetstreams := make([]string, 0, len(relays))
			anyJetstream := false
			for _, r := range relays {
				lower := strings.ToLower(r.URL)
				if strings.HasPrefix(lower, "ws://") || strings.HasPrefix(lower, "wss://") {
					anyJetstream = true
					if r.Enabled {
						jetstreams = append(jetstreams, r.URL)
					}
					continue
				}
				if r.Enabled {
					appViews = append(appViews, r.URL)
				}
			}
			atprotoAdapter.SetBaseURLs(appViews)
			if anyJetstream {
				// Explicit ws/wss relays: empty means all were disabled.
				atprotoSync.SetEndpoints(jetstreams)
			} else {
				atprotoSync.SetEndpoints(nil)
			}
		},
		Concrnt: func(relays []model.Relay) {
			servers := make([]string, 0, len(relays))
			if len(relays) == 0 {
				servers = splitRelays(cfg("concrnt_servers"))
				if len(servers) == 0 {
					servers = []string{concrnt.DefaultServerURL}
				}
			} else {
				for _, r := range relays {
					if r.Enabled {
						servers = append(servers, r.URL)
					}
				}
			}
			concrntAdapter.SetBaseURLs(servers)
			concrntSync.SetServers(servers)
		},
		Matrix: func(relays []model.Relay) {
			servers := make([]string, 0, len(relays))
			if len(relays) == 0 {
				servers = splitRelays(cfg("matrix_homeserver"))
				if len(servers) == 0 {
					servers = []string{matrix.DefaultHomeserver}
				}
			} else {
				for _, r := range relays {
					if r.Enabled {
						servers = append(servers, r.URL)
					}
				}
			}
			matrixAdapter.SetBaseURLs(servers)
		},
		ActivityPub: func(relays []model.Relay) {
			go apubService.SyncRelays(context.Background(), relays)
		},
	}
	apiServer.SetRelayHooks(relayHooks)
	// Apply persisted admin relay settings at startup.
	relayHooks.Nostr(st.ListRelays(model.ProtocolNostr))
	relayHooks.ATProto(st.ListRelays(model.ProtocolATProto))
	relayHooks.Concrnt(st.ListRelays(model.ProtocolConcrnt))
	relayHooks.Matrix(st.ListRelays(model.ProtocolMatrix))
	go apubService.SyncRelays(context.Background(), st.ListRelays(model.ProtocolActivityPub))
	rpID := strings.TrimSpace(cfg("rpid"))
	if rpID == "" {
		rpID = domain
	}
	rpOrigins := splitRelays(cfg("rp_origins"))
	if len(rpOrigins) == 0 {
		rpOrigins = []string{instanceURL}
	}
	if err := apiServer.EnablePasskeys(rpID, "KNOTIA", rpOrigins); err != nil {
		logger.Warn("passkeys disabled: invalid WebAuthn configuration", "err", err)
	} else {
		logger.Info("passkeys enabled", "rpID", rpID, "origins", rpOrigins)
	}
	// Admin settings update the config file and apply runtime values live;
	// startup-only values are picked up on the next restart.
	apiServer.SetSettings(settingsStore, defaults, func(values map[string]string) error {
		window, err := parseEditWindow(values["edit_window"])
		if err != nil {
			return fmt.Errorf("edit_window: %w", err)
		}
		storage, err := buildMediaStorage(func(key string) string { return values[key] })
		if err != nil {
			return err
		}
		newRPID := strings.TrimSpace(values["rpid"])
		if newRPID == "" {
			newRPID = domain
		}
		newOrigins := splitRelays(values["rp_origins"])
		if len(newOrigins) == 0 {
			newOrigins = []string{instanceURL}
		}
		if err := apiServer.EnablePasskeys(newRPID, "KNOTIA", newOrigins); err != nil {
			return fmt.Errorf("passkey configuration: %w", err)
		}
		apiServer.SetEditWindow(window)
		apiServer.SetCORSOrigin(values["cors_origin"])
		feedService.SetAllowPrivate(boolSetting(values["feeds_allow_private"]))
		setMediaStorage(storage)
		if storage != nil {
			apiServer.SetMediaStorage(storage)
		} else {
			apiServer.SetMediaDir("")
		}
		jetstream := strings.TrimSpace(values["atproto_jetstream"])
		if jetstream == "" {
			jetstream = atprotosync.DefaultJetstreamEndpoint
		}
		atprotoSync.SetDefaultEndpoint(jetstream)
		atprotoAdapter.SetPersistSessions(boolSetting(values["atproto_persist_sessions"]))
		matrixAdapter.SetAccessToken(values["matrix_access_token"])
		relayHooks.Nostr(st.ListRelays(model.ProtocolNostr))
		relayHooks.ATProto(st.ListRelays(model.ProtocolATProto))
		relayHooks.Concrnt(st.ListRelays(model.ProtocolConcrnt))
		relayHooks.Matrix(st.ListRelays(model.ProtocolMatrix))
		return nil
	})
	if webDir != "" {
		apiServer.SetWebDir(webDir)
	}
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Periodic Nostr sync: global recent public notes (kind 1) plus, for
	// linked identities, contact lists (kind 3), followed authors' notes,
	// reactions (kind 7) and reposts (kind 6). No private keys.
	nostrSync := nostrsync.NewService(st, nostrAdapter, mapper, clock, logger)
	go nostrSync.Run(ctx)

	// AT Protocol Jetstream ingestion (inbound public posts).
	go atprotoSync.Run(ctx)

	// Concrnt public community timeline ingestion.
	go concrntSync.Run(ctx)

	// Matrix public room message ingestion.
	go matrixSync.Run(ctx)

	// KNP delivery retry worker (dead-letter after exhausted backoff).
	go knpService.Start(ctx)

	// ActivityPub delivery retry worker (persistent queue, dead-letter).
	go apubService.Start(ctx)

	// RSS/Atom feed polling worker.
	go feedService.Run(ctx)

	saveState := func(saveCtx context.Context) {
		if pgPool != nil {
			pgCtx, cancel := context.WithTimeout(saveCtx, 30*time.Second)
			defer cancel()
			if err := st.SaveToPostgres(pgCtx, pgPool); err != nil {
				logger.Error("failed to persist state to PostgreSQL", "err", err)
			}
			return
		}
		if statePath != "" {
			if err := st.SaveToFile(statePath); err != nil {
				logger.Error("failed to persist state", "path", statePath, "err", err)
			}
		}
	}
	apiServer.SetStatePersister(func(saveCtx context.Context) error {
		if pgPool != nil {
			pgCtx, cancel := context.WithTimeout(saveCtx, 30*time.Second)
			defer cancel()
			return st.SaveToPostgres(pgCtx, pgPool)
		}
		if statePath != "" {
			return st.SaveToFile(statePath)
		}
		return nil
	})
	stateLabel := statePath
	if pgPool != nil {
		stateLabel = "postgres"
	}
	if pgPool != nil || statePath != "" {
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					saveState(ctx)
				}
			}
		}()
	}

	// Publish scheduled posts due at startup and every 30 seconds.
	apiServer.ProcessDueScheduled(ctx)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				apiServer.ProcessDueScheduled(ctx)
			}
		}
	}()

	go func() {
		logger.Info("KNOTIA API listening",
			"addr", addr,
			"domain", domain,
			"instance", instanceURL,
			"knp", knp.ProtocolVersion,
			"keyId", key.KeyID,
			"web", webDir,
			"state", stateLabel,
			"demo", *demoFlag,
		)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown error", "err", err)
	}
	if pgPool != nil || statePath != "" {
		saveState(context.Background())
	}
	if pgPool != nil {
		pgPool.Close()
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// splitRelays parses a comma-separated relay list; an empty value keeps the
// adapter's default relays.
func splitRelays(raw string) []string {
	out := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		if relay := strings.TrimSpace(part); relay != "" {
			out = append(out, relay)
		}
	}
	return out
}

func defaultInstanceURL(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "http://127.0.0.1" + addr
	}
	return "http://" + addr
}
