"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Field, FormError, Input, Select } from "@/components/ui/form";
import { Modal } from "@/components/ui/modal";
import { useToast } from "@/components/ui/toast";
import { api, ApiError } from "@/lib/api";

export function MonitorModal({ open, onClose, onSaved }: { open: boolean; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [type, setType] = useState("http");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    setBusy(true);
    setError(null);
    try {
      await api("/monitors", {
        method: "POST",
        json: {
          name: f.get("name"),
          type,
          target: f.get("target"),
          interval_sec: Number(f.get("interval")),
          timeout_ms: Number(f.get("timeout")),
          ...(type === "http" ? { expected_status: Number(f.get("status")), keyword: f.get("keyword") } : {}),
        },
      });
      toast("Monitor created");
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create the monitor");
    } finally {
      setBusy(false);
    }
  }

  const placeholder = type === "http" ? "https://example.com/health" : type === "tcp" ? "db.example.com:5432" : "example.com";
  return (
    <Modal open={open} onClose={onClose} title="New monitor" description="PulseGate checks it on the interval you choose.">
      <form onSubmit={submit} className="space-y-4">
        <FormError message={error} />
        <Field label="Name" htmlFor="m-name">
          <Input id="m-name" name="name" required maxLength={60} placeholder="Marketing site" />
        </Field>
        <div className="grid grid-cols-[120px_1fr] gap-3">
          <Field label="Type" htmlFor="m-type">
            <Select id="m-type" value={type} onChange={(e) => setType(e.target.value)}>
              <option value="http">HTTP</option>
              <option value="tcp">TCP</option>
              <option value="ssl">SSL</option>
            </Select>
          </Field>
          <Field label="Target" htmlFor="m-target">
            <Input id="m-target" name="target" required placeholder={placeholder} key={type} />
          </Field>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Check every (seconds)" htmlFor="m-int" hint="5 to 3600">
            <Input id="m-int" name="interval" type="number" min={5} max={3600} defaultValue={30} required />
          </Field>
          <Field label="Timeout (ms)" htmlFor="m-to" hint="Must be less than the interval">
            <Input id="m-to" name="timeout" type="number" min={100} defaultValue={5000} required />
          </Field>
        </div>
        {type === "http" && (
          <div className="grid grid-cols-2 gap-3">
            <Field label="Expected status" htmlFor="m-st">
              <Input id="m-st" name="status" type="number" defaultValue={200} />
            </Field>
            <Field label="Must contain (optional)" htmlFor="m-kw">
              <Input id="m-kw" name="keyword" placeholder="ok" />
            </Field>
          </div>
        )}
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {busy ? "Creating…" : "Create monitor"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
