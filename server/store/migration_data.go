package store

import (
	"sort"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// TransferMediaOwnership moves all media owned by fromAccountID to
// toAccountID. The media objects and URLs stay unchanged, so existing posts
// keep working and the successor account can manage them in its media
// library. It returns the number of media records transferred.
func (m *Memory) TransferMediaOwnership(fromAccountID, toAccountID string) int {
	if fromAccountID == "" || toAccountID == "" || fromAccountID == toAccountID {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	moved := 0
	for _, media := range m.media {
		if media != nil && media.AccountID == fromAccountID {
			media.AccountID = toAccountID
			moved++
		}
	}
	return moved
}

func containsParticipant(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func directParticipants(ids []string) (string, string, bool) {
	unique := make([]string, 0, 2)
	for _, id := range ids {
		if id == "" || containsParticipant(unique, id) {
			continue
		}
		unique = append(unique, id)
	}
	if len(unique) != 2 {
		return "", "", false
	}
	return unique[0], unique[1], true
}

// TransferDMs hands local DM conversations, messages and read state owned by
// or involving fromAccountID over to toAccountID (the migrated successor). The
// successor receives access to the old conversations, message sender snapshots
// are rewritten to the successor, and direct conversations that collide with
// an existing successor↔peer conversation are merged into it. A direct
// conversation between the old account and the successor itself (which would
// become a self-conversation) is removed.
func (m *Memory) TransferDMs(fromAccountID, toAccountID string, targetAuthor model.Author, at time.Time) (conversationsMoved, messagesMoved int) {
	if fromAccountID == "" || toAccountID == "" || fromAccountID == toAccountID {
		return 0, 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	oldIDs := make([]string, 0)
	for _, id := range m.conversationOrder {
		if c := m.conversations[id]; c != nil && containsParticipant(c.ParticipantIDs, fromAccountID) {
			oldIDs = append(oldIDs, id)
		}
	}
	if len(oldIDs) == 0 {
		return 0, 0
	}

	findDirect := func(a, b, excludeID string) *model.Conversation {
		for _, id := range m.conversationOrder {
			if id == excludeID {
				continue
			}
			c := m.conversations[id]
			if c == nil || c.Kind != model.ConversationKindDirect {
				continue
			}
			p1, p2, ok := directParticipants(c.ParticipantIDs)
			if !ok {
				continue
			}
			if (p1 == a && p2 == b) || (p1 == b && p2 == a) {
				return c
			}
		}
		return nil
	}

	moveReadState := func(oldConvID, newConvID, oldAccountID, newAccountID string) {
		oldKey := oldConvID + "|" + oldAccountID
		rs, ok := m.dmReads[oldKey]
		if !ok || rs == nil {
			return
		}
		delete(m.dmReads, oldKey)
		newKey := newConvID + "|" + newAccountID
		if existing, ok := m.dmReads[newKey]; ok && existing != nil && existing.UpdatedAt.After(rs.UpdatedAt) {
			return
		}
		cp := *rs
		cp.ConversationID = newConvID
		cp.AccountID = newAccountID
		m.dmReads[newKey] = &cp
	}

	removeConversation := func(convID string) {
		delete(m.conversations, convID)
		delete(m.dmMessages, convID)
		kept := m.conversationOrder[:0]
		for _, id := range m.conversationOrder {
			if id != convID {
				kept = append(kept, id)
			}
		}
		m.conversationOrder = kept
		for key, rs := range m.dmReads {
			if rs != nil && rs.ConversationID == convID {
				delete(m.dmReads, key)
			}
		}
	}

	for _, oldID := range oldIDs {
		c := m.conversations[oldID]
		if c == nil {
			continue
		}
		msgs := m.dmMessages[oldID]
		messagesMoved += len(msgs)

		if c.Kind == model.ConversationKindDirect {
			p1, p2, ok := directParticipants(c.ParticipantIDs)
			if ok {
				other := p2
				if other == fromAccountID {
					other = p1
				}
				if other == toAccountID {
					// Old account was DMing the successor account itself; after
					// migration this would be a conversation with oneself.
					removeConversation(oldID)
					continue
				}
				if targetConv := findDirect(toAccountID, other, oldID); targetConv != nil {
					// Merge the old conversation into the successor's existing
					// direct conversation with the same peer.
					for _, msg := range msgs {
						if msg == nil {
							continue
						}
						cp := model.CloneDirectMessage(msg)
						cp.ConversationID = targetConv.ID
						if cp.SenderID == fromAccountID {
							cp.SenderID = toAccountID
							cp.Sender = targetAuthor
						}
						m.dmMessages[targetConv.ID] = append(m.dmMessages[targetConv.ID], &cp)
						if cp.CreatedAt.After(targetConv.UpdatedAt) {
							targetConv.UpdatedAt = cp.CreatedAt
						}
					}
					sort.SliceStable(m.dmMessages[targetConv.ID], func(i, j int) bool {
						return m.dmMessages[targetConv.ID][i].CreatedAt.Before(m.dmMessages[targetConv.ID][j].CreatedAt)
					})
					for _, participant := range c.ParticipantIDs {
						newPID := participant
						if newPID == fromAccountID {
							newPID = toAccountID
						}
						moveReadState(oldID, targetConv.ID, participant, newPID)
					}
					conversationsMoved++
					delete(m.conversations, oldID)
					delete(m.dmMessages, oldID)
					kept := m.conversationOrder[:0]
					for _, id := range m.conversationOrder {
						if id != oldID {
							kept = append(kept, id)
						}
					}
					m.conversationOrder = kept
					for key, rs := range m.dmReads {
						if rs != nil && rs.ConversationID == oldID {
							delete(m.dmReads, key)
						}
					}
					continue
				}
			}
		}

		// Transfer the conversation in place: replace old participant with
		// successor, deduplicating if the successor was already present.
		participants := make([]string, 0, len(c.ParticipantIDs))
		for _, pid := range c.ParticipantIDs {
			newPID := pid
			if newPID == fromAccountID {
				newPID = toAccountID
			}
			if !containsParticipant(participants, newPID) {
				participants = append(participants, newPID)
			}
		}
		oldParticipants := append([]string(nil), c.ParticipantIDs...)
		c.ParticipantIDs = participants
		if c.CreatedBy == fromAccountID {
			c.CreatedBy = toAccountID
		}
		if at.After(c.UpdatedAt) {
			c.UpdatedAt = at.UTC()
		}
		for _, participant := range oldParticipants {
			newPID := participant
			if newPID == fromAccountID {
				newPID = toAccountID
			}
			moveReadState(oldID, oldID, participant, newPID)
		}
		for _, msg := range m.dmMessages[oldID] {
			if msg != nil && msg.SenderID == fromAccountID {
				msg.SenderID = toAccountID
				msg.Sender = targetAuthor
			}
		}
		conversationsMoved++
	}
	return conversationsMoved, messagesMoved
}
