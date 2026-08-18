<?php

namespace App\Services\Auth\Scim;

use Illuminate\Http\JsonResponse;
use RuntimeException;

/**
 * A SCIM error, in SCIM's own envelope.
 *
 * The `/scim/v2` channel deliberately does NOT use the `{error:{code,…}}`
 * envelope the rest of the API uses. Its client is Okta/Entra/Google, not our
 * SPA, and those clients parse RFC 7644 §3.12 — `schemas`, `status` as a
 * STRING, and a `scimType` from the spec's fixed vocabulary. Getting that
 * shape wrong is the difference between "Okta shows the admin what is wrong"
 * and "Okta shows a generic sync failure".
 */
class ScimException extends RuntimeException
{
    public const SCHEMA = 'urn:ietf:params:scim:api:messages:2.0:Error';

    public function __construct(
        public readonly int $status,
        string $detail,
        public readonly ?string $scimType = null,
    ) {
        parent::__construct($detail);
    }

    public static function invalidFilter(string $detail): self
    {
        return new self(400, $detail, 'invalidFilter');
    }

    public static function invalidValue(string $detail): self
    {
        return new self(400, $detail, 'invalidValue');
    }

    public static function invalidSyntax(string $detail): self
    {
        return new self(400, $detail, 'invalidSyntax');
    }

    public static function notFound(string $detail = 'Resource not found.'): self
    {
        return new self(404, $detail);
    }

    public static function uniqueness(string $detail): self
    {
        return new self(409, $detail, 'uniqueness');
    }

    public static function mutability(string $detail): self
    {
        return new self(400, $detail, 'mutability');
    }

    public static function preconditionFailed(string $detail = 'The resource changed since it was read.'): self
    {
        return new self(412, $detail);
    }

    public static function unauthorized(): self
    {
        return new self(401, 'Invalid or revoked SCIM token.');
    }

    public function toResponse(): JsonResponse
    {
        $body = [
            'schemas' => [self::SCHEMA],
            'status' => (string) $this->status,
        ];

        if ($this->scimType !== null) {
            $body['scimType'] = $this->scimType;
        }

        $body['detail'] = $this->getMessage();

        return new JsonResponse($body, $this->status, ['Content-Type' => 'application/scim+json']);
    }
}
