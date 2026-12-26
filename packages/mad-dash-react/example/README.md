# Example host page

A zero-build fixture for `@mad-dash/react`: React comes from an ESM CDN via an
import map, and the SDK is loaded straight from its built ESM bundle. No Vite,
no bundler, no install.

## Run it

```bash
cd packages/mad-dash-react
npm install
npm run build          # produces ../dist/index.js, which the page imports

npx serve .            # or: python3 -m http.server 8000
# open http://localhost:3000/example/  (port depends on the server you used)
```

`file://` will not work — ES modules and the postMessage origin checks both
need a real HTTP origin.

## Use it

1. Run mad-dash and **publish** a dashboard (unpublished dashboards cannot mint
   tokens — the endpoint returns `409 dashboard.not_published`).
2. Mint a token with your API key:

   ```bash
   curl -X POST http://localhost:8080/api/v1/dashboards/<ULID>/embed-token \
     -H "Authorization: Bearer $MAD_DASH_API_KEY" \
     -H "Content-Type: application/json" \
     -d '{"ttl": 600, "subject": "example", "params": {}}'
   ```

3. Make sure this page's origin is allowed — the dashboard's `allowed_origins`
   (Share modal) or `MD_EMBED_ALLOWED_ORIGINS` — and that the mad-dash build's
   `VITE_EMBED_ALLOWED_ORIGINS` includes it too.
4. Paste the `baseUrl`, dashboard ULID and token into the bar, press **Mount**,
   and watch the log.

## What is fake here

The page's token provider reads the token you pasted. **A real host never does
this.** It calls its own backend, which holds the mad-dash API key and returns
`{token, expiresIn}` — see the comment above `useMadDashToken` in `index.html`
and the quickstart in the package README.
