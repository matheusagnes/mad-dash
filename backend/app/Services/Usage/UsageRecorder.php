<?php

namespace App\Services\Usage;

use App\Models\Dashboard;
use App\Models\UsageEvent;
use App\Models\User;
use App\Models\Widget;
use Illuminate\Contracts\Foundation\Application;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * The single write path for `usage_events`.
 *
 * THE RULE this class exists to enforce: analytics must never cost the
 * request anything, and must never be able to break it. So `record()` does no
 * I/O at all — it validates cheaply (feature flag, sampling, known subject),
 * buffers a plain array, and registers ONE terminating callback. Every
 * database and cache touch happens in {@see flush()}, after the response has
 * already gone out, and every one of them is wrapped so a failure degrades to
 * a log line instead of a 500 on a page the user already received.
 *
 * WHY A BUFFER, not `dispatch()->afterResponse()` per event: a dashboard page
 * renders a dozen widgets, and this way one request writes once. It also
 * makes the callback idempotent — the container never clears its terminating
 * callbacks, so on a long-lived worker (Octane) or inside a test that issues
 * several requests, the same closure is invoked again; draining the buffer
 * first means the re-run finds nothing to do instead of duplicating rows.
 * That is why the service is a SINGLETON (see AppServiceProvider).
 *
 * DEDUPE — a viewer opening a dashboard fires `dashboard_view`, and so does
 * every auto-refresh, every tab switch, every back-navigation. Counting those
 * as separate views makes the numbers meaningless, so a view is recorded at
 * most once per `usage.view_dedupe_seconds` per (organization, channel,
 * subject, actor). The actor is the user on the studio channel and the token
 * on the anonymous ones, so two embed visitors never suppress each other. The
 * flag lives in the cache — a set-if-absent, no read-then-write race, and no
 * extra table scan — and a cache outage fails OPEN (record it) because losing
 * analytics silently is worse than counting one view twice.
 *
 * RENDERS are never deduped: repeating a render is real work against a client
 * database, which is exactly what the renders metric is measuring.
 */
class UsageRecorder
{
    /** @var list<array<string, mixed>> */
    private array $pending = [];

    private bool $hooked = false;

    public function __construct(private readonly Application $app) {}

    /**
     * Queue one usage fact. Never throws, never blocks.
     *
     * @param  string  $kind  UsageEvent::KIND_*
     * @param  Model  $subject  the Dashboard or Widget that was looked at
     * @param  string  $channel  UsageEvent::CHANNEL_*
     * @param  ?User  $user  null on the anonymous channels (embed, public)
     * @param  array<string, mixed>  $meta  channel breadcrumbs — never a credential
     */
    public function record(
        string $kind,
        Model $subject,
        string $channel,
        ?User $user = null,
        array $meta = [],
    ): void {
        try {
            if (! self::enabled() || ! $this->sampled($kind)) {
                return;
            }

            $subjectType = self::subjectType($subject);
            $organizationId = (int) ($subject->getAttribute('organization_id') ?? 0);

            // An unknown subject kind, or a subject with no tenant, is not
            // something the summary could ever report on. Drop it silently:
            // this is instrumentation, not a validation boundary.
            if ($subjectType === null || $organizationId === 0 || $subject->getKey() === null) {
                return;
            }

            $this->pending[] = [
                'organization_id' => $organizationId,
                'user_id' => $user?->getKey(),
                'channel' => $channel,
                'kind' => $kind,
                'subject_type' => $subjectType,
                'subject_id' => (int) $subject->getKey(),
                'occurred_at' => now(),
                'meta' => self::scalars($meta),
                // Dedupe input only — deliberately NOT persisted (it can hold
                // a hashed IP, which has no business in an analytics row).
                'actor_key' => self::actorKey($user, $meta),
            ];

            $this->hook();
        } catch (Throwable $exception) {
            // Belt and braces: nothing above should throw, and if it somehow
            // does it must not reach the caller's response.
            self::warn('usage: could not queue event', $exception);
        }
    }

    /**
     * Write everything this request buffered. Called after the response;
     * public so a test (or an artisan tick) can drain deterministically.
     */
    public function flush(): void
    {
        if ($this->pending === []) {
            return;
        }

        // Take the buffer BEFORE writing: a throw mid-loop must not leave
        // rows queued for a re-run that would double-count them.
        $events = $this->pending;
        $this->pending = [];

        foreach ($events as $event) {
            $actorKey = $event['actor_key'];
            unset($event['actor_key']);

            try {
                if ($event['kind'] === UsageEvent::KIND_DASHBOARD_VIEW
                    && ! $this->firstInWindow($event, $actorKey)) {
                    continue;
                }

                UsageEvent::query()->create($event);
            } catch (Throwable $exception) {
                self::warn('usage: could not record event', $exception, [
                    'kind' => $event['kind'],
                    'channel' => $event['channel'],
                ]);
            }
        }
    }

    /** Master switch — `MD_USAGE_ENABLED=false` turns capture off entirely. */
    public static function enabled(): bool
    {
        return (bool) config('mad-dash.usage.enabled', true);
    }

    /** Registers the after-response drain exactly once per instance. */
    private function hook(): void
    {
        if ($this->hooked) {
            return;
        }

        $this->hooked = true;
        $this->app->terminating(fn () => $this->flush());
    }

    /**
     * True when this view opens a new dedupe window. `Cache::add` is the
     * set-if-absent primitive: the first caller in the window gets true, the
     * rest get false, with no read-modify-write gap.
     *
     * @param  array<string, mixed>  $event
     */
    private function firstInWindow(array $event, string $actorKey): bool
    {
        $window = (int) config('mad-dash.usage.view_dedupe_seconds', 60);

        if ($window <= 0) {
            return true;
        }

        $key = 'md:usage:view:'.implode(':', [
            $event['organization_id'],
            $event['channel'],
            $event['subject_type'],
            $event['subject_id'],
            $actorKey,
        ]);

        try {
            return Cache::add($key, 1, $window);
        } catch (Throwable $exception) {
            // Fail OPEN: an unreachable cache must not silently erase usage.
            self::warn('usage: dedupe cache unavailable', $exception);

            return true;
        }
    }

    /** Renders are sampled (`usage.sample_renders`); views never are. */
    private function sampled(string $kind): bool
    {
        if ($kind !== UsageEvent::KIND_WIDGET_RENDER) {
            return true;
        }

        $rate = (float) config('mad-dash.usage.sample_renders', 1.0);

        if ($rate >= 1.0) {
            return true;
        }
        if ($rate <= 0.0) {
            return false;
        }

        return mt_rand(1, 1_000_000) <= (int) round($rate * 1_000_000);
    }

    /** The two subjects usage is reported on; anything else is not tracked. */
    private static function subjectType(Model $subject): ?string
    {
        return match (true) {
            $subject instanceof Dashboard => UsageEvent::SUBJECT_DASHBOARD,
            $subject instanceof Widget => UsageEvent::SUBJECT_WIDGET,
            default => null,
        };
    }

    /**
     * Who is being deduped. A signed-in user is themselves; on the anonymous
     * channels the token identifies the viewer (jti per embed token, row id
     * per public link), and the last resort is the caller's address, hashed
     * so no raw IP ever reaches a cache key.
     *
     * @param  array<string, mixed>  $meta
     */
    private static function actorKey(?User $user, array $meta): string
    {
        if ($user !== null) {
            return 'u'.$user->getKey();
        }

        foreach (['jti', 'linkId'] as $claim) {
            $value = $meta[$claim] ?? null;
            if (is_scalar($value) && (string) $value !== '') {
                return $claim.':'.$value;
            }
        }

        return 'ip:'.substr(hash('sha256', (string) request()?->ip()), 0, 16);
    }

    /**
     * Keeps `meta` a flat bag of scalars: it is a debugging breadcrumb, not a
     * document store, and an accidental model or closure in there would blow
     * up json encoding after the response — the one place nobody is watching.
     *
     * @param  array<string, mixed>  $meta
     * @return array<string, scalar>|null
     */
    private static function scalars(array $meta): ?array
    {
        $clean = [];

        foreach ($meta as $key => $value) {
            if (is_scalar($value)) {
                $clean[$key] = $value;
            }
        }

        return $clean === [] ? null : $clean;
    }

    /** @param array<string, mixed> $context */
    private static function warn(string $message, Throwable $exception, array $context = []): void
    {
        try {
            // The exception CLASS, never its message. A failed insert here is
            // a QueryException, whose message embeds the statement WITH its
            // bindings — and the bindings include `meta`, which carries the
            // embed token's jti on the anonymous channels. The class alone
            // distinguishes "database down" from "bad payload", which is all
            // this warning has ever needed.
            Log::warning($message, $context + ['exception' => $exception::class]);
        } catch (Throwable) {
            // If even logging is broken there is nothing left to do, and the
            // response has already shipped.
        }
    }
}
