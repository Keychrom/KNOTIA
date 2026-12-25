package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

const (
	maxTrackedLoginAttempts            = 300
	defaultLoginIPFailureLimit         = 30
	defaultLoginIPFailureWindowMinutes = 15
)

// loginAttemptTracker keeps recent login outcomes and per-IP failure
// timestamps in memory for brute-force protection and admin visibility.
type loginAttemptTracker struct {
	mu       sync.Mutex
	max      int
	attempts []model.LoginAttempt
	failures map[string][]time.Time
}

func newLoginAttemptTracker() *loginAttemptTracker {
	return &loginAttemptTracker{
		max:      maxTrackedLoginAttempts,
		failures: make(map[string][]time.Time),
	}
}

// Record appends a login attempt, retaining the newest max entries.
func (t *loginAttemptTracker) Record(attempt model.LoginAttempt) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.attempts = append(t.attempts, attempt)
	if len(t.attempts) > t.max {
		kept := make([]model.LoginAttempt, t.max)
		copy(kept, t.attempts[len(t.attempts)-t.max:])
		t.attempts = kept
	}
}

// AddFailure appends a failure timestamp for ip, pruning entries older than
// 24 hours to keep memory bounded.
func (t *loginAttemptTracker) AddFailure(ip string, now time.Time) {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	cutoff := now.Add(-24 * time.Hour)
	list := t.failures[ip]
	kept := make([]time.Time, 0, len(list)+1)
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	t.failures[ip] = kept
}

// pruneLocked removes timestamps outside window. Caller must hold t.mu.
func (t *loginAttemptTracker) pruneLocked(ip string, window time.Duration, now time.Time) []time.Time {
	cutoff := now.Add(-window)
	list := t.failures[ip]
	kept := make([]time.Time, 0, len(list))
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(t.failures, ip)
	} else {
		t.failures[ip] = kept
	}
	return kept
}

func retrySecondsUntil(oldest, now time.Time, window time.Duration) int {
	wait := oldest.Add(window).Sub(now)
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

// RetryAfter returns seconds until ip may try logging in again, or 0 when it
// is not currently blocked.
func (t *loginAttemptTracker) RetryAfter(ip string, limit int, window time.Duration, now time.Time) int {
	ip = strings.TrimSpace(ip)
	if ip == "" || limit <= 0 || window <= 0 {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	kept := t.pruneLocked(ip, window, now)
	if len(kept) < limit {
		return 0
	}
	return retrySecondsUntil(kept[0], now, window)
}

func (t *loginAttemptTracker) ClearFailures(ip string) {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.failures, ip)
}

func (t *loginAttemptTracker) Clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.attempts = nil
	t.failures = make(map[string][]time.Time)
}

// Snapshot returns recent attempts (newest first), the retained failure count
// and currently locked IPs according to the supplied limit/window.
func (t *loginAttemptTracker) Snapshot(limit int, failedOnly bool, ipFilter string, ipLimit int, window time.Duration, now time.Time) ([]model.LoginAttempt, int, []model.LockedIP) {
	t.mu.Lock()
	defer t.mu.Unlock()
	filter := strings.ToLower(strings.TrimSpace(ipFilter))
	out := make([]model.LoginAttempt, 0, limit)
	failedCount := 0
	for i := len(t.attempts) - 1; i >= 0; i-- {
		attempt := t.attempts[i]
		if filter != "" && !strings.Contains(strings.ToLower(attempt.IP), filter) {
			continue
		}
		if !attempt.Success {
			failedCount++
		}
		if failedOnly && attempt.Success {
			continue
		}
		if len(out) < limit {
			out = append(out, attempt)
		}
	}
	locked := make([]model.LockedIP, 0)
	for ip := range t.failures {
		if filter != "" && !strings.Contains(strings.ToLower(ip), filter) {
			continue
		}
		kept := t.pruneLocked(ip, window, now)
		if ipLimit > 0 && window > 0 && len(kept) >= ipLimit {
			locked = append(locked, model.LockedIP{
				IP:                ip,
				Failures:          len(kept),
				RetryAfterSeconds: retrySecondsUntil(kept[0], now, window),
			})
		}
	}
	sort.Slice(locked, func(i, j int) bool {
		if locked[i].Failures != locked[j].Failures {
			return locked[i].Failures > locked[j].Failures
		}
		return locked[i].IP < locked[j].IP
	})
	if len(locked) > 20 {
		locked = locked[:20]
	}
	return out, failedCount, locked
}

func (s *Server) loginIPFailureSettings() (int, time.Duration) {
	limit := s.effectiveSettingInt("login_ip_failure_limit", defaultLoginIPFailureLimit)
	windowMin := s.effectiveSettingInt("login_ip_failure_window_minutes", defaultLoginIPFailureWindowMinutes)
	if limit <= 0 || windowMin <= 0 {
		return 0, 0
	}
	return limit, time.Duration(windowMin) * time.Minute
}

func (s *Server) recordLoginAttempt(r *http.Request, username string, success bool, reason string, now time.Time) {
	if s.loginAttempts == nil {
		return
	}
	ua := strings.TrimSpace(r.UserAgent())
	if len(ua) > 300 {
		ua = ua[:300]
	}
	s.loginAttempts.Record(model.LoginAttempt{
		ID:        model.NewID("login"),
		IP:        clientIP(r),
		Username:  username,
		Success:   success,
		Reason:    reason,
		UserAgent: ua,
		CreatedAt: now.UTC(),
	})
}

func (s *Server) recordLoginFailure(r *http.Request, username, reason string, now time.Time) {
	if s.loginAttempts != nil {
		s.loginAttempts.AddFailure(clientIP(r), now.UTC())
	}
	s.recordLoginAttempt(r, username, false, reason, now)
}

func (s *Server) clearLoginFailures(r *http.Request) {
	if s.loginAttempts != nil {
		s.loginAttempts.ClearFailures(clientIP(r))
	}
}

// enforceLoginIPLimit blocks an IP that has accumulated too many failed login
// attempts within the configured window.
func (s *Server) enforceLoginIPLimit(w http.ResponseWriter, r *http.Request, now time.Time) bool {
	if s.loginAttempts == nil {
		return true
	}
	limit, window := s.loginIPFailureSettings()
	if limit <= 0 || window <= 0 {
		return true
	}
	if retry := s.loginAttempts.RetryAfter(clientIP(r), limit, window, now); retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many failed login attempts from this IP; try again later"))
		return false
	}
	return true
}

func (s *Server) handleAdminLoginAttempts(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	limit := queryInt(r, "limit", 100, 1, maxTrackedLoginAttempts)
	failedOnlyRaw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("failed_only")))
	failedOnly := failedOnlyRaw == "1" || failedOnlyRaw == "true"
	ipFilter := strings.TrimSpace(r.URL.Query().Get("ip"))
	ipLimit, window := s.loginIPFailureSettings()
	windowMin := 0
	if window > 0 {
		windowMin = int(window / time.Minute)
	}
	attempts := []model.LoginAttempt{}
	failedCount := 0
	locked := []model.LockedIP{}
	if s.loginAttempts != nil {
		attempts, failedCount, locked = s.loginAttempts.Snapshot(limit, failedOnly, ipFilter, ipLimit, window, s.clock().UTC())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"attempts":     attempts,
		"count":        len(attempts),
		"failed_count": failedCount,
		"locked_ips":   locked,
		"settings": map[string]any{
			"ip_failure_limit": ipLimit,
			"window_minutes":   windowMin,
		},
	})
}

func (s *Server) handleAdminClearLoginAttempts(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.loginAttempts != nil {
		s.loginAttempts.Clear()
	}
	s.audit(current, "login_attempts.clear", "system", "", "")
	w.WriteHeader(http.StatusNoContent)
}
