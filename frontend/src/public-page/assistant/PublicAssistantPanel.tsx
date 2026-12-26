/**
 * Public-page AI assistant — a dockable ask-and-answer panel over ONE
 * published dashboard.
 *
 * Default-exported on purpose: PublicApp reaches this module exclusively
 * through `lazy(() => import('./assistant/PublicAssistantPanel'))`, so nothing
 * outside src/public-page/assistant/ may import from that folder — not even
 * `import type` (guarded by __tests__/lazy.test.ts). A link without the
 * capability therefore downloads none of this code.
 *
 * It duplicates the embed twin by design: the two entries never cross-import
 * (EmbedCanvas vs PublicCanvas, EmbedApi vs PublicApi — same convention), and
 * the transport genuinely differs, since here the token is the URL.
 *
 * Product scope, stated to the viewer at all times (`assistant.scope`): the
 * assistant reads THIS dashboard under THIS viewer's filters and nothing else.
 *
 * Rendering is plain text with preserved line breaks (`white-space: pre-wrap`
 * in embed.css, which public.css imports) — no markdown renderer, because a
 * lazy chunk that drags a parser in would cost more than the page chrome.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PublicApiError } from '../api';
import { usePublicStore } from '../store';
import { brandFile } from '@/shared/look';
import { askAssistant, type AssistantUsage } from './assistant-api';

/** Server-side cap, mirrored here so a too-long question is never even sent. */
const MAX_QUESTION = 500;
/** The counter is noise until the room left is worth watching. */
const COUNTER_FROM = MAX_QUESTION - 100;

const SUGGESTIONS = ['suggestion1', 'suggestion2', 'suggestion3'] as const;

interface Turn {
  id: number;
  question: string;
  answer: string;
}

/**
 * The distinct failure shapes this panel has to speak about. `limit` is the
 * only one that is NOT retryable — the monthly allowance is spent, and a retry
 * button would just promise something the server cannot give.
 */
type PanelError =
  | { kind: 'generic'; message: string }
  | { kind: 'unavailable' }
  | { kind: 'rate'; retryAfter: number | null }
  | { kind: 'limit'; limit: number | null; period: string | null };

function numberOf(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) ? value : null;
}

function classify(e: unknown): PanelError {
  if (!(e instanceof PublicApiError)) {
    return { kind: 'generic', message: e instanceof Error ? e.message : '' };
  }
  switch (e.code) {
    case 'ai.embed_limit_reached':
      return {
        kind: 'limit',
        limit: numberOf(e.details.limit),
        period: typeof e.details.period === 'string' ? e.details.period : null,
      };
    case 'rate_limit.exceeded':
      return { kind: 'rate', retryAfter: numberOf(e.details.retryAfter) };
    case 'ai.embed_unavailable':
      return { kind: 'unavailable' };
    default:
      return { kind: 'generic', message: e.message };
  }
}

function AssistantGlyph() {
  // Local, 2 vectors: pulling the shared PIcon in would move icon bytes out of
  // this lazy chunk and into the always-loaded page graph.
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M21 12a8 8 0 0 1-8 8H7l-4 3v-6a8 8 0 0 1 8-8h2a8 8 0 0 1 8 3z" />
      <path d="M9 11h.01M13 11h.01" />
    </svg>
  );
}

export default function PublicAssistantPanel() {
  const { t } = useTranslation('pub');
  const apiBase = usePublicStore((s) => s.apiBase);
  const face = usePublicStore((s) => s.dashboard?.assistant);
  const token = usePublicStore((s) => s.token);

  const [open, setOpen] = useState(false);
  const [question, setQuestion] = useState('');
  // Transcript lives HERE and only here. The endpoint is stateless and
  // single-turn: every request carries just the current question, never the
  // turns above it, so this list is a reading convenience and never context.
  const [turns, setTurns] = useState<Turn[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<PanelError | null>(null);
  const [usage, setUsage] = useState<AssistantUsage | null>(null);
  // ai.embed_disabled (403): the capability was revoked under us — the whole
  // affordance disappears rather than lingering as a button that always fails.
  const [revoked, setRevoked] = useState(false);
  // State, not a ref: the retry button rendered below reads it, and a ref
  // read during render is exactly what React cannot guarantee is current.
  const [lastAsked, setLastAsked] = useState('');

  const inputRef = useRef<HTMLTextAreaElement>(null);
  const logRef = useRef<HTMLDivElement>(null);
  const nextId = useRef(1);
  const busyRef = useRef(false);

  // Opening hands the keyboard straight to the question box — the only thing
  // anyone opens this panel to do.
  useEffect(() => {
    if (open) inputRef.current?.focus();
  }, [open]);

  // Newest turn wins the viewport; a long answer must not push the next
  // question off-screen.
  useEffect(() => {
    const log = logRef.current;
    if (log) log.scrollTop = log.scrollHeight;
  }, [turns, busy, error]);

  const ask = useCallback(
    async (raw: string) => {
      const text = raw.trim().slice(0, MAX_QUESTION);
      if (text === '' || busyRef.current) return;
      busyRef.current = true;
      setLastAsked(text);
      setBusy(true);
      setError(null);
      try {
        const reply = await askAssistant({ apiBase, token, question: text });
        setTurns((prev) => [
          ...prev,
          { id: nextId.current++, question: text, answer: reply.answer },
        ]);
        setUsage(reply.usage);
        setQuestion('');
      } catch (e) {
        setError(classify(e));
        if (e instanceof PublicApiError) {
          if (e.code === 'ai.embed_disabled') setRevoked(true);
          // A 404 is a link fact, not an assistant fact: replaying the
          // dashboard load funnels it through the store's own fail() → the
          // terminal 'gone' screen, exactly as any other 404 does.
          if (e.status === 404) void usePublicStore.getState().loadDashboard();
        }
      } finally {
        busyRef.current = false;
        setBusy(false);
      }
    },
    [apiBase, token],
  );

  if (revoked) return null;
  const title = face?.name || t('assistant.title');
  const icon = brandFile(face?.icon, apiBase);

  function periodLabel(period: string | null): string {
    if (period === 'month' || period === 'day' || period === 'hour') {
      return t(`assistant.period.${period}`);
    }
    return period ?? t('assistant.period.month');
  }

  function renderError(err: PanelError) {
    if (err.kind === 'limit') {
      // No retry affordance by design — the allowance is spent, not flaky.
      return (
        <div className="embed-ai__limit" role="alert">
          <p className="embed-ai__limit-title">{t('assistant.limitTitle')}</p>
          <p className="embed-ai__limit-body">
            {err.limit !== null
              ? t('assistant.limitBodyCount', {
                  limit: err.limit,
                  period: periodLabel(err.period),
                })
              : t('assistant.limitBody')}
          </p>
        </div>
      );
    }

    const message =
      err.kind === 'unavailable'
        ? t('assistant.errorUnavailable')
        : err.kind === 'rate'
          ? err.retryAfter !== null
            ? t('assistant.errorRateIn', { seconds: err.retryAfter })
            : t('assistant.errorRate')
          : t('assistant.errorGeneric');

    return (
      <div className="embed-ai__error" role="alert">
        <p className="embed-ai__error-text">{message}</p>
        <button type="button" className="embed-ai__retry" onClick={() => void ask(lastAsked)}>
          {t('assistant.retry')}
        </button>
      </div>
    );
  }

  return (
    // Escape anywhere inside the dock closes it, whether focus sits in the
    // textarea, on a suggestion or on the launcher itself.
    <div
      className="embed-ai pub-ai"
      onKeyDown={(e) => {
        if (e.key === 'Escape') setOpen(false);
      }}
    >
      {open && (
        <section className="embed-ai__panel" role="dialog" aria-label={title}>
          <header className="embed-ai__head">
            {icon && <img className="embed-ai__icon" src={icon} alt="" />}
            <span className="embed-ai__title">{title}</span>
            <button
              type="button"
              className="embed-ai__close"
              aria-label={t('assistant.close')}
              onClick={() => setOpen(false)}
            >
              <span aria-hidden="true">×</span>
            </button>
          </header>

          <div
            className="embed-ai__log"
            role="log"
            aria-live="polite"
            aria-label={t('assistant.transcript')}
            ref={logRef}
          >
            {turns.length === 0 && !busy && error === null && (
              <div className="embed-ai__empty">
                <p className="embed-ai__empty-title">{t('assistant.emptyTitle')}</p>
                <ul className="embed-ai__suggestions" aria-label={t('assistant.suggestionsLabel')}>
                  {SUGGESTIONS.map((key) => (
                    <li key={key}>
                      <button
                        type="button"
                        className="embed-ai__suggestion"
                        onClick={() => void ask(t(`assistant.${key}`))}
                      >
                        {t(`assistant.${key}`)}
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            )}

            {turns.map((turn) => (
              <article className="embed-ai__turn" key={turn.id}>
                <p className="embed-ai__q">{turn.question}</p>
                <p className="embed-ai__a">{turn.answer}</p>
              </article>
            ))}

            {busy && (
              <p className="embed-ai__busy" role="status">
                {t('assistant.thinking')}
              </p>
            )}
            {error !== null && renderError(error)}
          </div>

          <form
            className="embed-ai__form"
            onSubmit={(e) => {
              e.preventDefault();
              void ask(question);
            }}
          >
            <textarea
              ref={inputRef}
              className="embed-ai__input"
              rows={2}
              value={question}
              maxLength={MAX_QUESTION}
              aria-label={t('assistant.placeholder')}
              placeholder={t('assistant.placeholder')}
              // Clamped here as well as by maxLength: a paste (or a
              // programmatic change) bypasses the attribute.
              onChange={(e) => setQuestion(e.target.value.slice(0, MAX_QUESTION))}
              onKeyDown={(e) => {
                // Enter sends, Shift+Enter writes a new line — the idiom every
                // chat box on the web already taught the viewer.
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault();
                  void ask(question);
                }
              }}
            />
            <div className="embed-ai__actions">
              {question.length >= COUNTER_FROM && (
                <span className="embed-ai__count">
                  {question.length}/{MAX_QUESTION}
                </span>
              )}
              <button
                type="submit"
                className="embed-ai__send"
                disabled={busy || question.trim() === ''}
              >
                {busy ? t('assistant.thinking') : t('assistant.send')}
              </button>
            </div>
          </form>

          {usage !== null && usage.limit > 0 && (
            <p className="embed-ai__usage">
              {t('assistant.usageLeft', { count: Math.max(usage.remaining, 0) })}
            </p>
          )}
          {/* The scope promise: present in every state, never dismissible. */}
          <p className="embed-ai__scope">{t('assistant.scope')}</p>
        </section>
      )}

      <button
        type="button"
        className="embed-ai__fab"
        aria-label={t('assistant.launch')}
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <AssistantGlyph />
      </button>
    </div>
  );
}
