/** Some services do not give back the state that they were sent, so the tab remembers it. */
const KEY = 'md.connector.state';
const BACK = 'md.connector.back';

/** The link that somebody without an account here came with. */
const LINK = 'md.connector.link';

function keep(key: string, value: string | undefined): void {
  if (value === undefined) sessionStorage.removeItem(key);
  else sessionStorage.setItem(key, value);
}

/** What is told once is not there the next time. */
function take(key: string): string | null {
  try {
    const kept = sessionStorage.getItem(key);
    sessionStorage.removeItem(key);
    return kept;
  } catch {
    return null;
  }
}

/** Leaves for the page where the person signs in to a service, and remembers where they were. */
export function goTo(url: string, { back, link }: { back?: string; link?: string } = {}): void {
  const state = new URL(url).searchParams.get('state');
  try {
    if (state !== null) sessionStorage.setItem(KEY, state);
    keep(BACK, back);
    keep(LINK, link);
  } catch {
    // Without storage, only those services fail.
  }
  window.location.assign(url);
}

/** Where somebody was who did not begin in the list of accounts. */
export const takeBack = () => take(BACK);

/** The link to go back to, or null for a member. */
export const cameWithLink = () => take(LINK);

/** What the service sent back. The state is good for one answer. */
export function cameBack(search: string): { state: string; code: string } {
  const query = new URLSearchParams(search);
  const begun = take(KEY);
  // One service sends two codes, and only takes back the one with its own name.
  return {
    state: query.get('state') ?? begun ?? '',
    code: query.get('auth_code') ?? query.get('code') ?? '',
  };
}
