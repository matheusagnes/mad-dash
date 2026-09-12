<?php

namespace App\Services\Access;

use App\Services\Semantic\TableRowScope;
use App\Support\Json;

/** Internal result of fresh principal/source resolution; never deserialize HTTP input. */
final readonly class ResolvedRowAccess
{
    public string $fingerprint;

    public function __construct(
        public int $organizationId,
        public int $dataSourceId,
        public int $userId,
        public TableRowScope $scope,
        public string $connectionFingerprint,
        public ?string $storageRevision = null,
    ) {
        $identity = [$organizationId, $dataSourceId, $userId, $scope->fingerprint, $connectionFingerprint];
        if ($storageRevision !== null) {
            $identity[] = $storageRevision;
        }
        $this->fingerprint = Json::hash($identity);
    }
}
