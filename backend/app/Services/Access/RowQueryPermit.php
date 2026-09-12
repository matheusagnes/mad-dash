<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Services\Semantic\CompiledQuery;
use App\Support\ErrorCodes;

/** In-process permit: immutable scope, statement and positional bindings. */
final readonly class RowQueryPermit
{
    private function __construct(
        private string $accessFingerprint,
        private CompiledQuery $query,
    ) {}

    public static function issue(ResolvedRowAccess $access, CompiledQuery $query): self
    {
        if ($query->rowScopeFingerprint !== $access->scope->fingerprint) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'The query was not compiled with the current row scope.', 403);
        }

        return new self($access->fingerprint, $query);
    }

    public function allows(ResolvedRowAccess $access, string $sql, array $bindings): bool
    {
        return $this->accessFingerprint === $access->fingerprint
            && $this->query->sql === $sql && $this->query->bindings === $bindings;
    }
}
