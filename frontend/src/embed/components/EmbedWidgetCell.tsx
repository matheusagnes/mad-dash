// One read-only grid cell: header (name + truncated badge + hover actions)
// over the shared BlockRenderer. State comes from the store's cell cache;
// skeleton on first load, stale block kept visible during re-renders, error
// with retry. No drag, no edit — the embed is a viewer.
//
// Drill-down: the embed scope only ever receives mode=filter (the backend
// strips dashboard/url modes from meta.drill) — a click applies the raw
// values to the dashboard's own NON-LOCKED filters and re-renders the bound
// cells, nothing more.
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { applyCardStyle } from '@/shared/blocks/card-style';
import { drillMetaOf, filterDrillForKeys } from '@/shared/blocks/drill';
import type { Block } from '@/shared/blocks/types';
import { AskPanel } from '@/shared/points/AskPanel';
import { PointedBlock } from '@/shared/points/PointedBlock';
import { PointPath } from '@/shared/points/PointPath';
import { hasMenu } from '@/shared/points/points';
import { cardFailure } from '@/shared/filters/texts';
import { useCard } from '../lib/card';
import { useTableReader } from '../lib/reader';
import { hooksOf, useEmbedStore } from '../store';
import type { EmbedLayoutItem } from '../types';
import { EmbedCardFilters } from './EmbedFilterBar';
import { EIcon } from './icons';

// The cell header already shows the widget name; a block-level title would
// render it twice inside the cell. Fullscreen keeps the block title.
function withoutTitle(block: Block): Block {
  if (!('title' in block)) return block;
  const rest: Record<string, unknown> = { ...block };
  delete rest.title;
  return rest as unknown as Block;
}

const PICTURE = /^data:image\/(png|jpeg|webp|gif|svg\+xml);base64,[A-Za-z0-9+/=]+$/;
const MAX_PICTURE = 400_000;

/** What the page chose for a card without rows. It is a picture and a text, and never HTML. */
function NoData({ image, text }: { image?: string; text?: string }) {
  const isPicture = typeof image === 'string' && image.length <= MAX_PICTURE && PICTURE.test(image);
  return (
    <div className="ecell-nodata">
      {isPicture && <img src={image} alt="" />}
      {typeof text === 'string' && text !== '' && <p>{text}</p>}
    </div>
  );
}

export function EmbedWidgetCell({ item }: { item: EmbedLayoutItem }) {
  const { t } = useTranslation('embed');
  const cell = useCard(item.widget, item.with);
  const renderCell = useEmbedStore((s) => s.renderCell);
  const openFullscreen = useEmbedStore((s) => s.openFullscreen);
  const fallbackName = useEmbedStore(
    (s) => s.dashboard?.widgets.find((w) => w.ulid === item.widget)?.name ?? '',
  );

  const table = useTableReader(item.widget);

  const applyFilters = useEmbedStore((s) => s.applyFilters);
  const filterDefs = useEmbedStore((s) => s.dashboard?.filters);
  const filters = (filterDefs ?? []).filter((def) => def.locked !== true);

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

  const [isAsking, setAsking] = useState(false);
  const askButton = useRef<HTMLButtonElement>(null);
  const askable = cell?.meta?.ask;
  const hears = useEmbedStore((s) => hooksOf(s).clicks !== undefined);
  const tellClick = useEmbedStore((s) => s.tellClick);
  const noData = useEmbedStore((s) => hooksOf(s).noData);
  const isEmpty = noData !== undefined && cell?.meta?.rowCount === 0;

  // hideTitle lets a KPI-card block draw its own header instead; it must
  // also suppress withoutTitle, or nothing labels the card at all.
  const hideTitle = item.style?.hideTitle === true;

  return (
    <div className="ecell">
      {!hideTitle && (
        <div className="ecell-head">
          <span className="ecell-title">{name}</span>
          {cell?.meta?.truncated === true && (
            <span className="ecell-badge">{t('widget.truncated')}</span>
          )}
          <span className="ecell-actions">
            {(askable || table.reading.ask) && (
              <button
                ref={askButton}
                type="button"
                className="ecell-btn"
                title={t('points:ask')}
                aria-label={t('points:ask')}
                aria-haspopup="dialog"
                aria-expanded={isAsking}
                onClick={() => setAsking((is) => !is)}
              >
                <EIcon name="ask" size={12} />
              </button>
            )}
            {hasMenu(block, cell?.meta) && (
              <button
                type="button"
                className="ecell-btn"
                title={t('points:open')}
                aria-label={t('points:open')}
                aria-haspopup="dialog"
                onClick={() => menu.current?.()}
              >
                <EIcon name="points" size={12} />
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
                <EIcon name="refresh" size={12} />
              </span>
            </button>
            <button
              type="button"
              className="ecell-btn"
              title={t('widget.expand')}
              aria-label={t('widget.expand')}
              onClick={() => openFullscreen(item.widget)}
            >
              <EIcon name="expand" size={12} />
            </button>
          </span>
        </div>
      )}

      <EmbedCardFilters at={item.widget} />
      <div className="ecell-body cell-block">
        <PointPath reading={table.reading} onRead={table.onRead} />
        {isAsking && askable && (
          <AskPanel
            at={askButton}
            may={askable}
            ask={table.reading.ask}
            onAsk={(ask) => table.onRead(ask ? { ask } : {})}
            onClose={() => setAsking(false)}
          />
        )}
        {isEmpty && cell?.status !== 'error' && <NoData {...noData} />}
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
        {cell?.block && !isEmpty && cell.status !== 'error' && (
          <PointedBlock
            block={cell.block}
            shown={applyCardStyle(hideTitle ? cell.block : withoutTitle(cell.block), item.style)}
            meta={cell.meta}
            table={table}
            drill={drill}
            filters={filters}
            onFilter={applyFilters}
            menu={menu}
            onPoint={hears ? (point) => tellClick(item.widget, point) : undefined}
          />
        )}
      </div>
    </div>
  );
}
