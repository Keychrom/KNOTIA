package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/integration"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/settings"
	"github.com/knotia-project/knotia/server/store"
)

type fakeLinoa struct {
	mu            sync.Mutex
	accessToken   string
	refreshToken  string
	refreshCount  int
	revokeCalled  bool
	lastIdemKey   string
	mutationCalls int
}

func (f *fakeLinoa) setTokens() {
	f.accessToken = "access-1"
	f.refreshToken = "refresh-1"
}

func (f *fakeLinoa) authorized(r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return r.Header.Get("Authorization") == "Bearer "+f.accessToken
}

func (f *fakeLinoa) Handler() http.Handler {
	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	unauthorized := func(w http.ResponseWriter) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"code": "invalid_token", "message": "invalid access token"}})
	}
	noteMutation := func(r *http.Request) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			f.lastIdemKey = r.Header.Get("Linoa-Idempotency-Key")
			f.mutationCalls++
			return f.lastIdemKey != ""
		}
		return true
	}

	mux.HandleFunc("GET /.well-known/linoa", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"server": "linoa.test", "display_name": "Linoa Test",
			"protocol": map[string]any{"name": "linoa", "versions": []string{"0.2"}, "features": []string{"oauth.pkce", "federation.host"}},
		})
	})
	mux.HandleFunc("POST /api/v1/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
			return
		}
		if r.Form.Get("client_id") != "cid_knotia" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client", "error_description": "unknown client"})
			return
		}
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if !strings.HasPrefix(r.Form.Get("code"), "auth-code") {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "bad code"})
				return
			}
			if r.Form.Get("redirect_uri") != "https://knotia.example/api/v1/integrations/linoa/callback" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "redirect mismatch"})
				return
			}
			if n := len(r.Form.Get("code_verifier")); n < 43 || n > 128 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "bad verifier"})
				return
			}
			f.mu.Lock()
			f.accessToken = "access-1"
			f.refreshToken = "refresh-1"
			f.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token": "access-1", "token_type": "Bearer", "expires_in": 3600,
				"refresh_token": "refresh-1", "scope": "profile read write", "app_id": "app_1",
			})
		case "refresh_token":
			f.mu.Lock()
			ok := r.Form.Get("refresh_token") == f.refreshToken
			if ok {
				f.refreshCount++
				f.accessToken = "access-2"
				f.refreshToken = "refresh-2"
			}
			f.mu.Unlock()
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "invalid refresh token"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token": "access-2", "token_type": "Bearer", "expires_in": 3600,
				"refresh_token": "refresh-2", "scope": "profile read write", "app_id": "app_1",
			})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
		}
	})
	mux.HandleFunc("POST /api/v1/oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.revokeCalled = true
		f.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{})
	})
	mux.HandleFunc("GET /api/v1/users/@me", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"user_id": "usr_1", "handle": "alice@linoa.test", "display_name": "Alice Linoa",
			"avatar": nil, "home_server": "linoa.test",
		})
	})
	mux.HandleFunc("GET /api/v1/discover/communities", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"communities": []map[string]any{
			{"community_id": "com_public", "handle": "public@linoa.test", "name": "Public " + r.URL.Query().Get("q")},
		}})
	})
	mux.HandleFunc("GET /api/v1/communities", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"communities": []map[string]any{
			{"community_id": "com_1", "handle": "test@linoa.test", "name": "Test Community", "member_count": 2, "is_remote": false},
		}})
	})
	mux.HandleFunc("POST /api/v1/communities", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		if !noteMutation(r) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "idempotency_required", "message": "missing key"}})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusCreated, map[string]any{
			"community": map[string]any{"community_id": "com_new", "name": body["name"], "description": body["description"], "channels": []any{}},
			"event":     map[string]any{"type": "community.created"},
		})
	})
	mux.HandleFunc("GET /api/v1/communities/com_1", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"community": map[string]any{
				"community_id": "com_1", "name": "Test Community", "description": "desc", "visibility": "public", "join_policy": "invite",
				"owner": "alice@linoa.test", "member_count": 2, "permissions": []string{"manage_channels", "manage_community"},
				"channels": []map[string]any{{"channel_id": "chn_1", "name": "general", "position": 0, "visibility": "public"}},
				"roles":    []map[string]any{{"role_id": "rol_everyone", "name": "@everyone"}},
			},
			"membership": map[string]any{"roles": []string{}},
		})
	})
	mux.HandleFunc("PATCH /api/v1/communities/com_1", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		if !noteMutation(r) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "idempotency_required", "message": "missing key"}})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusOK, map[string]any{
			"community": map[string]any{"community_id": "com_1", "name": body["name"]},
			"event":     map[string]any{"type": "community.updated"},
		})
	})
	mux.HandleFunc("DELETE /api/v1/communities/com_1", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		writeJSON(w, http.StatusOK, map[string]any{"event": map[string]any{"type": "community.deleted"}})
	})
	mux.HandleFunc("POST /api/v1/communities/com_1/join", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		writeJSON(w, http.StatusOK, map[string]any{"status": "joined"})
	})
	mux.HandleFunc("POST /api/v1/communities/com_1/leave", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/communities/com_1/members", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"members": []map[string]any{
			{"user": map[string]any{"user_id": "usr_1", "handle": "alice@linoa.test", "profile": map[string]any{"display_name": "Alice Linoa"}}, "roles": []string{}},
		}})
	})
	mux.HandleFunc("GET /api/v1/communities/com_1/invites", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"invites": []map[string]any{
			{"invite_id": "inv_1", "code": "secret-code", "community_id": "com_1", "uses": 0, "revoked": false, "url": "https://linoa.test/invite/secret-code"},
		}})
	})
	mux.HandleFunc("POST /api/v1/communities/com_1/invites", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		writeJSON(w, http.StatusCreated, map[string]any{"invite": map[string]any{"invite_id": "inv_2", "code": "new-code", "community_id": "com_1"}})
	})
	mux.HandleFunc("DELETE /api/v1/communities/com_1/invites/inv_1", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/v1/communities/com_1/channels", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusCreated, map[string]any{"channel": map[string]any{"channel_id": "chn_2", "name": body["name"]}})
	})
	mux.HandleFunc("PATCH /api/v1/channels/chn_1", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		writeJSON(w, http.StatusOK, map[string]any{"channel": map[string]any{"channel_id": "chn_1", "name": "renamed"}})
	})
	mux.HandleFunc("DELETE /api/v1/channels/chn_1", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		writeJSON(w, http.StatusOK, map[string]any{"event": map[string]any{"type": "channel.deleted"}})
	})
	mux.HandleFunc("GET /api/v1/channels/chn_1/messages", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"events": []map[string]any{{
				"event_id": "evt_1", "community_id": "com_1", "channel_id": "chn_1", "seq": 3,
				"type": "message.created", "actor": "alice@linoa.test", "created_at": "2026-12-24T00:00:00Z",
				"payload": map[string]any{"content": "hello from linoa"},
			}},
			"has_more": false, "latest_seq": 3,
		})
	})
	mux.HandleFunc("POST /api/v1/channels/chn_1/messages", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusCreated, map[string]any{"event": map[string]any{
			"event_id": "evt_2", "community_id": "com_1", "channel_id": "chn_1", "seq": 4,
			"type": "message.created", "actor": "alice@linoa.test", "payload": map[string]any{"content": body["content"]},
		}})
	})
	mux.HandleFunc("DELETE /api/v1/messages/evt_1", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			unauthorized(w)
			return
		}
		noteMutation(r)
		writeJSON(w, http.StatusOK, map[string]any{"event": map[string]any{"type": "message.deleted", "event_id": "evt_del"}})
	})
	return mux
}

func newIntegrationTestHandler(t *testing.T) (http.Handler, *store.Memory, *settings.Store, *fakeLinoa, *httptest.Server) {
	t.Helper()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	fake := &fakeLinoa{}
	fake.setTokens()
	linoa := httptest.NewServer(fake.Handler())
	t.Cleanup(linoa.Close)

	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	srv.SetInstanceURL("https://knotia.example")
	srv.SetIntegrationService(integration.NewService(st, logger, clock))
	storeCfg, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	defaults := map[string]string{
		"registration_policy":  model.RegistrationPolicyOpen,
		"edit_window":          "",
		"cors_origin":          "*",
		"instance_url":         "https://knotia.example",
		"linoa_client_id":      "cid_knotia",
		"linoa_default_server": linoa.URL,
		"linoa_redirect_uri":   "",
	}
	srv.SetSettings(storeCfg, defaults, func(values map[string]string) error { return nil })
	return srv.Handler(), st, storeCfg, fake, linoa
}

func TestLinoaIntegrationFlow(t *testing.T) {
	h, st, _, fake, linoa := newIntegrationTestHandler(t)
	adminID, adminToken, _ := registerAccount(t, h, "alice")

	// Auth required.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/integrations", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated integrations status=%d, want 401", rec.Code)
	}

	// Provider catalog advertises all three chat providers as available.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/integrations", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list integrations status=%d body=%s", rec.Code, rec.Body.String())
	}
	providers := out["providers"].([]any)
	if len(providers) != 3 {
		t.Fatalf("providers = %d, want 3", len(providers))
	}
	byID := map[string]map[string]any{}
	for _, raw := range providers {
		p := raw.(map[string]any)
		byID[p["id"].(string)] = p
	}
	if byID["linoa"]["status"] != "available" || byID["fluxer"]["status"] != "available" || byID["zulip"]["status"] != "available" {
		t.Errorf("provider statuses = %+v", byID)
	}
	if byID["linoa"]["auth_type"] != "oauth2_pkce" || byID["fluxer"]["auth_type"] != "token" || byID["zulip"]["auth_type"] != "api_key" {
		t.Errorf("provider auth types = %+v", byID)
	}
	if byID["linoa"]["redirect_uri"] != "https://knotia.example/api/v1/integrations/linoa/callback" {
		t.Errorf("linoa redirect_uri = %v", byID["linoa"]["redirect_uri"])
	}
	if byID["linoa"]["default_client_id"] != "cid_knotia" || byID["linoa"]["default_server_url"] != linoa.URL {
		t.Errorf("linoa defaults = %+v", byID["linoa"])
	}
	if len(out["connections"].([]any)) != 0 {
		t.Errorf("initial connections = %v", out["connections"])
	}

	// Token/API-key providers reject the OAuth connect endpoint.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/fluxer/connect", map[string]any{
		"server_url": "https://fluxer.example", "client_id": "cid_x",
	}, adminToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_request" {
		t.Errorf("fluxer oauth connect = %d %v", rec.Code, out)
	}

	// Invalid server URLs are rejected (plain http on a public host).
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/connect", map[string]any{
		"server_url": "http://linoa.example", "client_id": "cid_knotia",
	}, adminToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_server_url" {
		t.Errorf("invalid server connect = %d %v", rec.Code, out)
	}

	// Start OAuth with the admin-configured defaults.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/connect", map[string]any{"popup": false}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect status=%d body=%s", rec.Code, rec.Body.String())
	}
	authorizeURL, _ := out["authorize_url"].(string)
	parsed, err := url.Parse(authorizeURL)
	if err != nil || parsed.Host != strings.TrimPrefix(linoa.URL, "http://") || parsed.Path != "/oauth/authorize" {
		t.Fatalf("authorize_url = %q err=%v", authorizeURL, err)
	}
	aq := parsed.Query()
	if aq.Get("response_type") != "code" || aq.Get("client_id") != "cid_knotia" ||
		aq.Get("redirect_uri") != "https://knotia.example/api/v1/integrations/linoa/callback" ||
		aq.Get("code_challenge_method") != "S256" || len(aq.Get("code_challenge")) != 43 || aq.Get("state") == "" {
		t.Fatalf("authorize query = %v", aq)
	}
	if !strings.Contains(aq.Get("scope"), "read") || !strings.Contains(aq.Get("scope"), "write") {
		t.Errorf("authorize scope = %q", aq.Get("scope"))
	}
	state := aq.Get("state")
	if got := out["redirect_uri"]; got != "https://knotia.example/api/v1/integrations/linoa/callback" {
		t.Errorf("connect redirect_uri = %v", got)
	}

	// Callback with an invalid state redirects with an error.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/integrations/linoa/callback?state=bogus&code=x", nil)
	cbRec := httptest.NewRecorder()
	h.ServeHTTP(cbRec, req)
	if cbRec.Code != http.StatusFound || !strings.Contains(cbRec.Header().Get("Location"), "status=error") {
		t.Errorf("bogus callback = %d %s", cbRec.Code, cbRec.Header().Get("Location"))
	}

	// Complete the OAuth flow.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/integrations/linoa/callback?code=auth-code-1&state="+url.QueryEscape(state), nil)
	cbRec = httptest.NewRecorder()
	h.ServeHTTP(cbRec, req)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("callback status=%d body=%s", cbRec.Code, cbRec.Body.String())
	}
	loc := cbRec.Header().Get("Location")
	if loc != "https://knotia.example/?integration=linoa&status=connected" {
		t.Errorf("callback Location = %q", loc)
	}

	// Connection is listed without tokens.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list after connect status=%d body=%s", rec.Code, rec.Body.String())
	}
	conns := out["connections"].([]any)
	if len(conns) != 1 {
		t.Fatalf("connections after connect = %v", conns)
	}
	connView := conns[0].(map[string]any)
	if connView["provider"] != "linoa" || connView["external_handle"] != "alice@linoa.test" ||
		connView["external_display_name"] != "Alice Linoa" || connView["needs_reconnect"] != false {
		t.Errorf("connection view = %+v", connView)
	}
	for _, secret := range []string{"access_token", "refresh_token"} {
		if _, leaked := connView[secret]; leaked {
			t.Errorf("connection view leaked %s", secret)
		}
	}

	// Proxy read endpoints.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/me", nil, adminToken)
	if rec.Code != http.StatusOK || out["user_id"] != "usr_1" || out["handle"] != "alice@linoa.test" {
		t.Errorf("me = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/communities", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["communities"].([]any)) != 1 {
		t.Errorf("communities = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/communities/com_1", nil, adminToken)
	if rec.Code != http.StatusOK || out["community"].(map[string]any)["name"] != "Test Community" {
		t.Errorf("community detail = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/discover?q=tech", nil, adminToken)
	if rec.Code != http.StatusOK || out["communities"].([]any)[0].(map[string]any)["name"] != "Public tech" {
		t.Errorf("discover = %d %v", rec.Code, out)
	}

	// Community/channel/invite/message mutations require idempotency keys.
	fake.mu.Lock()
	fake.lastIdemKey = ""
	fake.mutationCalls = 0
	fake.mu.Unlock()
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/communities", map[string]any{
		"name": "New Community", "description": "desc", "visibility": "public", "join_policy": "invite",
	}, adminToken)
	if rec.Code != http.StatusOK || out["community"].(map[string]any)["community_id"] != "com_new" {
		t.Errorf("create community = %d %v", rec.Code, out)
	}
	fake.mu.Lock()
	if fake.lastIdemKey == "" {
		t.Errorf("create community did not send Linoa-Idempotency-Key")
	}
	fake.mu.Unlock()
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/integrations/linoa/communities/com_1", map[string]any{"name": "Renamed"}, adminToken)
	if rec.Code != http.StatusOK || out["community"].(map[string]any)["name"] != "Renamed" {
		t.Errorf("update community = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/communities/com_1/join", map[string]any{}, adminToken)
	if rec.Code != http.StatusOK || out["status"] != "joined" {
		t.Errorf("join community = %d %v", rec.Code, out)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/communities/com_1/leave", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("leave community = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/communities/com_1/members", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["members"].([]any)) != 1 {
		t.Errorf("members = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/communities/com_1/invites", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["invites"].([]any)) != 1 {
		t.Errorf("invites = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/communities/com_1/invites", map[string]any{"max_uses": 3}, adminToken)
	if rec.Code != http.StatusOK || out["invite"].(map[string]any)["invite_id"] != "inv_2" {
		t.Errorf("create invite = %d %v", rec.Code, out)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/linoa/communities/com_1/invites/inv_1", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("revoke invite = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/communities/com_1/channels", map[string]any{"name": "random"}, adminToken)
	if rec.Code != http.StatusOK || out["channel"].(map[string]any)["channel_id"] != "chn_2" {
		t.Errorf("create channel = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/integrations/linoa/channels/chn_1", map[string]any{"name": "renamed"}, adminToken)
	if rec.Code != http.StatusOK || out["channel"].(map[string]any)["name"] != "renamed" {
		t.Errorf("update channel = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/channels/chn_1/messages?limit=20", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["events"].([]any)) != 1 {
		t.Errorf("messages = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/channels/chn_1/messages", map[string]any{"content": "hi linoa"}, adminToken)
	if rec.Code != http.StatusOK || out["event"].(map[string]any)["event_id"] != "evt_2" {
		t.Errorf("send message = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/linoa/messages/evt_1", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("delete message = %d %v", rec.Code, out)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/linoa/channels/chn_1", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("delete channel = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/linoa/communities/com_1", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("delete community = %d %s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	if fake.mutationCalls < 8 {
		t.Errorf("mutation calls = %d", fake.mutationCalls)
	}
	fake.mu.Unlock()

	// Expired access tokens are refreshed transparently and refresh tokens rotate.
	conn, err := st.GetExternalIntegration(adminID, "linoa")
	if err != nil {
		t.Fatalf("GetExternalIntegration: %v", err)
	}
	past := time.Now().UTC().Add(-2 * time.Hour)
	conn.TokenExpiresAt = &past
	conn.AccessToken = "expired"
	if err := st.SaveExternalIntegration(conn); err != nil {
		t.Fatalf("SaveExternalIntegration: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/communities", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["communities"].([]any)) != 1 {
		t.Fatalf("after refresh = %d %s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	refreshCount := fake.refreshCount
	fake.mu.Unlock()
	if refreshCount != 1 {
		t.Errorf("refreshCount = %d, want 1", refreshCount)
	}
	updated, _ := st.GetExternalIntegration(adminID, "linoa")
	if updated.AccessToken != "access-2" || updated.RefreshToken != "refresh-2" {
		t.Errorf("rotated tokens not saved: access=%q refresh=%q", updated.AccessToken, updated.RefreshToken)
	}

	// Popup callback posts a message back to the opener and closes itself.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/connect", map[string]any{
		"popup": true, "frontend_base": "http://127.0.0.1:8787",
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("popup connect = %d %s", rec.Code, rec.Body.String())
	}
	popupAuth, _ := url.Parse(out["authorize_url"].(string))
	popupState := popupAuth.Query().Get("state")
	req = httptest.NewRequest(http.MethodGet, "/api/v1/integrations/linoa/callback?code=auth-code-2&state="+url.QueryEscape(popupState), nil)
	cbRec = httptest.NewRecorder()
	h.ServeHTTP(cbRec, req)
	if cbRec.Code != http.StatusOK || !strings.Contains(cbRec.Body.String(), "knotia-integration") {
		t.Errorf("popup callback = %d %s", cbRec.Code, cbRec.Body.String())
	}

	// Disconnect revokes and removes the connection.
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/linoa/connection", nil, adminToken)
	if rec.Code != http.StatusOK || out["ok"] != true {
		t.Fatalf("disconnect = %d %v", rec.Code, out)
	}
	fake.mu.Lock()
	revoked := fake.revokeCalled
	fake.mu.Unlock()
	if !revoked {
		t.Errorf("provider revoke was not called on disconnect")
	}
	if _, err := st.GetExternalIntegration(adminID, "linoa"); err == nil {
		t.Errorf("connection should be removed after disconnect")
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/linoa/communities", nil, adminToken)
	if rec.Code != http.StatusConflict || errorCode(t, out) != "integration_not_connected" {
		t.Errorf("proxy after disconnect = %d %v", rec.Code, out)
	}
}

func TestLinoaOAuthDeniedAndDescriptorRejected(t *testing.T) {
	h, _, _, _, _ := newIntegrationTestHandler(t)
	_, adminToken, _ := registerAccount(t, h, "alice")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/integrations/linoa/connect", map[string]any{"popup": false}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body.String())
	}
	authorizeURL, _ := url.Parse(out["authorize_url"].(string))
	state := authorizeURL.Query().Get("state")

	// Denied authorization redirects back with error details.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/integrations/linoa/callback?error=access_denied&error_description=denied+by+user&state="+url.QueryEscape(state), nil)
	cbRec := httptest.NewRecorder()
	h.ServeHTTP(cbRec, req)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("denied callback status=%d", cbRec.Code)
	}
	loc := cbRec.Header().Get("Location")
	if !strings.Contains(loc, "status=error") || !strings.Contains(loc, "denied") {
		t.Errorf("denied callback Location = %q", loc)
	}
}

func TestIntegrationStorePersists(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	expires := now.Add(time.Hour)
	conn := &model.ExternalIntegration{
		ID: "urn:knotia:integration:1", AccountID: "urn:knotia:user:1", Provider: "linoa",
		ServerURL: "https://linoa.example", ClientID: "cid_1",
		ExternalUserID: "usr_1", ExternalHandle: "alice@linoa.example", ExternalDisplayName: "Alice",
		AccessToken: "access", RefreshToken: "refresh", TokenExpiresAt: &expires,
		Scope: "profile read write", CreatedAt: now, UpdatedAt: now,
	}
	if err := st.SaveExternalIntegration(conn); err != nil {
		t.Fatalf("SaveExternalIntegration: %v", err)
	}
	// A second connection for the same provider is rejected.
	if err := st.SaveExternalIntegration(&model.ExternalIntegration{ID: "urn:knotia:integration:2", AccountID: conn.AccountID, Provider: "linoa", CreatedAt: now}); err != store.ErrConflict {
		t.Errorf("duplicate provider error = %v, want ErrConflict", err)
	}
	path := t.TempDir() + "/state.json"
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	got, err := loaded.GetExternalIntegration(conn.AccountID, "linoa")
	if err != nil {
		t.Fatalf("GetExternalIntegration after reload: %v", err)
	}
	if got.ID != conn.ID || got.ServerURL != conn.ServerURL || got.RefreshToken != "refresh" ||
		got.TokenExpiresAt == nil || !got.TokenExpiresAt.Equal(expires) {
		t.Errorf("reloaded connection = %+v", got)
	}
	if err := loaded.DeleteExternalIntegration(conn.ID); err != nil {
		t.Fatalf("DeleteExternalIntegration: %v", err)
	}
	if _, err := loaded.GetExternalIntegration(conn.AccountID, "linoa"); err != store.ErrNotFound {
		t.Errorf("deleted connection still present")
	}
}
