/**
 * The page's side of the pages of the product, for a person that the page says who is.
 *
 * The iframe opens `{baseUrl}/inside.html` and asks who is there. The server of the page signs
 * it, the iframe gives that word in exchange for a session of its own, and asks again before the
 * session ends. Nobody else ever has that session, not even this page.
 */
import { FrameHost, frameUrl, type FrameOptions } from './frame';
import type { InboundMessage, MadDashTheme } from './protocol';

/** Asks the server of the page to say who the person is. It is asked for a new one each time. */
export type MadDashSignIn = () => Promise<string | { jwt: string }> | string | { jwt: string };

export interface PagesOptions extends FrameOptions {
  signIn: MadDashSignIn;
  dashboard?: string;
  theme?: MadDashTheme;
  locale?: string;
  /** The person is in. */
  onLoad?: () => void;
}

export const pagesUrl = (baseUrl: string): string => frameUrl(baseUrl, 'inside.html');

export class PagesHost extends FrameHost<PagesOptions> {
  private asked = 0;

  update(options: PagesOptions): void {
    const before = this.options;
    this.options = options;
    if (before.baseUrl !== options.baseUrl) this.again();
    if (!this.isReady) return;
    if (before.dashboard !== options.dashboard) void this.enter();
    else if (options.theme && options.theme.mode !== before.theme?.mode) {
      this.post({ type: 'host:theme', theme: options.theme });
    }
  }

  protected override forget(): void {
    super.forget();
    this.asked += 1;
  }

  private async enter(): Promise<void> {
    const asked = ++this.asked;
    try {
      const made = await this.options.signIn();
      if (asked !== this.asked) return;
      const jwt = typeof made === 'string' ? made : made?.jwt;
      if (!jwt) throw new Error('signIn answered nothing');
      const { dashboard, theme, locale } = this.options;
      this.post({
        type: 'host:enter',
        jwt,
        ...(dashboard ? { dashboard } : {}),
        ...(theme ? { theme } : {}),
        ...(locale ? { locale } : {}),
      });
    } catch (error) {
      if (asked !== this.asked) return;
      this.report('sdk.sign_in_failed', error instanceof Error ? error.message : 'signIn failed');
    }
  }

  protected hear(message: InboundMessage): void {
    switch (message.type) {
      case 'embed:ready':
      case 'embed:renew':
        void this.enter();
        break;
      case 'embed:loaded':
        this.options.onLoad?.();
        break;
      case 'embed:error':
        this.report(message.code, message.message);
        break;
    }
  }
}
