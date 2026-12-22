package store

import (
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func directConversationKey(ids []string) string {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	return strings.Join(sorted, "|")
}

// CreateConversation stores a new DM conversation. Direct conversations are
// unique per participant pair; duplicates return ErrConflict.
func (m *Memory) CreateConversation(c *model.Conversation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(c.ParticipantIDs) < 2 {
		return ErrForbidden
	}
	for _, existing := range m.conversations {
		if existing.Kind == model.ConversationKindDirect && c.Kind == model.ConversationKindDirect &&
			directConversationKey(existing.ParticipantIDs) == directConversationKey(c.ParticipantIDs) {
			return ErrConflict
		}
	}
	cp := model.CloneConversation(c)
	m.conversations[cp.ID] = &cp
	m.conversationOrder = append(m.conversationOrder, cp.ID)
	return nil
}

// FindDirectConversation returns the existing direct conversation between two
// accounts.
func (m *Memory) FindDirectConversation(accountA, accountB string) (*model.Conversation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	key := directConversationKey([]string{accountA, accountB})
	for _, id := range m.conversationOrder {
		c := m.conversations[id]
		if c != nil && c.Kind == model.ConversationKindDirect &&
			directConversationKey(c.ParticipantIDs) == key {
			cp := model.CloneConversation(c)
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

// GetConversation returns a conversation by ID.
func (m *Memory) GetConversation(id string) (*model.Conversation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.conversations[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := model.CloneConversation(c)
	return &cp, nil
}

// IsConversationParticipant reports whether accountID is a member of the
// conversation.
func (m *Memory) IsConversationParticipant(convID, accountID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c := m.conversations[convID]
	if c == nil {
		return false
	}
	for _, id := range c.ParticipantIDs {
		if id == accountID {
			return true
		}
	}
	return false
}

// ListConversations returns conversations containing accountID, most recently
// updated first.
func (m *Memory) ListConversations(accountID string) []model.Conversation {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Conversation, 0)
	for _, id := range m.conversationOrder {
		c := m.conversations[id]
		if c == nil {
			continue
		}
		member := false
		for _, pid := range c.ParticipantIDs {
			if pid == accountID {
				member = true
				break
			}
		}
		if member {
			out = append(out, model.CloneConversation(c))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// AddDirectMessage appends a message to a conversation, updates the
// conversation timestamp and marks it read for the sender.
func (m *Memory) AddDirectMessage(msg *model.DirectMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.conversations[msg.ConversationID]
	if !ok {
		return ErrNotFound
	}
	member := false
	for _, pid := range c.ParticipantIDs {
		if pid == msg.SenderID {
			member = true
			break
		}
	}
	if !member {
		return ErrForbidden
	}
	cp := model.CloneDirectMessage(msg)
	m.dmMessages[cp.ConversationID] = append(m.dmMessages[cp.ConversationID], &cp)
	if msg.CreatedAt.After(c.UpdatedAt) {
		c.UpdatedAt = msg.CreatedAt
	}
	m.dmReads[cp.ConversationID+"|"+cp.SenderID] = &model.DMReadState{
		ConversationID:    cp.ConversationID,
		AccountID:         cp.SenderID,
		LastReadMessageID: cp.ID,
		UpdatedAt:         msg.CreatedAt,
	}
	return nil
}

// ListDirectMessages returns messages for a conversation in chronological
// order. The newest limit messages are returned; when beforeID is non-empty,
// only messages older than that message are considered.
func (m *Memory) ListDirectMessages(convID string, limit int, beforeID string) []model.DirectMessage {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.dmMessages[convID]
	end := len(list)
	if beforeID != "" {
		for i, msg := range list {
			if msg.ID == beforeID {
				end = i
				break
			}
		}
	}
	start := 0
	if limit > 0 && end-limit > 0 {
		start = end - limit
	}
	out := make([]model.DirectMessage, 0, end-start)
	for _, msg := range list[start:end] {
		if msg != nil {
			out = append(out, model.CloneDirectMessage(msg))
		}
	}
	return out
}

// LatestDirectMessage returns the newest message in a conversation, if any.
func (m *Memory) LatestDirectMessage(convID string) (*model.DirectMessage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.dmMessages[convID]
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	cp := model.CloneDirectMessage(list[len(list)-1])
	return &cp, nil
}

// DeleteDirectMessage removes a message owned by accountID.
func (m *Memory) DeleteDirectMessage(messageID, accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for convID, list := range m.dmMessages {
		for i, msg := range list {
			if msg == nil || msg.ID != messageID {
				continue
			}
			if msg.SenderID != accountID {
				return ErrForbidden
			}
			m.dmMessages[convID] = append(list[:i], list[i+1:]...)
			// Clear read markers that pointed at the deleted message.
			for _, rs := range m.dmReads {
				if rs.ConversationID == convID && rs.LastReadMessageID == messageID {
					rs.LastReadMessageID = ""
				}
			}
			return nil
		}
	}
	return ErrNotFound
}

// MarkConversationRead records the last message read by accountID.
func (m *Memory) MarkConversationRead(convID, accountID, messageID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.conversations[convID]
	if !ok {
		return ErrNotFound
	}
	member := false
	for _, pid := range c.ParticipantIDs {
		if pid == accountID {
			member = true
			break
		}
	}
	if !member {
		return ErrForbidden
	}
	if messageID == "" {
		if list := m.dmMessages[convID]; len(list) > 0 {
			messageID = list[len(list)-1].ID
		}
	}
	m.dmReads[convID+"|"+accountID] = &model.DMReadState{
		ConversationID:    convID,
		AccountID:         accountID,
		LastReadMessageID: messageID,
		UpdatedAt:         time.Now().UTC(),
	}
	return nil
}

// UnreadDirectMessages counts messages from other participants after the
// account's last read marker.
func (m *Memory) UnreadDirectMessages(convID, accountID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.unreadDirectMessagesLocked(convID, accountID)
}

func (m *Memory) unreadDirectMessagesLocked(convID, accountID string) int {
	list := m.dmMessages[convID]
	if len(list) == 0 {
		return 0
	}
	marker := ""
	if rs := m.dmReads[convID+"|"+accountID]; rs != nil {
		marker = rs.LastReadMessageID
	}
	start := 0
	if marker != "" {
		for i, msg := range list {
			if msg != nil && msg.ID == marker {
				start = i + 1
				break
			}
		}
	}
	unread := 0
	for _, msg := range list[start:] {
		if msg != nil && msg.SenderID != accountID {
			unread++
		}
	}
	return unread
}
