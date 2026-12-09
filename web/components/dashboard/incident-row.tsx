import { clsx } from "clsx";
import Link from "next/link";
import { fmtDuration, timeAgo } from "@/lib/format";
import type { Incident } from "@/lib/types";

export function IncidentRow({ incident: i, now }: { incident: Incident; now: number }) {
  const open = !i.resolved_at;
  const end = i.resolved_at ? new Date(i.resolved_at).getTime() : now;
  return (
    <li className="flex items-start gap-3 border-b border-line px-5 py-3 last:border-0">
      <span className={clsx("mt-1.5 size-2 shrink-0 rounded-full", !open ? "bg-ok" : i.severity === "critical" ? "bg-bad" : "bg-warn")} />
      <div className="min-w-0 flex-1">
        <p className="text-[13.5px] font-medium text-ink">
          <Link href={`/dashboard/monitors/${i.monitor_id}`} className="hover:underline">{i.monitor_name}</Link> {open ? (i.severity === "critical" ? "is down" : "is degraded") : "recovered"}
        </p>
        <p className="truncate text-[12.5px] text-ink-2">{i.cause}</p>
      </div>
      <div className="shrink-0 text-right text-[12px] text-ink-3">
        <p>{timeAgo(i.started_at, now)}</p>
        <p className="tnum">{open ? `open ${fmtDuration(end - new Date(i.started_at).getTime())}` : `lasted ${fmtDuration(end - new Date(i.started_at).getTime())}`}</p>
      </div>
    </li>
  );
}
