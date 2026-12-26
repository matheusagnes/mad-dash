import { useTranslation } from 'react-i18next';
import { formatEventDate } from '@/shared/blocks/annotations';
import { cssColor } from '@/shared/blocks/contract/validate';
import { EventNumberText } from '@/shared/blocks/EventNumberText';
import { getBlockLocale } from '@/shared/blocks/format';
import type { ShownEvent, ShownTimeline } from './types';

/** The events of a timeline, from the last one. */
export function EventList({ timeline }: { timeline: ShownTimeline }) {
  const { t } = useTranslation('timeline');
  return (
    <>
      {timeline.events.length === 0 ? (
        <p className="event-list__note">{t('empty')}</p>
      ) : (
        <ol className="event-list" aria-label={timeline.name}>
          {timeline.events.map((event, i) => (
            <Happened key={i} event={event} />
          ))}
        </ol>
      )}
      {timeline.more && <p className="event-list__note">{t('more')}</p>}
    </>
  );
}

function Happened({ event }: { event: ShownEvent }) {
  const { at, allDay } = event;
  // Without an hour, a browser reads the date as the midnight of another place.
  const date = at.length === 10 ? `${at}T00:00:00` : at;
  return (
    <li className="event-list__item">
      <span
        className="event-list__dot"
        style={{ background: cssColor(event.color) }}
        aria-hidden="true"
      />
      <time className="event-list__at" dateTime={at}>
        {formatEventDate({ date, allDay }, getBlockLocale())}
      </time>
      <h2 className="event-list__title">{event.title}</h2>
      {event.number && (
        <p className="event-list__number">
          <EventNumberText number={event.number} />
        </p>
      )}
      {event.description && <p className="event-list__text">{event.description}</p>}
    </li>
  );
}
