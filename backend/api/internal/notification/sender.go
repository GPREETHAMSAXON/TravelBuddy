package notification

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMS sends a text message to an E.164 number.
type SMS interface {
	SendSMS(ctx context.Context, toE164, message string) error
}

// Email sends a plain-text email.
type Email interface {
	SendEmail(ctx context.Context, to, subject, body string) error
}

// LogSender writes messages to the log instead of delivering them. It is for
// local development only: configuration refuses it in production because
// the messages contain one-time codes.
type LogSender struct{ Log *slog.Logger }

// SendSMS implements SMS.
func (l LogSender) SendSMS(_ context.Context, to, msg string) error {
	l.Log.Warn("DEV SMS (not delivered)", "to", to, "message", msg)
	return nil
}

// SendEmail implements Email.
func (l LogSender) SendEmail(_ context.Context, to, subject, body string) error {
	l.Log.Warn("DEV EMAIL (not delivered)", "to", to, "subject", subject, "body", body)
	return nil
}

// SMTPSender delivers email over SMTP with mandatory STARTTLS. Amazon SES
// exposes SMTP on port 587, so this works with SES without an AWS SDK.
type SMTPSender struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string // e.g. "TravelBuddy <no-reply@travelbuddy.app>"
	Timeout  time.Duration
}

var errHeaderInjection = errors.New("email header contains a line break")

// SendEmail implements Email.
func (s SMTPSender) SendEmail(ctx context.Context, to, subject, body string) error {
	msg, err := buildMessage(s.From, to, subject, body, time.Now())
	if err != nil {
		return err
	}
	timeout := s.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	addr := net.JoinHostPort(s.Host, fmt.Sprint(s.Port))
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("smtp hello: %w", err)
	}
	defer c.Close()

	if ok, _ := c.Extension("STARTTLS"); !ok {
		return errors.New("smtp server does not offer STARTTLS; refusing to send in plain text")
	}
	if err := c.StartTLS(&tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}); err != nil {
		return fmt.Errorf("smtp starttls: %w", err)
	}
	if s.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	fromAddr := s.From
	if i := strings.LastIndexByte(fromAddr, '<'); i >= 0 {
		fromAddr = strings.TrimSuffix(fromAddr[i+1:], ">")
	}
	if err := c.Mail(fromAddr); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp rcpt: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	return c.Quit()
}

// buildMessage renders an RFC 5322 message. Header values are checked for
// line breaks so user-controlled input cannot inject headers.
func buildMessage(from, to, subject, body string, now time.Time) ([]byte, error) {
	for _, v := range []string{from, to, subject} {
		if strings.ContainsAny(v, "\r\n") {
			return nil, errHeaderInjection
		}
	}
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + now.UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n"))
	b.WriteString("\r\n")
	return []byte(b.String()), nil
}
