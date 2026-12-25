package api_test

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/settings"
	"github.com/knotia-project/knotia/server/store"
)

type fakeSMTPMessage struct {
	From string
	To   string
	Data string
}

type fakeSMTPServer struct {
	listener net.Listener
	mu       sync.Mutex
	messages []fakeSMTPMessage
	notify   chan fakeSMTPMessage
}

func startFakeSMTP(t *testing.T) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("fake smtp listen: %v", err)
	}
	s := &fakeSMTPServer{listener: ln, notify: make(chan fakeSMTPMessage, 32)}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *fakeSMTPServer) port() int {
	return s.listener.Addr().(*net.TCPAddr).Port
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	_, _ = fmt.Fprint(conn, "220 localhost ESMTP\r\n")
	var from, to string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(cmd)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			_, _ = fmt.Fprint(conn, "250-localhost\r\n250-AUTH PLAIN LOGIN\r\n250 OK\r\n")
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			_, _ = fmt.Fprint(conn, "235 2.7.0 Authentication successful\r\n")
		case strings.HasPrefix(upper, "AUTH LOGIN"):
			_, _ = fmt.Fprint(conn, "334 VXNlcm5hbWU6\r\n")
			_, _ = reader.ReadString('\n')
			_, _ = fmt.Fprint(conn, "334 UGFzc3dvcmQ6\r\n")
			_, _ = reader.ReadString('\n')
			_, _ = fmt.Fprint(conn, "235 2.7.0 Authentication successful\r\n")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			from = strings.TrimSpace(cmd[len("MAIL FROM:"):])
			from = strings.TrimSuffix(strings.TrimPrefix(from, "<"), ">")
			_, _ = fmt.Fprint(conn, "250 OK\r\n")
		case strings.HasPrefix(upper, "RCPT TO:"):
			to = strings.TrimSpace(cmd[len("RCPT TO:"):])
			to = strings.TrimSuffix(strings.TrimPrefix(to, "<"), ">")
			_, _ = fmt.Fprint(conn, "250 OK\r\n")
		case upper == "DATA":
			_, _ = fmt.Fprint(conn, "354 End data with <CR><LF>.<CR><LF>\r\n")
			var b strings.Builder
			for {
				dataLine, derr := reader.ReadString('\n')
				if derr != nil {
					return
				}
				if dataLine == ".\r\n" || dataLine == ".\n" {
					break
				}
				b.WriteString(dataLine)
			}
			msg := fakeSMTPMessage{From: from, To: to, Data: b.String()}
			s.mu.Lock()
			s.messages = append(s.messages, msg)
			s.mu.Unlock()
			s.notify <- msg
			_, _ = fmt.Fprint(conn, "250 OK queued\r\n")
		case upper == "QUIT":
			_, _ = fmt.Fprint(conn, "221 Bye\r\n")
			return
		case upper == "RSET":
			from, to = "", ""
			_, _ = fmt.Fprint(conn, "250 OK\r\n")
		default:
			_, _ = fmt.Fprint(conn, "250 OK\r\n")
		}
	}
}

func (s *fakeSMTPServer) waitMessage(t *testing.T, timeout time.Duration) fakeSMTPMessage {
	t.Helper()
	select {
	case msg := <-s.notify:
		return msg
	case <-time.After(timeout):
		s.mu.Lock()
		count := len(s.messages)
		s.mu.Unlock()
		t.Fatalf("timed out waiting for smtp message (received %d)", count)
	}
	return fakeSMTPMessage{}
}

func decodeMailBody(t *testing.T, raw string) (map[string]string, string) {
	t.Helper()
	parts := strings.SplitN(raw, "\r\n\r\n", 2)
	if len(parts) != 2 {
		t.Fatalf("malformed message: %q", raw)
	}
	headers := map[string]string{}
	for _, line := range strings.Split(parts[0], "\r\n") {
		if i := strings.Index(line, ":"); i > 0 {
			key := strings.ToLower(strings.TrimSpace(line[:i]))
			value := strings.TrimSpace(line[i+1:])
			if key == "subject" {
				if decoded, err := new(mime.WordDecoder).DecodeHeader(value); err == nil {
					value = decoded
				}
			}
			headers[key] = value
		}
	}
	bodyRaw := strings.ReplaceAll(parts[1], "\r\n", "")
	bodyBytes, err := base64.StdEncoding.DecodeString(bodyRaw)
	if err != nil {
		t.Fatalf("decode base64 body: %v (%q)", err, parts[1])
	}
	return headers, string(bodyBytes)
}

func extractCode(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(body)
	if len(m) < 2 {
		t.Fatalf("no 6-digit code in body: %q", body)
	}
	return m[1]
}

func newEmailTestEnv(t *testing.T, smtpPort int) (*api.Server, http.Handler, *store.Memory, func(time.Duration)) {
	t.Helper()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	cfg, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	srv.SetSettings(cfg, map[string]string{
		"registration_policy": "open",
		"edit_window":         "",
		"cors_origin":         "*",
		"instance_url":        "http://127.0.0.1:8790",
		"smtp_enabled":        "true",
		"smtp_host":           "127.0.0.1",
		"smtp_port":           strconv.Itoa(smtpPort),
		"smtp_security":       "none",
		"smtp_username":       "",
		"smtp_password":       "",
		"smtp_from":           "no-reply@example.test",
	}, nil)
	advance := func(d time.Duration) { now = now.Add(d) }
	return srv, srv.Handler(), st, advance
}

func newEmailTestServer(t *testing.T, smtpPort int) (http.Handler, *store.Memory, func(time.Duration)) {
	t.Helper()
	_, h, st, advance := newEmailTestEnv(t, smtpPort)
	return h, st, advance
}

func TestAccountEmailVerificationAndLoginAlert(t *testing.T) {
	smtpSrv := startFakeSMTP(t)
	h, st, advance := newEmailTestServer(t, smtpSrv.port())
	_, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	// Empty status.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/email", nil, bobToken)
	if rec.Code != http.StatusOK || out["email"] != "" || out["verified"] != false {
		t.Fatalf("initial email status: %d %s", rec.Code, rec.Body.String())
	}
	// Validation.
	for _, bad := range []string{"", "not-an-email", "a@b", "user@example.com\r\nBcc: x", "user@example..com"} {
		if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": bad}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
			t.Fatalf("invalid email %q: %d %s", bad, rec.Code, rec.Body.String())
		}
	}

	// Request a verification code; address is normalized to lower case.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": " Bob@Example.COM "}, bobToken)
	if rec.Code != http.StatusOK || out["pending_email"] != "bob@example.com" || out["verified"] != false {
		t.Fatalf("request verification: %d %s", rec.Code, rec.Body.String())
	}
	msg := smtpSrv.waitMessage(t, 3*time.Second)
	if msg.From != "no-reply@example.test" || msg.To != "bob@example.com" {
		t.Fatalf("envelope = %s -> %s", msg.From, msg.To)
	}
	headers, body := decodeMailBody(t, msg.Data)
	if !strings.Contains(headers["subject"], "メールアドレス確認コード") || !strings.Contains(body, "KNOTIA") {
		t.Fatalf("verification mail = headers=%v body=%q", headers, body)
	}
	code := extractCode(t, body)

	// Immediate resend is cooled down.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob@example.com"}, bobToken)
	if rec.Code != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("resend cooldown: %d %s", rec.Code, rec.Body.String())
	}

	// Wrong code fails, correct code verifies.
	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/verify", map[string]any{"code": wrong}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_verification_code" {
		t.Fatalf("wrong code: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/verify", map[string]any{"code": code}, bobToken)
	if rec.Code != http.StatusOK || out["email"] != "bob@example.com" || out["verified"] != true || out["verified_at"] == nil {
		t.Fatalf("verify: %d %s", rec.Code, rec.Body.String())
	}
	// Already verified address cannot be re-submitted.
	if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob@example.com"}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("re-submit verified email: %d %s", rec.Code, rec.Body.String())
	}

	// Successful login sends a login alert email asynchronously.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	loginMsg := smtpSrv.waitMessage(t, 3*time.Second)
	if loginMsg.To != "bob@example.com" || loginMsg.From != "no-reply@example.test" {
		t.Fatalf("login mail envelope = %s -> %s", loginMsg.From, loginMsg.To)
	}
	loginHeaders, loginBody := decodeMailBody(t, loginMsg.Data)
	if !strings.Contains(loginHeaders["subject"], "ログイン通知") || !strings.Contains(loginBody, "パスワード") ||
		!strings.Contains(loginBody, "ログインがありました") || !strings.Contains(loginBody, "IP:") {
		t.Fatalf("login mail = headers=%v body=%q", loginHeaders, loginBody)
	}

	// Changing the email keeps the old verified address until the new code is confirmed.
	advance(31 * time.Second)
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob-new@example.com"}, bobToken)
	if rec.Code != http.StatusOK || out["pending_email"] != "bob-new@example.com" || out["email"] != "bob@example.com" || out["verified"] != true {
		t.Fatalf("change email request: %d %s", rec.Code, rec.Body.String())
	}
	changeMsg := smtpSrv.waitMessage(t, 3*time.Second)
	_, changeBody := decodeMailBody(t, changeMsg.Data)
	code2 := extractCode(t, changeBody)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/email", nil, bobToken)
	if rec.Code != http.StatusOK || out["email"] != "bob@example.com" || out["pending_email"] != "bob-new@example.com" {
		t.Fatalf("pending status: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/verify", map[string]any{"code": code2}, bobToken)
	if rec.Code != http.StatusOK || out["email"] != "bob-new@example.com" || out["verified"] != true {
		t.Fatalf("verify changed email: %d %s", rec.Code, rec.Body.String())
	}

	// Email state survives a snapshot round-trip.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	if rec, ok := loaded.GetAccountEmail(bobID); !ok || !rec.Verified || rec.Email != "bob-new@example.com" {
		t.Fatalf("reloaded email = %+v ok=%v", rec, ok)
	}

	// Removing the email clears the private record; login no longer sends mail.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/accounts/me/email", nil, bobToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete email: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/email", nil, bobToken)
	if rec.Code != http.StatusOK || out["email"] != "" || out["verified"] != false {
		t.Fatalf("email after delete: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+bobID, nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "bob-new@example.com") {
		t.Fatalf("email leaked in public account view: %d %s", rec.Code, rec.Body.String())
	}
	_ = aliceToken
}

func TestEmailRequiresSMTPConfigAndSettingsValidation(t *testing.T) {
	h, _, srv := newTestServer(t)
	cfg, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	srv.SetSettings(cfg, map[string]string{
		"registration_policy": "open",
		"edit_window":         "",
		"cors_origin":         "*",
		"smtp_enabled":        "false",
		"smtp_port":           "587",
		"smtp_security":       "starttls",
	}, nil)
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob@example.com"}, bobToken); rec.Code != http.StatusServiceUnavailable || errorCode(t, out) != "mail_not_configured" {
		t.Fatalf("disabled smtp: %d %s", rec.Code, rec.Body.String())
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin settings: %d %s", rec.Code, rec.Body.String())
	}
	foundGroup := false
	for _, raw := range out["groups"].([]any) {
		group := raw.(map[string]any)
		if group["name"] == "メール・SMTP" {
			foundGroup = true
			if items := group["items"].([]any); len(items) != 7 {
				t.Fatalf("smtp group items = %d", len(items))
			}
		}
	}
	if !foundGroup {
		t.Fatalf("メール・SMTP settings group missing")
	}
	// Port/security validation via admin settings PATCH.
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"smtp_port": "70000"}}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("invalid smtp port: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"smtp_security": "ssl3"}}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("invalid smtp security: %d %s", rec.Code, rec.Body.String())
	}
	// Enabling without a host remains not configured.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"smtp_enabled": "true", "smtp_port": "2525", "smtp_security": "none"}}, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("enable smtp without host: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob@example.com"}, bobToken); rec.Code != http.StatusServiceUnavailable || errorCode(t, out) != "mail_not_configured" {
		t.Fatalf("missing smtp host: %d %s", rec.Code, rec.Body.String())
	}
}
