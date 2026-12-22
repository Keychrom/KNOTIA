package store

import "github.com/knotia-project/knotia/server/model"

// SetActorKey stores the ActivityPub key pair for an account.
func (m *Memory) SetActorKey(accountID string, key model.ActorKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[accountID]; !ok {
		return ErrNotFound
	}
	m.actorKeys[accountID] = key
	return nil
}

// GetActorKey returns the ActivityPub key pair for an account.
func (m *Memory) GetActorKey(accountID string) (model.ActorKey, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	key, ok := m.actorKeys[accountID]
	if !ok {
		return model.ActorKey{}, ErrNotFound
	}
	return key, nil
}

// RemoveFollow deletes a follow edge between followerID and followeeID.
// It reports whether an edge was removed.
func (m *Memory) RemoveFollow(followerID, followeeID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	removed := false
	for id, f := range m.follows {
		if f.Follower.ID == followerID && f.Followee.ID == followeeID {
			delete(m.follows, id)
			removed = true
		}
	}
	if removed {
		kept := m.followOrder[:0]
		for _, id := range m.followOrder {
			if _, ok := m.follows[id]; ok {
				kept = append(kept, id)
			}
		}
		m.followOrder = kept
	}
	return removed
}
