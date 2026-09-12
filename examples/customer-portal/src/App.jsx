import { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { MadDashDashboard, useMadDashToken } from '@mad-dash/react';
import './style.css';

async function request(path, method = 'GET') {
  const response = await fetch(path, { method, credentials: 'same-origin', cache: 'no-store' });
  if (!response.ok) throw new Error('Could not load your session. Check the local backend.');
  return response.json();
}

function Analytics({ config }) {
  const [error, setError] = useState('');
  const token = useMadDashToken(() => request('/api/embed-session', 'POST'));
  return <>
    {error && <p role="alert">{error}</p>}
    <MadDashDashboard baseUrl={config.baseUrl} dashboard={config.dashboard} token={token} theme={config.theme} locale={config.locale} minHeight={500} onError={() => setError('Analytics could not load. Check publication, customer filtering and allowed origins.')} />
  </>;
}

function App() {
  const [session, setSession] = useState(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => { let active = true; request('/api/session').then((value) => { if (active) setSession(value); }).catch((caught) => { if (active) setError(caught.message); }); return () => { active = false; }; }, []);
  const change = async (path) => {
    setBusy(true);
    setError('');
    setSession(null); // Unmount the SDK and clear its cached token before switching customer.
    try { await request(path, 'POST'); setSession(await request('/api/session')); }
    catch (caught) { setError(caught.message); }
    finally { setBusy(false); }
  };
  return <main>
    <header><span className="eyebrow">MAD DASH · CUSTOMER PORTAL EXAMPLE</span><h1>Your analytics, in your product.</h1><p>This local demo uses two server-side customer sessions. Replace demo login with your application’s authentication before deployment.</p></header>
    {error && <p role="alert">{error}</p>}
    <nav aria-label="Demo customer sessions">
      <button disabled={busy} onClick={() => change('/api/demo-login/0')}>Open customer A</button>
      <button disabled={busy} onClick={() => change('/api/demo-login/1')}>Open customer B</button>
      {session?.customer && <button disabled={busy} onClick={() => change('/api/logout')}>Sign out</button>}
    </nav>
    {session?.customer ? <section><h2>Customer: {session.customer.id}</h2><Analytics key={session.customer.subject} config={session.config} /></section> : <p role="status">{busy ? 'Loading…' : 'Choose a demo customer to open their dashboard.'}</p>}
  </main>;
}
createRoot(document.getElementById('root')).render(<App />);
