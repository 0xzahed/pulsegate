"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError } from "./api";

/** Fetch a JSON endpoint, optionally refreshing on an interval. */
export function useApi<T>(path: string | null, opts: { refresh?: number } = {}) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  const [loading, setLoading] = useState(path !== null);
  const pathRef = useRef(path);
  pathRef.current = path;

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
      if (pathRef.current === p) setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (path === null) return;
    setLoading(true);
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
