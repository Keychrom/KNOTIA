package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

const (
	defaultPostRateLimitPerHour      = 60
	defaultDuplicatePostWindowMin    = 10
	defaultNewAccountLinkDays        = 0
	maxPostRateLimitPerHour          = 10000
	maxDuplicatePostWindowMinutes    = 1440
	maxNewAccountLinkRestrictionDays = 365
)

var postLinkPattern = regexp.MustCompile(`(?i)(https?://|www\.)`)

// effectiveSettingInt reads a non-negative integer setting with a fallback.
func (s *Server) effectiveSettingInt(key string, fallback int) int {
	raw := s.effectiveSetting(key)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func normalizePostForDuplicate(content string) string {
	return strings.ToLower(strings.Join(strings.Fields(content), " "))
}

// postRateRetryAfter prunes timestamps outside the one-hour window and returns
// the number of seconds until another post is allowed (0 when under limit).
func (s *Server) postRateRetryAfter(accountID string, limit int, now time.Time) int {
	s.postRateMu.Lock()
	defer s.postRateMu.Unlock()
	if s.postRateTimes == nil {
		s.postRateTimes = make(map[string][]time.Time)
	}
	cutoff := now.Add(-time.Hour)
	existing := s.postRateTimes[accountID]
	kept := make([]time.Time, 0, len(existing))
	for _, t := range existing {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	s.postRateTimes[accountID] = kept
	if len(kept) < limit {
		return 0
	}
	wait := kept[0].Add(time.Hour).Sub(now)
	if wait < time.Second {
		return 1
	}
	secs := int(wait / time.Second)
	if wait%time.Second != 0 {
		secs++
	}
	if secs < 1 {
		secs = 1
	}
	return secs
}

// recordPosting records a successful post or reply for sliding-window rate
// limiting.
func (s *Server) recordPosting(accountID string, now time.Time) {
	s.postRateMu.Lock()
	defer s.postRateMu.Unlock()
	if s.postRateTimes == nil {
		s.postRateTimes = make(map[string][]time.Time)
	}
	cutoff := now.Add(-time.Hour)
	existing := s.postRateTimes[accountID]
	kept := make([]time.Time, 0, len(existing)+1)
	for _, t := range existing {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	kept = append(kept, now)
	s.postRateTimes[accountID] = kept
}

// enforcePostingPolicy applies the instance's spam/abuse protections to a new
// post or reply. It writes the error response and returns false when the
// request is rejected. Admin roles are exempt.
func (s *Server) enforcePostingPolicy(w http.ResponseWriter, current *model.Account, content, contentWarning string) bool {
	if current == nil || model.IsAdminRole(current.Role) {
		return true
	}
	now := s.clock().UTC()

	if limit := s.effectiveSettingInt("post_rate_limit_per_hour", defaultPostRateLimitPerHour); limit > 0 {
		if retryAfter := s.postRateRetryAfter(current.ID, limit, now); retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited",
				fmt.Sprintf("posting rate limit exceeded (max %d per hour)", limit)))
			return false
		}
	}

	if windowMin := s.effectiveSettingInt("duplicate_post_window_minutes", defaultDuplicatePostWindowMin); windowMin > 0 {
		normalized := normalizePostForDuplicate(content)
		if normalized != "" {
			cutoff := now.Add(-time.Duration(windowMin) * time.Minute)
			cwNorm := normalizePostForDuplicate(contentWarning)
			for _, p := range s.store.ListPostsByAuthor(current.ID, 100) {
				if p.CreatedAt.Before(cutoff) {
					break
				}
				if p.Deleted {
					continue
				}
				if normalizePostForDuplicate(p.Content) == normalized &&
					normalizePostForDuplicate(p.ContentWarning) == cwNorm {
					s.writeError(w, newAPIError(http.StatusConflict, "duplicate_post",
						"an identical post was created recently"))
					return false
				}
			}
		}
	}

	if linkDays := s.effectiveSettingInt("new_account_link_days", defaultNewAccountLinkDays); linkDays > 0 &&
		!current.CreatedAt.IsZero() && now.Sub(current.CreatedAt) < time.Duration(linkDays)*24*time.Hour {
		if postLinkPattern.MatchString(content) || postLinkPattern.MatchString(contentWarning) {
			s.writeError(w, newAPIError(http.StatusForbidden, "new_account_link_restricted",
				fmt.Sprintf("accounts younger than %d days cannot post links", linkDays)))
			return false
		}
	}
	return true
}
