package store

import (
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func followAccountID(f *model.Follow) string {
	if f.Followee.LocalAccountID != "" {
		return f.Followee.LocalAccountID
	}
	return f.Followee.ID
}

// ListFollowChanges returns followers collection changes for accountID after
// since, in the order they were recorded.
func (m *Memory) ListFollowChanges(accountID string, since time.Time) []model.FollowChange {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.FollowChange, 0)
	for _, change := range m.followChanges {
		if change.AccountID != accountID {
			continue
		}
		if !since.IsZero() && !change.At.After(since) {
			continue
		}
		out = append(out, change)
	}
	return out
}
