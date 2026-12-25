// Runs once before all workers: warm the demo-token cache with a single API
// login so no worker has to log in itself (see auth-cache.ts for why).
// Talks to the backend directly (:8000) — no dependency on the Vite server.
import { request } from '@playwright/test';
import { DEMO_EMAIL, DEMO_PASSWORD, readCachedToken, writeCachedToken } from './auth-cache';

export default async function globalSetup(): Promise<void> {
  const apiUrl = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:8000';
  const api = await request.newContext({ baseURL: apiUrl });

  // A cached token is only trusted after a live /auth/me check — the dev
  // backend gets reseeded (tokens wiped) without the cache noticing.
  const cached = readCachedToken();
  if (cached !== null) {
    const me = await api.get('/api/v1/auth/me', {
      headers: { Authorization: `Bearer ${cached}` },
    });
    if (me.ok()) {
      await api.dispose();
      return;
    }
  }

  const response = await api.post('/api/v1/auth/login', {
    data: { email: DEMO_EMAIL, password: DEMO_PASSWORD },
  });

  if (!response.ok()) {
    throw new Error(
      `Demo login failed (HTTP ${response.status()}). Is the backend running at ${apiUrl} and seeded? ` +
        'Run: cd backend && php artisan migrate:fresh --force && ../backend-go/app.sh migrate --force && ../backend-go/app.sh db:seed demo',
    );
  }

  const { token } = ((await response.json()) as { data: { token: string } }).data;
  writeCachedToken(token);
  await api.dispose();
}
