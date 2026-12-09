"use client";

import { ChaosControls, chaosModes } from "@/components/dashboard/chaos-controls";
import { Card, CardHeader, Empty, PageHeader, Skeleton } from "@/components/ui/card";
import { FormError } from "@/components/ui/form";
import { StatusPill } from "@/components/ui/status";
import { useApi } from "@/lib/hooks";
import { useLiveEvent } from "@/lib/live";
import type { LiveBackend } from "@/lib/types";

export default function ChaosPage() {
  const live = useApi<{ backends: LiveBackend[] }>("/live", { refresh: 5000 });
  useLiveEvent(["chaos.changed", "health.changed"], () => live.reload());
  const backends = live.data?.backends ?? [];

  return (
    <>
      <PageHeader
        title="Chaos testing"
        description="Break a demo server on purpose and watch PulseGate score it down, route around it, open an incident and bring it back."
      />
      <Card className="mb-5">
        <div className="grid gap-px bg-line sm:grid-cols-3">
          {chaosModes.map(({ mode, label, hint, icon: Icon }) => (
            <div key={mode} className="flex items-start gap-3 bg-surface px-5 py-4">
              <Icon className="mt-0.5 size-4 text-ink-2" />
              <div>
                <p className="text-[14px] font-medium">{label}</p>
                <p className="text-[12.5px] text-ink-2">{hint}</p>
              </div>
            </div>
          ))}
        </div>
      </Card>
      <p className="mb-4 text-[13px] text-ink-2">
        Chaos only works on the bundled demo servers (<code className="font-mono">api-1</code>, <code className="font-mono">web-1</code> and so on). It has no effect on your own servers.
      </p>
      {live.error && <FormError message={live.error.message} />}
      {live.loading && !live.data && <Skeleton className="h-48" />}
      {live.data && backends.length === 0 && (
        <Card>
          <Empty title="No servers yet">Add servers to a pool first.</Empty>
        </Card>
      )}
      <div className="space-y-4">
        {backends.map((b) => (
          <Card key={b.id}>
            <CardHeader
              title={
                <span className="flex items-center gap-2">
                  {b.name}
                  <span className="font-mono text-[12px] font-normal text-ink-3">{b.pool}</span>
                </span>
              }
              description={<span className="font-mono">{b.url}</span>}
              action={<StatusPill state={b.health?.state ?? "unknown"} />}
            />
            <div className="p-5">
              <ChaosControls backendId={b.id} name={b.name} chaos={b.chaos} onChange={live.reload} />
            </div>
          </Card>
        ))}
      </div>
    </>
  );
}
