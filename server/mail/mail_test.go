package mail

import (
	"encoding/base64"
	"mime"
	"strings"
	"testing"
	"time"
)

func TestConfigValidate(t *testing.T) {
	valid := Config{Host: "smtp.example.com", Port: 587, Security: "starttls", From: "no-reply@example.com"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for _, bad := range []Config{
		{Host: "", Port: 587, Security: "starttls", From: "no-reply@example.com"},
		{Host: "smtp.example.com", Port: 0, Security: "starttls", From: "no-reply@example.com"},
		{Host: "smtp.example.com", Port: 587, Security: "ssl3", From: "no-reply@example.com"},
		{Host: "smtp.example.com", Port: 587, Security: "none", From: "not-an-address"},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("invalid config accepted: %+v", bad)
		}
	}
}

func TestBuildMessage(t *testing.T) {
	raw, from, to, err := buildMessage("KNOTIA <no-reply@example.com>", time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC), Message{
		To:      "bob@example.com",
		Subject: "ログイン通知",
		Text:    "こんにちは\n確認してください",
	})
	if err != nil {
		t.Fatalf("buildMessage: %v", err)
	}
	if from != "no-reply@example.com" || to != "bob@example.com" {
		t.Fatalf("envelope = %s / %s", from, to)
	}
	parts := strings.SplitN(string(raw), "\r\n\r\n", 2)
	if len(parts) != 2 {
		t.Fatalf("missing header/body split: %q", string(raw))
	}
	if !strings.Contains(parts[0], "Subject: ") {
		t.Fatalf("missing subject header: %s", parts[0])
	}
	var subjectVal string
	for _, line := range strings.Split(parts[0], "\r\n") {
		if strings.HasPrefix(line, "Subject: ") {
			subjectVal = strings.TrimPrefix(line, "Subject: ")
		}
	}
	decodedSubject, err := new(mime.WordDecoder).DecodeHeader(subjectVal)
	if err != nil || decodedSubject != "ログイン通知" {
		t.Fatalf("subject = %q err=%v", decodedSubject, err)
	}
	bodyBytes, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(parts[1], "\r\n", ""))
	if err != nil || string(bodyBytes) != "こんにちは\n確認してください" {
		t.Fatalf("body = %q err=%v", string(bodyBytes), err)
	}

	if _, _, _, err := buildMessage("no-reply@example.com", time.Now(), Message{To: "bob@example.com", Subject: "bad\r\nBcc: x", Text: "x"}); err == nil {
		t.Fatalf("header injection subject accepted")
	}
	if _, _, _, err := buildMessage("no-reply@example.com", time.Now(), Message{To: "bob@example.com\r\nBcc: x@example.com", Subject: "ok", Text: "x"}); err == nil {
		t.Fatalf("header injection recipient accepted")
	}
}
