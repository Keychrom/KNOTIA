package model

import "time"

// PostRevision is a snapshot of a post's previous editable content, recorded
// before an edit replaces it. Revisions are stored newest-first by the API.
type PostRevision struct {
	ID             string       `json:"id"`
	PostID         string       `json:"post_id"`
	Content        string       `json:"content"`
	ContentWarning string       `json:"content_warning,omitempty"`
	Attachments    []Attachment `json:"attachments,omitempty"`
	Poll           *Poll        `json:"poll,omitempty"`
	EditorID       string       `json:"editor_account_id,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
}

// ClonePostRevision returns a deep copy that is safe to store or return.
func ClonePostRevision(r *PostRevision) PostRevision {
	cp := *r
	if r.Attachments != nil {
		cp.Attachments = append([]Attachment(nil), r.Attachments...)
	}
	if r.Poll != nil {
		poll := *r.Poll
		poll.Options = append([]PollOption(nil), r.Poll.Options...)
		if r.Poll.ExpiresAt != nil {
			t := *r.Poll.ExpiresAt
			poll.ExpiresAt = &t
		}
		cp.Poll = &poll
	}
	return cp
}
