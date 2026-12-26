# `@mad-dash/api`

The [public API](../../docs/api.md) of mad-dash for JavaScript and TypeScript. The types come from
the OpenAPI description of the server, so a route, a field or an answer that does not exist is an
error before the code runs.

It is not on npm yet. Until then, install it from the repository:

```bash
git clone https://github.com/matheusagnes/mad-dash
cd mad-dash/packages/mad-dash-api && npm ci && npm run build
cd your-project && npm install /path/to/mad-dash/packages/mad-dash-api
```

```ts
import { createClient, MadDashError } from '@mad-dash/api';

const madDash = createClient({
  url: 'https://analytics.example.com',
  key: process.env.MAD_DASH_API_KEY!,
});

const { data } = await madDash.POST('/api/v1/dashboards', { body: { name: 'Sales' } });
console.log(data!.data.ulid);

try {
  await madDash.GET('/api/v1/datasources');
} catch (error) {
  if (error instanceof MadDashError) console.error(error.status, error.code, error.details);
}
```

An [API key](../../docs/api-keys.md) is for a server. Never send it to a browser: for
[embeds](../../docs/embedding.md), the server exchanges it for a token.

## From a checkout

```bash
cd packages/mad-dash-api
npm ci
npm run build
npm test                                             # without a server
MAD_DASH_TEST_URL=http://localhost:8000 npm test     # also with one that has `db:seed demo`
```
