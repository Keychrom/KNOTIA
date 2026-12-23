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

func newExtraIntegrationTestHandler(t *testing.T) (http.Handler, *store.Memory) {
	t.Helper()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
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
		"registration_policy":   model.RegistrationPolicyOpen,
		"edit_window":           "",
		"cors_origin":           "*",
		"instance_url":          "https://knotia.example",
		"fluxer_default_server": "https://fluxer.com",
		"zulip_default_server":  "",
	}
	srv.SetSettings(storeCfg, defaults, func(values map[string]string) error { return nil })
	return srv.Handler(), st
}

type fakeFluxer struct {
	baseURL      string
	mu           sync.Mutex
	lastToken    string
	lastDeleteCh string
	lastGuildPut map[string]any
	lastChannel  map[string]any
	lastMessage  string
}

func (f *fakeFluxer) Handler() http.Handler {
	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	authOK := func(r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bot bot-token-1" {
			return false
		}
		f.mu.Lock()
		f.lastToken = r.Header.Get("Authorization")
		f.mu.Unlock()
		return true
	}
	unauthorized := func(w http.ResponseWriter) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": "UNAUTHORIZED", "message": "invalid token"})
	}
	mux.HandleFunc("GET /.well-known/fluxer", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"api_code_version": 1,
			"endpoints": map[string]any{
				"api": f.baseURL + "/api", "api_public": f.baseURL + "/api",
			},
		})
	})
	mux.HandleFunc("GET /api/v1/users/@me", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "111", "username": "knotia_bot", "discriminator": "0001", "global_name": "KNOTIA Bot", "bot": true,
		})
	})
	mux.HandleFunc("GET /api/v1/users/@me/guilds", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, []map[string]any{
			{"id": "g1", "name": "Fluxer Test", "owner_id": "u1", "approximate_member_count": 3},
		})
	})
	mux.HandleFunc("GET /api/v1/discovery/guilds", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"guilds": []map[string]any{
			{"id": "g1", "name": "Fluxer Test " + r.URL.Query().Get("query"), "description": "Discoverable", "member_count": 3},
		}})
	})
	mux.HandleFunc("POST /api/v1/guilds", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusOK, map[string]any{"id": "g2", "name": body["name"], "owner_id": "111", "member_count": 1})
	})
	mux.HandleFunc("GET /api/v1/guilds/g1", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": "g1", "name": "Fluxer Test", "owner_id": "u1", "member_count": 3})
	})
	mux.HandleFunc("PATCH /api/v1/guilds/g1", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.lastGuildPut = body
		f.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"id": "g1", "name": body["name"], "owner_id": "u1", "member_count": 3})
	})
	mux.HandleFunc("POST /api/v1/guilds/g1/delete", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /api/v1/guilds/g1/channels", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, []map[string]any{
			{"id": "c1", "guild_id": "g1", "name": "general", "topic": "General chat", "type": 0, "position": 0, "rate_limit_per_user": 0},
			{"id": "c2", "guild_id": "g1", "name": "voice", "type": 2, "position": 1},
		})
	})
	mux.HandleFunc("POST /api/v1/guilds/g1/channels", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "c3", "guild_id": "g1", "name": body["name"], "topic": body["topic"], "type": 0, "position": 2,
		})
	})
	mux.HandleFunc("PATCH /api/v1/channels/c1", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.lastChannel = body
		f.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "c1", "guild_id": "g1", "name": body["name"], "topic": body["topic"], "type": 0, "position": 0,
		})
	})
	mux.HandleFunc("DELETE /api/v1/channels/c2", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/channels/c1/messages", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, []map[string]any{
			{
				"id": "m1", "channel_id": "c1", "content": "hello fluxer", "timestamp": "2026-12-24T10:00:00.000Z",
				"author": map[string]any{"id": "u1", "username": "alice", "discriminator": "1234", "global_name": "Alice Fluxer"},
			},
		})
	})
	mux.HandleFunc("POST /api/v1/channels/c1/messages", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.lastMessage, _ = body["content"].(string)
		f.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "m2", "channel_id": "c1", "content": body["content"], "timestamp": "2026-12-24T10:01:00.000Z",
			"author": map[string]any{"id": "111", "username": "knotia_bot", "discriminator": "0001", "global_name": "KNOTIA Bot"},
		})
	})
	mux.HandleFunc("DELETE /api/v1/channels/c1/messages/m1", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		f.mu.Lock()
		f.lastDeleteCh = "c1"
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/guilds/g1/invites", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, []map[string]any{
			{"code": "flux-inv", "uses": 1, "max_uses": 5, "created_at": "2026-12-24T09:00:00Z"},
		})
	})
	mux.HandleFunc("POST /api/v1/channels/c1/invites", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusOK, map[string]any{
			"code": "flux-new", "uses": 0, "max_uses": body["max_uses"], "created_at": "2026-12-24T09:10:00Z",
		})
	})
	mux.HandleFunc("DELETE /api/v1/invites/flux-inv", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/guilds/g1/members", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(r) {
			unauthorized(w)
			return
		}
		writeJSON(w, http.StatusOK, []map[string]any{
			{"user": map[string]any{"id": "u1", "username": "alice", "discriminator": "1234", "global_name": "Alice Fluxer"}, "roles": []string{}, "joined_at": "2026-12-20T00:00:00Z"},
			{"user": map[string]any{"id": "111", "username": "knotia_bot", "discriminator": "0001", "bot": true}, "net": nil, "roles": []string{}, "joined_at": "2026-12-24T00:00:00Z"},
		})
	})
	return mux
}

func startFakeFluxer(t *testing.T) (*fakeFluxer, *httptest.Server) {
	t.Helper()
	fake := &fakeFluxer{}
	server := httptest.NewServer(fake.Handler())
	fake.baseURL = server.URL
	t.Cleanup(server.Close)
	return fake, server
}

type fakeZulip struct {
	mu           sync.Mutex
	lastNarrow   string
	lastSent     url.Values
	lastUpdate   url.Values
	lastDeleteID string
	streams      []map[string]any
}

func newFakeZulip() *fakeZulip {
	return &fakeZulip{streams: []map[string]any{
		{"stream_id": 11, "name": "general", "description": "General", "invite_only": false, "is_archived": false},
		{"stream_id": 12, "name": "random", "description": "Random", "invite_only": true, "is_archived": false},
	}}
}

func (z *fakeZulip) Handler() http.Handler {
	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	authOK := func(w http.ResponseWriter, r *http.Request) bool {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "bot@zulip.test" || pass != "zulip-key-1" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"result": "error", "msg": "invalid credentials", "code": "INVALID_API_KEY"})
			return false
		}
		return true
	}
	parseForm := func(r *http.Request) url.Values {
		_ = r.ParseForm()
		return r.Form
	}
	mux.HandleFunc("GET /api/v1/users/me", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"result": "success", "user_id": 7, "email": "bot@zulip.test", "full_name": "Zulip Bot",
			"avatar_url": "https://zulip.test/avatar/7.png", "is_bot": true, "is_admin": false,
		})
	})
	mux.HandleFunc("GET /api/v1/users/me/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		z.mu.Lock()
		subs := append([]map[string]any(nil), z.streams...)
		z.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"result": "success", "subscriptions": subs})
	})
	mux.HandleFunc("POST /api/v1/channels/create", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		form := parseForm(r)
		z.mu.Lock()
		z.streams = append(z.streams, map[string]any{
			"stream_id": 13, "name": form.Get("name"), "description": form.Get("description"), "invite_only": false, "is_archived": false,
		})
		z.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"result": "success", "stream_id": 13})
	})
	mux.HandleFunc("PATCH /api/v1/streams/11", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		form := parseForm(r)
		z.mu.Lock()
		z.lastUpdate = form
		for _, st := range z.streams {
			if st["stream_id"] == 11 {
				if v := form.Get("new_name"); v != "" {
					st["name"] = v
				}
				if v, ok := form["description"]; ok {
					st["description"] = v[0]
				}
			}
		}
		z.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"result": "success"})
	})
	mux.HandleFunc("DELETE /api/v1/streams/12", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		z.mu.Lock()
		for _, st := range z.streams {
			if st["stream_id"] == 12 {
				st["is_archived"] = true
			}
		}
		z.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"result": "success"})
	})
	mux.HandleFunc("GET /api/v1/users/me/11/topics", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": "success", "topics": []map[string]any{
			{"name": "announcements", "max_id": 101}, {"name": "general", "max_id": 102},
		}})
	})
	mux.HandleFunc("GET /api/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		z.mu.Lock()
		z.lastNarrow = r.URL.Query().Get("narrow")
		z.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"result": "success", "messages": []map[string]any{
			{
				"id": 101, "sender_id": 7, "sender_email": "bot@zulip.test", "sender_full_name": "Zulip Bot",
				"content": "hello zulip", "subject": "general", "timestamp": 1766570000, "type": "stream", "stream_id": 11,
			},
		}})
	})
	mux.HandleFunc("POST /api/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		form := parseForm(r)
		z.mu.Lock()
		z.lastSent = form
		z.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"result": "success", "id": 202})
	})
	mux.HandleFunc("DELETE /api/v1/messages/101", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		z.mu.Lock()
		z.lastDeleteID = "101"
		z.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"result": "success"})
	})
	mux.HandleFunc("GET /api/v1/users", func(w http.ResponseWriter, r *http.Request) {
		if !authOK(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": "success", "members": []map[string]any{
			{"user_id": 7, "email": "bot@zulip.test", "full_name": "Zulip Bot"},
			{"user_id": 8, "email": "alice@zulip.test", "full_name": "Alice Zulip"},
		}})
	})
	return mux
}

func TestFluxerIntegration(t *testing.T) {
	h, _ := newExtraIntegrationTestHandler(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	fake, fluxer := startFakeFluxer(t)

	// Connect with a bot token.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/integrations/fluxer/credentials", map[string]any{
		"server_url": fluxer.URL, "token": "bot-token-1", "token_kind": "bot",
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect fluxer = %d %s", rec.Code, rec.Body.String())
	}
	conn := out["connection"].(map[string]any)
	if conn["provider"] != "fluxer" || conn["external_handle"] != "knotia_bot#0001" ||
		conn["external_display_name"] != "KNOTIA Bot" || conn["auth_mode"] != "token" ||
		conn["token_kind"] != "bot" || conn["api_base"] != fluxer.URL+"/api" {
		t.Errorf("fluxer connection = %+v", conn)
	}
	for _, secret := range []string{"access_token", "refresh_token", "credential_user"} {
		if _, leaked := conn[secret]; leaked {
			t.Errorf("fluxer connection leaked %s", secret)
		}
	}

	// Wrong token is rejected.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/fluxer/credentials", map[string]any{
		"server_url": fluxer.URL, "token": "bad-token", "token_kind": "bot",
	}, adminToken)
	if rec.Code == http.StatusOK {
		t.Errorf("bad fluxer token should fail: %v", out)
	}

	// Provider list/connection view.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("integrations = %d", rec.Code)
	}
	found := false
	for _, raw := range out["connections"].([]any) {
		c := raw.(map[string]any)
		if c["provider"] == "fluxer" {
			found = true
			if c["token_kind"] != "bot" || c["needs_reconnect"] != false {
				t.Errorf("fluxer view = %+v", c)
			}
		}
	}
	if !found {
		t.Errorf("fluxer connection missing from list: %v", out["connections"])
	}

	// me / guilds / channels.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/fluxer/me", nil, adminToken)
	if rec.Code != http.StatusOK || out["handle"] != "knotia_bot#0001" {
		t.Errorf("fluxer me = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/fluxer/communities", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["communities"].([]any)) != 1 {
		t.Fatalf("fluxer communities = %d %v", rec.Code, out)
	}
	guild := out["communities"].([]any)[0].(map[string]any)
	if guild["community_id"] != "g1" || guild["name"] != "Fluxer Test" || guild["member_count"].(float64) != 3 {
		t.Errorf("fluxer guild = %v", guild)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/fluxer/communities/g1", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("fluxer guild detail = %d %s", rec.Code, rec.Body.String())
	}
	detail := out["community"].(map[string]any)
	channels := detail["channels"].([]any)
	if len(channels) != 1 || channels[0].(map[string]any)["name"] != "general" || channels[0].(map[string]any)["topic"] != "General chat" {
		t.Errorf("fluxer channels = %v", channels)
	}

	// Messages.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/fluxer/channels/c1/messages?limit=20", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("fluxer messages = %d %s", rec.Code, rec.Body.String())
	}
	events := out["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("fluxer events = %v", events)
	}
	ev := events[0].(map[string]any)
	payload := ev["payload"].(map[string]any)
	if ev["event_id"] != "m1" || ev["actor"] != "alice#1234" || payload["content"] != "hello fluxer" || payload["author_name"] != "Alice Fluxer" {
		t.Errorf("fluxer event = %v", ev)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/fluxer/channels/c1/messages", map[string]any{"content": "hi fluxer"}, adminToken)
	if rec.Code != http.StatusOK || out["event"].(map[string]any)["event_id"] != "m2" {
		t.Errorf("fluxer send = %d %v", rec.Code, out)
	}
	fake.mu.Lock()
	sentContent := fake.lastMessage
	fake.mu.Unlock()
	if sentContent != "hi fluxer" {
		t.Errorf("fluxer upstream content = %q", sentContent)
	}
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/fluxer/messages/m1?channel_id=c1", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("fluxer delete message = %d %s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	deleted := fake.lastDeleteCh
	fake.mu.Unlock()
	if deleted != "c1" {
		t.Errorf("fluxer delete did not target channel c1: %q", deleted)
	}
	// Missing channel_id for delete is rejected.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/fluxer/messages/m1", nil, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("fluxer delete without channel_id = %d", rec.Code)
	}

	// Guild/channel/invite/member operations.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/integrations/fluxer/communities/g1", map[string]any{"name": "Renamed"}, adminToken)
	if rec.Code != http.StatusOK || out["community"].(map[string]any)["name"] != "Renamed" {
		t.Errorf("fluxer update guild = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/fluxer/communities", map[string]any{"name": "New Guild"}, adminToken)
	if rec.Code != http.StatusOK || out["community"].(map[string]any)["community_id"] != "g2" {
		t.Errorf("fluxer create guild = %d %v", rec.Code, out)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/fluxer/communities/g1", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("fluxer delete guild = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/fluxer/communities/g1/channels", map[string]any{"name": "support", "topic": "Help"}, adminToken)
	if rec.Code != http.StatusOK || out["channel"].(map[string]any)["channel_id"] != "c3" {
		t.Errorf("fluxer create channel = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/integrations/fluxer/channels/c1", map[string]any{"name": "lobby", "topic": "new"}, adminToken)
	if rec.Code != http.StatusOK || out["channel"].(map[string]any)["name"] != "lobby" {
		t.Errorf("fluxer update channel = %d %v", rec.Code, out)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/fluxer/channels/c2", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("fluxer delete channel = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/fluxer/communities/g1/invites", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["invites"].([]any)) != 1 {
		t.Errorf("fluxer invites = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/fluxer/communities/g1/invites", map[string]any{"max_uses": 3}, adminToken)
	if rec.Code != http.StatusOK || out["invite"].(map[string]any)["invite_id"] != "flux-new" {
		t.Errorf("fluxer create invite = %d %v", rec.Code, out)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/fluxer/communities/g1/invites/flux-inv", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("fluxer revoke invite = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/fluxer/communities/g1/members", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["members"].([]any)) != 2 {
		t.Errorf("fluxer members = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/fluxer/discover?q=test", nil, adminToken)
	if rec.Code != http.StatusOK || !strings.Contains(out["communities"].([]any)[0].(map[string]any)["name"].(string), "test") {
		t.Errorf("fluxer discover = %d %v", rec.Code, out)
	}

	// Disconnect.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/fluxer/connection", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("fluxer disconnect = %d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/fluxer/communities", nil, adminToken)
	if rec.Code != http.StatusConflict || errorCode(t, out) != "integration_not_connected" {
		t.Errorf("fluxer after disconnect = %d %v", rec.Code, out)
	}
}

func TestZulipIntegration(t *testing.T) {
	h, _ := newExtraIntegrationTestHandler(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	fake := newFakeZulip()
	zulip := httptest.NewServer(fake.Handler())
	t.Cleanup(zulip.Close)

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/integrations/zulip/credentials", map[string]any{
		"server_url": zulip.URL, "email": "bot@zulip.test", "api_key": "zulip-key-1",
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect zulip = %d %s", rec.Code, rec.Body.String())
	}
	conn := out["connection"].(map[string]any)
	if conn["provider"] != "zulip" || conn["external_handle"] != "bot@zulip.test" ||
		conn["external_display_name"] != "Zulip Bot" || conn["auth_mode"] != "api_key" ||
		conn["api_base"] != zulip.URL+"/api/v1" {
		t.Errorf("zulip connection = %+v", conn)
	}
	for _, secret := range []string{"access_token", "credential_user", "api_key"} {
		if _, leaked := conn[secret]; leaked {
			t.Errorf("zulip connection leaked %s", secret)
		}
	}

	// Wrong API key is rejected.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/integrations/zulip/credentials", map[string]any{
		"server_url": zulip.URL, "email": "bot@zulip.test", "api_key": "wrong-key",
	}, adminToken)
	if rec.Code == http.StatusOK {
		t.Errorf("bad zulip key should fail")
	}

	// Organization community with channels.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/zulip/communities", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("zulip communities = %d %s", rec.Code, rec.Body.String())
	}
	communities := out["communities"].([]any)
	if len(communities) != 1 {
		t.Fatalf("zulip communities = %v", communities)
	}
	org := communities[0].(map[string]any)
	chs := org["channels"].([]any)
	if org["community_id"] != "org" || len(chs) != 2 || chs[0].(map[string]any)["channel_id"] != "11" || chs[0].(map[string]any)["name"] != "general" {
		t.Errorf("zulip org = %v", org)
	}

	// Topics and messages.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/zulip/channels/11/topics", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["topics"].([]any)) != 2 || out["topics"].([]any)[0].(map[string]any)["name"] != "announcements" {
		t.Errorf("zulip topics = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/zulip/channels/11/messages?limit=50&topic=general", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("zulip messages = %d %s", rec.Code, rec.Body.String())
	}
	events := out["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("zulip events = %v", events)
	}
	ev := events[0].(map[string]any)
	payload := ev["payload"].(map[string]any)
	if ev["event_id"] != "101" || ev["actor"] != "bot@zulip.test" || payload["content"] != "hello zulip" || payload["topic"] != "general" || payload["author_name"] != "Zulip Bot" {
		t.Errorf("zulip event = %v", ev)
	}
	fake.mu.Lock()
	narrow := fake.lastNarrow
	fake.mu.Unlock()
	if !strings.Contains(narrow, `"stream"`) || !strings.Contains(narrow, `"general"`) || !strings.Contains(narrow, `"topic"`) {
		t.Errorf("zulip narrow = %s", narrow)
	}

	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/zulip/channels/11/messages", map[string]any{
		"content": "hi zulip", "topic": "announcements",
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("zulip send = %d %s", rec.Code, rec.Body.String())
	}
	sent := out["event"].(map[string]any)
	if sent["event_id"] != "202" || sent["payload"].(map[string]any)["topic"] != "announcements" {
		t.Errorf("zulip send event = %v", sent)
	}
	fake.mu.Lock()
	lastSent := fake.lastSent
	fake.mu.Unlock()
	if lastSent.Get("type") != "stream" || lastSent.Get("to") != "11" || lastSent.Get("topic") != "announcements" || lastSent.Get("content") != "hi zulip" {
		t.Errorf("zulip upstream send form = %v", lastSent)
	}

	// Delete / create / update / archive channel / members.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/zulip/messages/101", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("zulip delete message = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/zulip/communities/org/channels", map[string]any{"name": "ops", "topic": "Operations"}, adminToken)
	if rec.Code != http.StatusOK || out["channel"].(map[string]any)["channel_id"] != "13" || out["channel"].(map[string]any)["name"] != "ops" {
		t.Errorf("zulip create channel = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/integrations/zulip/channels/11", map[string]any{"name": "general2", "topic": "Updated"}, adminToken)
	if rec.Code != http.StatusOK || out["channel"].(map[string]any)["name"] != "general2" || out["channel"].(map[string]any)["topic"] != "Updated" {
		t.Errorf("zulip update channel = %d %v", rec.Code, out)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/zulip/channels/12", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("zulip archive channel = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/integrations/zulip/communities/org/members", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["members"].([]any)) != 2 {
		t.Errorf("zulip members = %d %v", rec.Code, out)
	}
	// Unsupported operations return a clear upstream error.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/integrations/zulip/communities/org/join", map[string]any{}, adminToken)
	if rec.Code == http.StatusOK {
		t.Errorf("zulip join should not be supported: %v", out)
	}

	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/integrations/zulip/connection", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("zulip disconnect = %d", rec.Code)
	}
}
