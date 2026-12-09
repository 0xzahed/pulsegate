"use client";

import { clsx } from "clsx";
import { useParams } from "next/navigation";
import { Logo } from "@/components/logo";
import { Skeleton } from "@/components/ui/card";
import { StatusPill } from "@/components/ui/status";
import { fmtDateTime, fmtUptime } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import type { PublicStatus } from "@/lib/types";

const banner = {
  operational: { text: "All systems operational", cls: "bg-ok-soft text-ok border-ok/25" },
  degraded: { text: "Some systems are degraded", cls: "bg-warn-soft text-warn border-warn/25" },
  outage: { text: "Service disruption", cls: "bg-bad-soft text-bad border-bad/25" },
} as const;

function dayColor(u: number | null) {
  if (u == null) return "bg-line";
  if (u >= 0.999) return "bg-ok";
  if (u >= 0.99) return "bg-[#8fbf6a]";
  if (u >= 0.95) return "bg-warn";
  return "bg-bad";
}

export function StatusView() {
  const { slug } = useParams<{ slug: string }>();
  const status = useApi<PublicStatus>(`/public/status/${slug}`, { refresh: 30000 });
  const s = status.data;

  return (
    <div className="min-h-screen bg-paper">
      <div className="mx-auto max-w-3xl px-5 py-12">
        {status.error && !s && (
          <div className="py-24 text-center">
            <h1 className="text-xl font-semibold">{status.error.status === 404 ? "Status page not found" : "Could not load this status page"}</h1>
            <p className="mt-2 text-ink-2">{status.error.status === 404 ? "Check the link and try again." : status.error.message}</p>
          </div>
        )}
        {!s && !status.error && <Skeleton className="h-64" />}
        {s && (
          <>
            <h1 className="text-[26px] font-semibold tracking-[-0.01em]">{s.title}</h1>
            {s.description && <p className="mt-1.5 text-ink-2">{s.description}</p>}
            <div className={clsx("mt-6 rounded-lg border px-5 py-4 text-[15px] font-medium", banner[s.overall].cls)}>{banner[s.overall].text}</div>

            <div className="mt-6 divide-y divide-line rounded-lg border border-line bg-surface">
              {s.services.length === 0 && <p className="px-5 py-8 text-center text-[13px] text-ink-3">No services on this page yet.</p>}
              {s.services.map((svc) => (
                <div key={svc.id} className="px-5 py-4">
                  <div className="mb-3 flex items-center justify-between gap-3">
                    <p className="font-medium">{svc.name}</p>
                    <div className="flex items-center gap-3">
                      <span className="tnum text-[13px] text-ink-2">{fmtUptime(svc.uptime_90d)} <span className="text-ink-3">90 days</span></span>
                      <StatusPill state={svc.state} />
                    </div>
                  </div>
                  <div className="flex h-8 gap-[2px]" role="img" aria-label={`Uptime over the last ${svc.days.length} days`}>
                    {svc.days.map((d) => (
                      <div
                        key={d.day}
                        title={`${d.day}: ${d.uptime == null ? "no data" : fmtUptime(d.uptime)}`}
                        className={clsx("flex-1 rounded-[2px]", dayColor(d.uptime))}
                      />
                    ))}
                  </div>
                  <div className="mt-1.5 flex justify-between text-[11.5px] text-ink-3">
                    <span>{svc.days.length} days ago</span>
                    <span>Today</span>
                  </div>
                </div>
              ))}
            </div>

            <h2 className="mt-10 mb-3 text-[15px] font-semibold">Recent incidents</h2>
            {s.incidents.length === 0 ? (
              <p className="text-[13.5px] text-ink-2">No incidents in the last 90 days.</p>
            ) : (
              <ul className="divide-y divide-line rounded-lg border border-line bg-surface">
                {s.incidents.map((i) => (
                  <li key={i.id} className="px-5 py-3.5">
                    <p className="text-[14px] font-medium">
                      {i.service} {i.resolved_at ? "had an outage" : i.severity === "critical" ? "is down" : "is degraded"}
                    </p>
                    <p className="text-[13px] text-ink-2">{i.cause}</p>
                    <p className="mt-1 text-[12px] text-ink-3">
                      {fmtDateTime(i.started_at)}
                      {i.resolved_at ? ` – resolved ${fmtDateTime(i.resolved_at)}` : " – ongoing"}
                    </p>
                  </li>
                ))}
              </ul>
            )}
            <footer className="mt-12 flex items-center justify-between text-[12px] text-ink-3">
              <span>Updated {fmtDateTime(s.generated_at)}</span>
              <span className="flex items-center gap-1.5">Powered by <Logo className="h-4" /></span>
            </footer>
          </>
        )}
      </div>
    </div>
  );
}
