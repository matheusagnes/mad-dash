import type { ReactNode } from 'react';

const bars = (heights: number[], x = 10) =>
  heights.map((h, i) => (
    <rect
      key={i}
      x={x + i * 11}
      y={42 - h}
      width={7}
      height={h}
      rx={1}
      opacity={i % 2 ? 0.55 : 1}
    />
  ));
const rows = (widths: number[], x = 10) =>
  widths.map((w, i) => (
    <rect key={i} x={x} y={8 + i * 9} width={w} height={5} rx={1} opacity={i ? 0.45 : 1} />
  ));
const LINE = 'M8 36 L22 26 L34 30 L48 14 L64 19';
const stroke = { fill: 'none', stroke: 'currentColor', strokeWidth: 2.5 } as const;
const ring = (part: number, from: number, opacity: number) => (
  <circle
    key={from}
    cx={36}
    cy={24}
    r={13}
    {...stroke}
    strokeWidth={8}
    pathLength={100}
    strokeDasharray={`${part - 1} ${101 - part}`}
    strokeDashoffset={-from}
    opacity={opacity}
  />
);

const table = (
  <>
    <rect x={10} y={7} width={52} height={7} rx={1} />
    {[0, 1, 2, 3].flatMap((row) =>
      [0, 1, 2].map((col) => (
        <rect
          key={`${row}${col}`}
          x={10 + col * 18}
          y={18 + row * 7}
          width={col ? 12 : 16}
          height={3}
          rx={1}
          opacity={0.4}
        />
      )),
    )}
  </>
);
const line = <path d={LINE} {...stroke} strokeLinejoin="round" />;
const pie = [ring(50, 0, 1), ring(30, 50, 0.6), ring(20, 80, 0.3)];
const tiles = (
  <>
    <rect x={10} y={7} width={26} height={34} rx={2} />
    <rect x={39} y={7} width={23} height={18} rx={2} opacity={0.6} />
    <rect x={39} y={28} width={11} height={13} rx={2} opacity={0.4} />
    <rect x={53} y={28} width={9} height={13} rx={2} opacity={0.25} />
  </>
);
const grid = [0, 1, 2].flatMap((row) =>
  [0, 1, 2, 3, 4].map((col) => (
    <rect
      key={`${row}${col}`}
      x={9 + col * 11}
      y={8 + row * 11}
      width={9}
      height={9}
      rx={1}
      opacity={[0.25, 0.9, 0.5, 0.35, 0.7][(col * 2 + row) % 5]}
    />
  )),
);

/** What each chart looks like. The ones that are not here have their icon. */
const SKETCHES: Record<string, ReactNode> = {
  table,
  pivot: table,
  list: rows([44, 52, 38, 48]),
  progress: rows([52, 36, 44, 22]),
  funnel: (
    <>
      {[52, 38, 24, 12].map((w, i) => (
        <rect
          key={w}
          x={36 - w / 2}
          y={7 + i * 9}
          width={w}
          height={7}
          rx={1}
          opacity={1 - i * 0.2}
        />
      ))}
    </>
  ),
  stages: (
    <>
      {[0, 1, 2, 3].map((i) => (
        <rect
          key={i}
          x={10 + i * 7}
          y={7 + i * 9}
          width={52 - i * 7}
          height={7}
          rx={1.5}
          opacity={1 - i * 0.2}
        />
      ))}
    </>
  ),
  kpis: (
    <>
      <rect x={10} y={10} width={22} height={3} rx={1} opacity={0.4} />
      <rect x={10} y={18} width={40} height={11} rx={2} />
      <rect x={10} y={35} width={28} height={3} rx={1} opacity={0.4} />
    </>
  ),
  trend: (
    <>
      <rect x={10} y={8} width={30} height={9} rx={2} />
      <path d="M8 40 L22 34 L34 36 L48 26 L64 29" {...stroke} strokeWidth={2} opacity={0.6} />
    </>
  ),
  bar: bars([14, 26, 20, 34, 28]),
  bars: bars([14, 26, 20, 34, 28]),
  histogram: bars([10, 22, 34, 24, 12]),
  waterfall: (
    <>
      <rect x={10} y={22} width={8} height={20} rx={1} />
      <rect x={21} y={12} width={8} height={10} rx={1} opacity={0.6} />
      <rect x={32} y={12} width={8} height={14} rx={1} opacity={0.35} />
      <rect x={43} y={8} width={8} height={18} rx={1} opacity={0.6} />
      <rect x={54} y={8} width={8} height={34} rx={1} />
    </>
  ),
  combo: (
    <>
      <g opacity={0.45}>{bars([12, 20, 16, 26, 22])}</g>
      {line}
    </>
  ),
  line,
  area: (
    <>
      <path d={`${LINE} L64 42 L8 42 Z`} opacity={0.3} />
      {line}
    </>
  ),
  donut: pie,
  sunburst: pie,
  pie: (
    <>
      <circle cx={36} cy={24} r={17} opacity={0.4} />
      <path d="M36 24 L36 7 A17 17 0 0 1 47 37 Z" />
    </>
  ),
  gauge: (
    <>
      <path d="M18 36 A18 18 0 0 1 54 36" {...stroke} strokeWidth={6} opacity={0.3} />
      <path d="M18 36 A18 18 0 0 1 43 19.5" {...stroke} strokeWidth={6} />
    </>
  ),
  scatter: (
    <>
      {[
        [14, 34, 2.5],
        [24, 26, 4],
        [32, 32, 2.5],
        [40, 18, 5],
        [50, 24, 3],
        [59, 12, 3.5],
      ].map(([x, y, r]) => (
        <circle key={x} cx={x} cy={y} r={r} opacity={0.7} />
      ))}
    </>
  ),
  heatmap: grid,
  calendar: grid,
  treemap: tiles,
};

/** The small picture of an analysis in a list: its kind of chart, and not its numbers. */
export function ChartSketch({ type }: { type: string }) {
  return (
    <svg viewBox="0 0 72 48" aria-hidden className="h-12 w-[72px] fill-current text-primary">
      {SKETCHES[type]}
    </svg>
  );
}

export const hasSketch = (type: string): boolean => type in SKETCHES;
