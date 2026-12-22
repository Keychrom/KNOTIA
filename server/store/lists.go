package store

import (
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

const maxListMembers = 500

// CreateList stores a new user list.
func (m *Memory) CreateList(l *model.UserList) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.lists[l.ID]; exists {
		return ErrConflict
	}
	cp := *l
	m.lists[cp.ID] = &cp
	m.listOrder = append(m.listOrder, cp.ID)
	return nil
}

// GetList returns a list by ID.
func (m *Memory) GetList(id string) (*model.UserList, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.lists[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *l
	return &cp, nil
}

// SaveList replaces an existing list.
func (m *Memory) SaveList(l *model.UserList) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.lists[l.ID]; !ok {
		return ErrNotFound
	}
	cp := *l
	m.lists[cp.ID] = &cp
	return nil
}

// ListLists returns an account's lists, most recently updated first.
func (m *Memory) ListLists(accountID string) []model.UserList {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.UserList, 0)
	for _, id := range m.listOrder {
		l := m.lists[id]
		if l != nil && l.AccountID == accountID {
			out = append(out, *l)
		}
	}
	// Sort by UpdatedAt descending using a simple insertion sort (lists are
	// small and order stability keeps equal timestamps deterministic).
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].UpdatedAt.After(out[j-1].UpdatedAt); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// DeleteList removes a list and all its members.
func (m *Memory) DeleteList(accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.lists[id]
	if !ok || l.AccountID != accountID {
		return ErrNotFound
	}
	delete(m.lists, id)
	delete(m.listMembers, id)
	for i, existing := range m.listOrder {
		if existing == id {
			m.listOrder = append(m.listOrder[:i], m.listOrder[i+1:]...)
			break
		}
	}
	return nil
}

func normalizeActorKey(a model.Author) string {
	if a.Protocol != "" && a.ID != "" {
		return strings.ToLower(string(a.Protocol)) + "|" + strings.ToLower(strings.TrimSpace(a.ID))
	}
	if a.Handle != "" {
		return strings.ToLower(a.Handle)
	}
	return strings.ToLower(strings.TrimSpace(a.ID))
}

func authorMatchesMember(member, author model.Author) bool {
	if member.Protocol != "" && author.Protocol != "" && member.Protocol != author.Protocol {
		return false
	}
	if member.ID != "" && author.ID != "" && strings.EqualFold(member.ID, author.ID) {
		return true
	}
	if member.Handle != "" && author.Handle != "" && strings.EqualFold(member.Handle, author.Handle) {
		return true
	}
	if member.LocalAccountID != "" && author.LocalAccountID != "" && member.LocalAccountID == author.LocalAccountID {
		return true
	}
	return false
}

// AddListMember adds an actor to a list, rejecting duplicates and oversized
// lists.
func (m *Memory) AddListMember(member *model.ListMember) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list, ok := m.lists[member.ListID]
	if !ok {
		return false, ErrNotFound
	}
	for _, existing := range m.listMembers[member.ListID] {
		if existing != nil && authorMatchesMember(existing.Author, member.Author) {
			return false, nil
		}
	}
	if len(m.listMembers[member.ListID]) >= maxListMembers {
		return false, ErrConflict
	}
	cp := *member
	m.listMembers[member.ListID] = append(m.listMembers[member.ListID], &cp)
	list.UpdatedAt = member.CreatedAt
	return true, nil
}

// ListListMembers returns a list's members in the order they were added.
func (m *Memory) ListListMembers(listID string) []model.ListMember {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.ListMember, 0, len(m.listMembers[listID]))
	for _, member := range m.listMembers[listID] {
		if member != nil {
			out = append(out, *member)
		}
	}
	return out
}

// RemoveListMember removes a member from a list owned by accountID.
func (m *Memory) RemoveListMember(accountID, listID, memberID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	list, ok := m.lists[listID]
	if !ok || list.AccountID != accountID {
		return ErrNotFound
	}
	members := m.listMembers[listID]
	for i, member := range members {
		if member != nil && member.ID == memberID {
			m.listMembers[listID] = append(members[:i], members[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

// ListMemberAuthorMatch reports whether a list has a member matching author
// (used for "is this author in the list" lookups).
func (m *Memory) FindListMember(listID string, author model.Author) *model.ListMember {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, member := range m.listMembers[listID] {
		if member != nil && authorMatchesMember(member.Author, author) {
			cp := *member
			return &cp
		}
	}
	return nil
}

// MemberAuthorKeys returns the actor keys of a member snapshot for filtering
// posts in list timelines.
func MemberAuthorKeys(a model.Author) []string {
	keys := make([]string, 0, 4)
	add := func(protocol model.Protocol, value string) {
		value = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "@"))
		if value == "" {
			return
		}
		p := protocol
		if p == "" {
			p = model.ProtocolKnotia
		}
		keys = append(keys, strings.ToLower(string(p))+"|"+value)
	}
	add(a.Protocol, a.ID)
	add(a.Protocol, a.Handle)
	if a.LocalAccountID != "" {
		add(model.ProtocolKnotia, a.LocalAccountID)
	}
	return keys
}

// NormalizeAuthorKey is exported for API helpers that compare list members.
func NormalizeAuthorKey(a model.Author) string {
	return normalizeActorKey(a)
}
