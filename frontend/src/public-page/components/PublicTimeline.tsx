import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { formatEventDate } from '@/shared/blocks/annotations';
import { cssColor } from '@/shared/blocks/contract/validate';
import { EventNumberText } from '@/shared/blocks/EventNumberText';
import { getBlockLocale } from '@/shared/blocks/format';
import { BrandLogo } from '@/shared/layout/BrandLogo';
import type { PublicEvent, PublicTimeline as Timeline } from '../types';

/** What a link to a timeline opens: its events, from the last one. */
export function PublicTimeline({ timeline, base }: { timeline: Timeline; base: string }) {
  const { t } = useTranslation('pub');
  useEffect(() => {
    document.title = timeline.name;
  }, [timeline.name]);

  return (
    <div className="embed-app pub-app pub-timeline">
      <header className="pub-head">
        <div className="pub-head-text">
          {timeline.brand && (
            <BrandLogo brand={timeline.brand} base={base} name={timeline.brand.name ?? ''} />
          )}
          <h1 className="pub-title">{timeline.name}</h1>
          {timeline.description && <p className="pub-desc">{timeline.description}</p>}
        </div>
      </header>
      <main>
        {timeline.events.length === 0 && <p className="pub-desc">{t('timeline.empty')}</p>}
        <ol className="pub-events">
          {timeline.events.map((event, i) => (
            <Happened key={i} event={event} />
          ))}
        </ol>
        {timeline.more && <p className="pub-desc">{t('timeline.more')}</p>}
      </main>
      <footer className="pub-foot">
        <span>{t('foot.readonly')}</span>
      </footer>
    </div>
  );
}

function Happened({ event }: { event: PublicEvent }) {
  const { at, allDay } = event;
  // Without an hour, a browser reads the date as the midnight of another place.
  const date = at.length === 10 ? `${at}T00:00:00` : at;
  return (
    <li className="pub-event">
      <span
        className="pub-event-dot"
        style={{ background: cssColor(event.color) }}
        aria-hidden="true"
      />
      <time className="pub-event-at" dateTime={at}>
        {formatEventDate({ date, allDay }, getBlockLocale())}
      </time>
      <h2 className="pub-event-title">{event.title}</h2>
      {event.number && (
        <p className="pub-event-number">
          <EventNumberText number={event.number} />
        </p>
      )}
      {event.description && <p className="pub-event-text">{event.description}</p>}
    </li>
  );
}
