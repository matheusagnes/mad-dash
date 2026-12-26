/** Some services do not give back the state that they were sent, so the tab remembers it. */
const KEY = 'md.connector.state';

/** The link that somebody without an account here came with. */
const LINK = 'md.connector.link';

/** Leaves for the page where the person signs in to a service. */
export function goTo(url: string, link?: string): void {
  const state = new URL(url).searchParams.get('state');
  try {
    if (state !== null) sessionStorage.setItem(KEY, state);
    if (link === undefined) sessionStorage.removeItem(LINK);
    else sessionStorage.setItem(LINK, link);
  } catch {
    // Without storage, only those services fail.
  }
  window.location.assign(url);
}

/** The link to go back to, or null for a member. */
export function cameWithLink(): string | null {
  try {
    const link = sessionStorage.getItem(LINK);
    sessionStorage.removeItem(LINK);
    return link;
  } catch {
    return null;
  }
}

/** What the service sent back. The state is good for one answer. */
export function cameBack(search: string): { state: string; code: string } {
  const query = new URLSearchParams(search);
  let begun: string | null = null;
  try {
    begun = sessionStorage.getItem(KEY);
    sessionStorage.removeItem(KEY);
  } catch {
    // As above.
  }
  // One service sends two codes, and only takes back the one with its own name.
  return {
    state: query.get('state') ?? begun ?? '',
    code: query.get('auth_code') ?? query.get('code') ?? '',
  };
}
