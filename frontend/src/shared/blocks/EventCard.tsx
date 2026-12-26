// The card behind a timeline event marker: every event at that position, with
// its timeline, its date and whatever the author wrote.
//
// Shared by the ECharts renderer (markLine hover/tap) and by Trend's sparkline
// ticks, so the same marker reads the same way whichever block drew it.
//
// Deliberately dumb — no portal, no focus trap, no dependency. `src/shared`
// feeds every Vite entry, so this must stay importable from the embed and the
// public page (Tailwind-free, studio-free — see scripts/check-shared-css.mjs).

import { useEffect, type CSSProperties } from 'react';
import { formatEventDate } from './annotations';
import { EventNumberText } from './EventNumberText';
import { getBlockLocale } from './format';
import type { BlockEvent } from './types';

export function EventCard({
  events,
  style,
  onClose,
}: {
  events: BlockEvent[];
  /** Absolute placement inside the block's positioning context. */
  style?: CSSProperties;
  onClose: () => void;
}) {
  const locale = getBlockLocale();

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [onClose]);

  return (
    <div className="blk-evt-card" role="tooltip" style={style} onMouseLeave={onClose}>
      {events.map((event) => (
        <div className="blk-evt-item" key={event.id}>
          <div className="blk-evt-head">
            <span
              className="blk-evt-dot"
              style={event.color ? { background: event.color } : undefined}
              aria-hidden="true"
            />
            <span className="blk-evt-title">{event.title}</span>
          </div>
          <div className="blk-evt-meta">
            {formatEventDate(event, locale)}
            {event.timeline && <span className="blk-evt-tl"> · {event.timeline}</span>}
          </div>
          {event.number && (
            <div className="blk-evt-desc">
              <EventNumberText number={event.number} />
            </div>
          )}
          {event.description && <div className="blk-evt-desc">{event.description}</div>}
        </div>
      ))}
    </div>
  );
}
