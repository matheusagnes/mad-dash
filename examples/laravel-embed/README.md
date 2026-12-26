# Laravel session broker and React integration

Copyable integration files for an **existing authenticated Laravel application**.
This is not a standalone ERP or a new login system. Verified with
Laravel 13 / PHP 8.4. The host needs a session-backed `web` route and React.

1. Copy `app/Services/MadDashEmbed.php`, the controller and `config/mad-dash.php`
   into the corresponding host directories. Merge the example route into
   `routes/web.php`; do not replace the host's routes. Keep the web session, CSRF
   and authentication middleware. Configure the rate limit for your product.
2. Add the four `.env.example` settings to the server environment. The API URL
   is the backend origin, without `/api/v1`. The key comes from
   **Settings → Integrations → API keys** in Studio, with the Editor role. After changing configuration, rebuild
   the host's Laravel configuration cache as part of its normal deployment.
3. Adapt the authenticated user's `reportingAccounts()` relation. It must return
   only current memberships allowed to read analytics. Each account stores a
   `mad_dash_customer_id` string matching the dashboard's locked parameter.
   The host sets `active_account_id` in its authenticated session when an account
   is selected. The controller rechecks membership on **every token renewal**.

Example relation (adapt names and access rules to your application's schema):

```php
public function reportingAccounts(): BelongsToMany
{
    return $this->belongsToMany(Account::class)
        ->wherePivot('analytics_enabled', true);
}
```

4. Add `<meta name="csrf-token" content="{{ csrf_token() }}">` to the Blade
   layout that mounts React. Install the SDK from the repository or integration
   starter; the existing customer-portal example shows its local package setup.
   Copy `resources/js/Analytics.jsx` into your frontend and render it with public
   `baseUrl` (Studio origin) and `dashboard` props. The component posts no customer
   identifier or permissions. Do not send the key to React.

```jsx
<Analytics key={`${user.id}:${activeAccount.id}`}
  baseUrl={analytics.baseUrl} dashboard={analytics.dashboard} locale="en" />
```

Unmount analytics on logout and while switching accounts. Mount the new account
only after its authenticated session update succeeds. The SDK caches short-lived
tokens in memory, so changing props on an old scope is insufficient. Previously
issued tokens can remain valid for up to 300 seconds; earlier revocation requires
the host to retain and revoke token JTIs through mad-dash.

5. Allow the ERP's site in the dashboard's **Share → Embed**, or in
   `MD_EMBED_ALLOWED_ORIGINS` of mad-dash for all of them. A same-origin
   React/Laravel host is assumed here. Cross-origin SPA cookie and CSRF
   configuration is a separate authentication setup.
   If the pages of the ERP send a `Content-Security-Policy`, add the address of
   mad-dash to `frame-src`. Nothing else is needed: the SDK is part of your own
   build, and the iframe asks its own server.
6. Copy `tests/Feature/MadDashEmbedTest.php` into the host's tests and run
   `php artisan test --filter=MadDashEmbedTest` with an isolated test database.
   The test creates its own example membership tables and fakes upstream HTTP.
   It checks account A/B, forged body input, revoked/foreign membership and error
   response projection. Laravel's test environment bypasses CSRF; these tests do
   not certify browser CSRF behavior or the host's own login and account policy.

These exact tests passed in Laravel 13 with PHP 8.4 on 2026-12-25. The
complete two-customer fixture and SQL are in `docs/customer-embed.en.md` and
`docs/customer-embed.pt-BR.md`. Expected paid totals: customer A **200**, customer
B **100**. Declare and actually filter on `:customer` in every analysis. Verify
both scopes, cached refreshes and attempted parameter changes with real requests.

The broker returns only `token` and `expiresIn`, pins the published version,
locks the customer value and allows no adjustable parameters. Upstream failures
return a generic 503 without credentials or debugging content.

Source and SDK licensing follows the bundled `LICENSE` (AGPL-3.0-or-later).
