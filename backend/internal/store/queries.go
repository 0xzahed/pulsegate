package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned on unique violations.
var ErrConflict = errors.New("conflict")

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("%w: %s", ErrConflict, pgErr.ConstraintName)
		case "23514", "23503", "22P02":
			return fmt.Errorf("invalid value: %s", pgErr.Message)
		}
	}
	return err
}

// ---------- users ----------

func (db *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

func (db *DB) CreateUser(ctx context.Context, email, hash string) error {
	_, err := db.Pool.Exec(ctx, `INSERT INTO users(email, password_hash) VALUES ($1,$2)`, strings.ToLower(email), hash)
	return mapErr(err)
}

func (db *DB) UserByEmail(ctx context.Context, email string) (User, error) {
	var u User
	err := db.Pool.QueryRow(ctx, `SELECT id, email, password_hash, created_at FROM users WHERE email=$1`,
		strings.ToLower(email)).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAt)
	return u, mapErr(err)
}

// ---------- pools & backends ----------

const backendCols = `b.id, b.pool_id, b.name, b.url, b.weight, b.enabled, b.created_at, m.id`

func scanBackend(row pgx.Row) (Backend, error) {
	var b Backend
	err := row.Scan(&b.ID, &b.PoolID, &b.Name, &b.URL, &b.Weight, &b.Enabled, &b.CreatedAt, &b.MonitorID)
	return b, err
}

// ListPools returns every pool with its backends, ordered by id.
func (db *DB) ListPools(ctx context.Context) ([]Pool, error) {
	rows, err := db.Pool.Query(ctx, `SELECT id, name, path_prefix, algorithm, created_at FROM pools ORDER BY id`)
	if err != nil {
		return nil, err
	}
	pools, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Pool, error) {
		var p Pool
		err := r.Scan(&p.ID, &p.Name, &p.PathPrefix, &p.Algorithm, &p.CreatedAt)
		p.Backends = []Backend{}
		return p, err
	})
	if err != nil {
		return nil, err
	}
	backends, err := db.ListBackends(ctx)
	if err != nil {
		return nil, err
	}
	idx := map[int]int{}
	for i, p := range pools {
		idx[p.ID] = i
	}
	for _, b := range backends {
		if i, ok := idx[b.PoolID]; ok {
			pools[i].Backends = append(pools[i].Backends, b)
		}
	}
	return pools, nil
}

func (db *DB) GetPool(ctx context.Context, id int) (Pool, error) {
	pools, err := db.ListPools(ctx)
	if err != nil {
		return Pool{}, err
	}
	for _, p := range pools {
		if p.ID == id {
			return p, nil
		}
	}
	return Pool{}, ErrNotFound
}

func (db *DB) CreatePool(ctx context.Context, name, prefix, algo string) (Pool, error) {
	p := Pool{Name: name, PathPrefix: prefix, Algorithm: algo, Backends: []Backend{}}
	err := db.Pool.QueryRow(ctx, `INSERT INTO pools(name, path_prefix, algorithm) VALUES ($1,$2,$3) RETURNING id, created_at`,
		name, prefix, algo).Scan(&p.ID, &p.CreatedAt)
	return p, mapErr(err)
}

func (db *DB) UpdatePool(ctx context.Context, id int, name, prefix, algo string) error {
	tag, err := db.Pool.Exec(ctx, `UPDATE pools SET name=$2, path_prefix=$3, algorithm=$4 WHERE id=$1`, id, name, prefix, algo)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) DeletePool(ctx context.Context, id int) error {
	tag, err := db.Pool.Exec(ctx, `DELETE FROM pools WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) ListBackends(ctx context.Context) ([]Backend, error) {
	rows, err := db.Pool.Query(ctx, `SELECT `+backendCols+` FROM backends b
		LEFT JOIN monitors m ON m.backend_id = b.id ORDER BY b.pool_id, b.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Backend, error) { return scanBackend(r) })
}

func (db *DB) GetBackend(ctx context.Context, id int) (Backend, error) {
	b, err := scanBackend(db.Pool.QueryRow(ctx, `SELECT `+backendCols+` FROM backends b
		LEFT JOIN monitors m ON m.backend_id = b.id WHERE b.id=$1`, id))
	return b, mapErr(err)
}

// HealthCheckDefaults configures the monitor created for every new backend.
type HealthCheckDefaults struct {
	Path        string
	IntervalSec int
	TimeoutMs   int
}

// CreateBackend inserts a backend and its health-check monitor in one transaction.
func (db *DB) CreateBackend(ctx context.Context, b Backend, hc HealthCheckDefaults) (Backend, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return b, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	err = tx.QueryRow(ctx, `INSERT INTO backends(pool_id, name, url, weight, enabled) VALUES ($1,$2,$3,$4,$5)
		RETURNING id, created_at`, b.PoolID, b.Name, b.URL, b.Weight, b.Enabled).Scan(&b.ID, &b.CreatedAt)
	if err != nil {
		return b, mapErr(err)
	}
	var monID int
	err = tx.QueryRow(ctx, `INSERT INTO monitors(backend_id, name, type, target, interval_sec, timeout_ms, expected_status)
		VALUES ($1,$2,'http',$3,$4,$5,200) RETURNING id`,
		b.ID, b.Name+" health", strings.TrimRight(b.URL, "/")+hc.Path, hc.IntervalSec, hc.TimeoutMs).Scan(&monID)
	if err != nil {
		return b, mapErr(err)
	}
	b.MonitorID = &monID
	return b, tx.Commit(ctx)
}

func (db *DB) UpdateBackend(ctx context.Context, b Backend) error {
	tag, err := db.Pool.Exec(ctx, `UPDATE backends SET name=$2, url=$3, weight=$4, enabled=$5 WHERE id=$1`,
		b.ID, b.Name, b.URL, b.Weight, b.Enabled)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	// keep the linked monitor in step with the backend
	_, err = db.Pool.Exec(ctx, `UPDATE monitors SET enabled=$2, name=$3 || ' health' WHERE backend_id=$1`, b.ID, b.Enabled, b.Name)
	return mapErr(err)
}

func (db *DB) DeleteBackend(ctx context.Context, id int) error {
	tag, err := db.Pool.Exec(ctx, `DELETE FROM backends WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- monitors ----------

const monitorCols = `id, backend_id, name, type, target, interval_sec, timeout_ms, expected_status, keyword, enabled, created_at`

func scanMonitor(row pgx.Row) (Monitor, error) {
	var m Monitor
	err := row.Scan(&m.ID, &m.BackendID, &m.Name, &m.Type, &m.Target, &m.IntervalSec, &m.TimeoutMs,
		&m.ExpectedStatus, &m.Keyword, &m.Enabled, &m.CreatedAt)
	return m, err
}

func (db *DB) ListMonitors(ctx context.Context) ([]Monitor, error) {
	rows, err := db.Pool.Query(ctx, `SELECT `+monitorCols+` FROM monitors ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Monitor, error) { return scanMonitor(r) })
}

func (db *DB) GetMonitor(ctx context.Context, id int) (Monitor, error) {
	m, err := scanMonitor(db.Pool.QueryRow(ctx, `SELECT `+monitorCols+` FROM monitors WHERE id=$1`, id))
	return m, mapErr(err)
}

func (db *DB) CreateMonitor(ctx context.Context, m Monitor) (Monitor, error) {
	err := db.Pool.QueryRow(ctx, `INSERT INTO monitors(name, type, target, interval_sec, timeout_ms, expected_status, keyword, enabled)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id, created_at`,
		m.Name, m.Type, m.Target, m.IntervalSec, m.TimeoutMs, m.ExpectedStatus, m.Keyword, m.Enabled).Scan(&m.ID, &m.CreatedAt)
	return m, mapErr(err)
}

func (db *DB) UpdateMonitor(ctx context.Context, m Monitor) error {
	tag, err := db.Pool.Exec(ctx, `UPDATE monitors SET name=$2, type=$3, target=$4, interval_sec=$5, timeout_ms=$6,
		expected_status=$7, keyword=$8, enabled=$9 WHERE id=$1`,
		m.ID, m.Name, m.Type, m.Target, m.IntervalSec, m.TimeoutMs, m.ExpectedStatus, m.Keyword, m.Enabled)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) DeleteMonitor(ctx context.Context, id int) error {
	tag, err := db.Pool.Exec(ctx, `DELETE FROM monitors WHERE id=$1 AND backend_id IS NULL`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- check results ----------

func (db *DB) InsertCheckResults(ctx context.Context, rs []CheckResult) error {
	if len(rs) == 0 {
		return nil
	}
	_, err := db.Pool.CopyFrom(ctx, pgx.Identifier{"check_results"},
		[]string{"time", "monitor_id", "ok", "status_code", "latency_ms", "error", "ssl_days"},
		pgx.CopyFromSlice(len(rs), func(i int) ([]any, error) {
			r := rs[i]
			return []any{r.Time, r.MonitorID, r.OK, r.StatusCode, float32(r.LatencyMs), r.Error, r.SSLDays}, nil
		}))
	return err
}

func (db *DB) MonitorResults(ctx context.Context, id int, from, to time.Time, limit int) ([]CheckResult, error) {
	rows, err := db.Pool.Query(ctx, `SELECT time, monitor_id, ok, status_code, latency_ms, error, ssl_days
		FROM check_results WHERE monitor_id=$1 AND time >= $2 AND time <= $3 ORDER BY time DESC LIMIT $4`, id, from, to, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CheckResult, error) {
		var c CheckResult
		var lat float32
		err := r.Scan(&c.Time, &c.MonitorID, &c.OK, &c.StatusCode, &lat, &c.Error, &c.SSLDays)
		c.LatencyMs = float64(lat)
		return c, err
	})
}

// Uptime holds uptime ratios (0..1, -1 when there is no data) per window.
type Uptime struct {
	H24 float64 `json:"h24"`
	D7  float64 `json:"d7"`
	D30 float64 `json:"d30"`
}

// UptimeAll returns uptime per monitor for 24h, 7d and 30d windows.
func (db *DB) UptimeAll(ctx context.Context) (map[int]Uptime, error) {
	rows, err := db.Pool.Query(ctx, `SELECT monitor_id,
		coalesce(sum(ok_count) FILTER (WHERE day >= now() - interval '1 day')::float8
		  / nullif(sum(total) FILTER (WHERE day >= now() - interval '1 day'),0), -1),
		coalesce(sum(ok_count) FILTER (WHERE day >= now() - interval '7 days')::float8
		  / nullif(sum(total) FILTER (WHERE day >= now() - interval '7 days'),0), -1),
		coalesce(sum(ok_count)::float8 / nullif(sum(total),0), -1)
		FROM check_daily WHERE day >= now() - interval '30 days' GROUP BY monitor_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]Uptime{}
	for rows.Next() {
		var id int
		var u Uptime
		if err := rows.Scan(&id, &u.H24, &u.D7, &u.D30); err != nil {
			return nil, err
		}
		out[id] = u
	}
	// The 24h window above uses whole-day buckets, so refine it from raw rows.
	rows2, err := db.Pool.Query(ctx, `SELECT monitor_id, count(*) FILTER (WHERE ok)::float8 / count(*)
		FROM check_results WHERE time >= now() - interval '24 hours' GROUP BY monitor_id`)
	if err != nil {
		return nil, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var id int
		var r float64
		if err := rows2.Scan(&id, &r); err != nil {
			return nil, err
		}
		u := out[id]
		u.H24 = r
		out[id] = u
	}
	return out, rows2.Err()
}

// DailyUptimes returns per-day aggregates for the given monitors over the last n days.
func (db *DB) DailyUptimes(ctx context.Context, ids []int32, days int) ([]DailyUptime, error) {
	rows, err := db.Pool.Query(ctx, `SELECT day, monitor_id, total, ok_count, coalesce(avg_latency,0)
		FROM check_daily WHERE monitor_id = ANY($1) AND day >= date_trunc('day', now()) - make_interval(days => $2)
		ORDER BY day`, ids, days-1)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (DailyUptime, error) {
		var d DailyUptime
		err := r.Scan(&d.Day, &d.MonitorID, &d.Total, &d.OK, &d.AvgLatency)
		return d, err
	})
}

// LastResults returns the newest check result for each monitor.
func (db *DB) LastResults(ctx context.Context) (map[int]CheckResult, error) {
	rows, err := db.Pool.Query(ctx, `SELECT DISTINCT ON (monitor_id) time, monitor_id, ok, status_code, latency_ms, error, ssl_days
		FROM check_results WHERE time >= now() - interval '1 day' ORDER BY monitor_id, time DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]CheckResult{}
	for rows.Next() {
		var c CheckResult
		var lat float32
		if err := rows.Scan(&c.Time, &c.MonitorID, &c.OK, &c.StatusCode, &lat, &c.Error, &c.SSLDays); err != nil {
			return nil, err
		}
		c.LatencyMs = float64(lat)
		out[c.MonitorID] = c
	}
	return out, rows.Err()
}

// ---------- metrics ----------

func (db *DB) InsertBackendMetrics(ctx context.Context, ms []BackendMetric) error {
	if len(ms) == 0 {
		return nil
	}
	_, err := db.Pool.CopyFrom(ctx, pgx.Identifier{"backend_metrics"},
		[]string{"time", "backend_id", "rps", "error_rate", "p95_ms", "health_score", "active"},
		pgx.CopyFromSlice(len(ms), func(i int) ([]any, error) {
			m := ms[i]
			return []any{m.Time, m.BackendID, float32(m.RPS), float32(m.ErrorRate), float32(m.P95Ms), float32(m.HealthScore), m.Active}, nil
		}))
	return err
}

func (db *DB) InsertGatewayMetric(ctx context.Context, m GatewayMetric) error {
	_, err := db.Pool.Exec(ctx, `INSERT INTO gateway_metrics(time, rps, error_rate, p50_ms, p95_ms) VALUES ($1,$2,$3,$4,$5)`,
		m.Time, m.RPS, m.ErrorRate, m.P50Ms, m.P95Ms)
	return err
}

// BackendMetrics returns time-bucketed metrics for one backend.
func (db *DB) BackendMetrics(ctx context.Context, id int, from, to time.Time, step time.Duration) ([]BackendMetric, error) {
	rows, err := db.Pool.Query(ctx, `SELECT time_bucket($4::interval, time) AS t, avg(rps), avg(error_rate), max(p95_ms), avg(health_score), max(active)
		FROM backend_metrics WHERE backend_id=$1 AND time >= $2 AND time <= $3 GROUP BY t ORDER BY t`, id, from, to, step)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BackendMetric, error) {
		m := BackendMetric{BackendID: id}
		err := r.Scan(&m.Time, &m.RPS, &m.ErrorRate, &m.P95Ms, &m.HealthScore, &m.Active)
		return m, err
	})
}

// GatewayMetrics returns time-bucketed gateway-wide metrics.
func (db *DB) GatewayMetrics(ctx context.Context, from, to time.Time, step time.Duration) ([]GatewayMetric, error) {
	rows, err := db.Pool.Query(ctx, `SELECT time_bucket($3::interval, time) AS t, avg(rps), avg(error_rate), avg(p50_ms), max(p95_ms)
		FROM gateway_metrics WHERE time >= $1 AND time <= $2 GROUP BY t ORDER BY t`, from, to, step)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GatewayMetric, error) {
		var m GatewayMetric
		err := r.Scan(&m.Time, &m.RPS, &m.ErrorRate, &m.P50Ms, &m.P95Ms)
		return m, err
	})
}

// ---------- incidents ----------

// OpenIncident opens an incident for a monitor, or returns the one already open.
// created reports whether a new row was inserted.
func (db *DB) OpenIncident(ctx context.Context, monitorID int, backendID *int, severity, cause string) (id int64, created bool, err error) {
	err = db.Pool.QueryRow(ctx, `INSERT INTO incidents(monitor_id, backend_id, severity, cause) VALUES ($1,$2,$3,$4)
		ON CONFLICT (monitor_id) WHERE resolved_at IS NULL DO NOTHING RETURNING id`, monitorID, backendID, severity, cause).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, mapErr(err)
	}
	err = db.Pool.QueryRow(ctx, `SELECT id FROM incidents WHERE monitor_id=$1 AND resolved_at IS NULL`, monitorID).Scan(&id)
	return id, false, mapErr(err)
}

// EscalateIncident raises an open incident to critical. It reports whether anything changed.
func (db *DB) EscalateIncident(ctx context.Context, id int64, cause string) (bool, error) {
	tag, err := db.Pool.Exec(ctx, `UPDATE incidents SET severity='critical', cause=$2 WHERE id=$1 AND severity <> 'critical'`, id, cause)
	return tag.RowsAffected() > 0, err
}

// ResolveIncident closes the open incident for a monitor and returns its id (0 if none was open).
func (db *DB) ResolveIncident(ctx context.Context, monitorID int) (int64, error) {
	var id int64
	err := db.Pool.QueryRow(ctx, `UPDATE incidents SET resolved_at=now() WHERE monitor_id=$1 AND resolved_at IS NULL RETURNING id`, monitorID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (db *DB) GetIncident(ctx context.Context, id int64) (Incident, error) {
	list, err := db.listIncidents(ctx, `WHERE i.id=$1`, 1, id)
	if err != nil {
		return Incident{}, err
	}
	if len(list) == 0 {
		return Incident{}, ErrNotFound
	}
	return list[0], nil
}

// ListIncidents returns incidents filtered by status ("open", "resolved" or "" for all).
func (db *DB) ListIncidents(ctx context.Context, status string, limit int) ([]Incident, error) {
	switch status {
	case "open":
		return db.listIncidents(ctx, `WHERE i.resolved_at IS NULL`, limit)
	case "resolved":
		return db.listIncidents(ctx, `WHERE i.resolved_at IS NOT NULL`, limit)
	}
	return db.listIncidents(ctx, ``, limit)
}

// IncidentsForMonitors returns incidents of the given monitors since a time.
func (db *DB) IncidentsForMonitors(ctx context.Context, ids []int32, since time.Time) ([]Incident, error) {
	return db.listIncidents(ctx, `WHERE i.monitor_id = ANY($1) AND (i.resolved_at IS NULL OR i.started_at >= $2)`, 50, ids, since)
}

func (db *DB) listIncidents(ctx context.Context, where string, limit int, args ...any) ([]Incident, error) {
	q := `SELECT i.id, i.monitor_id, m.name, i.backend_id, i.severity, i.cause, i.started_at, i.resolved_at
		FROM incidents i JOIN monitors m ON m.id = i.monitor_id ` + where +
		fmt.Sprintf(` ORDER BY i.resolved_at IS NULL DESC, i.started_at DESC LIMIT %d`, limit)
	rows, err := db.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Incident, error) {
		var i Incident
		err := r.Scan(&i.ID, &i.MonitorID, &i.MonitorName, &i.BackendID, &i.Severity, &i.Cause, &i.StartedAt, &i.ResolvedAt)
		return i, err
	})
}

// ---------- alert channels ----------

func (db *DB) ListAlertChannels(ctx context.Context) ([]AlertChannel, error) {
	rows, err := db.Pool.Query(ctx, `SELECT id, type, name, target, enabled, created_at FROM alert_channels ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AlertChannel, error) {
		var c AlertChannel
		err := r.Scan(&c.ID, &c.Type, &c.Name, &c.Target, &c.Enabled, &c.CreatedAt)
		return c, err
	})
}

func (db *DB) GetAlertChannel(ctx context.Context, id int) (AlertChannel, error) {
	var c AlertChannel
	err := db.Pool.QueryRow(ctx, `SELECT id, type, name, target, enabled, created_at FROM alert_channels WHERE id=$1`, id).
		Scan(&c.ID, &c.Type, &c.Name, &c.Target, &c.Enabled, &c.CreatedAt)
	return c, mapErr(err)
}

func (db *DB) CreateAlertChannel(ctx context.Context, c AlertChannel) (AlertChannel, error) {
	err := db.Pool.QueryRow(ctx, `INSERT INTO alert_channels(type, name, target, enabled) VALUES ($1,$2,$3,$4) RETURNING id, created_at`,
		c.Type, c.Name, c.Target, c.Enabled).Scan(&c.ID, &c.CreatedAt)
	return c, mapErr(err)
}

func (db *DB) UpdateAlertChannel(ctx context.Context, c AlertChannel) error {
	tag, err := db.Pool.Exec(ctx, `UPDATE alert_channels SET name=$2, target=$3, enabled=$4 WHERE id=$1`, c.ID, c.Name, c.Target, c.Enabled)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) DeleteAlertChannel(ctx context.Context, id int) error {
	tag, err := db.Pool.Exec(ctx, `DELETE FROM alert_channels WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) InsertAlertLog(ctx context.Context, incidentID *int64, channelID int, kind string, ok bool, errText string) error {
	_, err := db.Pool.Exec(ctx, `INSERT INTO alert_log(incident_id, channel_id, kind, ok, error) VALUES ($1,$2,$3,$4,$5)`,
		incidentID, channelID, kind, ok, errText)
	return err
}

// LastAlertForMonitor returns when an "opened" alert was last sent for a monitor.
func (db *DB) LastAlertForMonitor(ctx context.Context, monitorID int) (time.Time, bool, error) {
	var t time.Time
	err := db.Pool.QueryRow(ctx, `SELECT max(l.sent_at) FROM alert_log l JOIN incidents i ON i.id = l.incident_id
		WHERE i.monitor_id=$1 AND l.kind IN ('warning','critical') HAVING max(l.sent_at) IS NOT NULL`, monitorID).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return t, err == nil, err
}

// ---------- status pages ----------

const statusCols = `id, slug, title, description, monitor_ids, created_at`

func scanStatus(row pgx.Row) (StatusPage, error) {
	var s StatusPage
	err := row.Scan(&s.ID, &s.Slug, &s.Title, &s.Description, &s.MonitorIDs, &s.CreatedAt)
	if s.MonitorIDs == nil {
		s.MonitorIDs = []int32{}
	}
	return s, err
}

func (db *DB) ListStatusPages(ctx context.Context) ([]StatusPage, error) {
	rows, err := db.Pool.Query(ctx, `SELECT `+statusCols+` FROM status_pages ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StatusPage, error) { return scanStatus(r) })
}

func (db *DB) StatusPageBySlug(ctx context.Context, slug string) (StatusPage, error) {
	s, err := scanStatus(db.Pool.QueryRow(ctx, `SELECT `+statusCols+` FROM status_pages WHERE slug=$1`, slug))
	return s, mapErr(err)
}

func (db *DB) CreateStatusPage(ctx context.Context, s StatusPage) (StatusPage, error) {
	err := db.Pool.QueryRow(ctx, `INSERT INTO status_pages(slug, title, description, monitor_ids) VALUES ($1,$2,$3,$4) RETURNING id, created_at`,
		s.Slug, s.Title, s.Description, s.MonitorIDs).Scan(&s.ID, &s.CreatedAt)
	return s, mapErr(err)
}

func (db *DB) UpdateStatusPage(ctx context.Context, s StatusPage) error {
	tag, err := db.Pool.Exec(ctx, `UPDATE status_pages SET slug=$2, title=$3, description=$4, monitor_ids=$5 WHERE id=$1`,
		s.ID, s.Slug, s.Title, s.Description, s.MonitorIDs)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (db *DB) DeleteStatusPage(ctx context.Context, id int) error {
	tag, err := db.Pool.Exec(ctx, `DELETE FROM status_pages WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- activity ----------

func (db *DB) AddActivity(ctx context.Context, kind, msg string) {
	_, _ = db.Pool.Exec(ctx, `INSERT INTO activity(kind, message) VALUES ($1,$2)`, kind, msg)
}

func (db *DB) ListActivity(ctx context.Context, limit int) ([]Activity, error) {
	rows, err := db.Pool.Query(ctx, `SELECT id, time, kind, message FROM activity ORDER BY time DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Activity, error) {
		var a Activity
		err := r.Scan(&a.ID, &a.Time, &a.Kind, &a.Message)
		return a, err
	})
}

// IncidentAlerted reports whether any alert was delivered for an incident.
func (db *DB) IncidentAlerted(ctx context.Context, incidentID int64) (bool, error) {
	var ok bool
	err := db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM alert_log WHERE incident_id=$1 AND ok AND kind IN ('warning','critical'))`, incidentID).Scan(&ok)
	return ok, err
}
