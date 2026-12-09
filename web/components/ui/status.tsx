import { clsx } from "clsx";
import { stateLabel } from "@/lib/format";
import type { HealthState } from "@/lib/types";

const tone: Record<HealthState, { dot: string; pill: string }> = {
  healthy: { dot: "bg-ok", pill: "bg-ok-soft text-ok" },
  degraded: { dot: "bg-warn", pill: "bg-warn-soft text-warn" },
  down: { dot: "bg-bad", pill: "bg-bad-soft text-bad" },
  recovering: { dot: "bg-info", pill: "bg-info-soft text-info" },
  unknown: { dot: "bg-idle", pill: "bg-idle-soft text-ink-2" },
};

export function StatusDot({ state, className }: { state: HealthState; className?: string }) {
  return (
    <span className={clsx("relative inline-flex size-2 shrink-0", className)} aria-hidden>
      {state === "down" && <span className="absolute inline-flex size-full animate-ping rounded-full bg-bad opacity-40" />}
      <span className={clsx("relative inline-flex size-2 rounded-full", tone[state].dot)} />
    </span>
  );
}

export function StatusPill({ state, label }: { state: HealthState; label?: string }) {
  return (
    <span
      className={clsx(
        "inline-flex h-6 items-center gap-1.5 rounded-full px-2 text-[12px] font-medium whitespace-nowrap",
        tone[state].pill,
      )}
    >
      <StatusDot state={state} />
      {label ?? stateLabel[state]}
    </span>
  );
}

export function Badge({
  children,
  tone: t = "neutral",
  className,
}: {
  children: React.ReactNode;
  tone?: "neutral" | "ok" | "warn" | "bad" | "info" | "brand";
  className?: string;
}) {
  const tones = {
    neutral: "bg-sunken text-ink-2",
    ok: "bg-ok-soft text-ok",
    warn: "bg-warn-soft text-warn",
    bad: "bg-bad-soft text-bad",
    info: "bg-info-soft text-info",
    brand: "bg-brand-soft text-brand-ink",
  };
  return (
    <span
      className={clsx("inline-flex h-5 items-center rounded px-1.5 text-[12px] font-medium whitespace-nowrap", tones[t], className)}
    >
      {children}
    </span>
  );
}

/** A thin bar showing a 0-100 health score, coloured by band. */
export function ScoreBar({ score, state }: { score: number; state: HealthState }) {
  const s = Math.max(0, Math.min(100, score));
  const color =
    state === "down" ? "bg-bad" : state === "recovering" ? "bg-info" : s >= 70 ? "bg-ok" : s >= 30 ? "bg-warn" : "bg-bad";
  return (
    <div className="flex items-center gap-2">
      <div className="h-1.5 w-16 overflow-hidden rounded-full bg-sunken">
        <div className={clsx("h-full rounded-full transition-[width] duration-500", color)} style={{ width: `${s}%` }} />
      </div>
      <span className="tnum w-7 text-right text-[13px] text-ink-2">{Math.round(s)}</span>
    </div>
  );
}
