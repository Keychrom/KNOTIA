package store

import (
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// PollVotes returns the option IDs accountID voted for on postID (nil if the
// account has not voted).
func (m *Memory) PollVotes(postID, accountID string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ballot := m.pollBallots[postID+"|"+accountID]
	if ballot == nil {
		return nil
	}
	return append([]string(nil), ballot.OptionIDs...)
}

// VotePoll records an account's single ballot on a post poll, increments the
// selected option counts and returns the updated post. It returns ErrConflict
// when the account already voted and ErrNotFound for an unknown post/option.
func (m *Memory) VotePoll(postID, accountID string, optionIDs []string, at time.Time) (*model.Post, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	post, ok := m.posts[postID]
	if !ok || post.Deleted || post.Poll == nil {
		return nil, ErrNotFound
	}
	key := postID + "|" + accountID
	if _, exists := m.pollBallots[key]; exists {
		return nil, ErrConflict
	}
	valid := make(map[string]bool, len(post.Poll.Options))
	for _, opt := range post.Poll.Options {
		valid[opt.ID] = true
	}
	for _, id := range optionIDs {
		if !valid[id] {
			return nil, ErrNotFound
		}
	}
	cp := clonePost(post)
	for _, id := range optionIDs {
		for i := range cp.Poll.Options {
			if cp.Poll.Options[i].ID == id {
				cp.Poll.Options[i].Votes++
			}
		}
	}
	m.posts[postID] = cp
	m.pollBallots[key] = &model.PollBallot{
		PostID:    postID,
		PollID:    cp.Poll.ID,
		AccountID: accountID,
		OptionIDs: append([]string(nil), optionIDs...),
		VotedAt:   at,
	}
	return clonePost(cp), nil
}
