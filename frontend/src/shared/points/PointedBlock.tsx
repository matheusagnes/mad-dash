/**
 * A card whose numbers can be clicked. A click does what the author chose for it. Without
 * that, it goes down a level or opens a menu with what the server lets this reader open.
 */
import { type RefObject, useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BlockRenderer } from '../blocks/BlockRenderer';
import {
  chartHit,
  type DrillAction,
  type DrillMeta,
  pivotHit,
  resolveDrill,
  tableRowHit,
} from '../blocks/drill';
import type { EChartClickParams } from '../blocks/echarts/EChart';
import type { Block, PivotBlock, TableBlock } from '../blocks/types';
import type { FilterLike } from '../filters/filters';
import { opened, type Step, type TableReader } from '../table/reading';
import { type Extra, PointMenu } from './PointMenu';
import {
  compared,
  filtersOf,
  groupName,
  listed,
  opensSomething,
  type Point,
  pointOf,
  pointsOf,
  type Target,
} from './points';

type Place = Pick<HTMLElement, 'getBoundingClientRect'>;

interface Props {
  /** As it came. */
  block: Block;
  /** As it is drawn, when the card changes it. */
  shown?: Block;
  meta: { [key: string]: unknown } | undefined;
  table: TableReader;
  drill: DrillMeta | null;
  /** The ones that this person may change. */
  filters: FilterLike[];
  onFilter: (values: Record<string, string>) => void;
  /** A click may lead out of the dashboard. A visitor stays in it. */
  onNavigate?: (action: Extract<DrillAction, { kind: 'navigate' }>) => void;
  onXray?: (point: Point) => void;
  onExplore?: (point: Point) => void;
  /** More that a click may do, as writing down an event on its day. */
  extrasOf?: (target: Target) => Extra[];
  /** Hears of the points that are clicked. True when nothing else has to happen. */
  onPoint?: (point: Point) => boolean;
  /** Opens the menu of all of the card, for a button and for who has no pointer. */
  menu?: RefObject<(() => void) | null>;
}

export function PointedBlock({
  block,
  shown = block,
  meta,
  table,
  drill,
  filters,
  onFilter,
  onNavigate,
  onXray,
  onExplore,
  extrasOf,
  onPoint,
  menu,
}: Props) {
  const { t } = useTranslation('points');
  const [open, setOpen] = useState<{ point: Point | null; extras: Extra[] } | null>(null);
  const place = useRef<Place>({ getBoundingClientRect: () => new DOMRect() });
  const from = useRef<HTMLElement>(null);
  const pointer = useLastPointer();
  const all = pointsOf(meta);
  const points = opensSomething(all) ? all : null;
  const { reading, onRead } = table;

  const isComparison = reading.path?.at(-1)?.rest !== undefined;
  const drawn = useMemo(
    () => (isComparison ? compared(shown, t) : shown),
    [isComparison, shown, t],
  );

  const go = (step: Step) => onRead(opened(reading, step));

  const show = (point: Point | null, extras: Extra[]) => {
    const focused = document.activeElement;
    from.current = focused instanceof HTMLElement && focused !== document.body ? focused : null;
    const near = pointer.current;
    place.current =
      near && performance.now() - near.time < 1000
        ? { getBoundingClientRect: () => new DOMRect(near.x, near.y, 0, 0) }
        : (from.current ?? place.current);
    setOpen({ point, extras });
  };
  useImperativeHandle(menu, () => () => show(null, []));

  const act = (target: Target) => {
    if (table.busy) return; // what is on the screen is about to be something else
    // Who drags over cells is copying them.
    if (target.kind !== 'item' && window.getSelection()?.isCollapsed === false) return;
    const heard = onPoint && all && pointOf(block, target, all);
    if (heard && onPoint(heard)) return;
    const chosen = target.kind === 'row' ? (drill?.columns?.[target.column] ?? drill) : drill;
    const hit = chosen && hitOf(block, target);
    const action =
      hit &&
      resolveDrill(
        chosen,
        hit,
        filters.map(({ key }) => key),
      );
    if (action?.kind === 'filter') return onFilter(Object.fromEntries(action.entries));
    if (action && onNavigate) return onNavigate(action);

    const point = points && pointOf(block, target, points);
    const extras = extrasOf?.(target) ?? [];
    if (point && points.level) {
      const { field, bucket, label } = points.level;
      const did = t('didBy', { group: groupName(t, label, bucket) });
      return go({
        at: point.at,
        by: { field, ...(bucket ? { bucket } : {}) },
        title: point.label ? `${point.label} · ${did}` : did,
      });
    }
    if (point) return show(point, extras);
    extras[0]?.run();
  };

  const isClicked = drill !== null || points !== null || onPoint !== undefined;
  const { type } = block;
  const onItem = ({ dataIndex, seriesIndex, data }: EChartClickParams) =>
    act({ kind: 'item', index: dataIndex, series: seriesIndex, data });

  return (
    <>
      <BlockRenderer
        block={drawn}
        table={table}
        onDataClick={isClicked || extrasOf ? onItem : undefined}
        onPivotCellClick={
          isClicked && type === 'pivot' ? (info) => act({ kind: 'cell', ...info }) : undefined
        }
        onTableRowClick={
          isClicked && type === 'table' && block.k
            ? (index, column) => act({ kind: 'row', index, column })
            : undefined
        }
        tableActions={Object.keys(drill?.columns ?? {})}
      />
      {open && points && (
        <PointMenu
          at={place}
          from={from}
          points={points}
          point={open.point}
          list={listed(block, points)}
          onStep={go}
          onFilter={(point) => {
            const values = filtersOf(point, points, filters);
            return Object.keys(values).length > 0 ? () => onFilter(values) : undefined;
          }}
          onXray={onXray}
          onExplore={onExplore}
          extras={open.extras}
          onClose={() => setOpen(null)}
        />
      )}
    </>
  );
}

function hitOf(block: Block, target: Target) {
  if (target.kind === 'row') return tableRowHit(block as TableBlock, target.index);
  if (target.kind === 'cell') return pivotHit(block as PivotBlock, target);
  return chartHit(block, { dataIndex: target.index, data: target.data });
}

/** Where the last click was: the charts tell what was clicked, and not where. */
function useLastPointer() {
  const last = useRef<{ x: number; y: number; time: number } | null>(null);
  useEffect(() => {
    const note = (event: PointerEvent) => {
      last.current = { x: event.clientX, y: event.clientY, time: performance.now() };
    };
    window.addEventListener('pointerup', note, true);
    return () => window.removeEventListener('pointerup', note, true);
  }, []);
  return last;
}
