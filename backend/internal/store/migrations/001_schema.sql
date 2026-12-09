CREATE EXTENSION IF NOT EXISTS timescaledb;

CREATE TABLE users (
    id            BIGSERIAL PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE pools (
    id          SERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    path_prefix TEXT NOT NULL DEFAULT '/',
    algorithm   TEXT NOT NULL DEFAULT 'adaptive'
                CHECK (algorithm IN ('round_robin','least_conn','weighted','adaptive')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE backends (
    id         SERIAL PRIMARY KEY,
    pool_id    INT NOT NULL REFERENCES pools(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    url        TEXT NOT NULL,
    weight     INT NOT NULL DEFAULT 1 CHECK (weight BETWEEN 1 AND 100),
    enabled    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (pool_id, url)
);

CREATE TABLE monitors (
    id              SERIAL PRIMARY KEY,
    backend_id      INT REFERENCES backends(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    type            TEXT NOT NULL CHECK (type IN ('http','tcp','ssl')),
    target          TEXT NOT NULL,
    interval_sec    INT NOT NULL DEFAULT 10 CHECK (interval_sec BETWEEN 2 AND 3600),
    timeout_ms      INT NOT NULL DEFAULT 2000 CHECK (timeout_ms BETWEEN 100 AND 60000),
    expected_status INT NOT NULL DEFAULT 200,
    keyword         TEXT NOT NULL DEFAULT '',
    enabled         BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX monitors_backend_uniq ON monitors(backend_id) WHERE backend_id IS NOT NULL;

CREATE TABLE check_results (
    time        TIMESTAMPTZ NOT NULL,
    monitor_id  INT NOT NULL,
    ok          BOOLEAN NOT NULL,
    status_code INT NOT NULL DEFAULT 0,
    latency_ms  REAL NOT NULL DEFAULT 0,
    error       TEXT NOT NULL DEFAULT '',
    ssl_days    INT
);
SELECT create_hypertable('check_results', 'time', chunk_time_interval => INTERVAL '1 day');
CREATE INDEX ON check_results (monitor_id, time DESC);
SELECT add_retention_policy('check_results', INTERVAL '30 days');

CREATE TABLE backend_metrics (
    time         TIMESTAMPTZ NOT NULL,
    backend_id   INT NOT NULL,
    rps          REAL NOT NULL,
    error_rate   REAL NOT NULL,
    p95_ms       REAL NOT NULL,
    health_score REAL NOT NULL,
    active       INT NOT NULL DEFAULT 0
);
SELECT create_hypertable('backend_metrics', 'time', chunk_time_interval => INTERVAL '1 day');
CREATE INDEX ON backend_metrics (backend_id, time DESC);
SELECT add_retention_policy('backend_metrics', INTERVAL '30 days');

CREATE TABLE gateway_metrics (
    time       TIMESTAMPTZ NOT NULL,
    rps        REAL NOT NULL,
    error_rate REAL NOT NULL,
    p50_ms     REAL NOT NULL,
    p95_ms     REAL NOT NULL
);
SELECT create_hypertable('gateway_metrics', 'time', chunk_time_interval => INTERVAL '1 day');
SELECT add_retention_policy('gateway_metrics', INTERVAL '30 days');

CREATE TABLE incidents (
    id          BIGSERIAL PRIMARY KEY,
    monitor_id  INT NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    backend_id  INT REFERENCES backends(id) ON DELETE CASCADE,
    severity    TEXT NOT NULL CHECK (severity IN ('warning','critical')),
    cause       TEXT NOT NULL DEFAULT '',
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at TIMESTAMPTZ
);
CREATE INDEX ON incidents (started_at DESC);
CREATE UNIQUE INDEX incidents_one_open ON incidents(monitor_id) WHERE resolved_at IS NULL;

CREATE TABLE alert_channels (
    id         SERIAL PRIMARY KEY,
    type       TEXT NOT NULL CHECK (type IN ('telegram','email')),
    name       TEXT NOT NULL,
    target     TEXT NOT NULL,
    enabled    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE alert_log (
    id          BIGSERIAL PRIMARY KEY,
    incident_id BIGINT REFERENCES incidents(id) ON DELETE CASCADE,
    channel_id  INT REFERENCES alert_channels(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    ok          BOOLEAN NOT NULL,
    error       TEXT NOT NULL DEFAULT '',
    sent_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE status_pages (
    id          SERIAL PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,40}$'),
    title       TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    monitor_ids INT[] NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE activity (
    id      BIGSERIAL PRIMARY KEY,
    time    TIMESTAMPTZ NOT NULL DEFAULT now(),
    kind    TEXT NOT NULL,
    message TEXT NOT NULL
);
CREATE INDEX ON activity (time DESC);
