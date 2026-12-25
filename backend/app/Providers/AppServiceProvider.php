<?php

namespace App\Providers;

use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Metadata\MetadataRepository;
use App\Services\Query\CacheStatsRecorder;
use App\Services\Timelines\TimelineAnnotator;
use App\Services\Timelines\TimelineEventResolver;
use App\Services\Usage\UsageRecorder;
use App\Support\TenantContext;
use Illuminate\Cache\RateLimiting\Limit;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Support\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        // One tenant context per request lifecycle.
        $this->app->scoped(TenantContext::class);

        // Usage capture buffers events and drains them from a single
        // terminating callback, so every caller in a request MUST share the
        // same instance — a fresh recorder per injection would leave each
        // one's buffer unhooked. Singleton, not scoped: the buffer has to
        // survive until after the response, which is when scoped bindings
        // are already being torn down.
        $this->app->singleton(UsageRecorder::class);

        // Cache health counters buffer per (dashboard, day) and drain from
        // their own terminating callback — same contract, same reason: every
        // caller in a request must share one buffer, and it has to survive
        // until after the response.
        $this->app->singleton(CacheStatsRecorder::class);

        // Table metadata is read by several services in the same request (the
        // browse catalog, the preview presenter, the model builder). The
        // repository memoises one map per connection, so every caller MUST
        // share the instance — a fresh one per injection would turn "one
        // request" into one cache round trip per collaborator. Scoped: the
        // memo must not outlive the request, or a write in one request would
        // be invisible to the next on a long-lived worker.
        $this->app->scoped(MetadataRepository::class);

        // Timeline events are resolved ONCE per render request and sliced per
        // widget in PHP; the resolver memoises the organization's event index,
        // so every collaborator must share the instance or a dashboard export
        // would re-read it per cell. Scoped, not singleton: the memo must not
        // outlive the request on a long-lived worker, or a freshly created
        // event would stay invisible.
        $this->app->scoped(TimelineEventResolver::class);
        $this->app->scoped(TimelineAnnotator::class, fn ($app) => new TimelineAnnotator(
            $app->make(TimelineEventResolver::class),
        ));
    }

    public function boot(): void
    {
        $this->registerRateLimiters();

        if (config('mad-dash.go_front')) {
            $this->writeCurrentDocuments();
        }
    }

    /** Go reads only today's form of a dashboard, so the older ones are not written. */
    private function writeCurrentDocuments(): void
    {
        Dashboard::saving(function (Dashboard $dashboard): void {
            $dashboard->layout_json = LayoutDoc::normalize($dashboard->layout_json);
        });
        DashboardVersion::creating(function (DashboardVersion $version): void {
            $snapshot = $version->snapshot;
            $snapshot['layout'] = LayoutDoc::normalize($snapshot['layout'] ?? null);
            foreach (['widgets', 'datasets', 'dataSources'] as $part) {
                $snapshot[$part] = (object) ($snapshot[$part] ?? []); // [] is not an object in JSON
            }
            $version->snapshot = $snapshot;
        });
    }

    /**
     * Named limiters only — inline throttle:N,1 shares its bucket across every
     * route with the same signature, which silently couples unrelated endpoints.
     */
    private function registerRateLimiters(): void
    {
        RateLimiter::for('md-demo', fn (Request $request) => Limit::perMinute(max(1, min(10, (int) config('demo.starts_per_minute', 3))))->by('demo:'.$request->ip()));

        // 5/min per IP is the production default: it is the credential-stuffing
        // budget, and login/register/invitation-accept all share it. It is a
        // knob only so an e2e run (which legitimately signs in several times a
        // minute) can raise it locally — never raise it on a public instance.
        RateLimiter::for('md-auth', fn (Request $request) => Limit::perMinute(
            (int) config('mad-dash.limits.auth_per_minute', 5)
        )->by($request->ip()));

        // Sending an invitation (or resending one) is the only authenticated
        // action that puts mail on the wire on demand — per user, so one
        // admin cannot use the studio as a relay.
        RateLimiter::for('md-invite', fn (Request $request) => Limit::perMinute(10)
            ->by('u'.($request->user()?->id ?? $request->ip())));

        RateLimiter::for('md-connection-test', fn (Request $request) => Limit::perMinute(10)
            ->by('u'.($request->user()?->id ?? $request->ip())));

        RateLimiter::for('md-introspect', fn (Request $request) => Limit::perMinute(10)
            ->by('ds'.($request->route('dataSource')?->id ?? $request->route('datasource') ?? $request->ip())));

        // User-INITIATED heavy queries: running raw SQL, a widget/dataset
        // preview, a field-values lookup. One per deliberate action, each
        // potentially expensive on the client database.
        RateLimiter::for('md-query', fn (Request $request) => Limit::perMinute(60)
            ->by('u'.($request->user()?->id ?? $request->ip())));

        /*
         * Dashboard CELL RENDERS. Deliberately separate from md-query: a render
         * is not one action, it is FAN-OUT — opening a dashboard fires one
         * request per visible cell, and they are cache-backed (QueryCache), so
         * they are nothing like a raw SQL run.
         *
         * The ceiling comes from the product's own caps, not a guess:
         *   MAX_LAYOUT_ITEMS   = 60 cells  → 60 requests for ONE page view
         *   min refresh cadence= 30s       → 2 full refreshes = 120/min steady
         * plus tab switches, filter changes and a second dashboard in another
         * browser tab. 60/min (the old shared bucket) throttles a perfectly
         * ordinary dashboard on open; 300/min cannot be reached by a human but
         * still stops a runaway render loop.
         */
        RateLimiter::for('md-render', fn (Request $request) => Limit::perMinute(300)
            ->by('u'.($request->user()?->id ?? $request->ip())));

        // Global search: one debounced request per keystroke burst, fanning
        // out over five tables — per user, so one heavy typist cannot starve
        // the rest of the organization.
        RateLimiter::for('md-search', fn (Request $request) => Limit::perMinute(30)
            ->by('u'.($request->user()?->id ?? $request->ip())));

        // One token is one viewer, and an embedded dashboard fans out exactly
        // like a studio one (doc + one render per cell). 30/min throttled any
        // embed with more than a handful of widgets on its second page load.
        RateLimiter::for('md-embed', fn (Request $request) => Limit::perMinute(240)
            ->by('jti'.($request->attributes->get('embedJti') ?? $request->ip())));

        // Public links: the token alone would let one leaked URL be hammered
        // from a botnet, and the IP alone would punish everyone behind a NAT
        // reading the same dashboard — so the bucket is token AND IP.
        // Same fan-out as embed. The bucket stays token AND IP for the reasons
        // above; only the ceiling moves, so a NAT full of readers opening a
        // 20-widget dashboard is no longer mistaken for an attack.
        RateLimiter::for('md-public', fn (Request $request) => Limit::perMinute(240)
            ->by('pl'.($request->attributes->get('publicLinkToken') ?? 'anon').'|'.$request->ip()));

        /*
         * MCP Gateway. An external agent building a dashboard is BURSTY by
         * nature — schema, a few run_sql, a preview per widget, then the
         * creates — so the ceiling is generous. It is a runaway-loop backstop,
         * not a pacing mechanism, and the bucket is the TOKEN so one agent
         * cannot starve another (or the human whose account minted it).
         */
        RateLimiter::for('md-mcp', fn (Request $request) => Limit::perMinute(300)
            ->by('mcp'.($request->attributes->get('mcpToken')?->id ?? $request->ip())));

        // SCIM provisioning. A full directory sync is a burst of small writes
        // (one request per user, per group and per membership change), so the
        // ceiling is high — a 2000-seat first import must complete rather than
        // half-provision the company. Bucketed by IP because this limiter runs
        // BEFORE the token is resolved, which is what makes it useful against
        // an unauthenticated flood.
        RateLimiter::for('md-scim', fn (Request $request) => Limit::perMinute(600)->by('scim'.$request->ip()));

        // Assistant turns: each one is a multi-step agent loop against the
        // user's own BYOK credits, so the bucket is per user, not per org.
        RateLimiter::for('md-ai', fn (Request $request) => Limit::perMinute(20)
            ->by('u'.($request->user()?->id ?? $request->ip())));
    }
}
