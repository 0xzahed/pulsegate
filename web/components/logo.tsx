import { clsx } from "clsx";

/** PulseGate mark: a gate (two posts) with a heartbeat running through it. */
export function LogoMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={clsx("size-6", className)} aria-hidden>
      <rect x="1" y="1" width="22" height="22" rx="5" fill="currentColor" />
      <path d="M6 6v12M18 6v12" stroke="var(--color-paper)" strokeWidth="1.6" strokeLinecap="round" />
      <path
        d="M3.5 12.5h4.2l1.6-3.6 2.4 7 2-5.2 1.3 1.8h5.5"
        fill="none"
        stroke="#7fd6a7"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

export function Logo({ className }: { className?: string }) {
  return (
    <span className={clsx("inline-flex items-center gap-2 font-semibold tracking-[-0.01em] text-ink", className)}>
      <LogoMark />
      PulseGate
    </span>
  );
}
