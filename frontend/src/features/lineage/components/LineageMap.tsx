import { ChevronRight } from 'lucide-react';
import { createElement, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { tidy, type Row, type Seen } from '../lib/fold';
import { iconFor, LAYER_CLASSES } from '../lib/visuals';

const ROW = 34;
const GAP = 8;
const HEAD = 32;
const INDENT = 14;
/** Narrower than this and the names say nothing: then the map scrolls. */
const NARROWEST = 150;

export interface LineageViewProps {
  view: Seen;
  chosen: string | null;
  onChoose: (id: string | null) => void;
  onToggle: (id: string) => void;
}

/** The name of a row, in the words of the reader. */
export function useRowName() {
  const { t } = useTranslation('lineage');
  return (row: Row) => row.node?.name ?? t('graph.loose');
}

/**
 * The map: one column for each step from the data to who receives it, as wide as there is room
 * for. The lines are a drawing under buttons, so that the names are cut by the browser and the
 * keyboard goes through them.
 */
export function LineageMap({ view, chosen, onChoose, onToggle }: LineageViewProps) {
  const { t } = useTranslation('lineage');
  const nameOf = useRowName();
  const box = useRef<HTMLDivElement>(null);
  const [room, setRoom] = useState(960);
  useLayoutEffect(() => {
    const element = box.current;
    if (!element) return;
    const measure = () => setRoom(element.clientWidth || 960);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  const columns = useMemo(() => tidy(view), [view]);
  const count = columns.length;
  const between = Math.max(40, Math.min(96, room * 0.07));
  const wide = Math.max(NARROWEST, (room - between * (count - 1)) / Math.max(count, 1));
  const width = wide * count + between * (count - 1);
  const height = HEAD + Math.max(0, ...columns.map(({ rows }) => rows.length)) * (ROW + GAP);

  const places = new Map<string, { left: number; right: number; middle: number }>();
  columns.forEach(({ rows }, column) => {
    const x = column * (wide + between);
    rows.forEach((row, i) => {
      places.set(row.id, {
        left: x + row.depth * INDENT,
        right: x + wide,
        middle: HEAD + i * (ROW + GAP) + ROW / 2,
      });
    });
  });
  const lines = view.lit
    ? [...view.lines].sort((a, b) => Number(a.onPath) - Number(b.onPath))
    : view.lines;

  return (
    <div
      ref={box}
      role="group"
      aria-label={t('graph.map')}
      className="relative overflow-x-auto"
      onKeyDown={(event) => event.key === 'Escape' && chosen !== null && onChoose(null)}
    >
      <div className="relative" style={{ width, height }}>
        <svg aria-hidden width={width} height={height} className="absolute inset-0">
          {lines.map(({ from, to, inferred, onPath }) => {
            const [a, b] = [places.get(from), places.get(to)];
            if (!a || !b) return null;
            const isBeside = b.left < a.right;
            const end = isBeside ? b.right : b.left;
            const bend = Math.max(24, (b.left - a.right) / 2);
            return (
              <path
                key={`${from}>${to}`}
                d={`M ${a.right} ${a.middle} C ${a.right + bend} ${a.middle}, ${isBeside ? end + bend : end - bend} ${b.middle}, ${end} ${b.middle}`}
                fill="none"
                strokeWidth={onPath ? 2 : 1}
                strokeDasharray={inferred ? '4 3' : undefined}
                className={onPath ? 'stroke-primary' : 'stroke-muted-foreground/40'}
                opacity={view.lit && !onPath ? 0.25 : 1}
              />
            );
          })}
        </svg>
        {columns.map(({ layer, rows }, column) => (
          <div
            key={layer}
            className="absolute top-0"
            style={{ left: column * (wide + between), width: wide }}
          >
            <h2 className="text-xs font-semibold" style={{ height: HEAD }}>
              {t(`layers.${layer}`)}
            </h2>
            {rows.map((row) => {
              const name = nameOf(row);
              const isDim = view.lit !== null && !view.lit.has(row.id);
              return (
                <div
                  key={row.id}
                  data-lineage={row.id}
                  data-dim={isDim || undefined}
                  className={cn(
                    // Not see-through when dim: lines go behind it. Its name can still be read.
                    'flex items-center overflow-hidden rounded-md border',
                    isDim
                      ? 'bg-background text-muted-foreground [&_svg]:opacity-40'
                      : 'bg-card text-foreground',
                    row.id === chosen ? 'border-primary ring-1 ring-primary' : 'border-border',
                  )}
                  style={{ height: ROW, marginBottom: GAP, marginLeft: row.depth * INDENT }}
                >
                  <RowToggle row={row} name={name} onToggle={onToggle} />
                  <button
                    type="button"
                    title={name}
                    disabled={row.node === null}
                    aria-pressed={row.id === chosen}
                    onClick={() => onChoose(row.id === chosen ? null : row.id)}
                    className="flex h-full min-w-0 flex-1 items-center gap-1.5 px-2 text-left text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring enabled:hover:bg-accent"
                  >
                    {createElement(iconFor(row.node?.type ?? 'widget'), {
                      'aria-hidden': true,
                      className: cn('h-3.5 w-3.5 shrink-0', LAYER_CLASSES[layer]),
                    })}
                    <span className="truncate">{name}</span>
                  </button>
                </div>
              );
            })}
          </div>
        ))}
      </div>
    </div>
  );
}

/** Opens an object to see what is inside of it, and says how much that is. */
export function RowToggle({
  row,
  name,
  onToggle,
}: {
  row: Row;
  name: string;
  onToggle: (id: string) => void;
}) {
  const { t } = useTranslation('lineage');
  if (row.size === 0) return null;
  return (
    <button
      type="button"
      aria-expanded={row.isOpen}
      aria-label={t('graph.inside', { name, count: row.size })}
      onClick={() => onToggle(row.id)}
      className="flex shrink-0 items-center gap-0.5 self-stretch border-r border-border px-1.5 text-xs tabular-nums text-muted-foreground hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
    >
      <ChevronRight
        aria-hidden
        className={cn('h-3 w-3 transition-transform', row.isOpen && 'rotate-90')}
      />
      {row.size}
    </button>
  );
}
