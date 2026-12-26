// Read-only canvas: the studio's grid geometry reproduced as a STATIC CSS
// grid — no drag/resize on a public page, so react-grid-layout never enters
// this bundle. Placement math is NOT re-derived here: it comes from the shared
// resolver (src/shared/layout/responsive), the same module the studio canvas
// and the embed consume, so a shared link reflows exactly like the dashboard
// its author published. Column x → grid line x+1 (span w), row y → grid line
// y+1 (span h); the stylesheet fixes the row height (72px) and gap (12px).
//
// Draws the items of ONE tab (widget cells and markdown text cards); tab
// selection lives in PublicApp above it.
import { type CSSProperties, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { hasNoRows } from '@/shared/blocks/card-style';
import { PhoneGrid } from '@/shared/layout/PhoneGrid';
import { resolvedTabItems, withoutCards } from '@/shared/layout/responsive';
import { useResponsiveLayout } from '@/shared/layout/useResponsiveLayout';
import { isTextItem, itemKey, widgetItems } from '../lib/layout';
import { usePublicStore } from '../store';
import type { PublicAnyItem, PublicLayoutDoc, PublicTab } from '../types';
import { PublicTextCell } from './PublicTextCell';
import { PublicWidgetCell } from './PublicWidgetCell';

interface Props {
  doc: PublicLayoutDoc;
  /** null = the document's first (or implicit) tab. */
  tabId: string | null;
}

export function PublicCanvas({ doc, tabId }: Props) {
  const { t } = useTranslation('pub');
  // ⚠️ the measured element must exist on EVERY render (empty tab included) —
  // see the note in EmbedCanvas.
  // As one text, so that only a card that comes or goes draws the page again.
  const empty = usePublicStore((s) =>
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
      withoutCards<PublicAnyItem, PublicTab>(
        doc,
        itemKey,
        new Set(empty === '' ? [] : empty.split(',')),
      ),
    [doc, empty],
  );
  const { ref, layout, columns } = useResponsiveLayout<PublicAnyItem, PublicTab, HTMLDivElement>(
    shown,
  );
  const cells = resolvedTabItems(layout, tabId);

  return (
    // `data-breakpoint`: see the note in EmbedCanvas.
    <div className="embed-canvas" data-breakpoint={layout.breakpoint} ref={ref}>
      {cells.length === 0 ? (
        <p className="embed-empty">{empty === '' ? t('canvas.empty') : t('filters:nothingLeft')}</p>
      ) : layout.breakpoint === 'sm' ? (
        <PhoneGrid cells={cells} keyOf={itemKey}>
          {(item) =>
            isTextItem(item) ? <PublicTextCell item={item} /> : <PublicWidgetCell item={item} />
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
              {isTextItem(item) ? <PublicTextCell item={item} /> : <PublicWidgetCell item={item} />}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
