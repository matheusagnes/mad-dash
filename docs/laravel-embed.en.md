---
title: "Customer dashboards in Laravel and React"
description: "Connect your ERP's authenticated session to a scoped dashboard, with a copyable Laravel broker."
lang: en
---

# Customer dashboards in Laravel and React

Use your existing login to open a customer's dashboard inside the ERP. Laravel
selects the account and requests the short-lived token; React renders the report.
The outcome to verify is **200 for customer A and 100 for customer B**, using
the six-row fictional fixture in the [customer walkthrough](customer-embed.en.md).

## Prepare one published report

Complete steps 1 and 2 of that walkthrough: import the CSV, create the SQL analysis
with `WHERE customer_id = :customer AND status = 'paid'`, declare its text parameter,
publish the dashboard and compare the two customers in the integration center.
Every analysis must actually filter rows using the locked parameter.

Use your own evaluation installation. The temporary public demo disables external
integration. The existing [React/Node portal](customer-embed.en.md) remains the
standalone runnable option; the Laravel files below integrate into an existing app.

## Add the Laravel endpoint

Download the [Laravel and React integration files](../examples/laravel-embed/README.md).
The archive includes a controller, token service, configuration, web route,
React component, tests and complete setup instructions. They were checked with
Laravel 13 / PHP 8.4; your application's account and authorization model still needs
the explicit adaptation described in the README.

- Copy the service, controller and configuration. Merge the route into `routes/web.php`.
- Create a key with the **Editor** role in **Settings → Integrations → API keys**.
- Set `MAD_DASH_API_URL`, `MAD_DASH_API_KEY`, `MAD_DASH_DASHBOARD` and
  `MAD_DASH_CUSTOMER_PARAMETER` on the server. The key never goes into a `VITE_`
  variable or browser configuration.
- Implement `reportingAccounts()` on the authenticated user to return current,
  authorized memberships. Store the corresponding BI identifier on each account
  as `mad_dash_customer_id`.
- Keep the active account in the authenticated session as `active_account_id`.
  The controller checks its membership again for every request. Body/query fields
  cannot replace the customer, dashboard, permissions or publication mode.

The endpoint accepts an empty `POST /analytics/session` and returns only a token
and its lifetime, with `Cache-Control: no-store, private`. The broker locks the
customer parameter, uses a 300-second lifetime and pins the published dashboard.
Timeouts and invalid upstream responses produce a generic 503.

## Mount it in React

Keep Laravel's web authentication and CSRF middleware. Add the Blade CSRF meta tag
from the README; the included React component sends it with same-origin cookies.
Use the SDK from the integration starter or repository, and supply the public
Studio origin and dashboard ULID as component props.

Allow the ERP's origin in `VITE_EMBED_ALLOWED_ORIGINS` on the mad-dash frontend,
then rebuild it. Include the Studio origin for previews. This example assumes
React and Laravel share an origin; it does not configure cross-origin SPA login.

When changing accounts, unmount the old report, confirm the server's account
switch, and mount a fresh component keyed by user and account. Unmount on logout.
Already-issued tokens can remain valid for up to five minutes; immediate expiry
requires tracking and revoking their JTIs separately.

## Verify the result before real customer data

Run the included feature tests against an isolated test database. They exercise
the actual controller with fake upstream HTTP, including forged input and revoked
membership. Then use real sessions for A and B: verify 200 and 100, reload, attempt
to change the browser filter, revoke one membership and confirm new token requests
are refused. Test the host's actual CSRF and logout behavior too.

For the next customer workspace, follow [solution packages](solution-packages.md).
For definitions and rollout order, see [the ERP dashboard task](erp-dashboard.en.md).

Implementation references: Laravel's [HTTP client](https://laravel.com/docs/13.x/http-client),
[CSRF protection](https://laravel.com/docs/13.x/csrf) and
[relationship filtering](https://laravel.com/docs/13.x/eloquent-relationships),
plus the mad-dash [embedding contract](embedding.md).
