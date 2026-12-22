package api

import (
	"net/http"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

// handlePostRevisions returns the edit history of a post, newest revision
// first. Public posts are readable by anyone; other visibilities require the
// owning account (or an admin).
func (s *Server) handlePostRevisions(w http.ResponseWriter, r *http.Request) {
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil || post.Deleted {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	if post.Visibility != model.VisibilityPublic {
		current, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		if current.ID != post.Author.LocalAccountID && current.Role != model.RoleAdmin {
			s.writeError(w, interop.ErrForbidden)
			return
		}
	}
	revisions := s.store.ListPostRevisions(post.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"revisions": revisions,
		"count":     len(revisions),
	})
}
