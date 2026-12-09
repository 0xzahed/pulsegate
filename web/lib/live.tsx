"use client";

import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { wsURL } from "./api";
import type { LiveEvent, Tick } from "./types";

export type ConnState = "connecting" | "open" | "closed";

interface LiveCtx {
  tick: Tick | null;
  history: Tick[];
  conn: ConnState;
  subscribe: (fn: (e: LiveEvent) => void) => () => void;
}

const Ctx = createContext<LiveCtx | null>(null);
const HISTORY = 300; // five minutes of one-second ticks

/** One WebSocket per dashboard session. Keeps the last five minutes of ticks. */
export function LiveProvider({ children }: { children: ReactNode }) {
  const [tick, setTick] = useState<Tick | null>(null);
  const [history, setHistory] = useState<Tick[]>([]);
  const [conn, setConn] = useState<ConnState>("connecting");
  const subs = useRef(new Set<(e: LiveEvent) => void>());

  useEffect(() => {
    let ws: WebSocket | null = null;
    let retry = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let stopped = false;

    const connect = () => {
      const url = wsURL();
      if (!url) {
        setConn("closed");
        return;
      }
      setConn("connecting");
      ws = new WebSocket(url);
      ws.onopen = () => {
        retry = 0;
        setConn("open");
      };
      ws.onmessage = (m) => {
        let ev: LiveEvent;
        try {
          ev = JSON.parse(m.data);
        } catch {
          return;
        }
        if (ev.type === "traffic.tick") {
          const t = ev.data as Tick;
          setTick(t);
          setHistory((h) => (h.length >= HISTORY ? [...h.slice(h.length - HISTORY + 1), t] : [...h, t]));
        }
        subs.current.forEach((fn) => fn(ev));
      };
      ws.onclose = () => {
        setConn("closed");
        if (stopped) return;
        retry = Math.min(retry + 1, 6);
        timer = setTimeout(connect, 500 * 2 ** retry);
      };
    };
    connect();
    return () => {
      stopped = true;
      clearTimeout(timer);
      ws?.close();
    };
  }, []);

  const subscribe = useCallback((fn: (e: LiveEvent) => void) => {
    subs.current.add(fn);
    return () => {
      subs.current.delete(fn);
    };
  }, []);

  return <Ctx.Provider value={{ tick, history, conn, subscribe }}>{children}</Ctx.Provider>;
}

export function useLive() {
  const c = useContext(Ctx);
  if (!c) throw new Error("useLive must be used inside LiveProvider");
  return c;
}

/** Run `fn` for every live event whose type is in `types`. */
export function useLiveEvent(types: string[], fn: (e: LiveEvent) => void) {
  const { subscribe } = useLive();
  const fnRef = useRef(fn);
  useEffect(() => {
    fnRef.current = fn;
  });
  const key = types.join(",");
  useEffect(
    () =>
      subscribe((e) => {
        if (key.split(",").includes(e.type)) fnRef.current(e);
      }),
    [subscribe, key],
  );
}
