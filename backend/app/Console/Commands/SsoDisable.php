<?php

namespace App\Console\Commands;

use App\Models\Organization;
use App\Models\SsoConnection;
use Illuminate\Console\Command;

/**
 * THE ESCAPE HATCH.
 *
 * mad-dash never disables password login when SSO is switched on — that is
 * the primary guarantee, and it is enforced by the absence of any "SSO only"
 * setting rather than by a flag somebody could flip. An admin with a local
 * password can always reach `/auth/login`, whatever state the SAML connection
 * is in, and `SsoLockoutTest` pins it.
 *
 * This command is the SECOND door, for the case the first one does not cover:
 * the studio itself is unreachable or the settings screen cannot be loaded,
 * and a broken connection needs to be switched off from a shell on the host.
 * It only ever REMOVES a way in — it can neither create a login nor change a
 * role — so having it available on the console is not a privilege escalation.
 *
 *   php artisan mad-dash:sso-disable                 # every organization
 *   php artisan mad-dash:sso-disable --org=acme-bi   # one, by slug or ULID
 *   php artisan mad-dash:sso-disable --list          # show, change nothing
 */
class SsoDisable extends Command
{
    protected $signature = 'mad-dash:sso-disable
        {--org= : Organization slug or ULID; omit to act on every organization}
        {--list : Only report the current state}';

    protected $description = 'Turn SAML single sign-on off (password login is never affected)';

    public function handle(): int
    {
        $query = SsoConnection::query()->withoutGlobalScopes()->with('organization');

        if ($slug = $this->option('org')) {
            $organization = Organization::query()
                ->where('slug', $slug)
                ->orWhere('ulid', $slug)
                ->first();

            if ($organization === null) {
                $this->error('No organization matches "'.$slug.'".');

                return self::FAILURE;
            }

            $query->where('organization_id', $organization->id);
        }

        $connections = $query->get();

        if ($connections->isEmpty()) {
            $this->info('No SAML connection is configured.');

            return self::SUCCESS;
        }

        $rows = $connections->map(fn (SsoConnection $connection): array => [
            $connection->organization?->slug ?? '—',
            $connection->ulid,
            $connection->enabled ? 'enabled' : 'disabled',
        ])->all();

        $this->table(['organization', 'connection', 'state'], $rows);

        if ($this->option('list')) {
            return self::SUCCESS;
        }

        $disabled = 0;

        foreach ($connections as $connection) {
            if ($connection->enabled) {
                $connection->forceFill(['enabled' => false])->save();
                $disabled++;
            }
        }

        $this->info($disabled === 0
            ? 'Nothing to do — every connection was already disabled.'
            : $disabled.' connection(s) disabled. Password login was never affected and still works.');

        return self::SUCCESS;
    }
}
