/** What the two kinds of iframe have in common: who is heard, and where a message goes. */
import {
  PROTOCOL_VERSION,
  parseInbound,
  type InboundMessage,
  type OutboundInput,
  type OutboundMessage,
} from './protocol';

export interface MadDashError {
  code: string;
  message: string;
}

export interface FrameOptions {
  baseUrl: string;
  onError?: (error: MadDashError) => void;
}

/** How long the iframe may take to say that it is there. */
export const ANSWER_MS = 20_000;

const trimmed = (baseUrl: string): string => baseUrl.replace(/\/+$/, '');

function originOf(url: string): string | null {
  try {
    return new URL(url).origin;
  } catch {
    return null;
  }
}

/** An address of the server that shows pages. */
export const addressOf = (baseUrl: string, path: string): string => `${trimmed(baseUrl)}/${path}`;

/** The address of an iframe. The server lets only the sites that it knows show it. */
export const frameUrl = (baseUrl: string, page: string): string =>
  addressOf(baseUrl, `${page}?host=${encodeURIComponent(window.location.origin)}`);

export abstract class FrameHost<O extends FrameOptions> {
  protected options: O;
  protected isReady = false;
  private readonly frame: () => HTMLIFrameElement | null;
  private isConnected = false;
  private answer: ReturnType<typeof setTimeout> | undefined;

  constructor(frame: () => HTMLIFrameElement | null, options: O) {
    this.frame = frame;
    this.options = options;
  }

  protected abstract hear(message: InboundMessage): void;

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

  /** The iframe has another address now. */
  protected again(): void {
    if (this.isConnected) this.await();
  }

  protected forget(): void {
    this.isReady = false;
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

  protected report(code: string, message: string): void {
    this.options.onError?.({ code, message });
  }

  protected post(message: OutboundInput): void {
    const origin = originOf(this.options.baseUrl);
    if (!origin) return;
    this.frame()?.contentWindow?.postMessage(
      { v: PROTOCOL_VERSION, ...message } as OutboundMessage,
      origin,
    );
  }

  private readonly onMessage = (event: MessageEvent): void => {
    const own = this.frame()?.contentWindow;
    if (!own || event.source !== own || event.origin !== originOf(this.options.baseUrl)) return;
    const message = parseInbound(event.data);
    if (!message) return;
    if (message.type === 'embed:ready') {
      clearTimeout(this.answer);
      this.isReady = true;
    }
    this.hear(message);
  };
}
