// Package mail sends simple UTF-8 plain-text emails over SMTP with optional
// STARTTLS, implicit TLS and password authentication.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	stdmail "net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Config describes an SMTP server and sender.
type Config struct {
	Host     string
	Port     int
	Security string // starttls (default) | tls | none
	Username string
	Password string
	From     string
	Timeout  time.Duration
}

// Message is a plain-text email.
type Message struct {
	To      string
	Subject string
	Text    string
}

// Validate checks that the configuration is usable.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Host) == "" || c.Port < 1 || c.Port > 65535 {
		return errors.New("mail: host and port are required")
	}
	switch strings.ToLower(strings.TrimSpace(c.Security)) {
	case "", "starttls", "tls", "none":
	default:
		return errors.New("mail: security must be starttls, tls or none")
	}
	if _, err := stdmail.ParseAddress(strings.TrimSpace(c.From)); err != nil {
		return fmt.Errorf("mail: invalid from address: %w", err)
	}
	return nil
}

func validateHeaderValue(value string) error {
	if strings.ContainsAny(value, "\r\n") {
		return errors.New("mail: header value contains a newline")
	}
	return nil
}

// buildMessage formats an RFC 5322 plain-text message and returns the raw
// bytes plus envelope sender/recipient addresses.
func buildMessage(from string, now time.Time, msg Message) ([]byte, string, string, error) {
	from = strings.TrimSpace(from)
	to := strings.TrimSpace(msg.To)
	if err := validateHeaderValue(from); err != nil {
		return nil, "", "", err
	}
	if err := validateHeaderValue(to); err != nil {
		return nil, "", "", err
	}
	if err := validateHeaderValue(msg.Subject); err != nil {
		return nil, "", "", err
	}
	fromAddr, err := stdmail.ParseAddress(from)
	if err != nil {
		return nil, "", "", fmt.Errorf("mail: invalid from address: %w", err)
	}
	toAddr, err := stdmail.ParseAddress(to)
	if err != nil {
		return nil, "", "", fmt.Errorf("mail: invalid recipient address: %w", err)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", fromAddr.String())
	fmt.Fprintf(&b, "To: %s\r\n", toAddr.String())
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", msg.Subject))
	fmt.Fprintf(&b, "Date: %s\r\n", now.UTC().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(msg.Text))
	for len(encoded) > 76 {
		b.WriteString(encoded[:76])
		b.WriteString("\r\n")
		encoded = encoded[76:]
	}
	if encoded != "" {
		b.WriteString(encoded)
		b.WriteString("\r\n")
	}
	return b.Bytes(), fromAddr.Address, toAddr.Address, nil
}

// Send delivers msg through the configured SMTP server. The whole operation is
// bounded by ctx and the configured timeout.
func Send(ctx context.Context, cfg Config, msg Message) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	now := time.Now()
	if deadline, ok := ctx.Deadline(); ok {
		now = deadline.Add(-time.Second)
	}
	data, fromAddr, toAddr, err := buildMessage(cfg.From, now, msg)
	if err != nil {
		return err
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	addr := net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(cfg.Port))
	security := strings.ToLower(strings.TrimSpace(cfg.Security))
	if security == "" {
		security = "starttls"
	}
	dialer := &net.Dialer{Timeout: timeout}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("mail: dial: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(deadline)
	} else {
		_ = raw.SetDeadline(time.Now().Add(timeout))
	}
	tlsConfig := &tls.Config{ServerName: strings.TrimSpace(cfg.Host), MinVersion: tls.VersionTLS12}
	var conn net.Conn = raw
	if security == "tls" {
		tlsConn := tls.Client(raw, tlsConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return fmt.Errorf("mail: tls handshake: %w", err)
		}
		conn = tlsConn
	}
	client, err := smtp.NewClient(conn, strings.TrimSpace(cfg.Host))
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("mail: smtp client: %w", err)
	}
	defer client.Close()
	if security == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("mail: server does not support STARTTLS")
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("mail: starttls: %w", err)
		}
	}
	if strings.TrimSpace(cfg.Username) != "" {
		if ok, _ := client.Extension("AUTH"); !ok {
			return errors.New("mail: server does not support AUTH")
		}
		if err := client.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, strings.TrimSpace(cfg.Host))); err != nil {
			return fmt.Errorf("mail: auth: %w", err)
		}
	}
	if err := client.Mail(fromAddr); err != nil {
		return fmt.Errorf("mail: MAIL FROM: %w", err)
	}
	if err := client.Rcpt(toAddr); err != nil {
		return fmt.Errorf("mail: RCPT TO: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("mail: DATA: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("mail: write data: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: finish data: %w", err)
	}
	return client.Quit()
}
