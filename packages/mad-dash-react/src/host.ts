/**
 * The page's side of the handshake with the iframe, without React: the component of this package
 * and the `<mad-dash>` element of the server both use it.
 *
 *   1. the iframe opens `{baseUrl}/embed.html`. Its address says which site shows it, and nothing
 *      about what it shows or the token;
 *   2. it answers `embed:ready`, and gets `host:init` with the token;
 *   3. `host:theme`, `host:filters` and `host:token` change it without loading it again.
 *
 * Only our own iframe is heard, from its own origin, and every message names that origin.
 */
import {
  TOKEN_EXPIRED_CODE,
  type InboundMessage,
  type MadDashClick,
  type MadDashFilters,
  type MadDashHooks,
  type MadDashTheme,
} from './protocol';
import { addressOf, FrameHost, frameUrl, type FrameOptions, type MadDashError } from './frame';
import {
  normalizeToken,
  refreshDelayMs,
  type MadDashTimelineTokenProvider,
  type MadDashTokenProvider,
  type MadDashTokenResult,
} from './token';

export type { MadDashError };

interface OfDashboard {
  dashboard: string;
  timeline?: undefined;
  token: string | MadDashTokenProvider;
  params?: Record<string, string>;
}

interface OfTimeline {
  timeline: string;
  dashboard?: undefined;
  token: string | MadDashTimelineTokenProvider;
  params?: undefined;
}

interface Common extends FrameOptions {
  theme?: MadDashTheme;
  locale?: string;
  filters?: MadDashFilters;
  hooks?: MadDashHooks;
  onReady?: () => void;
  onLoad?: (loaded: { name: string }) => void;
  onFilterChange?: (filters: Record<string, unknown>) => void;
  onNavigate?: (target: {
    dashboard?: string;
    url?: string;
    params?: Record<string, unknown>;
  }) => void;
  onClick?: (point: MadDashClick) => void;
}

export type EmbedOptions = Common & (OfDashboard | OfTimeline);
export type HostOptions = EmbedOptions & { onHeight?: (height: number) => void };

/** The token that the page gives, or the one that its provider makes for what is shown. */
export function askToken(
  options: EmbedOptions,
): Promise<string | MadDashTokenResult> | string | MadDashTokenResult {
  if (options.timeline !== undefined) {
    const { token, timeline } = options;
    return typeof token === 'function' ? token({ timeline }) : token;
  }
  const { token, dashboard, params } = options;
  return typeof token === 'function' ? token({ dashboard, params }) : token;
}

/** A token that was just made and is refused again would go round without a pause. */
const RECOVERY_MS = 5_000;

export const embedUrl = (baseUrl: string): string => frameUrl(baseUrl, 'embed.html');

/** What an object says, whatever the order of its keys. */
function textOf(value: object | undefined): string {
  if (!value) return '';
  return JSON.stringify(Object.entries(value).sort(([a], [b]) => (a < b ? -1 : 1)));
}

export class EmbedHost extends FrameHost<HostOptions> {
  private asked = 0;
  private recoveredAt = -Infinity;
  private refresh: ReturnType<typeof setTimeout> | undefined;

  /** Takes the new options, and sends what changed in them. */
  update(options: HostOptions): void {
    const before = this.options;
    this.options = options;
    if (before.baseUrl !== options.baseUrl) {
      this.again();
      return;
    }
    if (!this.isReady) return;
    if (
      before.dashboard !== options.dashboard ||
      before.timeline !== options.timeline ||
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

  protected override forget(): void {
    super.forget();
    this.asked += 1;
    clearTimeout(this.refresh);
  }

  /** Asks for a token, and gives it to use unless something newer was asked for since. */
  private async mint(code: string, use: (token: string, ttl: number) => void): Promise<boolean> {
    const asked = ++this.asked;
    clearTimeout(this.refresh);
    const isMadeHere = typeof this.options.token === 'function';
    try {
      const made = await askToken(this.options);
      if (asked !== this.asked) return false;
      if (!made || (typeof made !== 'string' && !made.token)) {
        throw new Error('Token provider returned no token');
      }
      const { token, ttl } = normalizeToken(made);
      use(token, ttl);
      // A token that was given as it is cannot be made again.
      if (isMadeHere) {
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
      const { baseUrl, dashboard, timeline, theme, locale, filters, hooks } = this.options;
      this.post({
        type: 'host:init',
        session: {
          // Its page may only talk to its own server.
          apiBase: addressOf(baseUrl, 'api/embed/v1'),
          ...(timeline === undefined ? { dashboardUlid: dashboard } : { timelineUlid: timeline }),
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

  protected hear(message: InboundMessage): void {
    switch (message.type) {
      case 'embed:ready':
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
  }
}
