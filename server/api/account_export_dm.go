package api

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

const (
	maxImportedDMConversations = 500
	maxImportedDMMessages      = 10000
)

type accountExportParticipant struct {
	ID          string `json:"id,omitempty"`
	Username    string `json:"username"`
	Handle      string `json:"handle,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

type accountExportDMMessage struct {
	SenderID    string             `json:"sender_id"`
	Content     string             `json:"content"`
	Attachments []model.Attachment `json:"attachments,omitempty"`
	CreatedAt   time.Time          `json:"created_at"`
}

type accountExportConversation struct {
	Kind         string                     `json:"kind"`
	Title        string                     `json:"title,omitempty"`
	Participants []accountExportParticipant `json:"participants"`
	CreatedBy    string                     `json:"created_by"`
	CreatedAt    time.Time                  `json:"created_at"`
	UpdatedAt    time.Time                  `json:"updated_at"`
	Messages     []accountExportDMMessage   `json:"messages"`
}

// exportAccountDMConversations exports every local DM conversation the account
// participates in, including messages and attachment metadata.
func (s *Server) exportAccountDMConversations(accountID string) []accountExportConversation {
	out := make([]accountExportConversation, 0)
	for _, conv := range s.store.ListConversations(accountID) {
		ec := accountExportConversation{
			Kind:      conv.Kind,
			Title:     conv.Title,
			CreatedBy: conv.CreatedBy,
			CreatedAt: conv.CreatedAt.UTC(),
			UpdatedAt: conv.UpdatedAt.UTC(),
			Messages:  make([]accountExportDMMessage, 0),
		}
		for _, pid := range conv.ParticipantIDs {
			participant := accountExportParticipant{ID: pid}
			if acct, err := s.store.GetAccount(pid); err == nil {
				participant.Username = acct.Username
				participant.Handle = acct.Handle
				participant.DisplayName = acct.DisplayName
			}
			ec.Participants = append(ec.Participants, participant)
		}
		for _, msg := range s.store.ListDirectMessages(conv.ID, 0, "") {
			ec.Messages = append(ec.Messages, accountExportDMMessage{
				SenderID:    msg.SenderID,
				Content:     msg.Content,
				Attachments: append([]model.Attachment(nil), msg.Attachments...),
				CreatedAt:   msg.CreatedAt.UTC(),
			})
		}
		out = append(out, ec)
	}
	return out
}

func dmMessageDedupeKey(senderID, content string, createdAt time.Time) string {
	return senderID + "\x00" + createdAt.UTC().Format(time.RFC3339Nano) + "\x00" + content
}

func sameParticipantSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	aa := append([]string(nil), a...)
	bb := append([]string(nil), b...)
	sort.Strings(aa)
	sort.Strings(bb)
	for i := range aa {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}

// importAccountDMConversations imports DM conversations into accountID. Local
// participants are resolved by ID, username or handle; the exporting account's
// own participant/sender entries are mapped to the importing account. Direct
// conversations merge into an existing thread with the same peer and message
// duplicates are skipped by sender + timestamp + content.
func (s *Server) importAccountDMConversations(accountID, sourceAccountID, sourceUsername string, convs []accountExportConversation, mediaMap map[string]string, now time.Time, errs *[]string) (conversationsImported, conversationsSkipped, messagesImported, messagesSkipped int, unmatched []string) {
	current, err := s.store.GetAccount(accountID)
	if err != nil {
		*errs = append(*errs, "DM import skipped: current account not found")
		return 0, 0, 0, 0, nil
	}
	unmatchedSeen := make(map[string]bool)
	resolveAccount := func(p accountExportParticipant) *model.Account {
		if p.ID != "" && sourceAccountID != "" && p.ID == sourceAccountID {
			return current
		}
		if p.Username != "" && strings.EqualFold(p.Username, current.Username) {
			return current
		}
		if p.ID != "" {
			if acct, err := s.store.GetAccount(p.ID); err == nil {
				return acct
			}
		}
		if p.Username != "" {
			if acct, err := s.store.GetAccountByUsername(p.Username); err == nil {
				return acct
			}
		}
		if p.Handle != "" {
			if acct, err := s.store.GetAccountByHandle(p.Handle); err == nil {
				return acct
			}
		}
		return nil
	}

	for i, ec := range convs {
		kind := strings.TrimSpace(ec.Kind)
		if kind != model.ConversationKindDirect && kind != model.ConversationKindGroup {
			*errs = append(*errs, fmt.Sprintf("dm conversation %d skipped: invalid kind %q", i, ec.Kind))
			conversationsSkipped++
			continue
		}
		// Map archive participant IDs -> local account IDs and resolve senders.
		participantMap := make(map[string]string)
		participantIDs := make([]string, 0, len(ec.Participants))
		participantAccounts := make(map[string]*model.Account)
		missing := false
		for _, p := range ec.Participants {
			acct := resolveAccount(p)
			if acct == nil {
				missing = true
				label := strings.TrimSpace(p.Handle)
				if label == "" {
					label = strings.TrimSpace(p.Username)
				}
				if label == "" {
					label = strings.TrimSpace(p.ID)
				}
				if label != "" && !unmatchedSeen[label] {
					unmatchedSeen[label] = true
					unmatched = append(unmatched, label)
				}
				*errs = append(*errs, fmt.Sprintf("dm conversation %d skipped: participant %q was not found", i, p.Handle))
				break
			}
			if p.ID != "" {
				participantMap[p.ID] = acct.ID
			}
			if p.Username != "" {
				participantMap[p.Username] = acct.ID
			}
			if !containsLocalID(participantIDs, acct.ID) {
				participantIDs = append(participantIDs, acct.ID)
			}
			participantAccounts[acct.ID] = acct
		}
		if missing || len(participantIDs) < 2 {
			if !missing {
				*errs = append(*errs, fmt.Sprintf("dm conversation %d skipped: fewer than two participants", i))
			}
			conversationsSkipped++
			continue
		}
		// Direct conversations must resolve to exactly two participants.
		if kind == model.ConversationKindDirect && len(participantIDs) != 2 {
			*errs = append(*errs, fmt.Sprintf("dm conversation %d skipped: direct conversation needs exactly two participants", i))
			conversationsSkipped++
			continue
		}

		var conv *model.Conversation
		if kind == model.ConversationKindDirect {
			if found, ferr := s.store.FindDirectConversation(participantIDs[0], participantIDs[1]); ferr == nil {
				conv = found
			}
		} else {
			for _, candidate := range s.store.ListConversations(accountID) {
				if candidate.Kind == model.ConversationKindGroup &&
					strings.EqualFold(strings.TrimSpace(candidate.Title), strings.TrimSpace(ec.Title)) &&
					sameParticipantSet(candidate.ParticipantIDs, participantIDs) {
					cp := candidate
					conv = &cp
					break
				}
			}
		}
		if conv == nil {
			createdBy := accountID
			if mapped, ok := participantMap[ec.CreatedBy]; ok {
				createdBy = mapped
			}
			createdAt := ec.CreatedAt.UTC()
			if createdAt.IsZero() {
				createdAt = now
			}
			updatedAt := ec.UpdatedAt.UTC()
			if updatedAt.IsZero() {
				updatedAt = createdAt
			}
			conv = &model.Conversation{
				ID:             model.NewID("conv"),
				Kind:           kind,
				Title:          strings.TrimSpace(ec.Title),
				ParticipantIDs: participantIDs,
				CreatedBy:      createdBy,
				CreatedAt:      createdAt,
				UpdatedAt:      updatedAt,
			}
			if cerr := s.store.CreateConversation(conv); cerr != nil {
				*errs = append(*errs, fmt.Sprintf("dm conversation %d: %v", i, cerr))
				conversationsSkipped++
				continue
			}
			conversationsImported++
		} else {
			conversationsSkipped++
		}

		existingKeys := make(map[string]bool)
		lastMessageID := ""
		for _, msg := range s.store.ListDirectMessages(conv.ID, 0, "") {
			existingKeys[dmMessageDedupeKey(msg.SenderID, msg.Content, msg.CreatedAt)] = true
			lastMessageID = msg.ID
		}
		for j, em := range ec.Messages {
			senderID := participantMap[em.SenderID]
			sender := participantAccounts[senderID]
			if sender == nil {
				if em.SenderID == sourceAccountID || em.SenderID == sourceUsername {
					sender = current
					senderID = current.ID
				} else if em.SenderID == current.ID {
					sender = current
				}
			}
			if sender == nil {
				*errs = append(*errs, fmt.Sprintf("dm conversation %d message %d skipped: sender could not be resolved", i, j))
				messagesSkipped++
				continue
			}
			createdAt := em.CreatedAt.UTC()
			if createdAt.IsZero() {
				createdAt = now
			}
			attachments := make([]model.Attachment, 0, len(em.Attachments))
			for _, att := range em.Attachments {
				if remapped, ok := s.remapArchiveAttachment(att, mediaMap); ok {
					attachments = append(attachments, remapped)
				}
			}
			content := strings.TrimSpace(em.Content)
			if content == "" && len(attachments) == 0 {
				messagesSkipped++
				continue
			}
			key := dmMessageDedupeKey(senderID, content, createdAt)
			if existingKeys[key] {
				messagesSkipped++
				continue
			}
			msg := &model.DirectMessage{
				ID:             model.NewID("dm"),
				ConversationID: conv.ID,
				SenderID:       senderID,
				Sender:         model.AuthorFromAccount(sender),
				Content:        content,
				Attachments:    attachments,
				CreatedAt:      createdAt,
			}
			if aerr := s.store.AddDirectMessage(msg); aerr != nil {
				*errs = append(*errs, fmt.Sprintf("dm conversation %d message %d: %v", i, j, aerr))
				messagesSkipped++
				continue
			}
			existingKeys[key] = true
			lastMessageID = msg.ID
			messagesImported++
		}
		if lastMessageID != "" {
			_ = s.store.MarkConversationRead(conv.ID, accountID, lastMessageID)
		}
	}
	return conversationsImported, conversationsSkipped, messagesImported, messagesSkipped, unmatched
}

func containsLocalID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}
