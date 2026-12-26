/** Some services do not give back the state that they were sent, so the tab remembers it. */
const KEY = 'md.connector.state';
const BACK = 'md.connector.back';

/** Leaves for the page where the person signs in to a service. They come back to the address. */
export function goTo(url: string, back?: string): void {
  const state = new URL(url).searchParams.get('state');
  try {
    if (state !== null) sessionStorage.setItem(KEY, state);
    if (back === undefined) sessionStorage.removeItem(BACK);
    else sessionStorage.setItem(BACK, back);
  } catch {
    // Without storage, only those services fail.
  }
  window.location.assign(url);
}

/** Where somebody was who did not begin in the list of accounts. It is only told once. */
export function takeBack(): string | null {
  try {
    const back = sessionStorage.getItem(BACK);
    sessionStorage.removeItem(BACK);
    return back;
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
