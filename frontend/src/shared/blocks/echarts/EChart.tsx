// Thin React wrapper around ECharts: init once, setOption on block change,
// ResizeObserver (the dashboard card stretches → the chart follows), dispose
// on unmount and LIVE RE-THEME (MutationObserver on the host's data-theme —
// the option is rebuilt with the fresh tokens).
//
// It is also where TIMELINE EVENT MARKERS become interactive. The vertical
// rules themselves are ECharts markLines (they live in the chart's coordinate
// system, so they survive resizes and land in the PNG export); the card that
// explains one is a DOM node, because a rich hover card of title + description
// + date is not something a canvas tooltip renders well — and because it must
// be reachable by tap on a phone, where "hover" does not exist.
//
// The density guard is decided HERE and not on the server: how many markers
// fit is a function of the rendered width, and the same payload feeds a 190px
// KPI card and a 1400px full-width chart.

import { useEffect, useRef, useState, type CSSProperties } from 'react';
import { collapseEventMarkers, markerBudget, type EventMarker } from '../annotations';
import { CHART_EXPORT_PROP, type ChartExportHost } from '../chart-export-handle';
import { EventCard } from '../EventCard';
import { echarts } from './core';
import { blockToOption, heightFor, type EChartableBlock } from './options';

const REDUCED_MOTION = '(prefers-reduced-motion: reduce)';

function readerOption(block: EChartableBlock, markers: EventMarker[]) {
  const option = blockToOption(block, markers);
  if (!window.matchMedia?.(REDUCED_MOTION).matches) return option;
  return {
    ...option,
    animation: false,
    animationDuration: 0,
    animationDurationUpdate: 0,
    tooltip: { ...(option.tooltip as object), transitionDuration: 0 },
  };
}

/** Subset of the ECharts click-event params the drill layer cares about. */
export interface EChartClickParams {
  seriesIndex?: number;
  seriesName?: string;
  dataIndex: number;
  name?: string;
  value?: unknown;
  data?: unknown;
}

/** The open event card: which marker, and where the pointer left it. */
interface OpenCard {
  marker: EventMarker;
  x: number;
  y: number;
}

/** Params ECharts hands a markLine mouse event. */
interface MarkLineParams {
  componentType?: string;
  data?: { mi?: number };
  event?: { offsetX?: number; offsetY?: number };
}

export function EChart({
  block,
  onDataClick,
}: {
  block: EChartableBlock;
  /** Fired when a data point is clicked (drill-down). Held in a ref so the
   *  chart never re-initializes when the handler identity changes. */
  onDataClick?: (params: EChartClickParams) => void;
}) {
  const ref = useRef<HTMLDivElement | null>(null);
  const chartRef = useRef<ReturnType<typeof echarts.init> | null>(null);
  const blockRef = useRef(block);
  blockRef.current = block;
  const clickRef = useRef(onDataClick);
  clickRef.current = onDataClick;

  // Rendered width drives the density guard. `undefined` until the first
  // ResizeObserver callback, which means "no budget known yet" → draw them all.
  const [width, setWidth] = useState<number | undefined>(undefined);

  const events = block.events ?? [];
  const markers = events.length > 0 ? collapseEventMarkers(events, markerBudget(width)) : [];
  // Identity of the CURRENT marker layout. A refresh or a resize that crosses
  // a density threshold produces a different one, and a card belonging to a
  // marker that is no longer drawn must not survive it.
  const markerKey = markers.map((m) => `${m.x}:${m.events.length}:${m.overflow ? 1 : 0}`).join('|');
  const [card, setCard] = useState<{ key: string; open: OpenCard | null }>({
    key: markerKey,
    open: null,
  });
  // Adjusting state during render (rather than in an effect) is the supported
  // way to reset state when a prop changes — React re-renders immediately and
  // never paints the stale card.
  if (card.key !== markerKey) setCard({ key: markerKey, open: null });
  // The option builder is called from the (mount-only) effect below through a
  // ref, so the markers have to travel the same way.
  const markersRef = useRef(markers);
  markersRef.current = markers;

  useEffect(() => {
    const el = ref.current;
    if (!el) return;

    const chart = echarts.init(el, undefined, { renderer: 'svg' });
    chartRef.current = chart;
    chart.setOption(readerOption(blockRef.current, markersRef.current));

    // Drill-down: the listener lives for the chart's lifetime and reads the
    // current handler from the ref; chart.dispose() below removes it.
    chart.on('click', (params) => {
      const p = params as unknown as MarkLineParams;
      if (p.componentType === 'markLine') {
        openCard(p);
        return;
      }
      clickRef.current?.(params as unknown as EChartClickParams);
    });

    // Pointer devices get the card on hover; touch devices get it on the tap
    // handled above (a tap fires mouseover too, which is harmless — the same
    // card opens at the same place).
    chart.on('mouseover', (params) => {
      const p = params as unknown as MarkLineParams;
      if (p.componentType === 'markLine') openCard(p);
    });

    function openCard(p: MarkLineParams): void {
      const index = p.data?.mi;
      const marker = typeof index === 'number' ? markersRef.current[index] : undefined;
      if (!marker) return;
      setCard((current) => ({
        key: current.key,
        open: { marker, x: p.event?.offsetX ?? 0, y: p.event?.offsetY ?? 0 },
      }));
    }

    // Snapshot handle for "Export PNG" — see shared/blocks/chart-export-handle.
    // The renderer is SVG, so this is an SVG data URL; png.ts rasterizes it.
    (el as ChartExportHost)[CHART_EXPORT_PROP] = () => chart.getDataURL();

    const ro = new ResizeObserver((entries) => {
      chart.resize();
      const measured = entries[0]?.contentRect.width;
      if (typeof measured === 'number' && measured > 0) setWidth(measured);
    });
    ro.observe(el);

    // Host theme changed (dark/light toggle, or the colors of the organization) → re-resolve tokens and re-apply.
    const updatePreferences = () => {
      chart.setOption(readerOption(blockRef.current, markersRef.current), { notMerge: true });
    };
    const mo = new MutationObserver(updatePreferences);
    mo.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme', 'style'],
    });
    const motion = window.matchMedia?.(REDUCED_MOTION);
    motion?.addEventListener('change', updatePreferences);

    return () => {
      ro.disconnect();
      mo.disconnect();
      motion?.removeEventListener('change', updatePreferences);
      delete (el as ChartExportHost)[CHART_EXPORT_PROP];
      chart.dispose();
      chartRef.current = null;
    };
  }, []);

  // New block (dashboard refresh) or a new marker layout → replace the option.
  useEffect(() => {
    chartRef.current?.setOption(readerOption(block, markersRef.current), { notMerge: true });
  }, [block, markerKey]);

  return (
    <div
      ref={ref}
      className="echart"
      style={
        {
          width: '100%',
          height: '100%',
          // The least height, which the cells of a dashboard overrule with their own: a style
          // written here would win over them, and the end of the chart would be cut.
          '--echart-height': `${heightFor(block)}px`,
          // Positioning context for the event card. ECharts renders into this
          // same node; the card is appended beside its SVG and never affects
          // the layout the chart measures.
          position: 'relative',
        } as CSSProperties
      }
    >
      {card.open && (
        <EventCard
          events={card.open.marker.events}
          onClose={() => setCard((current) => ({ key: current.key, open: null }))}
          style={{
            position: 'absolute',
            top: Math.max(4, card.open.y + 10),
            // Flip to the left of the pointer near the right edge so the card
            // is never clipped by the cell it lives in.
            left: card.open.x > 220 ? undefined : Math.max(4, card.open.x + 10),
            right: card.open.x > 220 ? 8 : undefined,
          }}
        />
      )}
    </div>
  );
}
