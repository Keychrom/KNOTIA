// Command knotia runs the KNOTIA API server.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/adapters/atproto"
	feedsadapter "github.com/knotia-project/knotia/adapters/feeds"
	"github.com/knotia-project/knotia/adapters/nostr"
	pluginpkg "github.com/knotia-project/knotia/adapters/plugin"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/apub"
	atprotosync "github.com/knotia-project/knotia/server/atproto"
	"github.com/knotia-project/knotia/server/demo"
	feedssvc "github.com/knotia-project/knotia/server/feeds"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/knp"
	mediapkg "github.com/knotia-project/knotia/server/media"
	"github.com/knotia-project/knotia/server/model"
	nostrsync "github.com/knotia-project/knotia/server/nostr"
	"github.com/knotia-project/knotia/server/store"
)

func main() {
	demoFlag := flag.Bool("demo", envOr("KNOTIA_DEMO", "") == "1", "seed simulated demo data")
	flag.Parse()

	addr := envOr("KNOTIA_LISTEN_ADDR", "127.0.0.1:8787")
	domain := envOr("KNOTIA_DOMAIN", "social.example")
	corsOrigin := envOr("KNOTIA_CORS_ORIGIN", "http://127.0.0.1:5173")
	instanceURL := strings.TrimRight(envOr("KNOTIA_INSTANCE_URL", defaultInstanceURL(addr)), "/")
	mediaDir := envOr("KNOTIA_MEDIA_DIR", filepath.Join("var", "media"))
	webDir := envOr("KNOTIA_WEB_DIR", "")
	if webDir == "" {
		if info, err := os.Stat(filepath.Join("web", "build")); err == nil && info.IsDir() {
			webDir = filepath.Join("web", "build")
		}
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	clock := time.Now

	var mediaStorage mediapkg.Storage
	if s3Endpoint := envOr("KNOTIA_S3_ENDPOINT", ""); s3Endpoint != "" {
		s3Store, err := mediapkg.NewS3(mediapkg.S3Config{
			Endpoint:  s3Endpoint,
			Bucket:    envOr("KNOTIA_S3_BUCKET", ""),
			AccessKey: envOr("KNOTIA_S3_ACCESS_KEY", ""),
			SecretKey: envOr("KNOTIA_S3_SECRET_KEY", ""),
			Region:    envOr("KNOTIA_S3_REGION", "us-east-1"),
			Prefix:    envOr("KNOTIA_S3_PREFIX", "knotia/"),
		})
		if err != nil {
			logger.Error("invalid S3 media configuration", "err", err)
			os.Exit(1)
		}
		mediaStorage = s3Store
		logger.Info("media storage backend: S3-compatible", "endpoint", s3Endpoint,
			"bucket", envOr("KNOTIA_S3_BUCKET", ""), "prefix", envOr("KNOTIA_S3_PREFIX", "knotia/"))
	}

	st := store.NewMemory()
	statePath := envOr("KNOTIA_STATE_FILE", filepath.Join("var", "state.json"))
	databaseURL := envOr("KNOTIA_DATABASE_URL", "")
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
	nostrAdapter := nostr.NewWithOptions(splitRelays(envOr("KNOTIA_NOSTR_RELAYS", "")), nil, clock)
	atprotoAdapter := atproto.New()
	adapterList := []adapter.Adapter{
		activitypub.New(),
		nostrAdapter,
		atprotoAdapter,
		feedsadapter.NewRSS(),
		feedsadapter.NewAtom(),
	}
	if pluginPath := envOr("KNOTIA_ADAPTER_PLUGINS", ""); pluginPath != "" {
		loaded, err := pluginpkg.LoadFile(pluginPath)
		if err != nil {
			logger.Error("failed to load external adapter plugins", "path", pluginPath, "err", err)
			os.Exit(1)
		}
		adapterList = append(adapterList, loaded...)
		logger.Info("external adapter plugins loaded", "count", len(loaded), "path", pluginPath)
	}
	registry := adapter.NewRegistry(adapterList...)
	caps := interop.NewCapabilityManager(registry)
	resolver := interop.NewIdentityResolver(registry, domain)
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, registry, caps, resolver, mapper, domain, clock)

	// KNOTIA Network Protocol (KNP): instance key + federation service.
	keyPath := envOr("KNOTIA_KNP_KEY_FILE", filepath.Join("var", "knp-key.json"))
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

	// ActivityPub federation for native accounts (WebFinger, actor, inbox).
	apubService := apub.NewService(st, instanceURL, domain, clock, logger)
	router.SetActivityPubFederation(apubService)

	// RSS / Atom feed subscriptions (inbound) and outbound feeds.
	feedService := feedssvc.NewService(st, clock, logger)
	feedService.SetInstanceURL(instanceURL)
	if envOr("KNOTIA_FEEDS_ALLOW_PRIVATE", "") == "1" {
		feedService.SetAllowPrivate(true)
	}

	if *demoFlag {
		if err := demo.Seed(st, mapper, domain, clock()); err != nil {
			logger.Error("failed to seed demo data", "err", err)
			os.Exit(1)
		}
		logger.Info("demo data seeded", "account", "@suiren@"+domain, "username", demo.DemoAccount, "password", demo.DemoPassword)
	}

	apiServer := api.New(st, router, caps, resolver, domain, corsOrigin, logger, clock)
	if rawWindow := envOr("KNOTIA_EDIT_WINDOW", ""); rawWindow != "" {
		if window, err := time.ParseDuration(rawWindow); err != nil || window < 0 {
			logger.Warn("invalid KNOTIA_EDIT_WINDOW ignored; post edits unlimited", "value", rawWindow)
		} else if window > 0 {
			apiServer.SetEditWindow(window)
			logger.Info("post edit window enabled", "window", window.String())
		}
	}
	apiServer.SetKNP(knpService)
	apiServer.SetKNPKeyRotator(knpService)
	apiServer.SetKNPObjectFetcher(knpService)
	apiServer.AddRoutes(apubService)
	apiServer.SetNostrPublisher(nostrAdapter)
	apiServer.SetATProtoSessionManager(atprotoAdapter)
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
	atprotoSync.SetDefaultEndpoint(envOr("KNOTIA_ATPROTO_JETSTREAM", atprotosync.DefaultJetstreamEndpoint))
	relayHooks := api.RelayHooks{
		Nostr: func(relays []model.Relay) {
			if len(relays) == 0 {
				configured := splitRelays(envOr("KNOTIA_NOSTR_RELAYS", ""))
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
		ActivityPub: func(relays []model.Relay) {
			go apubService.SyncRelays(context.Background(), relays)
		},
	}
	apiServer.SetRelayHooks(relayHooks)
	// Apply persisted admin relay settings at startup.
	relayHooks.Nostr(st.ListRelays(model.ProtocolNostr))
	relayHooks.ATProto(st.ListRelays(model.ProtocolATProto))
	go apubService.SyncRelays(context.Background(), st.ListRelays(model.ProtocolActivityPub))
	rpID := envOr("KNOTIA_RPID", domain)
	rpOrigins := splitRelays(envOr("KNOTIA_RP_ORIGINS", instanceURL))
	if err := apiServer.EnablePasskeys(rpID, "KNOTIA", rpOrigins); err != nil {
		logger.Warn("passkeys disabled: invalid WebAuthn configuration", "err", err)
	} else {
		logger.Info("passkeys enabled", "rpID", rpID, "origins", rpOrigins)
	}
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
