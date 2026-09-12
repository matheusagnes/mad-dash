# Laravel session broker and React integration

Copyable integration files for an **existing authenticated Laravel application**.
This is not a standalone ERP or a new login system. Verified with the repository's
Laravel 13 / PHP 8.4 runtime. The host needs a session-backed `web` route and React.

1. Copy `app/Services/MadDashEmbed.php`, the controller and `config/mad-dash.php`
   into the corresponding host directories. Merge the example route into
   `routes/web.php`; do not replace the host's routes. Keep the web session, CSRF
   and authentication middleware. Configure the rate limit for your product.
2. Add the four `.env.example` settings to the server environment. The API URL
   is the backend origin, without `/api/v1`. Use a server-side editor/admin PAT
   authorized for the published dashboard. After changing configuration, rebuild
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
   identifier or permissions. Do not send the PAT to React.

```jsx
<Analytics key={`${user.id}:${activeAccount.id}`}
  baseUrl={analytics.baseUrl} dashboard={analytics.dashboard} locale="en" />
```

Unmount analytics on logout and while switching accounts. Mount the new account
only after its authenticated session update succeeds. The SDK caches short-lived
tokens in memory, so changing props on an old scope is insufficient. Previously
issued tokens can remain valid for up to 300 seconds; earlier revocation requires
the host to retain and revoke token JTIs through mad-dash.

5. Allow the ERP's parent origin in `VITE_EMBED_ALLOWED_ORIGINS` on the mad-dash
   frontend, keeping the Studio origin for previews. Rebuild that frontend after
   changes. A same-origin React/Laravel host is assumed here. Cross-origin SPA
   cookie and CSRF configuration is a separate authentication setup.
6. Copy `tests/Feature/MadDashEmbedTest.php` into the host's tests and run
   `php artisan test --filter=MadDashEmbedTest` with an isolated test database.
   The test creates its own example membership tables and fakes upstream HTTP.
   It checks account A/B, forged body input, revoked/foreign membership and error
   response projection. Laravel's test environment bypasses CSRF; these tests do
   not certify browser CSRF behavior or the host's own login and account policy.

The repository runs these exact tests through `LaravelEmbedExampleTest`. The
complete two-customer fixture and SQL are in `docs/customer-embed.en.md` and
`docs/customer-embed.pt-BR.md`. Expected paid totals: customer A **200**, customer
B **100**. Declare and actually filter on `:customer` in every analysis. Verify
both scopes, cached refreshes and attempted parameter changes with real requests.

The broker returns only `token` and `expiresIn`, pins the published version,
locks the customer value and allows no adjustable parameters. Upstream failures
return a generic 503 without credentials or debugging content.

Source and SDK licensing follows the bundled `LICENSE` (AGPL-3.0-or-later).
