/** Some services do not give back the state that they were sent, so the tab remembers it. */
const KEY = 'md.connector.state';

/** Leaves for the page where the person signs in to a service. */
export function goTo(url: string): void {
  const state = new URL(url).searchParams.get('state');
  try {
    if (state !== null) sessionStorage.setItem(KEY, state);
  } catch {
    // Without storage, only those services fail.
  }
  window.location.assign(url);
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
