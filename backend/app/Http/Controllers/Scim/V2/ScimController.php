<?php

namespace App\Http\Controllers\Scim\V2;

use App\Models\Organization;
use App\Services\Auth\Scim\ScimException;
use App\Services\Auth\Scim\ScimPagination;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Routing\Controller;

/**
 * Shared plumbing for the SCIM channel.
 *
 * It deliberately does NOT extend `ApiController`: that base enforces the
 * `{data, meta?}` envelope every other endpoint answers with, and a SCIM
 * client would choke on it. The two channels have different contracts with
 * different consumers, so they get different base classes rather than a flag.
 *
 * ETAGS. RFC 7644 §3.14 makes concurrency control optional but expects a
 * server that advertises `etag.supported` to honour `If-Match` on writes and
 * `If-None-Match` on reads. We do both: `If-Match` on a stale version is a
 * 412 (which is what stops two overlapping syncs from clobbering each other),
 * and `If-None-Match` on a current version is a 304 with no body (which is
 * what stops a large directory re-downloading every user every cycle).
 */
abstract class ScimController extends Controller
{
    protected function organization(Request $request): Organization
    {
        $organization = $request->attributes->get('scimOrganization');

        if (! $organization instanceof Organization) {
            throw ScimException::unauthorized();
        }

        return $organization;
    }

    /**
     * @param  array<string, mixed>|null  $body
     * @param  array<string, string>  $headers
     */
    protected function scim(?array $body, int $status = 200, array $headers = []): JsonResponse
    {
        if ($body === null) {
            return new JsonResponse(null, $status, $headers);
        }

        // JSON_UNESCAPED_SLASHES keeps `$ref` URLs readable in a sync log.
        return new JsonResponse(
            $body,
            $status,
            $headers + ['Content-Type' => 'application/scim+json'],
            JsonResponse::DEFAULT_ENCODING_OPTIONS | JSON_UNESCAPED_SLASHES,
        );
    }

    /**
     * The request body, as an object.
     *
     * @return array<string, mixed>
     *
     * @throws ScimException
     */
    protected function payload(Request $request): array
    {
        $body = $request->json()->all();

        if (! is_array($body) || $body === [] || array_is_list($body)) {
            throw ScimException::invalidSyntax('The request body must be a JSON object.');
        }

        return $body;
    }

    protected function pagination(Request $request): ScimPagination
    {
        return ScimPagination::fromRequest(
            $request->query('startIndex') === null ? null : (string) $request->query('startIndex'),
            $request->query('count') === null ? null : (string) $request->query('count'),
        );
    }

    /**
     * `If-Match` on a write. Absent means "no opinion", which is what most
     * provisioning clients send.
     *
     * @throws ScimException
     */
    protected function assertIfMatch(Request $request, string $currentVersion): void
    {
        $header = trim((string) $request->header('If-Match', ''));

        if ($header === '' || $header === '*') {
            return;
        }

        foreach (explode(',', $header) as $candidate) {
            if ($this->versionsMatch(trim($candidate), $currentVersion)) {
                return;
            }
        }

        throw ScimException::preconditionFailed();
    }

    /** Whether a conditional GET can answer 304. */
    protected function matchesIfNoneMatch(Request $request, string $currentVersion): bool
    {
        $header = trim((string) $request->header('If-None-Match', ''));

        if ($header === '') {
            return false;
        }

        if ($header === '*') {
            return true;
        }

        foreach (explode(',', $header) as $candidate) {
            if ($this->versionsMatch(trim($candidate), $currentVersion)) {
                return true;
            }
        }

        return false;
    }

    /**
     * Weak comparison (RFC 7232 §2.3.2): `W/"abc"` and `"abc"` are the same
     * entity as far as a SCIM client is concerned, and clients are
     * inconsistent about which form they echo back.
     */
    private function versionsMatch(string $candidate, string $current): bool
    {
        $strip = static fn (string $value): string => trim(preg_replace('/^W\//i', '', trim($value)) ?? '', '"');

        return $strip($candidate) === $strip($current);
    }
}
