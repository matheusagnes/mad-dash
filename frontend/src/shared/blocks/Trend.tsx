// Trend: one big number + its delta against the PREVIOUS period + a mini
// sparkline of the whole series.
//
// The delta is NOT computed here — engine/block derives it server-side from
// the two most recent buckets and ships value/previousValue/deltaPct, so the
// figure on screen is always the one the backend measured. An absent deltaPct
// means "undefined" (no previous bucket, or a zero baseline) and renders as a
// dash — never as 0%.
//
// Two layouts. 'plain' (the default, unchanged) stacks value → delta → label.
// 'kpi' is the executive card: a small uppercase title with an optional ⓘ, the
// delta as a pill in the TOP-RIGHT corner, a grey comparison caption, and the
// sparkline pinned to the bottom edge. Both take `accent` through the
// --blk-accent custom property, so one value tints the number, the pill and
// the spark at once.
//
// DOM + inline SVG on purpose (like Kpis/Progress): no ECharts instance for a
// 28px sparkline keeps the embed bundle flat.

import { useState, type CSSProperties } from 'react';
import type { BlockEvent, TrendBlock } from './types';
import { collapseEventMarkers, markerBudget } from './annotations';
import { LookChip } from './Look';
import { Comparisons } from './Comparisons';
import { EventCard } from './EventCard';
import { formatNumber, getBlockLocale } from './format';
import { gaps } from './gaps';
import { InfoHint } from './InfoHint';

const VW = 100;
const VH = 28;

/** Series → [x, y] pairs in the viewBox, oldest left. Flat series ride the
 *  vertical middle (a zero span would divide by zero). */
function sparkXY(points: Array<number | null>): Array<[number, number]> {
  const known = points.filter((p) => p !== null);
  const min = Math.min(...known);
  const span = Math.max(...known) - min;
  const step = VW / (points.length - 1);
  return points.flatMap((p, i) =>
    p === null ? [] : [[i * step, span === 0 ? VH / 2 : VH - ((p - min) / span) * VH]],
  );
}

const fmt = (xy: Array<[number, number]>) =>
  xy.map(([x, y]) => `${x.toFixed(2)},${y.toFixed(2)}`).join(' ');

/** The stroke path, closed down to the baseline — line and fill can never
 *  disagree because both come from the same coordinates. */
function areaPath(xy: Array<[number, number]>): string {
  const line = xy
    .map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(2)},${y.toFixed(2)}`)
    .join(' ');
  return `${line} L${VW},${VH} L0,${VH} Z`;
}

export function Trend({ block }: { block: TrendBlock }) {
  const { value, previousValue, deltaPct, points, unit, label, title, invert } = block;
  // Timeline event markers over the sparkline. The spark is 28px tall, so the
  // rule is drawn inside the SVG (viewBox units) while the CARD is a DOM node
  // positioned against the block — the same card the ECharts renderer opens,
  // so an event reads identically whichever block drew it.
  const [openEvents, setOpenEvents] = useState<BlockEvent[] | null>(null);
  const eventMarkers =
    points.length > 1 && (block.events?.length ?? 0) > 0
      ? collapseEventMarkers(
          block.events!.filter((e) => e.x < points.length),
          // A sparkline is ~100px wide: three rules is already a fence.
          Math.min(3, markerBudget(undefined)),
        )
      : [];
  const variant = block.variant ?? 'plain';
  const spark = block.spark ?? 'line';

  // Tone: a rise is good by default; `invert` flips it for churn/cost metrics.
  // A flat (0%) or undefined delta stays neutral — neither win nor loss.
  const tone =
    deltaPct === undefined || deltaPct === 0 ? 'neutral' : deltaPct > 0 === !invert ? 'pos' : 'neg';
  const arrow = deltaPct === undefined || deltaPct === 0 ? '' : deltaPct > 0 ? '↑' : '↓';
  const deltaText =
    deltaPct === undefined
      ? '—'
      : `${deltaPct > 0 ? '+' : ''}${deltaPct.toLocaleString(getBlockLocale(), {
          maximumFractionDigits: 2,
        })}%`;

  const kpi = variant === 'kpi';
  const xy = points.length > 1 && spark !== 'none' ? sparkXY(gaps(points, block.missing)) : null;

  const delta = (
    <span className={kpi ? 'trend-pill' : 'trend-delta'} aria-label={deltaText}>
      {arrow && <span aria-hidden="true">{arrow} </span>}
      {deltaText}
    </span>
  );

  return (
    <div className={'block-pad block' + (kpi ? ' block-kpi' : '')}>
      {/* The kpi variant draws its OWN head (title + ⓘ + pill), so the generic
          one would duplicate the title. */}
      {title && !kpi && (
        <div className="block-head">
          <span className="block-title">{title}</span>
        </div>
      )}
      <div
        // `trend-accented` (rather than sniffing the inline style in CSS) is
        // what lets an explicit accent beat the tone coloring of the spark.
        className={
          'trend tone-' + tone + (kpi ? ' trend-kpi' : '') + (block.accent ? ' trend-accented' : '')
        }
        style={block.accent ? ({ '--blk-accent': block.accent } as CSSProperties) : undefined}
      >
        {kpi && (
          <div className="trend-head">
            {/* Uppercased in CSS, never in JS — locale-safe. */}
            {title && <span className="trend-name">{title}</span>}
            {block.info && <InfoHint text={block.info} className="trend-info" size={12} />}
            <span className="trend-gap" />
            {delta}
          </div>
        )}

        <div className="trend-main">
          <div className="trend-val">
            {block.missing?.includes(points.length - 1) ? '—' : formatNumber(value, block.format)}
            {unit && <span className="trend-unit">{unit}</span>}
          </div>
          {!kpi && (
            <div className="trend-foot">
              {delta}
              {label && <span className="trend-lbl">{label}</span>}
            </div>
          )}
          {kpi && label && <div className="trend-lbl">{label}</div>}
          {block.caption && <div className="trend-caption">{block.caption}</div>}
          {previousValue !== undefined && !kpi && (
            <div className="trend-prev">{formatNumber(previousValue, block.format)}</div>
          )}
          <LookChip look={block.look} />
          <Comparisons items={block.comparisons} />
        </div>

        {xy && (
          <svg
            className="trend-spark"
            viewBox={`0 0 ${VW} ${VH}`}
            preserveAspectRatio="none"
            aria-hidden={eventMarkers.length === 0 || undefined}
            focusable="false"
          >
            {spark === 'area' && <path className="trend-spark-area" d={areaPath(xy)} />}
            <polyline
              className="trend-spark-line"
              points={fmt(xy)}
              fill="none"
              vectorEffect="non-scaling-stroke"
            />
            {eventMarkers.map((marker) => {
              const at = (marker.x / (points.length - 1)) * VW;
              return (
                <g
                  key={marker.x}
                  className="trend-evt"
                  onPointerEnter={() => setOpenEvents(marker.events)}
                  onClick={() => setOpenEvents(marker.events)}
                >
                  <line
                    className="trend-evt-line"
                    x1={at}
                    x2={at}
                    y1={0}
                    y2={VH}
                    stroke={marker.color ?? 'currentColor'}
                    vectorEffect="non-scaling-stroke"
                  />
                  {/* Wider transparent hit area — a 1px rule is untappable. */}
                  <rect x={Math.max(0, at - 3)} y={0} width={6} height={VH} fill="transparent" />
                </g>
              );
            })}
          </svg>
        )}

        {openEvents && (
          <EventCard
            events={openEvents}
            onClose={() => setOpenEvents(null)}
            style={{ position: 'absolute', right: 6, bottom: 6, zIndex: 3 }}
          />
        )}
      </div>
    </div>
  );
}
