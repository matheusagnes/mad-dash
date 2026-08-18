<?php

namespace App\Console\Commands\Concerns;

use App\Models\Organization;

/**
 * `--org=` for console commands that act on one tenant.
 *
 * Accepts a slug or a ULID. When the flag is absent AND the installation has
 * exactly one organization it resolves to that one — which is every
 * single-tenant self-host, i.e. most of them, and saves typing a slug the
 * operator would have to look up. With several organizations the flag is
 * required and the error lists the slugs, because guessing which tenant to
 * write to is not a decision a command may make on its own.
 */
trait ResolvesOrganization
{
    protected function resolveOrganization(?string $reference): ?Organization
    {
        $reference = trim((string) $reference);

        if ($reference === '') {
            $organizations = Organization::query()->orderBy('id')->limit(2)->get();

            if ($organizations->count() === 1) {
                return $organizations->first();
            }

            $this->error($organizations->isEmpty()
                ? 'No organizations exist yet.'
                : 'Several organizations exist — pass --org=<slug>: '.$this->organizationSlugs());

            return null;
        }

        $organization = Organization::query()
            ->where('slug', $reference)
            ->orWhere('ulid', $reference)
            ->first();

        if ($organization === null) {
            $this->error("No organization matches '$reference'. Known slugs: ".$this->organizationSlugs());
        }

        return $organization;
    }

    private function organizationSlugs(): string
    {
        return Organization::query()->orderBy('slug')->limit(20)->pluck('slug')->implode(', ');
    }
}
