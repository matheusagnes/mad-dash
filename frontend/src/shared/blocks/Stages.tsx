// Stages: an ordered ladder of named steps with the movement BETWEEN them
// called out on its own centered row.
//
// Hand-rolled DOM, not ECharts, and not a close call:
//  - ECharts has no primitive for "two lines of text inside a bar plus a
//    caption between bars" — it would be series.custom + renderItem returning
//    positioned text groups, more code than a flex column of <div>s, and it
//    would still fight the layout on resize;
//  - percentage widths, a margin-left ladder, wrapping and reflow are free in
//    flow layout and hand-written in canvas;
//  - echarts/options.ts gates ECharts to ECHARTABLE precisely to keep the
//    embed graph flat, and a decorative layout type is the worst possible
//    reason to invert that;
//  - the values stay real, selectable, screen-reader-reachable text.
// The stated cost: `stages` is NOT PNG-exportable — isEChartable() already
// gates that button, so it simply does not render (CSV/xlsx still work).
//
// The numbers on the annotation rows are computed SERVER-SIDE (engine/block),
// like TrendBlock.deltaPct: the figure on screen is the one the backend
// measured, and alerts/CSV see the same block the viewer does.

import type { CSSProperties } from 'react';
import { BlockHead } from './BlockHead';
import { inkOn, mix, toHex } from './color';
import { resolveColor } from './echarts/theme';
import { useTheme } from './echarts/use-theme';
import { focusIfScrolls } from './focus-if-scrolls';
import type { StageAnnotation, StagesBlock } from './types';
import { formatNumber, formatPlain } from './format';
import { withUnit } from './unit';

const DEFAULT_INDENT = 8;

/** Each step is a little closer to the card than the one above it, and none disappears into it. */
const shade = (hue: string, surface: string, i: number) =>
  mix(hue, surface, Math.max(0.28, 1 - i * 0.16));

/** The pixels of a step and of the text after it, at their least and at their most (shapes.css). */
const STEP = [38.5, 58.2] as const;
const NOTE = [16, 23.4] as const;
const AROUND = 11;

/** Width/offset of bar `i`, in percent. */
function geometry(block: StagesBlock, i: number, max: number, value: number) {
  if (block.widthMode === 'value') {
    return { width: max > 0 ? Math.max(6, (value / max) * 100) : 100, offset: 0 };
  }
  // Ladder: right edges align, each bar a fixed step narrower than the one
  // above it — a designed sequence, not a magnitude comparison.
  const step = block.indentPct ?? DEFAULT_INDENT;
  const offset = i * step;
  return { width: Math.max(10, 100 - offset), offset };
}

function Annotation({ a, block }: { a: StageAnnotation; block: StagesBlock }) {
  const glyph = a.dir === 'up' ? '▲' : a.dir === 'down' ? '▼' : '';
  // ratio/pct arrive as percentage NUMBERS (1461.01 means 1461,01%), the same
  // convention TrendBlock.deltaPct uses — so the sign is appended here rather
  // than delegated to Intl's percent style, which would scale them again.
  const pct = a.kind !== 'delta';
  const value = pct ? `${formatPlain(a.value)}%` : formatNumber(a.value, a.format ?? block.format);
  return (
    <div className={'stg-note tone-' + (a.tone ?? 'neutral')}>
      {glyph && <span aria-hidden="true">{glyph}</span>}
      <span className="stg-note-val">{value}</span>
      {a.note && <span className="stg-note-txt">{a.note}</span>}
      {glyph && <span aria-hidden="true">{glyph}</span>}
    </div>
  );
}

export function Stages({ block }: { block: StagesBlock }) {
  const { steps, title } = block;
  const theme = useTheme();
  const surface = toHex(theme.surface) ?? '#ffffff';
  const max = Math.max(...steps.map((s) => s.value), 0);
  // Indexed by the step they FOLLOW, so lookup while walking is O(1).
  const after = new Map<number, StageAnnotation>();
  for (const a of block.annotations ?? []) after.set(a.after, a);

  const [least, most] = [0, 1].map((i) => steps.length * STEP[i]! + after.size * NOTE[i]! + AROUND);

  return (
    <div className="block-pad block">
      <BlockHead title={title} />
      <div className="stg-box" ref={focusIfScrolls}>
        <div
          className="stg"
          style={
            { '--stg-least': `${least}px`, '--stg-spare': String(most - least) } as CSSProperties
          }
        >
          {steps.map((step, i) => {
            const { width, offset } = geometry(block, i, max, step.value);
            const hue = resolveColor(step.color, theme.palette[0]!);
            const color = shade(toHex(hue) ?? theme.palette[0]!, surface, i);
            return (
              <div key={i}>
                <div
                  className="stg-step"
                  style={{
                    width: `${width}%`,
                    marginLeft: `${offset}%`,
                  }}
                >
                  <div className="stg-bar" style={{ background: color, color: inkOn(color) }}>
                    <div className="stg-cap">{step.label}</div>
                    <div className={'stg-val tone-' + (step.tone ?? 'neutral')}>
                      {withUnit(
                        formatNumber(step.value, step.format ?? block.format),
                        block.unit,
                        step.format ?? block.format,
                      )}
                    </div>
                  </div>
                </div>
                {after.has(i) && <Annotation a={after.get(i)!} block={block} />}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
