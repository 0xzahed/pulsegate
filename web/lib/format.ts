import type { Algorithm, HealthState } from "./types";

export function fmtMs(ms: number | null | undefined): string {
  if (ms == null || Number.isNaN(ms)) return "–";
  if (ms >= 1000) return `${(ms / 1000).toFixed(ms >= 10_000 ? 0 : 1)} s`;
  if (ms >= 100) return `${Math.round(ms)} ms`;
  return `${ms.toFixed(ms < 10 ? 1 : 0)} ms`;
}

export function fmtRps(rps: number | null | undefined): string {
  if (rps == null) return "–";
  if (rps >= 1000) return `${(rps / 1000).toFixed(1)}k`;
  if (rps >= 100) return Math.round(rps).toString();
  return rps.toFixed(rps < 10 ? 1 : 0);
}

export function fmtPct(ratio: number | null | undefined, digits = 1): string {
  if (ratio == null || ratio < 0) return "–";
  const v = ratio * 100;
  if (v === 100) return "100%";
  return `${v.toFixed(digits)}%`;
}

export function fmtUptime(ratio: number | null | undefined): string {
  if (ratio == null || ratio < 0) return "No data";
  if (ratio === 1) return "100%";
  return `${(Math.floor(ratio * 10000) / 100).toFixed(2)}%`;
}

export function fmtDuration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${s % 60}s`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h}h ${m % 60}m`;
  return `${Math.floor(h / 24)}d ${h % 24}h`;
}

export function timeAgo(iso: string, now = Date.now()): string {
  const diff = now - new Date(iso).getTime();
  if (diff < 5_000) return "just now";
  return `${fmtDuration(diff)} ago`;
}

export function fmtTime(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

export function fmtDateTime(iso: string): string {
  return new Date(iso).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

export const algorithmLabel: Record<Algorithm, string> = {
  round_robin: "Round robin",
  least_conn: "Least connections",
  weighted: "Weighted",
  adaptive: "Adaptive",
};

export const algorithmHint: Record<Algorithm, string> = {
  round_robin: "Each server in turn. Ignores how busy or slow a server is.",
  least_conn: "Send to the server with the fewest requests in flight.",
  weighted: "Follow the weights you set, smoothly interleaved.",
  adaptive: "Weights scaled by live health score, then least load. Slow or failing servers get less.",
};

export const stateLabel: Record<HealthState, string> = {
  healthy: "Healthy",
  degraded: "Degraded",
  down: "Down",
  recovering: "Recovering",
  unknown: "Waiting",
};
