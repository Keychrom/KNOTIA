package model

import "time"

// PollOption is one choice of a poll attached to a post.
type PollOption struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Votes int    `json:"votes"`
}

// Poll is a poll embedded in a native post. Vote counts are aggregated on the
// post; individual ballots are kept separately so each account votes once.
type Poll struct {
	ID        string       `json:"id"`
	Options   []PollOption `json:"options"`
	Multiple  bool         `json:"multiple,omitempty"`
	ExpiresAt *time.Time   `json:"expires_at,omitempty"`
	CreatedAt time.Time    `json:"created_at"`
}

// PollBallot records the options an account selected in a poll.
type PollBallot struct {
	PostID    string    `json:"post_id"`
	PollID    string    `json:"poll_id"`
	AccountID string    `json:"account_id"`
	OptionIDs []string  `json:"option_ids"`
	VotedAt   time.Time `json:"voted_at"`
}

// TotalVotes returns the sum of votes across all options.
func (p *Poll) TotalVotes() int {
	if p == nil {
		return 0
	}
	total := 0
	for _, o := range p.Options {
		total += o.Votes
	}
	return total
}

// Expired reports whether the poll is closed at time now.
func (p *Poll) Expired(now time.Time) bool {
	return p != nil && p.ExpiresAt != nil && !now.Before(*p.ExpiresAt)
}
