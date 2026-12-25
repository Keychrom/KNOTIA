package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// loginSessionMeta records the request's client fingerprint for accountID and
// returns session metadata including trusted/new-device state. markNew should
// be true for logins (not for initial registration) so the first login from an
// unknown IP + User-Agent is flagged as a new device.
func (s *Server) loginSessionMeta(r *http.Request, accountID string, now time.Time, markNew bool) model.SessionMeta {
	ip := clientIP(r)
	ua := strings.TrimSpace(r.UserAgent())
	if len(ua) > 300 {
		ua = ua[:300]
	}
	client, isNew := s.store.RecordLoginClient(accountID, ip, ua, now)
	meta := model.SessionMeta{
		UserAgent: ua,
		IP:        ip,
		Trusted:   client.Trusted,
	}
	if markNew && isNew && !client.Trusted {
		meta.NewDevice = true
	}
	return meta
}

// emitLoginAlert records an in-app security notification for a successful
// login. Notification preferences and Web Push delivery are handled by the
// regular notification pipeline. Logins from an unseen client are labelled as
// new-device logins.
func (s *Server) emitLoginAlert(account *model.Account, r *http.Request, method string, newDevice bool) {
	if account == nil {
		return
	}
	prefix := "新しいログインがありました（"
	if newDevice {
		prefix = "新しい端末からのログインがありました（"
	}
	summary := prefix + method
	if ip := clientIP(r); ip != "" {
		summary += " / IP: " + ip
	}
	summary += "）"
	s.store.AddNotification(&model.Notification{
		ID:        model.NewID("notif"),
		AccountID: account.ID,
		Type:      model.NotificationLoginAlert,
		Actor:     model.AuthorFromAccount(account),
		Summary:   summary,
		CreatedAt: s.clock().UTC(),
	})
	s.sendLoginAlertEmail(account, r, method, newDevice)
}
