# `@mad-dash/react`

React SDK for embedding [mad-dash](../../README.md) dashboards. It owns the
`postMessage` handshake, credential rotation, live theming and auto-height, so
your app only has to answer one question: *which dashboard, for which viewer?*

Dependency-free — React `>=18` is the only (peer) requirement.

```tsx
import { MadDashDashboard, useMadDashToken } from '@mad-dash/react';
```

## Install

```bash
npm install @mad-dash/react
```

This package is not part of an npm workspace. To build it from a checkout:

```bash
cd packages/mad-dash-react
npm install
npm run build      # dist/index.js (esm) + dist/index.cjs + dist/index.d.ts
npm test
```

For a runnable Node + React customer portal with two local sessions, see
[`examples/customer-portal`](../../examples/customer-portal/README.md). Studio’s
integration center can download it with your dashboard and appearance choices.

## Quickstart

Embedding is a two-sided flow: **your server** mints a short-lived, dashboard-scoped
token; **your client** hands it to the iframe. The SDK covers the client half.

### 1. Mint the token on your server

The mint endpoint requires a mad-dash API key with the Editor role. That key must never
reach a browser, so put a thin endpoint of your own in front of it:

```ts
// POST /api/embed-token  (your backend — Express shown, any stack works)
app.post('/api/embed-token', requireYourOwnAuth, async (req, res) => {
  const upstream = await fetch(
    `${process.env.MAD_DASH_URL}/api/v1/dashboards/${process.env.MAD_DASH_DASHBOARD_ULID}/embed-token`,
    {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${process.env.MAD_DASH_API_KEY}`, // server-side only
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        ttl: 600,
        subject: `user-${req.user.id}`,
        // Row-level security: derive this from YOUR session, never from the client.
        params: { customer_id: req.user.customerId },
        allow: ['date_range'],
      }),
    },
  );
  if (!upstream.ok) return res.status(502).json({ error: 'Analytics unavailable' });
  res.setHeader('Cache-Control', 'no-store');
  const { data } = await upstream.json();
  res.json({ token: data.token, expiresIn: data.expiresIn });
});
```

### 2. Render the dashboard on your client

```tsx
import { MadDashDashboard, useMadDashToken } from '@mad-dash/react';

export function Analytics({ dashboardId }: { dashboardId: string }) {
  const token = useMadDashToken(async () => {
    const res = await fetch('/api/embed-token', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
    });
    if (!res.ok) throw new Error('Could not mint an embed token');
    return res.json(); // { token, expiresIn }
  });

  return (
    <MadDashDashboard
      baseUrl="https://your-mad-dash.example.com"
      dashboard={dashboardId}
      token={token}
      theme={{ mode: 'dark', accent: '#1e55e8' }}
      locale="en"
      onError={(e) => console.error('[mad-dash]', e.code, e.message)}
    />
  );
}
```

A bare string also works for a quick spike — but it cannot be rotated, so the
embed will simply expire when its ttl runs out:

```tsx
<MadDashDashboard baseUrl={url} dashboard={id} token={mintedServerSide} />
```

## How it works

```
mount  ──▶  <iframe src="{baseUrl}/embed.html?host={your origin}">     ← no token and no id
              │
   iframe ──▶ { v:1, type:'embed:ready', capabilities }
              │
     SDK  ──▶ { v:1, type:'host:init', session:{apiBase, dashboardUlid, token, ttl}, theme, locale, filters, hooks }
              │
   iframe ──▶ GET {apiBase}/…  with  Authorization: Bearer <token>
              │
   iframe ──▶ { v:1, type:'embed:loaded', name }
```

After the handshake the SDK keeps the session alive:

| Trigger | Message sent |
|---|---|
| `theme` prop changed | `host:theme` |
| `filters` prop changed | `host:filters` |
| `hooks` prop changed | `host:hooks` |
| 80% of the token ttl elapsed | `host:token` |
| iframe reported `embed:error` code `token.expired` | `host:token` (immediate recovery) |
| `dashboard` or `params` prop changed | `host:init` (re-mints, reloads in place) |

And listens for `embed:loaded`, `embed:resize` (auto-height), `embed:error`, `embed:filter`,
`embed:navigate` and `embed:click`.

The ttl is taken from your provider's `expiresIn` / `ttl` / `expiresAt`, and
falls back to reading the JWT's own `exp` claim — so scheduling works even if
you only return a raw token string.

## Props

| Prop | Type | Default | Description |
|---|---|---|---|
| `baseUrl` | `string` | — | **Required.** Origin serving the embed, e.g. `https://dash.example.com`. `/embed.html` is appended; its origin is the postMessage allowlist. |
| `dashboard` | `string` | — | **Required.** Dashboard ULID. Travels in `host:init`, never in the URL. |
| `token` | `string \| (ctx) => Promise<string \| TokenResult>` | — | **Required.** A minted embed JWT, or a provider called for every mint. A provider is strongly preferred — it is the only form that can be rotated. |
| `params` | `Record<string, string>` | — | Locked parameters for this viewer. Passed to the token provider so they are minted **into** the token; changing them re-mints and re-initializes. |
| `filters` | `Record<string, unknown>` | — | Values for the filters of the dashboard that the token allows (`allow`). Changing them does not load the iframe again. A key that leaves, or is `null`, goes back to what was published. A refused key comes back as `filter.refused`. |
| `hooks` | `{ clicks?: 'also' \| 'only', links?: boolean, noData?: { image?, text? } }` | — | What your page does in place of the iframe. The token has to be made with `can: ['hooks']`. |
| `theme` | `{ mode?: 'light' \| 'dark', accent?: string }` | — | Pushed on init, re-pushed live on change. |
| `locale` | `string` | — | `'en'`, `'pt-BR'`, `'es'` or `'fr'`. Init-time only. |
| `onReady` | `() => void` | — | Fired once the iframe booted and the handshake was answered. |
| `onLoad` | `(dashboard: { name }) => void` | — | The dashboard is on the screen. |
| `onError` | `(e: {code, message}) => void` | — | `embed:error` payloads plus SDK-side failures (`sdk.*`). |
| `onFilterChange` | `(filters) => void` | — | `embed:filter` — filters currently applied inside the embed. |
| `onNavigate` | `(target) => void` | — | `embed:navigate` — a drill-down wants another dashboard, or a link was clicked with `hooks.links`. You decide. |
| `onClick` | `(point: { card, label, values, metric? }) => void` | — | Somebody clicked on a point, with `hooks.clicks`. |
| `autoResize` | `boolean` | `true` | Follow `embed:resize` and size the iframe to its content. |
| `minHeight` | `number` | `480` | Height before the first resize, and the floor after. |
| `className` / `style` | — | — | Applied to the iframe. `style` wins over the defaults. |
| `iframeTitle` | `string` | `'mad-dash dashboard'` | Accessible name. |
| `sandbox` | `string` | `allow-scripts allow-same-origin …` | `sandbox` attribute. `allow-same-origin` is required for the embed to call the API. |

### Error codes

Codes prefixed `sdk.` come from this package; everything else is forwarded
verbatim from the embed.

| Code | Meaning |
|---|---|
| `sdk.invalid_base_url` | `baseUrl` is not a parseable absolute URL. |
| `sdk.token_failed` | The token provider threw during the initial handshake. |
| `sdk.token_refresh_failed` | The token provider threw during a rotation. |
| `sdk.no_answer` | The iframe did not open in 20 seconds. Most of the time, your site is not allowed: the browser says nothing more to the page. |
| `embed.site_not_allowed` | This dashboard does not allow your site. |
| `filter.refused` | `filters` had keys that the token locks or does not allow. The others apply. |
| `token.expired` | The embed got a 401. The SDK auto-recovers if `token` is a provider. |
| `embed.invalid_token` | Expired, forged, revoked or unknown token (deliberately undifferentiated). |

### `useMadDashToken(fetchToken, options?)`

Wraps your minting call into a stable, caching provider. It keeps a token until
80% of its lifetime has elapsed, re-mints when the dashboard or params change,
and coalesces concurrent calls into a single request. Failures are never cached.

## A timeline

`<MadDashTimeline>` shows the events of a [timeline](../../docs/timelines.md#in-another-site). It takes `timeline`
in place of `dashboard`, and has no `params`, `filters` or `hooks`: a timeline has nothing to filter. Your
server says for which customer it is when it asks for the token.

```tsx
import { MadDashTimeline, useMadDashToken, type MadDashTimelineTokenContext } from '@mad-dash/react';

const token = useMadDashToken<MadDashTimelineTokenContext>(async ({ timeline }) =>
  // YOUR backend, which calls POST /api/v1/timelines/{ulid}/embed/token.
  (await fetch('/api/timeline-token', { method: 'POST', body: JSON.stringify({ timeline }) })).json(),
);

<MadDashTimeline baseUrl="https://dash.example.com" timeline="01J8…" token={token} />;
```

## The pages of a person

`<MadDashPages>` shows what one person of yours sees: their dashboards and, when your system may give
them, folders, files and notices. Your server [signs who they are](../../docs/host-login.md):

```tsx
import { MadDashPages } from '@mad-dash/react';

<MadDashPages
  baseUrl="https://dash.example.com"
  signIn={async () => (await fetch('/analytics/sign-in', { method: 'POST' })).json()}
/>;
```

| Prop | |
|---|---|
| `baseUrl` | the same as above |
| `signIn` | answers with the JWT, or `{ jwt }`. It is called again before each session ends, and each JWT works once |
| `dashboard` | what opens first, and again when it changes. Without it, the list |
| `theme` | only `mode`. The colors are the ones of the brand |
| `locale` | without it, the language that the person chose |
| `height` | in pixels, 720 without it. What does not fit scrolls inside |
| `onLoad`, `onError` | the person is in, or what failed: `sdk.sign_in_failed`, `embed.invalid_token` |
| `className`, `style`, `iframeTitle` | of the iframe |

The secret that signs is of your server. It never goes to the browser, nor in a variable that the
bundle has.

## Testing your page

jsdom does not load the iframe. `@mad-dash/react/testing` puts an element in its place, asks your
page for a token as the real one does, and lets the test say what happens inside:

```tsx
import { MadDashTestProvider, mockMadDash } from '@mad-dash/react/testing';

const madDash = mockMadDash();
render(
  <MadDashTestProvider mock={madDash}>
    <Report />
  </MadDashTestProvider>,
);

const embed = await madDash.loaded('01J8…'); // the page gave it a token
expect(embed.props.params).toEqual({ customer_id: '42' });
act(() => embed.click({ label: 'SP', values: ['SP'] }));
act(() => embed.fail('token.expired'));
```

`embed` also has `filter(filters)` and `navigate(target)`. `madDash.embeds()` has all the ones on the
page.

## Next.js

The package says by itself that it runs in the browser, so a server component may render
`<MadDashDashboard>` when its props are plain values. See [the guide](../../docs/nextjs-embed.md).

## Security notes

- **Never expose an API key to the browser.** `POST /api/v1/dashboards/{ulid}/embed-token`
  requires editor+ credentials. Call it from your server and return only the
  minted embed token. A key in client code lets anybody do what its role may.
- **Derive `params` from your own session, not from client input.** Locked params
  are the row-level-security primitive: they are minted into the token and applied
  server-side with the highest precedence, so nothing inside the iframe can
  override them. If the browser gets to choose them, they are not locked.
  This is also why the SDK has no "set params" message — a browser-settable
  locked param would defeat the whole mechanism.
- **The token never touches the URL.** Not the query string, not the fragment,
  not storage. It travels only in `host:init` / `host:token` and lives in the
  iframe's memory. Keep it that way — URLs land in logs, referrers and history.
- **postMessage is locked both ways.** The SDK only accepts events whose
  `origin` matches `baseUrl` *and* whose `source` is its own iframe, and always
  sends with an explicit `targetOrigin` (never `'*'`).
- **Allow your origin.** Only allowed sites show an embed: set the dashboard's
  `allowed_origins` (Share modal or `PUT /api/v1/dashboards/{ulid}/share`), or
  the global `MD_EMBED_ALLOWED_ORIGINS` fallback. The SDK says your origin in the
  address of the iframe (`?host=`), and the browser refuses to show it elsewhere.
- **Keep ttls short and rotate.** Tokens are revocable per `jti`
  (`DELETE /api/v1/embed-tokens/{jti}`); a short ttl bounds the damage of a leak.

## Example

`example/index.html` is a zero-build host page (React via ESM CDN, the SDK's own
ESM bundle from `../dist`). Build the package first, then serve the repo over
HTTP and open it. See `example/README.md`.

## Protocol reference

The full contract, including the parts of the bridge this SDK does not use, is
documented in [`docs/embedding.md`](../../docs/embedding.md). The iframe side
lives in `frontend/src/shared/bridge/` and `frontend/src/embed/`; a plain-HTML
host fixture is at `frontend/public/embed-demo.html`.
