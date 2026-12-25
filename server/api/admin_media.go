package api

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// adminMediaView is the admin console representation of an uploaded media
// record: the stored metadata plus its URL, reference status, kind and owner
// handle/username for filtering.
type adminMediaView struct {
	model.Media
	URL             string `json:"url"`
	Referenced      bool   `json:"referenced"`
	Kind            string `json:"kind"`
	AccountHandle   string `json:"account_handle,omitempty"`
	AccountUsername string `json:"account_username,omitempty"`
}

// mediaKind classifies a media content type into a coarse bucket used by the
// admin media library filters and storage breakdown.
func mediaKind(contentType string) string {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	switch {
	case strings.HasPrefix(ct, "image/"):
		return "image"
	case strings.HasPrefix(ct, "video/"):
		return "video"
	case strings.HasPrefix(ct, "audio/"):
		return "audio"
	default:
		return "other"
	}
}

var mediaKindOrder = []string{"image", "video", "audio", "other"}

func mediaMatchesQuery(v adminMediaView, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{
		v.ID, v.Filename, v.ContentType, v.AccountID, v.AccountHandle, v.AccountUsername,
	}, "\n"))
	for _, term := range terms {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}

// handleAdminListMedia returns an admin media library listing with optional
// orphan/referenced filtering, kind filter, text search, sorting and paging.
func (s *Server) handleAdminListMedia(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	q := r.URL.Query()
	filter := strings.ToLower(strings.TrimSpace(q.Get("filter")))
	if filter == "" {
		filter = "all"
	}
	if filter != "all" && filter != "orphan" && filter != "referenced" {
		s.writeError(w, newInvalidInput("filter must be all, orphan or referenced"))
		return
	}
	kind := strings.ToLower(strings.TrimSpace(q.Get("kind")))
	if kind == "all" {
		kind = ""
	}
	if kind != "" && kind != "image" && kind != "video" && kind != "audio" && kind != "other" {
		s.writeError(w, newInvalidInput("kind must be image, video, audio or other"))
		return
	}
	sortBy := strings.ToLower(strings.TrimSpace(q.Get("sort")))
	if sortBy == "" {
		sortBy = "newest"
	}
	switch sortBy {
	case "newest", "oldest", "largest", "smallest":
	default:
		s.writeError(w, newInvalidInput("sort must be newest, oldest, largest or smallest"))
		return
	}
	limit := queryInt(r, "limit", 100, 1, 500)
	offset := queryInt(r, "offset", 0, 0, 1000000)
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(q.Get("q"))))

	accounts := make(map[string]model.Account)
	for _, a := range s.store.ListAccounts() {
		accounts[a.ID] = a
	}
	referenced := s.store.ReferencedMediaIDs()
	all := s.store.ListAllMedia()
	filtered := make([]adminMediaView, 0, len(all))
	orphanCount, referencedCount := 0, 0
	for _, m := range all {
		isReferenced := referenced[m.ID]
		if isReferenced {
			referencedCount++
		} else {
			orphanCount++
		}
		view := adminMediaView{
			Media:      m,
			URL:        m.URL(),
			Referenced: isReferenced,
			Kind:       mediaKind(m.ContentType),
		}
		if acct, ok := accounts[m.AccountID]; ok {
			view.AccountHandle = acct.Handle
			view.AccountUsername = acct.Username
		}
		if filter == "orphan" && isReferenced {
			continue
		}
		if filter == "referenced" && !isReferenced {
			continue
		}
		if kind != "" && view.Kind != kind {
			continue
		}
		if !mediaMatchesQuery(view, terms) {
			continue
		}
		filtered = append(filtered, view)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		switch sortBy {
		case "oldest":
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
			return a.ID < b.ID
		case "largest":
			if a.Size != b.Size {
				return a.Size > b.Size
			}
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
			return a.ID < b.ID
		case "smallest":
			if a.Size != b.Size {
				return a.Size < b.Size
			}
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
			return a.ID < b.ID
		default: // newest
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
			return a.ID < b.ID
		}
	})
	total := len(filtered)
	page := make([]adminMediaView, 0)
	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		page = filtered[offset:end]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"media":            page,
		"count":            len(page),
		"total":            total,
		"offset":           offset,
		"limit":            limit,
		"filter":           filter,
		"kind":             kind,
		"q":                q.Get("q"),
		"sort":             sortBy,
		"orphan_count":     orphanCount,
		"referenced_count": referencedCount,
		"listed_at":        s.clock().UTC().Format(time.RFC3339),
	})
}
