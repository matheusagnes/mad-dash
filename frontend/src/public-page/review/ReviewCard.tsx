import { useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PublicApiError } from '../api';
import type { Answer, ReviewPlace, ReviewPost } from './api';

/** The places that say the same are shown once. */
function together(places: ReviewPlace[]): ReviewPlace[][] {
  const groups = new Map<string, ReviewPlace[]>();
  for (const place of places) {
    const key = JSON.stringify([place.heading, place.text, place.link]);
    groups.set(key, [...(groups.get(key) ?? []), place]);
  }
  return [...groups.values()];
}

/** The address of a post comes from the network, and only opens as a page. */
const isPage = (address: string) => /^https?:\/\//i.test(address);

export function ReviewCard({
  post,
  zone,
  language,
  name,
  onName,
  answer,
}: {
  post: ReviewPost;
  zone: string;
  language: string;
  name: string;
  onName: (name: string) => void;
  answer: (said: Answer) => Promise<void>;
}) {
  const { t } = useTranslation('review');
  const id = useId();
  const [typed, setTyped] = useState(name);
  const [isNaming, setIsNaming] = useState(false);
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<{ of: 'name' | 'text' | null; says: string } | null>(null);
  const [sent, setSent] = useState('');
  const nameField = useRef<HTMLInputElement>(null);
  const textField = useRef<HTMLTextAreaElement>(null);
  const asksName = name === '' || isNaming;

  const say = (moment: string) =>
    new Intl.DateTimeFormat(language, {
      dateStyle: 'full',
      timeStyle: 'short',
      timeZone: zone,
    }).format(new Date(moment));
  const sayShort = (moment: string) =>
    new Intl.DateTimeFormat(language, {
      dateStyle: 'short',
      timeStyle: 'short',
      timeZone: zone,
    }).format(new Date(moment));

  const send = async (kind: Answer['kind']) => {
    const who = (asksName ? typed : name).trim();
    setSent('');
    if (who === '') {
      setIsNaming(true);
      setProblem({ of: 'name', says: t('needsName') });
      nameField.current?.focus();
      return;
    }
    if (kind !== 'approved' && text.trim() === '') {
      setProblem({ of: 'text', says: t('needsText') });
      textField.current?.focus();
      return;
    }
    onName(who);
    setIsNaming(false);
    setProblem(null);
    setBusy(true);
    try {
      await answer({ kind, name: who, text: text.trim(), digest: post.digest });
      setText('');
      setSent(t(`sent.${kind}`));
    } catch (error) {
      const failure = error instanceof PublicApiError ? error : null;
      setProblem({
        of: null,
        says: t(
          failure?.code === 'post.changed'
            ? 'changed'
            : failure?.code === 'post.is_out'
              ? 'isOut'
              : failure?.status === 429
                ? 'busy'
                : 'notSent',
        ),
      });
    } finally {
      setBusy(false);
    }
  };

  const when = post.publishAt ? say(post.publishAt) : t('undated');
  return (
    <article className="review-card" aria-labelledby={`${id}-when`}>
      <header className="review-card__head">
        <h2 className="review-when" id={`${id}-when`}>
          {when}
        </h2>
        <span className={`review-state review-state--${post.state}`}>
          {t(`states.${post.state}`)}
        </span>
      </header>
      <div className="review-body">
        {post.media.length > 0 && (
          <ul
            className="review-media"
            aria-label={t('media')}
            // Whoever has only a keyboard turns the pictures with the arrows.
            tabIndex={post.media.length > 1 ? 0 : undefined}
          >
            {post.media.map((file, index) => (
              <li key={`${file.address}-${index}`}>
                {file.kind === 'video' ? (
                  <video
                    src={file.address}
                    controls
                    playsInline
                    preload="metadata"
                    aria-label={file.alt || undefined}
                  />
                ) : (
                  <img src={file.address} alt={file.alt} width={file.width} height={file.height} />
                )}
                {post.media.length > 1 && (
                  <span className="review-count" aria-hidden="true">
                    {index + 1}/{post.media.length}
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
        <div className="review-words">
          {post.places.length === 0 && post.text !== '' && (
            <p className="review-text">{post.text}</p>
          )}
          {together(post.places).map((places) => (
            <section key={places.map((one) => `${one.network}${one.name}${one.kind}`).join()}>
              <ul className="review-places">
                {places.map((one) => (
                  <li key={`${one.network}${one.name}${one.kind}`}>
                    <strong>{one.title}</strong> {one.name}
                    {one.kind !== 'feed' && ` · ${t(`kinds.${one.kind}`)}`}
                    {one.url !== null && isPage(one.url) && (
                      <>
                        {' · '}
                        <a href={one.url} target="_blank" rel="noopener noreferrer">
                          {t('see', { network: one.title })}
                        </a>
                      </>
                    )}
                  </li>
                ))}
              </ul>
              {places[0].heading !== '' && <h3 className="review-heading">{places[0].heading}</h3>}
              {places[0].text !== '' && <p className="review-text">{places[0].text}</p>}
              {places[0].link !== '' && <p className="review-link">{places[0].link}</p>}
            </section>
          ))}
        </div>
      </div>

      {post.notes.length > 0 && (
        <section aria-label={t('notes')}>
          <ol className="review-notes">
            {post.notes.map((one) => (
              <li key={one.ulid}>
                <p className="review-note__who">
                  <strong>{one.author}</strong> {t(`said.${one.kind}`)}
                  {one.createdAt && ` · ${sayShort(one.createdAt)}`}
                  {!one.current && ` · ${t('before')}`}
                </p>
                {one.text !== '' && <p className="review-text">{one.text}</p>}
              </li>
            ))}
          </ol>
        </section>
      )}

      <div className="review-form">
        {asksName ? (
          <div className="review-field">
            <label htmlFor={`${id}-name`}>{t('name')}</label>
            <input
              id={`${id}-name`}
              ref={nameField}
              autoComplete="name"
              maxLength={120}
              value={typed}
              aria-invalid={problem?.of === 'name'}
              aria-describedby={problem?.of === 'name' ? `${id}-problem` : undefined}
              onChange={(event) => setTyped(event.target.value)}
            />
          </div>
        ) : (
          <p className="review-as">
            {t('as', { name })}{' '}
            <button
              type="button"
              className="review-plain"
              onClick={() => {
                setTyped(name);
                setIsNaming(true);
              }}
            >
              {t('change')}
            </button>
          </p>
        )}
        <div className="review-field">
          <label htmlFor={`${id}-text`}>
            {t('message')}
            {post.state !== 'published' && (
              <span className="review-hint"> · {t('messageHint')}</span>
            )}
          </label>
          <textarea
            id={`${id}-text`}
            ref={textField}
            rows={2}
            maxLength={5000}
            value={text}
            aria-invalid={problem?.of === 'text'}
            aria-describedby={problem?.of === 'text' ? `${id}-problem` : undefined}
            onChange={(event) => setText(event.target.value)}
          />
        </div>
        {problem !== null && (
          <p className="pub-password__problem" id={`${id}-problem`} role="alert">
            {problem.says}
          </p>
        )}
        <div className="review-actions">
          {post.state !== 'published' && (
            <>
              <button
                type="button"
                className="review-approve"
                disabled={busy}
                onClick={() => void send('approved')}
              >
                {t('approve')}
              </button>
              <button
                type="button"
                className="embed-btn"
                disabled={busy}
                onClick={() => void send('changes')}
              >
                {t('ask')}
              </button>
            </>
          )}
          <button
            type="button"
            className="embed-btn"
            disabled={busy}
            onClick={() => void send('comment')}
          >
            {t('comment')}
          </button>
          <span role="status" className="review-sent">
            {sent}
          </span>
        </div>
      </div>
    </article>
  );
}
