package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/knotia-project/knotia/server/integration"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

func (s *Server) registerIntegrationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/integrations", s.handleListIntegrations)
	mux.HandleFunc("POST /api/v1/integrations/{provider}/connect", s.handleIntegrationConnect)
	mux.HandleFunc("POST /api/v1/integrations/{provider}/credentials", s.handleIntegrationConnectCredentials)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/callback", s.handleIntegrationCallback)
	mux.HandleFunc("DELETE /api/v1/integrations/{provider}/connection", s.handleIntegrationDisconnect)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/me", s.handleIntegrationMe)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/discover", s.handleIntegrationDiscover)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/communities", s.handleIntegrationListCommunities)
	mux.HandleFunc("POST /api/v1/integrations/{provider}/communities", s.handleIntegrationCreateCommunity)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/communities/{communityID}", s.handleIntegrationGetCommunity)
	mux.HandleFunc("PATCH /api/v1/integrations/{provider}/communities/{communityID}", s.handleIntegrationUpdateCommunity)
	mux.HandleFunc("DELETE /api/v1/integrations/{provider}/communities/{communityID}", s.handleIntegrationDeleteCommunity)
	mux.HandleFunc("POST /api/v1/integrations/{provider}/communities/{communityID}/join", s.handleIntegrationJoinCommunity)
	mux.HandleFunc("POST /api/v1/integrations/{provider}/communities/{communityID}/leave", s.handleIntegrationLeaveCommunity)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/communities/{communityID}/members", s.handleIntegrationMembers)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/communities/{communityID}/invites", s.handleIntegrationListInvites)
	mux.HandleFunc("POST /api/v1/integrations/{provider}/communities/{communityID}/invites", s.handleIntegrationCreateInvite)
	mux.HandleFunc("DELETE /api/v1/integrations/{provider}/communities/{communityID}/invites/{inviteID}", s.handleIntegrationRevokeInvite)
	mux.HandleFunc("POST /api/v1/integrations/{provider}/communities/{communityID}/channels", s.handleIntegrationCreateChannel)
	mux.HandleFunc("PATCH /api/v1/integrations/{provider}/channels/{channelID}", s.handleIntegrationUpdateChannel)
	mux.HandleFunc("DELETE /api/v1/integrations/{provider}/channels/{channelID}", s.handleIntegrationDeleteChannel)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/channels/{channelID}/topics", s.handleIntegrationTopics)
	mux.HandleFunc("GET /api/v1/integrations/{provider}/channels/{channelID}/messages", s.handleIntegrationListMessages)
	mux.HandleFunc("POST /api/v1/integrations/{provider}/channels/{channelID}/messages", s.handleIntegrationSendMessage)
	mux.HandleFunc("DELETE /api/v1/integrations/{provider}/messages/{eventID}", s.handleIntegrationDeleteMessage)
}

// SetIntegrationService installs the external chat integration service
// (Linoa today; Fluxer/Zulip reserved).
func (s *Server) SetIntegrationService(svc *integration.Service) {
	s.integrations = svc
}

func (s *Server) integrationProviderMeta(desc integration.Descriptor) map[string]any {
	out := map[string]any{
		"id":                   desc.ID,
		"name":                 desc.Name,
		"status":               desc.Status,
		"description":          desc.Description,
		"auth_type":            desc.AuthType,
		"scopes":               desc.Scopes,
		"capabilities":         desc.Capabilities,
		"planned_capabilities": desc.PlannedCapabilities,
		"docs_url":             desc.DocsURL,
		"notes":                desc.Notes,
	}
	eff := s.effectiveSettings()
	switch desc.ID {
	case integration.ProviderLinoa:
		out["redirect_uri"] = s.integrationRedirectURI(desc.ID)
		out["default_server_url"] = strings.TrimSpace(eff["linoa_default_server"])
		out["default_client_id"] = strings.TrimSpace(eff["linoa_client_id"])
		out["callback_path"] = integration.CallbackPath()
	case integration.ProviderFluxer:
		out["default_server_url"] = strings.TrimSpace(eff["fluxer_default_server"])
	case integration.ProviderZulip:
		out["default_server_url"] = strings.TrimSpace(eff["zulip_default_server"])
	}
	return out
}

// integrationProviderDescriptors is included in /api/v1/meta.
func (s *Server) integrationProviderDescriptors() []integration.Descriptor {
	if s.integrations == nil {
		return []integration.Descriptor{}
	}
	return s.integrations.Providers()
}

func (s *Server) handleListIntegrations(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.integrations == nil {
		writeJSON(w, http.StatusOK, map[string]any{"providers": []any{}, "connections": []any{}})
		return
	}
	providers := make([]map[string]any, 0)
	for _, desc := range s.integrations.Providers() {
		providers = append(providers, s.integrationProviderMeta(desc))
	}
	connections := s.integrations.ListConnections(current.ID)
	if connections == nil {
		connections = []integration.ConnectionView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"providers":     providers,
		"connections":   connections,
		"count":         len(providers),
		"connected":     len(connections),
		"linoa_docs":    "https://linoa-pc.github.io/docs/apps",
		"instance_base": strings.TrimRight(s.instanceURL, "/"),
	})
}

func (s *Server) effectiveSetting(key string) string {
	return s.effectiveSettings()[key]
}

func (s *Server) instanceBaseURL(r *http.Request) string {
	base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(s.effectiveSetting("instance_url")), "/")
	}
	if base == "" && r != nil {
		scheme := "http"
		if isSecureRequest(r) {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	return base
}

// integrationRedirectURI returns the OAuth callback URL registered with the
// provider. It may be overridden for local development or reverse proxies.
func (s *Server) integrationRedirectURI(provider string) string {
	eff := s.effectiveSettings()
	if provider == integration.ProviderLinoa {
		if v := strings.TrimSpace(eff["linoa_redirect_uri"]); v != "" {
			return v
		}
	}
	base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(eff["instance_url"]), "/")
	}
	return base + integration.CallbackPath()
}

// isAllowedFrontendBase reports whether base is an origin the browser could
// legitimately be using: the configured instance, the request's own host, or
// the configured CORS origin.
func (s *Server) isAllowedFrontendBase(r *http.Request, base string) bool {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	origin := u.Scheme + "://" + u.Host
	instanceBase := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if instanceBase == "" {
		instanceBase = strings.TrimRight(strings.TrimSpace(s.effectiveSetting("instance_url")), "/")
	}
	if instanceBase != "" && strings.EqualFold(origin, instanceBase) {
		return true
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	cors := strings.TrimSpace(s.effectiveSetting("cors_origin"))
	if cors != "" && (cors == "*" || strings.EqualFold(strings.TrimRight(cors, "/"), origin)) {
		return true
	}
	return false
}

// frontendBaseForRequest picks the origin the browser is using so OAuth
// popups can post back to it.
func (s *Server) frontendBaseForRequest(r *http.Request) string {
	if origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/"); origin != "" && s.isAllowedFrontendBase(r, origin) {
		return origin
	}
	instanceBase := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if instanceBase == "" {
		instanceBase = strings.TrimRight(strings.TrimSpace(s.effectiveSetting("instance_url")), "/")
	}
	if instanceBase != "" {
		return instanceBase
	}
	return s.instanceBaseURL(r)
}

func (s *Server) integrationError(err error) error {
	switch {
	case errors.Is(err, integration.ErrNotAvailable):
		return newAPIError(http.StatusNotImplemented, "provider_not_available", "この連携プロバイダーは現在利用できません")
	case errors.Is(err, integration.ErrNoConnection):
		return newAPIError(http.StatusConflict, "integration_not_connected", "外部サービスに接続されていません")
	case errors.Is(err, integration.ErrReconnectRequired):
		return newAPIError(http.StatusConflict, "integration_reconnect_required", "外部サービスの認証が切れました。設定の「チャット連携」から再接続してください。")
	case errors.Is(err, integration.ErrInvalidServer):
		return newAPIError(http.StatusBadRequest, "invalid_server_url", err.Error())
	case errors.Is(err, integration.ErrInvalidRequest):
		return newAPIError(http.StatusBadRequest, "invalid_request", err.Error())
	}
	var up *integration.UpstreamError
	if errors.As(err, &up) {
		status := up.Status
		if status == 0 || status == http.StatusUnauthorized {
			status = http.StatusConflict
		} else if status >= 500 || status < 400 {
			status = http.StatusBadGateway
		}
		code := up.Code
		if code == "" {
			code = "integration_upstream_error"
		}
		if up.Status == http.StatusUnauthorized {
			code = "integration_reconnect_required"
		}
		msg := up.Message
		if msg == "" {
			msg = "外部サービスでエラーが発生しました"
		}
		return newAPIError(status, code, msg)
	}
	return newAPIError(http.StatusBadGateway, "integration_error", err.Error())
}

func (s *Server) handleIntegrationConnect(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.integrations == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "integration_not_configured", "外部連携サービスが設定されていません"))
		return
	}
	providerID := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	var req struct {
		ServerURL    string `json:"server_url"`
		ClientID     string `json:"client_id"`
		FrontendBase string `json:"frontend_base"`
		Popup        bool   `json:"popup"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	serverURL := strings.TrimSpace(req.ServerURL)
	clientID := strings.TrimSpace(req.ClientID)
	if providerID == integration.ProviderLinoa {
		eff := s.effectiveSettings()
		if serverURL == "" {
			serverURL = strings.TrimSpace(eff["linoa_default_server"])
		}
		if clientID == "" {
			clientID = strings.TrimSpace(eff["linoa_client_id"])
		}
	}
	frontendBase := s.frontendBaseForRequest(r)
	if fb := strings.TrimRight(strings.TrimSpace(req.FrontendBase), "/"); fb != "" && s.isAllowedFrontendBase(r, fb) {
		frontendBase = fb
	}
	start, err := s.integrations.BeginOAuth(r.Context(), integration.OAuthStartInput{
		AccountID:    current.ID,
		Provider:     providerID,
		ServerURL:    serverURL,
		ClientID:     clientID,
		RedirectURI:  s.integrationRedirectURI(providerID),
		FrontendBase: frontendBase,
		Popup:        req.Popup,
	})
	if err != nil {
		s.writeError(w, s.integrationError(err))
		return
	}
	writeJSON(w, http.StatusOK, start)
}

func (s *Server) handleIntegrationConnectCredentials(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.integrations == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "integration_not_configured", "外部連携サービスが設定されていません"))
		return
	}
	providerID := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	var req struct {
		ServerURL string `json:"server_url"`
		Email     string `json:"email"`
		Username  string `json:"username"`
		Token     string `json:"token"`
		APIKey    string `json:"api_key"`
		Secret    string `json:"secret"`
		TokenKind string `json:"token_kind"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	serverURL := strings.TrimSpace(req.ServerURL)
	if serverURL == "" {
		eff := s.effectiveSettings()
		switch providerID {
		case integration.ProviderFluxer:
			serverURL = strings.TrimSpace(eff["fluxer_default_server"])
		case integration.ProviderZulip:
			serverURL = strings.TrimSpace(eff["zulip_default_server"])
		}
	}
	username := strings.TrimSpace(req.Email)
	if username == "" {
		username = strings.TrimSpace(req.Username)
	}
	secret := strings.TrimSpace(req.APIKey)
	if secret == "" {
		secret = strings.TrimSpace(req.Secret)
	}
	if secret == "" {
		secret = strings.TrimSpace(req.Token)
	}
	view, err := s.integrations.ConnectWithCredentials(r.Context(), integration.CredentialConnectInput{
		AccountID: current.ID,
		Provider:  providerID,
		ServerURL: serverURL,
		Username:  username,
		Secret:    secret,
		TokenKind: strings.ToLower(strings.TrimSpace(req.TokenKind)),
	})
	if err != nil {
		s.writeError(w, s.integrationError(err))
		return
	}
	detail := view.ExternalHandle
	if detail == "" {
		detail = view.ExternalDisplayName
	}
	s.audit(current, "integration.connect", "provider", providerID, detail)
	writeJSON(w, http.StatusOK, map[string]any{"connection": view})
}

func (s *Server) integrationCallbackRedirect(frontendBase, provider, status, message string) string {
	base := strings.TrimRight(strings.TrimSpace(frontendBase), "/")
	if base == "" {
		base = "/"
	}
	if base == "/" {
		base = ""
	}
	params := url.Values{}
	params.Set("integration", provider)
	params.Set("status", status)
	if message != "" {
		params.Set("message", message)
	}
	return base + "/?" + params.Encode()
}

func (s *Server) respondIntegrationCallback(w http.ResponseWriter, r *http.Request, provider string, popup bool, frontendBase, status, message string) {
	if strings.TrimSpace(frontendBase) == "" {
		frontendBase = s.frontendBaseForRequest(r)
	}
	redirectURL := s.integrationCallbackRedirect(frontendBase, provider, status, message)
	if !popup {
		http.Redirect(w, r, redirectURL, http.StatusFound)
		return
	}
	origin := frontendBase
	if u, err := url.Parse(frontendBase); err == nil && u.Scheme != "" && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	label := "接続が完了しました。このウィンドウは閉じてもかまいません。"
	if status != "connected" {
		label = "接続に失敗しました: " + message
	}
	msgPayload, _ := json.Marshal(map[string]any{
		"type":     "knotia-integration",
		"provider": provider,
		"status":   status,
		"message":  message,
	})
	originJSON, _ := json.Marshal(origin)
	redirectJSON, _ := json.Marshal(redirectURL)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="ja"><head><meta charset="utf-8"><title>KNOTIA 外部連携</title>
<style>body{font-family:system-ui,-apple-system,"Segoe UI",sans-serif;background:#0f1117;color:#e9ecf4;display:grid;place-items:center;min-height:100vh;margin:0}main{max-width:420px;padding:24px;text-align:center}p{font-size:14px;line-height:1.6}a{color:#7c5cff}</style>
</head><body><main><p>%s</p><p><a href="%s">KNOTIA に戻る</a></p></main>
<script>
(function(){
  var msg = %s;
  try {
    if (window.opener && !window.opener.closed) {
      window.opener.postMessage(msg, %s);
      setTimeout(function(){ window.close(); }, 250);
      return;
    }
  } catch (e) {}
  window.location.replace(%s);
})();
</script>
</body></html>`, html.EscapeString(label), html.EscapeString(redirectURL), string(msgPayload), string(originJSON), string(redirectJSON))
}

func (s *Server) handleIntegrationCallback(w http.ResponseWriter, r *http.Request) {
	providerID := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if s.integrations == nil {
		s.respondIntegrationCallback(w, r, providerID, false, "", "error", "外部連携サービスが設定されていません")
		return
	}
	q := r.URL.Query()
	flow := s.integrations.TakePending(strings.TrimSpace(q.Get("state")))
	if flow == nil || flow.Provider != providerID {
		s.respondIntegrationCallback(w, r, providerID, false, "", "error", "OAuth の state が無効か期限切れです。もう一度接続してください。")
		return
	}
	if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
		msg := strings.TrimSpace(q.Get("error_description"))
		if msg == "" {
			msg = errCode
		}
		s.respondIntegrationCallback(w, r, providerID, flow.Popup, flow.FrontendBase, "error", msg)
		return
	}
	conn, err := s.integrations.FinishOAuth(r.Context(), flow, q.Get("code"))
	if err != nil {
		s.logger.Warn("integration oauth failed", "provider", providerID, "err", err)
		msg := err.Error()
		if mapped := s.integrationError(err); mapped != nil {
			msg = mapped.Error()
		}
		s.respondIntegrationCallback(w, r, providerID, flow.Popup, flow.FrontendBase, "error", msg)
		return
	}
	if acct, err := s.store.GetAccount(flow.AccountID); err == nil {
		detail := conn.ExternalHandle
		if detail == "" {
			detail = conn.ExternalDisplayName
		}
		s.audit(acct, "integration.connect", "provider", providerID, detail)
	}
	s.respondIntegrationCallback(w, r, providerID, flow.Popup, flow.FrontendBase, "connected", "")
}

func (s *Server) handleIntegrationDisconnect(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.integrations == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "integration_not_configured", "外部連携サービスが設定されていません"))
		return
	}
	providerID := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if err := s.integrations.Disconnect(r.Context(), current.ID, providerID); err != nil {
		s.writeError(w, s.integrationError(err))
		return
	}
	s.audit(current, "integration.disconnect", "provider", providerID, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider": providerID})
}

// ---- Normalized resource proxy ----

func integrationID(r *http.Request, name string) (string, bool) {
	v := strings.TrimSpace(r.PathValue(name))
	if v == "" || v == "." || v == ".." || strings.ContainsAny(v, "/\\") {
		return "", false
	}
	return v, true
}

func integrationResource(parts ...string) string {
	escaped := make([]string, len(parts))
	for i, part := range parts {
		escaped[i] = url.PathEscape(part)
	}
	return strings.Join(escaped, "/")
}

func integrationQuery(r *http.Request, keys ...string) url.Values {
	out := url.Values{}
	for _, key := range keys {
		if v := strings.TrimSpace(r.URL.Query().Get(key)); v != "" {
			out.Set(key, v)
		}
	}
	return out
}

func readIntegrationBody(r *http.Request) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody))
	if err != nil {
		return nil, fmt.Errorf("%w: failed to read request body", interop.ErrInvalidInput)
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("%w: request body must be a JSON object", interop.ErrInvalidInput)
	}
	return data, nil
}

func writeIntegrationRaw(w http.ResponseWriter, raw json.RawMessage) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage(`{"ok":true}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) proxyIntegration(w http.ResponseWriter, r *http.Request, current *model.Account, provider, method, resource string, query url.Values, body []byte) {
	if s.integrations == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "integration_not_configured", "外部連携サービスが設定されていません"))
		return
	}
	raw, err := s.integrations.Do(r.Context(), current.ID, provider, method, resource, query, body)
	if err != nil {
		s.writeError(w, s.integrationError(err))
		return
	}
	writeIntegrationRaw(w, raw)
}

func (s *Server) handleIntegrationMe(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	s.proxyIntegration(w, r, current, provider, http.MethodGet, "me", nil, nil)
}

func (s *Server) handleIntegrationDiscover(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	s.proxyIntegration(w, r, current, provider, http.MethodGet, "discover/communities", integrationQuery(r, "q", "limit"), nil)
}

func (s *Server) handleIntegrationListCommunities(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	s.proxyIntegration(w, r, current, provider, http.MethodGet, "communities", nil, nil)
}

func (s *Server) handleIntegrationCreateCommunity(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	body, err := readIntegrationBody(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if len(body) == 0 {
		s.writeError(w, newInvalidInput("request body is required"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodPost, "communities", nil, body)
}

func (s *Server) handleIntegrationGetCommunity(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodGet, integrationResource("communities", communityID), nil, nil)
}

func (s *Server) handleIntegrationUpdateCommunity(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	body, err := readIntegrationBody(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if len(body) == 0 {
		s.writeError(w, newInvalidInput("request body is required"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodPatch, integrationResource("communities", communityID), nil, body)
}

func (s *Server) handleIntegrationDeleteCommunity(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodDelete, integrationResource("communities", communityID), nil, nil)
}

func (s *Server) handleIntegrationJoinCommunity(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	body, err := readIntegrationBody(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodPost, integrationResource("communities", communityID, "join"), nil, body)
}

func (s *Server) handleIntegrationLeaveCommunity(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	body, err := readIntegrationBody(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodPost, integrationResource("communities", communityID, "leave"), nil, body)
}

func (s *Server) handleIntegrationMembers(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodGet, integrationResource("communities", communityID, "members"), integrationQuery(r, "limit", "after"), nil)
}

func (s *Server) handleIntegrationListInvites(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodGet, integrationResource("communities", communityID, "invites"), nil, nil)
}

func (s *Server) handleIntegrationCreateInvite(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	body, err := readIntegrationBody(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodPost, integrationResource("communities", communityID, "invites"), nil, body)
}

func (s *Server) handleIntegrationRevokeInvite(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	inviteID, valid := integrationID(r, "inviteID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid invite id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodDelete, integrationResource("communities", communityID, "invites", inviteID), nil, nil)
}

func (s *Server) handleIntegrationCreateChannel(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	communityID, valid := integrationID(r, "communityID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid community id"))
		return
	}
	body, err := readIntegrationBody(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if len(body) == 0 {
		s.writeError(w, newInvalidInput("request body is required"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodPost, integrationResource("communities", communityID, "channels"), nil, body)
}

func (s *Server) handleIntegrationUpdateChannel(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	channelID, valid := integrationID(r, "channelID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid channel id"))
		return
	}
	body, err := readIntegrationBody(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if len(body) == 0 {
		s.writeError(w, newInvalidInput("request body is required"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodPatch, integrationResource("channels", channelID), nil, body)
}

func (s *Server) handleIntegrationDeleteChannel(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	channelID, valid := integrationID(r, "channelID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid channel id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodDelete, integrationResource("channels", channelID), nil, nil)
}

func (s *Server) handleIntegrationListMessages(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	channelID, valid := integrationID(r, "channelID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid channel id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodGet, integrationResource("channels", channelID, "messages"), integrationQuery(r, "before_seq", "after_seq", "limit", "topic"), nil)
}

func (s *Server) handleIntegrationTopics(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	channelID, valid := integrationID(r, "channelID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid channel id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodGet, integrationResource("channels", channelID, "topics"), nil, nil)
}

func (s *Server) handleIntegrationSendMessage(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	channelID, valid := integrationID(r, "channelID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid channel id"))
		return
	}
	body, err := readIntegrationBody(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if len(body) == 0 {
		s.writeError(w, newInvalidInput("request body is required"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodPost, integrationResource("channels", channelID, "messages"), nil, body)
}

func (s *Server) handleIntegrationDeleteMessage(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	eventID, valid := integrationID(r, "eventID")
	if !valid {
		s.writeError(w, newInvalidInput("invalid message id"))
		return
	}
	s.proxyIntegration(w, r, current, provider, http.MethodDelete, integrationResource("messages", eventID), integrationQuery(r, "channel_id"), nil)
}
