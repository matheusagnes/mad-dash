<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Organization;
use App\Models\ScimToken;
use App\Models\SsoConnection;
use App\Models\User;
use App\Services\Auth\OidcService;
use App\Services\Auth\Saml\SamlMetadata;
use App\Services\Auth\Saml\SpKeypair;
use App\Services\Auth\Saml\XmlSecurity;
use App\Services\Auth\Saml\XmlSecurityException;
use App\Services\Auth\SamlService;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Carbon;
use Illuminate\Validation\Rule;

/**
 * Settings › SSO — everything an admin does to wire an identity provider.
 *
 *   GET    /sso/connection            the connection (or nulls + our URLs)
 *   PUT    /sso/connection            create or update it
 *   POST   /sso/connection/metadata   parse pasted IdP metadata → prefill
 *   POST   /sso/connection/keypair    generate the SP keypair
 *   POST   /sso/connection/test       diagnose, and optionally probe a real response
 *   GET    /sso/scim/tokens           the provisioning credentials
 *   POST   /sso/scim/tokens           mint one (shown EXACTLY once)
 *   DELETE /sso/scim/tokens/{id}      revoke, immediately
 *   GET    /sso/members               who is provisioned, and by what
 *
 * ADMIN ONLY, every route. Configuring SSO decides who can log in at all, and
 * minting a SCIM token hands a directory the ability to add and remove people.
 *
 * NOTE ON THE ESCAPE HATCH: nothing here can disable password login. There is
 * no "SSO only" switch, on purpose — a mistyped certificate would otherwise
 * lock every admin out of the instance that holds the certificate field. The
 * console command `mad-dash:sso-disable` is the second door, for when the
 * broken thing is the studio itself.
 */
class SsoAdminController extends ApiController
{
    public function __construct(private readonly SamlService $saml) {}

    public function show(): JsonResponse
    {
        $organization = $this->organization();
        $connection = SsoConnection::forOrganization($organization->id);

        return $this->ok([
            'connection' => $connection?->toApiArray(),
            // Even with nothing configured the screen has to be able to show
            // the URLs the IdP admin needs, so they can be pasted first.
            'urls' => [
                'scimBaseUrl' => SsoConnection::scimBaseUrl(),
                'appUrl' => SsoConnection::baseUrl(),
            ],
            'oidc' => [
                // The instance-level OIDC connection, so one panel can tell
                // the admin which of the two is already live.
                'enabled' => (bool) app(OidcService::class)->enabled(),
            ],
        ]);
    }

    public function update(Request $request): JsonResponse
    {
        $organization = $this->organization();

        $data = $request->validate([
            'enabled' => ['sometimes', 'boolean'],
            'idpEntityId' => ['sometimes', 'nullable', 'string', 'max:1000'],
            'idpSsoUrl' => ['sometimes', 'nullable', 'url', 'max:2000'],
            'idpSloUrl' => ['sometimes', 'nullable', 'url', 'max:2000'],
            'certificates' => ['sometimes', 'array', 'max:5'],
            'certificates.*' => ['string', 'max:20000'],
            'nameIdFormat' => ['sometimes', 'string', 'max:160'],
            'requestBinding' => ['sometimes', Rule::in(SsoConnection::REQUEST_BINDINGS)],
            'wantAssertionsSigned' => ['sometimes', 'boolean'],
            'wantResponseSigned' => ['sometimes', 'boolean'],
            'signAuthnRequests' => ['sometimes', 'boolean'],
            'allowIdpInitiated' => ['sometimes', 'boolean'],
            'clockSkewS' => ['sometimes', 'integer', 'min:0', 'max:'.SsoConnection::MAX_CLOCK_SKEW],
            'jitProvisioning' => ['sometimes', 'boolean'],
            'attributeMap' => ['sometimes', 'array'],
            'attributeMap.email' => ['sometimes', 'nullable', 'string', 'max:255'],
            'attributeMap.name' => ['sometimes', 'nullable', 'string', 'max:255'],
            'attributeMap.groups' => ['sometimes', 'nullable', 'string', 'max:255'],
            'groupRoleMap' => ['sometimes', 'array', 'max:100'],
            'groupRoleMap.*' => [Rule::in(SsoConnection::ASSIGNABLE_ROLES)],
            'defaultRole' => ['sometimes', Rule::in(SsoConnection::ASSIGNABLE_ROLES)],
        ]);

        $connection = SsoConnection::forOrganization($organization->id) ?? new SsoConnection;
        $connection->organization_id = $organization->id;

        $attributes = array_filter([
            'enabled' => $data['enabled'] ?? null,
            'idp_entity_id' => $data['idpEntityId'] ?? null,
            'idp_sso_url' => $data['idpSsoUrl'] ?? null,
            'idp_slo_url' => $data['idpSloUrl'] ?? null,
            'nameid_format' => $data['nameIdFormat'] ?? null,
            'request_binding' => $data['requestBinding'] ?? null,
            'want_assertions_signed' => $data['wantAssertionsSigned'] ?? null,
            'want_response_signed' => $data['wantResponseSigned'] ?? null,
            'sign_authn_requests' => $data['signAuthnRequests'] ?? null,
            'allow_idp_initiated' => $data['allowIdpInitiated'] ?? null,
            'clock_skew_s' => $data['clockSkewS'] ?? null,
            'jit_provisioning' => $data['jitProvisioning'] ?? null,
            'attribute_map' => $data['attributeMap'] ?? null,
            'group_role_map' => $data['groupRoleMap'] ?? null,
            'default_role' => $data['defaultRole'] ?? null,
        ], fn ($value) => $value !== null);

        // Certificates are normalized to bare base64 DER on the way in, so a
        // PEM block pasted out of a terminal and a body copied out of an IdP
        // console end up as the same stored value.
        if (array_key_exists('certificates', $data)) {
            $certificates = [];

            foreach ($data['certificates'] as $raw) {
                $pem = SsoConnection::toPem((string) $raw);

                if ($pem === null) {
                    throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'A certificate could not be read.', 422, [
                        'certificates' => ['invalid'],
                    ]);
                }

                $certificates[] = SsoConnection::toBase64Der($pem);
            }

            $attributes['idp_certificates'] = array_values(array_unique($certificates));
        }

        $connection->fill($attributes)->save();

        return $this->ok($connection->fresh()->toApiArray());
    }

    /** Parses a pasted IdP metadata document and answers with the prefill. */
    public function parseMetadata(Request $request): JsonResponse
    {
        $data = $request->validate([
            'metadata' => ['required', 'string', 'max:'.XmlSecurity::MAX_BYTES],
        ]);

        try {
            $parsed = SamlMetadata::parseIdentityProvider($data['metadata']);
        } catch (XmlSecurityException $e) {
            // Admin-only endpoint: the reason is exactly what makes this
            // usable, and it never contains anything but our own wording.
            throw new ApiException(ErrorCodes::SSO_METADATA_INVALID, $e->getMessage(), 422);
        }

        return $this->ok([
            'idpEntityId' => $parsed['entityId'],
            'idpSsoUrl' => $parsed['ssoUrl'],
            'idpSloUrl' => $parsed['sloUrl'],
            'certificates' => $parsed['certificates'],
            'nameIdFormat' => $parsed['nameIdFormat'],
        ]);
    }

    /** Generates (or rotates) the SP keypair. The private key never leaves the server. */
    public function generateKeypair(): JsonResponse
    {
        $organization = $this->organization();
        $connection = SsoConnection::forOrganization($organization->id) ?? new SsoConnection;
        $connection->organization_id = $organization->id;

        $pair = SpKeypair::generate($organization);

        $connection->forceFill([
            'sp_certificate' => $pair['certificate'],
            'sp_private_key' => $pair['privateKey'],
        ])->save();

        return $this->ok($connection->fresh()->toApiArray());
    }

    /**
     * "Test connection". Two halves: the static checks, and — when the admin
     * pastes a real SAMLResponse captured from their browser — the actual
     * validator, reporting the exact check that refused it.
     */
    public function test(Request $request): JsonResponse
    {
        $organization = $this->organization();
        $connection = SsoConnection::forOrganization($organization->id);

        if ($connection === null) {
            throw new ApiException(ErrorCodes::SSO_DISABLED, 'No SAML connection is configured.', 404);
        }

        $data = $request->validate([
            'samlResponse' => ['sometimes', 'nullable', 'string', 'max:'.XmlSecurity::MAX_BYTES],
        ]);

        $probe = null;
        $response = trim((string) ($data['samlResponse'] ?? ''));

        if ($response !== '') {
            $probe = $this->saml->probe($connection, $response);
        }

        return $this->ok([
            'checks' => $this->saml->diagnose($connection),
            'probe' => $probe,
        ]);
    }

    // ---- SCIM tokens -------------------------------------------------------

    public function tokens(): JsonResponse
    {
        $tokens = ScimToken::query()->with('creator')->latest('id')->get();

        return $this->ok($tokens->map(fn (ScimToken $token) => $token->toApiArray())->all());
    }

    public function mintToken(Request $request): JsonResponse
    {
        $data = $request->validate([
            'name' => ['required', 'string', 'max:80'],
            'ttlDays' => ['sometimes', 'nullable', 'integer', 'min:1', 'max:3650'],
        ]);

        $token = ScimToken::issueFor(
            $this->organization()->id,
            $request->user()->id,
            $data['name'],
            $data['ttlDays'] ?? null,
        );

        // The ONLY time the secret exists outside the client's hands.
        return $this->created($token->toApiArray() + ['token' => $token->plainSecret]);
    }

    public function revokeToken(int $id): JsonResponse
    {
        $token = ScimToken::query()->whereNull('revoked_at')->findOrFail($id);

        // Revoked, never deleted: "which credential provisioned this person"
        // has to survive the rotation.
        $token->revoke();

        return $this->noContent();
    }

    // ---- provisioned members ----------------------------------------------

    /**
     * The members table the SSO panel shows: who is here, what role, and
     * WHERE THEY CAME FROM — local, SAML or SCIM. Paginated, because a
     * directory-backed organization is the one place this list gets long.
     */
    public function members(Request $request): JsonResponse
    {
        $organization = $this->organization();
        $perPage = min(100, max(5, (int) $request->query('perPage', 25)));

        $members = $organization->users()
            ->orderBy('users.name')
            ->paginate($perPage);

        return $this->paginated($members, fn (User $user) => [
            'ulid' => $user->ulid,
            'name' => $user->name,
            'email' => $user->email,
            'role' => $user->pivot->role,
            'source' => $user->pivot->provision_source ?? 'local',
            'externalId' => $user->pivot->external_id,
            'active' => $user->pivot->deactivated_at === null,
            'deactivatedAt' => self::iso($user->pivot->deactivated_at),
            'joinedAt' => self::iso($user->pivot->joined_at),
        ]);
    }

    /** Pivot columns are not cast, so they arrive as raw driver values. */
    private static function iso(mixed $value): ?string
    {
        if ($value === null || $value === '') {
            return null;
        }

        return $value instanceof Carbon ? $value->toIso8601String() : Carbon::parse((string) $value)->toIso8601String();
    }

    private function organization(): Organization
    {
        $organization = app(TenantContext::class)->organization();

        if (! $organization instanceof Organization) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Organization not found.', 404);
        }

        return $organization;
    }
}
