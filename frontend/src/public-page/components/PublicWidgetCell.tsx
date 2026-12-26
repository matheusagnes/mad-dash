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
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { applyCardStyle } from '@/shared/blocks/card-style';
import { drillMetaOf, filterDrillForKeys } from '@/shared/blocks/drill';
import type { Block } from '@/shared/blocks/types';
import { PointedBlock } from '@/shared/points/PointedBlock';
import { PointPath } from '@/shared/points/PointPath';
import { hasMenu } from '@/shared/points/points';
import { cardFailure } from '@/shared/filters/texts';
import { useCard } from '../lib/card';
import { useTableReader } from '../lib/reader';
import { usePublicStore } from '../store';
import type { PublicLayoutItem } from '../types';
import { PublicCardFilters } from './PublicFilterBar';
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
  const cell = useCard(item.widget, item.with);
  const renderCell = usePublicStore((s) => s.renderCell);
  const openFullscreen = usePublicStore((s) => s.openFullscreen);
  const fallbackName = usePublicStore(
    (s) => s.dashboard?.widgets.find((w) => w.ulid === item.widget)?.name ?? '',
  );

  const table = useTableReader(item.widget);

  const applyFilters = usePublicStore((s) => s.applyFilters);
  const filterDefs = usePublicStore((s) => s.dashboard?.filters);
  const filters = filterDefs ?? [];

  const name = item.style?.title ?? cell?.name ?? fallbackName;
  const refresh = () => {
    for (const { widget } of [item, ...(item.with ?? [])]) void renderCell(widget);
  };
  const loading = cell?.status === 'loading';

  const drill = filterDrillForKeys(
    drillMetaOf(cell?.meta),
    filters.map((def) => def.key),
  );
  const block = cell?.block;
  const menu = useRef<(() => void) | null>(null);

  // hideTitle lets a KPI-card block draw its own header instead; it must
  // also suppress withoutTitle, or nothing labels the card at all.
  const hideTitle = item.style?.hideTitle === true;

  return (
    <div className="ecell" data-widget={item.widget}>
      {!hideTitle && (
        <div className="ecell-head">
          <span className="ecell-title">{name}</span>
          {cell?.meta?.truncated === true && (
            <span className="ecell-badge">{t('widget.truncated')}</span>
          )}
          <span className="ecell-actions">
            {hasMenu(block, cell?.meta) && (
              <button
                type="button"
                className="ecell-btn"
                title={t('points:open')}
                aria-label={t('points:open')}
                aria-haspopup="dialog"
                onClick={() => menu.current?.()}
              >
                <PIcon name="points" size={12} />
              </button>
            )}
            <button
              type="button"
              className="ecell-btn"
              title={t('widget.refresh')}
              aria-label={t('widget.refresh')}
              onClick={refresh}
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

      <PublicCardFilters at={item.widget} />
      <div className="ecell-body cell-block">
        <PointPath reading={table.reading} onRead={table.onRead} />
        {loading && !cell?.block && (
          <div className="ecell-skel" role="status" aria-label={t('loading')}>
            <span className="eskel" style={{ width: '60%' }} />
            <span className="eskel" style={{ width: '80%' }} />
            <span className="eskel eskel-fill" />
          </div>
        )}
        {cell?.status === 'error' && (
          <div className="ecell-error">
            <p>{t(cardFailure(cell.error) ?? 'widget.error')}</p>
            <button
              type="button"
              className="embed-btn"
              onClick={refresh}
            >
              {t('retry')}
            </button>
          </div>
        )}
        {cell?.block && cell.status !== 'error' && (
          <PointedBlock
            block={cell.block}
            shown={applyCardStyle(hideTitle ? cell.block : withoutTitle(cell.block), item.style)}
            meta={cell.meta}
            table={table}
            drill={drill}
            filters={filters}
            onFilter={applyFilters}
            menu={menu}
          />
        )}
      </div>
    </div>
  );
}
