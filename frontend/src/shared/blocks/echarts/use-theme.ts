import { useSyncExternalStore } from 'react';
import { resolveTheme, type ResolvedTheme } from './theme';

let last = { key: '', theme: undefined as ResolvedTheme | undefined };

/** The same object while no color changes. */
function current(): ResolvedTheme {
  const theme = resolveTheme();
  const key = JSON.stringify(theme);
  if (key !== last.key || !last.theme) last = { key, theme };
  return last.theme!;
}

function listen(changed: () => void): () => void {
  const observer = new MutationObserver(changed);
  observer.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ['data-theme', 'style', 'class'],
  });
  const dark = window.matchMedia?.('(prefers-color-scheme: dark)');
  dark?.addEventListener('change', changed);
  return () => {
    observer.disconnect();
    dark?.removeEventListener('change', changed);
  };
}

/** The colors of the page as numbers, for who has to choose a text that is read over them. */
export const useTheme = (): ResolvedTheme => useSyncExternalStore(listen, current, current);
