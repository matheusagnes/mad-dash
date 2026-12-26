# Embedding in Next.js

A dashboard in a page of the App Router, where the server of Next.js makes the token and the browser
only gets it. Read [embedding](embedding.md) for what a token may have.

## 1. The settings

```bash
# .env.local
MAD_DASH_URL=https://your-mad-dash.example.com
MAD_DASH_API_KEY=…            # an API key with the Editor role
NEXT_PUBLIC_MAD_DASH_URL=https://your-mad-dash.example.com
```

Only a name that begins with `NEXT_PUBLIC_` goes to the browser. The key must never have it.

## 2. The route that makes tokens

```ts
// app/api/analytics/token/route.ts
import { auth } from '@/auth'; // whatever says who is signed in

const DASHBOARDS = new Set(['01J8…']);

export async function POST(request: Request) {
  const session = await auth();
  if (!session) return new Response(null, { status: 401 });

  const { dashboard } = await request.json();
  if (!DASHBOARDS.has(dashboard)) return new Response(null, { status: 404 });

  const answer = await fetch(
    `${process.env.MAD_DASH_URL}/api/v1/dashboards/${dashboard}/embed-token`,
    {
      method: 'POST',
      cache: 'no-store',
      headers: {
        Authorization: `Bearer ${process.env.MAD_DASH_API_KEY}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        ttl: 600,
        subject: session.user.id,
        params: { customer_id: session.user.customerId }, // from the session, never from the request
        can: ['drill'],
      }),
    },
  );
  if (!answer.ok) return new Response(null, { status: 502 });

  const { data } = await answer.json();
  return Response.json(
    { token: data.token, expiresIn: data.expiresIn },
    { headers: { 'Cache-Control': 'no-store' } },
  );
}
```

`no-store` matters in both places: a token that is kept would open the dashboard of one customer to
the next one.

## 3. The component

```tsx
// app/reports/sales.tsx
'use client';

import { MadDashDashboard, useMadDashToken } from '@mad-dash/react';

export function Sales({ dashboard }: { dashboard: string }) {
  const token = useMadDashToken(async ({ dashboard }) => {
    const answer = await fetch('/api/analytics/token', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ dashboard }),
    });
    if (!answer.ok) throw new Error(`The token was refused: ${answer.status}`);
    return answer.json();
  });

  return (
    <MadDashDashboard
      baseUrl={process.env.NEXT_PUBLIC_MAD_DASH_URL!}
      dashboard={dashboard}
      token={token}
      iframeTitle="Sales"
    />
  );
}
```

```tsx
// app/reports/page.tsx
import { Sales } from './sales';

export default function Page() {
  return <Sales dashboard="01J8…" />;
}
```

A function does not go from a server component to one of the browser, so the provider of the token is in
the file with `'use client'`. The iframe has no address until the page runs in the browser: what the
server sends is an empty frame of `minHeight`.

A page that is already dynamic can also make the first token itself and give it as text. It is not
renewed when it ends, so use this only for a page that is open for less than its `ttl`.

## 4. What your site has to allow

- In mad-dash, the origin of your site, `http://localhost:3000` too while you develop: see
  [allow your site](embedding.md#3-allow-your-site).
- If your `next.config` or middleware sends a `Content-Security-Policy`, it needs
  `frame-src https://your-mad-dash.example.com`.

## 5. Links and clicks in your router

With `can: ['hooks']` in the token, the links of the dashboard and the clicks on the numbers may go to
your own pages:

```tsx
const router = useRouter(); // from next/navigation

<MadDashDashboard
  …
  hooks={{ clicks: 'only', links: true }}
  onClick={({ values }) => router.push(`/customers/${encodeURIComponent(String(values[0]))}`)}
  onNavigate={({ url }) => url?.startsWith('https://your-site.example.com/') && router.push(url)}
/>;
```

## 6. Tests

`@mad-dash/react/testing` takes the place of the iframe in Vitest and in Jest. See
[testing your page](../packages/mad-dash-react/README.md#testing-your-page).

With the Pages Router the route goes in `pages/api`, and the component is the same without
`'use client'`.
