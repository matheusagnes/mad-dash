import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BlockHead } from '../blocks/BlockHead';
import { Kpis } from '../blocks/Kpis';
import type { KpisBlock } from '../blocks/types';

/** Numbers of the world, with who publishes them and when that was asked. */
export interface LiveShown {
  block: KpisBlock;
  source: { name: string; url: string; license: string };
  checkedAt: string | null;
}

interface Props {
  title: string;
  /** What to ask for, in the words of `load`. */
  ask: string;
  /** It has to stay the same function. */
  load: (ask: string, locale: string) => Promise<LiveShown>;
}

/** A dashboard may stay open on a wall for days. */
const AGAIN = 30 * 60 * 1000;

/** Quotes or the weather, for the studio, an embed and a public link. */
export function LiveCard({ title, ask, load }: Props) {
  const { t, i18n } = useTranslation('filters');
  const locale = i18n.language;
  const [tries, setTries] = useState(0);
  const [got, setGot] = useState<{ key: string; shown: LiveShown | null }>();
  const key = `${locale} ${ask}`;

  useEffect(() => {
    let isOver = false;
    const bring = () =>
      load(ask, locale).then(
        (shown) => !isOver && setGot({ key, shown }),
        // What is on the screen has its date, and stays there.
        () => !isOver && setGot((before) => (before?.key === key ? before : { key, shown: null })),
      );
    void bring();
    const timer = setInterval(bring, AGAIN);
    return () => {
      isOver = true;
      clearInterval(timer);
    };
  }, [ask, key, load, locale, tries]);

  const now = got?.key === key ? got : undefined;
  return (
    <div className="livec">
      {title !== '' && <BlockHead title={title} />}
      {now === undefined ? (
        <p className="livec-note" role="status">
          {t('liveLoading')}
        </p>
      ) : now.shown === null ? (
        <p className="livec-note">
          {t('liveFailed')}{' '}
          <button
            type="button"
            onClick={() => {
              setGot(undefined);
              setTries((n) => n + 1);
            }}
          >
            {t('retry')}
          </button>
        </p>
      ) : (
        <>
          <Kpis block={now.shown.block} />
          <p className="livec-from">
            {t('liveSource')}{' '}
            <a href={now.shown.source.url} target="_blank" rel="noopener noreferrer">
              {now.shown.source.name}
            </a>{' '}
            ({now.shown.source.license})
            {now.shown.checkedAt &&
              ` · ${t('liveChecked', {
                at: new Intl.DateTimeFormat(locale, {
                  dateStyle: 'short',
                  timeStyle: 'short',
                }).format(new Date(now.shown.checkedAt)),
              })}`}
          </p>
        </>
      )}
    </div>
  );
}
