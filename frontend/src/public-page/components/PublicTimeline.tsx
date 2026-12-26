import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { BrandLogo } from '@/shared/layout/BrandLogo';
import { EventList } from '@/shared/timeline/EventList';
import type { ShownTimeline } from '@/shared/timeline/types';

/** What a link to a timeline opens: its events, from the last one. */
export function PublicTimeline({ timeline, base }: { timeline: ShownTimeline; base: string }) {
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
        <EventList timeline={timeline} />
      </main>
      <footer className="pub-foot">
        <span>{t('foot.readonly')}</span>
      </footer>
    </div>
  );
}
