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
import type { CSSProperties } from 'react';
import { useTranslation } from 'react-i18next';
import { resolvedTabItems } from '@/shared/layout/responsive';
import { useResponsiveLayout } from '@/shared/layout/useResponsiveLayout';
import { isTextItem, itemKey } from '../lib/layout';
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
  const { ref, layout, columns } = useResponsiveLayout<PublicAnyItem, PublicTab, HTMLDivElement>(
    doc,
  );
  const cells = resolvedTabItems(layout, tabId);

  return (
    // `data-breakpoint`: see the note in EmbedCanvas.
    <div className="embed-canvas" data-breakpoint={layout.breakpoint} ref={ref}>
      {cells.length === 0 ? (
        <p className="embed-empty">{t('canvas.empty')}</p>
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
