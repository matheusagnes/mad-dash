/** The commands that the server counts, by the header X-MD-Command. */
export type Command =
  | 'api'
  | 'dashboards'
  | 'export'
  | 'import'
  | 'login'
  | 'plan'
  | 'propose'
  | 'pull'
  | 'report';

export interface Access {
  url: string;
  key: string;
}

/** Something to tell the person, without a stack. */
export class Problem extends Error {}

/** An answer that says no. */
export class Refused extends Problem {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details: unknown,
  ) {
    super(message);
  }
}

export class Api {
  constructor(
    private readonly access: Access,
    private readonly command: Command,
  ) {}

  async raw(method: string, path: string, body?: unknown): Promise<Response> {
    let response: Response;
    try {
      response = await fetch(`${this.access.url}/api/v1${path}`, {
        method,
        // The key is for this server, and not for another one that it points to.
        redirect: 'error',
        headers: {
          Authorization: `Bearer ${this.access.key}`,
          Accept: 'application/json',
          'X-MD-Command': this.command,
          ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
        },
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      });
    } catch (error) {
      const cause = (error as { cause?: { message?: string } }).cause?.message;
      throw new Problem(`${this.access.url} did not answer${cause === undefined ? '' : `: ${cause}`}.`);
    }
    if (response.ok) return response;
    const answer = (await response.json().catch(() => null)) as {
      error?: { code?: string; message?: string; details?: unknown };
    } | null;
    throw new Refused(
      response.status,
      answer?.error?.code ?? 'http.error',
      answer?.error?.message ?? `HTTP ${response.status}`,
      answer?.error?.details,
    );
  }

  async ask<T>(method: string, path: string, body?: unknown): Promise<T> {
    const response = await this.raw(method, path, body);
    if (response.status === 204) return undefined as T;
    const answer = (await response.json().catch(() => null)) as { data?: T } | null;
    if (answer === null) throw new Problem(`${this.access.url} is not a mad-dash server.`);
    return answer.data as T;
  }
}
