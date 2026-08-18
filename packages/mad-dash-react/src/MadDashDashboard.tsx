/**
 * <MadDashDashboard /> — the host side of the mad-dash embed handshake.
 *
 * Sequence (mirrors `frontend/public/embed-demo.html`, which is the product's
 * living fixture for this exact protocol):
 *
 *   1. mount an iframe at `{baseUrl}/embed.html` — NO credentials, no
 *      dashboard id, nothing sensitive in the URL, ever;
 *   2. the iframe boots and broadcasts `embed:ready`;
 *   3. this component answers `host:init` with `{session, theme, locale}`,
 *      pinned to the embed origin (never `'*'`);
 *   4. `host:theme` re-themes live, `host:token` rotates the credential.
 *
 * postMessage is locked in BOTH directions: inbound events must come from the
 * embed origin AND from this component's own iframe `contentWindow`; outbound
 * messages always carry an explicit `targetOrigin`.
 */
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
} from 'react';
import {
  PROTOCOL_VERSION,
  TOKEN_EXPIRED_CODE,
  parseInbound,
  type MadDashTheme,
  type OutboundInput,
  type OutboundMessage,
} from './protocol';
import {
  normalizeToken,
  refreshDelayMs,
  type MadDashTokenProvider,
  type MadDashTokenResult,
} from './token';

export interface MadDashError {
  code: string;
  message: string;
}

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
  /** UI language for the embed, e.g. `'en'` or `'pt-BR'`. Init-time only. */
  locale?: string;
  /**
   * Embed API base. Defaults to `{baseUrl}/api/embed/v1`, which is correct
   * whenever the API and the embed share an origin.
   */
  apiBase?: string;
  /** Fired once the iframe has booted and the handshake has been answered. */
  onReady?: () => void;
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

/** Extract the origin of a URL, or null when it is not parseable. */
function originOf(url: string): string | null {
  try {
    return new URL(url).origin;
  } catch {
    return null;
  }
}

/** `{baseUrl}/embed.html`, tolerating a trailing slash on baseUrl. */
function embedUrl(baseUrl: string): string {
  return `${baseUrl.replace(/\/+$/, '')}/embed.html`;
}

/** Default embed API base — same origin+prefix as the embed itself. */
function defaultApiBase(baseUrl: string): string {
  return `${baseUrl.replace(/\/+$/, '')}/api/embed/v1`;
}

/** Order-independent identity for the params object, for change detection. */
function paramsKey(params: Record<string, string> | undefined): string {
  if (!params) return '';
  return JSON.stringify(
    Object.keys(params)
      .sort()
      .map((k) => [k, params[k]]),
  );
}

export function MadDashDashboard({
  baseUrl,
  dashboard,
  token,
  params,
  theme,
  locale,
  apiBase,
  onReady,
  onError,
  onFilterChange,
  onNavigate,
  autoResize = true,
  minHeight = 480,
  className,
  style,
  iframeTitle = 'mad-dash dashboard',
  sandbox = 'allow-scripts allow-same-origin allow-popups allow-forms allow-downloads',
}: MadDashDashboardProps) {
  const iframeRef = useRef<HTMLIFrameElement | null>(null);
  const [height, setHeight] = useState<number | null>(null);

  const embedOrigin = useMemo(() => originOf(baseUrl), [baseUrl]);
  const src = useMemo(() => embedUrl(baseUrl), [baseUrl]);
  const resolvedApiBase = apiBase ?? defaultApiBase(baseUrl);
  const key = paramsKey(params);

  // Latest-value refs: the message listener is bound once per embed origin and
  // must never capture a stale closure, and re-binding it would risk missing
  // the one-shot `embed:ready` broadcast.
  const latest = useRef({
    token,
    dashboard,
    params,
    theme,
    locale,
    apiBase: resolvedApiBase,
    onReady,
    onError,
    onFilterChange,
    onNavigate,
    autoResize,
  });
  latest.current = {
    token,
    dashboard,
    params,
    theme,
    locale,
    apiBase: resolvedApiBase,
    onReady,
    onError,
    onFilterChange,
    onNavigate,
    autoResize,
  };

  const refreshTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  /** True once `embed:ready` has arrived for the CURRENT iframe document. */
  const handshaken = useRef(false);

  const report = useCallback((code: string, message: string) => {
    latest.current.onError?.({ code, message });
  }, []);

  /** Outbound: always origin-pinned, never `'*'`. */
  const post = useCallback(
    (msg: OutboundInput) => {
      const win = iframeRef.current?.contentWindow;
      if (!win || !embedOrigin) return;
      win.postMessage({ v: PROTOCOL_VERSION, ...msg } as OutboundMessage, embedOrigin);
    },
    [embedOrigin],
  );

  /** Run the token prop/provider and normalize the result. */
  const mintToken = useCallback(async () => {
    const provider = latest.current.token;
    const raw: string | MadDashTokenResult =
      typeof provider === 'function'
        ? await provider({
            dashboard: latest.current.dashboard,
            params: latest.current.params,
          })
        : provider;
    if (!raw || (typeof raw !== 'string' && !raw.token)) {
      throw new Error('Token provider returned no token');
    }
    return normalizeToken(raw);
  }, []);

  const clearRefresh = useCallback(() => {
    if (refreshTimer.current !== null) {
      clearTimeout(refreshTimer.current);
      refreshTimer.current = null;
    }
  }, []);

  /**
   * Proactive rotation at 80% of the lifetime. A static string token cannot be
   * rotated, so scheduling is skipped for it — the embed will surface
   * `token.expired` when it lapses.
   */
  const scheduleRefresh = useCallback(
    (ttl: number) => {
      clearRefresh();
      if (typeof latest.current.token !== 'function') return;
      refreshTimer.current = setTimeout(() => {
        void (async () => {
          try {
            const next = await mintToken();
            post({ type: 'host:token', token: next.token, ttl: next.ttl });
            scheduleRefresh(next.ttl);
          } catch (e) {
            report('sdk.token_refresh_failed', e instanceof Error ? e.message : 'Token refresh failed');
          }
        })();
      }, refreshDelayMs(ttl));
    },
    [clearRefresh, mintToken, post, report],
  );

  /**
   * Send `host:init` — the one message that (re)binds session + theme + locale
   * and makes the embed load the dashboard. Also used as the "soft reload"
   * when `dashboard` or `params` change, since the embed's init handler
   * re-runs the full load.
   */
  const sendInit = useCallback(async () => {
    try {
      const { token: value, ttl } = await mintToken();
      post({
        type: 'host:init',
        session: {
          apiBase: latest.current.apiBase,
          dashboardUlid: latest.current.dashboard,
          token: value,
          ttl,
        },
        ...(latest.current.theme ? { theme: latest.current.theme } : {}),
        ...(latest.current.locale ? { locale: latest.current.locale } : {}),
      });
      scheduleRefresh(ttl);
      return true;
    } catch (e) {
      report('sdk.token_failed', e instanceof Error ? e.message : 'Failed to obtain an embed token');
      return false;
    }
  }, [mintToken, post, report, scheduleRefresh]);

  /** Rotate the credential in place, without reloading the dashboard. */
  const sendToken = useCallback(async () => {
    try {
      const { token: value, ttl } = await mintToken();
      post({ type: 'host:token', token: value, ttl });
      scheduleRefresh(ttl);
    } catch (e) {
      report('sdk.token_refresh_failed', e instanceof Error ? e.message : 'Token refresh failed');
    }
  }, [mintToken, post, report, scheduleRefresh]);

  // ── Inbound bridge ────────────────────────────────────────
  useEffect(() => {
    if (!embedOrigin) {
      report('sdk.invalid_base_url', `baseUrl is not a valid absolute URL: ${baseUrl}`);
      return;
    }

    function onMessage(event: MessageEvent) {
      // Origin lock + source lock: only the embed origin, only OUR iframe.
      if (event.origin !== embedOrigin) return;
      const win = iframeRef.current?.contentWindow;
      if (!win || event.source !== win) return;

      const msg = parseInbound(event.data);
      if (!msg) return;

      switch (msg.type) {
        case 'embed:ready': {
          handshaken.current = true;
          void sendInit().then((ok) => {
            if (ok) latest.current.onReady?.();
          });
          break;
        }
        case 'embed:resize': {
          if (!latest.current.autoResize) return;
          if (typeof msg.height === 'number' && Number.isFinite(msg.height)) {
            setHeight(msg.height);
          }
          break;
        }
        case 'embed:error': {
          report(msg.code, msg.message);
          // The embed emits this code on a 401. It is the authoritative
          // "your credential died" signal — recover immediately rather than
          // waiting for the next scheduled rotation.
          if (msg.code === TOKEN_EXPIRED_CODE && typeof latest.current.token === 'function') {
            void sendToken();
          }
          break;
        }
        case 'embed:filter': {
          latest.current.onFilterChange?.(msg.filters);
          break;
        }
        case 'embed:navigate': {
          latest.current.onNavigate?.(msg.target);
          break;
        }
      }
    }

    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [baseUrl, embedOrigin, report, sendInit, sendToken]);

  // A new document is loading (src changed): the previous handshake is void.
  useEffect(() => {
    handshaken.current = false;
    setHeight(null);
    return clearRefresh;
  }, [src, clearRefresh]);

  // Re-init when the dashboard or the locked params change. Params only take
  // effect through a freshly minted token, so this deliberately re-runs the
  // provider and replays `host:init` (which reloads the dashboard in-place).
  const firstInitSync = useRef(true);
  useEffect(() => {
    if (firstInitSync.current) {
      firstInitSync.current = false;
      return;
    }
    if (!handshaken.current) return;
    void sendInit();
  }, [dashboard, key, sendInit]);

  // Live re-theme. Skipped before the handshake — `host:init` already carries
  // the theme, so an early send would be a no-op against a booting iframe.
  //
  // Keyed on the theme's VALUE, never its identity: hosts pass an inline
  // object literal, which is a fresh reference on every render and would
  // otherwise spam host:theme continuously.
  const themeKey = theme ? `${theme.mode ?? ''}|${theme.accent ?? ''}` : '';
  const firstThemeSync = useRef(true);
  useEffect(() => {
    if (firstThemeSync.current) {
      firstThemeSync.current = false;
      return;
    }
    const current = latest.current.theme;
    if (!handshaken.current || !current) return;
    post({ type: 'host:theme', theme: current });
  }, [themeKey, post]);

  // Rotate immediately if the caller swaps in a different static token.
  const firstTokenSync = useRef(true);
  useEffect(() => {
    if (firstTokenSync.current) {
      firstTokenSync.current = false;
      return;
    }
    if (!handshaken.current || typeof token !== 'string') return;
    void sendToken();
  }, [token, sendToken]);

  useEffect(() => clearRefresh, [clearRefresh]);

  return (
    <iframe
      ref={iframeRef}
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
