<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Str;

/**
 * One organization's SAML 2.0 federation, plus the directory mapping SCIM
 * shares with it.
 *
 * WHAT IS AND IS NOT FILLABLE — everything a settings form legitimately edits
 * is fillable; `sp_private_key` is not, because it is written exactly once
 * when the keypair is generated and must never be rewritten (let alone
 * *read*) through a mass-assigned payload. `toApiArray()` therefore cannot
 * leak it either.
 *
 * URLs — the SP entity id IS the metadata URL, which is the convention every
 * IdP admin console expects, and it embeds this row's ULID so that an
 * IdP-initiated POST (no session, no header, no query) still resolves to
 * exactly one tenant.
 */
class SsoConnection extends Model
{
    use BelongsToOrganization;
    use HasUlid;

    /** Roles the IdP may assign. `owner` is deliberately absent — see RoleMapper. */
    public const ASSIGNABLE_ROLES = ['admin', 'editor', 'viewer'];

    /** Bindings we can send an AuthnRequest over. */
    public const REQUEST_BINDINGS = ['redirect', 'post'];

    /** Hard ceiling on the configurable clock skew, in seconds. */
    public const MAX_CLOCK_SKEW = 300;

    /** SAML attribute names assumed when the admin maps nothing. */
    public const DEFAULT_ATTRIBUTE_MAP = [
        'email' => 'http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress',
        'name' => 'http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name',
        'groups' => 'http://schemas.microsoft.com/ws/2008/06/identity/claims/groups',
    ];

    protected $fillable = [
        'enabled',
        'idp_entity_id',
        'idp_sso_url',
        'idp_slo_url',
        'idp_certificates',
        'nameid_format',
        'request_binding',
        'want_assertions_signed',
        'want_response_signed',
        'sign_authn_requests',
        'allow_idp_initiated',
        'clock_skew_s',
        'jit_provisioning',
        'attribute_map',
        'group_role_map',
        'default_role',
    ];

    /** The private key never leaves the server, not even into an array cast. */
    protected $hidden = ['sp_private_key'];

    protected function casts(): array
    {
        return [
            'enabled' => 'boolean',
            'idp_certificates' => 'array',
            'attribute_map' => 'array',
            'group_role_map' => 'array',
            'want_assertions_signed' => 'boolean',
            'want_response_signed' => 'boolean',
            'sign_authn_requests' => 'boolean',
            'allow_idp_initiated' => 'boolean',
            'clock_skew_s' => 'integer',
            'jit_provisioning' => 'boolean',
            // APP_KEY at rest, like a data source password.
            'sp_private_key' => 'encrypted',
            'last_login_at' => 'datetime',
        ];
    }

    /** The connection for one organization, ignoring the request's tenant. */
    public static function forOrganization(int $organizationId): ?self
    {
        return self::query()
            ->withoutGlobalScopes()
            ->where('organization_id', $organizationId)
            ->first();
    }

    /** Resolves the ACS/metadata path segment back to a connection. */
    public static function findByUlid(string $ulid): ?self
    {
        return self::query()->withoutGlobalScopes()->where('ulid', $ulid)->first();
    }

    /**
     * Usable means "an assertion could actually be validated": switched on,
     * and carrying the three things without which validation is impossible.
     */
    public function isUsable(): bool
    {
        return $this->enabled
            && trim((string) $this->idp_entity_id) !== ''
            && trim((string) $this->idp_sso_url) !== ''
            && $this->certificates() !== [];
    }

    // ---- URLs --------------------------------------------------------------

    public static function baseUrl(): string
    {
        return rtrim((string) config('app.url'), '/');
    }

    /** Our entity id — by convention the metadata URL itself. */
    public function entityId(): string
    {
        return $this->metadataUrl();
    }

    public function metadataUrl(): string
    {
        return self::baseUrl().'/api/v1/auth/saml/'.$this->ulid.'/metadata';
    }

    /** The Assertion Consumer Service — where the IdP POSTs the Response. */
    public function acsUrl(): string
    {
        return self::baseUrl().'/api/v1/auth/saml/'.$this->ulid.'/acs';
    }

    public function loginUrl(): string
    {
        return self::baseUrl().'/api/v1/auth/saml/'.$this->ulid.'/login';
    }

    /** Base URL an IdP's SCIM client is pointed at. */
    public static function scimBaseUrl(): string
    {
        return self::baseUrl().'/scim/v2';
    }

    // ---- certificates ------------------------------------------------------

    /**
     * The IdP's signing certificates as PEM, newest first.
     *
     * Stored as bare base64 DER because that is what a metadata document
     * carries; the armour is re-added here so callers never have to guess
     * which of the two shapes they are holding.
     *
     * @return list<string>
     */
    public function certificates(): array
    {
        $out = [];

        foreach ((array) ($this->idp_certificates ?? []) as $raw) {
            $pem = self::toPem((string) $raw);

            if ($pem !== null) {
                $out[] = $pem;
            }
        }

        return $out;
    }

    /** Normalizes bare base64 DER or a full PEM block into PEM. Null when unusable. */
    public static function toPem(string $raw): ?string
    {
        $body = preg_replace('/-----(BEGIN|END) CERTIFICATE-----/', '', trim($raw)) ?? '';
        $body = preg_replace('/\s+/', '', $body) ?? '';

        if ($body === '' || base64_decode($body, true) === false) {
            return null;
        }

        return "-----BEGIN CERTIFICATE-----\n".chunk_split($body, 64, "\n").'-----END CERTIFICATE-----';
    }

    /** Strips a PEM back down to the base64 body metadata documents carry. */
    public static function toBase64Der(string $raw): string
    {
        $body = preg_replace('/-----(BEGIN|END) CERTIFICATE-----/', '', trim($raw)) ?? '';

        return preg_replace('/\s+/', '', $body) ?? '';
    }

    /**
     * SHA-256 fingerprints of the configured certificates, so the settings UI
     * can show WHICH key is trusted without shipping the certificate body.
     *
     * @return list<array{fingerprint: string, notAfter: string|null, subject: string|null}>
     */
    public function certificateSummary(): array
    {
        $out = [];

        foreach ($this->certificates() as $pem) {
            $parsed = @openssl_x509_parse($pem);
            $der = base64_decode(self::toBase64Der($pem), true);

            $out[] = [
                'fingerprint' => $der === false ? '' : Str::upper(chunk_split(hash('sha256', $der), 2, ':')),
                'notAfter' => is_array($parsed) && isset($parsed['validTo_time_t'])
                    ? now()->setTimestamp((int) $parsed['validTo_time_t'])->toIso8601String()
                    : null,
                'subject' => is_array($parsed) ? ($parsed['name'] ?? null) : null,
            ];
        }

        return $out;
    }

    // ---- mapping -----------------------------------------------------------

    /** @return array{email: string, name: string, groups: string} */
    public function attributeMap(): array
    {
        $map = (array) ($this->attribute_map ?? []);

        return [
            'email' => trim((string) ($map['email'] ?? '')) ?: self::DEFAULT_ATTRIBUTE_MAP['email'],
            'name' => trim((string) ($map['name'] ?? '')) ?: self::DEFAULT_ATTRIBUTE_MAP['name'],
            'groups' => trim((string) ($map['groups'] ?? '')) ?: self::DEFAULT_ATTRIBUTE_MAP['groups'],
        ];
    }

    /** Clamped: a configuration mistake must not widen the validity window. */
    public function clockSkew(): int
    {
        return max(0, min(self::MAX_CLOCK_SKEW, (int) $this->clock_skew_s));
    }

    public function defaultRole(): string
    {
        return in_array($this->default_role, self::ASSIGNABLE_ROLES, true)
            ? (string) $this->default_role
            : 'viewer';
    }

    /**
     * Everything the settings screen renders. No private key, no certificate
     * bodies beyond what the admin pasted (which they already have).
     *
     * @return array<string, mixed>
     */
    public function toApiArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'enabled' => $this->enabled,
            // What /login actually does with this row. `enabled` alone is a
            // switch position, not a state: a connection turned on with no
            // certificate is filtered out of the provider list (SsoController
            // and SamlController both gate on isUsable()), so a settings
            // screen that reads `enabled` promises a button nobody will see.
            'usable' => $this->isUsable(),
            'idpEntityId' => $this->idp_entity_id,
            'idpSsoUrl' => $this->idp_sso_url,
            'idpSloUrl' => $this->idp_slo_url,
            'certificates' => $this->certificateSummary(),
            'nameIdFormat' => $this->nameid_format,
            'requestBinding' => $this->request_binding,
            'wantAssertionsSigned' => $this->want_assertions_signed,
            'wantResponseSigned' => $this->want_response_signed,
            'signAuthnRequests' => $this->sign_authn_requests,
            'hasSpKeypair' => trim((string) $this->sp_certificate) !== '',
            'allowIdpInitiated' => $this->allow_idp_initiated,
            'clockSkewS' => $this->clockSkew(),
            'jitProvisioning' => $this->jit_provisioning,
            'attributeMap' => $this->attributeMap(),
            'groupRoleMap' => (object) ((array) ($this->group_role_map ?? [])),
            'defaultRole' => $this->defaultRole(),
            'lastLoginAt' => $this->last_login_at?->toIso8601String(),
            'sp' => [
                'entityId' => $this->entityId(),
                'acsUrl' => $this->acsUrl(),
                'metadataUrl' => $this->metadataUrl(),
                'loginUrl' => $this->loginUrl(),
                'certificate' => $this->sp_certificate,
            ],
            'scim' => [
                'baseUrl' => self::scimBaseUrl(),
            ],
        ];
    }
}
