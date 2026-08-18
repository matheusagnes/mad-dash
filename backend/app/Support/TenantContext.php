<?php

namespace App\Support;

use App\Models\Organization;

// Request-scoped holder for the resolved organization. Set once by the
// ResolveOrganization middleware (or EmbedTokenAuth); read by the
// BelongsToOrganization global scope. Never resolved lazily from auth() so
// queue jobs and tests can set it explicitly.
class TenantContext
{
    private ?Organization $organization = null;

    public function set(Organization $organization): void
    {
        $this->organization = $organization;
    }

    public function clear(): void
    {
        $this->organization = null;
    }

    public function organization(): ?Organization
    {
        return $this->organization;
    }

    public function organizationId(): ?int
    {
        return $this->organization?->id;
    }
}
