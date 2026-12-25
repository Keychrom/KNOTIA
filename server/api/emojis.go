package api

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	maxCustomEmojiShortcodeRunes = 32
	maxCustomEmojiCategoryRunes  = 40
	maxCustomEmojiURLRunes       = 2048
)

var customEmojiShortcodePattern = regexp.MustCompile(`^[a-z0-9_+-]{1,32}$`)

func normalizeCustomEmojiShortcode(raw string) string {
	code := strings.ToLower(strings.TrimSpace(raw))
	code = strings.TrimPrefix(code, ":")
	code = strings.TrimSuffix(code, ":")
	return code
}

func looksLikeCustomEmojiToken(raw string) bool {
	if len(raw) < 3 || !strings.HasPrefix(raw, ":") || !strings.HasSuffix(raw, ":") {
		return false
	}
	return customEmojiShortcodePattern.MatchString(strings.ToLower(raw[1 : len(raw)-1]))
}

func validateCustomEmojiShortcode(raw string) (string, error) {
	code := normalizeCustomEmojiShortcode(raw)
	if code == "" {
		return "", newInvalidInput("shortcode is required")
	}
	if !customEmojiShortcodePattern.MatchString(code) {
		return "", newInvalidInput("shortcode must be 1-32 lowercase letters, numbers, _ + or -")
	}
	return code, nil
}

func (s *Server) validateCustomEmojiURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", newInvalidInput("url is required")
	}
	if utf8.RuneCountInString(raw) > maxCustomEmojiURLRunes {
		return "", newInvalidInput(fmt.Sprintf("url is too long (max %d characters)", maxCustomEmojiURLRunes))
	}
	if strings.HasPrefix(raw, "/media/") {
		id := strings.TrimPrefix(raw, "/media/")
		if id == "" || strings.ContainsAny(id, "/\\?#") {
			return "", newInvalidInput("url is not a valid media URL")
		}
		if _, err := s.store.GetMedia(id); err != nil {
			return "", newInvalidInput("url refers to unknown media")
		}
		return raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", newInvalidInput("url must be an http(s) URL or an uploaded /media/ URL")
	}
	if u.Fragment != "" {
		return "", newInvalidInput("url must not include a fragment")
	}
	return raw, nil
}

func validateCustomEmojiCategory(raw string) (string, error) {
	cat := strings.TrimSpace(raw)
	if utf8.RuneCountInString(cat) > maxCustomEmojiCategoryRunes {
		return "", newInvalidInput(fmt.Sprintf("category is too long (max %d characters)", maxCustomEmojiCategoryRunes))
	}
	return cat, nil
}

type customEmojiView struct {
	Shortcode string    `json:"shortcode"`
	URL       string    `json:"url"`
	Category  string    `json:"category,omitempty"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func customEmojiToView(e model.CustomEmoji) customEmojiView {
	return customEmojiView{
		Shortcode: e.Shortcode, URL: e.URL, Category: e.Category,
		Enabled: e.Enabled, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

type publicEmojiView struct {
	Shortcode string `json:"shortcode"`
	URL       string `json:"url"`
	Category  string `json:"category,omitempty"`
}

// handleListCustomEmojis serves GET /api/v1/emojis with enabled catalog
// entries sorted by category and shortcode.
func (s *Server) handleListCustomEmojis(w http.ResponseWriter, r *http.Request) {
	items := s.store.ListCustomEmojis(false)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Category != items[j].Category {
			if items[i].Category == "" {
				return false
			}
			if items[j].Category == "" {
				return true
			}
			return items[i].Category < items[j].Category
		}
		return items[i].Shortcode < items[j].Shortcode
	})
	views := make([]publicEmojiView, 0, len(items))
	for _, e := range items {
		views = append(views, publicEmojiView{Shortcode: e.Shortcode, URL: e.URL, Category: e.Category})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"emojis": views,
		"count":  len(views),
	})
}

func (s *Server) handleAdminListCustomEmojis(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	items := s.store.ListCustomEmojis(true)
	views := make([]customEmojiView, 0, len(items))
	categorySet := map[string]bool{}
	enabled := 0
	for _, e := range items {
		views = append(views, customEmojiToView(e))
		if e.Enabled {
			enabled++
		}
		if e.Category != "" {
			categorySet[e.Category] = true
		}
	}
	categories := make([]string, 0, len(categorySet))
	for cat := range categorySet {
		categories = append(categories, cat)
	}
	sort.Strings(categories)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"emojis":     views,
		"count":      len(views),
		"enabled":    enabled,
		"categories": categories,
		"limit":      store.MaxCustomEmojis,
	})
}

func (s *Server) handleAdminCreateCustomEmoji(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Shortcode string `json:"shortcode"`
		URL       string `json:"url"`
		Category  string `json:"category"`
		Enabled   *bool  `json:"enabled"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	code, err := validateCustomEmojiShortcode(req.Shortcode)
	if err != nil {
		s.writeError(w, err)
		return
	}
	targetURL, err := s.validateCustomEmojiURL(req.URL)
	if err != nil {
		s.writeError(w, err)
		return
	}
	category, err := validateCustomEmojiCategory(req.Category)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if len(s.store.ListCustomEmojis(true)) >= store.MaxCustomEmojis {
		s.writeError(w, newInvalidInput(fmt.Sprintf("too many custom emojis (max %d)", store.MaxCustomEmojis)))
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	now := s.clock().UTC()
	emoji := &model.CustomEmoji{
		Shortcode: code,
		URL:       targetURL,
		Category:  category,
		Enabled:   enabled,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.CreateCustomEmoji(emoji); err != nil {
		if err == store.ErrConflict {
			s.writeError(w, newAPIError(http.StatusConflict, "conflict", "custom emoji shortcode already exists"))
			return
		}
		s.writeError(w, err)
		return
	}
	s.audit(current, "emojis.create", "custom_emoji", code, targetURL)
	s.hub.publish("refresh", map[string]any{"topic": "emojis"})
	writeJSON(w, http.StatusCreated, map[string]any{"emoji": customEmojiToView(*emoji)})
}

func (s *Server) handleAdminUpdateCustomEmoji(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	code := normalizeCustomEmojiShortcode(r.PathValue("shortcode"))
	existing, err := s.store.GetCustomEmoji(code)
	if err != nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	var req struct {
		URL      *string `json:"url"`
		Category *string `json:"category"`
		Enabled  *bool   `json:"enabled"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	updated := *existing
	updated.UpdatedAt = s.clock().UTC()
	if req.URL != nil {
		targetURL, uerr := s.validateCustomEmojiURL(*req.URL)
		if uerr != nil {
			s.writeError(w, uerr)
			return
		}
		updated.URL = targetURL
	}
	if req.Category != nil {
		category, cerr := validateCustomEmojiCategory(*req.Category)
		if cerr != nil {
			s.writeError(w, cerr)
			return
		}
		updated.Category = category
	}
	if req.Enabled != nil {
		updated.Enabled = *req.Enabled
	}
	if err := s.store.UpdateCustomEmoji(&updated); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "emojis.update", "custom_emoji", code, updated.URL)
	s.hub.publish("refresh", map[string]any{"topic": "emojis"})
	writeJSON(w, http.StatusOK, map[string]any{"emoji": customEmojiToView(updated)})
}

func (s *Server) handleAdminDeleteCustomEmoji(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	code := normalizeCustomEmojiShortcode(r.PathValue("shortcode"))
	existing, err := s.store.GetCustomEmoji(code)
	if err != nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	if err := s.store.DeleteCustomEmoji(code); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "emojis.delete", "custom_emoji", code, existing.URL)
	s.hub.publish("refresh", map[string]any{"topic": "emojis"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) registerEmojiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/emojis", s.handleListCustomEmojis)
	mux.HandleFunc("GET /api/v1/admin/emojis", s.handleAdminListCustomEmojis)
	mux.HandleFunc("POST /api/v1/admin/emojis", s.handleAdminCreateCustomEmoji)
	mux.HandleFunc("PATCH /api/v1/admin/emojis/{shortcode}", s.handleAdminUpdateCustomEmoji)
	mux.HandleFunc("DELETE /api/v1/admin/emojis/{shortcode}", s.handleAdminDeleteCustomEmoji)
}
