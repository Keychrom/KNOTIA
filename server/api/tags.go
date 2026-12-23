package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

type tagRelated struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// handleTagTimeline returns a hashtag page: latest or popular posts, protocol
// breakdown and related tags.
func (s *Server) handleTagTimeline(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.PathValue("tag"))
	raw = strings.TrimLeft(raw, "#＃")
	if raw == "" {
		s.writeError(w, newInvalidInput("tag is required"))
		return
	}
	tagName := "#" + raw
	sortMode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("sort")))
	if sortMode != "popular" {
		sortMode = "latest"
	}
	viewerID := s.optionalAccountID(r)
	all := s.filterPostsForViewer(s.store.ListTimeline(0, ""), viewerID)
	matched := make([]model.Post, 0)
	protocolCounts := make(map[string]int)
	relatedCounts := make(map[string]int)
	relatedNames := make(map[string]string)
	for _, p := range all {
		hasTag := false
		for _, t := range p.Tags {
			if t.Type != "" && t.Type != "hashtag" {
				continue
			}
			name := strings.TrimSpace(t.Name)
			if name == "" {
				continue
			}
			if !strings.HasPrefix(name, "#") {
				name = "#" + name
			}
			if strings.EqualFold(name, tagName) {
				hasTag = true
			}
		}
		if !hasTag {
			continue
		}
		matched = append(matched, p)
		protocolCounts[string(p.Source.Protocol)]++
		for _, t := range p.Tags {
			if t.Type != "" && t.Type != "hashtag" {
				continue
			}
			name := strings.TrimSpace(t.Name)
			if name == "" {
				continue
			}
			if !strings.HasPrefix(name, "#") {
				name = "#" + name
			}
			if strings.EqualFold(name, tagName) {
				continue
			}
			key := strings.ToLower(name)
			relatedCounts[key]++
			if _, ok := relatedNames[key]; !ok {
				relatedNames[key] = name
			}
		}
	}
	if sortMode == "popular" {
		scores := make(map[string]int, len(matched))
		for _, p := range matched {
			sum := s.store.SummarizeReactions(p.ID)
			score := sum.Likes + sum.Reposts
			for _, n := range sum.Emojis {
				score += n
			}
			scores[p.ID] = score
		}
		sort.SliceStable(matched, func(i, j int) bool {
			si, sj := scores[matched[i].ID], scores[matched[j].ID]
			if si != sj {
				return si > sj
			}
			return matched[i].CreatedAt.After(matched[j].CreatedAt)
		})
	} else {
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	}
	total := len(matched)
	if len(matched) > 100 {
		matched = matched[:100]
	}
	related := make([]tagRelated, 0, len(relatedCounts))
	for key, count := range relatedCounts {
		related = append(related, tagRelated{Name: relatedNames[key], Count: count})
	}
	sort.Slice(related, func(i, j int) bool {
		if related[i].Count != related[j].Count {
			return related[i].Count > related[j].Count
		}
		return related[i].Name < related[j].Name
	})
	if len(related) > 12 {
		related = related[:12]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tag":             tagName,
		"sort":            sortMode,
		"posts":           s.postViewsFor(matched, viewerID),
		"count":           len(matched),
		"total":           total,
		"protocol_counts": protocolCounts,
		"related_tags":    related,
	})
}
