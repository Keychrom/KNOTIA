package model

import (
	"strings"
	"time"
)

// Two-factor enrollment policies for the instance (v0.8.76).
const (
	TwoFactorPolicyOff    = "off"
	TwoFactorPolicyAdmins = "admins"
	TwoFactorPolicyAll    = "all"
)

// NormalizeTwoFactorPolicy validates a policy value and falls back to "off".
func NormalizeTwoFactorPolicy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TwoFactorPolicyAdmins:
		return TwoFactorPolicyAdmins
	case TwoFactorPolicyAll:
		return TwoFactorPolicyAll
	default:
		return TwoFactorPolicyOff
	}
}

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
