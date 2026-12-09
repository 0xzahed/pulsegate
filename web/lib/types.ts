export type Algorithm = "round_robin" | "least_conn" | "weighted" | "adaptive";
export type HealthState = "healthy" | "degraded" | "down" | "recovering" | "unknown";
export type ChaosMode = "kill" | "slow" | "error";

export interface Backend {
  id: number;
  pool_id: number;
  name: string;
  url: string;
  weight: number;
  enabled: boolean;
  created_at: string;
  monitor_id: number | null;
}

export interface Pool {
  id: number;
  name: string;
  path_prefix: string;
  algorithm: Algorithm;
  created_at: string;
  backends: Backend[];
}

export interface Health {
  backend_id: number;
  monitor_id: number;
  score: number;
  state: HealthState;
  active_ok: boolean;
  latency_ms: number;
  reason: string;
  last_check_at: string;
  state_since: string;
}

export interface Chaos {
  backend_id: number;
  mode: ChaosMode;
  until: string;
}

export interface LiveBackend extends Backend {
  pool: string;
  health: Health | null;
  chaos: Chaos | null;
}

export interface BackendTick {
  id: number;
  name: string;
  pool_id: number;
  pool: string;
  rps: number;
  share: number;
  p95_ms: number;
  error_rate: number;
  active: number;
  state: HealthState;
  score: number;
  ejected: boolean;
  enabled: boolean;
}

export interface Tick {
  time: string;
  total: { rps: number; error_rate: number; p50_ms: number; p95_ms: number; active: number };
  backends: BackendTick[];
  pools: { id: number; name: string; algorithm: Algorithm }[];
}

export interface Monitor {
  id: number;
  backend_id: number | null;
  name: string;
  type: "http" | "tcp" | "ssl";
  target: string;
  interval_sec: number;
  timeout_ms: number;
  expected_status: number;
  keyword: string;
  enabled: boolean;
  created_at: string;
}

export interface CheckResult {
  time: string;
  monitor_id: number;
  ok: boolean;
  status_code: number;
  latency_ms: number;
  error: string;
  ssl_days: number | null;
}

export interface MonitorView extends Monitor {
  health: Health | null;
  last_result: CheckResult | null;
  uptime: { h24: number; d7: number; d30: number };
}

export interface Incident {
  id: number;
  monitor_id: number;
  monitor_name: string;
  backend_id: number | null;
  severity: "warning" | "critical";
  cause: string;
  started_at: string;
  resolved_at: string | null;
}

export interface AlertChannel {
  id: number;
  type: "telegram" | "email";
  name: string;
  target: string;
  enabled: boolean;
  created_at: string;
}

export interface StatusPage {
  id: number;
  slug: string;
  title: string;
  description: string;
  monitor_ids: number[];
  created_at: string;
}

export interface Activity {
  id: number;
  time: string;
  kind: "config" | "incident" | "chaos";
  message: string;
}

export interface GatewayPoint {
  time: string;
  rps: number;
  error_rate: number;
  p50_ms: number;
  p95_ms: number;
}

export interface BackendPoint {
  time: string;
  backend_id: number;
  rps: number;
  error_rate: number;
  p95_ms: number;
  health_score: number;
  active: number;
}

export interface Overview {
  gateway_up: boolean;
  traffic: Tick;
  backend_states: Record<HealthState, number>;
  backend_count: number;
  monitor_count: number;
  open_incidents: Incident[];
}

export interface PublicStatus {
  title: string;
  description: string;
  overall: "operational" | "degraded" | "outage";
  services: {
    id: number;
    name: string;
    state: HealthState;
    uptime_90d: number | null;
    days: { day: string; uptime: number | null }[];
  }[];
  incidents: {
    id: number;
    service: string;
    severity: "warning" | "critical";
    cause: string;
    started_at: string;
    resolved_at: string | null;
  }[];
  generated_at: string;
}

export interface LiveEvent<T = unknown> {
  type: string;
  time: string;
  data: T;
}
