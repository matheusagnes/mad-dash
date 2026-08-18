<?php

namespace App\Http\Controllers\Scim\V2;

use App\Services\Auth\Scim\ScimException;
use App\Services\Auth\Scim\ScimPagination;
use App\Services\Auth\Scim\ScimSchemas;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * The three documents a provisioning client reads before it writes anything:
 * ServiceProviderConfig, ResourceTypes and Schemas.
 *
 * They are still behind the bearer token. The spec permits them unauthenticated,
 * but they would then be an unauthenticated endpoint that confirms mad-dash is
 * running here and which features it has — and no IdP needs them anonymously,
 * because it always has the token before it starts a sync.
 */
class ScimDiscoveryController extends ScimController
{
    public function serviceProviderConfig(): JsonResponse
    {
        return $this->scim(ScimSchemas::serviceProviderConfig());
    }

    public function resourceTypes(Request $request): JsonResponse
    {
        $types = ScimSchemas::resourceTypes();

        return $this->scim(
            (new ScimPagination(1, count($types)))->listResponse($types, count($types)),
        );
    }

    public function resourceType(string $id): JsonResponse
    {
        foreach (ScimSchemas::resourceTypes() as $type) {
            if ($type['id'] === $id) {
                return $this->scim($type);
            }
        }

        throw ScimException::notFound('No such resource type.');
    }

    public function schemas(): JsonResponse
    {
        $schemas = ScimSchemas::schemas();

        return $this->scim(
            (new ScimPagination(1, count($schemas)))->listResponse($schemas, count($schemas)),
        );
    }

    public function schema(string $id): JsonResponse
    {
        foreach (ScimSchemas::schemas() as $schema) {
            if ($schema['id'] === $id) {
                return $this->scim($schema);
            }
        }

        throw ScimException::notFound('No such schema.');
    }
}
