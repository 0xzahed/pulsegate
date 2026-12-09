// Package pulse is the health-check engine: it schedules active checks, mixes
// in the gateway's passive data, keeps each backend's score and state, opens
// and resolves incidents, and sends alerts.
package pulse

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"pulsegate/internal/alert"
	"pulsegate/internal/checker"
	"pulsegate/internal/config"
	"pulsegate/internal/health"
	"pulsegate/internal/store"
)

// Workers is the size of the check worker pool.
const Workers = 16

// Engine runs the checks.
type Engine struct {
	db     *store.DB
	rdb    *store.Redis
	cfg    config.Config
	check  *checker.Checker
	sender *alert.Sender

	mu       sync.Mutex
	monitors map[int]store.Monitor
	next     map[int]time.Time
	running  map[int]bool
	trackers map[int]*health.Tracker
	reasons  map[int]string

	pending   []store.CheckResult
	pendingMu sync.Mutex
}

// New builds an engine.
func New(db *store.DB, rdb *store.Redis, cfg config.Config, sender *alert.Sender) *Engine {
	return &Engine{
		db: db, rdb: rdb, cfg: cfg, check: checker.New(), sender: sender,
		monitors: map[int]store.Monitor{}, next: map[int]time.Time{}, running: map[int]bool{},
		trackers: map[int]*health.Tracker{}, reasons: map[int]string{},
	}
}

// Run blocks until ctx ends.
func (e *Engine) Run(ctx context.Context) error {
	if err := e.reload(ctx); err != nil {
		return err
	}
	jobs := make(chan store.Monitor, 256)
	results := make(chan store.CheckResult, 256)
	var wg sync.WaitGroup
	for i := 0; i < Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for m := range jobs {
				results <- e.check.Run(ctx, m)
			}
		}()
	}

	go e.listen(ctx)
	go func() {
		for r := range results {
			e.handle(ctx, r)
		}
	}()

	sched := time.NewTicker(250 * time.Millisecond)
	flush := time.NewTicker(2 * time.Second)
	refresh := time.NewTicker(15 * time.Second)
	defer sched.Stop()
	defer flush.Stop()
	defer refresh.Stop()
	slog.Info("pulse engine running", "workers", Workers)
	for {
		select {
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			close(results)
			e.flush(context.Background())
			return nil
		case now := <-sched.C:
			for _, m := range e.due(now) {
				select {
				case jobs <- m:
				default:
					e.mu.Lock()
					e.running[m.ID] = false // queue full: try again next tick
					e.mu.Unlock()
				}
			}
		case <-flush.C:
			e.flush(ctx)
		case <-refresh.C:
			if err := e.reload(ctx); err != nil {
				slog.Error("reload monitors", "err", err)
			}
		}
	}
}

// listen reloads monitors as soon as the API reports a config change.
func (e *Engine) listen(ctx context.Context) {
	for ctx.Err() == nil {
		sub := e.rdb.C.Subscribe(ctx, store.EventsChannel)
		for msg := range sub.Channel() {
			var ev store.Event
			if json.Unmarshal([]byte(msg.Payload), &ev) == nil && ev.Type == store.EvConfigReloaded {
				if err := e.reload(ctx); err != nil {
					slog.Error("reload monitors", "err", err)
				}
			}
		}
		sub.Close()
		time.Sleep(time.Second)
	}
}

func (e *Engine) reload(ctx context.Context) error {
	list, err := e.db.ListMonitors(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	seen := map[int]bool{}
	now := time.Now()
	for _, m := range list {
		if !m.Enabled {
			continue
		}
		seen[m.ID] = true
		old, existed := e.monitors[m.ID]
		e.monitors[m.ID] = m
		if !existed || old.IntervalSec != m.IntervalSec || old.Target != m.Target || old.Type != m.Type {
			e.next[m.ID] = now // check new or changed monitors right away
		}
		if !existed || old.Target != m.Target || old.Type != m.Type {
			e.trackers[m.ID] = health.NewTracker(e.params(m), now)
		}
	}
	for id := range e.monitors {
		if !seen[id] {
			delete(e.monitors, id)
			delete(e.next, id)
			delete(e.trackers, id)
			delete(e.running, id)
		}
	}
	return nil
}

func (e *Engine) params(m store.Monitor) health.Params {
	h := e.cfg.Health
	p := health.Params{FailThreshold: h.FailThreshold, PassThreshold: h.PassThreshold,
		TargetLatency: h.TargetLatency, SlowStart: h.SlowStart, Alpha: h.EWMAAlpha}
	if m.BackendID == nil {
		// stand-alone monitors are up or down; latency alone does not degrade them
		p.TargetLatency = time.Duration(m.TimeoutMs) * time.Millisecond
		p.SlowStart = 0
	}
	return p
}

// due returns monitors whose next check time has come.
func (e *Engine) due(now time.Time) []store.Monitor {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []store.Monitor
	for id, m := range e.monitors {
		if e.running[id] || now.Before(e.next[id]) {
			continue
		}
		e.running[id] = true
		e.next[id] = now.Add(time.Duration(m.IntervalSec) * time.Second)
		out = append(out, m)
	}
	return out
}

func (e *Engine) handle(ctx context.Context, r store.CheckResult) {
	e.mu.Lock()
	e.running[r.MonitorID] = false
	m, ok := e.monitors[r.MonitorID]
	tr := e.trackers[r.MonitorID]
	e.mu.Unlock()
	if !ok || tr == nil {
		return // monitor was removed while the check ran
	}

	e.pendingMu.Lock()
	e.pending = append(e.pending, r)
	e.pendingMu.Unlock()

	sample := health.Sample{ActiveOK: r.OK, ActiveLatency: r.LatencyMs, Reason: r.Error}
	if m.BackendID != nil {
		if ps, err := e.rdb.GetPassive(ctx, []int{*m.BackendID}); err == nil {
			if p, ok := ps[*m.BackendID]; ok && p.Requests >= 10 {
				sample.HasPassive = true
				sample.ErrorRate = p.ErrorRate
				sample.P95Ms = p.P95Ms
			}
		}
	}

	e.mu.Lock()
	prev := tr.State
	changed := tr.Observe(sample, time.Now())
	score, state, since := tr.Score, tr.State, tr.StateSince
	reason := describeReason(r, sample, e.cfg.Health.TargetLatency, m.BackendID != nil)
	e.mu.Unlock()

	h := store.Health{MonitorID: m.ID, Score: score, State: state, ActiveOK: r.OK, LatencyMs: r.LatencyMs,
		Reason: reason, LastCheckAt: r.Time, StateSince: since}
	if err := e.rdb.SetMonitorHealth(ctx, h); err != nil {
		slog.Error("write monitor health", "err", err)
	}
	if m.BackendID != nil {
		h.BackendID = *m.BackendID
		if err := e.rdb.SetHealth(ctx, []store.Health{h}); err != nil {
			slog.Error("write health", "err", err)
		}
	}
	_ = e.rdb.Publish(ctx, store.EvCheckResult, map[string]any{
		"monitor_id": m.ID, "backend_id": m.BackendID, "ok": r.OK, "latency_ms": r.LatencyMs,
		"status_code": r.StatusCode, "error": r.Error, "score": score, "state": state, "time": r.Time})

	if changed {
		slog.Info("state changed", "monitor", m.Name, "from", prev, "to", state, "score", fmt.Sprintf("%.1f", score), "reason", reason)
		_ = e.rdb.Publish(ctx, store.EvHealthChanged, map[string]any{
			"monitor_id": m.ID, "backend_id": m.BackendID, "name": m.Name, "from": prev, "to": state,
			"score": score, "reason": reason})
		e.onStateChange(ctx, m, prev, state, reason)
	}
}

func describeReason(r store.CheckResult, s health.Sample, target time.Duration, isBackend bool) string {
	switch {
	case !r.OK:
		return r.Error
	case isBackend && s.HasPassive && s.ErrorRate >= 0.05:
		return fmt.Sprintf("%.0f%% of requests failing", s.ErrorRate*100)
	case isBackend && max(r.LatencyMs, s.P95Ms) > float64(target.Milliseconds()):
		return fmt.Sprintf("slow: p95 %.0f ms (target %d ms)", max(r.LatencyMs, s.P95Ms), target.Milliseconds())
	}
	return ""
}

func (e *Engine) onStateChange(ctx context.Context, m store.Monitor, from, to, reason string) {
	switch to {
	case store.StateDegraded, store.StateDown:
		sev := alert.KindWarning
		if to == store.StateDown {
			sev = alert.KindCritical
		}
		if reason == "" {
			reason = to
		}
		id, created, err := e.db.OpenIncident(ctx, m.ID, m.BackendID, sev, reason)
		if err != nil {
			slog.Error("open incident", "err", err)
			return
		}
		escalated := false
		if !created && sev == alert.KindCritical {
			escalated, _ = e.db.EscalateIncident(ctx, id, reason)
		}
		if created || escalated {
			inc, err := e.db.GetIncident(ctx, id)
			if err == nil {
				_ = e.rdb.Publish(ctx, store.EvIncidentOpened, inc)
				e.db.AddActivity(ctx, "incident", fmt.Sprintf("%s is %s: %s", m.Name, to, reason))
			}
			go e.alert(context.WithoutCancel(ctx), m, id, sev, reason, escalated)
		}
	case store.StateHealthy:
		id, err := e.db.ResolveIncident(ctx, m.ID)
		if err != nil || id == 0 {
			return
		}
		if inc, err := e.db.GetIncident(ctx, id); err == nil {
			_ = e.rdb.Publish(ctx, store.EvIncidentResolved, inc)
			e.db.AddActivity(ctx, "incident", fmt.Sprintf("%s recovered after %s", m.Name,
				inc.ResolvedAt.Sub(inc.StartedAt).Round(time.Second)))
		}
		go e.alert(context.WithoutCancel(ctx), m, id, alert.KindResolved, "", false)
	}
}

func (e *Engine) alert(ctx context.Context, m store.Monitor, incidentID int64, kind, reason string, escalated bool) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch kind {
	case alert.KindResolved:
		// only tell people about a recovery if they heard about the problem
		if sent, err := e.db.IncidentAlerted(ctx, incidentID); err != nil || !sent {
			return
		}
	default:
		if !escalated {
			if last, ok, err := e.db.LastAlertForMonitor(ctx, m.ID); err == nil && ok && time.Since(last) < e.cfg.Alerts.Cooldown {
				slog.Info("alert suppressed by cooldown", "monitor", m.Name, "last", last)
				return
			}
		}
	}
	channels, err := e.db.ListAlertChannels(ctx)
	if err != nil {
		slog.Error("list alert channels", "err", err)
		return
	}
	msg := alert.Message{Kind: kind, Subject: subject(m.Name, kind)}
	if reason != "" {
		msg.Lines = append(msg.Lines, "Cause: "+reason)
	}
	msg.Lines = append(msg.Lines, "Target: "+m.Target, "Time: "+time.Now().UTC().Format("2006-01-02 15:04:05 UTC"))
	for _, ch := range channels {
		if !ch.Enabled {
			continue
		}
		err := e.sender.Send(ctx, ch, msg)
		errText := ""
		if err != nil {
			errText = err.Error()
			slog.Warn("alert failed", "channel", ch.Name, "err", err)
		}
		id := incidentID
		_ = e.db.InsertAlertLog(ctx, &id, ch.ID, kind, err == nil, errText)
	}
}

func subject(name, kind string) string {
	switch kind {
	case alert.KindCritical:
		return name + " is down"
	case alert.KindWarning:
		return name + " is degraded"
	case alert.KindResolved:
		return name + " has recovered"
	}
	return name
}

func (e *Engine) flush(ctx context.Context) {
	e.pendingMu.Lock()
	batch := e.pending
	e.pending = nil
	e.pendingMu.Unlock()
	if err := e.db.InsertCheckResults(ctx, batch); err != nil {
		slog.Error("insert check results", "err", err, "dropped", len(batch))
	}
}
