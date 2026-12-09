"use client";

import {
  Area,
  AreaChart,
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  type TooltipContentProps,
} from "recharts";

export interface SeriesDef {
  key: string;
  label: string;
  color: string;
  format: (v: number) => string;
  dashed?: boolean;
}

const axis = { stroke: "var(--color-ink-3)", fontSize: 11.5, tickLine: false, axisLine: false } as const;

function timeTick(t: number, span: number) {
  const d = new Date(t);
  if (span > 36 * 3600_000) return d.toLocaleDateString([], { month: "short", day: "numeric" });
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function ChartTooltip({ active, payload, label, series }: TooltipContentProps & { series: SeriesDef[] }) {
  if (!active || !payload?.length) return null;
  return (
    <div className="rounded-md border border-line bg-surface px-3 py-2 text-[12px] shadow-[0_8px_24px_-10px_rgb(0_0_0/0.25)]">
      <p className="mb-1 text-ink-3">{new Date(label as number).toLocaleTimeString()}</p>
      {series.map((s) => {
        const p = payload.find((x) => x.dataKey === s.key);
        if (!p || p.value == null) return null;
        return (
          <p key={s.key} className="tnum flex items-center gap-2 text-ink">
            <span className="h-0.5 w-3 rounded" style={{ background: s.color }} />
            <span className="text-ink-2">{s.label}</span>
            <span className="ml-auto pl-4 font-medium">{s.format(Number(p.value))}</span>
          </p>
        );
      })}
    </div>
  );
}

/** A time-series chart. Data rows carry `t` (epoch ms) plus one field per series. */
export function TimeChart({
  data,
  series,
  height = 200,
  area = false,
  yFormat,
  yDomain,
}: {
  data: Record<string, number | null>[];
  series: SeriesDef[];
  height?: number;
  area?: boolean;
  yFormat?: (v: number) => string;
  yDomain?: [number | "auto", number | "auto"];
}) {
  const span = data.length > 1 ? (data[data.length - 1].t ?? 0) - (data[0].t ?? 0) : 0;
  const common = {
    data,
    margin: { top: 8, right: 8, bottom: 0, left: 0 },
  };
  const children = [
    <CartesianGrid key="g" vertical={false} stroke="var(--color-line)" />,
    <XAxis
      key="x"
      dataKey="t"
      type="number"
      domain={["dataMin", "dataMax"]}
      scale="time"
      tickFormatter={(t) => timeTick(t, span)}
      minTickGap={48}
      {...axis}
    />,
    <YAxis key="y" width={48} tickFormatter={yFormat} domain={yDomain ?? [0, "auto"]} allowDecimals={false} {...axis} />,
    <Tooltip
      key="tt"
      isAnimationActive={false}
      cursor={{ stroke: "var(--color-line-strong)" }}
      content={(p) => <ChartTooltip {...(p as TooltipContentProps)} series={series} />}
    />,
  ];
  return (
    <div style={{ height }} className="w-full">
      <ResponsiveContainer width="100%" height="100%">
        {area ? (
          <AreaChart {...common}>
            {children}
            {series.map((s) => (
              <Area
                key={s.key}
                type="monotone"
                dataKey={s.key}
                stroke={s.color}
                strokeWidth={1.5}
                fill={s.color}
                fillOpacity={0.08}
                isAnimationActive={false}
                connectNulls
              />
            ))}
          </AreaChart>
        ) : (
          <LineChart {...common}>
            {children}
            {series.map((s) => (
              <Line
                key={s.key}
                type="monotone"
                dataKey={s.key}
                stroke={s.color}
                strokeWidth={1.5}
                strokeDasharray={s.dashed ? "4 3" : undefined}
                dot={false}
                isAnimationActive={false}
                connectNulls
              />
            ))}
          </LineChart>
        )}
      </ResponsiveContainer>
    </div>
  );
}

export function Legend({ series }: { series: SeriesDef[] }) {
  return (
    <div className="flex items-center gap-4 text-[12px] text-ink-2">
      {series.map((s) => (
        <span key={s.key} className="flex items-center gap-1.5">
          <span className="h-0.5 w-3 rounded" style={{ background: s.color }} />
          {s.label}
        </span>
      ))}
    </div>
  );
}
