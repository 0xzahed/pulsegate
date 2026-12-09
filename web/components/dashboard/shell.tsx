"use client";

import { clsx } from "clsx";
import {
  BellRing,
  Boxes,
  Flame,
  Globe,
  LayoutGrid,
  LogOut,
  Radar,
  Siren,
} from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { use, useEffect, useState, type ReactNode } from "react";
import { browser } from "react-dom";
import { Logo } from "@/components/logo";
import { ToastProvider } from "@/components/ui/toast";
import { api, clearToken, getToken } from "@/lib/api";
import { useNow } from "@/lib/hooks";
import { LiveProvider, useLive } from "@/lib/live";

const nav = [
  { href: "/dashboard", label: "Overview", icon: LayoutGrid, exact: true },
  { href: "/dashboard/pools", label: "Pools & servers", icon: Boxes },
  { href: "/dashboard/monitors", label: "Monitors", icon: Radar },
  { href: "/dashboard/incidents", label: "Incidents", icon: Siren },
  { href: "/dashboard/chaos", label: "Chaos testing", icon: Flame },
  { href: "/dashboard/alerts", label: "Alerts", icon: BellRing },
  { href: "/dashboard/status-pages", label: "Status pages", icon: Globe },
];

export function ShellFallback() {
  return (
    <div className="flex min-h-screen">
      <aside className="hidden w-60 shrink-0 border-r border-line bg-surface lg:block" />
      <div className="flex-1" />
    </div>
  );
}

export function DashboardShell({ children }: { children: ReactNode }) {
  use(browser("The sign-in token lives in localStorage."));
  const router = useRouter();
  const [token] = useState(() => getToken());

  useEffect(() => {
    if (!token) router.replace(`/login?next=${encodeURIComponent(window.location.pathname)}`);
  }, [token, router]);

  if (!token) return <ShellFallback />;
  return (
    <ToastProvider>
      <LiveProvider>
        <Frame>{children}</Frame>
      </LiveProvider>
    </ToastProvider>
  );
}

function Frame({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  // the menu is open for one path only, so navigating closes it without an effect
  const [openAt, setOpenAt] = useState<string | null>(null);
  const menuOpen = openAt === pathname;
  const setMenuOpen = (v: boolean) => setOpenAt(v ? pathname : null);
  const [email, setEmail] = useState<string>("");

  useEffect(() => {
    api<{ email: string }>("/auth/me")
      .then((u) => setEmail(u.email))
      .catch(() => {});
  }, []);

  return (
    <div className="flex min-h-screen">
      <aside
        className={clsx(
          "fixed inset-y-0 left-0 z-40 flex w-60 flex-col border-r border-line bg-surface transition-transform lg:sticky lg:top-0 lg:h-screen lg:translate-x-0",
          menuOpen ? "translate-x-0" : "-translate-x-full",
        )}
      >
        <div className="flex h-14 items-center border-b border-line px-5">
          <Link href="/" aria-label="PulseGate home">
            <Logo />
          </Link>
        </div>
        <nav className="flex-1 space-y-0.5 px-3 py-4">
          {nav.map((n) => {
            const active = n.exact ? pathname === n.href : pathname.startsWith(n.href);
            return (
              <Link
                key={n.href}
                href={n.href}
                className={clsx(
                  "flex h-9 items-center gap-3 rounded-md px-3 text-[13.5px] font-medium transition-colors",
                  active ? "bg-sunken text-ink" : "text-ink-2 hover:bg-sunken/60 hover:text-ink",
                )}
              >
                <n.icon className={clsx("size-4", active ? "text-ink" : "text-ink-3")} strokeWidth={1.8} />
                {n.label}
              </Link>
            );
          })}
        </nav>
        <div className="border-t border-line p-3">
          <ConnectionBadge />
          <div className="mt-2 flex items-center justify-between gap-2 px-2">
            <span className="truncate text-[12.5px] text-ink-2" title={email}>
              {email || " "}
            </span>
            <button
              type="button"
              onClick={() => {
                clearToken();
                window.location.href = "/login";
              }}
              className="rounded-md p-1.5 text-ink-3 hover:bg-sunken hover:text-ink"
              aria-label="Sign out"
              title="Sign out"
            >
              <LogOut className="size-4" />
            </button>
          </div>
        </div>
      </aside>
      {menuOpen && (
        <button
          type="button"
          aria-label="Close menu"
          className="fixed inset-0 z-30 bg-ink/30 lg:hidden"
          onClick={() => setMenuOpen(false)}
        />
      )}
      <div className="min-w-0 flex-1">
        <div className="sticky top-0 z-20 flex h-14 items-center gap-3 border-b border-line bg-paper/90 px-4 backdrop-blur lg:hidden">
          <button
            type="button"
            onClick={() => setMenuOpen(true)}
            className="rounded-md border border-line-strong bg-surface px-2.5 py-1.5 text-[13px] font-medium"
          >
            Menu
          </button>
          <Logo />
        </div>
        <main className="mx-auto max-w-[1240px] px-5 py-8 lg:px-8">{children}</main>
      </div>
    </div>
  );
}

function ConnectionBadge() {
  const { conn, tick } = useLive();
  const now = useNow(1000);
  const fresh = tick && now - new Date(tick.time).getTime() < 5000;
  const label =
    conn === "open" ? (fresh ? "Live" : "Connected, gateway silent") : conn === "connecting" ? "Connecting…" : "Reconnecting…";
  return (
    <div className="flex items-center gap-2 rounded-md bg-sunken px-2.5 py-2 text-[12.5px] text-ink-2">
      <span
        className={clsx(
          "size-1.5 rounded-full",
          conn === "open" && fresh ? "bg-ok" : conn === "open" ? "bg-warn" : "bg-idle",
        )}
      />
      {label}
    </div>
  );
}
