import { createServer } from 'node:http';
import { randomBytes } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { mintCustomerToken } from './broker.mjs';

const config = JSON.parse(await readFile(new URL('./config.json', import.meta.url), 'utf8'));
const apiToken = process.env.MAD_DASH_API_TOKEN;
if (!apiToken || apiToken.startsWith('REPLACE_')) throw new Error('Set MAD_DASH_API_TOKEN in the server-only .env file.');
const sessions = new Map();
const origin = 'http://127.0.0.1:4000';
const cookie = (value, maxAge) => `portal_session=${value}; HttpOnly; SameSite=Strict; Path=/; Max-Age=${maxAge}`;

// Local demonstration only: choosing A or B replaces authentication. This
// server binds loopback and accepts the exact local host/origin. In production,
// use broker.mjs behind your existing authentication and customer membership.
createServer(async (req, res) => {
  res.setHeader('Cache-Control', 'no-store');
  res.setHeader('Content-Type', 'application/json');
  res.setHeader('X-Content-Type-Options', 'nosniff');
  const reply = (status, body) => { res.writeHead(status); res.end(JSON.stringify(body)); };
  if (!['127.0.0.1:4000', '127.0.0.1:4001'].includes(req.headers.host)) return reply(403, { error: 'Local demo only' });
  if (req.method === 'POST' && req.headers.origin !== origin) return reply(403, { error: 'Origin rejected' });
  for (const [id, session] of sessions) if (session.expires < Date.now()) sessions.delete(id);
  const id = /(?:^|;\s*)portal_session=([a-f0-9]{64})(?:;|$)/.exec(req.headers.cookie ?? '')?.[1];
  const session = sessions.get(id);
  try {
    if (req.method === 'GET' && req.url === '/api/session') {
      return reply(200, { customer: session?.customer ?? null, config: { baseUrl: config.baseUrl, dashboard: config.dashboard, theme: config.theme, locale: config.locale } });
    }
    const login = /^\/api\/demo-login\/([01])$/.exec(req.url ?? '');
    if (req.method === 'POST' && login) {
      if (sessions.size >= 100) return reply(429, { error: 'Too many demo sessions' });
      const nextId = randomBytes(32).toString('hex');
      const index = Number(login[1]);
      sessions.delete(id);
      sessions.set(nextId, { customer: { id: config.customers[index], subject: `demo-customer-${index}` }, expires: Date.now() + 3_600_000, requests: [] });
      res.setHeader('Set-Cookie', cookie(nextId, 3600));
      return reply(200, { ok: true });
    }
    if (req.method === 'POST' && req.url === '/api/logout') {
      sessions.delete(id);
      res.setHeader('Set-Cookie', cookie('', 0));
      return reply(200, { ok: true });
    }
    if (req.method === 'POST' && req.url === '/api/embed-session') {
      if (!session) return reply(401, { error: 'Sign in first' });
      session.requests = session.requests.filter((at) => at > Date.now() - 60_000);
      if (session.requests.length >= 20) return reply(429, { error: 'Try again shortly' });
      session.requests.push(Date.now());
      // No request-body input is used for dashboard, customer or locked params.
      return reply(200, await mintCustomerToken({ ...config, apiUrl: process.env.MAD_DASH_API_URL || config.baseUrl, apiToken }, session.customer));
    }
    return reply(404, { error: 'Not found' });
  } catch {
    return reply(502, { error: 'Could not load analytics. Check the server configuration.' });
  }
}).listen(4001, '127.0.0.1', () => process.stdout.write('Local demo backend: http://127.0.0.1:4001\n'));
