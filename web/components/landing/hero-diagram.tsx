/**
 * The hero picture: the gateway in the middle, three servers on the right.
 * Line weight shows each server's share of traffic; api-2 is slow, so its
 * score dropped and it gets a thin trickle.
 */
const servers = [
  { name: "api-1", score: 98, share: "44%", y: 72, w: 3, state: "ok" },
  { name: "api-2", score: 26, share: "4%", y: 192, w: 1, state: "warn" },
  { name: "api-3", score: 97, share: "52%", y: 312, w: 3.5, state: "ok" },
] as const;

export function HeroDiagram() {
  return (
    <figure className="relative">
      <svg
        viewBox="0 0 560 384"
        className="w-full"
        role="img"
        aria-label="PulseGate sends most traffic to healthy servers and only a trickle to a slow one"
      >
        {/* clients */}
        <g>
          {[132, 192, 252].map((y) => (
            <circle key={y} cx="34" cy={y} r="5" fill="var(--color-ink-3)" />
          ))}
          <text x="34" y="300" textAnchor="middle" fontSize="12" fill="var(--color-ink-3)">
            Users
          </text>
          {[132, 192, 252].map((y) => (
            <path key={y} d={`M42 ${y} C 90 ${y}, 110 192, 158 192`} fill="none" stroke="var(--color-line-strong)" strokeWidth="1.25" />
          ))}
          <path d="M42 192 H158" className="flow-line" fill="none" stroke="var(--color-ink-3)" strokeWidth="1.25" />
        </g>

        {/* gateway */}
        <g>
          <rect x="158" y="140" width="148" height="104" rx="8" fill="var(--color-ink)" />
          <text x="176" y="170" fontSize="13" fontWeight="600" fill="var(--color-paper)">
            PulseGate
          </text>
          <text x="176" y="188" fontSize="11.5" fill="#a9a8a0">
            adaptive · 3 servers
          </text>
          <g transform="translate(176 206)">
            <rect width="112" height="22" rx="4" fill="#26261f" />
            <path
              d="M6 11h18l4-6 5 12 4-8 3 2h66"
              fill="none"
              stroke="#7fd6a7"
              strokeWidth="1.5"
              strokeLinejoin="round"
              strokeLinecap="round"
            />
          </g>
        </g>

        {/* routes */}
        {servers.map((s) => (
          <g key={s.name}>
            <path
              d={`M306 192 C 350 192, 360 ${s.y + 28}, 400 ${s.y + 28}`}
              fill="none"
              stroke={s.state === "ok" ? "var(--color-ok)" : "var(--color-warn)"}
              strokeOpacity="0.18"
              strokeWidth={s.w * 3}
            />
            <path
              d={`M306 192 C 350 192, 360 ${s.y + 28}, 400 ${s.y + 28}`}
              fill="none"
              className={s.state === "ok" ? "flow-line" : "flow-line-slow"}
              stroke={s.state === "ok" ? "var(--color-ok)" : "var(--color-warn)"}
              strokeWidth={s.w}
            />
          </g>
        ))}

        {/* servers */}
        {servers.map((s) => (
          <g key={s.name} transform={`translate(400 ${s.y})`}>
            <rect width="148" height="56" rx="8" fill="var(--color-surface)" stroke="var(--color-line-strong)" />
            <circle cx="16" cy="19" r="4" fill={s.state === "ok" ? "var(--color-ok)" : "var(--color-warn)"} />
            <text x="28" y="23" fontSize="13" fontWeight="600" fill="var(--color-ink)">
              {s.name}
            </text>
            <text x="134" y="23" textAnchor="end" fontSize="12" fill="var(--color-ink-2)" className="tnum">
              {s.share}
            </text>
            <rect x="16" y="35" width="84" height="5" rx="2.5" fill="var(--color-sunken)" />
            <rect
              x="16"
              y="35"
              width={(84 * s.score) / 100}
              height="5"
              rx="2.5"
              fill={s.state === "ok" ? "var(--color-ok)" : "var(--color-warn)"}
            />
            <text x="134" y="41" textAnchor="end" fontSize="11.5" fill="var(--color-ink-3)" className="tnum">
              {s.score}
            </text>
          </g>
        ))}
        <text x="474" y="268" textAnchor="middle" fontSize="11.5" fill="var(--color-warn)">
          p95 812 ms, score falling
        </text>
      </svg>
    </figure>
  );
}
