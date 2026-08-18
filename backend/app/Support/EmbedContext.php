<?php

namespace App\Support;

/**
 * The verified identity of one embed request, built by EmbedTokenAuth from
 * the JWT claims and bound into the container (and onto request attributes as
 * `embedContext`). Everything downstream — scope guard, CORS allowlist,
 * param locking, audit — reads from here, never from the raw token.
 */
final readonly class EmbedContext
{
    /**
     * @param  ?int  $versionId  pinned dashboard_versions.id; null = follow published
     * @param  array<string, mixed>  $lockedParams  claim `params` — merged LAST, inoverridable
     * @param  list<string>  $allowedParams  claim `allow` — the only request params accepted
     * @param  bool  $aiEnabled  claim `ai` — may this token ask the embedded assistant?
     */
    public function __construct(
        public string $jti,
        public int $organizationId,
        public int $dashboardId,
        public string $dashboardUlid,
        public ?int $versionId,
        public array $lockedParams,
        public array $allowedParams,
        public ?string $subject,
        public bool $aiEnabled = false,
    ) {}
}
