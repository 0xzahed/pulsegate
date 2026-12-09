"use client";

import { ArrowLeft } from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useMemo, useState } from "react";
import { ChaosControls } from "@/components/dashboard/chaos-controls";
import { Legend, TimeChart, type SeriesDef } from "@/components/dashboard/charts";
import { Card, CardHeader, PageHeader, Skeleton } from "@/components/ui/card";
import { FormError } from "@/components/ui/form";
import { Segmented } from "@/components/ui/segmented";
import { Badge, StatusPill } from "@/components/ui/status";
import { fmtMs, fmtPct, fmtRps, timeAgo } from "@/lib/format";
import { rangePath, ranges, useApi, useNow, type RangeKey } from "@/lib/hooks";
import { useLiveEvent } from "@/lib/live";
import type { BackendPoint, LiveBackend } from "@/lib/types";

const score: SeriesDef[] = [{ key: "score", label: "Health score", color: "var(--color-brand)", format: (v) => `${Math.round(v)}` }];
const lat: SeriesDef[] = [{ key: "p95", label: "p95 latency", color: "var(--color-warn)", format: fmtMs }];
const rps: SeriesDef[] = [{ key: "rps", label: "Requests/s", color: "var(--color-info)", format: fmtRps }];
const err: SeriesDef[] = [{ key: "err", label: "Error rate", color: "var(--color-bad)", format: (v) => fmtPct(v / 100) }];

export default function ServerPage() {
  const { id } = useParams<{ id: string }>();
  const [range, setRange] = useState<RangeKey>("1h");
  const server = useApi<LiveBackend>(`/backends/${id}`, { refresh: 5000 });
  const metrics = useApi<{ points: BackendPoint[] }>(rangePath(`/backends/${id}/metrics`, range), { refresh: 15000 });
  const now = useNow(1000);
  useLiveEvent(["health.changed", "chaos.changed"], () => server.reload());

  const data = useMemo(
    () =>
      (metrics.data?.points ?? []).map((p) => ({
        t: new Date(p.time).getTime(),
        score: p.health_score,
        p95: p.p95_ms,
        rps: p.rps,
        err: p.error_rate * 100,
      })),
    [metrics.data],
  );

  const s = server.data;
  const h = s?.health;

  return (
    <>
      <Link href="/dashboard/pools" className="mb-3 inline-flex items-center gap-1 text-[13px] text-ink-2 hover:text-ink">
        <ArrowLeft className="size-3.5" /> Pools & servers
      </Link>
      <PageHeader
        title={s?.name ?? "Server"}
        description={s ? <span className="font-mono text-[13px]">{s.url}</span> : undefined}
        action={<Segmented label="Time range" value={range} onChange={setRange} options={ranges.map((r) => ({ value: r.value, label: r.value }))} />}
      />
      {server.error && <FormError message={server.error.message} />}
      {!s && server.loading && <Skeleton className="h-28" />}
      {s && (
        <>
          <div className="mb-5 grid gap-px overflow-hidden rounded-lg border border-line bg-line sm:grid-cols-2 lg:grid-cols-5">
            <Stat label="State">{h ? <StatusPill state={h.state} /> : <Badge>Waiting</Badge>}</Stat>
            <Stat label="Health score">
              <span className="tnum text-xl font-semibold">{h ? Math.round(h.score) : "–"}</span>
            </Stat>
            <Stat label="Check latency">
              <span className="tnum text-xl font-semibold">{h ? fmtMs(h.latency_ms) : "–"}</span>
            </Stat>
            <Stat label="Pool">
              <span className="text-[15px] font-medium">{s.pool}</span>
              <span className="ml-2 text-[12px] text-ink-3">weight {s.weight}</span>
            </Stat>
            <Stat label="Last check">
              <span className="text-[15px] font-medium">{h ? timeAgo(h.last_check_at, now) : "–"}</span>
            </Stat>
          </div>
          {h?.reason && <p className="mb-5 rounded-md border border-line bg-surface px-4 py-3 text-[13px] text-ink-2">{h.reason}</p>}
          {!s.enabled && <p className="mb-5 rounded-md border border-warn/30 bg-warn-soft px-4 py-3 text-[13px] text-warn">This server is disabled and receives no traffic.</p>}
        </>
      )}

      <div className="grid gap-5 lg:grid-cols-2">
        <ChartCard title="Health score" series={score} data={data} domain={[0, 100]} loading={metrics.loading} />
        <ChartCard title="p95 latency" series={lat} data={data} yFormat={fmtMs} loading={metrics.loading} />
        <ChartCard title="Requests per second" series={rps} data={data} yFormat={fmtRps} area loading={metrics.loading} />
        <ChartCard title="Error rate" series={err} data={data} yFormat={(v) => `${v}%`} loading={metrics.loading} />
      </div>

      {s && (
        <Card className="mt-5">
          <CardHeader title="Chaos test" description="Break this server on purpose and watch the gateway route around it." />
          <div className="p-5">
            <ChaosControls backendId={s.id} name={s.name} chaos={s.chaos} onChange={server.reload} />
          </div>
        </Card>
      )}
    </>
  );
}

function Stat({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="bg-surface px-5 py-4">
      <p className="mb-1.5 text-[12px] text-ink-3">{label}</p>
      <div className="flex items-center">{children}</div>
    </div>
  );
}

function ChartCard({
  title,
  series,
  data,
  yFormat,
  domain,
  area,
  loading,
}: {
  title: string;
  series: SeriesDef[];
  data: Record<string, number | null>[];
  yFormat?: (v: number) => string;
  domain?: [number, number];
  area?: boolean;
  loading: boolean;
}) {
  return (
    <Card>
      <CardHeader title={title} action={<Legend series={series} />} />
      <div className="p-4">
        {loading && data.length === 0 ? (
          <Skeleton className="h-[200px]" />
        ) : data.length === 0 ? (
          <p className="flex h-[200px] items-center justify-center text-[13px] text-ink-3">No data in this range yet</p>
        ) : (
          <TimeChart data={data} series={series} yFormat={yFormat} yDomain={domain} area={area} />
        )}
      </div>
    </Card>
  );
}
