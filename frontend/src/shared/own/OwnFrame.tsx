/**
 * Runs the code that somebody wrote for a card, in public/code.html: a page with an origin of its
 * own, without network and without the session of who reads. All that it gets is what is in the
 * state, and all that it can ask is to change a filter.
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { FilterValues } from '../filters/filters';
import type { Cell } from '../blocks/blockToRows';
import { frameColors, themeOf } from './look';
import './own.css';

/** What a card has, by the names that its table shows. */
export interface OwnData {
  columns: string[];
  rows: Cell[][];
}

export interface OwnState extends Partial<OwnData> {
  /** The other cards that it may see, by the names that the author gave them. */
  cards?: Record<string, OwnData | null>;
  filters?: FilterValues;
}

interface Props {
  code: string;
  title: string;
  state: OwnState;
  onFilter?: (key: string, value: string) => void;
  /** For who writes the code. */
  onError?: (message: string) => void;
}

/** A code that says nothing for this long is taken out of the page. */
const PING = 2_000;
const MISSES = 4;
/** A code that changes filters by itself, over and over, is taken out too: each change asks the databases. */
const MAX_CHANGES = 15;
const CHANGES_IN = 10_000;

export function OwnFrame({ code, ...props }: Props) {
  const { t } = useTranslation('own');
  const [run, setRun] = useState(0);
  const [stopped, setStopped] = useState<string | null>(null);
  const [old, setOld] = useState(false);
  const key = `${run}:${code}`;
  if (old) return <p className="own-stopped">{t('old')}</p>;
  if (stopped === key) {
    return (
      <div className="own-stopped" role="alert">
        <p>{t('stopped')}</p>
        <button type="button" onClick={() => setRun(run + 1)}>
          {t('again')}
        </button>
      </div>
    );
  }
  return (
    <Running
      key={key}
      code={code}
      {...props}
      onStop={() => setStopped(key)}
      onOld={() => setOld(true)}
    />
  );
}

function Running({
  code,
  title,
  state,
  onFilter,
  onError,
  onStop,
  onOld,
}: Props & { onStop: () => void; onOld: () => void }) {
  const { i18n } = useTranslation();
  const frame = useRef<HTMLIFrameElement>(null);
  const port = useRef<MessagePort>(null);
  const [look, setLook] = useState(() => ({ theme: themeOf(), colors: frameColors() }));
  const language = i18n.language;
  const told = useMemo(() => ({ ...state, ...look, language }), [state, look, language]);
  const now = useRef({ told, onFilter, onError, onStop, onOld });

  useEffect(() => {
    now.current = { told, onFilter, onError, onStop, onOld };
  });

  useEffect(() => {
    port.current?.postMessage({ state: told });
  }, [told]);

  useEffect(() => {
    if (port.current) frame.current?.contentWindow?.postMessage({ theme: told.theme }, '*');
  }, [told.theme]);

  useEffect(() => {
    const change = () => setLook({ theme: themeOf(), colors: frameColors() });
    const watcher = new MutationObserver(change);
    watcher.observe(document.documentElement, {
      attributeFilter: ['data-theme', 'class', 'style'],
    });
    const system = window.matchMedia?.('(prefers-color-scheme: dark)');
    system?.addEventListener('change', change);
    return () => {
      watcher.disconnect();
      system?.removeEventListener('change', change);
    };
  }, []);

  useEffect(() => () => port.current?.close(), []);

  useEffect(() => {
    let missed = 0;
    const timer = setInterval(() => {
      if (!port.current || document.hidden) return;
      if (missed++ >= MISSES) now.current.onStop();
      else port.current.postMessage({ ping: true });
    }, PING);
    const alive = () => {
      missed = 0;
    };
    const element = frame.current;
    element?.addEventListener('md:alive', alive);
    return () => {
      clearInterval(timer);
      element?.removeEventListener('md:alive', alive);
    };
  }, []);

  const start = () => {
    // Only the first page is ours. One that the code opened gets nothing, and does not answer.
    if (port.current) return;
    const { port1, port2 } = new MessageChannel();
    port.current = port1;
    let changes: number[] = [];
    port1.onmessage = ({ data }: MessageEvent<Record<string, unknown>>) => {
      const { onError: fail, onFilter: filter, onStop: stop } = now.current;
      frame.current?.dispatchEvent(new Event('md:alive'));
      if (data?.old === true) return now.current.onOld();
      if (typeof data?.error === 'string') fail?.(data.error.slice(0, 500));
      if (typeof data?.filter !== 'string') return;
      changes = [...changes.filter((at) => at > Date.now() - CHANGES_IN), Date.now()];
      if (changes.length > MAX_CHANGES) stop();
      else filter?.(data.filter, valueOf(data.value));
    };
    // Its origin has no name to say here.
    const { told: first } = now.current;
    frame.current?.contentWindow?.postMessage({ code, state: first, theme: first.theme }, '*', [
      port2,
    ]);
  };

  return (
    <iframe
      ref={frame}
      className="own-frame"
      title={title}
      sandbox="allow-scripts"
      referrerPolicy="no-referrer"
      src="/frame.html"
      onLoad={start}
    />
  );
}

/** A value as the filters of the page write it. */
function valueOf(value: unknown): string {
  if (Array.isArray(value)) return value.map(valueOf).join(',');
  return value === null || value === undefined ? '' : String(value).slice(0, 1_000);
}
