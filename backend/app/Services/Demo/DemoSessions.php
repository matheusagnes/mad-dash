<?php

namespace App\Services\Demo;

use App\Exceptions\ApiException;
use App\Models\DemoSession;
use App\Models\Organization;
use App\Models\User;
use App\Services\Onboarding\BusinessSampleInstaller;
use App\Services\Query\QueryCache;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;
use Throwable;

class DemoSessions
{
    public function runtimeSupported(): bool
    {
        return PHP_OS_FAMILY === 'Linux' && function_exists('posix_setrlimit') && is_executable(PHP_BINDIR.'/php');
    }

    public function minutes(): int
    {
        return max(5, min(120, (int) config('demo.minutes', 30)));
    }

    public function start(string $locale, ?DemoSession $previous = null): array
    {
        abort_unless(config('demo.enabled'), 404);
        if (! $this->runtimeSupported()) {
            throw new ApiException(ErrorCodes::SERVICE_NOT_READY, 'The public demo requires Linux with the bounded PHP query worker.', 503);
        }
        // One capacity decision per shared cache, across web replicas.
        $lock = Cache::lock('demo:provision', 60);
        if (! $lock->get()) {
            throw new ApiException(ErrorCodes::RATE_LIMIT_EXCEEDED, 'Another example is being prepared. Please try again shortly.', 429, ['reason' => 'demo_busy']);
        }
        $path = null;
        $principal = Auth::user();
        $context = app(TenantContext::class)->organization();
        try {
            $this->prune(10);
            if (DemoSession::count() - ($previous === null ? 0 : 1) >= max(1, min(500, (int) config('demo.max_sessions', 50)))) {
                throw new ApiException(ErrorCodes::RATE_LIMIT_EXCEEDED, 'The demonstration is at capacity. Please try again later.', 429, ['reason' => 'demo_capacity']);
            }

            return DB::transaction(function () use ($locale, $previous, &$path) {
                if ($previous !== null) {
                    $previous = DemoSession::lockForUpdate()->find($previous->id);
                    if (! $previous || $previous->expires_at->isPast()) {
                        throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'Start a new demonstration session.', 401, ['reason' => 'demo_expired']);
                    }
                }
                $identity = strtolower((string) Str::ulid());
                $expires = now()->addMinutes($this->minutes());
                $organization = Organization::create([
                    'name' => 'Demo', 'slug' => 'demo-'.$identity, 'settings' => ['locale' => $locale],
                ]);
                $user = new User([
                    'name' => match ($locale) {
                        'pt-BR' => 'Visitante', 'es' => 'Visitante', default => 'Visitor'
                    },
                    'email' => $identity.'@demo.invalid', 'password' => Str::random(64),
                    'locale' => $locale, 'current_organization_id' => $organization->id,
                ]);
                $user->demo_expires_at = $expires;
                $user->save();
                $organization->users()->attach($user->id, ['role' => 'editor', 'joined_at' => now()]);
                Auth::setUser($user);
                app(TenantContext::class)->set($organization);
                $sample = app(BusinessSampleInstaller::class)->install($organization, $user, $locale);
                $path = $sample['dataSource']->database;
                $session = DemoSession::create([
                    'user_id' => $user->id, 'organization_id' => $organization->id,
                    'database_path' => $path, 'dashboard_ulid' => $sample['dashboard']->ulid, 'expires_at' => $expires,
                ]);
                $token = $user->createToken('demo', ['*'], $expires)->plainTextToken;
                if ($previous !== null) {
                    // A failed replacement leaves the original session usable.
                    $previous->update(['expires_at' => now()]);
                    User::whereKey($previous->user_id)->update(['demo_expires_at' => now()]);
                    User::findOrFail($previous->user_id)->tokens()->delete();
                }

                return ['token' => $token, 'user' => $user->toSafeArray() + ['demo' => $session->toSafeArray()], 'demo' => $session->toSafeArray()];
            });
        } catch (Throwable $exception) {
            if ($path !== null && is_file($path)) {
                unlink($path);
            }
            throw $exception;
        } finally {
            if ($principal) {
                Auth::setUser($principal);
            } else {
                Auth::forgetUser();
            }
            $context ? app(TenantContext::class)->set($context) : app(TenantContext::class)->clear();
            $lock->release();
        }
    }

    /** Only registry-owned, expired demo accounts; ordinary organizations never qualify. */
    public function prune(int $limit = 100): int
    {
        $count = 0;
        foreach (DemoSession::where('expires_at', '<=', now())->orderBy('id')->limit($limit)->get() as $candidate) {
            DB::transaction(function () use ($candidate, &$count) {
                $session = DemoSession::lockForUpdate()->find($candidate->id);
                if (! $session || $session->expires_at->isFuture()) {
                    return;
                }
                $user = User::find($session->user_id);
                if (! $user || $user->demo_expires_at === null || $user->demo_expires_at->isFuture()
                    || $user->current_organization_id !== $session->organization_id
                    || $user->organizations()->count() !== 1) {
                    return;
                }
                // The path comes from provisioning, never from editable connection settings.
                // Refuse links or unexpected names; pruning must never follow a replacement file.
                $path = $session->database_path;
                $directory = rtrim((string) (config('mad-dash.security.sqlite_root') ?: storage_path('app')), DIRECTORY_SEPARATOR).'/demo/business';
                if (dirname($path) !== $directory || ! preg_match('/^[a-f0-9-]{36}\.sqlite$/D', basename($path)) || is_link($path)) {
                    throw new \RuntimeException('Demo file ownership could not be verified.');
                }
                if (is_file($path) && ! unlink($path)) {
                    throw new \RuntimeException('The expired demo file could not be removed.');
                }
                // Database cascades do not invoke model hooks. Remove the
                // forever key indexes as well as their cached query results.
                $cache = app(QueryCache::class);
                foreach (['widgets' => 'forgetWidget', 'datasets' => 'forgetDataset', 'data_sources' => 'forgetDataSource'] as $table => $method) {
                    foreach (DB::table($table)->where('organization_id', $session->organization_id)->pluck('id') as $id) {
                        $cache->$method((int) $id);
                    }
                }
                $user->tokens()->delete();
                // Most content cascades from the organization; traffic logs intentionally
                // have no FK, so clear the known organization-scoped logs explicitly.
                foreach (['query_runs'] as $table) {
                    if (Schema::hasTable($table) && Schema::hasColumn($table, 'organization_id')) {
                        DB::table($table)->where('organization_id', $session->organization_id)->delete();
                    }
                }
                Organization::withTrashed()->whereKey($session->organization_id)->forceDelete();
                $user->delete();
                $count++;
            });
        }

        return $count;
    }
}
