/**
 * The posts that a customer reviews, at /p/posts/{token}. Like the page of a dashboard, it has no
 * session: the address is the credential. It says what somebody thinks, and never publishes.
 */
import './review.css';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BrandLogo } from '@/shared/layout/BrandLogo';
import { PublicApiError } from '../api';
import { PublicPassword } from '../components/PublicPassword';
import { applyPublishedLocale, publicI18n } from '../i18n';
import { wear } from '../lib/wear';
import { type Answer, type Review, ReviewApi } from './api';
import { ReviewCard } from './ReviewCard';
import { addReviewTexts } from './texts';

addReviewTexts(publicI18n);

const NAME = 'md.reviewer';

function keptName(): string {
  try {
    return localStorage.getItem(NAME) ?? '';
  } catch {
    return '';
  }
}

/** The clock of an organization that did not choose one is the one of the browser, as in the studio. */
const hereZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

/** The addresses of the files end after an hour, so what is older is read again to be seen. */
const STALE = 50 * 60_000;

export default function ReviewPage({ apiBase, token }: { apiBase: string; token: string }) {
  const { t, i18n } = useTranslation('review');
  const [api] = useState(() => new ReviewApi(apiBase, token));
  const [status, setStatus] = useState<'loading' | 'ready' | 'locked' | 'gone' | 'error'>(
    token === '' ? 'gone' : 'loading',
  );
  const [review, setReview] = useState<Review | null>(null);
  const [name, setName] = useState(keptName);
  const readAt = useRef(0);

  const show = useCallback(
    (read: Review) => {
      readAt.current = Date.now();
      applyPublishedLocale(read.locale);
      wear(read.look, read.brand, apiBase.replace(/\/api\/public\/v1\/?$/, ''));
      document.title = read.name;
      setReview(read);
      setStatus('ready');
    },
    [apiBase],
  );
  const load = useCallback(
    () =>
      api.read().then(show, (error: unknown) => {
        const failure = error instanceof PublicApiError ? error : null;
        const { locale } = failure?.details ?? {};
        if (typeof locale === 'string') applyPublishedLocale(locale);
        setStatus(failure?.status === 401 ? 'locked' : failure?.status === 404 ? 'gone' : 'error');
      }),
    [api, show],
  );

  useEffect(() => {
    if (token !== '') void load();
  }, [load, token]);

  useEffect(() => {
    const again = () => {
      if (!document.hidden && readAt.current > 0 && Date.now() - readAt.current > STALE) {
        void load();
      }
    };
    document.addEventListener('visibilitychange', again);
    return () => document.removeEventListener('visibilitychange', again);
  }, [load]);

  const call = (chosen: string) => {
    setName(chosen);
    try {
      localStorage.setItem(NAME, chosen);
    } catch {
      // Without storage, it is asked for again.
    }
  };
  const answer = async (post: string, said: Answer) => {
    try {
      show(await api.answer(post, said));
    } catch (error) {
      const code = error instanceof PublicApiError ? error.status : 0;
      // What they have on the screen is not what there is.
      if (code === 401 || code === 404 || code === 409) await load();
      throw error;
    }
  };

  if (status === 'loading') {
    return (
      <div className="embed-boot" role="status">
        <div className="embed-boot__spinner" aria-hidden="true" />
        <p className="embed-boot__label">{t('loading')}</p>
      </div>
    );
  }
  if (status === 'locked') {
    return (
      <PublicPassword
        unlock={async (password) => {
          await api.unlock(password);
          await load();
        }}
        onGone={() => setStatus('gone')}
      />
    );
  }
  if (status === 'gone' || status === 'error' || review === null) {
    return (
      <div className="embed-state" role="alert">
        <h1 className="embed-state__title">
          {status === 'gone' ? t('pub:state.goneTitle') : t('failed')}
        </h1>
        {status === 'gone' ? (
          <p className="embed-state__desc">{t('gone')}</p>
        ) : (
          <button type="button" className="embed-btn" onClick={() => void load()}>
            {t('pub:retry')}
          </button>
        )}
      </div>
    );
  }

  return (
    <main className="review">
      <header className="review-head">
        {review.brand && (
          <BrandLogo
            brand={review.brand}
            base={apiBase.replace(/\/api\/public\/v1\/?$/, '')}
            name={review.brand.name ?? ''}
          />
        )}
        <h1 className="pub-title">{review.name}</h1>
        <p className="pub-desc">
          {review.posts.length === 0 ? t('empty') : t('count', { count: review.posts.length })}
        </p>
      </header>
      {review.posts.map((post) => (
        <ReviewCard
          key={post.ulid}
          post={post}
          zone={review.timezone ?? hereZone}
          language={i18n.language}
          name={name}
          onName={call}
          answer={(said) => answer(post.ulid, said)}
        />
      ))}
      <footer className="pub-foot">{t('promise')}</footer>
    </main>
  );
}
