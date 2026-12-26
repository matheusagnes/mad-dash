/**
 * <MadDashPages /> — the dashboards that one person of yours sees, in an iframe: their folders,
 * and the files, the notices, the questions and the editor that your system lets them have.
 */
import { useEffect, useRef, useState, type CSSProperties } from 'react';
import { PagesHost, pagesUrl, type PagesOptions } from './pages';

export interface MadDashPagesProps extends PagesOptions {
  /**
   * Origin (or origin + path prefix) of the server, e.g. `https://dash.example.com`.
   */
  baseUrl: string;
  /**
   * Asks YOUR server who the person is, and answers with what it signed. The secret of the
   * signature never comes to the browser. It is called again each time that the session is
   * about to end, for each answer works once.
   */
  signIn: PagesOptions['signIn'];
  /** What opens first, and again when it changes. Without it, the list. */
  dashboard?: string;
  /** Only the mode: the colors are the ones of the brand. */
  theme?: PagesOptions['theme'];
  /** `'en'`, `'pt-BR'`… Without it, the language that the person chose. */
  locale?: string;
  /** In pixels. What does not fit scrolls inside. */
  height?: number;
  className?: string;
  style?: CSSProperties;
  /** Accessible name for the iframe. */
  iframeTitle?: string;
}

export function MadDashPages({
  height = 720,
  className,
  style,
  iframeTitle = 'mad-dash',
  ...options
}: MadDashPagesProps) {
  const frame = useRef<HTMLIFrameElement | null>(null);
  const host = useRef<PagesHost | null>(null);
  // Only once somebody listens, or the first message of the iframe could be missed.
  const [src, setSrc] = useState<string | undefined>(undefined);
  const latest = useRef(options);
  latest.current = options;

  useEffect(() => {
    const own = new PagesHost(() => frame.current, latest.current);
    host.current = own;
    own.connect();
    return () => {
      own.disconnect();
      host.current = null;
    };
  }, []);

  useEffect(() => setSrc(pagesUrl(options.baseUrl)), [options.baseUrl]);

  // After each render: it sends only what is different.
  useEffect(() => host.current?.update(latest.current));

  return (
    <iframe
      ref={frame}
      src={src}
      title={iframeTitle}
      className={className}
      sandbox="allow-scripts allow-same-origin allow-popups allow-forms allow-downloads"
      style={{ display: 'block', width: '100%', border: 0, height, ...style }}
    />
  );
}
