import createFetchClient, { type Client } from 'openapi-fetch';
import type { components, paths } from './schema';

export type { components, paths };
export type MadDashClient = Client<paths>;

export interface Options {
  /** Where mad-dash is, such as https://analytics.example.com. */
  url: string;
  /** An API key, which begins with mdkey_. Never send it to a browser. */
  key: string;
  /** To use another fetch, such as one with a proxy. */
  fetch?: (request: Request) => Promise<Response>;
}

/** An answer that says no, with the code that the documentation lists. */
export class MadDashError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details: unknown,
  ) {
    super(message);
    this.name = 'MadDashError';
  }
}

/** A client whose calls throw MadDashError when the answer is an error. */
export function createClient({ url, key, fetch }: Options): MadDashClient {
  const client = createFetchClient<paths>({
    baseUrl: url.replace(/\/+$/, ''),
    headers: { Authorization: `Bearer ${key}`, Accept: 'application/json' },
    ...(fetch === undefined ? {} : { fetch }),
  });
  client.use({
    async onResponse({ response }) {
      if (response.ok) return;
      const body = await response.clone().json().catch(() => null);
      const error = (body as { error?: { code?: string; message?: string; details?: unknown } } | null)
        ?.error;
      throw new MadDashError(
        response.status,
        error?.code ?? 'http.error',
        error?.message ?? `HTTP ${response.status}`,
        error?.details,
      );
    },
  });
  return client;
}
