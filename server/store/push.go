package store

import (
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// MaxPushSubscriptionsPerAccount caps browser push subscriptions per account.
const MaxPushSubscriptionsPerAccount = 20

func clonePushSubscription(s *model.PushSubscription) model.PushSubscription {
	cp := *s
	if s.LastUsedAt != nil {
		t := *s.LastUsedAt
		cp.LastUsedAt = &t
	}
	return cp
}

func clonePushPreference(p *model.PushPreference) model.PushPreference {
	cp := model.PushPreference{AccountID: p.AccountID, UpdatedAt: p.UpdatedAt}
	if p.Types != nil {
		cp.Types = make(map[string]bool, len(p.Types))
		for k, v := range p.Types {
			cp.Types[k] = v
		}
	}
	return cp
}

// SetNotificationHook registers a callback invoked after every notification
// is stored. The callback runs outside the store lock and may read from the
// store. It is used for Web Push delivery.
func (m *Memory) SetNotificationHook(fn func(model.Notification)) {
	m.mu.Lock()
	m.notifHook = fn
	m.mu.Unlock()
}

// UpsertPushSubscription registers a browser push subscription. Existing
// subscriptions with the same account and endpoint are updated in place; new
// subscriptions are capped at MaxPushSubscriptionsPerAccount (ErrConflict).
func (m *Memory) UpsertPushSubscription(sub *model.PushSubscription) (*model.PushSubscription, error) {
	if sub == nil || sub.AccountID == "" || sub.Endpoint == "" {
		return nil, ErrForbidden
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pushSubs == nil {
		m.pushSubs = make(map[string]*model.PushSubscription)
	}
	for _, id := range m.pushSubOrder {
		existing := m.pushSubs[id]
		if existing != nil && existing.AccountID == sub.AccountID && existing.Endpoint == sub.Endpoint {
			existing.P256DH = sub.P256DH
			existing.Auth = sub.Auth
			if sub.UserAgent != "" {
				existing.UserAgent = sub.UserAgent
			}
			existing.FailureCount = 0
			cp := clonePushSubscription(existing)
			return &cp, nil
		}
	}
	count := 0
	for _, existing := range m.pushSubs {
		if existing != nil && existing.AccountID == sub.AccountID {
			count++
		}
	}
	if count >= MaxPushSubscriptionsPerAccount {
		return nil, ErrConflict
	}
	cp := *sub
	if cp.ID == "" {
		cp.ID = model.NewID("pushsub")
	}
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now().UTC()
	}
	if cp.LastUsedAt != nil {
		t := *cp.LastUsedAt
		cp.LastUsedAt = &t
	}
	m.pushSubs[cp.ID] = &cp
	m.pushSubOrder = append(m.pushSubOrder, cp.ID)
	out := clonePushSubscription(&cp)
	return &out, nil
}

// ListPushSubscriptions returns an account's push subscriptions, newest first.
func (m *Memory) ListPushSubscriptions(accountID string) []model.PushSubscription {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.PushSubscription, 0)
	for i := len(m.pushSubOrder) - 1; i >= 0; i-- {
		sub := m.pushSubs[m.pushSubOrder[i]]
		if sub != nil && sub.AccountID == accountID {
			out = append(out, clonePushSubscription(sub))
		}
	}
	return out
}

// DeletePushSubscription removes one of accountID's subscriptions by ID.
func (m *Memory) DeletePushSubscription(accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	sub, ok := m.pushSubs[id]
	if !ok || sub == nil || sub.AccountID != accountID {
		return ErrNotFound
	}
	delete(m.pushSubs, id)
	for i, existing := range m.pushSubOrder {
		if existing == id {
			m.pushSubOrder = append(m.pushSubOrder[:i], m.pushSubOrder[i+1:]...)
			break
		}
	}
	return nil
}

// DeletePushSubscriptionByID removes a subscription without an ownership
// check (used when a push service reports the endpoint as gone).
func (m *Memory) DeletePushSubscriptionByID(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.pushSubs[id]; !ok {
		return
	}
	delete(m.pushSubs, id)
	for i, existing := range m.pushSubOrder {
		if existing == id {
			m.pushSubOrder = append(m.pushSubOrder[:i], m.pushSubOrder[i+1:]...)
			break
		}
	}
}

// RecordPushResult updates delivery metadata for a subscription.
func (m *Memory) RecordPushResult(id string, at time.Time, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sub := m.pushSubs[id]
	if sub == nil {
		return
	}
	if ok {
		t := at.UTC()
		sub.LastUsedAt = &t
		sub.FailureCount = 0
		return
	}
	sub.FailureCount++
}

// GetPushPreferences returns the stored Web Push preferences for an account.
func (m *Memory) GetPushPreferences(accountID string) model.PushPreference {
	m.mu.RLock()
	defer m.mu.RUnlock()
	pref := m.pushPrefs[accountID]
	if pref == nil {
		return model.PushPreference{AccountID: accountID}
	}
	return clonePushPreference(pref)
}

// SetPushPreferences replaces the stored Web Push preferences for an account.
func (m *Memory) SetPushPreferences(accountID string, types map[string]bool, at time.Time) model.PushPreference {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pushPrefs == nil {
		m.pushPrefs = make(map[string]*model.PushPreference)
	}
	cp := model.PushPreference{AccountID: accountID, UpdatedAt: at.UTC()}
	if len(types) > 0 {
		cp.Types = make(map[string]bool, len(types))
		for k, v := range types {
			cp.Types[k] = v
		}
	}
	m.pushPrefs[accountID] = &cp
	return clonePushPreference(&cp)
}

// GetWebPushKeys returns the persisted VAPID key pair (empty when not yet
// generated).
func (m *Memory) GetWebPushKeys() (publicKey, privateKey string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.webPushVAPIDPublicKey, m.webPushVAPIDPrivateKey
}

// SetWebPushKeys stores the VAPID key pair in the state snapshot.
func (m *Memory) SetWebPushKeys(publicKey, privateKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.webPushVAPIDPublicKey = publicKey
	m.webPushVAPIDPrivateKey = privateKey
}
