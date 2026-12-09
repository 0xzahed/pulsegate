package store

import "time"

// Algorithm names accepted by pools.algorithm.
const (
	AlgoRoundRobin = "round_robin"
	AlgoLeastConn  = "least_conn"
	AlgoWeighted   = "weighted"
	AlgoAdaptive   = "adaptive"
)

// ValidAlgorithm reports whether a is a known balancing algorithm.
func ValidAlgorithm(a string) bool {
	switch a {
	case AlgoRoundRobin, AlgoLeastConn, AlgoWeighted, AlgoAdaptive:
		return true
	}
	return false
}

type User struct {
	ID           int64     `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

type Pool struct {
	ID         int       `json:"id"`
	Name       string    `json:"name"`
	PathPrefix string    `json:"path_prefix"`
	Algorithm  string    `json:"algorithm"`
	CreatedAt  time.Time `json:"created_at"`
	Backends   []Backend `json:"backends"`
}

type Backend struct {
	ID        int       `json:"id"`
	PoolID    int       `json:"pool_id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Weight    int       `json:"weight"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	MonitorID *int      `json:"monitor_id"`
}

type Monitor struct {
	ID             int       `json:"id"`
	BackendID      *int      `json:"backend_id"`
	Name           string    `json:"name"`
	Type           string    `json:"type"`
	Target         string    `json:"target"`
	IntervalSec    int       `json:"interval_sec"`
	TimeoutMs      int       `json:"timeout_ms"`
	ExpectedStatus int       `json:"expected_status"`
	Keyword        string    `json:"keyword"`
	Enabled        bool      `json:"enabled"`
	CreatedAt      time.Time `json:"created_at"`
}

type CheckResult struct {
	Time       time.Time `json:"time"`
	MonitorID  int       `json:"monitor_id"`
	OK         bool      `json:"ok"`
	StatusCode int       `json:"status_code"`
	LatencyMs  float64   `json:"latency_ms"`
	Error      string    `json:"error"`
	SSLDays    *int      `json:"ssl_days"`
}

type Incident struct {
	ID          int64      `json:"id"`
	MonitorID   int        `json:"monitor_id"`
	MonitorName string     `json:"monitor_name"`
	BackendID   *int       `json:"backend_id"`
	Severity    string     `json:"severity"`
	Cause       string     `json:"cause"`
	StartedAt   time.Time  `json:"started_at"`
	ResolvedAt  *time.Time `json:"resolved_at"`
}

type AlertChannel struct {
	ID        int       `json:"id"`
	Type      string    `json:"type"`
	Name      string    `json:"name"`
	Target    string    `json:"target"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
}

type StatusPage struct {
	ID          int       `json:"id"`
	Slug        string    `json:"slug"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	MonitorIDs  []int32   `json:"monitor_ids"`
	CreatedAt   time.Time `json:"created_at"`
}

type Activity struct {
	ID      int64     `json:"id"`
	Time    time.Time `json:"time"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
}

// BackendMetric is one row of backend_metrics (or a time bucket of them).
type BackendMetric struct {
	Time        time.Time `json:"time"`
	BackendID   int       `json:"backend_id"`
	RPS         float64   `json:"rps"`
	ErrorRate   float64   `json:"error_rate"`
	P95Ms       float64   `json:"p95_ms"`
	HealthScore float64   `json:"health_score"`
	Active      int       `json:"active"`
}

// GatewayMetric is one row of gateway_metrics (or a time bucket of them).
type GatewayMetric struct {
	Time      time.Time `json:"time"`
	RPS       float64   `json:"rps"`
	ErrorRate float64   `json:"error_rate"`
	P50Ms     float64   `json:"p50_ms"`
	P95Ms     float64   `json:"p95_ms"`
}

// DailyUptime is one day of one monitor from the check_daily aggregate.
type DailyUptime struct {
	Day        time.Time `json:"day"`
	MonitorID  int       `json:"monitor_id"`
	Total      int64     `json:"total"`
	OK         int64     `json:"ok"`
	AvgLatency float64   `json:"avg_latency_ms"`
}
