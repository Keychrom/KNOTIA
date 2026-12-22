package store

import (
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// SetAccountMoved marks an account as migrated to a successor and records the
// redirect target. It returns the updated account.
func (m *Memory) SetAccountMoved(accountID, targetAccountID, targetHandle, targetActorURL string, at time.Time) (*model.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return nil, ErrNotFound
	}
	t := at.UTC()
	account.MovedToHandle = strings.TrimSpace(targetHandle)
	account.MovedToAccountID = strings.TrimSpace(targetAccountID)
	account.MovedToActorURL = strings.TrimSpace(targetActorURL)
	account.MovedAt = &t
	cp := *account
	return &cp, nil
}

// AddAccountAlias adds an ActivityPub alsoKnownAs alias to a local account.
func (m *Memory) AddAccountAlias(accountID, alias string) (*model.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return nil, ErrNotFound
	}
	alias = strings.TrimSpace(alias)
	if alias != "" {
		exists := false
		for _, a := range account.AlsoKnownAs {
			if a == alias {
				exists = true
				break
			}
		}
		if !exists {
			account.AlsoKnownAs = append(account.AlsoKnownAs, alias)
		}
	}
	cp := *account
	cp.AlsoKnownAs = append([]string(nil), account.AlsoKnownAs...)
	return &cp, nil
}

// RedirectFollowee moves every follow edge targeting oldFolloweeID to target.
// Duplicate edges (the follower already follows target) are collapsed to the
// existing target edge. Followers collection changes are recorded for local
// followees. It returns the number of edges redirected or collapsed.
func (m *Memory) RedirectFollowee(oldFolloweeID string, target model.Author, at time.Time) int {
	if oldFolloweeID == "" || target.ID == "" || oldFolloweeID == target.ID {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := 0
	remove := make(map[string]bool)
	for _, id := range m.followOrder {
		f := m.follows[id]
		if f == nil || f.Followee.ID != oldFolloweeID {
			continue
		}
		duplicate := false
		for otherID, other := range m.follows {
			if otherID == id || other == nil {
				continue
			}
			if other.Follower.ID == f.Follower.ID && other.Followee.ID == target.ID {
				duplicate = true
				break
			}
		}
		m.followChanges = append(m.followChanges, model.FollowChange{
			AccountID: followAccountID(f), FollowerID: f.Follower.ID, Removed: true, At: at,
		})
		if duplicate {
			delete(m.follows, id)
			remove[id] = true
			changed++
			continue
		}
		f.Followee = target
		if target.Protocol != "" {
			f.Protocol = target.Protocol
		}
		m.followChanges = append(m.followChanges, model.FollowChange{
			AccountID: followAccountID(f), FollowerID: f.Follower.ID, At: at,
		})
		changed++
	}
	if len(remove) > 0 {
		kept := m.followOrder[:0]
		for _, id := range m.followOrder {
			if !remove[id] {
				kept = append(kept, id)
			}
		}
		m.followOrder = kept
	}
	return changed
}
