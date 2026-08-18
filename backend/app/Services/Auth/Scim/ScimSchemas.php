<?php

namespace App\Services\Auth\Scim;

use App\Models\SsoConnection;

/**
 * The three discovery documents RFC 7643 §6 / RFC 7644 §4 require.
 *
 * They are what a provisioning client reads BEFORE it sends anything, to
 * decide which operations to attempt. Getting them right is not paperwork:
 * an Okta or Entra connector that reads `patch.supported: false` will fall
 * back to PUT for a deactivation, and one that does not see `filter` will
 * page through every user on every sync.
 *
 * What we advertise is exactly what we implement, and no more — see
 * docs/sso-saml-scim.md for the "supported vs skipped" table.
 */
class ScimSchemas
{
    public const LIST_RESPONSE = 'urn:ietf:params:scim:api:messages:2.0:ListResponse';

    public const USER = 'urn:ietf:params:scim:schemas:core:2.0:User';

    public const GROUP = 'urn:ietf:params:scim:schemas:core:2.0:Group';

    public const SERVICE_PROVIDER_CONFIG = 'urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig';

    public const RESOURCE_TYPE = 'urn:ietf:params:scim:schemas:core:2.0:ResourceType';

    public const SCHEMA = 'urn:ietf:params:scim:schemas:core:2.0:Schema';

    /** @return array<string, mixed> */
    public static function serviceProviderConfig(): array
    {
        return [
            'schemas' => [self::SERVICE_PROVIDER_CONFIG],
            'documentationUri' => 'https://github.com/mad-dash/mad-dash/blob/main/docs/sso-saml-scim.md',
            'patch' => ['supported' => true],
            // No /Bulk: a provisioning client only needs it at very large
            // scale, and every one of them works without it.
            'bulk' => ['supported' => false, 'maxOperations' => 0, 'maxPayloadSize' => 0],
            'filter' => ['supported' => true, 'maxResults' => ScimPagination::MAX_COUNT],
            // mad-dash never holds a password for a federated identity, so
            // there is nothing for the directory to change.
            'changePassword' => ['supported' => false],
            'sort' => ['supported' => false],
            // We emit ETags and honour If-Match/If-None-Match.
            'etag' => ['supported' => true],
            'authenticationSchemes' => [[
                'type' => 'oauthbearertoken',
                'name' => 'OAuth Bearer Token',
                'description' => 'A per-organization token minted in Settings › SSO. Send it as Authorization: Bearer <token>.',
                'specUri' => 'https://www.rfc-editor.org/info/rfc6750',
                'primary' => true,
            ]],
            'meta' => [
                'resourceType' => 'ServiceProviderConfig',
                'location' => SsoConnection::scimBaseUrl().'/ServiceProviderConfig',
            ],
        ];
    }

    /** @return list<array<string, mixed>> */
    public static function resourceTypes(): array
    {
        $base = SsoConnection::scimBaseUrl();

        return [
            [
                'schemas' => [self::RESOURCE_TYPE],
                'id' => 'User',
                'name' => 'User',
                'endpoint' => '/Users',
                'description' => 'A member of this organization.',
                'schema' => self::USER,
                'schemaExtensions' => [],
                'meta' => ['resourceType' => 'ResourceType', 'location' => $base.'/ResourceTypes/User'],
            ],
            [
                'schemas' => [self::RESOURCE_TYPE],
                'id' => 'Group',
                'name' => 'Group',
                'endpoint' => '/Groups',
                'description' => 'A directory group. Its name is what the role mapping keys on.',
                'schema' => self::GROUP,
                'schemaExtensions' => [],
                'meta' => ['resourceType' => 'ResourceType', 'location' => $base.'/ResourceTypes/Group'],
            ],
        ];
    }

    /** @return list<array<string, mixed>> */
    public static function schemas(): array
    {
        $base = SsoConnection::scimBaseUrl();

        return [
            [
                'schemas' => [self::SCHEMA],
                'id' => self::USER,
                'name' => 'User',
                'description' => 'SCIM core User, restricted to the attributes mad-dash stores.',
                'attributes' => [
                    self::attribute('userName', 'string', required: true, uniqueness: 'server'),
                    self::attribute('externalId', 'string'),
                    self::attribute('displayName', 'string'),
                    self::attribute('active', 'boolean'),
                    [
                        'name' => 'name',
                        'type' => 'complex',
                        'multiValued' => false,
                        'required' => false,
                        'mutability' => 'readWrite',
                        'returned' => 'default',
                        'subAttributes' => [
                            self::attribute('formatted', 'string'),
                            self::attribute('givenName', 'string'),
                            self::attribute('familyName', 'string'),
                        ],
                    ],
                    [
                        'name' => 'emails',
                        'type' => 'complex',
                        'multiValued' => true,
                        'required' => false,
                        'mutability' => 'readWrite',
                        'returned' => 'default',
                        'subAttributes' => [
                            self::attribute('value', 'string'),
                            self::attribute('type', 'string'),
                            self::attribute('primary', 'boolean'),
                        ],
                    ],
                    [
                        'name' => 'groups',
                        'type' => 'complex',
                        'multiValued' => true,
                        'required' => false,
                        // Membership is written on the GROUP, never on the
                        // user — one direction only, so the two can never
                        // disagree.
                        'mutability' => 'readOnly',
                        'returned' => 'default',
                        'subAttributes' => [
                            self::attribute('value', 'string', mutability: 'readOnly'),
                            self::attribute('display', 'string', mutability: 'readOnly'),
                        ],
                    ],
                    [
                        'name' => 'roles',
                        'type' => 'complex',
                        'multiValued' => true,
                        'required' => false,
                        // Derived from group membership by RoleMapper. A
                        // directory cannot set it directly, which is what
                        // stops a provisioned account being handed admin.
                        'mutability' => 'readOnly',
                        'returned' => 'default',
                        'subAttributes' => [
                            self::attribute('value', 'string', mutability: 'readOnly'),
                            self::attribute('primary', 'boolean', mutability: 'readOnly'),
                        ],
                    ],
                ],
                'meta' => ['resourceType' => 'Schema', 'location' => $base.'/Schemas/'.self::USER],
            ],
            [
                'schemas' => [self::SCHEMA],
                'id' => self::GROUP,
                'name' => 'Group',
                'description' => 'SCIM core Group. The displayName is the key of the role mapping.',
                'attributes' => [
                    self::attribute('displayName', 'string', required: true, uniqueness: 'server'),
                    self::attribute('externalId', 'string'),
                    [
                        'name' => 'members',
                        'type' => 'complex',
                        'multiValued' => true,
                        'required' => false,
                        'mutability' => 'readWrite',
                        'returned' => 'default',
                        'subAttributes' => [
                            self::attribute('value', 'string'),
                            self::attribute('display', 'string'),
                        ],
                    ],
                ],
                'meta' => ['resourceType' => 'Schema', 'location' => $base.'/Schemas/'.self::GROUP],
            ],
        ];
    }

    /** @return array<string, mixed> */
    private static function attribute(
        string $name,
        string $type,
        bool $required = false,
        string $mutability = 'readWrite',
        string $uniqueness = 'none',
    ): array {
        return [
            'name' => $name,
            'type' => $type,
            'multiValued' => false,
            'required' => $required,
            'caseExact' => false,
            'mutability' => $mutability,
            'returned' => 'default',
            'uniqueness' => $uniqueness,
        ];
    }
}
