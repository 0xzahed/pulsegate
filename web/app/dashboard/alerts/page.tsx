"use client";

import { Mail, Plus, Send, Trash2 } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, Empty, PageHeader, Skeleton } from "@/components/ui/card";
import { Field, FormError, Input, Select, Toggle } from "@/components/ui/form";
import { Modal } from "@/components/ui/modal";
import { Badge } from "@/components/ui/status";
import { useToast } from "@/components/ui/toast";
import { api, ApiError } from "@/lib/api";
import { useApi } from "@/lib/hooks";
import type { AlertChannel } from "@/lib/types";

export default function AlertsPage() {
  const channels = useApi<AlertChannel[]>("/alert-channels");
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const [testing, setTesting] = useState<number | null>(null);

  async function test(c: AlertChannel) {
    setTesting(c.id);
    try {
      await api(`/alert-channels/${c.id}/test`, { method: "POST" });
      toast(`Test alert sent to ${c.name}`);
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Test failed", "bad");
    } finally {
      setTesting(null);
    }
  }

  async function toggle(c: AlertChannel, enabled: boolean) {
    try {
      await api(`/alert-channels/${c.id}`, { method: "PATCH", json: { enabled } });
      channels.reload();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Update failed", "bad");
    }
  }

  async function remove(c: AlertChannel) {
    if (!confirm(`Delete alert channel ${c.name}?`)) return;
    try {
      await api(`/alert-channels/${c.id}`, { method: "DELETE" });
      toast("Channel deleted");
      channels.reload();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : "Delete failed", "bad");
    }
  }

  return (
    <>
      <PageHeader
        title="Alerts"
        description="Where PulseGate sends a message when an incident opens or resolves. The same incident alerts at most once every 15 minutes."
        action={
          <Button variant="primary" onClick={() => setOpen(true)}>
            <Plus className="size-4" /> New channel
          </Button>
        }
      />
      {channels.error && <FormError message={channels.error.message} />}
      {channels.loading && !channels.data && <Skeleton className="h-40" />}
      {channels.data && channels.data.length === 0 && (
        <Card>
          <Empty title="No alert channels" action={<Button onClick={() => setOpen(true)}>Add a channel</Button>}>
            Add Telegram or email so you hear about an outage before your users do.
          </Empty>
        </Card>
      )}
      {channels.data && channels.data.length > 0 && (
        <Card>
          <ul>
            {channels.data.map((c) => (
              <li key={c.id} className="flex flex-wrap items-center gap-4 border-b border-line px-5 py-3.5 last:border-0">
                <span className="grid size-8 place-items-center rounded-md bg-sunken text-ink-2">
                  {c.type === "email" ? <Mail className="size-4" /> : <Send className="size-4" />}
                </span>
                <div className="min-w-0 flex-1">
                  <p className="font-medium">
                    {c.name} <Badge className="ml-1">{c.type}</Badge>
                  </p>
                  <p className="truncate font-mono text-[12.5px] text-ink-3">{c.target}</p>
                </div>
                <Toggle checked={c.enabled} onChange={(v) => toggle(c, v)} label={`Enable ${c.name}`} />
                <Button size="sm" onClick={() => test(c)} disabled={testing === c.id}>
                  {testing === c.id ? "Sending…" : "Send test"}
                </Button>
                <Button size="sm" variant="ghost" onClick={() => remove(c)} aria-label={`Delete ${c.name}`}>
                  <Trash2 className="size-3.5" />
                </Button>
              </li>
            ))}
          </ul>
        </Card>
      )}
      <p className="mt-4 text-[13px] text-ink-3">
        Telegram needs <code className="font-mono">TELEGRAM_BOT_TOKEN</code> in your <code className="font-mono">.env</code>. Email needs either <code className="font-mono">MAILFLARE_*</code> (a self-hosted Mailflare) or <code className="font-mono">SMTP_*</code>. Use “Send test” to check delivery.
      </p>
      <ChannelModal open={open} onClose={() => setOpen(false)} onSaved={channels.reload} />
    </>
  );
}

function ChannelModal({ open, onClose, onSaved }: { open: boolean; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [type, setType] = useState("telegram");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    setBusy(true);
    setError(null);
    try {
      await api("/alert-channels", { method: "POST", json: { type, name: f.get("name"), target: f.get("target") } });
      toast("Channel added");
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not add the channel");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal open={open} onClose={onClose} title="New alert channel">
      <form onSubmit={submit} className="space-y-4">
        <FormError message={error} />
        <Field label="Type" htmlFor="c-type">
          <Select id="c-type" value={type} onChange={(e) => setType(e.target.value)}>
            <option value="telegram">Telegram</option>
            <option value="email">Email</option>
          </Select>
        </Field>
        <Field label="Name" htmlFor="c-name">
          <Input id="c-name" name="name" required maxLength={60} placeholder="On-call" />
        </Field>
        <Field
          label={type === "telegram" ? "Chat ID or @channel" : "Email address"}
          htmlFor="c-target"
          hint={type === "telegram" ? "Message your bot first, then use your numeric chat id." : undefined}
        >
          <Input id="c-target" name="target" required key={type} placeholder={type === "telegram" ? "123456789" : "ops@example.com"} />
        </Field>
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {busy ? "Adding…" : "Add channel"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
