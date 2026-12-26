/** A site with people of its own, who see their dashboards without signing in again. */
import { randomBytes } from 'node:crypto';
import { createServer } from 'node:http';
import { signIn } from './sign-in.mjs';

const { MAD_DASH_URL, MAD_DASH_SYSTEM: kid, MAD_DASH_SECRET: secret, PORT = 4010 } = process.env;
if (!MAD_DASH_URL || !kid || !secret) {
  console.error('Set MAD_DASH_URL, MAD_DASH_SYSTEM and MAD_DASH_SECRET. See README.md.');
  process.exit(1);
}
// The people of the site. Yours are in your database.
const people = JSON.parse(process.env.PEOPLE ?? '[]');
const sessions = new Map();
const here = `127.0.0.1:${PORT}`;

const escaped = (text) => String(text).replace(/[&<>"']/g, (one) => `&#${one.charCodeAt(0)};`);
const page = (body) => `<!doctype html><html lang="en"><meta charset="utf-8" />
<meta name="viewport" content="width=device-width" /><title>Our portal</title>
<style>body{font-family:system-ui;margin:1rem}form{display:inline}</style>${body}</html>`;
const button = (action, text, value = '') =>
  `<form method="post" action="${action}"><button name="person" value="${value}">${escaped(text)}</button></form> `;

const server = createServer((request, response) => {
  const key = /(?:^|; )own_login=([0-9a-f]+)/.exec(request.headers.cookie ?? '')?.[1];
  const person = sessions.get(key);
  const answer = (status, type, body, headers = {}) => {
    response.writeHead(status, { 'Content-Type': type, 'Cache-Control': 'no-store', ...headers });
    response.end(body);
  };
  const html = (body) => answer(200, 'text/html; charset=utf-8', page(body));
  // Another site may not sign somebody in, nor ask who is.
  if (request.headers.host !== here) return answer(403, 'text/plain', 'Only on this computer');
  const isOurs = request.headers.origin === `http://${here}`;

  if (request.method === 'GET' && request.url === '/') {
    if (!person) {
      return html(`<h1>Who are you?</h1>${people.map(({ name }, i) => button('/login', name, i)).join('')}`);
    }
    return html(`<p>${escaped(person.name)} ${button('/studio', 'Open the studio')}${button('/logout', 'Leave')}</p>
<script src="${escaped(MAD_DASH_URL)}/embed.js" async></script>
<mad-dash-pages base-url="${escaped(MAD_DASH_URL)}" sign-in-url="/sign-in"></mad-dash-pages>`);
  }
  if (request.method !== 'POST' || !isOurs) return answer(404, 'text/plain', 'Not found');

  if (request.url === '/login') {
    let sent = '';
    request.on('data', (part) => (sent = (sent + part).slice(0, 200)));
    request.on('end', () => {
      const chosen = people[Number(new URLSearchParams(sent).get('person'))];
      if (!chosen) return answer(404, 'text/plain', 'Not found');
      const own = randomBytes(24).toString('hex');
      sessions.set(own, chosen);
      answer(303, 'text/plain', '', {
        Location: '/',
        'Set-Cookie': `own_login=${own}; HttpOnly; SameSite=Strict; Path=/`,
      });
    });
    return;
  }
  if (!person) return answer(401, 'application/json', '{}');
  if (request.url === '/logout') {
    sessions.delete(key);
    return answer(303, 'text/plain', '', { Location: '/' });
  }
  // Who it is comes from our session, and never from what the browser sent.
  if (request.url === '/sign-in') {
    return answer(200, 'application/json', JSON.stringify({ jwt: signIn(person, { kid, secret }) }));
  }
  if (request.url === '/studio') {
    const jwt = signIn(person, { kid, secret, aud: 'studio' });
    return html(`<form method="post" action="${escaped(MAD_DASH_URL)}/api/v1/auth/host">
<input type="hidden" name="jwt" value="${jwt}" /><button autofocus>Go to the studio</button></form>`);
  }
  answer(404, 'text/plain', 'Not found');
});

server.listen(Number(PORT), '127.0.0.1', () => console.log(`http://${here}`));
