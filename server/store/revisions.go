package store

import "github.com/knotia-project/knotia/server/model"

// AddPostRevision appends a previous-version snapshot for an existing post.
func (m *Memory) AddPostRevision(rev *model.PostRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.posts[rev.PostID]; !ok {
		return ErrNotFound
	}
	cp := model.ClonePostRevision(rev)
	m.postRevisions[rev.PostID] = append(m.postRevisions[rev.PostID], &cp)
	return nil
}

// ListPostRevisions returns an account-visible post's edit history, newest
// first.
func (m *Memory) ListPostRevisions(postID string) []model.PostRevision {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.postRevisions[postID]
	out := make([]model.PostRevision, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		if list[i] != nil {
			out = append(out, model.ClonePostRevision(list[i]))
		}
	}
	return out
}
