CREATE MATERIALIZED VIEW check_daily
WITH (timescaledb.continuous, timescaledb.materialized_only = false) AS
SELECT time_bucket(INTERVAL '1 day', time) AS day,
       monitor_id,
       count(*)                  AS total,
       count(*) FILTER (WHERE ok) AS ok_count,
       avg(latency_ms)           AS avg_latency
FROM check_results
GROUP BY day, monitor_id
WITH NO DATA;
