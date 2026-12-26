// One read-only grid cell: header (name + truncated badge + actions) over the
// shared BlockRenderer. State comes from the store's cell cache; skeleton on
// first load, stale block kept visible during re-renders, error with retry.
// No drag, no edit — a public page is a viewer.
//
// Drill-down: the public channel only ever receives mode=filter (the backend
// strips dashboard/url modes from meta.drill, exactly as it does for embeds) —
// a click applies the raw values to the dashboard's own published filters and
// re-renders the bound cells. Navigating to another dashboard would leave the
// link's single-dashboard scope, so it simply cannot happen here.
import { useTranslation } from 'react-i18next';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { applyCardStyle } from '@/shared/blocks/card-style';
import {
  chartHit,
  drillMetaOf,
  filterDrillForKeys,
  pivotHit,
  resolveDrill,
  tableRowHit,
  type DrillHit,
} from '@/shared/blocks/drill';
import type { Block, PivotBlock, TableBlock } from '@/shared/blocks/types';
import { useTableReader } from '../lib/reader';
import { usePublicStore } from '../store';
import type { PublicLayoutItem } from '../types';
import { PIcon } from './icons';

// The cell header already shows the widget name; a block-level title would
// render it twice inside the cell. Fullscreen keeps the block title.
function withoutTitle(block: Block): Block {
  if (!('title' in block)) return block;
  const rest: Record<string, unknown> = { ...block };
  delete rest.title;
  return rest as unknown as Block;
}

export function PublicWidgetCell({ item }: { item: PublicLayoutItem }) {
  const { t } = useTranslation('pub');
  const cell = usePublicStore((s) => s.cells[item.widget]);
  const renderCell = usePublicStore((s) => s.renderCell);
  const openFullscreen = usePublicStore((s) => s.openFullscreen);
  const fallbackName = usePublicStore(
    (s) => s.dashboard?.widgets.find((w) => w.ulid === item.widget)?.name ?? '',
  );

  const table = useTableReader(item.widget);

  const applyFilter = usePublicStore((s) => s.applyFilter);
  const filterDefs = usePublicStore((s) => s.dashboard?.filters);
  const filterKeys = (filterDefs ?? []).map((def) => def.key);

  const name = cell?.name ?? fallbackName;
  const loading = cell?.status === 'loading';

  const drill = filterDrillForKeys(drillMetaOf(cell?.meta), filterKeys);
  const block = cell?.block;
  const applyHit = (hit: DrillHit | null) => {
    if (!hit || !drill) return;
    const action = resolveDrill(drill, hit, filterKeys);
    if (action?.kind !== 'filter') return; // navigation never happens in public scope
    for (const [key, value] of action.entries) applyFilter(key, value);
  };
  const clickHandlers =
    drill && block
      ? {
          onDataClick: (p: { dataIndex: number; data?: unknown }) => applyHit(chartHit(block, p)),
          onPivotCellClick: (info: { rowPath: string[]; colPath: string[] }) =>
            applyHit(pivotHit(block as PivotBlock, info)),
          onTableRowClick: (rowIndex: number) =>
            applyHit(tableRowHit(block as TableBlock, rowIndex)),
        }
      : {};

  // hideTitle lets a KPI-card block draw its own header instead; it must
  // also suppress withoutTitle, or nothing labels the card at all.
  const hideTitle = item.style?.hideTitle === true;

  return (
    // data-widget lets the PDF export find this cell's chart node (see
    // src/pdf/export.ts) without threading a ref through the canvas.
    <div className="ecell" data-widget={item.widget}>
      {!hideTitle && (
        <div className="ecell-head">
          <span className="ecell-title">{name}</span>
          {cell?.meta?.truncated === true && (
            <span className="ecell-badge">{t('widget.truncated')}</span>
          )}
          <span className="ecell-actions">
            <button
              type="button"
              className="ecell-btn"
              title={t('widget.refresh')}
              aria-label={t('widget.refresh')}
              onClick={() => void renderCell(item.widget)}
            >
              <span className={loading ? 'ecell-spin' : undefined}>
                <PIcon name="refresh" size={12} />
              </span>
            </button>
            <button
              type="button"
              className="ecell-btn"
              title={t('widget.expand')}
              aria-label={t('widget.expand')}
              onClick={() => openFullscreen(item.widget)}
            >
              <PIcon name="expand" size={12} />
            </button>
          </span>
        </div>
      )}

      <div className="ecell-body cell-block">
        {loading && !cell?.block && (
          <div className="ecell-skel" role="status" aria-label={t('loading')}>
            <span className="eskel" style={{ width: '60%' }} />
            <span className="eskel" style={{ width: '80%' }} />
            <span className="eskel eskel-fill" />
          </div>
        )}
        {cell?.status === 'error' && (
          <div className="ecell-error">
            <p>{cell.error ?? t('widget.error')}</p>
            <button
              type="button"
              className="embed-btn"
              onClick={() => void renderCell(item.widget)}
            >
              {t('retry')}
            </button>
          </div>
        )}
        {cell?.block && cell.status !== 'error' && (
          <BlockRenderer
            block={applyCardStyle(hideTitle ? cell.block : withoutTitle(cell.block), item.style)}
            table={table}
            {...clickHandlers}
          />
        )}
      </div>
    </div>
  );
}
