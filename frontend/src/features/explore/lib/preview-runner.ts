/**
 * The thing that makes /explore feel like a spreadsheet instead of a form:
 * a debounced, cancelling, memoizing runner around ONE request at a time.
 *
 * Rules, in the order they matter:
 *  1. An incomplete question (`key === null`) never fires a request — it only
 *     cancels whatever was pending or in flight.
 *  2. Edits are debounced: a burst of keystrokes produces one request.
 *  3. A new key ABORTS the in-flight request (AbortController), so a slow
 *     query for a step the user already changed cannot land on top of a fast
 *     one for the step they are on.
 *  4. A key already answered is served from memory instantly — which is what
 *     makes undo/redo feel free.
 *  5. The previous result stays on screen while the next one loads: the chart
 *     never blanks.
 *
 * Deliberately framework-free (no react, no query client) so the behaviour
 * above is unit-testable with fake timers.
 */

export type RunnerStatus = 'idle' | 'loading' | 'success' | 'error';

export interface RunnerState<T> {
  status: RunnerStatus;
  /** The last successful result — kept across loads and idles. */
  data: T | null;
  /** The key `data` belongs to (null before the first result). */
  key: string | null;
  error: unknown;
}

export type Fetcher<T> = (signal: AbortSignal) => Promise<T>;

export interface RunnerOptions<T> {
  /** Debounce window in ms (0 fires on the next tick). */
  wait?: number;
  /** How many answered keys to keep. */
  cacheSize?: number;
  onChange: (state: RunnerState<T>) => void;
}

export class PreviewRunner<T> {
  private readonly wait: number;

  private readonly cacheSize: number;

  private readonly onChange: (state: RunnerState<T>) => void;

  private readonly cache = new Map<string, T>();

  private timer: ReturnType<typeof setTimeout> | undefined;

  private controller: AbortController | null = null;

  private current: RunnerState<T> = { status: 'idle', data: null, key: null, error: null };

  private disposed = false;

  constructor(options: RunnerOptions<T>) {
    this.wait = options.wait ?? 350;
    this.cacheSize = options.cacheSize ?? 30;
    this.onChange = options.onChange;
  }

  get state(): RunnerState<T> {
    return this.current;
  }

  /**
   * Ask for `key`. Repeated calls with the same key while it is already
   * loading or shown are no-ops, so a re-render never re-queries.
   */
  request(key: string | null, fetcher: Fetcher<T>): void {
    if (this.disposed) return;

    if (key === null) {
      this.cancelPending();
      this.abortInFlight();
      this.emit({ status: 'idle', error: null });
      return;
    }

    // Already showing it, or already fetching it: nothing to do.
    if (key === this.current.key && this.current.status !== 'error') {
      if (this.current.status !== 'loading') this.cancelPending();
      return;
    }

    const cached = this.cache.get(key);
    if (cached !== undefined) {
      this.cancelPending();
      this.abortInFlight();
      this.emit({ status: 'success', data: cached, key, error: null });
      return;
    }

    // A pending edit for another key is stale, and so is anything in flight.
    this.cancelPending();
    this.abortInFlight();
    this.timer = setTimeout(() => {
      this.timer = undefined;
      this.run(key, fetcher);
    }, this.wait);
  }

  /** Drops caches and stops everything (component unmount). */
  dispose(): void {
    this.disposed = true;
    this.cancelPending();
    this.abortInFlight();
    this.cache.clear();
  }

  private run(key: string, fetcher: Fetcher<T>): void {
    const controller = new AbortController();
    this.controller = controller;
    this.emit({ status: 'loading', error: null });

    fetcher(controller.signal).then(
      (data) => {
        if (this.disposed || this.controller !== controller) return;
        this.controller = null;
        this.remember(key, data);
        this.emit({ status: 'success', data, key, error: null });
      },
      (error: unknown) => {
        if (this.disposed || this.controller !== controller) return;
        this.controller = null;
        this.emit({ status: 'error', error });
      },
    );
  }

  private remember(key: string, data: T): void {
    this.cache.set(key, data);
    while (this.cache.size > this.cacheSize) {
      const oldest = this.cache.keys().next().value;
      if (oldest === undefined) break;
      this.cache.delete(oldest);
    }
  }

  private cancelPending(): void {
    if (this.timer !== undefined) {
      clearTimeout(this.timer);
      this.timer = undefined;
    }
  }

  private abortInFlight(): void {
    if (this.controller !== null) {
      this.controller.abort();
      this.controller = null;
    }
  }

  private emit(patch: Partial<RunnerState<T>>): void {
    this.current = { ...this.current, ...patch };
    this.onChange(this.current);
  }
}
