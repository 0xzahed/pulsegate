package api

import (
	"fmt"

	"github.com/go-chi/chi/v5"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"pulsegate/internal/alert"
	"pulsegate/internal/proxy"
	"pulsegate/internal/store"
)

// ---------- validation ----------

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,47}$`)
var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)

func validName(n string) error {
	if !nameRe.MatchString(n) {
		return fmt.Errorf("name must be 1-48 characters: letters, digits, space, dot, dash or underscore")
	}
	return nil
}

func validHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("url must be an http:// or https:// address")
	}
	return nil
}

func validPrefix(p string) error {
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, " ?#") || len(p) > 64 {
		return fmt.Errorf("path_prefix must start with / and contain no spaces, ? or #")
	}
	return nil
}

func validMonitor(m *store.Monitor) error {
	if err := validName(m.Name); err != nil {
		return err
	}
	m.Target = strings.TrimSpace(m.Target)
	switch m.Type {
	case "http":
		if err := validHTTPURL(m.Target); err != nil {
			return err
		}
	case "tcp":
		if _, port, err := net.SplitHostPort(m.Target); err != nil || port == "" {
			return fmt.Errorf("tcp target must be host:port")
		}
	case "ssl":
		host := m.Target
		if u, err := url.Parse(m.Target); err == nil && u.Host != "" {
			host = u.Host
		}
		if host == "" || strings.ContainsAny(host, " /") {
			return fmt.Errorf("ssl target must be a hostname or https:// url")
		}
	default:
		return fmt.Errorf("type must be http, tcp or ssl")
	}
	if m.IntervalSec < 5 || m.IntervalSec > 3600 {
		return fmt.Errorf("interval_sec must be 5..3600")
	}
	if m.TimeoutMs < 100 || m.TimeoutMs >= m.IntervalSec*1000 {
		return fmt.Errorf("timeout_ms must be at least 100 and shorter than the interval")
	}
	if m.Type == "http" && (m.ExpectedStatus < 100 || m.ExpectedStatus > 599) {
		return fmt.Errorf("expected_status must be 100..599")
	}
	if len(m.Keyword) > 200 {
		return fmt.Errorf("keyword is too long")
	}
	return nil
}

// ---------- overview & live ----------

type liveBackend struct {
	store.Backend
	Pool   string        `json:"pool"`
	Health *store.Health `json:"health"`
	Chaos  *store.Chaos  `json:"chaos"`
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var tick proxy.Tick
	gatewayUp, _ := s.rdb.GatewayStats(ctx, &tick)
	backends, err := s.db.ListBackends(ctx)
	if err != nil {
		storeError(w, err)
		return
	}
	ids := make([]int, len(backends))
	for i, b := range backends {
		ids[i] = b.ID
	}
	hs, _ := s.rdb.GetHealth(ctx, ids)
	counts := map[string]int{store.StateHealthy: 0, store.StateDegraded: 0, store.StateDown: 0, store.StateRecovering: 0, store.StateUnknown: 0}
	for _, b := range backends {
		if !b.Enabled {
			continue
		}
		st := store.StateUnknown
		if h, ok := hs[b.ID]; ok {
			st = h.State
		}
		counts[st]++
	}
	open, err := s.db.ListIncidents(ctx, "open", 20)
	if err != nil {
		storeError(w, err)
		return
	}
	monitors, _ := s.db.ListMonitors(ctx)
	writeJSON(w, 200, map[string]any{
		"gateway_up":     gatewayUp,
		"traffic":        tick,
		"backend_states": counts,
		"backend_count":  len(backends),
		"monitor_count":  len(monitors),
		"open_incidents": open,
	})
}

// live returns everything a dashboard needs to draw before the first WebSocket tick.
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pools, err := s.db.ListPools(ctx)
	if err != nil {
		storeError(w, err)
		return
	}
	var ids []int
	for _, p := range pools {
		for _, b := range p.Backends {
			ids = append(ids, b.ID)
		}
	}
	hs, _ := s.rdb.GetHealth(ctx, ids)
	out := []liveBackend{}
	for _, p := range pools {
		for _, b := range p.Backends {
			lb := liveBackend{Backend: b, Pool: p.Name}
			if h, ok := hs[b.ID]; ok {
				lb.Health = &h
			}
			if c, ok, _ := s.rdb.GetChaos(ctx, b.URL); ok {
				lb.Chaos = &c
			}
			out = append(out, lb)
		}
	}
	var tick proxy.Tick
	ok, _ := s.rdb.GatewayStats(ctx, &tick)
	var tickOut any
	if ok {
		tickOut = tick
	}
	writeJSON(w, 200, map[string]any{"pools": pools, "backends": out, "tick": tickOut})
}

func (s *Server) gatewayMetrics(w http.ResponseWriter, r *http.Request) {
	from, to, step := timeRange(r, time.Hour)
	ms, err := s.db.GatewayMetrics(r.Context(), from, to, step)
	if err != nil {
		storeError(w, err)
		return
	}
	if ms == nil {
		ms = []store.GatewayMetric{}
	}
	writeJSON(w, 200, map[string]any{"from": from, "to": to, "step": step.String(), "points": ms})
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.ListActivity(r.Context(), 50)
	if err != nil {
		storeError(w, err)
		return
	}
	if list == nil {
		list = []store.Activity{}
	}
	writeJSON(w, 200, list)
}

// ---------- pools ----------

type poolIn struct {
	Name       *string `json:"name"`
	PathPrefix *string `json:"path_prefix"`
	Algorithm  *string `json:"algorithm"`
}

func (s *Server) listPools(w http.ResponseWriter, r *http.Request) {
	pools, err := s.db.ListPools(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, 200, pools)
}

func (s *Server) applyPool(p *store.Pool, in poolIn) error {
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if in.PathPrefix != nil {
		p.PathPrefix = strings.TrimSpace(*in.PathPrefix)
	}
	if in.Algorithm != nil {
		p.Algorithm = *in.Algorithm
	}
	if err := validName(p.Name); err != nil {
		return err
	}
	if err := validPrefix(p.PathPrefix); err != nil {
		return err
	}
	if !store.ValidAlgorithm(p.Algorithm) {
		return fmt.Errorf("algorithm must be round_robin, least_conn, weighted or adaptive")
	}
	return nil
}

func (s *Server) createPool(w http.ResponseWriter, r *http.Request) {
	var in poolIn
	if !decode(w, r, &in) {
		return
	}
	p := store.Pool{PathPrefix: "/", Algorithm: store.AlgoAdaptive}
	if err := s.applyPool(&p, in); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	created, err := s.db.CreatePool(r.Context(), p.Name, p.PathPrefix, p.Algorithm)
	if err != nil {
		storeError(w, err)
		return
	}
	s.changed(r.Context(), fmt.Sprintf("Pool %s created (%s, %s)", created.Name, created.PathPrefix, created.Algorithm))
	writeJSON(w, 201, created)
}

func (s *Server) updatePool(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	var in poolIn
	if !decode(w, r, &in) {
		return
	}
	p, err := s.db.GetPool(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	oldAlgo := p.Algorithm
	if err := s.applyPool(&p, in); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	if err := s.db.UpdatePool(r.Context(), id, p.Name, p.PathPrefix, p.Algorithm); err != nil {
		storeError(w, err)
		return
	}
	msg := fmt.Sprintf("Pool %s updated", p.Name)
	if oldAlgo != p.Algorithm {
		msg = fmt.Sprintf("Pool %s switched from %s to %s", p.Name, oldAlgo, p.Algorithm)
	}
	s.changed(r.Context(), msg)
	p, _ = s.db.GetPool(r.Context(), id)
	writeJSON(w, 200, p)
}

func (s *Server) deletePool(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.db.GetPool(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.db.DeletePool(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	s.changed(r.Context(), fmt.Sprintf("Pool %s deleted", p.Name))
	w.WriteHeader(204)
}

// ---------- backends ----------

type backendIn struct {
	Name    *string `json:"name"`
	URL     *string `json:"url"`
	Weight  *int    `json:"weight"`
	Enabled *bool   `json:"enabled"`
}

func applyBackend(b *store.Backend, in backendIn) error {
	if in.Name != nil {
		b.Name = strings.TrimSpace(*in.Name)
	}
	if in.URL != nil {
		b.URL = strings.TrimRight(strings.TrimSpace(*in.URL), "/")
	}
	if in.Weight != nil {
		b.Weight = *in.Weight
	}
	if in.Enabled != nil {
		b.Enabled = *in.Enabled
	}
	if err := validName(b.Name); err != nil {
		return err
	}
	if err := validHTTPURL(b.URL); err != nil {
		return err
	}
	if b.Weight < 1 || b.Weight > 100 {
		return fmt.Errorf("weight must be 1..100")
	}
	return nil
}

func (s *Server) createBackend(w http.ResponseWriter, r *http.Request) {
	poolID, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	pool, err := s.db.GetPool(r.Context(), poolID)
	if err != nil {
		storeError(w, err)
		return
	}
	var in backendIn
	if !decode(w, r, &in) {
		return
	}
	b := store.Backend{PoolID: poolID, Weight: 1, Enabled: true}
	if err := applyBackend(&b, in); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	created, err := s.db.CreateBackend(r.Context(), b, s.healthDefaults())
	if err != nil {
		storeError(w, err)
		return
	}
	s.changed(r.Context(), fmt.Sprintf("Backend %s added to pool %s", created.Name, pool.Name))
	writeJSON(w, 201, created)
}

func (s *Server) healthDefaults() store.HealthCheckDefaults {
	h := s.cfg.Health
	return store.HealthCheckDefaults{Path: h.Path, IntervalSec: int(h.Interval.Seconds()), TimeoutMs: int(h.Timeout.Milliseconds())}
}

func (s *Server) getBackend(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	b, err := s.db.GetBackend(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	pool, _ := s.db.GetPool(r.Context(), b.PoolID)
	lb := liveBackend{Backend: b, Pool: pool.Name}
	if hs, err := s.rdb.GetHealth(r.Context(), []int{id}); err == nil {
		if h, ok := hs[id]; ok {
			lb.Health = &h
		}
	}
	if c, ok, _ := s.rdb.GetChaos(r.Context(), b.URL); ok {
		lb.Chaos = &c
	}
	writeJSON(w, 200, lb)
}

func (s *Server) updateBackend(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	var in backendIn
	if !decode(w, r, &in) {
		return
	}
	b, err := s.db.GetBackend(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	before := b
	if err := applyBackend(&b, in); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	if err := s.db.UpdateBackend(r.Context(), b); err != nil {
		storeError(w, err)
		return
	}
	if b.URL != before.URL && b.MonitorID != nil {
		// keep the health check pointed at the new address
		if m, err := s.db.GetMonitor(r.Context(), *b.MonitorID); err == nil {
			m.Target = b.URL + s.cfg.Health.Path
			_ = s.db.UpdateMonitor(r.Context(), m)
		}
	}
	var parts []string
	if before.Enabled != b.Enabled {
		parts = append(parts, map[bool]string{true: "enabled", false: "disabled"}[b.Enabled])
	}
	if before.Weight != b.Weight {
		parts = append(parts, fmt.Sprintf("weight %d to %d", before.Weight, b.Weight))
	}
	if before.URL != b.URL {
		parts = append(parts, "url changed")
	}
	if before.Name != b.Name {
		parts = append(parts, "renamed from "+before.Name)
	}
	msg := "Backend " + b.Name + " updated"
	if len(parts) > 0 {
		msg = "Backend " + b.Name + ": " + strings.Join(parts, ", ")
	}
	s.changed(r.Context(), msg)
	b, _ = s.db.GetBackend(r.Context(), id)
	writeJSON(w, 200, b)
}

func (s *Server) deleteBackend(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	b, err := s.db.GetBackend(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.db.DeleteBackend(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	_ = s.rdb.ClearChaos(r.Context(), b.URL)
	s.changed(r.Context(), fmt.Sprintf("Backend %s removed", b.Name))
	w.WriteHeader(204)
}

func (s *Server) backendMetrics(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	from, to, step := timeRange(r, time.Hour)
	ms, err := s.db.BackendMetrics(r.Context(), id, from, to, step)
	if err != nil {
		storeError(w, err)
		return
	}
	if ms == nil {
		ms = []store.BackendMetric{}
	}
	writeJSON(w, 200, map[string]any{"from": from, "to": to, "step": step.String(), "points": ms})
}

// ---------- monitors ----------

type monitorOut struct {
	store.Monitor
	Health *store.Health      `json:"health"`
	Last   *store.CheckResult `json:"last_result"`
	Uptime store.Uptime       `json:"uptime"`
}

type monitorIn struct {
	Name           *string `json:"name"`
	Type           *string `json:"type"`
	Target         *string `json:"target"`
	IntervalSec    *int    `json:"interval_sec"`
	TimeoutMs      *int    `json:"timeout_ms"`
	ExpectedStatus *int    `json:"expected_status"`
	Keyword        *string `json:"keyword"`
	Enabled        *bool   `json:"enabled"`
}

func applyMonitor(m *store.Monitor, in monitorIn) {
	if in.Name != nil {
		m.Name = strings.TrimSpace(*in.Name)
	}
	if in.Type != nil {
		m.Type = *in.Type
	}
	if in.Target != nil {
		m.Target = *in.Target
	}
	if in.IntervalSec != nil {
		m.IntervalSec = *in.IntervalSec
	}
	if in.TimeoutMs != nil {
		m.TimeoutMs = *in.TimeoutMs
	}
	if in.ExpectedStatus != nil {
		m.ExpectedStatus = *in.ExpectedStatus
	}
	if in.Keyword != nil {
		m.Keyword = *in.Keyword
	}
	if in.Enabled != nil {
		m.Enabled = *in.Enabled
	}
}

func (s *Server) monitorsOut(r *http.Request, list []store.Monitor) []monitorOut {
	ctx := r.Context()
	ids := make([]int, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	hs, _ := s.rdb.GetMonitorHealth(ctx, ids)
	last, _ := s.db.LastResults(ctx)
	up, _ := s.db.UptimeAll(ctx)
	out := make([]monitorOut, len(list))
	for i, m := range list {
		o := monitorOut{Monitor: m, Uptime: store.Uptime{H24: -1, D7: -1, D30: -1}}
		if h, ok := hs[m.ID]; ok {
			o.Health = &h
		}
		if l, ok := last[m.ID]; ok {
			o.Last = &l
		}
		if u, ok := up[m.ID]; ok {
			o.Uptime = u
		}
		out[i] = o
	}
	return out
}

func (s *Server) listMonitors(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.ListMonitors(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, 200, s.monitorsOut(r, list))
}

func (s *Server) getMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	m, err := s.db.GetMonitor(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, 200, s.monitorsOut(r, []store.Monitor{m})[0])
}

func (s *Server) createMonitor(w http.ResponseWriter, r *http.Request) {
	var in monitorIn
	if !decode(w, r, &in) {
		return
	}
	m := store.Monitor{Type: "http", IntervalSec: 30, TimeoutMs: 5000, ExpectedStatus: 200, Enabled: true}
	applyMonitor(&m, in)
	if err := validMonitor(&m); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	created, err := s.db.CreateMonitor(r.Context(), m)
	if err != nil {
		storeError(w, err)
		return
	}
	s.changed(r.Context(), fmt.Sprintf("Monitor %s created (%s %s)", created.Name, created.Type, created.Target))
	writeJSON(w, 201, created)
}

func (s *Server) updateMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	var in monitorIn
	if !decode(w, r, &in) {
		return
	}
	m, err := s.db.GetMonitor(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if m.BackendID != nil && (in.Type != nil || in.Target != nil || in.Name != nil || in.Enabled != nil) {
		writeError(w, 422, "managed", "this monitor belongs to a backend; change the backend instead (only interval, timeout and keyword can be edited here)")
		return
	}
	applyMonitor(&m, in)
	if err := validMonitor(&m); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	if err := s.db.UpdateMonitor(r.Context(), m); err != nil {
		storeError(w, err)
		return
	}
	s.changed(r.Context(), fmt.Sprintf("Monitor %s updated", m.Name))
	writeJSON(w, 200, m)
}

func (s *Server) deleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	m, err := s.db.GetMonitor(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if m.BackendID != nil {
		writeError(w, 422, "managed", "this monitor belongs to a backend; remove the backend instead")
		return
	}
	if err := s.db.DeleteMonitor(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	s.changed(r.Context(), fmt.Sprintf("Monitor %s deleted", m.Name))
	w.WriteHeader(204)
}

func (s *Server) monitorResults(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	from, to, _ := timeRange(r, time.Hour)
	rs, err := s.db.MonitorResults(r.Context(), id, from, to, 1000)
	if err != nil {
		storeError(w, err)
		return
	}
	if rs == nil {
		rs = []store.CheckResult{}
	}
	writeJSON(w, 200, rs)
}

// ---------- incidents ----------

func (s *Server) listIncidents(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "" && status != "open" && status != "resolved" {
		writeError(w, 400, "bad_status", "status must be open or resolved")
		return
	}
	list, err := s.db.ListIncidents(r.Context(), status, 200)
	if err != nil {
		storeError(w, err)
		return
	}
	if list == nil {
		list = []store.Incident{}
	}
	writeJSON(w, 200, list)
}

// ---------- alert channels ----------

type channelIn struct {
	Type    *string `json:"type"`
	Name    *string `json:"name"`
	Target  *string `json:"target"`
	Enabled *bool   `json:"enabled"`
}

func applyChannel(c *store.AlertChannel, in channelIn, create bool) error {
	if in.Type != nil {
		if !create && *in.Type != c.Type {
			return fmt.Errorf("type cannot be changed")
		}
		c.Type = *in.Type
	}
	if in.Name != nil {
		c.Name = strings.TrimSpace(*in.Name)
	}
	if in.Target != nil {
		c.Target = strings.TrimSpace(*in.Target)
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if err := validName(c.Name); err != nil {
		return err
	}
	switch c.Type {
	case "telegram":
		if !regexp.MustCompile(`^(-?\d{3,20}|@[A-Za-z0-9_]{4,64})$`).MatchString(c.Target) {
			return fmt.Errorf("telegram target must be a chat id (digits) or @channel")
		}
	case "email":
		if !regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`).MatchString(c.Target) {
			return fmt.Errorf("email target must be an email address")
		}
	default:
		return fmt.Errorf("type must be telegram or email")
	}
	return nil
}

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.ListAlertChannels(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	if list == nil {
		list = []store.AlertChannel{}
	}
	writeJSON(w, 200, list)
}

func (s *Server) createChannel(w http.ResponseWriter, r *http.Request) {
	var in channelIn
	if !decode(w, r, &in) {
		return
	}
	c := store.AlertChannel{Enabled: true}
	if err := applyChannel(&c, in, true); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	created, err := s.db.CreateAlertChannel(r.Context(), c)
	if err != nil {
		storeError(w, err)
		return
	}
	s.db.AddActivity(r.Context(), "config", fmt.Sprintf("Alert channel %s (%s) added", c.Name, c.Type))
	writeJSON(w, 201, created)
}

func (s *Server) updateChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	var in channelIn
	if !decode(w, r, &in) {
		return
	}
	c, err := s.db.GetAlertChannel(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if err := applyChannel(&c, in, false); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	if err := s.db.UpdateAlertChannel(r.Context(), c); err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, 200, c)
}

func (s *Server) deleteChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.db.DeleteAlertChannel(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) testChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	c, err := s.db.GetAlertChannel(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	err = s.sender.Send(r.Context(), c, alert.Message{Kind: alert.KindTest, Subject: "PulseGate test alert",
		Lines: []string{"If you can read this, alerts to " + c.Name + " work.", "Time: " + time.Now().UTC().Format(time.RFC1123)}})
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	_ = s.db.InsertAlertLog(r.Context(), nil, c.ID, alert.KindTest, err == nil, errText)
	if err != nil {
		writeError(w, 502, "delivery_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------- chaos ----------

func (s *Server) listChaos(w http.ResponseWriter, r *http.Request) {
	backends, err := s.db.ListBackends(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	out := []store.Chaos{}
	for _, b := range backends {
		if c, ok, _ := s.rdb.GetChaos(r.Context(), b.URL); ok {
			out = append(out, c)
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) startChaos(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "backendID")
	if !ok {
		return
	}
	var in struct {
		Mode        string `json:"mode"`
		DurationSec int    `json:"duration_sec"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Mode != store.ChaosKill && in.Mode != store.ChaosSlow && in.Mode != store.ChaosError {
		writeError(w, 422, "invalid", "mode must be kill, slow or error")
		return
	}
	if in.DurationSec == 0 {
		in.DurationSec = 60
	}
	if in.DurationSec < 10 || in.DurationSec > 600 {
		writeError(w, 422, "invalid", "duration_sec must be 10..600")
		return
	}
	b, err := s.db.GetBackend(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	d := time.Duration(in.DurationSec) * time.Second
	c := store.Chaos{BackendID: id, Mode: in.Mode, Until: time.Now().Add(d).UTC()}
	if err := s.rdb.SetChaos(r.Context(), b.URL, c, d); err != nil {
		storeError(w, err)
		return
	}
	_ = s.rdb.Publish(r.Context(), store.EvChaosChanged, map[string]any{"backend_id": id, "chaos": c})
	s.db.AddActivity(r.Context(), "chaos", fmt.Sprintf("Chaos %q started on %s for %ds", in.Mode, b.Name, in.DurationSec))
	writeJSON(w, 200, c)
}

func (s *Server) stopChaos(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "backendID")
	if !ok {
		return
	}
	b, err := s.db.GetBackend(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.rdb.ClearChaos(r.Context(), b.URL); err != nil {
		storeError(w, err)
		return
	}
	_ = s.rdb.Publish(r.Context(), store.EvChaosChanged, map[string]any{"backend_id": id, "chaos": nil})
	s.db.AddActivity(r.Context(), "chaos", "Chaos stopped on "+b.Name)
	w.WriteHeader(204)
}

// ---------- status pages ----------

type statusIn struct {
	Slug        *string `json:"slug"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	MonitorIDs  *[]int  `json:"monitor_ids"`
}

func (s *Server) applyStatus(r *http.Request, p *store.StatusPage, in statusIn) error {
	if in.Slug != nil {
		p.Slug = strings.ToLower(strings.TrimSpace(*in.Slug))
	}
	if in.Title != nil {
		p.Title = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if in.MonitorIDs != nil {
		monitors, err := s.db.ListMonitors(r.Context())
		if err != nil {
			return err
		}
		known := map[int]bool{}
		for _, m := range monitors {
			known[m.ID] = true
		}
		p.MonitorIDs = []int32{}
		seen := map[int]bool{}
		for _, id := range *in.MonitorIDs {
			if !known[id] {
				return fmt.Errorf("monitor %d does not exist", id)
			}
			if !seen[id] {
				p.MonitorIDs = append(p.MonitorIDs, int32(id))
				seen[id] = true
			}
		}
	}
	if !slugRe.MatchString(p.Slug) {
		return fmt.Errorf("slug must be 2-41 lowercase letters, digits or dashes")
	}
	if p.Title == "" || len(p.Title) > 80 {
		return fmt.Errorf("title must be 1-80 characters")
	}
	if len(p.Description) > 300 {
		return fmt.Errorf("description must be at most 300 characters")
	}
	return nil
}

func (s *Server) listStatusPages(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.ListStatusPages(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	if list == nil {
		list = []store.StatusPage{}
	}
	writeJSON(w, 200, list)
}

func (s *Server) createStatusPage(w http.ResponseWriter, r *http.Request) {
	var in statusIn
	if !decode(w, r, &in) {
		return
	}
	p := store.StatusPage{MonitorIDs: []int32{}}
	if err := s.applyStatus(r, &p, in); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	created, err := s.db.CreateStatusPage(r.Context(), p)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, 201, created)
}

func (s *Server) updateStatusPage(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	var in statusIn
	if !decode(w, r, &in) {
		return
	}
	pages, err := s.db.ListStatusPages(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	var p *store.StatusPage
	for i := range pages {
		if pages[i].ID == id {
			p = &pages[i]
		}
	}
	if p == nil {
		writeError(w, 404, "not_found", "not found")
		return
	}
	if err := s.applyStatus(r, p, in); err != nil {
		writeError(w, 422, "invalid", err.Error())
		return
	}
	if err := s.db.UpdateStatusPage(r.Context(), *p); err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) deleteStatusPage(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.db.DeleteStatusPage(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(204)
}

// ---------- public status ----------

type publicDay struct {
	Day    string   `json:"day"`
	Uptime *float64 `json:"uptime"`
}

type publicService struct {
	ID       int         `json:"id"`
	Name     string      `json:"name"`
	State    string      `json:"state"`
	Uptime90 *float64    `json:"uptime_90d"`
	Days     []publicDay `json:"days"`
}

type publicIncident struct {
	ID         int64      `json:"id"`
	Service    string     `json:"service"`
	Severity   string     `json:"severity"`
	Cause      string     `json:"cause"`
	StartedAt  time.Time  `json:"started_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

func (s *Server) publicStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, err := s.db.StatusPageBySlug(ctx, chi.URLParam(r, "slug"))
	if err != nil {
		storeError(w, err)
		return
	}
	monitors, err := s.db.ListMonitors(ctx)
	if err != nil {
		storeError(w, err)
		return
	}
	byID := map[int]store.Monitor{}
	for _, m := range monitors {
		byID[m.ID] = m
	}
	ids := make([]int, 0, len(page.MonitorIDs))
	for _, id := range page.MonitorIDs {
		if _, ok := byID[int(id)]; ok {
			ids = append(ids, int(id))
		}
	}
	hs, _ := s.rdb.GetMonitorHealth(ctx, ids)
	days, err := s.db.DailyUptimes(ctx, page.MonitorIDs, 90)
	if err != nil {
		storeError(w, err)
		return
	}
	perDay := map[int]map[string]store.DailyUptime{}
	for _, d := range days {
		if perDay[d.MonitorID] == nil {
			perDay[d.MonitorID] = map[string]store.DailyUptime{}
		}
		perDay[d.MonitorID][d.Day.UTC().Format("2006-01-02")] = d
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	overall := "operational"
	services := []publicService{}
	for _, id := range ids {
		m := byID[id]
		st := store.StateUnknown
		if h, ok := hs[id]; ok {
			st = h.State
		}
		switch st {
		case store.StateDown:
			overall = "outage"
		case store.StateDegraded, store.StateRecovering:
			if overall == "operational" {
				overall = "degraded"
			}
		}
		svc := publicService{ID: id, Name: m.Name, State: st, Days: make([]publicDay, 0, 90)}
		var tot, okc int64
		for i := 89; i >= 0; i-- {
			key := today.AddDate(0, 0, -i).Format("2006-01-02")
			pd := publicDay{Day: key}
			if d, ok := perDay[id][key]; ok && d.Total > 0 {
				u := float64(d.OK) / float64(d.Total)
				pd.Uptime = &u
				tot += d.Total
				okc += d.OK
			}
			svc.Days = append(svc.Days, pd)
		}
		if tot > 0 {
			u := float64(okc) / float64(tot)
			svc.Uptime90 = &u
		}
		services = append(services, svc)
	}
	incs, err := s.db.IncidentsForMonitors(ctx, page.MonitorIDs, time.Now().AddDate(0, 0, -14))
	if err != nil {
		storeError(w, err)
		return
	}
	pubIncs := []publicIncident{}
	for _, i := range incs {
		pubIncs = append(pubIncs, publicIncident{ID: i.ID, Service: i.MonitorName, Severity: i.Severity, Cause: i.Cause,
			StartedAt: i.StartedAt, ResolvedAt: i.ResolvedAt})
	}
	sort.SliceStable(pubIncs, func(a, b int) bool { return pubIncs[a].StartedAt.After(pubIncs[b].StartedAt) })
	w.Header().Set("Cache-Control", "public, max-age=10")
	writeJSON(w, 200, map[string]any{
		"title": page.Title, "description": page.Description, "overall": overall,
		"services": services, "incidents": pubIncs, "generated_at": time.Now().UTC(),
	})
}
