"use client";

import { ArrowLeft, Pause, Play, Trash2 } from "lucide-react";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { Legend, TimeChart, type SeriesDef } from "@/components/dashboard/charts";
import { Button } from "@/components/ui/button";
import { Card, CardHeader, PageHeader, Skeleton } from "@/components/ui/card";
import { FormError } from "@/components/ui/form";
import { Segmented } from "@/components/ui/segmented";
import { Badge, StatusPill } from "@/components/ui/status";
import { useToast } from "@/components/ui/toast";
import { api, ApiError } from "@/lib/api";
import { fmtDateTime, fmtMs, fmtUptime, timeAgo } from "@/lib/format";
import { rangePath, ranges, useApi, useNow, type RangeKey } from "@/lib/hooks";
import type { CheckResult, MonitorView } from "@/lib/types";

const lat: SeriesDef[] = [{ key: "ms", label: "Response time", color: "var(--color-brand)", format: fmtMs }];

export default function MonitorPage() {
  const { id } = useParams<{ id: string }>();
  const router = useRouter();
  const toast = useToast();
  const [range, setRange] = useState<RangeKey>("1h");
  const monitor = useApi<MonitorView>(`/monitors/${id}`, { refresh: 10000 });
  const results = useApi<CheckResult[]>(rangePath(`/monitors/${id}/results`, range), { refresh: 15000 });
  const now = useNow(1000);

  const data = useMemo(
    () =>
      [...(results.data ?? [])]
        .sort((a, b) => a.time.localeCompare(b.time))
        .map((r) => ({ t: new Date(r.time).getTime(), ms: r.ok ? r.latency_ms : null })),
    [results.data],
  );
  const recent = (results.data ?? []).slice(0, 15);
  const m = monitor.data;

  async function setEnabled(enabled: boolean) {
    try {
      await api(`/monitors/${id}`, { method: "PATCH", json: { enabled } });
      toast(enabled ? "Monitor resumed" : "Monitor paused");
      monitor.reload();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Update failed", "bad");
    }
  }

  async function remove() {
    if (!confirm(`Delete monitor ${m?.name}? Its history is deleted too.`)) return;
    try {
      await api(`/monitors/${id}`, { method: "DELETE" });
      toast("Monitor deleted");
      router.push("/dashboard/monitors");
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Delete failed", "bad");
    }
  }

  return (
    <>
      <Link href="/dashboard/monitors" className="mb-3 inline-flex items-center gap-1 text-[13px] text-ink-2 hover:text-ink">
        <ArrowLeft className="size-3.5" /> Monitors
      </Link>
      <PageHeader
        title={m?.name ?? "Monitor"}
        description={m && <span className="font-mono text-[13px]">{m.type.toUpperCase()} · {m.target}</span>}
        action={
          m && (
            <>
              <Button onClick={() => setEnabled(!m.enabled)}>
                {m.enabled ? <Pause className="size-4" /> : <Play className="size-4" />} {m.enabled ? "Pause" : "Resume"}
              </Button>
              {m.backend_id == null && (
                <Button variant="danger" onClick={remove}>
                  <Trash2 className="size-4" /> Delete
                </Button>
              )}
            </>
          )
        }
      />
      {monitor.error && <FormError message={monitor.error.message} />}
      {!m && monitor.loading && <Skeleton className="h-28" />}
      {m && (
        <div className="mb-5 grid gap-px overflow-hidden rounded-lg border border-line bg-line sm:grid-cols-2 lg:grid-cols-5">
          <Cell label="Status">{m.enabled ? <StatusPill state={m.health?.state ?? "unknown"} /> : <Badge tone="warn">Paused</Badge>}</Cell>
          <Cell label="Uptime 24h">{fmtUptime(m.uptime.h24)}</Cell>
          <Cell label="Uptime 7d">{fmtUptime(m.uptime.d7)}</Cell>
          <Cell label="Uptime 30d">{fmtUptime(m.uptime.d30)}</Cell>
          <Cell label="Last check">{m.last_result ? timeAgo(m.last_result.time, now) : "–"}</Cell>
        </div>
      )}
      <Card>
        <CardHeader
          title="Response time"
          action={
            <>
              <Legend series={lat} />
              <Segmented size="sm" label="Time range" value={range} onChange={setRange} options={ranges.map((r) => ({ value: r.value, label: r.value }))} />
            </>
          }
        />
        <div className="p-4">
          {data.length === 0 ? (
            <p className="flex h-[220px] items-center justify-center text-[13px] text-ink-3">No checks in this range yet</p>
          ) : (
            <TimeChart data={data} series={lat} height={220} yFormat={fmtMs} area />
          )}
        </div>
      </Card>
      <Card className="mt-5">
        <CardHeader title="Recent checks" />
        {recent.length === 0 ? (
          <p className="px-5 py-8 text-center text-[13px] text-ink-3">No checks yet</p>
        ) : (
          <ul>
            {recent.map((r) => (
              <li key={r.time} className="flex items-center gap-3 border-b border-line px-5 py-2.5 text-[13px] last:border-0">
                <span className={`size-2 rounded-full ${r.ok ? "bg-ok" : "bg-bad"}`} />
                <span className="w-28 text-ink-2">{fmtDateTime(r.time)}</span>
                <span className="tnum w-16">{r.ok ? fmtMs(r.latency_ms) : "failed"}</span>
                <span className="tnum w-10 text-ink-3">{r.status_code || ""}</span>
                <span className="min-w-0 flex-1 truncate text-ink-3">{r.error}</span>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  );
}

function Cell({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="bg-surface px-5 py-4">
      <p className="mb-1.5 text-[12px] text-ink-3">{label}</p>
      <div className="tnum text-[17px] font-semibold">{children}</div>
    </div>
  );
}
