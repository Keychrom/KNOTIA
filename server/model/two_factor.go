package model

import "time"

// TOTPSetup is a pending (unconfirmed) TOTP enrollment secret.
type TOTPSetup struct {
	Secret    string    `json:"secret"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CloneTOTPSetup returns a copy of the pending setup.
func CloneTOTPSetup(s *TOTPSetup) *TOTPSetup {
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}
