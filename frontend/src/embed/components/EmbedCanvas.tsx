// Read-only canvas: the studio's grid geometry reproduced as a STATIC CSS
// grid — no drag/resize in the embed, so react-grid-layout never enters this
// bundle. Placement math is NOT re-derived here: it comes from the shared
// resolver (src/shared/layout/responsive), the same module the studio canvas
// and the public page consume, so a published dashboard reflows identically
// in all three channels. Column x → grid line x+1 (span w), row y → grid line
// y+1 (span h); embed.css fixes the row height (72px) and gap (12px).
//
// The grid measures ITSELF (not the viewport): an embedded iframe is only as
// wide as the host gave it, which is exactly the width the reflow must react
// to — the host has to do nothing for the embed to adapt.
//
// Draws the items of ONE tab (widget cells and markdown text cards); tab
// selection lives in EmbedApp above it.
import { type CSSProperties, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { hasNoRows } from '@/shared/blocks/card-style';
import { PhoneGrid } from '@/shared/layout/PhoneGrid';
import { resolvedTabItems, withoutCards } from '@/shared/layout/responsive';
import { useResponsiveLayout } from '@/shared/layout/useResponsiveLayout';
import { isTextItem, itemKey, widgetItems } from '../lib/layout';
import { useEmbedStore } from '../store';
import type { EmbedAnyItem, EmbedLayoutDoc, EmbedTab } from '../types';
import { EmbedTextCell } from './EmbedTextCell';
import { EmbedWidgetCell } from './EmbedWidgetCell';

interface Props {
  doc: EmbedLayoutDoc;
  /** null = the document's first (or implicit) tab. */
  tabId: string | null;
}

export function EmbedCanvas({ doc, tabId }: Props) {
  const { t } = useTranslation('embed');
  // ⚠️ the measured element must exist on EVERY render (empty tab included):
  // the ResizeObserver attaches on mount, so a ref that is null then would
  // never observe anything and the grid would stay stuck at the initial width.
  // As one text, so that only a card that comes or goes draws the page again.
  const empty = useEmbedStore((s) =>
    widgetItems(doc)
      .filter(({ widget, style }) => {
        const cell = s.cells[widget];
        // Without the card, nobody could change the filter that emptied it.
        const holds = s.dashboard?.filters.some((def) => def.in === widget);
        return style?.hideEmpty && !holds && cell?.status !== 'error' && hasNoRows(cell?.meta, cell?.reading);
      })
      .map((item) => item.widget)
      .join(),
  );
  const shown = useMemo(
    () =>
      withoutCards<EmbedAnyItem, EmbedTab>(
        doc,
        itemKey,
        new Set(empty === '' ? [] : empty.split(',')),
      ),
    [doc, empty],
  );
  const { ref, layout, columns } = useResponsiveLayout<EmbedAnyItem, EmbedTab, HTMLDivElement>(
    shown,
  );
  const cells = resolvedTabItems(layout, tabId);

  return (
    // `data-breakpoint` is what lets the stylesheet trim a card's internals at
    // the width the RESOLVER measured — the container, not the viewport.
    <div className="embed-canvas" data-breakpoint={layout.breakpoint} ref={ref}>
      {cells.length === 0 ? (
        <p className="embed-empty">{empty === '' ? t('canvas.empty') : t('filters:nothingLeft')}</p>
      ) : layout.breakpoint === 'sm' ? (
        <PhoneGrid cells={cells} keyOf={itemKey}>
          {(item) =>
            isTextItem(item) ? <EmbedTextCell item={item} /> : <EmbedWidgetCell item={item} />
          }
        </PhoneGrid>
      ) : (
        <div className="embed-grid" style={{ '--embed-cols': columns } as CSSProperties}>
          {cells.map(({ item, x, y, w, h }) => (
            <div
              key={itemKey(item)}
              style={{
                gridColumn: `${x + 1} / span ${w}`,
                gridRow: `${y + 1} / span ${h}`,
              }}
            >
              {isTextItem(item) ? <EmbedTextCell item={item} /> : <EmbedWidgetCell item={item} />}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
