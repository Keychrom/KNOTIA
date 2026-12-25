package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	pushpkg "github.com/knotia-project/knotia/server/push"
	"github.com/knotia-project/knotia/server/store"
)

// ---- Web Push (v0.8.65) ----

func (s *Server) webPushEnabled() bool {
	settings := s.effectiveSettings()
	if s.settingsStore == nil && s.settingsDefaults == nil {
		return true
	}
	v, ok := settings["web_push_enabled"]
	if !ok || strings.TrimSpace(v) == "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "false", "0", "no", "off":
		return false
	default:
		return true
	}
}

func (s *Server) webPushSubject() string {
	if v := strings.TrimSpace(s.effectiveSettings()["web_push_vapid_subject"]); v != "" {
		return v
	}
	host := strings.TrimSpace(s.domain)
	if h, _, err := net.SplitHostPort(host); err == nil && h != "" {
		host = h
	}
	if host == "" {
		host = "localhost"
	}
	return "mailto:admin@" + host
}

// ensureWebPushKeys returns the persisted VAPID key pair, generating and
// persisting one on first use.
func (s *Server) ensureWebPushKeys() (publicKey, privateKey string, err error) {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	publicKey, privateKey = s.store.GetWebPushKeys()
	if publicKey != "" && privateKey != "" {
		return publicKey, privateKey, nil
	}
	publicKey, privateKey, err = pushpkg.GenerateVAPIDKeys()
	if err != nil {
		return "", "", err
	}
	s.store.SetWebPushKeys(publicKey, privateKey)
	if s.statePersister != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if perr := s.statePersister(ctx); perr != nil {
			s.logger.Warn("failed to persist web push VAPID keys", "err", perr)
		}
	}
	return publicKey, privateKey, nil
}

type pushConfigView struct {
	Enabled   bool   `json:"enabled"`
	PublicKey string `json:"public_key,omitempty"`
	Subject   string `json:"subject,omitempty"`
}

type pushSubscriptionView struct {
	ID           string     `json:"id"`
	Endpoint     string     `json:"endpoint"`
	UserAgent    string     `json:"user_agent,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	FailureCount int        `json:"failure_count,omitempty"`
}

func pushSubscriptionViewFrom(sub model.PushSubscription) pushSubscriptionView {
	view := pushSubscriptionView{
		ID: sub.ID, Endpoint: sub.Endpoint, UserAgent: sub.UserAgent,
		CreatedAt: sub.CreatedAt, FailureCount: sub.FailureCount,
	}
	if sub.LastUsedAt != nil {
		t := *sub.LastUsedAt
		view.LastUsedAt = &t
	}
	return view
}

func validPushEndpoint(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return true
	case "http":
		host := strings.ToLower(u.Hostname())
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	default:
		return false
	}
}

func (s *Server) pushEffectivePreferences(accountID string) map[string]bool {
	stored := s.store.GetPushPreferences(accountID)
	out := make(map[string]bool, len(model.PushPreferenceTypes))
	for _, t := range model.PushPreferenceTypes {
		enabled := true
		if v, ok := stored.Types[t]; ok {
			enabled = v
		}
		out[t] = enabled
	}
	return out
}

func (s *Server) handlePushConfig(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAccount(w, r); !ok {
		return
	}
	if !s.webPushEnabled() {
		writeJSON(w, http.StatusOK, pushConfigView{Enabled: false})
		return
	}
	publicKey, _, err := s.ensureWebPushKeys()
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pushConfigView{
		Enabled:   true,
		PublicKey: publicKey,
		Subject:   s.webPushSubject(),
	})
}

func (s *Server) handleListPushSubscriptions(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	subs := s.store.ListPushSubscriptions(current.ID)
	views := make([]pushSubscriptionView, 0, len(subs))
	for _, sub := range subs {
		views = append(views, pushSubscriptionViewFrom(sub))
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": views, "count": len(views)})
}

func (s *Server) handleSubscribePush(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.webPushEnabled() {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "push_disabled", "web push notifications are disabled on this instance"))
		return
	}
	var req struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256DH string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		UserAgent string `json:"user_agent"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	endpoint := strings.TrimSpace(req.Endpoint)
	if !validPushEndpoint(endpoint) {
		s.writeError(w, newInvalidInput("endpoint must be an https URL (http is allowed only for localhost)"))
		return
	}
	p256dh := strings.TrimSpace(req.Keys.P256DH)
	auth := strings.TrimSpace(req.Keys.Auth)
	if err := pushpkg.ValidateSubscriptionKeys(p256dh, auth); err != nil {
		s.writeError(w, newInvalidInput(err.Error()))
		return
	}
	userAgent := strings.TrimSpace(req.UserAgent)
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}
	sub, err := s.store.UpsertPushSubscription(&model.PushSubscription{
		AccountID: current.ID,
		Endpoint:  endpoint,
		P256DH:    p256dh,
		Auth:      auth,
		UserAgent: userAgent,
		CreatedAt: s.clock().UTC(),
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.writeError(w, newInvalidInput(fmt.Sprintf("too many push subscriptions (max %d)", store.MaxPushSubscriptionsPerAccount)))
		} else {
			s.writeError(w, err)
		}
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "push", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"subscription": pushSubscriptionViewFrom(*sub),
		"count":        len(s.store.ListPushSubscriptions(current.ID)),
	})
}

func (s *Server) handleDeletePushSubscription(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := s.store.DeletePushSubscription(current.ID, id); err != nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "push", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetPushPreferences(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	stored := s.store.GetPushPreferences(current.ID)
	resp := map[string]any{"types": s.pushEffectivePreferences(current.ID)}
	if !stored.UpdatedAt.IsZero() {
		resp["updated_at"] = stored.UpdatedAt
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdatePushPreferences(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Types map[string]bool `json:"types"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if len(req.Types) == 0 {
		s.writeError(w, newInvalidInput("types is required"))
		return
	}
	for key := range req.Types {
		if !model.IsPushPreferenceType(key) {
			s.writeError(w, newInvalidInput(fmt.Sprintf("unknown notification type %q", key)))
			return
		}
	}
	stored := s.store.GetPushPreferences(current.ID)
	merged := make(map[string]bool, len(stored.Types)+len(req.Types))
	for k, v := range stored.Types {
		merged[k] = v
	}
	for k, v := range req.Types {
		merged[k] = v
	}
	pref := s.store.SetPushPreferences(current.ID, merged, s.clock().UTC())
	writeJSON(w, http.StatusOK, map[string]any{
		"types":      s.pushEffectivePreferences(current.ID),
		"updated_at": pref.UpdatedAt,
	})
}

func pushPayloadJSON(title, body, targetURL, tag string) []byte {
	payload, err := json.Marshal(map[string]any{
		"title": title,
		"body":  body,
		"url":   targetURL,
		"tag":   tag,
		"icon":  "/icon-192.png",
		"badge": "/favicon-32.png",
	})
	if err != nil {
		return []byte(`{"title":"KNOTIA","body":"New notification","url":"/?view=notifications"}`)
	}
	return payload
}

func (s *Server) sendPushToSubscription(ctx context.Context, sub model.PushSubscription, payload []byte) pushpkg.Result {
	pub, priv, err := s.ensureWebPushKeys()
	if err != nil {
		return pushpkg.Result{Err: err}
	}
	res := pushpkg.Send(ctx, nil, sub, payload, s.webPushSubject(), priv, pub)
	if res.Gone {
		s.store.DeletePushSubscriptionByID(sub.ID)
		return res
	}
	if res.OK || res.Err != nil {
		s.store.RecordPushResult(sub.ID, s.clock().UTC(), res.OK)
	}
	return res
}

func (s *Server) handlePushTest(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.webPushEnabled() {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "push_disabled", "web push notifications are disabled on this instance"))
		return
	}
	subs := s.store.ListPushSubscriptions(current.ID)
	payload := pushPayloadJSON("KNOTIA テスト通知", "Web Push 通知は正常に動作しています。タップして開いてください。", "/?view=notifications", "knotia-test")
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	sent, failed, removed := 0, 0, 0
	for _, sub := range subs {
		res := s.sendPushToSubscription(ctx, sub, payload)
		switch {
		case res.OK:
			sent++
		case res.Gone:
			removed++
			failed++
		default:
			failed++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":          sent,
		"failed":        failed,
		"removed":       removed,
		"subscriptions": len(subs),
	})
}

func notificationSummaryText(n model.Notification) string {
	actor := strings.TrimSpace(n.Actor.DisplayName)
	if actor == "" {
		actor = strings.TrimSpace(n.Actor.Handle)
	}
	if actor == "" {
		actor = strings.TrimSpace(n.Actor.ID)
	}
	if actor == "" {
		actor = "KNOTIA"
	}
	switch n.Type {
	case model.NotificationFollow:
		return actor + " さんにフォローされました"
	case model.NotificationReply:
		return actor + " さんが返信しました"
	case model.NotificationMention:
		return actor + " さんがあなたをメンションしました"
	case model.NotificationLike:
		return actor + " さんがあなたの投稿にいいねしました"
	case model.NotificationReaction:
		return actor + " さんがあなたの投稿にリアクションしました"
	case model.NotificationRepost:
		return actor + " さんがあなたの投稿をリポストしました"
	case model.NotificationDM:
		return actor + " さんから新しいメッセージが届きました"
	case "poll_vote":
		return actor + " さんが投票しました"
	case "scheduled_post":
		return "予約投稿を公開しました"
	case model.NotificationFeedback:
		return "フィードバックに返信がありました"
	case model.NotificationLoginAlert:
		if strings.TrimSpace(n.Summary) != "" {
			return n.Summary
		}
		return "新しいログインがありました"
	default:
		if strings.TrimSpace(n.Summary) != "" {
			return n.Summary
		}
		return "新しい通知があります"
	}
}

func (s *Server) notificationPushPayload(n model.Notification) []byte {
	body := notificationSummaryText(n)
	tag := "knotia-" + n.Type
	switch {
	case n.PostID != "":
		tag += "-" + n.PostID
	case n.ConversationID != "":
		tag += "-" + n.ConversationID
	case n.ID != "":
		tag += "-" + n.ID
	}
	return pushPayloadJSON("KNOTIA", body, "/?view=notifications", tag)
}

// handleNotificationPush is installed as the store notification hook. It
// checks the recipient's preferences and subscriptions and delivers a Web
// Push message asynchronously without blocking the originating request.
func (s *Server) handleNotificationPush(n model.Notification) {
	if s == nil || s.store == nil || n.AccountID == "" {
		return
	}
	s.handleNotificationEmail(n)
	if !s.webPushEnabled() {
		return
	}
	if n.PostID != "" {
		f := s.buildViewerFilter(n.AccountID)
		if len(f.threadRoots) > 0 {
			if root := s.threadRootID(n.PostID); root != "" && f.threadRoots[root] {
				return
			}
		}
	}
	prefs := s.store.GetPushPreferences(n.AccountID)
	if enabled, ok := prefs.Types[n.Type]; ok && !enabled {
		return
	}
	subs := s.store.ListPushSubscriptions(n.AccountID)
	if len(subs) == 0 {
		return
	}
	payload := s.notificationPushPayload(n)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, sub := range subs {
			subCtx, subCancel := context.WithTimeout(ctx, 10*time.Second)
			s.sendPushToSubscription(subCtx, sub, payload)
			subCancel()
		}
	}()
}

func (s *Server) registerPushRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/push/config", s.handlePushConfig)
	mux.HandleFunc("GET /api/v1/push/subscriptions", s.handleListPushSubscriptions)
	mux.HandleFunc("POST /api/v1/push/subscriptions", s.handleSubscribePush)
	mux.HandleFunc("DELETE /api/v1/push/subscriptions/{id}", s.handleDeletePushSubscription)
	mux.HandleFunc("GET /api/v1/push/preferences", s.handleGetPushPreferences)
	mux.HandleFunc("PUT /api/v1/push/preferences", s.handleUpdatePushPreferences)
	mux.HandleFunc("POST /api/v1/push/test", s.handlePushTest)
}
