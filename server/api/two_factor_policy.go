package api

import (
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// twoFactorPolicy returns the effective instance TOTP enrollment policy.
func (s *Server) twoFactorPolicy() string {
	return model.NormalizeTwoFactorPolicy(s.effectiveSettings()["two_factor_policy"])
}

// twoFactorAcceptPasskey reports whether registered passkeys satisfy the
// instance's TOTP enrollment policy.
func (s *Server) twoFactorAcceptPasskey() bool {
	switch strings.ToLower(strings.TrimSpace(s.effectiveSettings()["two_factor_accept_passkey"])) {
	case "true", "1", "yes", "on":
		return true
	default:
		return false
	}
}

// accountRequiresTwoFactorEnrollment reports whether account must enroll TOTP
// before using normal APIs under the current instance policy.
func (s *Server) accountRequiresTwoFactorEnrollment(a *model.Account) bool {
	if a == nil || s.store.TOTPEnabled(a.ID) {
		return false
	}
	if s.twoFactorAcceptPasskey() && len(s.store.ListPasskeys(a.ID)) > 0 {
		return false
	}
	switch s.twoFactorPolicy() {
	case model.TwoFactorPolicyAll:
		return true
	case model.TwoFactorPolicyAdmins:
		return model.IsAdminRole(a.Role)
	default:
		return false
	}
}

// twoFactorEnrollmentPathAllowed lists the only endpoints a restricted
// (not yet enrolled) session may call: checking its identity and status,
// enrolling TOTP, and signing out.
func twoFactorEnrollmentPathAllowed(path string) bool {
	switch strings.TrimSuffix(path, "/") {
	case "/api/v1/auth/me",
		"/api/v1/auth/logout",
		"/api/v1/auth/2fa",
		"/api/v1/auth/2fa/totp/setup",
		"/api/v1/auth/2fa/totp/confirm":
		return true
	default:
		return false
	}
}

func errTwoFactorEnrollmentRequired() error {
	return newAPIError(http.StatusForbidden, "two_factor_enrollment_required",
		"two-factor authentication enrollment is required before using this endpoint")
}
