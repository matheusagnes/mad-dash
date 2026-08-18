<?php

namespace App\Support;

use App\Models\Organization;
use Illuminate\Support\Str;

/**
 * Slug minting for new organizations — shared by registration and the SSO
 * first-login path so both collide-and-retry the same way.
 *
 * Soft-deleted organizations are included in the uniqueness check: the column
 * carries a plain unique index, so a slug freed only by a soft delete would
 * still blow up on insert.
 */
class OrganizationSlug
{
    public static function unique(string $name): string
    {
        $base = Str::slug($name) ?: 'org';
        $slug = $base;

        while (Organization::withTrashed()->where('slug', $slug)->exists()) {
            $slug = $base.'-'.Str::lower(Str::random(4));
        }

        return $slug;
    }
}
