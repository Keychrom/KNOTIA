// Package captcha verifies reCAPTCHA (v2 checkbox / v3 score) and Cloudflare
// Turnstile tokens with their server-side siteverify endpoints.
package captcha

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrVerificationFailed is returned when the provider rejects the token, the
// reCAPTCHA v3 score is below the threshold, or the returned action mismatches.
var ErrVerificationFailed = errors.New("captcha: verification failed")

const (
	DefaultRecaptchaVerifyURL = "https://www.google.com/recaptcha/api/siteverify"
	DefaultTurnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
)

// VerificationRequest carries provider configuration, the client token and
// request context needed for siteverify.
type VerificationRequest struct {
	Provider       string
	Mode           string // recaptcha only: v2 | v3
	Secret         string
	Token          string
	RemoteIP       string
	ExpectedAction string
	MinScore       float64
}

// Service verifies CAPTCHA tokens over HTTP.
type Service struct {
	recaptchaURL string
	turnstileURL string
	client       *http.Client
}

// New returns a Service using the official reCAPTCHA and Turnstile endpoints.
func New() *Service {
	return NewWithEndpoints(DefaultRecaptchaVerifyURL, DefaultTurnstileVerifyURL)
}

// NewWithEndpoints returns a Service with overridable siteverify URLs (used by
// tests and private proxies).
func NewWithEndpoints(recaptchaURL, turnstileURL string) *Service {
	return &Service{
		recaptchaURL: recaptchaURL,
		turnstileURL: turnstileURL,
		client:       &http.Client{Timeout: 8 * time.Second},
	}
}

type siteVerifyResponse struct {
	Success    bool     `json:"success"`
	Score      float64  `json:"score"`
	Action     string   `json:"action"`
	Hostname   string   `json:"hostname"`
	ErrorCodes []string `json:"error-codes"`
}

func (s *Service) verifyEndpoint(ctx context.Context, endpoint string, req VerificationRequest) (*siteVerifyResponse, error) {
	form := url.Values{}
	form.Set("secret", req.Secret)
	form.Set("response", req.Token)
	if strings.TrimSpace(req.RemoteIP) != "" {
		form.Set("remoteip", strings.TrimSpace(req.RemoteIP))
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("captcha: siteverify status %d", resp.StatusCode)
	}
	var parsed siteVerifyResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("captcha: decode siteverify: %w", err)
	}
	return &parsed, nil
}

// Verify checks the token with the configured provider and returns nil when
// accepted. It returns ErrVerificationFailed for a rejected token and a
// wrapped error for transport/configuration problems.
func (s *Service) Verify(ctx context.Context, req VerificationRequest) error {
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	token := strings.TrimSpace(req.Token)
	if token == "" {
		return ErrVerificationFailed
	}
	switch provider {
	case "recaptcha":
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		if mode == "" {
			mode = "v2"
		}
		if mode != "v2" && mode != "v3" {
			return fmt.Errorf("captcha: unsupported reCAPTCHA mode %q", req.Mode)
		}
		resp, err := s.verifyEndpoint(ctx, s.recaptchaURL, req)
		if err != nil {
			return err
		}
		if !resp.Success {
			return ErrVerificationFailed
		}
		if mode == "v3" {
			if resp.Score < req.MinScore {
				return ErrVerificationFailed
			}
			if req.ExpectedAction != "" && resp.Action != req.ExpectedAction {
				return ErrVerificationFailed
			}
		}
		return nil
	case "turnstile":
		resp, err := s.verifyEndpoint(ctx, s.turnstileURL, req)
		if err != nil {
			return err
		}
		if !resp.Success {
			return ErrVerificationFailed
		}
		return nil
	default:
		return fmt.Errorf("captcha: unsupported provider %q", req.Provider)
	}
}
