package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pulsegate/internal/config"
	"pulsegate/internal/store"
)

func backendServer(name string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, name+" "+r.URL.Path)
	}))
}

func gw(t *testing.T, pools []store.Pool) *Gateway {
	t.Helper()
	cfg := config.Default().Gateway
	cfg.RetryAttempts = 1
	g := New(cfg, time.Minute)
	if err := g.Load(pools); err != nil {
		t.Fatal(err)
	}
	return g
}

func do(g *Gateway, method, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	g.ServeHTTP(rr, httptest.NewRequest(method, path, nil))
	return rr
}

func TestRoutingByPrefix(t *testing.T) {
	api, web := backendServer("api"), backendServer("web")
	defer api.Close()
	defer web.Close()
	g := gw(t, []store.Pool{
		{ID: 1, Name: "web", PathPrefix: "/", Algorithm: "round_robin", Backends: []store.Backend{{ID: 1, Name: "w1", URL: web.URL, Weight: 1, Enabled: true}}},
		{ID: 2, Name: "api", PathPrefix: "/api", Algorithm: "adaptive", Backends: []store.Backend{{ID: 2, Name: "a1", URL: api.URL, Weight: 1, Enabled: true}}},
	})
	cases := map[string]string{"/api/users": "api /api/users", "/api": "api /api", "/apix": "web /apix", "/": "web /"}
	for path, want := range cases {
		rr := do(g, "GET", path)
		if rr.Body.String() != want {
			t.Errorf("%s: got %q want %q", path, rr.Body.String(), want)
		}
		if rr.Header().Get(HeaderRequestID) == "" || rr.Header().Get(HeaderBackend) == "" {
			t.Errorf("%s: missing gateway headers %v", path, rr.Header())
		}
	}
}

func TestRetryOnDeadBackend(t *testing.T) {
	live := backendServer("live")
	defer live.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close() // connection refused from now on

	g := gw(t, []store.Pool{{ID: 1, Name: "p", PathPrefix: "/", Algorithm: "round_robin", Backends: []store.Backend{
		{ID: 1, Name: "dead", URL: deadURL, Weight: 1, Enabled: true},
		{ID: 2, Name: "live", URL: live.URL, Weight: 1, Enabled: true},
	}}})
	for i := 0; i < 20; i++ {
		rr := do(g, "GET", "/x")
		if rr.Code != 200 || !strings.HasPrefix(rr.Body.String(), "live") {
			t.Fatalf("request %d: %d %s", i, rr.Code, rr.Body.String())
		}
	}
	if !g.Backends()[0].Ejected(time.Now()) {
		t.Fatal("dead backend should be ejected after repeated failures")
	}
}

func TestPostIsNotRetried(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	live := backendServer("live")
	defer live.Close()
	g := gw(t, []store.Pool{{ID: 1, Name: "p", PathPrefix: "/", Algorithm: "round_robin", Backends: []store.Backend{
		{ID: 1, Name: "dead", URL: deadURL, Weight: 1, Enabled: true},
		{ID: 2, Name: "live", URL: live.URL, Weight: 1, Enabled: true},
	}}})
	saw502 := false
	for i := 0; i < 4; i++ {
		rr := httptest.NewRecorder()
		g.ServeHTTP(rr, httptest.NewRequest("POST", "/x", strings.NewReader("body")))
		if rr.Code == http.StatusBadGateway {
			saw502 = true
		}
	}
	if !saw502 {
		t.Fatal("a POST to the dead backend should fail instead of being retried")
	}
}

func TestAllDown503(t *testing.T) {
	g := gw(t, []store.Pool{{ID: 1, Name: "p", PathPrefix: "/", Algorithm: "adaptive", Backends: []store.Backend{
		{ID: 1, Name: "off", URL: "http://127.0.0.1:1", Weight: 1, Enabled: false},
	}}})
	if rr := do(g, "GET", "/"); rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d", rr.Code)
	}
}

func TestNoRoute(t *testing.T) {
	g := gw(t, []store.Pool{{ID: 1, Name: "api", PathPrefix: "/api", Algorithm: "adaptive"}})
	if rr := do(g, "GET", "/other"); rr.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rr.Code)
	}
}

func TestRateLimit(t *testing.T) {
	s := backendServer("s")
	defer s.Close()
	cfg := config.Default().Gateway
	cfg.RateLimit = config.RateLimit{RPS: 1, Burst: 3}
	g := New(cfg, time.Minute)
	_ = g.Load([]store.Pool{{ID: 1, Name: "p", PathPrefix: "/", Algorithm: "round_robin", Backends: []store.Backend{{ID: 1, Name: "s", URL: s.URL, Weight: 1, Enabled: true}}}})
	codes := []int{}
	for i := 0; i < 5; i++ {
		codes = append(codes, do(g, "GET", "/").Code)
	}
	if codes[2] != 200 || codes[3] != 429 {
		t.Fatalf("burst of 3 then 429 expected, got %v", codes)
	}
}

func TestReloadKeepsState(t *testing.T) {
	s := backendServer("s")
	defer s.Close()
	pools := []store.Pool{{ID: 1, Name: "p", PathPrefix: "/", Algorithm: "round_robin", Backends: []store.Backend{{ID: 1, Name: "s", URL: s.URL, Weight: 1, Enabled: true}}}}
	g := gw(t, pools)
	b := g.Backends()[0]
	b.SetHealth(store.Health{BackendID: 1, State: store.StateDegraded, Score: 40})
	_ = g.Load(pools)
	if g.Backends()[0] != b {
		t.Fatal("unchanged backend was replaced")
	}
	pools[0].Backends[0].Weight = 5
	_ = g.Load(pools)
	if nb := g.Backends()[0]; nb == b || nb.Health().Score != 40 || nb.Weight != 5 {
		t.Fatal("changed backend should be rebuilt with its health carried over")
	}
}

func TestSnapshotShares(t *testing.T) {
	a, b := backendServer("a"), backendServer("b")
	defer a.Close()
	defer b.Close()
	g := gw(t, []store.Pool{{ID: 1, Name: "p", PathPrefix: "/", Algorithm: "round_robin", Backends: []store.Backend{
		{ID: 1, Name: "a", URL: a.URL, Weight: 1, Enabled: true}, {ID: 2, Name: "b", URL: b.URL, Weight: 1, Enabled: true}}}})
	for i := 0; i < 40; i++ {
		do(g, "GET", "/")
	}
	tick := g.Snapshot(time.Now().Add(time.Second), 5)
	if tick.Total.RPS == 0 || len(tick.Backends) != 2 || tick.Backends[0].Share != 0.5 {
		t.Fatalf("bad snapshot %+v", tick)
	}
	if p := g.Passive(time.Now().Add(time.Second)); len(p) != 2 || p[0].Requests != 20 {
		t.Fatalf("bad passive %+v", p)
	}
}

func TestQuantile(t *testing.T) {
	var w Window
	now := time.Unix(1000, 0)
	for i := 0; i < 95; i++ {
		w.Record(now, 10*time.Millisecond, false)
	}
	for i := 0; i < 5; i++ {
		w.Record(now, 900*time.Millisecond, true)
	}
	s := w.Snapshot(now.Add(time.Second), 5)
	if s.Requests != 100 || s.ErrorRate != 0.05 {
		t.Fatalf("counts wrong: %+v", s)
	}
	if s.P50Ms < 7 || s.P50Ms > 10 || s.P95Ms > 10 {
		t.Fatalf("quantiles wrong: %+v", s)
	}
}
