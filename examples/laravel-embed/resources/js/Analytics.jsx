import { useState } from 'react';
import { MadDashDashboard, useMadDashToken } from '@mad-dash/react';

async function requestToken() {
  const csrf = document.querySelector('meta[name="csrf-token"]')?.content;
  if (!csrf) throw new Error('The page session is missing. Reload and sign in again.');
  const response = await fetch('/analytics/session', {
    method: 'POST', credentials: 'same-origin', cache: 'no-store',
    headers: { Accept: 'application/json', 'X-CSRF-TOKEN': csrf },
  });
  if (!response.ok) throw new Error('Analytics could not load. Check your session and account access.');
  return response.json();
}

/** Remount with key={`${userId}:${activeAccountId}`} when the authenticated scope changes. */
export default function Analytics({ baseUrl, dashboard, locale = 'pt-BR' }) {
  const token = useMadDashToken(requestToken);
  const [error, setError] = useState('');
  return <section aria-label="Analytics">
    {error && <p role="alert">{error}</p>}
    <MadDashDashboard baseUrl={baseUrl} dashboard={dashboard} token={token} locale={locale}
      minHeight={500} onError={() => setError('Analytics could not load. Check publication and account access.')} />
  </section>;
}
