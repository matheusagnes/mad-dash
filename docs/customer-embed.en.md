---
title: "Customer reporting for two separate customers"
description: "Compare scoped results and run the complete backend and React starter."
lang: en
---

# Customer reporting for two separate customers

[Watch the recording](media/tutorials/customer-embed.mp4) · [English captions](media/tutorials/customer-embed.en.vtt) · [Legendas em português](media/tutorials/customer-embed.pt-BR.vtt). The video has no audio; complete steps follow below.

This walkthrough ends with a local React portal showing **200 for customer A and 100 for customer B**. Its backend owns the demonstration sessions and requests short-lived embed tokens from mad-dash.

You need an evaluation installation, editor or administrator access, Node.js 22.12 or later and a published dashboard. The temporary public demo disables external integration; use your own installation. The recording begins with the dashboard below already prepared, compares its customers and opens the portal.

## 1. Prepare a checkable case

Import the [customer CSV](../examples/customer-portal/fixtures/customer-sales.csv) into a new table named `customer_sales`. Its six rows are fictional. Use text for `customer_id` and `status`, date for `order_date`, and number for `total`.

Create a SQL analysis over that connection:

```sql
SELECT customer_id AS customer, SUM(total) AS paid_sales
FROM customer_sales
WHERE customer_id = :customer AND status = 'paid'
GROUP BY customer_id
```

Declare a text parameter named `customer`, add the analysis to a dashboard named **Customer sales**, and publish it. The parameter must participate in every query’s filtering condition; a declaration alone does not restrict rows.

The expected result for `customer-a` is **200**; for `customer-b`, **100**. The cancelled order worth 900 and pending order worth 700 are excluded. This fixture contains one analysis; review every analysis and model in larger dashboards.

## 2. Compare real sessions

Open **Settings → Integrations → Integrate into your product**. Select the published dashboard and its `customer` parameter.

Enter `customer-a` for Customer A and `customer-b` for Customer B, then compare. Verify both totals and the absence of the other customer’s rows. The preview uses two independent tokens with locked customer values. An adjustable visual filter is not equivalent.

Choose a theme, accent and language. If publication changes after review, refresh the selection and compare again. Use **End comparison** when finished.

## 3. Download and configure the portal

Expand the complete backend and React example and download the starter. Extract it into an evaluation directory. It includes the SDK, both applications, tests and `config.json` with your selected dashboard, parameter, customers and appearance. It does not contain your Studio credential.

Allow the local parent origin `http://127.0.0.1:4000` in the mad-dash embed frontend configuration. Include the Studio origin as well for its previews. Rebuild or restart that frontend after changing the setting. The [embedding reference](embedding.md) explains `VITE_EMBED_ALLOWED_ORIGINS` and API origins.

Copy `.env.example` to `.env` in the extracted directory. Set `MAD_DASH_API_TOKEN` to an editor/admin PAT authorized for the published content. Keep it on the server: never put it in `config.json`, the browser or a `VITE_` variable.

If the API address differs from the Studio’s `baseUrl`, also set `MAD_DASH_API_URL` on the backend. On a password-login installation, a server-side `POST /api/v1/auth/login` with `email` and `password` returns the PAT in `data.token`. That token is a [session](accounts.md#sessions): it ends after a week without use and thirty days after signing in. Use an authorized evaluation account and keep only the token in `.env`; do not save the password or record the response in a video. The [authentication routes](../backend/routes/api.go) define this contract.

Run:

```sh
npm ci
npm test
npm run build
npm run server
```

In another terminal in the same directory:

```sh
npm run dev
```

Open `http://127.0.0.1:4000`. The backend uses port 4001; both ports must be free.

## 4. Verify the portal

Choose customer A and verify **200**. Sign out, choose B and verify **100**. Repeat after reloading to exercise cached responses. Attempting to change browser parameters must not replace the backend’s locked customer value.

Signing out ends the portal session and removes the iframe. Already-issued tokens may remain valid for up to five minutes; a real integration can record and revoke their JTIs to end delegation earlier. The broker tests verify that request-body input cannot select the customer, dashboard or permissions.

## 5. Connect your product’s authentication

The passwordless A/B buttons are a local demonstration. Do not expose them as production login. Reuse `mintCustomerToken` from `broker.mjs` after authenticating the user and verifying customer membership. Obtain the identifier from the server’s session or database, never from an arbitrary request field.

React requests an embed session from your backend; the SDK receives the token in memory and handles renewal. Remount the component when switching authenticated customers to discard the previous token.

Check every analysis, base query, export and cache path with known answers before using real data. Declaration coverage helps find missing parameters; it cannot prove the semantics of arbitrary SQL.

To repeat the setup in another organization, use a [solution package](solution-packages.md), select destination connections and review before applying. Server and SDK license files are included in the repository and starter; consult them when evaluating an integration.

References: [integration center](integration-center.md), [embedding](embedding.md) and [Studio row access](studio-row-security.md).
