package api

import (
	"github.com/knotia-project/knotia/server/model"
)

// tokenWebhookData builds the non-secret payload for token webhook events.
// Plaintext token values are never included.
func tokenWebhookData(token *model.APIToken) map[string]any {
	if token == nil {
		return map[string]any{}
	}
	data := map[string]any{
		"account_id":  token.AccountID,
		"token_id":    token.ID,
		"name":        token.Name,
		"prefix":      token.Prefix,
		"scopes":      append([]string{}, token.Scopes...),
		"allowed_ips": append([]string{}, token.AllowedIPs...),
		"created_at":  token.CreatedAt,
	}
	if token.ExpiresAt != nil {
		data["expires_at"] = token.ExpiresAt
	}
	return data
}

// emitSessionCreatedWebhook reports a successful password/TOTP/passkey login.
func (s *Server) emitSessionCreatedWebhook(account *model.Account, method string, sess *model.Session) {
	if account == nil || sess == nil {
		return
	}
	s.emitWebhookEvent(model.WebhookEventSessionCreated, map[string]any{
		"account_id": account.ID,
		"username":   account.Username,
		"handle":     account.Handle,
		"session_id": sess.ID,
		"method":     method,
		"ip":         sess.IP,
		"user_agent": sess.UserAgent,
		"new_device": sess.NewDevice,
		"trusted":    sess.Trusted,
		"created_at": sess.CreatedAt,
	})
}

// emitTwoFactorWebhook reports TOTP state changes with account details.
func (s *Server) emitTwoFactorWebhook(event string, account *model.Account, extra map[string]any) {
	if account == nil {
		return
	}
	data := map[string]any{
		"account_id": account.ID,
		"username":   account.Username,
		"handle":     account.Handle,
	}
	for k, v := range extra {
		data[k] = v
	}
	s.emitWebhookEvent(event, data)
}
