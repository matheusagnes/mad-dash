export interface Debounced<A extends unknown[]> {
  (...args: A): void;
  /** Drop any pending invocation. */
  cancel(): void;
  /** Run a pending invocation immediately (no-op when nothing is pending). */
  flush(): void;
}

/**
 * Trailing-edge debounce. Keeps the latest arguments; `flush()` fires them
 * synchronously (used by autosave on unmount).
 */
export function debounce<A extends unknown[]>(fn: (...args: A) => void, wait: number): Debounced<A> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let pendingArgs: A | null = null;

  const debounced = (...args: A) => {
    pendingArgs = args;
    clearTimeout(timer);
    timer = setTimeout(() => {
      timer = undefined;
      const args = pendingArgs;
      pendingArgs = null;
      if (args) fn(...args);
    }, wait);
  };

  debounced.cancel = () => {
    clearTimeout(timer);
    timer = undefined;
    pendingArgs = null;
  };

  debounced.flush = () => {
    if (timer === undefined || pendingArgs === null) return;
    clearTimeout(timer);
    timer = undefined;
    const args = pendingArgs;
    pendingArgs = null;
    fn(...args);
  };

  return debounced;
}
