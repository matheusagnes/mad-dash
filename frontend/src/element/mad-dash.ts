/**
 * `<mad-dash>`: a dashboard, one card or a timeline, in a page of any kind. The server gives this file as
 * /embed.js:
 *
 *   <script src="https://dash.example.com/embed.js" async></script>
 *   <mad-dash dashboard="01J…" token-url="/analytics/token"></mad-dash>
 *   <mad-dash timeline="01J…" token-url="/analytics/token"></mad-dash>
 *
 * `<mad-dash-pages>` is all that one person sees, with folders:
 *
 *   <mad-dash-pages sign-in-url="/analytics/sign-in"></mad-dash-pages>
 *
 * The page's own server answers both addresses, as docs/embedding.md tells.
 */
import { EmbedHost, embedUrl, type HostOptions } from '../../../packages/mad-dash-react/src/host';
import { PagesHost, pagesUrl, type PagesOptions } from '../../../packages/mad-dash-react/src/pages';
import type {
  MadDashFilters,
  MadDashHooks,
  MadDashTheme,
} from '../../../packages/mad-dash-react/src/protocol';
import type {
  MadDashTimelineTokenProvider,
  MadDashTokenProvider,
  MadDashTokenResult,
} from '../../../packages/mad-dash-react/src/token';

const MIN_HEIGHT = 480;

/** Where this file came from, which is where the dashboards are. */
const here = (document.currentScript as HTMLScriptElement | null)?.src ?? window.location.href;

/** What Laravel, and others that copy it, ask of a form of their own site. */
function csrf(address: URL): Record<string, string> {
  const token = document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content;
  return token && address.origin === window.location.origin ? { 'X-CSRF-TOKEN': token } : {};
}

async function ask<T>(url: string, about: object): Promise<T> {
  const address = new URL(url, window.location.href);
  const response = await fetch(address, {
    method: 'POST',
    credentials: 'same-origin',
    headers: {
      Accept: 'application/json',
      'Content-Type': 'application/json',
      ...csrf(address),
    },
    body: JSON.stringify(about),
  });
  if (!response.ok) throw new Error(`${address.pathname} answered ${response.status}`);
  const answer = (await response.json()) as T & { data?: T };
  // The answer of mad-dash as it came, or only what is inside of it.
  return answer.data ?? answer;
}

function sandboxed(): HTMLIFrameElement {
  const iframe = document.createElement('iframe');
  // allow-same-origin is about the iframe and its own server, never this page.
  iframe.setAttribute(
    'sandbox',
    'allow-scripts allow-same-origin allow-popups allow-forms allow-downloads',
  );
  Object.assign(iframe.style, { display: 'block', width: '100%', border: '0' });
  return iframe;
}

const baseOf = (element: HTMLElement): string =>
  element.getAttribute('base-url') ?? here.replace(/\/[^/]*$/, '');

export class MadDashElement extends HTMLElement {
  static observedAttributes = [
    'dashboard',
    'timeline',
    'widget',
    'token',
    'token-url',
    'base-url',
    'mode',
    'accent',
    'locale',
    'filters',
    'hooks',
    'min-height',
    'title',
  ];

  private readonly iframe = sandboxed();
  private host: EmbedHost | null = null;
  private isWaiting = false;
  private height = 0;
  private given: {
    filters?: MadDashFilters;
    hooks?: MadDashHooks;
    token?: string | MadDashTokenProvider;
  } = {};

  constructor() {
    super();
    this.attachShadow({ mode: 'open' }).append(this.iframe);
  }

  /** Values for the filters, as an object. The attribute takes the same as JSON. */
  get filters(): MadDashFilters | undefined {
    return this.given.filters ?? this.written<MadDashFilters>('filters');
  }

  set filters(filters: MadDashFilters | undefined) {
    this.given.filters = filters;
    this.change();
  }

  /** What the page does in place of the iframe, as an object. The attribute takes JSON. */
  get hooks(): MadDashHooks | undefined {
    return this.given.hooks ?? this.written<MadDashHooks>('hooks');
  }

  set hooks(hooks: MadDashHooks | undefined) {
    this.given.hooks = hooks;
    this.change();
  }

  /** A token, or a function that asks for one. token-url does it without a script. */
  get token(): string | MadDashTokenProvider | undefined {
    return this.given.token ?? this.getAttribute('token') ?? undefined;
  }

  set token(token: string | MadDashTokenProvider | undefined) {
    this.given.token = token;
    this.change();
  }

  connectedCallback(): void {
    // What a framework wrote before this file arrived is on the element, over the accessors.
    for (const name of ['filters', 'hooks', 'token'] as const) {
      if (!Object.hasOwn(this, name)) continue;
      const value = this[name];
      delete (this as Partial<Record<typeof name, unknown>>)[name];
      Object.assign(this, { [name]: value });
    }
    if (this.style.display === '') this.style.display = 'block';
    this.host = new EmbedHost(() => this.iframe, this.options());
    this.host.connect();
    this.draw();
  }

  disconnectedCallback(): void {
    this.host?.disconnect();
    this.host = null;
  }

  attributeChangedCallback(): void {
    this.change();
  }

  /** Once for all that changes together. */
  private change(): void {
    if (this.isWaiting) return;
    this.isWaiting = true;
    queueMicrotask(() => {
      this.isWaiting = false;
      if (!this.host) return;
      this.host.update(this.options());
      this.draw();
    });
  }

  private get base(): string {
    return baseOf(this);
  }

  private draw(): void {
    let address: string;
    try {
      address = new URL(embedUrl(this.base)).href;
    } catch {
      return; // EmbedHost says that it is not an address
    }
    if (this.iframe.src !== address) {
      this.height = 0;
      this.iframe.src = address;
    }
    this.iframe.title = this.getAttribute('title') ?? 'mad-dash';
    const least = Number(this.getAttribute('min-height')) || MIN_HEIGHT;
    this.iframe.style.height = `${Math.max(this.height, least)}px`;
  }

  private written<T>(name: string): T | undefined {
    const text = this.getAttribute(name);
    if (!text) return undefined;
    try {
      return JSON.parse(text) as T;
    } catch {
      return undefined;
    }
  }

  private options(): HostOptions {
    const mode = this.getAttribute('mode');
    const accent = this.getAttribute('accent') ?? undefined;
    const url = this.getAttribute('token-url');
    const widget = this.getAttribute('widget') ?? undefined;
    const timeline = this.getAttribute('timeline') || undefined;
    const provider = (about: { dashboard: string } | { timeline: string }) =>
      ask<string | MadDashTokenResult>(
        url ?? '',
        'timeline' in about ? about : { dashboard: about.dashboard, widget },
      );
    const token = this.token ?? (url ? provider : '');
    const theme: MadDashTheme = {};
    if (mode === 'light' || mode === 'dark') theme.mode = mode;
    if (accent) theme.accent = accent;
    return {
      baseUrl: this.base,
      ...(timeline === undefined
        ? {
            dashboard: this.getAttribute('dashboard') ?? '',
            // Another card needs another token.
            params: widget === undefined ? undefined : { widget },
            token,
          }
        : { timeline, token: token as string | MadDashTimelineTokenProvider }),
      theme: Object.keys(theme).length > 0 ? theme : undefined,
      locale: this.getAttribute('locale') ?? undefined,
      filters: this.filters,
      hooks: this.hooks,
      onReady: () => this.tell('ready'),
      onLoad: (loaded) => this.tell('load', loaded),
      onError: (error) => this.tell('error', error),
      onFilterChange: (filters) => this.tell('filterchange', filters),
      onNavigate: (target) => this.tell('navigate', target),
      onClick: (point) => this.tell('pointclick', point),
      onHeight: (height) => {
        this.height = height;
        this.draw();
      },
    };
  }

  private tell(name: string, detail?: unknown): void {
    this.dispatchEvent(new CustomEvent(name, { detail }));
  }
}

/** The pages of the product, for the person that the server of the page says who is. */
export class MadDashPagesElement extends HTMLElement {
  static observedAttributes = ['sign-in-url', 'dashboard', 'base-url', 'mode', 'locale', 'height'];

  private readonly iframe = sandboxed();
  private host: PagesHost | null = null;

  constructor() {
    super();
    this.attachShadow({ mode: 'open' }).append(this.iframe);
  }

  connectedCallback(): void {
    if (this.style.display === '') this.style.display = 'block';
    this.host = new PagesHost(() => this.iframe, this.options());
    this.host.connect();
    this.draw();
  }

  disconnectedCallback(): void {
    this.host?.disconnect();
    this.host = null;
  }

  attributeChangedCallback(): void {
    if (!this.host) return;
    this.host.update(this.options());
    this.draw();
  }

  private options(): PagesOptions {
    const mode = this.getAttribute('mode');
    return {
      baseUrl: baseOf(this),
      signIn: () => ask<string | { jwt: string }>(this.getAttribute('sign-in-url') ?? '', {}),
      dashboard: this.getAttribute('dashboard') ?? undefined,
      theme: mode === 'light' || mode === 'dark' ? { mode } : undefined,
      locale: this.getAttribute('locale') ?? undefined,
      onLoad: () => this.dispatchEvent(new CustomEvent('load')),
      onError: (detail) => this.dispatchEvent(new CustomEvent('error', { detail })),
    };
  }

  private draw(): void {
    let address: string;
    try {
      address = new URL(pagesUrl(baseOf(this))).href;
    } catch {
      return; // PagesHost says that it is not an address
    }
    if (this.iframe.src !== address) this.iframe.src = address;
    this.iframe.title = this.getAttribute('title') ?? 'mad-dash';
    this.iframe.style.height = `${Number(this.getAttribute('height')) || 720}px`;
  }
}

if (!customElements.get('mad-dash')) customElements.define('mad-dash', MadDashElement);
if (!customElements.get('mad-dash-pages')) {
  customElements.define('mad-dash-pages', MadDashPagesElement);
}
