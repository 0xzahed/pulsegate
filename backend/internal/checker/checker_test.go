package checker

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pulsegate/internal/store"
)

func mon(typ, target string) store.Monitor {
	return store.Monitor{ID: 7, Type: typ, Target: target, TimeoutMs: 500, ExpectedStatus: 200}
}

func TestHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte("all good"))
		case "/slow":
			time.Sleep(800 * time.Millisecond)
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	c := New()
	ctx := context.Background()

	if r := c.Run(ctx, mon("http", srv.URL+"/ok")); !r.OK || r.StatusCode != 200 || r.MonitorID != 7 || r.LatencyMs <= 0 {
		t.Fatalf("ok: %+v", r)
	}
	if r := c.Run(ctx, mon("http", srv.URL+"/bad")); r.OK || !strings.Contains(r.Error, "status 500") {
		t.Fatalf("500: %+v", r)
	}
	if r := c.Run(ctx, mon("http", srv.URL+"/slow")); r.OK || r.Error != "timeout" {
		t.Fatalf("timeout: %+v", r)
	}
	m := mon("http", srv.URL+"/ok")
	m.Keyword = "missing"
	if r := c.Run(ctx, m); r.OK || !strings.Contains(r.Error, "keyword") {
		t.Fatalf("keyword: %+v", r)
	}
	m.Keyword = "good"
	if r := c.Run(ctx, m); !r.OK {
		t.Fatalf("keyword found: %+v", r)
	}
}

func TestTCP(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	if r := New().Run(context.Background(), mon("tcp", addr)); !r.OK {
		t.Fatalf("open port: %+v", r)
	}
	ln.Close()
	if r := New().Run(context.Background(), mon("tcp", addr)); r.OK || r.Error != "connection refused" {
		t.Fatalf("closed port: %+v", r)
	}
}

func TestSSLSelfSignedFails(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	r := New().Run(context.Background(), mon("ssl", srv.URL))
	if r.OK || !strings.Contains(r.Error, "certificate") {
		t.Fatalf("self-signed cert should fail: %+v", r)
	}
}
