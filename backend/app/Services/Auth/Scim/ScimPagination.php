<?php

namespace App\Services\Auth\Scim;

/**
 * SCIM pagination, which is 1-BASED — `startIndex=1` is the first resource,
 * not the second. Off-by-one here means a directory that walks a page short
 * on every sync and quietly stops seeing the last user.
 *
 * `count=0` is legal and meaningful: the spec uses it to ask for the total
 * without the resources, and Entra ID relies on it while sizing a sync.
 */
class ScimPagination
{
    public const DEFAULT_COUNT = 100;

    public const MAX_COUNT = 200;

    public function __construct(
        public readonly int $startIndex,
        public readonly int $count,
    ) {}

    public static function fromRequest(?string $startIndex, ?string $count): self
    {
        $start = is_numeric($startIndex) ? (int) $startIndex : 1;
        // "A value less than 1 SHALL be interpreted as 1." — RFC 7644 §3.4.2.4
        $start = max(1, $start);

        if ($count === null || ! is_numeric($count)) {
            $perPage = (int) config('mad-dash.sso.scim.page_size', self::DEFAULT_COUNT);
        } else {
            $perPage = (int) $count;
        }

        // Negative is interpreted as zero; the ceiling is ours, and it is what
        // keeps an unbounded query out of a shared instance.
        $perPage = max(0, min(self::MAX_COUNT, $perPage));

        return new self($start, $perPage);
    }

    public function offset(): int
    {
        return $this->startIndex - 1;
    }

    /**
     * The ListResponse envelope. `itemsPerPage` reports what was RETURNED,
     * not what was asked for — that is what lets a client detect the last page.
     *
     * @param  list<array<string, mixed>>  $resources
     * @return array<string, mixed>
     */
    public function listResponse(array $resources, int $total): array
    {
        return [
            'schemas' => [ScimSchemas::LIST_RESPONSE],
            'totalResults' => $total,
            'startIndex' => $this->startIndex,
            'itemsPerPage' => count($resources),
            'Resources' => $resources,
        ];
    }
}
