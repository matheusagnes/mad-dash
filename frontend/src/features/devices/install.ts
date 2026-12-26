import { useSyncExternalStore } from 'react';

/** What Chrome and Edge give before they offer to install. */
interface InstallPrompt extends Event {
  prompt: () => Promise<{ outcome: 'accepted' | 'dismissed' }>;
}

let offer: InstallPrompt | null = null;
const listeners = new Set<() => void>();
const change = (next: InstallPrompt | null) => {
  offer = next;
  for (const listener of listeners) listener();
};

/** The offer comes once, while the page loads, long before anybody opens the settings. */
export function waitForInstall(): void {
  window.addEventListener('beforeinstallprompt', (event) => {
    event.preventDefault();
    change(event as InstallPrompt);
  });
  window.addEventListener('appinstalled', () => change(null));
}

/** Installs the studio as an app, or null where the browser does not offer it. */
export function useInstall(): (() => Promise<void>) | null {
  const current = useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => offer,
  );
  if (current === null) return null;
  return async () => {
    await current.prompt();
    change(null); // it works only once
  };
}
