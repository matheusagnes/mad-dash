<?php

namespace App\Services\Auth;

use App\Models\Organization;
use App\Models\ScimGroup;
use App\Models\SsoConnection;
use App\Models\User;
use App\Services\Auth\Saml\SamlAssertion;
use App\Services\Auth\Saml\SamlAuthnRequest;
use App\Services\Auth\Saml\SamlResponseValidator;
use App\Services\Auth\Saml\XmlSecurityException;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Str;
use Throwable;

/**
 * SAML 2.0 service provider — the flow, not the crypto.
 *
 * It mirrors OidcService deliberately, because the studio side must not be
 * able to tell the two apart: an in-flight login is parked server-side and
 * PULLED (single use) on the callback, every rejection collapses into the
 * same opaque failure, and the issued token reaches the SPA through the URL
 * FRAGMENT so it never lands in an access log, a proxy log or a `Referer`.
 *
 * SamlResponseValidator owns everything that decides whether an assertion is
 * real. This class owns what happens before it (minting the request) and
 * after it (turning a verified identity into a member of an organization).
 */
class SamlService
{
    private const CACHE_PREFIX = 'md-dash:saml:req:';

    public function __construct(
        private readonly Provisioner $provisioner,
        private readonly RoleMapper $roles,
    ) {}

    /** The connection for an organization, whether or not it is switched on. */
    public function connectionFor(Organization $organization): ?SsoConnection
    {
        return SsoConnection::forOrganization($organization->id);
    }

    /**
     * Starts an SP-initiated login.
     *
     * @return array{binding: string, url: string|null, html: string|null}
     */
    public function startLogin(SsoConnection $connection): array
    {
        $request = SamlAuthnRequest::build($connection);
        $relayState = SamlAuthnRequest::newRelayState();

        // The request ID the response must echo in InResponseTo. Parked under
        // the RelayState the IdP hands back, so a stray POST cannot pick it.
        Cache::put(
            self::CACHE_PREFIX.$connection->id.':'.$relayState,
            $request->id,
            (int) config('mad-dash.sso.saml.handshake_ttl', 600),
        );

        $privateKey = $connection->sign_authn_requests
            ? (string) $connection->sp_private_key
            : null;

        if ($connection->request_binding === 'post') {
            return [
                'binding' => 'post',
                'url' => null,
                'html' => $request->postForm($connection, $relayState),
            ];
        }

        return [
            'binding' => 'redirect',
            'url' => $request->redirectUrl($connection, $relayState, $privateKey),
            'html' => null,
        ];
    }

    /**
     * Validates a posted SAMLResponse.
     *
     * The RelayState is PULLED, not read: a relay state is good for exactly
     * one callback, which is what makes a captured POST worthless even before
     * the assertion-ID replay guard sees it. No entry means either an
     * IdP-initiated login (allowed only when the connection opts in) or a
     * replay — the validator decides which.
     *
     * @throws XmlSecurityException
     */
    public function consume(SsoConnection $connection, string $encodedResponse, ?string $relayState): SamlAssertion
    {
        $xml = base64_decode(trim($encodedResponse), true);

        if ($xml === false || $xml === '') {
            throw new XmlSecurityException('SAMLResponse is not valid base64');
        }

        $expected = null;

        if (is_string($relayState) && $relayState !== '') {
            $pulled = Cache::pull(self::CACHE_PREFIX.$connection->id.':'.$relayState);
            $expected = is_string($pulled) && $pulled !== '' ? $pulled : null;
        }

        return (new SamlResponseValidator($connection))->validate($xml, $expected);
    }

    /**
     * Turns a verified assertion into a member of the organization.
     *
     * Roles come from the directory on EVERY login, never from anything the
     * browser sent, which is what makes self-escalation impossible: there is
     * no field in this flow a user controls that reaches RoleMapper.
     *
     * @throws XmlSecurityException
     */
    public function signIn(SsoConnection $connection, SamlAssertion $assertion): User
    {
        $map = $connection->attributeMap();
        $email = $assertion->emailFor($map['email']);

        if ($email === null) {
            throw new XmlSecurityException('the assertion carries no usable email address');
        }

        $organization = $connection->organization;

        if (! $organization instanceof Organization) {
            throw new XmlSecurityException('the connection has no organization');
        }

        $existing = Provisioner::findByEmail($email);

        if ($existing === null && ! $connection->jit_provisioning) {
            throw new XmlSecurityException('just-in-time provisioning is off and the account does not exist');
        }

        // DEPROVISIONED MEANS DEPROVISIONED. A valid assertion is not a way
        // back in past an offboarding — whoever took the access away is the
        // one who gives it back (SCIM `active: true`, or an admin in the
        // members screen). Just-in-time provisioning is for people the
        // directory has never sent before, never for reviving a membership
        // somebody deliberately ended.
        if ($existing !== null && $this->isDeprovisioned($connection, $existing)) {
            throw new XmlSecurityException('the account is deactivated');
        }

        $groups = $assertion->groups($map['groups']);

        // No group attribute in the assertion? Fall back to what SCIM knows,
        // so a directory that provisions groups out-of-band still drives the
        // role. Only then does the connection default apply.
        if ($groups === [] && $existing !== null) {
            $groups = ScimGroup::namesFor($organization->id, $existing->id);
        }

        $role = $this->roles->roleFor($connection, $groups);

        $user = $this->provisioner->provision(
            organization: $organization,
            email: $email,
            name: $this->nameFrom($assertion, $map['name'], $email),
            role: $role,
            source: 'saml',
            externalId: $assertion->nameId,
        );

        $connection->forceFill(['last_login_at' => now()])->save();

        return $user;
    }

    /**
     * Deprovisioned either globally (no live membership anywhere) or in THIS
     * organization specifically — a contractor removed from one workspace
     * keeps working in the other one, and must not be let back into the first.
     */
    private function isDeprovisioned(SsoConnection $connection, User $user): bool
    {
        if ($user->deactivated_at !== null) {
            return true;
        }

        return $connection->organization
            ?->users()
            ->where('users.id', $user->id)
            ->wherePivotNotNull('deactivated_at')
            ->exists() === true;
    }

    /** Where the browser lands once a Sanctum token exists — same as OIDC. */
    public function studioUrl(): string
    {
        return rtrim((string) config('mad-dash.notifications.studio_url', config('app.url')), '/');
    }

    /**
     * Admin "test connection": every static check we can run without asking
     * the identity provider for anything, each with its own verdict so the
     * screen can say WHICH field is wrong instead of "it does not work".
     *
     * This is admin-only and therefore allowed to be specific — the opposite
     * of the login path, which must never say which check failed.
     *
     * @return list<array{key: string, ok: bool, detail: string|null}>
     */
    public function diagnose(SsoConnection $connection): array
    {
        $checks = [];

        $checks[] = $this->check('entityId', trim((string) $connection->idp_entity_id) !== '');

        $ssoUrl = trim((string) $connection->idp_sso_url);
        $checks[] = $this->check(
            'ssoUrl',
            $ssoUrl !== '' && str_starts_with($ssoUrl, 'https://'),
            $ssoUrl !== '' && ! str_starts_with($ssoUrl, 'https://') ? 'insecure' : null,
        );

        $certificates = $connection->certificates();
        $checks[] = $this->check('certificate', $certificates !== []);

        $expired = 0;
        $expiringSoon = 0;

        foreach ($certificates as $pem) {
            $parsed = @openssl_x509_parse($pem);
            $notAfter = is_array($parsed) ? ($parsed['validTo_time_t'] ?? null) : null;

            if (! is_int($notAfter)) {
                continue;
            }

            if ($notAfter < time()) {
                $expired++;
            } elseif ($notAfter < time() + 30 * 86400) {
                $expiringSoon++;
            }
        }

        $checks[] = $this->check(
            'certificateValidity',
            $certificates !== [] && $expired < count($certificates),
            $expiringSoon > 0 ? 'expiringSoon' : ($expired > 0 ? 'someExpired' : null),
        );

        $checks[] = $this->check('signaturePolicy', $connection->want_assertions_signed || $connection->want_response_signed);
        $checks[] = $this->check('appUrl', str_starts_with(SsoConnection::baseUrl(), 'https://'), 'appUrl');
        $checks[] = $this->check('spKeypair', ! $connection->sign_authn_requests || trim((string) $connection->sp_private_key) !== '');

        return $checks;
    }

    /**
     * Runs a REAL response through the validator and reports the exact reason
     * it was rejected. Admin-only, and the input is pasted by that admin —
     * the same hardened parser handles it either way.
     *
     * @return array{ok: bool, message: string|null, email: string|null, groups: list<string>, role: string|null, signedElements: list<string>}
     */
    public function probe(SsoConnection $connection, string $encodedResponse): array
    {
        try {
            // No pending RelayState: this is an out-of-band paste, so the
            // validator is asked to treat it as unsolicited.
            $assertion = (new SamlResponseValidator($connection))->validate(
                (string) base64_decode(trim($encodedResponse), true),
                null,
            );
        } catch (XmlSecurityException $e) {
            return ['ok' => false, 'message' => $e->getMessage(), 'email' => null, 'groups' => [], 'role' => null, 'signedElements' => []];
        } catch (Throwable) {
            return ['ok' => false, 'message' => 'the response could not be parsed', 'email' => null, 'groups' => [], 'role' => null, 'signedElements' => []];
        }

        $map = $connection->attributeMap();
        $groups = $assertion->groups($map['groups']);

        return [
            'ok' => true,
            'message' => null,
            'email' => $assertion->emailFor($map['email']),
            'groups' => $groups,
            'role' => $this->roles->roleFor($connection, $groups),
            'signedElements' => $assertion->signedElements,
        ];
    }

    private function nameFrom(SamlAssertion $assertion, string $attribute, string $email): string
    {
        $name = trim((string) $assertion->attribute($attribute));

        if ($name !== '') {
            return $name;
        }

        foreach ([['givenName', 'sn'], ['firstName', 'lastName']] as [$first, $last]) {
            $parts = array_filter([
                trim((string) $assertion->attribute($first)),
                trim((string) $assertion->attribute($last)),
            ]);

            if ($parts !== []) {
                return implode(' ', $parts);
            }
        }

        return Str::before($email, '@');
    }

    /**
     * @return array{key: string, ok: bool, detail: string|null}
     */
    private function check(string $key, bool $ok, ?string $detail = null): array
    {
        return ['key' => $key, 'ok' => $ok, 'detail' => $ok ? $detail : ($detail ?? null)];
    }
}
