/**
 * The page's side of the handshake with the iframe, without React: the component of this package
 * and the `<mad-dash>` element of the server both use it.
 *
 *   1. the iframe opens `{baseUrl}/embed.html`. Its address says which site shows it, and nothing
 *      about the dashboard or the token;
 *   2. it answers `embed:ready`, and gets `host:init` with the token;
 *   3. `host:theme`, `host:filters` and `host:token` change it without loading it again.
 *
 * Only our own iframe is heard, from its own origin, and every message names that origin.
 */
import {
  PROTOCOL_VERSION,
  TOKEN_EXPIRED_CODE,
  parseInbound,
  type MadDashClick,
  type MadDashFilters,
  type MadDashHooks,
  type MadDashTheme,
  type OutboundInput,
  type OutboundMessage,
} from './protocol';
import { normalizeToken, refreshDelayMs, type MadDashTokenProvider } from './token';

export interface MadDashError {
  code: string;
  message: string;
}

export interface HostOptions {
  baseUrl: string;
  dashboard: string;
  token: string | MadDashTokenProvider;
  params?: Record<string, string>;
  theme?: MadDashTheme;
  locale?: string;
  filters?: MadDashFilters;
  hooks?: MadDashHooks;
  onReady?: () => void;
  onLoad?: (loaded: { name: string }) => void;
  onError?: (error: MadDashError) => void;
  onFilterChange?: (filters: Record<string, unknown>) => void;
  onNavigate?: (target: {
    dashboard?: string;
    url?: string;
    params?: Record<string, unknown>;
  }) => void;
  onClick?: (point: MadDashClick) => void;
  onHeight?: (height: number) => void;
}

/** How long the iframe may take to say that it is there. */
export const ANSWER_MS = 20_000;
/** A token that was just made and is refused again would go round without a pause. */
const RECOVERY_MS = 5_000;

const trimmed = (baseUrl: string): string => baseUrl.replace(/\/+$/, '');

function originOf(url: string): string | null {
  try {
    return new URL(url).origin;
  } catch {
    return null;
  }
}

/** The address of the iframe. The server lets only the sites that it knows show it. */
export function embedUrl(baseUrl: string): string {
  return `${trimmed(baseUrl)}/embed.html?host=${encodeURIComponent(window.location.origin)}`;
}

/** What an object says, whatever the order of its keys. */
function textOf(value: object | undefined): string {
  if (!value) return '';
  return JSON.stringify(Object.entries(value).sort(([a], [b]) => (a < b ? -1 : 1)));
}

export class EmbedHost {
  private options: HostOptions;
  private readonly frame: () => HTMLIFrameElement | null;
  private isConnected = false;
  private isReady = false;
  private asked = 0;
  private recoveredAt = -Infinity;
  private refresh: ReturnType<typeof setTimeout> | undefined;
  private answer: ReturnType<typeof setTimeout> | undefined;

  constructor(frame: () => HTMLIFrameElement | null, options: HostOptions) {
    this.frame = frame;
    this.options = options;
  }

  /** Starts listening. Call it before the iframe has an address. */
  connect(): void {
    if (this.isConnected) return;
    this.isConnected = true;
    window.addEventListener('message', this.onMessage);
    this.await();
  }

  disconnect(): void {
    this.isConnected = false;
    window.removeEventListener('message', this.onMessage);
    this.forget();
  }

  /** Takes the new options, and sends what changed in them. */
  update(options: HostOptions): void {
    const before = this.options;
    this.options = options;
    if (before.baseUrl !== options.baseUrl) {
      if (this.isConnected) this.await();
      return;
    }
    if (!this.isReady) return;
    if (
      before.dashboard !== options.dashboard ||
      textOf(before.params) !== textOf(options.params)
    ) {
      void this.init();
      return;
    }
    if (options.theme && textOf(before.theme) !== textOf(options.theme)) {
      this.post({ type: 'host:theme', theme: options.theme });
    }
    if (textOf(before.hooks) !== textOf(options.hooks)) {
      this.post({ type: 'host:hooks', hooks: options.hooks ?? {} });
    }
    if (textOf(before.filters) !== textOf(options.filters)) {
      // One that is no longer said goes back to what was published.
      const gone = Object.keys(before.filters ?? {}).map((key) => [key, null]);
      this.post({
        type: 'host:filters',
        filters: {
          ...(Object.fromEntries(gone) as MadDashFilters),
          ...options.filters,
        },
      });
    }
    if (typeof options.token === 'string' && before.token !== options.token) void this.rotate();
  }

  private forget(): void {
    this.isReady = false;
    this.asked += 1;
    clearTimeout(this.refresh);
    clearTimeout(this.answer);
  }

  private await(): void {
    this.forget();
    if (!originOf(this.options.baseUrl)) {
      this.report(
        'sdk.invalid_base_url',
        `baseUrl is not an absolute URL: ${this.options.baseUrl}`,
      );
      return;
    }
    this.answer = setTimeout(
      () =>
        this.report(
          'sdk.no_answer',
          'The embed did not answer. Check baseUrl, and that the dashboard allows this site.',
        ),
      ANSWER_MS,
    );
  }

  private report(code: string, message: string): void {
    this.options.onError?.({ code, message });
  }

  private post(message: OutboundInput): void {
    const origin = originOf(this.options.baseUrl);
    if (!origin) return;
    this.frame()?.contentWindow?.postMessage(
      { v: PROTOCOL_VERSION, ...message } as OutboundMessage,
      origin,
    );
  }

  /** Asks for a token, and gives it to use unless something newer was asked for since. */
  private async mint(code: string, use: (token: string, ttl: number) => void): Promise<boolean> {
    const asked = ++this.asked;
    clearTimeout(this.refresh);
    const { token: provider, dashboard, params } = this.options;
    try {
      const made =
        typeof provider === 'function' ? await provider({ dashboard, params }) : provider;
      if (asked !== this.asked) return false;
      if (!made || (typeof made !== 'string' && !made.token)) {
        throw new Error('Token provider returned no token');
      }
      const { token, ttl } = normalizeToken(made);
      use(token, ttl);
      // A token that was given as it is cannot be made again.
      if (typeof provider === 'function') {
        this.refresh = setTimeout(() => void this.rotate(), refreshDelayMs(ttl));
      }
      return true;
    } catch (error) {
      if (asked === this.asked) {
        this.report(
          code,
          error instanceof Error ? error.message : 'Failed to obtain an embed token',
        );
      }
      return false;
    }
  }

  private init(): Promise<boolean> {
    return this.mint('sdk.token_failed', (token, ttl) => {
      const { baseUrl, dashboard, theme, locale, filters, hooks } = this.options;
      this.post({
        type: 'host:init',
        session: {
          // Its page may only talk to its own server.
          apiBase: `${trimmed(baseUrl)}/api/embed/v1`,
          dashboardUlid: dashboard,
          token,
          ttl,
        },
        ...(theme ? { theme } : {}),
        ...(locale ? { locale } : {}),
        ...(filters ? { filters } : {}),
        ...(hooks ? { hooks } : {}),
      });
    });
  }

  private rotate(): Promise<boolean> {
    return this.mint('sdk.token_refresh_failed', (token, ttl) =>
      this.post({ type: 'host:token', token, ttl }),
    );
  }

  private readonly onMessage = (event: MessageEvent): void => {
    const own = this.frame()?.contentWindow;
    if (!own || event.source !== own || event.origin !== originOf(this.options.baseUrl)) return;
    const message = parseInbound(event.data);
    if (!message) return;

    switch (message.type) {
      case 'embed:ready':
        clearTimeout(this.answer);
        this.isReady = true;
        void this.init().then((isSent) => {
          if (isSent) this.options.onReady?.();
        });
        break;
      case 'embed:loaded':
        this.options.onLoad?.({ name: message.name });
        break;
      case 'embed:resize':
        if (Number.isFinite(message.height)) this.options.onHeight?.(message.height);
        break;
      case 'embed:error':
        this.report(message.code, message.message);
        if (
          message.code === TOKEN_EXPIRED_CODE &&
          typeof this.options.token === 'function' &&
          Date.now() - this.recoveredAt > RECOVERY_MS
        ) {
          this.recoveredAt = Date.now();
          void this.rotate();
        }
        break;
      case 'embed:filter':
        this.options.onFilterChange?.(message.filters);
        break;
      case 'embed:navigate':
        this.options.onNavigate?.(message.target);
        break;
      case 'embed:click': {
        const { card, label, values, metric } = message;
        this.options.onClick?.({
          card,
          label,
          values,
          ...(metric ? { metric } : {}),
        });
        break;
      }
    }
  };
}
