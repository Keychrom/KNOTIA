package store

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

const maxKnownClientsPerAccount = 50

// loginClientKey derives a stable fingerprint for an IP + User-Agent pair.
func loginClientKey(ip, ua string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(ip) + "\n" + strings.TrimSpace(ua)))
	return hex.EncodeToString(sum[:])
}

func normalizeClientIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if len(ip) > 64 {
		ip = ip[:64]
	}
	return ip
}

func normalizeClientUA(raw string) string {
	ua := strings.TrimSpace(raw)
	if len(ua) > 300 {
		ua = ua[:300]
	}
	return ua
}

// RecordLoginClient records a login fingerprint for accountID and reports
// whether it was seen for the first time (new device). The remembered client
// carries an existing Trusted flag that callers can copy onto new sessions.
func (m *Memory) RecordLoginClient(accountID, ip, ua string, now time.Time) (model.KnownClient, bool) {
	ip = normalizeClientIP(ip)
	ua = normalizeClientUA(ua)
	key := loginClientKey(ip, ua)
	now = now.UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.knownClients == nil {
		m.knownClients = make(map[string]map[string]*model.KnownClient)
	}
	clients := m.knownClients[accountID]
	if clients == nil {
		clients = make(map[string]*model.KnownClient)
		m.knownClients[accountID] = clients
	}
	if existing, ok := clients[key]; ok && existing != nil {
		existing.IP = ip
		existing.UserAgent = ua
		existing.LastSeenAt = now
		existing.LoginCount++
		cp := *existing
		return cp, false
	}
	if len(clients) >= maxKnownClientsPerAccount {
		oldestKey := ""
		var oldestTime time.Time
		for k, c := range clients {
			if c == nil {
				oldestKey = k
				break
			}
			if oldestKey == "" || c.LastSeenAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = c.LastSeenAt
			}
		}
		if oldestKey != "" {
			delete(clients, oldestKey)
		}
	}
	client := &model.KnownClient{
		AccountID:   accountID,
		Key:         key,
		IP:          ip,
		UserAgent:   ua,
		FirstSeenAt: now,
		LastSeenAt:  now,
		LoginCount:  1,
	}
	clients[key] = client
	cp := *client
	return cp, true
}

// ListKnownClients returns remembered login clients for accountID, newest
// seen first.
func (m *Memory) ListKnownClients(accountID string) []model.KnownClient {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.KnownClient, 0, len(m.knownClients[accountID]))
	for _, c := range m.knownClients[accountID] {
		if c != nil {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeenAt.Equal(out[j].LastSeenAt) {
			return out[i].LastSeenAt.After(out[j].LastSeenAt)
		}
		return out[i].Key < out[j].Key
	})
	return out
}
