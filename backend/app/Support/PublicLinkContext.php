<?php

namespace App\Support;

/**
 * The verified identity of one public-link request, built by PublicLinkAuth
 * from the row the URL token resolved to and bound into the container (and
 * onto request attributes as `publicLinkContext`).
 *
 * Far thinner than {@see EmbedContext}: a public link carries no locked
 * params, no allow-list and no version pin — it always serves the dashboard's
 * CURRENT published snapshot, and the only params it honors are the
 * dashboard's own filter keys.
 */
final readonly class PublicLinkContext
{
    public function __construct(
        public int $linkId,
        public string $token,
        public int $organizationId,
        public int $dashboardId,
        /** `public_links.ai_enabled` — may this link ask the embedded assistant? */
        public bool $aiEnabled = false,
    ) {}
}
