"use client";

import { clsx } from "clsx";
import { ArrowUpRight } from "lucide-react";
import Link from "next/link";
import { useMemo, useState } from "react";
import { Legend, TimeChart, type SeriesDef } from "@/components/dashboard/charts";
import { ButtonLink } from "@/components/ui/button";
import { Card, CardHeader, Empty, PageHeader, Skeleton } from "@/components/ui/card";
import { Badge, ScoreBar, StatusPill } from "@/components/ui/status";
import { algorithmLabel, fmtMs, fmtPct, fmtRps, timeAgo } from "@/lib/format";
import { useApi, useNow } from "@/lib/hooks";
import { useLive, useLiveEvent } from "@/lib/live";
import { IncidentRow } from "@/components/dashboard/incident-row";
import type { Activity, GatewayPoint, LiveBackend, Overview } from "@/lib/types";

const rpsSeries: SeriesDef[] = [{ key: "rps", label: "Requests/s", color: "var(--color-ink)", format: (v) => `${fmtRps(v)} req/s` }];
const latSeries: SeriesDef[] = [
  { key: "p95", label: "p95", color: "var(--color-warn)", format: fmtMs },
  { key: "p50", label: "p50", color: "var(--color-ink)", format: fmtMs },
];

export default function OverviewPage() {
  const { tick, history } = useLive();
  const overview = useApi<Overview>("/overview", { refresh: 10_000 });
  const live = useApi<{ backends: LiveBackend[] }>("/live", { refresh: 5_000 });
  const activity = useApi<Activity[]>("/activity", { refresh: 15_000 });
  const [since] = useState(() => new Date(Date.now() - 15 * 60_000).toISOString());
  const past = useApi<{ points: GatewayPoint[] }>(`/gateway/metrics?from=${encodeURIComponent(since)}&step=10s`);
  const now = useNow(5000);

  useLiveEvent(["incident.opened", "incident.resolved", "health.changed", "config.reloaded", "chaos.changed"], () => {
    overview.reload();
    live.reload();
    activity.reload();
  });

  const t = tick ?? overview.data?.traffic ?? null;
  const backends = t?.backends ?? [];
  const extra = new Map((live.data?.backends ?? []).map((b) => [b.id, b]));

  const series = useMemo(() => {
    const firstLive = history.length ? new Date(history[0].time).getTime() : Infinity;
    const old = (past.data?.points ?? [])
      .map((p) => ({ t: new Date(p.time).getTime(), rps: p.rps, p50: p.p50_ms || null, p95: p.p95_ms || null }))
      .filter((p) => p.t < firstLive - 1000);
    const fresh = history.map((h) => ({
      t: new Date(h.time).getTime(),
      rps: h.total.rps,
      p50: h.total.rps > 0 ? h.total.p50_ms : null,
      p95: h.total.rps > 0 ? h.total.p95_ms : null,
    }));
    return [...old, ...fresh];
  }, [history, past.data]);

  const states = overview.data?.backend_states;
  const enabledCount = states ? Object.values(states).reduce((a, b) => a + b, 0) : 0;
  const open = overview.data?.open_incidents ?? [];

  return (
    <>
      <PageHeader
        title="Overview"
        description="Traffic through the gateway and the health of every server, updated each second."
        action={
          <ButtonLink href="/status/demo" target="_blank" size="sm">
            Public status page <ArrowUpRight className="size-3.5" />
          </ButtonLink>
        }
      />

      {overview.data && !overview.data.gateway_up && (
        <div className="mb-6 rounded-lg border border-warn/30 bg-warn-soft px-4 py-3 text-[13.5px] text-warn">
          The gateway has not reported in the last 15 seconds. Check that the gateway service is running.
        </div>
      )}

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Kpi label="Requests per second" value={t ? fmtRps(t.total.rps) : null} sub={t ? `${t.total.active} in flight` : ""} />
        <Kpi
          label="p95 latency"
          value={t ? (t.total.rps > 0 ? fmtMs(t.total.p95_ms) : "–") : null}
          sub={t && t.total.rps > 0 ? `p50 ${fmtMs(t.total.p50_ms)}` : "no traffic"}
        />
        <Kpi
          label="Error rate"
          value={t ? fmtPct(t.total.error_rate, 2) : null}
          sub="5xx returned to users"
          tone={t && t.total.error_rate > 0.01 ? "bad" : undefined}
        />
        <Kpi
          label="Healthy servers"
          value={states ? `${states.healthy} of ${enabledCount}` : null}
          sub={
            states
              ? [states.degraded && `${states.degraded} degraded`, states.down && `${states.down} down`, states.recovering && `${states.recovering} recovering`]
                  .filter(Boolean)
                  .join(", ") || "all good"
              : ""
          }
          tone={states && states.down > 0 ? "bad" : states && states.degraded > 0 ? "warn" : undefined}
        />
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-2">
        <Card>
          <CardHeader title="Throughput" description="Last 15 minutes" action={<Legend series={rpsSeries} />} />
          <div className="px-3 pt-4 pb-2">
            {series.length > 1 ? (
              <TimeChart data={series} series={rpsSeries} area yFormat={fmtRps} />
            ) : (
              <Skeleton className="mx-2 h-[200px]" />
            )}
          </div>
        </Card>
        <Card>
          <CardHeader title="Latency" description="Gateway to user, last 15 minutes" action={<Legend series={latSeries} />} />
          <div className="px-3 pt-4 pb-2">
            {series.length > 1 ? (
              <TimeChart data={series} series={latSeries} yFormat={(v) => `${Math.round(v)}`} />
            ) : (
              <Skeleton className="mx-2 h-[200px]" />
            )}
          </div>
        </Card>
      </div>

      <Card className="mt-4">
        <CardHeader
          title="Servers"
          description={t ? t.pools.map((p) => `${p.name}: ${algorithmLabel[p.algorithm]}`).join(" · ") : "Loading…"}
          action={
            <ButtonLink href="/dashboard/pools" size="sm" variant="ghost">
              Manage
            </ButtonLink>
          }
        />
        <div className="overflow-x-auto">
          <table className="w-full min-w-[820px] text-left">
            <thead>
              <tr className="border-b border-line text-[12.5px] text-ink-3">
                <th className="px-5 py-2.5 font-normal">Server</th>
                <th className="px-3 py-2.5 font-normal">State</th>
                <th className="px-3 py-2.5 font-normal">Health score</th>
                <th className="px-3 py-2.5 font-normal">Traffic share</th>
                <th className="px-3 py-2.5 text-right font-normal">Req/s</th>
                <th className="px-3 py-2.5 text-right font-normal">p95</th>
                <th className="px-3 py-2.5 text-right font-normal">Errors</th>
                <th className="px-5 py-2.5 text-right font-normal">In flight</th>
              </tr>
            </thead>
            <tbody>
              {!t &&
                [0, 1, 2].map((i) => (
                  <tr key={i} className="border-b border-line last:border-0">
                    <td colSpan={8} className="px-5 py-3">
                      <Skeleton className="h-5" />
                    </td>
                  </tr>
                ))}
              {backends.map((b) => {
                const x = extra.get(b.id);
                const reason = x?.health?.reason;
                return (
                  <tr key={b.id} className={clsx("border-b border-line last:border-0", !b.enabled && "opacity-50")}>
                    <td className="px-5 py-3">
                      <Link href={`/dashboard/servers/${b.id}`} className="font-medium text-ink hover:underline">
                        {b.name}
                      </Link>
                      <span className="ml-2 text-[12.5px] text-ink-3">{b.pool}</span>
                      {x?.chaos && (
                        <Badge tone="bad" className="ml-2">
                          chaos: {x.chaos.mode}
                        </Badge>
                      )}
                    </td>
                    <td className="px-3 py-3">
                      <div className="flex items-center gap-2">
                        {b.enabled ? <StatusPill state={b.state} /> : <Badge>Disabled</Badge>}
                        {b.ejected && <Badge tone="bad">ejected</Badge>}
                      </div>
                      {reason && b.state !== "healthy" && <p className="mt-1 max-w-[220px] truncate text-[12px] text-ink-3">{reason}</p>}
                    </td>
                    <td className="px-3 py-3">
                      <ScoreBar score={b.score} state={b.state} />
                    </td>
                    <td className="px-3 py-3">
                      <div className="flex items-center gap-2">
                        <div className="h-1.5 w-24 overflow-hidden rounded-full bg-sunken">
                          <div className="h-full rounded-full bg-ink transition-[width] duration-500" style={{ width: `${b.share * 100}%` }} />
                        </div>
                        <span className="tnum w-11 text-right text-[13px] text-ink-2">{fmtPct(b.share, 0)}</span>
                      </div>
                    </td>
                    <td className="tnum px-3 py-3 text-right text-[13.5px]">{fmtRps(b.rps)}</td>
                    <td className="tnum px-3 py-3 text-right text-[13.5px]">{b.rps > 0 ? fmtMs(b.p95_ms) : "–"}</td>
                    <td className={clsx("tnum px-3 py-3 text-right text-[13.5px]", b.error_rate > 0.01 && "text-bad")}>
                      {b.rps > 0 ? fmtPct(b.error_rate, 1) : "–"}
                    </td>
                    <td className="tnum px-5 py-3 text-right text-[13.5px]">{b.active}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Card>

      <div className="mt-4 grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader
            title="Open incidents"
            action={
              <ButtonLink href="/dashboard/incidents" size="sm" variant="ghost">
                All incidents
              </ButtonLink>
            }
          />
          {overview.loading && !overview.data ? (
            <div className="p-5">
              <Skeleton className="h-10" />
            </div>
          ) : open.length === 0 ? (
            <Empty title="Nothing is broken">Incidents open here when a server degrades or goes down.</Empty>
          ) : (
            <ul>
              {open.map((i) => (
                <IncidentRow key={i.id} incident={i} now={now} />
              ))}
            </ul>
          )}
        </Card>
        <Card>
          <CardHeader title="Recent activity" description="Config changes, incidents and chaos runs" />
          {activity.data && activity.data.length === 0 && <Empty title="No activity yet" />}
          <ul className="max-h-[320px] overflow-y-auto">
            {(activity.data ?? []).slice(0, 20).map((a) => (
              <li key={a.id} className="flex items-start gap-3 border-b border-line px-5 py-2.5 text-[13.5px] last:border-0">
                <span
                  className={clsx(
                    "mt-[7px] size-1.5 shrink-0 rounded-full",
                    a.kind === "incident" ? "bg-bad" : a.kind === "chaos" ? "bg-warn" : "bg-ink-3",
                  )}
                />
                <span className="flex-1 text-ink">{a.message}</span>
                <span className="shrink-0 text-[12px] text-ink-3">{timeAgo(a.time, now)}</span>
              </li>
            ))}
          </ul>
        </Card>
      </div>
    </>
  );
}

function Kpi({ label, value, sub, tone }: { label: string; value: string | null; sub?: string; tone?: "bad" | "warn" }) {
  return (
    <div className="rounded-lg border border-line bg-surface px-4 py-3.5">
      <p className="text-[12.5px] text-ink-2">{label}</p>
      {value === null ? (
        <Skeleton className="mt-1.5 h-7 w-20" />
      ) : (
        <p
          className={clsx(
            "tnum mt-0.5 text-[26px] font-semibold tracking-[-0.02em]",
            tone === "bad" ? "text-bad" : tone === "warn" ? "text-warn" : "text-ink",
          )}
        >
          {value}
        </p>
      )}
      <p className="truncate text-[12px] text-ink-3">{sub || " "}</p>
    </div>
  );
}
