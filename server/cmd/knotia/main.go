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

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/demo"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/store"
)

func main() {
	demoFlag := flag.Bool("demo", envOr("KNOTIA_DEMO", "") == "1", "seed simulated demo data")
	flag.Parse()

	addr := envOr("KNOTIA_LISTEN_ADDR", "127.0.0.1:8080")
	domain := envOr("KNOTIA_DOMAIN", "social.example")
	corsOrigin := envOr("KNOTIA_CORS_ORIGIN", "http://127.0.0.1:5173")
	instanceURL := strings.TrimRight(envOr("KNOTIA_INSTANCE_URL", defaultInstanceURL(addr)), "/")
	webDir := envOr("KNOTIA_WEB_DIR", "")
	if webDir == "" {
		if info, err := os.Stat(filepath.Join("web", "build")); err == nil && info.IsDir() {
			webDir = filepath.Join("web", "build")
		}
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	clock := time.Now

	st := store.NewMemory()
	registry := adapter.NewRegistry(
		activitypub.New(),
		nostr.New(),
		atproto.New(),
	)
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
	router.SetNativeFederation(knpService)

	if *demoFlag {
		if err := demo.Seed(st, mapper, domain, clock()); err != nil {
			logger.Error("failed to seed demo data", "err", err)
			os.Exit(1)
		}
		logger.Info("demo data seeded", "account", "@suiren@"+domain)
	}

	apiServer := api.New(st, router, caps, resolver, domain, corsOrigin, logger, clock)
	apiServer.SetKNP(knpService)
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

	go func() {
		logger.Info("KNOTIA API listening",
			"addr", addr,
			"domain", domain,
			"instance", instanceURL,
			"knp", knp.ProtocolVersion,
			"keyId", key.KeyID,
			"web", webDir,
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
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func defaultInstanceURL(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "http://127.0.0.1" + addr
	}
	return "http://" + addr
}
