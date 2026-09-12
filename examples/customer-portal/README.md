# Customer portal example

A complete local Node backend and React frontend using the mad-dash SDK. The
backend chooses the dashboard and customer; the browser receives only a short
embed token. Two demo logins let you inspect actual customer-specific results.

## Run locally

Requires Node 22.12+ and a running mad-dash installation with a published
dashboard. In Studio, open **Settings → Integrations → Integrate into your
product**. Choose a text parameter used to filter every analysis and compare two
known customer identifiers. Downloading the starter fills `config.json` with
those choices and includes the SDK source. From a repository checkout, edit
`config.json` yourself; the Vite alias reads the SDK from `packages/`.

1. Configure the mad-dash embed build with
   `VITE_EMBED_ALLOWED_ORIGINS=http://127.0.0.1:4000` (include your Studio origin
   as well for Studio previews), then restart/rebuild the frontend. See the
   embedding documentation for your deployment's API CORS settings. The iframe
   normally requests the API from its own origin.
2. Copy `.env.example` to `.env` and set a mad-dash editor/admin PAT on the server.
   The credential's account must have access to the published content.
3. Run `npm ci` (or `npm install` if no lockfile is present).
4. In one terminal, run `npm run server`.
5. In another, run `npm run dev` and open <http://127.0.0.1:4000>.
6. Open customer A, then customer B. Confirm that every analysis contains only
   the appropriate customer's data. `npm test` exercises the broker contract;
   `npm run build` builds the frontend.

## Connect your real authentication

`server.mjs` is a **local demonstration** with passwordless A/B buttons. It binds
loopback and accepts the exact local origin. Do not expose this demo login in a
customer portal. Reuse `mintCustomerToken` from `broker.mjs` in your own backend
after verifying the user's authenticated session and customer membership.
Provide its `customer.id` from that session or your database. Never take the
customer, dashboard ULID, `params`, or `allow` from the browser request.

Keep the PAT in server configuration. The React token provider sends an empty
POST to your backend, and the SDK rotates tokens in memory. Mount a fresh
`Analytics` component when switching authenticated customers so its cached token
is discarded. Existing issued tokens expire after up to five minutes; signing
out here ends the broker session but does not revoke tokens already issued.
Production logout may additionally revoke recorded token JTIs through mad-dash.

A locked parameter only isolates rows when your SQL/model filters use it. A
declared but unused parameter provides no isolation. Review all analyses, model
base queries, exports and cache behavior with two known customers before rollout.
The comparison is a review tool, not an automatic proof of arbitrary SQL safety.

`config.json` contains customer identifiers and appearance settings, but no PAT.
Treat real identifiers according to your own data handling rules. The bundled
SDK and example use the repository's AGPL-3.0-or-later license; see `LICENSE`.
