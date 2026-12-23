package model

import (
	"strings"
	"time"
)

// Registration policies select who may create a new account on an instance.
const (
	RegistrationPolicyOpen     = "open"     // anyone can register and sign in immediately
	RegistrationPolicyApproval = "approval" // registration requests wait for admin approval
	RegistrationPolicyInvite   = "invite"   // an admin-issued invite code is required
	RegistrationPolicyClosed   = "closed"   // new registrations are refused
)

// NormalizeRegistrationPolicy returns a valid policy, falling back to open.
func NormalizeRegistrationPolicy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case RegistrationPolicyApproval:
		return RegistrationPolicyApproval
	case RegistrationPolicyInvite:
		return RegistrationPolicyInvite
	case RegistrationPolicyClosed:
		return RegistrationPolicyClosed
	default:
		return RegistrationPolicyOpen
	}
}

// IsValidRegistrationPolicy reports whether raw is one of the four policies.
func IsValidRegistrationPolicy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case RegistrationPolicyOpen, RegistrationPolicyApproval, RegistrationPolicyInvite, RegistrationPolicyClosed:
		return true
	default:
		return false
	}
}

// PendingRegistration is an account registration waiting for admin approval
// under the approval policy. PasswordHash is stored encoded (PBKDF2) and is
// never exposed by the admin API.
type PendingRegistration struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	Handle       string    `json:"handle"`
	DisplayName  string    `json:"display_name"`
	Bio          string    `json:"bio,omitempty"`
	AvatarURL    string    `json:"avatar_url,omitempty"`
	PasswordHash string    `json:"password_hash"`
	InviteCode   string    `json:"invite_code,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// InviteCode is an admin-issued registration invitation. MaxUses of 0 means
// unlimited uses. UsedCount is incremented atomically when a code is redeemed.
type InviteCode struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	Note      string     `json:"note,omitempty"`
	MaxUses   int        `json:"max_uses"`
	UsedCount int        `json:"used_count"`
	CreatedBy string     `json:"created_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

// Usable reports whether the invite code can be redeemed at now.
func (i *InviteCode) Usable(now time.Time) bool {
	if i == nil || i.RevokedAt != nil {
		return false
	}
	if i.ExpiresAt != nil && !now.Before(*i.ExpiresAt) {
		return false
	}
	if i.MaxUses > 0 && i.UsedCount >= i.MaxUses {
		return false
	}
	return true
}
