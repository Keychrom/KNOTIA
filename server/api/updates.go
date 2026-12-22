package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/release"
)

type updatesResponse struct {
	Version string            `json:"version"`
	Count   int               `json:"count"`
	Latest  *release.Release  `json:"latest,omitempty"`
	Updates []release.Release `json:"updates"`
}

// handleListUpdates serves the public release history used by the in-app
// 更新履歴 page and the お知らせ card.
func (s *Server) handleListUpdates(w http.ResponseWriter, r *http.Request) {
	updates, err := release.All()
	if err != nil {
		s.writeError(w, err)
		return
	}
	resp := updatesResponse{
		Version: release.CurrentVersion,
		Count:   len(updates),
		Updates: updates,
	}
	if len(updates) > 0 {
		resp.Latest = &updates[0]
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleGetUpdate serves one release's dedicated update page.
func (s *Server) handleGetUpdate(w http.ResponseWriter, r *http.Request) {
	version := strings.TrimSpace(r.PathValue("version"))
	rel, err := release.Get(version)
	if errors.Is(err, release.ErrNotFound) {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rel)
}
