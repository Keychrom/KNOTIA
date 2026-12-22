package store

import (
	"time"

	"github.com/knotia-project/knotia/server/model"
)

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

// RemoveFollow deletes a follow edge between followerID and followeeID using
// the current time for the change log. It reports whether an edge was removed.
func (m *Memory) RemoveFollow(followerID, followeeID string) bool {
	return m.RemoveFollowAt(followerID, followeeID, time.Now().UTC())
}

// RemoveFollowAt deletes a follow edge and records a removal in the followers
// change log at time at.
func (m *Memory) RemoveFollowAt(followerID, followeeID string, at time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	removed := false
	for id, f := range m.follows {
		if f.Follower.ID == followerID && f.Followee.ID == followeeID {
			delete(m.follows, id)
			m.followChanges = append(m.followChanges, model.FollowChange{
				AccountID:  followAccountID(f),
				FollowerID: followerID,
				Removed:    true,
				At:         at,
			})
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
