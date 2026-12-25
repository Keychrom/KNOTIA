package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	captchapkg "github.com/knotia-project/knotia/server/captcha"
)

// CaptchaVerifier verifies a CAPTCHA token with the configured provider.
// Implemented by *captcha.Service.
type CaptchaVerifier interface {
	Verify(ctx context.Context, req captchapkg.VerificationRequest) error
}

type captchaSettings struct {
	Enabled       bool
	Configured    bool
	Provider      string
	SiteKey       string
	SecretKey     string
	RecaptchaMode string
	MinScore      float64
}

func (s *Server) captchaSettings() captchaSettings {
	eff := s.effectiveSettings()
	provider := strings.ToLower(strings.TrimSpace(eff["captcha_provider"]))
	if provider == "" {
		provider = "none"
	}
	mode := strings.ToLower(strings.TrimSpace(eff["captcha_recaptcha_mode"]))
	if mode != "v2" && mode != "v3" {
		mode = "v2"
	}
	minScore := 0.5
	if raw := strings.TrimSpace(eff["captcha_min_score"]); raw != "" {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed >= 0 && parsed <= 1 {
			minScore = parsed
		}
	}
	siteKey := strings.TrimSpace(eff["captcha_site_key"])
	secretKey := strings.TrimSpace(eff["captcha_secret_key"])
	enabled := provider == "recaptcha" || provider == "turnstile"
	return captchaSettings{
		Enabled:       enabled,
		Configured:    enabled && siteKey != "" && secretKey != "",
		Provider:      provider,
		SiteKey:       siteKey,
		SecretKey:     secretKey,
		RecaptchaMode: mode,
		MinScore:      minScore,
	}
}

// handleCaptchaConfig exposes the public CAPTCHA configuration needed to
// render the widget (never the secret key).
func (s *Server) handleCaptchaConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.captchaSettings()
	provider := ""
	siteKey := ""
	if cfg.Enabled {
		provider = cfg.Provider
		siteKey = cfg.SiteKey
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        cfg.Enabled,
		"provider":       provider,
		"site_key":       siteKey,
		"recaptcha_mode": cfg.RecaptchaMode,
	})
}

// enforceCaptcha verifies the request's captcha_token when a provider is
// configured. It writes an error response and returns false when rejected.
func (s *Server) enforceCaptcha(w http.ResponseWriter, r *http.Request, token, action string) bool {
	cfg := s.captchaSettings()
	if !cfg.Enabled {
		return true
	}
	if !cfg.Configured {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "captcha_not_configured", "CAPTCHA is enabled but not configured"))
		return false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		s.writeError(w, newAPIError(http.StatusBadRequest, "captcha_required", "CAPTCHA verification is required"))
		return false
	}
	verifier := s.captchaVerifier
	if verifier == nil {
		verifier = captchapkg.New()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	err := verifier.Verify(ctx, captchapkg.VerificationRequest{
		Provider:       cfg.Provider,
		Mode:           cfg.RecaptchaMode,
		Secret:         cfg.SecretKey,
		Token:          token,
		RemoteIP:       clientIP(r),
		ExpectedAction: action,
		MinScore:       cfg.MinScore,
	})
	if err == nil {
		return true
	}
	if errors.Is(err, captchapkg.ErrVerificationFailed) {
		s.writeError(w, newAPIError(http.StatusForbidden, "captcha_failed", "CAPTCHA verification failed"))
		return false
	}
	s.logger.Warn("captcha verification error", "provider", cfg.Provider, "err", err)
	s.writeError(w, newAPIError(http.StatusServiceUnavailable, "captcha_unavailable", "CAPTCHA verification is temporarily unavailable"))
	return false
}
