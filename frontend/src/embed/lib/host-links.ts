import { useEffect } from 'react';
import { useEmbedStore } from '../store';

/** The links of a card and the ones in a text go to the page, when it asked to open them. */
export function useHostLinks(): void {
  useEffect(() => {
    const leave = (event: MouseEvent) => {
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        return;
      }
      const link = event.target instanceof Element ? event.target.closest('a[href]') : null;
      if (!(link instanceof HTMLAnchorElement) || link.protocol !== 'https:' || link.download)
        return;
      if (useEmbedStore.getState().tellLink(link.href)) event.preventDefault();
    };
    document.addEventListener('click', leave);
    return () => document.removeEventListener('click', leave);
  }, []);
}
