"use client";

import { ExternalLink, Pencil, Plus, Trash2 } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardHeader, Empty, PageHeader, Skeleton } from "@/components/ui/card";
import { Field, FormError, Input, Textarea } from "@/components/ui/form";
import { Modal } from "@/components/ui/modal";
import { useToast } from "@/components/ui/toast";
import { api, ApiError } from "@/lib/api";
import { useApi } from "@/lib/hooks";
import type { Monitor, StatusPage } from "@/lib/types";

export default function StatusPagesPage() {
  const pages = useApi<StatusPage[]>("/status-pages");
  const monitors = useApi<Monitor[]>("/monitors");
  const toast = useToast();
  const [edit, setEdit] = useState<{ page?: StatusPage } | null>(null);

  async function remove(p: StatusPage) {
    if (!confirm(`Delete status page /status/${p.slug}?`)) return;
    try {
      await api(`/status-pages/${p.id}`, { method: "DELETE" });
      toast("Status page deleted");
      pages.reload();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Delete failed", "bad");
    }
  }

  return (
    <>
      <PageHeader
        title="Status pages"
        description="Public pages your users can open to see whether your services are up. No login needed."
        action={
          <Button variant="primary" onClick={() => setEdit({})}>
            <Plus className="size-4" /> New status page
          </Button>
        }
      />
      {pages.error && <FormError message={pages.error.message} />}
      {pages.loading && !pages.data && <Skeleton className="h-40" />}
      {pages.data && pages.data.length === 0 && (
        <Card>
          <Empty title="No status pages" action={<Button onClick={() => setEdit({})}>Create one</Button>}>
            Pick the monitors to show and share the link.
          </Empty>
        </Card>
      )}
      <div className="space-y-4">
        {pages.data?.map((p) => (
          <Card key={p.id}>
            <CardHeader
              title={p.title}
              description={p.description || undefined}
              action={
                <>
                  <Link href={`/status/${p.slug}`} target="_blank" className="inline-flex h-7 items-center gap-1.5 rounded-md border border-line-strong px-2.5 text-[13px] hover:bg-sunken">
                    <ExternalLink className="size-3.5" /> Open
                  </Link>
                  <Button size="sm" variant="ghost" onClick={() => setEdit({ page: p })} aria-label={`Edit ${p.title}`}>
                    <Pencil className="size-3.5" />
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => remove(p)} aria-label={`Delete ${p.title}`}>
                    <Trash2 className="size-3.5" />
                  </Button>
                </>
              }
            />
            <p className="px-5 py-3 text-[13px] text-ink-2">
              <code className="font-mono">/status/{p.slug}</code> · {p.monitor_ids.length} monitor{p.monitor_ids.length === 1 ? "" : "s"}
            </p>
          </Card>
        ))}
      </div>
      <StatusModal state={edit} monitors={monitors.data ?? []} onClose={() => setEdit(null)} onSaved={pages.reload} />
    </>
  );
}

function StatusModal({
  state,
  monitors,
  onClose,
  onSaved,
}: {
  state: { page?: StatusPage } | null;
  monitors: Monitor[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const toast = useToast();
  const page = state?.page;
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    const body = {
      slug: f.get("slug"),
      title: f.get("title"),
      description: f.get("description"),
      monitor_ids: f.getAll("monitor").map(Number),
    };
    setBusy(true);
    setError(null);
    try {
      await api(page ? `/status-pages/${page.id}` : "/status-pages", { method: page ? "PATCH" : "POST", json: body });
      toast(page ? "Status page saved" : "Status page created");
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not save");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal open={state !== null} onClose={onClose} title={page ? "Edit status page" : "New status page"}>
      <form onSubmit={submit} className="space-y-4" key={page?.id ?? "new"}>
        <FormError message={error} />
        <Field label="Title" htmlFor="s-title">
          <Input id="s-title" name="title" required defaultValue={page?.title} placeholder="Acme status" />
        </Field>
        <Field label="URL slug" htmlFor="s-slug" hint="Lowercase letters, numbers and dashes. The page lives at /status/<slug>.">
          <Input id="s-slug" name="slug" required defaultValue={page?.slug} placeholder="acme" pattern="[a-z0-9]+(-[a-z0-9]+)*" minLength={3} maxLength={40} />
        </Field>
        <Field label="Description" htmlFor="s-desc">
          <Textarea id="s-desc" name="description" defaultValue={page?.description} maxLength={300} />
        </Field>
        <fieldset>
          <legend className="mb-1.5 text-[13px] font-medium">Monitors to show</legend>
          <div className="max-h-44 space-y-1 overflow-y-auto rounded-md border border-line-strong p-2">
            {monitors.length === 0 && <p className="px-1 py-2 text-[13px] text-ink-3">No monitors yet.</p>}
            {monitors.map((m) => (
              <label key={m.id} className="flex items-center gap-2 rounded px-1.5 py-1 text-[13.5px] hover:bg-sunken">
                <input type="checkbox" name="monitor" value={m.id} defaultChecked={page?.monitor_ids.includes(m.id)} />
                {m.name}
              </label>
            ))}
          </div>
        </fieldset>
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {busy ? "Saving…" : "Save"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
