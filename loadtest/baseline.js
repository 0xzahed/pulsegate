// k6 load test for PulseGate.
// Run: docker run --rm --network pulsegate_default -v "$PWD/loadtest:/scripts" grafana/k6 run \
//        -e TARGET=http://gateway:8080 -e VUS=100 -e DURATION=60s /scripts/baseline.js
import http from 'k6/http';
import { check } from 'k6';

export const options = {
  vus: Number(__ENV.VUS || 100),
  duration: __ENV.DURATION || '60s',
  summaryTrendStats: ['avg', 'p(50)', 'p(95)', 'p(99)', 'max'],
  thresholds: { http_req_failed: ['rate<0.05'] },
};

const target = __ENV.TARGET || 'http://gateway:8080';

export default function () {
  const res = http.get(`${target}/api/items/${Math.floor(Math.random() * 1000)}`);
  check(res, { 'status is 200': (r) => r.status === 200 });
}

export function handleSummary(data) {
  const name = __ENV.NAME || 'run';
  const m = data.metrics;
  const out = {
    name,
    requests: m.http_reqs.values.count,
    rps: m.http_reqs.values.rate,
    failed_rate: m.http_req_failed.values.rate,
    p50_ms: m.http_req_duration.values['p(50)'],
    p95_ms: m.http_req_duration.values['p(95)'],
    p99_ms: m.http_req_duration.values['p(99)'],
    avg_ms: m.http_req_duration.values.avg,
  };
  return {
    stdout: JSON.stringify(out) + '\n',
    [`/scripts/results/${name}.json`]: JSON.stringify(out, null, 2),
  };
}
