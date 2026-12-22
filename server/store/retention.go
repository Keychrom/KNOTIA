package store

import (
	"sort"

	"github.com/knotia-project/knotia/server/model"
)

// PruneProtocolPosts removes the oldest cached posts of a remote protocol so
// that at most keep posts remain. Local KNOTIA posts are never pruned. It
// returns the number of removed posts.
func (m *Memory) PruneProtocolPosts(protocol model.Protocol, keep int) int {
	if protocol == model.ProtocolKnotia || keep < 0 {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	ids := make([]string, 0)
	for id, p := range m.posts {
		if p != nil && p.Source.Protocol == protocol {
			ids = append(ids, id)
		}
	}
	if len(ids) <= keep {
		return 0
	}
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := m.posts[ids[i]], m.posts[ids[j]]
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return ids[i] < ids[j]
	})
	remove := make(map[string]bool, len(ids)-keep)
	for _, id := range ids[:len(ids)-keep] {
		remove[id] = true
		delete(m.posts, id)
		delete(m.postRevisions, id)
	}

	if len(remove) > 0 {
		order := m.postOrder[:0]
		for _, id := range m.postOrder {
			if !remove[id] {
				order = append(order, id)
			}
		}
		m.postOrder = order

		rOrder := m.reactionOrder[:0]
		for _, id := range m.reactionOrder {
			if r := m.reactions[id]; r != nil && remove[r.PostID] {
				delete(m.reactions, id)
				continue
			}
			rOrder = append(rOrder, id)
		}
		m.reactionOrder = rOrder

		nOrder := m.notifOrder[:0]
		for _, id := range m.notifOrder {
			if n := m.notifications[id]; n != nil && remove[n.PostID] {
				delete(m.notifications, id)
				continue
			}
			nOrder = append(nOrder, id)
		}
		m.notifOrder = nOrder

		bOrder := m.bookmarkOrder[:0]
		for _, id := range m.bookmarkOrder {
			if b := m.bookmarks[id]; b != nil && remove[b.PostID] {
				delete(m.bookmarks, id)
				continue
			}
			bOrder = append(bOrder, id)
		}
		m.bookmarkOrder = bOrder

		for key, ballot := range m.pollBallots {
			if ballot != nil && remove[ballot.PostID] {
				delete(m.pollBallots, key)
			}
		}
	}
	return len(remove)
}
