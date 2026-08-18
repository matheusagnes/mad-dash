import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PreviewRunner, type RunnerState } from '../lib/preview-runner';

interface Deferred {
  promise: Promise<string>;
  resolve: (value: string) => void;
  reject: (error: unknown) => void;
  signal: AbortSignal | null;
}

function deferred(): Deferred {
  const box: Partial<Deferred> = { signal: null };
  box.promise = new Promise<string>((resolve, reject) => {
    box.resolve = resolve;
    box.reject = reject;
  });
  return box as Deferred;
}

let states: Array<RunnerState<string>>;
let runner: PreviewRunner<string>;

beforeEach(() => {
  vi.useFakeTimers();
  states = [];
  runner = new PreviewRunner<string>({
    wait: 300,
    onChange: (state) => states.push({ ...state }),
  });
});

afterEach(() => {
  runner.dispose();
  vi.useRealTimers();
});

describe('preview runner — debounce', () => {
  it('collapses a burst of edits into ONE request', async () => {
    const calls: string[] = [];
    const fetcher = (key: string) => () => {
      calls.push(key);
      return Promise.resolve(key);
    };

    runner.request('a', fetcher('a'));
    vi.advanceTimersByTime(100);
    runner.request('b', fetcher('b'));
    vi.advanceTimersByTime(100);
    runner.request('c', fetcher('c'));

    expect(calls).toEqual([]);
    vi.advanceTimersByTime(300);
    await Promise.resolve();

    expect(calls).toEqual(['c']);
  });

  it('does not re-request a key it is already showing', async () => {
    let calls = 0;
    const fetcher = () => {
      calls += 1;
      return Promise.resolve('value');
    };

    runner.request('a', fetcher);
    vi.advanceTimersByTime(300);
    await Promise.resolve();
    expect(calls).toBe(1);

    runner.request('a', fetcher); // a re-render, not an edit
    vi.advanceTimersByTime(300);
    await Promise.resolve();

    expect(calls).toBe(1);
  });
});

describe('preview runner — cancellation', () => {
  it('aborts the in-flight request when the question changes', async () => {
    const first = deferred();
    const second = deferred();

    runner.request('a', (signal) => {
      first.signal = signal;
      return first.promise;
    });
    vi.advanceTimersByTime(300);
    expect(first.signal?.aborted).toBe(false);

    runner.request('b', (signal) => {
      second.signal = signal;
      return second.promise;
    });

    expect(first.signal?.aborted).toBe(true);

    // The abandoned request landing late must not overwrite anything.
    first.resolve('stale');
    await Promise.resolve();
    expect(runner.state.data).toBeNull();

    vi.advanceTimersByTime(300);
    second.resolve('fresh');
    await Promise.resolve();
    await Promise.resolve();
    expect(runner.state.data).toBe('fresh');
    expect(runner.state.key).toBe('b');
  });

  it('never fires for an incomplete question, and cancels what was pending', async () => {
    let calls = 0;

    runner.request('a', () => {
      calls += 1;
      return Promise.resolve('value');
    });
    runner.request(null, () => Promise.reject(new Error('must not run')));
    vi.advanceTimersByTime(1000);
    await Promise.resolve();

    expect(calls).toBe(0);
    expect(runner.state.status).toBe('idle');
  });

  it('keeps the last result on screen while the next one loads', async () => {
    runner.request('a', () => Promise.resolve('first'));
    vi.advanceTimersByTime(300);
    await Promise.resolve();

    const pending = deferred();
    runner.request('b', (signal) => {
      pending.signal = signal;
      return pending.promise;
    });
    vi.advanceTimersByTime(300);

    expect(runner.state.status).toBe('loading');
    expect(runner.state.data).toBe('first');

    pending.resolve('second');
    await Promise.resolve();
    await Promise.resolve();
    expect(runner.state.data).toBe('second');
  });

  it('dispose() stops everything (unmount mid-flight)', async () => {
    const pending = deferred();
    runner.request('a', (signal) => {
      pending.signal = signal;
      return pending.promise;
    });
    vi.advanceTimersByTime(300);

    runner.dispose();

    expect(pending.signal?.aborted).toBe(true);
    pending.resolve('late');
    await Promise.resolve();
    expect(runner.state.data).toBeNull();
  });
});

describe('preview runner — memory', () => {
  it('serves an already-answered key instantly, with no request', async () => {
    let calls = 0;
    const fetcher = (value: string) => () => {
      calls += 1;
      return Promise.resolve(value);
    };

    runner.request('a', fetcher('A'));
    vi.advanceTimersByTime(300);
    await Promise.resolve();

    runner.request('b', fetcher('B'));
    vi.advanceTimersByTime(300);
    await Promise.resolve();
    expect(calls).toBe(2);

    // An undo back to `a`: no timer, no request, instant result.
    runner.request('a', fetcher('A again'));
    expect(runner.state.status).toBe('success');
    expect(runner.state.data).toBe('A');
    vi.advanceTimersByTime(1000);
    expect(calls).toBe(2);
  });

  it('surfaces a failure without losing the previous result', async () => {
    runner.request('a', () => Promise.resolve('good'));
    vi.advanceTimersByTime(300);
    await Promise.resolve();

    runner.request('b', () => Promise.reject(new Error('boom')));
    vi.advanceTimersByTime(300);
    await Promise.resolve();
    await Promise.resolve();

    expect(runner.state.status).toBe('error');
    expect((runner.state.error as Error).message).toBe('boom');
    expect(runner.state.data).toBe('good');
    expect(states.some((state) => state.status === 'loading')).toBe(true);
  });
});
