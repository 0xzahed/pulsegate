package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pulsegate/internal/store"
)

func TestTelegram(t *testing.T) {
	var got map[string]any
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	s := &Sender{http: srv.Client(), telegramToken: "TOKEN", telegramBase: srv.URL}
	err := s.Send(context.Background(), store.AlertChannel{Type: "telegram", Target: "123"},
		Message{Kind: KindCritical, Subject: "api-2 is down", Lines: []string{"cause: <timeout>"}})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/botTOKEN/sendMessage" || got["chat_id"] != "123" {
		t.Fatalf("bad request %s %v", path, got)
	}
	if text := got["text"].(string); !strings.Contains(text, "[DOWN]") || !strings.Contains(text, "&lt;timeout&gt;") {
		t.Fatalf("text not escaped/labelled: %q", text)
	}
}

func TestTelegramError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"ok":false,"description":"chat not found"}`))
	}))
	defer srv.Close()
	s := &Sender{http: srv.Client(), telegramToken: "T", telegramBase: srv.URL}
	err := s.Send(context.Background(), store.AlertChannel{Type: "telegram", Target: "1"}, Message{Kind: KindTest})
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("want telegram error, got %v", err)
	}
}

func TestMissingConfig(t *testing.T) {
	s := &Sender{}
	if err := s.Send(context.Background(), store.AlertChannel{Type: "telegram", Target: "1"}, Message{}); err == nil {
		t.Fatal("telegram without token should fail")
	}
	if err := s.Send(context.Background(), store.AlertChannel{Type: "email", Target: "a@b.c"}, Message{}); err == nil {
		t.Fatal("email without smtp should fail")
	}
	s.smtpHost, s.smtpFrom = "h", "f@x"
	if err := s.Send(context.Background(), store.AlertChannel{Type: "email", Target: "a@b.c\r\nBcc: x"}, Message{}); err == nil {
		t.Fatal("header injection accepted")
	}
}

func TestMailflareSend(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/api/v1/send" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	s := &Sender{http: srv.Client(), mailflareURL: srv.URL, mailflareKey: "K", mailflareMailbox: "mb1", mailflareFrom: "alerts@example.com"}
	err := s.Send(context.Background(), store.AlertChannel{Type: "email", Target: "ops@example.com"},
		Message{Kind: KindCritical, Subject: "api-2 is down", Lines: []string{"a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer K" || got["mailboxId"] != "mb1" || got["to"] != "ops@example.com" || got["text"] != "a\nb" {
		t.Fatalf("bad request: auth=%q body=%v", auth, got)
	}
}

func TestMailflareErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"mailbox not found"}`))
	}))
	defer srv.Close()
	ch := store.AlertChannel{Type: "email", Target: "ops@example.com"}
	s := &Sender{http: srv.Client(), mailflareURL: srv.URL, mailflareKey: "K", mailflareMailbox: "x", mailflareFrom: "a@b.c"}
	if err := s.Send(context.Background(), ch, Message{}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("want 404 error, got %v", err)
	}
	s.mailflareKey = ""
	if err := s.Send(context.Background(), ch, Message{}); err == nil {
		t.Fatal("missing key should fail")
	}
	s = &Sender{http: srv.Client(), mailflareURL: srv.URL, mailflareKey: "K", mailflareMailbox: "x", mailflareFrom: "a@b.c"}
	if err := s.Send(context.Background(), store.AlertChannel{Type: "email", Target: "a@b.c,evil@x.y"}, Message{}); err == nil {
		t.Fatal("multiple recipients must be rejected")
	}
}
