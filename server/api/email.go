package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	netmail "net/mail"
	"strconv"
	"strings"
	"time"

	mailpkg "github.com/knotia-project/knotia/server/mail"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

var errMailNotConfigured = errors.New("api: mail not configured")

const (
	emailVerificationTTL = 15 * time.Minute
	emailResendCooldown  = 30 * time.Second
	maxEmailLength       = 254
)

// accountEmailView is the private email status shown only to its owner.
type accountEmailView struct {
	Email         string                `json:"email"`
	Verified      bool                  `json:"verified"`
	PendingEmail  string                `json:"pending_email,omitempty"`
	VerifiedAt    *time.Time            `json:"verified_at,omitempty"`
	CodeExpiresAt *time.Time            `json:"code_expires_at,omitempty"`
	NotifyTypes   map[string]bool       `json:"notify_types"`
	Frequency     string                `json:"frequency"`
	QuietHours    model.EmailQuietHours `json:"quiet_hours"`
}

const (
	emailFrequencyInstant = model.EmailFrequencyInstant
	emailFrequencyHourly  = model.EmailFrequencyHourly
	emailFrequencyDaily   = model.EmailFrequencyDaily

	emailDigestRetryDelay = 5 * time.Minute
)

var emailFrequencyOptions = []map[string]string{
	{"value": emailFrequencyInstant, "label": "即時"},
	{"value": emailFrequencyHourly, "label": "1時間ごとにまとめる"},
	{"value": emailFrequencyDaily, "label": "1日ごとにまとめる"},
}

var defaultEmailNotifyTypes = map[string]bool{
	model.NotificationFollow:     true,
	model.NotificationReply:      true,
	model.NotificationMention:    true,
	model.NotificationDM:         true,
	model.NotificationLoginAlert: true,
	model.NotificationLike:       false,
	model.NotificationReaction:   false,
	model.NotificationRepost:     false,
	"poll_vote":                  false,
	"scheduled_post":             false,
	model.NotificationFeedback:   false,
}

var defaultEmailQuietHours = model.EmailQuietHours{
	Enabled:               false,
	Start:                 "22:00",
	End:                   "07:00",
	TimezoneOffsetMinutes: 0,
}

// resolvedEmailNotifyTypes returns all notification types with stored overrides
// applied over the defaults.
func resolvedEmailNotifyTypes(rec *model.AccountEmail) map[string]bool {
	out := make(map[string]bool, len(model.PushPreferenceTypes))
	for _, typ := range model.PushPreferenceTypes {
		def := defaultEmailNotifyTypes[typ]
		if rec != nil && rec.NotifyTypes != nil {
			if v, ok := rec.NotifyTypes[typ]; ok {
				def = v
			}
		}
		out[typ] = def
	}
	return out
}

func emailNotifyTypeEnabled(rec *model.AccountEmail, typ string) bool {
	if rec == nil {
		return false
	}
	if rec.NotifyTypes != nil {
		if v, ok := rec.NotifyTypes[typ]; ok {
			return v
		}
	}
	return defaultEmailNotifyTypes[typ]
}

// normalizeEmailFrequency validates a stored or submitted delivery frequency.
// The bool reports whether raw is one of the supported values.
func normalizeEmailFrequency(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case emailFrequencyInstant:
		return emailFrequencyInstant, true
	case emailFrequencyHourly:
		return emailFrequencyHourly, true
	case emailFrequencyDaily:
		return emailFrequencyDaily, true
	default:
		return "", false
	}
}

func resolvedEmailFrequency(rec *model.AccountEmail) string {
	if rec == nil {
		return emailFrequencyInstant
	}
	if freq, ok := normalizeEmailFrequency(rec.Frequency); ok {
		return freq
	}
	return emailFrequencyInstant
}

func emailFrequencyInterval(frequency string) time.Duration {
	switch frequency {
	case emailFrequencyHourly:
		return time.Hour
	case emailFrequencyDaily:
		return 24 * time.Hour
	default:
		return 0
	}
}

func parseClockMinutes(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) != 5 || raw[2] != ':' {
		return 0, false
	}
	h, errH := strconv.Atoi(raw[:2])
	m, errM := strconv.Atoi(raw[3:])
	if errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func formatClockMinutes(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

func validateEmailQuietHours(q model.EmailQuietHours) (model.EmailQuietHours, bool) {
	if q.TimezoneOffsetMinutes < -720 || q.TimezoneOffsetMinutes > 840 {
		return model.EmailQuietHours{}, false
	}
	sm, okStart := parseClockMinutes(q.Start)
	em, okEnd := parseClockMinutes(q.End)
	if !okStart || !okEnd {
		return model.EmailQuietHours{}, false
	}
	if q.Enabled && sm == em {
		return model.EmailQuietHours{}, false
	}
	return model.EmailQuietHours{
		Enabled:               q.Enabled,
		Start:                 formatClockMinutes(sm),
		End:                   formatClockMinutes(em),
		TimezoneOffsetMinutes: q.TimezoneOffsetMinutes,
	}, true
}

func resolvedEmailQuietHours(rec *model.AccountEmail) model.EmailQuietHours {
	if rec == nil || rec.QuietHours == nil {
		return defaultEmailQuietHours
	}
	q, ok := validateEmailQuietHours(*rec.QuietHours)
	if !ok {
		return defaultEmailQuietHours
	}
	return q
}

// emailQuietHoursActive reports whether now falls inside the enabled local
// quiet window and, when active, the UTC time at which that window ends.
func emailQuietHoursActive(q model.EmailQuietHours, now time.Time) (bool, time.Time) {
	if !q.Enabled {
		return false, time.Time{}
	}
	sm, okStart := parseClockMinutes(q.Start)
	em, okEnd := parseClockMinutes(q.End)
	if !okStart || !okEnd || sm == em {
		return false, time.Time{}
	}
	loc := time.FixedZone("quiet", q.TimezoneOffsetMinutes*60)
	localNow := now.UTC().In(loc)
	minute := localNow.Hour()*60 + localNow.Minute()
	var active bool
	if sm < em {
		active = minute >= sm && minute < em
	} else {
		active = minute >= sm || minute < em
	}
	if !active {
		return false, time.Time{}
	}
	endLocal := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), em/60, em%60, 0, 0, loc)
	if !endLocal.After(localNow) {
		endLocal = endLocal.AddDate(0, 0, 1)
	}
	return true, endLocal.UTC()
}

func accountEmailViewFor(rec *model.AccountEmail) accountEmailView {
	view := accountEmailView{
		NotifyTypes: resolvedEmailNotifyTypes(rec),
		Frequency:   resolvedEmailFrequency(rec),
		QuietHours:  resolvedEmailQuietHours(rec),
	}
	if rec == nil {
		return view
	}
	view.Email = rec.Email
	view.Verified = rec.Verified
	view.PendingEmail = rec.PendingEmail
	view.VerifiedAt = rec.VerifiedAt
	view.CodeExpiresAt = rec.CodeExpiresAt
	return view
}

// normalizeEmailAddress trims, validates and lower-cases an email address.
func normalizeEmailAddress(raw string) (string, error) {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return "", newInvalidInput("email is required")
	}
	if len(addr) > maxEmailLength {
		return "", newInvalidInput("email is too long")
	}
	if strings.ContainsAny(addr, "\r\n\t <>") {
		return "", newInvalidInput("email is invalid")
	}
	parsed, err := netmail.ParseAddress(addr)
	if err != nil || parsed.Address != addr {
		return "", newInvalidInput("email is invalid")
	}
	at := strings.LastIndex(addr, "@")
	if at <= 0 || at >= len(addr)-1 {
		return "", newInvalidInput("email is invalid")
	}
	domain := addr[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") ||
		strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", newInvalidInput("email is invalid")
	}
	return strings.ToLower(addr), nil
}

func hashEmailCode(code string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

func generateEmailCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// smtpConfig builds the mail configuration from runtime instance settings.
func (s *Server) smtpConfig() (mailpkg.Config, error) {
	eff := s.effectiveSettings()
	if !settingsBoolValue(eff, "smtp_enabled", false) {
		return mailpkg.Config{}, errMailNotConfigured
	}
	host := strings.TrimSpace(eff["smtp_host"])
	port, _ := strconv.Atoi(strings.TrimSpace(eff["smtp_port"]))
	security := strings.ToLower(strings.TrimSpace(eff["smtp_security"]))
	if security == "" {
		security = "starttls"
	}
	from := strings.TrimSpace(eff["smtp_from"])
	if from == "" {
		from = "no-reply@" + strings.TrimSpace(s.domain)
	}
	cfg := mailpkg.Config{
		Host:     host,
		Port:     port,
		Security: security,
		Username: strings.TrimSpace(eff["smtp_username"]),
		Password: eff["smtp_password"],
		From:     from,
		Timeout:  10 * time.Second,
	}
	if host == "" || port < 1 || port > 65535 {
		return mailpkg.Config{}, errMailNotConfigured
	}
	if err := cfg.Validate(); err != nil {
		return mailpkg.Config{}, errMailNotConfigured
	}
	return cfg, nil
}

func (s *Server) handleGetAccountEmail(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	rec, _ := s.store.GetAccountEmail(current.ID)
	writeJSON(w, http.StatusOK, accountEmailViewFor(rec))
}

func (s *Server) handleSetAccountEmail(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	email, err := normalizeEmailAddress(req.Email)
	if err != nil {
		s.writeError(w, err)
		return
	}
	existing, hasExisting := s.store.GetAccountEmail(current.ID)
	if hasExisting && existing.Verified && strings.EqualFold(existing.Email, email) {
		s.writeError(w, newInvalidInput("email is already verified"))
		return
	}
	now := s.clock().UTC()
	if hasExisting && existing.LastSentAt != nil && now.Sub(*existing.LastSentAt) < emailResendCooldown {
		wait := emailResendCooldown - now.Sub(*existing.LastSentAt)
		secs := int(wait / time.Second)
		if wait%time.Second != 0 {
			secs++
		}
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "please wait before requesting another verification email"))
		return
	}
	cfg, cfgErr := s.smtpConfig()
	if cfgErr != nil {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "mail_not_configured", "SMTP is not enabled or not configured"))
		return
	}
	if !s.emailLimiter.allow("email-send|"+current.ID, s.clock()) {
		w.Header().Set("Retry-After", "3600")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many verification emails; try again later"))
		return
	}
	code, err := generateEmailCode()
	if err != nil {
		s.writeError(w, err)
		return
	}
	expiresAt := now.Add(emailVerificationTTL)
	var body strings.Builder
	fmt.Fprintf(&body, "KNOTIA のメールアドレス確認コードです。\n\n確認コード: %s\n\n", code)
	fmt.Fprintf(&body, "有効期限: %s（UTC）\n", expiresAt.Format(time.RFC3339))
	body.WriteString("このコードを KNOTIA の設定画面に入力してメールアドレスを確認してください。\n")
	body.WriteString("心当たりがない場合は、このメールを破棄してください。\n")
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := mailpkg.Send(ctx, cfg, mailpkg.Message{
		To:      email,
		Subject: "KNOTIA メールアドレス確認コード",
		Text:    body.String(),
	}); err != nil {
		s.logger.Warn("verification email failed", "account", current.ID, "err", err)
		s.writeError(w, newAPIError(http.StatusBadGateway, "mail_send_failed", "failed to send verification email"))
		return
	}
	updated, err := s.store.SetPendingAccountEmail(current.ID, email, hashEmailCode(code), expiresAt, now)
	if err != nil {
		s.writeError(w, err)
		return
	}
	view := accountEmailViewFor(updated)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "pending",
		"email":           view.Email,
		"verified":        view.Verified,
		"pending_email":   view.PendingEmail,
		"code_expires_at": view.CodeExpiresAt,
	})
}

func (s *Server) handleVerifyAccountEmail(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		s.writeError(w, newInvalidInput("code is required"))
		return
	}
	if !s.emailLimiter.allow("email-verify|"+current.ID, s.clock()) {
		w.Header().Set("Retry-After", "3600")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many verification attempts; try again later"))
		return
	}
	rec, err := s.store.VerifyAccountEmail(current.ID, hashEmailCode(code), s.clock().UTC())
	if err != nil {
		if errors.Is(err, store.ErrInvalidCode) {
			s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_verification_code", "verification code is invalid or expired"))
		} else {
			s.writeError(w, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, accountEmailViewFor(rec))
}

func (s *Server) handleDeleteAccountEmail(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.ClearAccountEmail(current.ID); err != nil {
		s.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetEmailPreferences(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	rec, _ := s.store.GetAccountEmail(current.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"types":       resolvedEmailNotifyTypes(rec),
		"defaults":    defaultEmailNotifyTypes,
		"frequency":   resolvedEmailFrequency(rec),
		"options":     emailFrequencyOptions,
		"quiet_hours": resolvedEmailQuietHours(rec),
	})
}

func (s *Server) handleUpdateEmailPreferences(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Types      map[string]bool        `json:"types"`
		Frequency  *string                `json:"frequency"`
		QuietHours *model.EmailQuietHours `json:"quiet_hours"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if len(req.Types) == 0 && req.Frequency == nil && req.QuietHours == nil {
		s.writeError(w, newInvalidInput("types, frequency or quiet_hours is required"))
		return
	}
	for typ := range req.Types {
		if !model.IsPushPreferenceType(typ) {
			s.writeError(w, newInvalidInput(fmt.Sprintf("unknown notification type %q", typ)))
			return
		}
	}
	var frequency string
	if req.Frequency != nil {
		freq, valid := normalizeEmailFrequency(*req.Frequency)
		if !valid {
			s.writeError(w, newInvalidInput("frequency must be instant, hourly or daily"))
			return
		}
		frequency = freq
	}
	var quietHours model.EmailQuietHours
	if req.QuietHours != nil {
		q, valid := validateEmailQuietHours(*req.QuietHours)
		if !valid {
			s.writeError(w, newInvalidInput("quiet_hours must use HH:MM times, a distinct enabled window and a timezone offset between -720 and 840 minutes"))
			return
		}
		quietHours = q
	}
	now := s.clock().UTC()
	rec, _ := s.store.GetAccountEmail(current.ID)
	if len(req.Types) > 0 {
		var err error
		rec, err = s.store.SetAccountEmailNotifyTypes(current.ID, req.Types, now)
		if err != nil {
			s.writeError(w, err)
			return
		}
	}
	if frequency != "" {
		var err error
		rec, err = s.store.SetAccountEmailFrequency(current.ID, frequency, now)
		if err != nil {
			s.writeError(w, err)
			return
		}
	}
	if req.QuietHours != nil {
		var err error
		rec, err = s.store.SetAccountEmailQuietHours(current.ID, quietHours, now)
		if err != nil {
			s.writeError(w, err)
			return
		}
		// Re-evaluate any delayed delivery so disabling or moving quiet hours
		// takes effect on the next maintenance run.
		active, quietEnd := emailQuietHoursActive(quietHours, now)
		var notBefore *time.Time
		if active {
			nb := quietEnd
			notBefore = &nb
		}
		if err := s.store.SetAccountEmailDigestNotBefore(current.ID, notBefore, now); err != nil {
			s.writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"types":       resolvedEmailNotifyTypes(rec),
		"defaults":    defaultEmailNotifyTypes,
		"frequency":   resolvedEmailFrequency(rec),
		"options":     emailFrequencyOptions,
		"quiet_hours": resolvedEmailQuietHours(rec),
	})
}

// handleSendTestEmail sends a test message to the account's verified email
// address so users can confirm delivery and SMTP configuration.
func (s *Server) handleSendTestEmail(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	rec, exists := s.store.GetAccountEmail(current.ID)
	if !exists || rec == nil || !rec.Verified || rec.Email == "" {
		s.writeError(w, newAPIError(http.StatusBadRequest, "email_not_verified", "a verified email address is required"))
		return
	}
	if !s.emailLimiter.allow("email-test|"+current.ID, s.clock()) {
		w.Header().Set("Retry-After", "3600")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many test emails; try again later"))
		return
	}
	cfg, cfgErr := s.smtpConfig()
	if cfgErr != nil {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "mail_not_configured", "SMTP is not enabled or not configured"))
		return
	}
	now := s.clock().UTC()
	label := current.Handle
	if label == "" {
		label = "@" + current.Username
	}
	var body strings.Builder
	fmt.Fprintf(&body, "KNOTIA アカウント %s へのテストメールです。\n\n", label)
	body.WriteString("このメールが届いていれば、SMTP 設定とメールアドレスの確認は正常に完了しています。\n")
	fmt.Fprintf(&body, "送信日時: %s（UTC）\n", now.Format(time.RFC3339))
	base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(s.effectiveSettings()["instance_url"]), "/")
	}
	if base != "" {
		fmt.Fprintf(&body, "\nメール通知設定: %s/\n", base)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := mailpkg.Send(ctx, cfg, mailpkg.Message{
		To:      rec.Email,
		Subject: "KNOTIA テストメール",
		Text:    body.String(),
	}); err != nil {
		s.logger.Warn("test email failed", "account", current.ID, "err", err)
		s.writeError(w, newAPIError(http.StatusBadGateway, "mail_send_failed", "failed to send test email"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "sent",
		"to":      rec.Email,
		"sent_at": now,
	})
}

// handleRequestPasswordResetEmail sends a one-time password reset code to the
// account's verified email address. Unknown addresses receive the same generic
// response so the endpoint cannot be used to enumerate accounts.
func (s *Server) handleRequestPasswordResetEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	email, err := normalizeEmailAddress(req.Email)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if !s.loginLimiter.allow("password-reset-email|"+clientIP(r), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many password reset requests; try again later"))
		return
	}
	if !s.emailLimiter.allow("password-reset-email|"+email, s.clock()) {
		w.Header().Set("Retry-After", "3600")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many password reset requests; try again later"))
		return
	}
	cfg, cfgErr := s.smtpConfig()
	if cfgErr != nil {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "mail_not_configured", "SMTP is not enabled or not configured"))
		return
	}
	genericMessage := "登録済みのメールアドレスにパスワード再設定コードを送信しました（該当するアカウントがある場合）。"
	rec, found := s.store.FindVerifiedAccountByEmail(email)
	if !found || rec == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": genericMessage})
		return
	}
	account, err := s.store.GetAccount(rec.AccountID)
	if err != nil || account.Disabled {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": genericMessage})
		return
	}
	now := s.clock().UTC()
	code, reset, err := s.store.CreatePasswordReset(account.ID, now, 30*time.Minute)
	if err != nil {
		s.writeError(w, err)
		return
	}
	label := account.Handle
	if label == "" {
		label = "@" + account.Username
	}
	var body strings.Builder
	fmt.Fprintf(&body, "KNOTIA アカウント %s のパスワード再設定リクエストを受け付けました。\n\n", label)
	fmt.Fprintf(&body, "ユーザー名: %s\n", account.Username)
	fmt.Fprintf(&body, "再設定コード: %s\n", code)
	fmt.Fprintf(&body, "有効期限: %s（UTC）\n\n", reset.ExpiresAt.Format(time.RFC3339))
	base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(s.effectiveSettings()["instance_url"]), "/")
	}
	if base != "" {
		fmt.Fprintf(&body, "%s のログイン画面で「パスワードを再設定（メール / 管理者発行コード）」を開き、ユーザー名・上記コード・新しいパスワードを入力してください。\n", base)
	} else {
		body.WriteString("ログイン画面で「パスワードを再設定（メール / 管理者発行コード）」を開き、ユーザー名・上記コード・新しいパスワードを入力してください。\n")
	}
	body.WriteString("\n心当たりがない場合は、このメールを破棄してください。パスワードは変更されません。\n")
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := mailpkg.Send(ctx, cfg, mailpkg.Message{
		To:      rec.Email,
		Subject: "KNOTIA パスワード再設定コード",
		Text:    body.String(),
	}); err != nil {
		s.logger.Warn("password reset email failed", "account", account.ID, "err", err)
		s.writeError(w, newAPIError(http.StatusBadGateway, "mail_send_failed", "failed to send password reset email"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "message": genericMessage})
}

// sendLoginAlertEmail sends a best-effort notification email to the account's
// verified address on successful logins. Failures are logged and never block
// the login response.
func (s *Server) sendLoginAlertEmail(account *model.Account, r *http.Request, method string, newDevice bool) {
	if account == nil || r == nil {
		return
	}
	rec, ok := s.store.GetAccountEmail(account.ID)
	if !ok || rec == nil || !rec.Verified || rec.Email == "" {
		return
	}
	if !emailNotifyTypeEnabled(rec, model.NotificationLoginAlert) {
		return
	}
	cfg, err := s.smtpConfig()
	if err != nil {
		return
	}
	now := s.clock().UTC()
	ip := clientIP(r)
	ua := strings.TrimSpace(r.UserAgent())
	if len(ua) > 300 {
		ua = ua[:300]
	}
	subject := "KNOTIA ログイン通知"
	if newDevice {
		subject = "KNOTIA 新しい端末からのログイン通知"
	}
	label := account.Handle
	if label == "" {
		label = account.Username
	}
	var body strings.Builder
	fmt.Fprintf(&body, "KNOTIA アカウント %s にログインがありました。\n\n", label)
	fmt.Fprintf(&body, "日時: %s（UTC）\n", now.Format(time.RFC3339))
	fmt.Fprintf(&body, "方法: %s\n", method)
	if ip != "" {
		fmt.Fprintf(&body, "IP: %s\n", ip)
	}
	if ua != "" {
		fmt.Fprintf(&body, "端末: %s\n", ua)
	}
	if newDevice {
		body.WriteString("この端末からのログインは初めてです。\n")
	}
	base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(s.effectiveSettings()["instance_url"]), "/")
	}
	if base != "" {
		fmt.Fprintf(&body, "\nセッションを確認: %s/\n", base)
	}
	body.WriteString("心当たりがない場合は、パスワードを変更し、設定のセッション・端末から不審なセッションを失効させてください。\n")
	msg := mailpkg.Message{To: rec.Email, Subject: subject, Text: body.String()}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := mailpkg.Send(ctx, cfg, msg); err != nil {
			s.logger.Warn("login alert email failed", "account", account.ID, "err", err)
		}
	}()
}

func emailNotificationSubject(n model.Notification) string {
	switch n.Type {
	case model.NotificationFollow:
		return "新しいフォロワー"
	case model.NotificationReply:
		return "投稿に返信がありました"
	case model.NotificationMention:
		return "メンションされました"
	case model.NotificationLike:
		return "投稿にいいねされました"
	case model.NotificationReaction:
		return "投稿にリアクションされました"
	case model.NotificationRepost:
		return "投稿がリポストされました"
	case model.NotificationDM:
		return "新しいメッセージ"
	case "poll_vote":
		return "投票がありました"
	case "scheduled_post":
		return "予約投稿を公開しました"
	case model.NotificationFeedback:
		return "フィードバックに返信がありました"
	default:
		return "新しい通知"
	}
}

// handleNotificationEmail sends a plain-text notification email for the
// account's enabled event types to its verified address. Login alerts are
// handled separately by sendLoginAlertEmail. Delivery failures are logged and
// never affect the originating action.
func (s *Server) handleNotificationEmail(n model.Notification) {
	if s == nil || s.store == nil || n.AccountID == "" {
		return
	}
	if n.Type == model.NotificationLoginAlert || !model.IsPushPreferenceType(n.Type) {
		return
	}
	rec, ok := s.store.GetAccountEmail(n.AccountID)
	if !ok || rec == nil || !rec.Verified || rec.Email == "" {
		return
	}
	if !emailNotifyTypeEnabled(rec, n.Type) {
		return
	}
	if n.PostID != "" {
		f := s.buildViewerFilter(n.AccountID)
		if len(f.threadRoots) > 0 {
			if root := s.threadRootID(n.PostID); root != "" && f.threadRoots[root] {
				return
			}
		}
	}
	cfg, err := s.smtpConfig()
	if err != nil {
		return
	}
	now := s.clock().UTC()
	quietActive, quietEnd := emailQuietHoursActive(resolvedEmailQuietHours(rec), now)
	if resolvedEmailFrequency(rec) != emailFrequencyInstant || quietActive {
		var notBefore *time.Time
		if quietActive {
			nb := quietEnd
			notBefore = &nb
		}
		_, _ = s.store.QueueAccountEmailDigest(rec.AccountID, model.EmailDigestEntry{
			Type:      n.Type,
			Summary:   notificationSummaryText(n),
			CreatedAt: now,
		}, model.MaxEmailDigestEntries, notBefore, now)
		return
	}
	account, _ := s.store.GetAccount(n.AccountID)
	label := ""
	if account != nil {
		label = account.Handle
		if label == "" {
			label = "@" + account.Username
		}
	}
	var body strings.Builder
	if label != "" {
		fmt.Fprintf(&body, "KNOTIA アカウント %s に新しい通知があります。\n\n", label)
	} else {
		body.WriteString("KNOTIA に新しい通知があります。\n\n")
	}
	body.WriteString(notificationSummaryText(n))
	body.WriteString("\n")
	base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(s.effectiveSettings()["instance_url"]), "/")
	}
	if base != "" {
		fmt.Fprintf(&body, "\n通知一覧: %s/?view=notifications\n", base)
	}
	body.WriteString("\nメール通知の種類は設定 → 認証・API → メールアドレス から変更できます。\n")
	msg := mailpkg.Message{
		To:      rec.Email,
		Subject: "KNOTIA: " + emailNotificationSubject(n),
		Text:    body.String(),
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := mailpkg.Send(ctx, cfg, msg); err != nil {
			s.logger.Warn("notification email failed", "account", n.AccountID, "type", n.Type, "err", err)
		}
	}()
}

// ProcessDueEmailDigests sends one combined notification email for accounts
// whose selected frequency window (hourly or daily) has elapsed. Accounts
// switched back to instant flush any queued entries on the next run. It is
// called from the periodic maintenance loop and is safe to call concurrently.
func (s *Server) ProcessDueEmailDigests(ctx context.Context) {
	if s == nil || s.store == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.emailDigestMu.Lock()
	defer s.emailDigestMu.Unlock()
	now := s.clock().UTC()
	for _, rec := range s.store.ListAccountEmails() {
		if rec == nil || !rec.Verified || rec.Email == "" || len(rec.DigestQueue) == 0 {
			continue
		}
		if rec.DigestRetryAt != nil && now.Before(rec.DigestRetryAt.UTC()) {
			continue
		}
		frequency := resolvedEmailFrequency(rec)
		if interval := emailFrequencyInterval(frequency); interval > 0 {
			if rec.DigestSince != nil && now.Before(rec.DigestSince.Add(interval)) {
				continue
			}
		}
		if rec.DigestNotBefore != nil && now.Before(rec.DigestNotBefore.UTC()) {
			continue
		}
		account, err := s.store.GetAccount(rec.AccountID)
		if err != nil || account == nil || account.Disabled {
			continue
		}
		cfg, cfgErr := s.smtpConfig()
		if cfgErr != nil {
			_ = s.store.DeferAccountEmailDigest(rec.AccountID, now.Add(emailDigestRetryDelay), now)
			continue
		}
		entries := append([]model.EmailDigestEntry(nil), rec.DigestQueue...)
		overflow := rec.DigestOverflow
		total := len(entries) + overflow
		label := account.Handle
		if label == "" {
			label = "@" + account.Username
		}
		body := s.emailDigestBody(label, entries, overflow)
		msg := mailpkg.Message{
			To:      rec.Email,
			Subject: fmt.Sprintf("KNOTIA 通知まとめ（%d件）", total),
			Text:    body,
		}
		sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		sendErr := mailpkg.Send(sendCtx, cfg, msg)
		cancel()
		if sendErr != nil {
			s.logger.Warn("digest notification email failed", "account", rec.AccountID, "err", sendErr)
			_ = s.store.DeferAccountEmailDigest(rec.AccountID, s.clock().UTC().Add(emailDigestRetryDelay), s.clock().UTC())
			continue
		}
		if err := s.store.CompleteAccountEmailDigest(rec.AccountID, len(entries), overflow, s.clock().UTC()); err != nil {
			s.logger.Warn("digest notification email state update failed", "account", rec.AccountID, "err", err)
		}
	}
}

func (s *Server) emailDigestBody(label string, entries []model.EmailDigestEntry, overflow int) string {
	var body strings.Builder
	fmt.Fprintf(&body, "KNOTIA アカウント %s に新しい通知があります（まとめ配信）。\n\n", label)
	for _, entry := range entries {
		fmt.Fprintf(&body, "・%s\n", entry.Summary)
	}
	if overflow > 0 {
		fmt.Fprintf(&body, "ほか %d 件の通知があります。\n", overflow)
	}
	base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(s.effectiveSettings()["instance_url"]), "/")
	}
	if base != "" {
		fmt.Fprintf(&body, "\n通知一覧: %s/?view=notifications\n", base)
	}
	body.WriteString("\nメール通知の頻度と種類は 設定 → 認証・API → メールアドレス から変更できます。\n")
	body.WriteString("ログイン通知メールは配信頻度にかかわらず常に即時送信されます。\n")
	return body.String()
}
