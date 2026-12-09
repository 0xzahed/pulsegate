"use client";

import { Plus } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, Empty, PageHeader, Skeleton } from "@/components/ui/card";
import { FormError } from "@/components/ui/form";
import { MonitorModal } from "@/components/dashboard/monitor-modal";
import { Badge, StatusPill } from "@/components/ui/status";
import { fmtMs, fmtUptime, timeAgo } from "@/lib/format";
import { useApi, useNow } from "@/lib/hooks";
import { useLiveEvent } from "@/lib/live";
import type { MonitorView } from "@/lib/types";

export default function MonitorsPage() {
  const monitors = useApi<MonitorView[]>("/monitors", { refresh: 10000 });
  const [open, setOpen] = useState(false);
  const now = useNow(1000);
  useLiveEvent(["health.changed", "config.reloaded"], () => monitors.reload());

  return (
    <>
      <PageHeader
        title="Monitors"
        description="Checks that run on a schedule against any URL, host or certificate. Servers in a pool get a monitor automatically."
        action={
          <Button variant="primary" onClick={() => setOpen(true)}>
            <Plus className="size-4" /> New monitor
          </Button>
        }
      />
      {monitors.error && <FormError message={monitors.error.message} />}
      {monitors.loading && !monitors.data && <Skeleton className="h-64" />}
      {monitors.data && monitors.data.length === 0 && (
        <Card>
          <Empty title="No monitors yet" action={<Button onClick={() => setOpen(true)}>Add a monitor</Button>}>
            Watch a website, an API endpoint, a TCP port or an SSL certificate.
          </Empty>
        </Card>
      )}
      {monitors.data && monitors.data.length > 0 && (
        <Card className="overflow-x-auto">
          <table className="w-full min-w-[760px] text-left text-[13.5px]">
            <thead className="border-b border-line text-[12px] text-ink-3">
              <tr>
                <th className="px-5 py-2.5 font-medium">Monitor</th>
                <th className="px-3 py-2.5 font-medium">Status</th>
                <th className="px-3 py-2.5 font-medium">Latency</th>
                <th className="px-3 py-2.5 font-medium">24h</th>
                <th className="px-3 py-2.5 font-medium">30d</th>
                <th className="px-5 py-2.5 text-right font-medium">Last check</th>
              </tr>
            </thead>
            <tbody>
              {monitors.data.map((m) => (
                <tr key={m.id} className="border-b border-line last:border-0 hover:bg-paper/60">
                  <td className="px-5 py-3">
                    <Link href={`/dashboard/monitors/${m.id}`} className="font-medium text-ink hover:underline">
                      {m.name}
                    </Link>
                    <div className="flex items-center gap-2 text-[12px] text-ink-3">
                      <Badge>{m.type.toUpperCase()}</Badge>
                      <span className="max-w-[260px] truncate font-mono">{m.target}</span>
                      {!m.enabled && <Badge tone="warn">Paused</Badge>}
                    </div>
                  </td>
                  <td className="px-3 py-3">{m.health ? <StatusPill state={m.health.state} /> : <StatusPill state="unknown" />}</td>
                  <td className="tnum px-3 py-3 text-ink-2">{m.last_result ? fmtMs(m.last_result.latency_ms) : "–"}</td>
                  <td className="tnum px-3 py-3 text-ink-2">{fmtUptime(m.uptime.h24)}</td>
                  <td className="tnum px-3 py-3 text-ink-2">{fmtUptime(m.uptime.d30)}</td>
                  <td className="px-5 py-3 text-right text-[12.5px] text-ink-3">{m.last_result ? timeAgo(m.last_result.time, now) : "–"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}
      <MonitorModal open={open} onClose={() => setOpen(false)} onSaved={monitors.reload} />
    </>
  );
}
