// Numbers measured on the demo stack with scripts/compare.sh (k6, 100 virtual
// users, 30 s per run, api-2 slowed to +800 ms per request).
export const slowServerRuns = [
  { algo: "Round robin", rps: 342, p95: 829, p99: 831, failed: 0 },
  { algo: "Least connections", rps: 3493, p95: 29.6, p99: 818, failed: 0 },
  { algo: "Adaptive", rps: 4953, p95: 28.2, p99: 30.7, failed: 0 },
];

// scripts/compare.sh kill: api-2 drops every connection for the whole run.
export const killRun = { requests: 106741, failed: 0, p95: 29.2 };
