import { Activity, BellRing, Gauge, LayoutDashboard, Radar, ShieldCheck, Split, Zap } from "lucide-react";
import Link from "next/link";
import { HeroDiagram } from "@/components/landing/hero-diagram";
import { LandingNav } from "@/components/landing/nav";
import { Logo } from "@/components/logo";
import { ButtonLink } from "@/components/ui/button";
import { killRun, slowServerRuns } from "@/lib/benchmark";

export default function Home() {
  return (
    <div className="bg-paper">
      <LandingNav />
      <main>
        <Hero />
        <ProofStrip />
        <HowItWorks />
        <Features />
        <Results />
        <DashboardPreview />
        <GetStarted />
      </main>
      <Footer />
    </div>
  );
}

function Hero() {
  return (
    <section className="mx-auto grid max-w-6xl items-center gap-12 px-5 pt-16 pb-20 lg:grid-cols-[1fr_1.05fr] lg:pt-24">
      <div>
        <p className="mb-5 inline-flex items-center gap-2 rounded-full border border-line-strong bg-surface px-3 py-1 text-[13px] text-ink-2">
          <span className="size-1.5 rounded-full bg-ok" />
          Load balancer and uptime monitor in one
        </p>
        <h1 className="text-[40px] leading-[1.08] font-semibold tracking-[-0.025em] text-ink sm:text-[52px]">
          Traffic goes where your servers are healthy.
        </h1>
        <p className="mt-5 max-w-xl text-[17px] leading-relaxed text-ink-2">
          PulseGate checks every backend, gives it a health score from 0 to 100, and shifts traffic away from a slow or
          failing server before your users see an error. When it breaks, you get the alert. When it heals, traffic eases
          back.
        </p>
        <div className="mt-8 flex flex-wrap items-center gap-3">
          <ButtonLink href="/dashboard" variant="primary" size="lg">
            Open the dashboard
          </ButtonLink>
          <ButtonLink href="/status/demo" variant="secondary" size="lg">
            See a live status page
          </ButtonLink>
        </div>
        <p className="mt-5 text-[13px] text-ink-3">Go and Next.js. Runs with one command: docker compose up.</p>
      </div>
      <div className="rounded-xl border border-line bg-surface p-4 sm:p-6">
        <div className="mb-3 flex items-center justify-between text-[12px] text-ink-3">
          <span>Pool api · live</span>
          <span className="tnum">3,412 req/s</span>
        </div>
        <HeroDiagram />
      </div>
    </section>
  );
}

function ProofStrip() {
  const adaptive = slowServerRuns[2];
  const rr = slowServerRuns[0];
  const items = [
    { value: killRun.failed.toString(), label: `failed requests while a server was killed mid-test (${killRun.requests.toLocaleString("en-US")} sent)` },
    { value: `${adaptive.p95} ms`, label: `p95 latency with one slow server, against ${rr.p95} ms with round robin` },
    { value: "< 1 s", label: "to take a crashed server out of rotation, before the next health check runs" },
  ];
  return (
    <section className="border-y border-line bg-surface">
      <div className="mx-auto grid max-w-6xl divide-y divide-line px-5 sm:grid-cols-3 sm:divide-x sm:divide-y-0">
        {items.map((i) => (
          <div key={i.label} className="py-7 sm:px-8 sm:first:pl-0 sm:last:pr-0">
            <p className="tnum text-[30px] font-semibold tracking-[-0.02em] text-ink">{i.value}</p>
            <p className="mt-1 text-[14px] text-ink-2">{i.label}</p>
          </div>
        ))}
      </div>
    </section>
  );
}

function HowItWorks() {
  const steps = [
    {
      n: "1",
      title: "Check",
      body: "Pulse probes each server's /health every few seconds. The gateway also watches the real traffic: latency, 5xx errors and dropped connections.",
    },
    {
      n: "2",
      title: "Score",
      body: "Both signals become one number per server. A server that answers fast and without errors scores 100. A slow one scores lower. A failing one drops to zero.",
    },
    {
      n: "3",
      title: "Route",
      body: "The adaptive balancer scales each server's weight by its score and sends the next request to the least-loaded one. Recovered servers ramp back up over a minute.",
    },
  ];
  return (
    <section id="how" className="mx-auto max-w-6xl scroll-mt-16 px-5 py-20">
      <div className="max-w-2xl">
        <h2 className="text-[30px] font-semibold tracking-[-0.02em]">One health score drives both jobs</h2>
        <p className="mt-3 text-[16px] text-ink-2">
          Most setups run a load balancer and a monitor side by side. One sees the problem, the other keeps sending traffic
          into it. In PulseGate they read and write the same number.
        </p>
      </div>
      <div className="mt-10 grid gap-4 md:grid-cols-3">
        {steps.map((s) => (
          <div key={s.n} className="rounded-lg border border-line bg-surface p-6">
            <span className="tnum inline-flex size-7 items-center justify-center rounded-md bg-ink text-[13px] font-semibold text-paper">
              {s.n}
            </span>
            <h3 className="mt-4 text-[17px] font-semibold">{s.title}</h3>
            <p className="mt-2 text-[14.5px] leading-relaxed text-ink-2">{s.body}</p>
          </div>
        ))}
      </div>
      <div className="mt-4 rounded-lg border border-line bg-surface px-6 py-5">
        <p className="text-[13px] text-ink-3">Health score</p>
        <p className="mt-1 font-mono text-[15px] text-ink">
          score = 100 × check passed × (1 − error rate) × min(1, target latency ÷ p95 latency)
        </p>
        <p className="mt-2 text-[13px] text-ink-2">
          Smoothed so one slow request does not swing traffic. Three failed checks in a row mark the server down.
        </p>
      </div>
    </section>
  );
}

function Features() {
  const features = [
    {
      icon: Split,
      title: "Four balancing algorithms",
      body: "Round robin, least connections, weighted, and adaptive. Switch per pool from the dashboard without a restart.",
    },
    {
      icon: Zap,
      title: "Retry and fast ejection",
      body: "A failed GET is retried on another server. Three connection failures in a row take a server out at once.",
    },
    {
      icon: Radar,
      title: "HTTP, TCP and SSL checks",
      body: "Status code, response keyword, open port, and certificate expiry. Run by a pool of concurrent workers.",
    },
    {
      icon: BellRing,
      title: "Alerts that do not repeat",
      body: "Telegram and email when a server degrades, goes down, or recovers. One alert per incident, with a cooldown.",
    },
    {
      icon: LayoutDashboard,
      title: "Live dashboard",
      body: "Requests per second, p95 latency, traffic share and health score for every server, updated each second.",
    },
    {
      icon: ShieldCheck,
      title: "Public status page",
      body: "Ninety days of uptime per service and recent incidents, on a page you can share with your users.",
    },
    {
      icon: Activity,
      title: "Chaos testing built in",
      body: "Kill a demo server, slow it down, or make it fail 30% of requests. Watch the traffic move in real time.",
    },
    {
      icon: Gauge,
      title: "Metrics you can keep",
      body: "History in TimescaleDB, and a Prometheus endpoint on the gateway if you already run Grafana.",
    },
  ];
  return (
    <section id="features" className="scroll-mt-16 border-t border-line bg-surface">
      <div className="mx-auto max-w-6xl px-5 py-20">
        <h2 className="max-w-2xl text-[30px] font-semibold tracking-[-0.02em]">Everything between the user and your servers</h2>
        <div className="mt-10 grid gap-x-10 gap-y-9 sm:grid-cols-2 lg:grid-cols-4">
          {features.map((f) => (
            <div key={f.title}>
              <f.icon className="size-5 text-brand" strokeWidth={1.75} />
              <h3 className="mt-3 text-[15px] font-semibold">{f.title}</h3>
              <p className="mt-1.5 text-[14px] leading-relaxed text-ink-2">{f.body}</p>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}

function Results() {
  const maxP95 = Math.max(...slowServerRuns.map((r) => r.p95));
  return (
    <section id="results" className="mx-auto max-w-6xl scroll-mt-16 px-5 py-20">
      <div className="grid gap-12 lg:grid-cols-[0.9fr_1.1fr]">
        <div>
          <h2 className="text-[30px] font-semibold tracking-[-0.02em]">Measured, not promised</h2>
          <p className="mt-3 text-[16px] text-ink-2">
            One of three servers was slowed by 800 ms per request. Each algorithm then took 30 seconds of load from 100
            concurrent users. Round robin keeps sending a third of the traffic into the slow server. Adaptive notices the
            score drop and routes around it.
          </p>
          <p className="mt-4 text-[13px] text-ink-3">
            Run it yourself: <code className="font-mono text-ink-2">scripts/compare.sh slow</code>
          </p>
        </div>
        <div className="rounded-lg border border-line bg-surface">
          <div className="grid grid-cols-[1.3fr_1fr_0.8fr_0.8fr] gap-3 border-b border-line px-5 py-3 text-[12.5px] text-ink-3">
            <span>Algorithm</span>
            <span>p95 latency</span>
            <span className="text-right">p99</span>
            <span className="text-right">Req/s</span>
          </div>
          {slowServerRuns.map((r) => (
            <div
              key={r.algo}
              className="grid grid-cols-[1.3fr_1fr_0.8fr_0.8fr] items-center gap-3 border-b border-line px-5 py-4 last:border-0"
            >
              <span className="font-medium">{r.algo}</span>
              <span className="flex items-center gap-2">
                <span className="h-2 flex-1 overflow-hidden rounded-full bg-sunken">
                  <span
                    className={`block h-full rounded-full ${r.algo === "Adaptive" ? "bg-ok" : "bg-ink-3"}`}
                    style={{ width: `${Math.max(2, (r.p95 / maxP95) * 100)}%` }}
                  />
                </span>
                <span className="tnum w-16 text-right text-[13px] text-ink-2">{r.p95} ms</span>
              </span>
              <span className="tnum text-right text-[13px] text-ink-2">{r.p99} ms</span>
              <span className="tnum text-right text-[13px] text-ink-2">{r.rps.toLocaleString("en-US")}</span>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}

function DashboardPreview() {
  return (
    <section className="border-y border-line bg-sunken">
      <div className="mx-auto max-w-6xl px-5 py-20">
        <div className="max-w-2xl">
          <h2 className="text-[30px] font-semibold tracking-[-0.02em]">See it happen, second by second</h2>
          <p className="mt-3 text-[16px] text-ink-2">
            The dashboard shows where every request goes. Press a chaos button and watch a server&apos;s share fall to
            zero while the error rate stays flat.
          </p>
        </div>
        <div className="mt-10 overflow-hidden rounded-xl border border-line-strong bg-surface shadow-[0_24px_60px_-30px_rgb(0_0_0/0.35)]">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img
            src="/dashboard.png"
            alt="PulseGate dashboard: live traffic, latency chart and per-server health"
            className="block w-full"
            width={2400}
            height={1500}
          />
        </div>
      </div>
    </section>
  );
}

function GetStarted() {
  return (
    <section className="mx-auto max-w-6xl px-5 py-20">
      <div className="grid items-center gap-10 rounded-xl bg-ink px-6 py-10 text-paper sm:px-10 lg:grid-cols-2">
        <div>
          <h2 className="text-[28px] font-semibold tracking-[-0.02em]">Running in two minutes</h2>
          <p className="mt-3 text-[15.5px] text-[#bdbcb4]">
            Docker Compose starts the gateway, the health checker, the API, the dashboard, Postgres, Redis and five demo
            servers to balance across.
          </p>
          <div className="mt-6 flex flex-wrap gap-3">
            <Link
              href="/dashboard"
              className="inline-flex h-10 items-center rounded-md bg-paper px-4 text-sm font-medium text-ink hover:bg-white"
            >
              Open the dashboard
            </Link>
            <Link
              href="/status/demo"
              className="inline-flex h-10 items-center rounded-md border border-[#3b3b36] px-4 text-sm font-medium text-paper hover:bg-[#26261f]"
            >
              Demo status page
            </Link>
          </div>
        </div>
        <pre className="overflow-x-auto rounded-lg border border-[#33332e] bg-[#1d1d1a] p-5 font-mono text-[13px] leading-7 text-[#d8d7cf]">
          <span className="text-[#8b8a82]"># clone, configure, start</span>
          {"\n"}git clone &lt;repo&gt; pulsegate && cd pulsegate
          {"\n"}cp .env.example .env
          {"\n"}docker compose up -d
          {"\n\n"}
          <span className="text-[#8b8a82]"># traffic goes through the gateway</span>
          {"\n"}curl localhost:8080/api/hello
        </pre>
      </div>
    </section>
  );
}

function Footer() {
  return (
    <footer className="border-t border-line">
      <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-4 px-5 py-8 text-[13px] text-ink-3">
        <Logo className="text-[14px]" />
        <div className="flex gap-6">
          <Link href="/dashboard" className="hover:text-ink">
            Dashboard
          </Link>
          <Link href="/status/demo" className="hover:text-ink">
            Status
          </Link>
          <a href="http://localhost:8080/_pulsegate/metrics" className="hover:text-ink">
            Prometheus metrics
          </a>
        </div>
        <p>Built with Go, Next.js, PostgreSQL and Redis.</p>
      </div>
    </footer>
  );
}
