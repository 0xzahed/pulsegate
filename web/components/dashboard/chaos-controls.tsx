"use client";

import { Skull, Snail, Zap } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/form";
import { useToast } from "@/components/ui/toast";
import { api, ApiError } from "@/lib/api";
import { fmtDuration } from "@/lib/format";
import type { Chaos, ChaosMode } from "@/lib/types";

export const chaosModes: { mode: ChaosMode; label: string; hint: string; icon: typeof Skull }[] = [
  { mode: "kill", label: "Kill", hint: "Drop every connection", icon: Skull },
  { mode: "slow", label: "Slow", hint: "Add 800 ms to each request", icon: Snail },
  { mode: "error", label: "Errors", hint: "30% of requests return 500", icon: Zap },
];

/** Buttons that start or stop a chaos mode on one server. */
export function ChaosControls({
  backendId,
  name,
  chaos,
  onChange,
}: {
  backendId: number;
  name: string;
  chaos: Chaos | null | undefined;
  onChange: () => void;
}) {
  const toast = useToast();
  const [duration, setDuration] = useState("60");
  const [busy, setBusy] = useState(false);
  const [left, setLeft] = useState(0);

  useEffect(() => {
    if (!chaos) return;
    const tick = () => setLeft(new Date(chaos.until).getTime() - Date.now());
    tick();
    const t = setInterval(tick, 500);
    return () => clearInterval(t);
  }, [chaos]);

  useEffect(() => {
    if (chaos && left < -1500) onChange();
  }, [chaos, left, onChange]);

  async function start(mode: ChaosMode) {
    setBusy(true);
    try {
      await api(`/chaos/${backendId}`, { method: "POST", json: { mode, duration_sec: Number(duration) } });
      toast(`${mode} started on ${name}`);
      onChange();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Could not start chaos", "bad");
    } finally {
      setBusy(false);
    }
  }

  async function stop() {
    setBusy(true);
    try {
      await api(`/chaos/${backendId}`, { method: "DELETE" });
      toast(`Chaos stopped on ${name}`);
      onChange();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Could not stop chaos", "bad");
    } finally {
      setBusy(false);
    }
  }

  if (chaos && left > 0) {
    return (
      <div className="flex flex-wrap items-center gap-3">
        <span className="rounded-full bg-bad-soft px-2.5 py-1 text-[13px] font-medium text-bad">
          {chaos.mode} active · {fmtDuration(left)} left
        </span>
        <Button variant="danger" onClick={stop} disabled={busy}>
          Stop now
        </Button>
      </div>
    );
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      {chaosModes.map(({ mode, label, hint, icon: Icon }) => (
        <Button key={mode} onClick={() => start(mode)} disabled={busy} title={hint}>
          <Icon className="size-4" /> {label}
        </Button>
      ))}
      <Select aria-label="Duration" value={duration} onChange={(e) => setDuration(e.target.value)} className="w-28">
        <option value="30">30 s</option>
        <option value="60">60 s</option>
        <option value="120">2 min</option>
        <option value="300">5 min</option>
      </Select>
    </div>
  );
}
