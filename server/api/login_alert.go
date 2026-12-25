package api

import (
	"net/http"

	"github.com/knotia-project/knotia/server/model"
)

// emitLoginAlert records an in-app security notification for a successful
// login. Notification preferences and Web Push delivery are handled by the
// regular notification pipeline.
func (s *Server) emitLoginAlert(account *model.Account, r *http.Request, method string) {
	if account == nil {
		return
	}
	summary := "新しいログインがありました（" + method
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
}
