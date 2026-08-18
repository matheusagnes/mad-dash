import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useAutoRefresh } from './useAutoRefresh';

/** jsdom's document.hidden is read-only — override the descriptor instead. */
function setHidden(hidden: boolean) {
  Object.defineProperty(document, 'hidden', { value: hidden, configurable: true });
  document.dispatchEvent(new Event('visibilitychange'));
}

beforeEach(() => {
  vi.useFakeTimers();
  Object.defineProperty(document, 'hidden', { value: false, configurable: true });
});

afterEach(() => {
  vi.useRealTimers();
});

describe('useAutoRefresh', () => {
  it('does nothing when the interval is off', () => {
    const tick = vi.fn();
    renderHook(() => useAutoRefresh(null, tick));
    act(() => void vi.advanceTimersByTime(600_000));
    expect(tick).not.toHaveBeenCalled();

    renderHook(() => useAutoRefresh(undefined, tick));
    renderHook(() => useAutoRefresh(0, tick));
    act(() => void vi.advanceTimersByTime(600_000));
    expect(tick).not.toHaveBeenCalled();
  });

  it('fires on the cadence, never before it', () => {
    const tick = vi.fn();
    renderHook(() => useAutoRefresh(30, tick));

    act(() => void vi.advanceTimersByTime(29_000));
    expect(tick).not.toHaveBeenCalled();

    act(() => void vi.advanceTimersByTime(1_000));
    expect(tick).toHaveBeenCalledTimes(1);

    act(() => void vi.advanceTimersByTime(60_000));
    expect(tick).toHaveBeenCalledTimes(3);
  });

  it('pauses while the document is hidden and catches up on return', () => {
    const tick = vi.fn();
    renderHook(() => useAutoRefresh(30, tick));

    act(() => void vi.advanceTimersByTime(30_000));
    expect(tick).toHaveBeenCalledTimes(1);

    // Hidden: no polling at all, however long the tab stays in the background.
    act(() => setHidden(true));
    act(() => void vi.advanceTimersByTime(300_000));
    expect(tick).toHaveBeenCalledTimes(1);

    // Visible again: ONE immediate catch-up tick, then the cadence resumes.
    act(() => setHidden(false));
    expect(tick).toHaveBeenCalledTimes(2);
    act(() => void vi.advanceTimersByTime(30_000));
    expect(tick).toHaveBeenCalledTimes(3);
  });

  it('does not start a timer when mounted while hidden', () => {
    const tick = vi.fn();
    Object.defineProperty(document, 'hidden', { value: true, configurable: true });
    renderHook(() => useAutoRefresh(30, tick));

    act(() => void vi.advanceTimersByTime(300_000));
    expect(tick).not.toHaveBeenCalled();
  });

  it('a new callback each render does not restart the timer', () => {
    const tick = vi.fn();
    const { rerender } = renderHook(({ n }: { n: number }) => useAutoRefresh(30, () => tick(n)), {
      initialProps: { n: 1 },
    });

    act(() => void vi.advanceTimersByTime(20_000));
    rerender({ n: 2 }); // would reset a naive [onTick]-keyed effect
    act(() => void vi.advanceTimersByTime(10_000));

    // Fired on schedule AND with the latest closure.
    expect(tick).toHaveBeenCalledTimes(1);
    expect(tick).toHaveBeenCalledWith(2);
  });

  it('changing the cadence re-arms from now', () => {
    const tick = vi.fn();
    const { rerender } = renderHook(({ s }: { s: number }) => useAutoRefresh(s, tick), {
      initialProps: { s: 30 },
    });

    act(() => void vi.advanceTimersByTime(20_000));
    rerender({ s: 60 });
    act(() => void vi.advanceTimersByTime(30_000));
    expect(tick).not.toHaveBeenCalled();

    act(() => void vi.advanceTimersByTime(30_000));
    expect(tick).toHaveBeenCalledTimes(1);
  });

  it('unmount stops the timer and unsubscribes', () => {
    const tick = vi.fn();
    const { unmount } = renderHook(() => useAutoRefresh(30, tick));
    unmount();

    act(() => void vi.advanceTimersByTime(300_000));
    act(() => setHidden(false));
    expect(tick).not.toHaveBeenCalled();
  });
});
