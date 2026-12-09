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
