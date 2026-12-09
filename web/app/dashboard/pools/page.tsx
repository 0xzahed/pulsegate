"use client";

import { clsx } from "clsx";
import { Pencil, Plus, Trash2 } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardHeader, Empty, PageHeader, Skeleton } from "@/components/ui/card";
import { Field, FormError, Input, Select, Toggle } from "@/components/ui/form";
import { Modal } from "@/components/ui/modal";
import { Badge, ScoreBar, StatusPill } from "@/components/ui/status";
import { useToast } from "@/components/ui/toast";
import { api, ApiError } from "@/lib/api";
import { algorithmHint, algorithmLabel, fmtMs, fmtPct, fmtRps } from "@/lib/format";
import { useApi } from "@/lib/hooks";
import { useLive, useLiveEvent } from "@/lib/live";
import type { Algorithm, Backend, Pool } from "@/lib/types";

const algorithms: Algorithm[] = ["adaptive", "least_conn", "weighted", "round_robin"];

export default function PoolsPage() {
  const pools = useApi<Pool[]>("/pools");
  const [poolModal, setPoolModal] = useState<{ pool?: Pool } | null>(null);
  const [backendModal, setBackendModal] = useState<{ pool: Pool; backend?: Backend } | null>(null);
  useLiveEvent(["config.reloaded"], () => pools.reload());

  return (
    <>
      <PageHeader
        title="Pools & servers"
        description="A pool is a group of servers behind one path prefix. The gateway sends each request to the pool with the longest matching prefix."
        action={
          <Button variant="primary" onClick={() => setPoolModal({})}>
            <Plus className="size-4" /> New pool
          </Button>
        }
      />
      {pools.error && <FormError message={pools.error.message} />}
      {pools.loading && !pools.data && <Skeleton className="h-64" />}
      {pools.data && pools.data.length === 0 && (
        <Card>
          <Empty title="No pools yet" action={<Button onClick={() => setPoolModal({})}>Create a pool</Button>}>
            Create a pool, then add the servers that should share its traffic.
          </Empty>
        </Card>
      )}
      <div className="space-y-5">
        {pools.data?.map((p) => (
          <PoolCard
            key={p.id}
            pool={p}
            onEdit={() => setPoolModal({ pool: p })}
            onAdd={() => setBackendModal({ pool: p })}
            onEditBackend={(b) => setBackendModal({ pool: p, backend: b })}
            reload={pools.reload}
          />
        ))}
      </div>

      <PoolModal state={poolModal} onClose={() => setPoolModal(null)} onSaved={pools.reload} />
      <BackendModal state={backendModal} onClose={() => setBackendModal(null)} onSaved={pools.reload} />
    </>
  );
}

function PoolCard({
  pool,
  onEdit,
  onAdd,
  onEditBackend,
  reload,
}: {
  pool: Pool;
  onEdit: () => void;
  onAdd: () => void;
  onEditBackend: (b: Backend) => void;
  reload: () => void;
}) {
  const { tick } = useLive();
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const live = new Map((tick?.backends ?? []).map((b) => [b.id, b]));

  async function setAlgorithm(algorithm: Algorithm) {
    setBusy(true);
    try {
      await api(`/pools/${pool.id}`, { method: "PATCH", json: { algorithm } });
      toast(`Pool ${pool.name} now uses ${algorithmLabel[algorithm].toLowerCase()}`);
      reload();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Could not change algorithm", "bad");
    } finally {
      setBusy(false);
    }
  }

  async function toggle(b: Backend, enabled: boolean) {
    try {
      await api(`/backends/${b.id}`, { method: "PATCH", json: { enabled } });
      toast(`${b.name} ${enabled ? "enabled" : "disabled"}`);
      reload();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Update failed", "bad");
    }
  }

  async function remove(b: Backend) {
    if (!confirm(`Remove ${b.name} from pool ${pool.name}? Its health history is deleted too.`)) return;
    try {
      await api(`/backends/${b.id}`, { method: "DELETE" });
      toast(`${b.name} removed`);
      reload();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Delete failed", "bad");
    }
  }

  return (
    <Card>
      <CardHeader
        title={
          <span className="flex items-center gap-2">
            {pool.name}
            <code className="rounded bg-sunken px-1.5 py-0.5 font-mono text-[12px] font-normal text-ink-2">{pool.path_prefix}</code>
          </span>
        }
        description={`${pool.backends.length} server${pool.backends.length === 1 ? "" : "s"}`}
        action={
          <>
            <Button size="sm" variant="ghost" onClick={onEdit} aria-label={`Edit pool ${pool.name}`}>
              <Pencil className="size-3.5" /> Edit
            </Button>
            <Button size="sm" onClick={onAdd}>
              <Plus className="size-3.5" /> Add server
            </Button>
          </>
        }
      />
      <div className="flex flex-wrap items-center gap-x-6 gap-y-3 border-b border-line bg-paper/50 px-5 py-3.5">
        <div className="flex items-center gap-3">
          <label htmlFor={`algo-${pool.id}`} className="text-[13px] font-medium">
            Algorithm
          </label>
          <Select
            id={`algo-${pool.id}`}
            value={pool.algorithm}
            disabled={busy}
            onChange={(e) => setAlgorithm(e.target.value as Algorithm)}
            className="h-8 w-48 text-[13px]"
          >
            {algorithms.map((a) => (
              <option key={a} value={a}>
                {algorithmLabel[a]}
              </option>
            ))}
          </Select>
        </div>
        <p className="text-[13px] text-ink-2">{algorithmHint[pool.algorithm]}</p>
      </div>
      {pool.backends.length === 0 ? (
        <Empty title="No servers in this pool" action={<Button onClick={onAdd}>Add a server</Button>}>
          Requests to {pool.path_prefix} get a 503 until a server is added.
        </Empty>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[860px] text-left">
            <thead>
              <tr className="border-b border-line text-[12.5px] text-ink-3">
                <th className="px-5 py-2.5 font-normal">Server</th>
                <th className="px-3 py-2.5 font-normal">Weight</th>
                <th className="px-3 py-2.5 font-normal">State</th>
                <th className="px-3 py-2.5 font-normal">Score</th>
                <th className="px-3 py-2.5 text-right font-normal">Share</th>
                <th className="px-3 py-2.5 text-right font-normal">Req/s</th>
                <th className="px-3 py-2.5 text-right font-normal">p95</th>
                <th className="px-3 py-2.5 font-normal">Enabled</th>
                <th className="px-5 py-2.5" />
              </tr>
            </thead>
            <tbody>
              {pool.backends.map((b) => {
                const l = live.get(b.id);
                return (
                  <tr key={b.id} className={clsx("border-b border-line last:border-0", !b.enabled && "text-ink-3")}>
                    <td className="px-5 py-3">
                      <Link href={`/dashboard/servers/${b.id}`} className="font-medium text-ink hover:underline">
                        {b.name}
                      </Link>
                      <p className="font-mono text-[12px] text-ink-3">{b.url}</p>
                    </td>
                    <td className="tnum px-3 py-3 text-[13.5px]">{b.weight}</td>
                    <td className="px-3 py-3">
                      {!b.enabled ? <Badge>Disabled</Badge> : l ? <StatusPill state={l.state} /> : <StatusPill state="unknown" />}
                    </td>
                    <td className="px-3 py-3">{l && b.enabled ? <ScoreBar score={l.score} state={l.state} /> : "–"}</td>
                    <td className="tnum px-3 py-3 text-right text-[13.5px]">{l ? fmtPct(l.share, 0) : "–"}</td>
                    <td className="tnum px-3 py-3 text-right text-[13.5px]">{l ? fmtRps(l.rps) : "–"}</td>
                    <td className="tnum px-3 py-3 text-right text-[13.5px]">{l && l.rps > 0 ? fmtMs(l.p95_ms) : "–"}</td>
                    <td className="px-3 py-3">
                      <Toggle checked={b.enabled} onChange={(v) => toggle(b, v)} label={`Enable ${b.name}`} />
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button size="sm" variant="ghost" onClick={() => onEditBackend(b)} aria-label={`Edit ${b.name}`}>
                          <Pencil className="size-3.5" />
                        </Button>
                        <Button size="sm" variant="ghost" onClick={() => remove(b)} aria-label={`Remove ${b.name}`}>
                          <Trash2 className="size-3.5" />
                        </Button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

function PoolModal({ state, onClose, onSaved }: { state: { pool?: Pool } | null; onClose: () => void; onSaved: () => void }) {
  const editing = state?.pool;
  return (
    <Modal open={!!state} onClose={onClose} title={editing ? `Edit pool ${editing.name}` : "New pool"}>
      {state && <PoolForm key={editing?.id ?? "new"} pool={editing} onDone={() => (onSaved(), onClose())} />}
    </Modal>
  );
}

function PoolForm({ pool, onDone }: { pool?: Pool; onDone: () => void }) {
  const toast = useToast();
  const [name, setName] = useState(pool?.name ?? "");
  const [prefix, setPrefix] = useState(pool?.path_prefix ?? "/");
  const [algorithm, setAlgorithm] = useState<Algorithm>(pool?.algorithm ?? "adaptive");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      if (pool) await api(`/pools/${pool.id}`, { method: "PATCH", json: { name, path_prefix: prefix, algorithm } });
      else await api("/pools", { method: "POST", json: { name, path_prefix: prefix, algorithm } });
      toast(pool ? "Pool saved" : `Pool ${name} created`);
      onDone();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Save failed");
      setBusy(false);
    }
  }

  async function remove() {
    if (!pool || !confirm(`Delete pool ${pool.name} and its ${pool.backends.length} servers?`)) return;
    try {
      await api(`/pools/${pool.id}`, { method: "DELETE" });
      toast(`Pool ${pool.name} deleted`);
      onDone();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Delete failed");
    }
  }

  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label="Name" htmlFor="pool-name">
        <Input id="pool-name" required value={name} onChange={(e) => setName(e.target.value)} placeholder="api" />
      </Field>
      <Field label="Path prefix" htmlFor="pool-prefix" hint="Requests whose path starts with this go to this pool. Use / for everything else.">
        <Input id="pool-prefix" required value={prefix} onChange={(e) => setPrefix(e.target.value)} className="font-mono" />
      </Field>
      <Field label="Algorithm" htmlFor="pool-algo" hint={algorithmHint[algorithm]}>
        <Select id="pool-algo" value={algorithm} onChange={(e) => setAlgorithm(e.target.value as Algorithm)}>
          {algorithms.map((a) => (
            <option key={a} value={a}>
              {algorithmLabel[a]}
            </option>
          ))}
        </Select>
      </Field>
      <FormError message={error} />
      <div className="flex items-center justify-between pt-2">
        {pool ? (
          <Button variant="danger" onClick={remove}>
            Delete pool
          </Button>
        ) : (
          <span />
        )}
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? "Saving…" : pool ? "Save" : "Create pool"}
        </Button>
      </div>
    </form>
  );
}

function BackendModal({
  state,
  onClose,
  onSaved,
}: {
  state: { pool: Pool; backend?: Backend } | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  return (
    <Modal
      open={!!state}
      onClose={onClose}
      title={state?.backend ? `Edit ${state.backend.name}` : `Add a server to ${state?.pool.name ?? ""}`}
      description={state?.backend ? undefined : "PulseGate starts checking its /health endpoint right away."}
    >
      {state && (
        <BackendForm key={state.backend?.id ?? "new"} pool={state.pool} backend={state.backend} onDone={() => (onSaved(), onClose())} />
      )}
    </Modal>
  );
}

function BackendForm({ pool, backend, onDone }: { pool: Pool; backend?: Backend; onDone: () => void }) {
  const toast = useToast();
  const [name, setName] = useState(backend?.name ?? "");
  const [url, setUrl] = useState(backend?.url ?? "http://");
  const [weight, setWeight] = useState(String(backend?.weight ?? 1));
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    const body = { name, url, weight: Number(weight) };
    try {
      if (backend) await api(`/backends/${backend.id}`, { method: "PATCH", json: body });
      else await api(`/pools/${pool.id}/backends`, { method: "POST", json: body });
      toast(backend ? `${name} saved` : `${name} added to ${pool.name}`);
      onDone();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Save failed");
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label="Name" htmlFor="b-name">
        <Input id="b-name" required value={name} onChange={(e) => setName(e.target.value)} placeholder="api-4" />
      </Field>
      <Field label="URL" htmlFor="b-url" hint="Where the gateway can reach this server, for example http://10.0.0.12:9000">
        <Input id="b-url" required value={url} onChange={(e) => setUrl(e.target.value)} className="font-mono" />
      </Field>
      <Field label="Weight" htmlFor="b-weight" hint="1 to 100. A server with weight 2 gets about twice the traffic of weight 1.">
        <Input id="b-weight" type="number" min={1} max={100} required value={weight} onChange={(e) => setWeight(e.target.value)} className="w-28" />
      </Field>
      <FormError message={error} />
      <div className="flex justify-end pt-2">
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? "Saving…" : backend ? "Save" : "Add server"}
        </Button>
      </div>
    </form>
  );
}
