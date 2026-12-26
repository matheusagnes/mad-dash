/**
 * <MadDashDashboard /> — a dashboard, or one card, of mad-dash in an iframe. EmbedHost does the
 * talking.
 */
import { useContext, useEffect, useRef, useState, type CSSProperties } from 'react';
import { EmbedHost, embedUrl, type HostOptions, type MadDashError } from './host';
import type { MadDashClick, MadDashFilters, MadDashHooks, MadDashTheme } from './protocol';
import { standIn } from './stand-in';
import type { MadDashTokenProvider } from './token';

export type { MadDashError };

export interface MadDashDashboardProps {
  /**
   * Origin (or origin + path prefix) serving the embed, e.g.
   * `https://dash.example.com`. `embed.html` is appended to it. Its origin is
   * also the postMessage allowlist for this component.
   */
  baseUrl: string;
  /** ULID of the dashboard to render. Delivered via `host:init`, not the URL. */
  dashboard: string;
  /**
   * A minted embed JWT, or a provider called whenever a token is needed
   * (initial handshake, scheduled refresh, expiry recovery, params change).
   *
   * ALWAYS mint tokens on your server. A provider is the recommended form —
   * a bare string cannot be rotated once its ttl runs out.
   */
  token: string | MadDashTokenProvider;
  /**
   * Locked parameters for this viewer (row-level security). These are minted
   * INTO the token server-side, so changing them re-runs the token provider
   * and re-initializes the embed; they are never pushed as a bare message,
   * because a browser-settable "locked" param would not be locked at all.
   */
  params?: Record<string, string>;
  /** Pushed on init and re-pushed via `host:theme` whenever it changes. */
  theme?: MadDashTheme;
  /**
   * Values for the filters, by their keys, changed without loading the iframe again. Null, or
   * leaving a key out, goes back to what was published. The token has to allow each one: a
   * locked filter is refused, with `onError` and the code `filter.refused`.
   */
  filters?: MadDashFilters;
  /**
   * What your page does in place of the iframe: hear the clicks, open the links, and what a card
   * without rows shows. The token has to be made with `can: ['hooks']`.
   */
  hooks?: MadDashHooks;
  /** Fired when somebody clicks on a point, with `hooks.clicks`. */
  onClick?: (point: MadDashClick) => void;
  /** UI language for the embed, e.g. `'en'` or `'pt-BR'`. Init-time only. */
  locale?: string;
  /** Fired once the iframe has booted and the handshake has been answered. */
  onReady?: () => void;
  /** Fired each time that the dashboard, or the card, gets to the screen. */
  onLoad?: (loaded: { name: string }) => void;
  /** Fired for `embed:error` and for SDK-side failures (`sdk.*` codes). */
  onError?: (error: MadDashError) => void;
  /** Fired on `embed:filter` — the filters currently applied inside the embed. */
  onFilterChange?: (filters: Record<string, unknown>) => void;
  /**
   * Fired on `embed:navigate`. Cross-dashboard drill-down is delegated to the
   * host: mint a token for the target and swap the `dashboard` prop if you
   * agree with the jump.
   */
  onNavigate?: (target: {
    dashboard?: string;
    url?: string;
    params?: Record<string, unknown>;
  }) => void;
  /** Follow `embed:resize` and size the iframe to its content. Default `true`. */
  autoResize?: boolean;
  /** Height before the first `embed:resize` (and the floor afterwards). */
  minHeight?: number;
  className?: string;
  style?: CSSProperties;
  /** Accessible name for the iframe. */
  iframeTitle?: string;
  /** `sandbox` attribute. Default allows scripts + same-origin XHR to the API. */
  sandbox?: string;
}

export function MadDashDashboard(props: MadDashDashboardProps) {
  // Only the tests of a page have one.
  const StandIn = useContext(standIn());
  return StandIn ? <StandIn {...props} /> : <Frame {...props} />;
}

function Frame({
  autoResize = true,
  minHeight = 480,
  className,
  style,
  iframeTitle = 'mad-dash dashboard',
  sandbox = 'allow-scripts allow-same-origin allow-popups allow-forms allow-downloads',
  ...given
}: MadDashDashboardProps) {
  const frame = useRef<HTMLIFrameElement | null>(null);
  const host = useRef<EmbedHost | null>(null);
  const [height, setHeight] = useState<number | null>(null);
  // Only once somebody listens, or a page that came ready from the server would miss the first
  // message of the iframe.
  const [src, setSrc] = useState<string | undefined>(undefined);
  const options: HostOptions = { ...given, onHeight: setHeight };
  const latest = useRef(options);
  latest.current = options;

  useEffect(() => {
    const own = new EmbedHost(() => frame.current, latest.current);
    host.current = own;
    own.connect();
    return () => {
      own.disconnect();
      host.current = null;
    };
  }, []);

  useEffect(() => {
    setHeight(null);
    setSrc(embedUrl(given.baseUrl));
  }, [given.baseUrl]);

  // After each render: it sends only what is different.
  useEffect(() => host.current?.update(latest.current));

  return (
    <iframe
      ref={frame}
      src={src}
      title={iframeTitle}
      className={className}
      sandbox={sandbox}
      style={{
        display: 'block',
        width: '100%',
        border: 0,
        height: autoResize && height !== null ? Math.max(height, minHeight) : minHeight,
        ...style,
      }}
    />
  );
}
