package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/model"
)

// AccountMover performs account Move (implemented by server/migration).
type AccountMover interface {
	MoveAccount(ctx context.Context, account *model.Account, target string) (*model.MigrationResult, error)
}

// SetAccountMover enables POST /api/v1/accounts/me/move.
func (s *Server) SetAccountMover(mover AccountMover) {
	s.accountMover = mover
}

// rejectMovedAccount blocks content mutations from an account that has been
// migrated to a successor.
func (s *Server) rejectMovedAccount(w http.ResponseWriter, account *model.Account) bool {
	if account == nil || account.MovedAt == nil {
		return false
	}
	target := account.MovedToHandle
	if target == "" {
		target = account.MovedToAccountID
	}
	s.writeError(w, newAPIError(http.StatusForbidden, "account_moved", "this account has moved to "+target))
	return true
}

func (s *Server) handleMoveAccount(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if current.MovedAt != nil {
		s.writeError(w, newAPIError(http.StatusConflict, "already_moved", "this account has already been moved"))
		return
	}
	if s.accountMover == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "account migration is not configured"))
		return
	}
	var req struct {
		Target   string `json:"target"`
		Password string `json:"password"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	req.Target = strings.TrimSpace(req.Target)
	if req.Target == "" {
		s.writeError(w, newInvalidInput("target is required"))
		return
	}
	hash, err := s.store.GetPasswordHash(current.ID)
	if err != nil || !auth.VerifyPassword(req.Password, hash) {
		s.writeError(w, newAPIError(http.StatusForbidden, "invalid_password", "password is incorrect"))
		return
	}
	result, err := s.accountMover.MoveAccount(r.Context(), current, req.Target)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "account.move", "account", current.ID, "moved to "+result.TargetHandle)
	s.hub.publish("refresh", map[string]any{"topic": "accounts", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{
		"account": s.accountView(&result.Account),
		"result":  result,
	})
}
