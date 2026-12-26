/**
 * Where the person was going when they had to sign in. Whoever signs in through a provider leaves
 * the studio on the way, and what the router remembers does not come back with them.
 */
const KEY = 'md.destination';

export function keepDestination(path: string | undefined): void {
  try {
    if (path === undefined) sessionStorage.removeItem(KEY);
    else sessionStorage.setItem(KEY, path);
  } catch {
    // Without storage the person starts at the first page.
  }
}

export function takeDestination(): string {
  try {
    const path = sessionStorage.getItem(KEY);
    sessionStorage.removeItem(KEY);
    return path ?? '/dashboards';
  } catch {
    return '/dashboards';
  }
}
