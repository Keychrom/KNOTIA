package model

import "time"

// Report statuses and target types.
const (
	ReportStatusOpen      = "open"
	ReportStatusResolved  = "resolved"
	ReportStatusDismissed = "dismissed"

	ReportTargetPost    = "post"
	ReportTargetAccount = "account"
)

// Report is a user-submitted moderation report.
type Report struct {
	ID                string     `json:"id"`
	ReporterAccountID string     `json:"reporter_account_id"`
	TargetType        string     `json:"target_type"`
	TargetID          string     `json:"target_id"`
	Reason            string     `json:"reason"`
	Status            string     `json:"status"`
	ResolutionNote    string     `json:"resolution_note,omitempty"`
	ResolvedBy        string     `json:"resolved_by,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	ResolvedAt        *time.Time `json:"resolved_at,omitempty"`
}

// AuditEntry records an administrator action.
type AuditEntry struct {
	ID          string    `json:"id"`
	ActorID     string    `json:"actor_id"`
	ActorHandle string    `json:"actor_handle,omitempty"`
	Action      string    `json:"action"`
	TargetType  string    `json:"target_type,omitempty"`
	TargetID    string    `json:"target_id,omitempty"`
	Detail      string    `json:"detail,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}
