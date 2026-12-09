// Package alert delivers incident notifications to Telegram and email.
package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"

	"pulsegate/internal/store"
)

// Kinds of alert.
const (
	KindWarning  = "warning"
	KindCritical = "critical"
	KindResolved = "resolved"
	KindTest     = "test"
)

// Message is what gets sent.
type Message struct {
	Kind    string
	Subject string
	Lines   []string
}

// Sender delivers messages using credentials from the environment.
type Sender struct {
	http          *http.Client
	telegramToken string
	telegramBase  string
	smtpHost      string
	smtpPort      string
	smtpUser      string
	smtpPass      string
	smtpFrom      string

	// Mailflare (https://github.com/hieunc229/mailflare) is preferred for email when configured.
	mailflareURL     string
	mailflareKey     string
	mailflareMailbox string
	mailflareFrom    string
}

// FromEnv reads TELEGRAM_BOT_TOKEN, MAILFLARE_* and SMTP_* variables.
func FromEnv() *Sender {
	port := os.Getenv("SMTP_PORT")
	if port == "" {
		port = "587"
	}
	from := os.Getenv("SMTP_FROM")
	if from == "" {
		from = os.Getenv("SMTP_USER")
	}
	return &Sender{
		http:          &http.Client{Timeout: 10 * time.Second},
		telegramToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		telegramBase:  "https://api.telegram.org",
		smtpHost:      os.Getenv("SMTP_HOST"),
		smtpPort:      port,
		smtpUser:      os.Getenv("SMTP_USER"),
		smtpPass:      os.Getenv("SMTP_PASS"),
		smtpFrom:      from,

		mailflareURL:     strings.TrimRight(os.Getenv("MAILFLARE_URL"), "/"),
		mailflareKey:     os.Getenv("MAILFLARE_API_KEY"),
		mailflareMailbox: os.Getenv("MAILFLARE_MAILBOX_ID"),
		mailflareFrom:    os.Getenv("MAILFLARE_FROM"),
	}
}

// Send delivers m to one channel.
func (s *Sender) Send(ctx context.Context, ch store.AlertChannel, m Message) error {
	switch ch.Type {
	case "telegram":
		return s.telegram(ctx, ch.Target, m)
	case "email":
		if s.mailflareURL != "" {
			return s.mailflare(ctx, ch.Target, m)
		}
		return s.email(ch.Target, m)
	}
	return fmt.Errorf("unknown channel type %q", ch.Type)
}

func icon(kind string) string {
	switch kind {
	case KindCritical:
		return "[DOWN]"
	case KindWarning:
		return "[DEGRADED]"
	case KindResolved:
		return "[RESOLVED]"
	}
	return "[TEST]"
}

func (s *Sender) telegram(ctx context.Context, chatID string, m Message) error {
	if s.telegramToken == "" {
		return errors.New("TELEGRAM_BOT_TOKEN is not set on the pulse/api service")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<b>%s %s</b>\n", icon(m.Kind), html.EscapeString(m.Subject))
	for _, l := range m.Lines {
		b.WriteString(html.EscapeString(l) + "\n")
	}
	body, _ := json.Marshal(map[string]any{"chat_id": chatID, "text": b.String(), "parse_mode": "HTML", "disable_web_page_preview": true})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.telegramBase+"/bot"+s.telegramToken+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("telegram: %s", strings.ReplaceAll(err.Error(), s.telegramToken, "***"))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var e struct {
			Description string `json:"description"`
		}
		_ = json.NewDecoder(res.Body).Decode(&e)
		return fmt.Errorf("telegram: %d %s", res.StatusCode, e.Description)
	}
	return nil
}

// mailflare sends through a Mailflare instance's /api/v1/send endpoint.
func (s *Sender) mailflare(ctx context.Context, to string, m Message) error {
	if s.mailflareKey == "" || s.mailflareMailbox == "" || s.mailflareFrom == "" {
		return errors.New("MAILFLARE_API_KEY, MAILFLARE_MAILBOX_ID and MAILFLARE_FROM must all be set when MAILFLARE_URL is set")
	}
	if strings.ContainsAny(to, "\r\n,") || !strings.Contains(to, "@") {
		return errors.New("invalid email address")
	}
	body, _ := json.Marshal(map[string]any{
		"mailboxId": s.mailflareMailbox,
		"from":      s.mailflareFrom,
		"to":        to,
		"subject":   icon(m.Kind) + " " + strings.ReplaceAll(m.Subject, "\n", " "),
		"text":      strings.Join(m.Lines, "\n"),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.mailflareURL+"/api/v1/send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.mailflareKey)
	res, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("mailflare: %s", strings.ReplaceAll(err.Error(), s.mailflareKey, "***"))
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var e struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(res.Body).Decode(&e)
		detail := e.Error
		if detail == "" {
			detail = e.Message
		}
		return fmt.Errorf("mailflare: %d %s", res.StatusCode, detail)
	}
	return nil
}

func (s *Sender) email(to string, m Message) error {
	if s.smtpHost == "" || s.smtpFrom == "" {
		return errors.New("email is not configured: set MAILFLARE_URL (with key, mailbox and from) or SMTP_HOST and SMTP_FROM on the pulse/api service")
	}
	if strings.ContainsAny(to, "\r\n") || !strings.Contains(to, "@") {
		return errors.New("invalid email address")
	}
	subject := icon(m.Kind) + " " + m.Subject
	var b strings.Builder
	fmt.Fprintf(&b, "From: PulseGate <%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n",
		s.smtpFrom, to, strings.ReplaceAll(subject, "\n", " "))
	for _, l := range m.Lines {
		b.WriteString(l + "\r\n")
	}
	var auth smtp.Auth
	if s.smtpUser != "" {
		auth = smtp.PlainAuth("", s.smtpUser, s.smtpPass, s.smtpHost)
	}
	return smtp.SendMail(net.JoinHostPort(s.smtpHost, s.smtpPort), auth, s.smtpFrom, []string{to}, []byte(b.String()))
}
