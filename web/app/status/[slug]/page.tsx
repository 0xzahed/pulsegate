import { Suspense } from "react";
import { Skeleton } from "@/components/ui/card";
import { StatusView } from "./status-view";

export const metadata = { title: "Status" };

export default function PublicStatusPage() {
  return (
    <Suspense
      fallback={
        <div className="mx-auto max-w-3xl px-5 py-12">
          <Skeleton className="h-64" />
        </div>
      }
    >
      <StatusView />
    </Suspense>
  );
}
