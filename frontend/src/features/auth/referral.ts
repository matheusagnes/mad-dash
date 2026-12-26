/**
 * The code of who brought a person, from `?ref=` until they sign up in this tab, maybe after
 * looking around or at the page of another provider.
 */
const KEY = 'md.referral';

/** Takes the code out of the address, if there is one, and gives the last one that came. */
export function keepReferral(): string | null {
  const came = new URLSearchParams(window.location.search).get('ref');
  try {
    if (came) sessionStorage.setItem(KEY, came.slice(0, 64));
    return sessionStorage.getItem(KEY);
  } catch {
    return came;
  }
}

/** The same, to send to where the server begins a sign-in. */
export function referralQuery(): string {
  const code = keepReferral();
  return code === null ? '' : `?ref=${encodeURIComponent(code)}`;
}
