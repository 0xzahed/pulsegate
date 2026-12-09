"use client";

import { useState } from "react";
import { IncidentRow } from "@/components/dashboard/incident-row";
import { Card, Empty, PageHeader, Skeleton } from "@/components/ui/card";
import { FormError } from "@/components/ui/form";
import { Segmented } from "@/components/ui/segmented";
import { useApi, useNow } from "@/lib/hooks";
import { useLiveEvent } from "@/lib/live";
import type { Incident } from "@/lib/types";

type Filter = "all" | "open" | "resolved";

export default function IncidentsPage() {
  const [filter, setFilter] = useState<Filter>("all");
  const incidents = useApi<Incident[]>(`/incidents${filter === "all" ? "" : `?status=${filter}`}`, { refresh: 15000 });
  const now = useNow(1000);
  useLiveEvent(["incident.opened", "incident.resolved"], () => incidents.reload());

  return (
    <>
      <PageHeader
        title="Incidents"
        description="An incident opens when a monitor fails three checks in a row and closes when it passes three again."
        action={
          <Segmented
            label="Filter"
            value={filter}
            onChange={setFilter}
            options={[
              { value: "all", label: "All" },
              { value: "open", label: "Open" },
              { value: "resolved", label: "Resolved" },
            ]}
          />
        }
      />
      {incidents.error && <FormError message={incidents.error.message} />}
      {incidents.loading && !incidents.data && <Skeleton className="h-48" />}
      {incidents.data && (
        <Card>
          {incidents.data.length === 0 ? (
            <Empty title={filter === "open" ? "No open incidents" : "No incidents"}>Everything has been healthy. Start a chaos test to see one.</Empty>
          ) : (
            <ul>
              {incidents.data.map((i) => (
                <IncidentRow key={i.id} incident={i} now={now} />
              ))}
            </ul>
          )}
        </Card>
      )}
    </>
  );
}
