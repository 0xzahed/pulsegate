"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError } from "./api";

/** Fetch a JSON endpoint, optionally refreshing on an interval. */
export function useApi<T>(path: string | null, opts: { refresh?: number } = {}) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  const [loadedPath, setLoadedPath] = useState<string | null>(null);
  const loading = path !== null && loadedPath !== path;
  const pathRef = useRef(path);
  useEffect(() => {
    pathRef.current = path;
  });

  const load = useCallback(async () => {
    const p = pathRef.current;
    if (p === null) return;
    try {
      const d = await api<T>(p);
      if (pathRef.current === p) {
        setData(d);
        setError(null);
      }
    } catch (e) {
      if (pathRef.current === p) setError(e instanceof ApiError ? e : new ApiError(0, "error", String(e)));
    } finally {
      if (pathRef.current === p) setLoadedPath(p);
    }
  }, []);

  useEffect(() => {
    if (path === null) return;
    pathRef.current = path;
    load();
    if (!opts.refresh) return;
    const t = setInterval(() => {
      if (document.visibilityState === "visible") load();
    }, opts.refresh);
    return () => clearInterval(t);
  }, [path, opts.refresh, load]);

  return { data, error, loading, reload: load, setData };
}

/** Re-render every `ms` so relative times stay fresh. */
export function useNow(ms = 1000) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(t);
  }, [ms]);
  return now;
}

export const ranges = [
  { value: "1h", label: "1 hour", hours: 1 },
  { value: "6h", label: "6 hours", hours: 6 },
  { value: "24h", label: "24 hours", hours: 24 },
  { value: "7d", label: "7 days", hours: 168 },
] as const;
export type RangeKey = (typeof ranges)[number]["value"];

/** `base?from=...` for the chosen range. `from` is rounded to the minute so the URL stays stable between refreshes. */
export function rangePath(base: string, range: RangeKey): string {
  const hours = ranges.find((r) => r.value === range)!.hours;
  const from = Math.floor((Date.now() - hours * 3600_000) / 60_000) * 60_000;
  return `${base}?from=${encodeURIComponent(new Date(from).toISOString().replace(/\.\d+Z$/, "Z"))}`;
}
