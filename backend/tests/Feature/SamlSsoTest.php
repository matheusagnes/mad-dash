<?php

namespace Tests\Feature;

use App\Models\Organization;
use App\Models\SsoConnection;
use App\Models\User;
use App\Services\Auth\Saml\SamlResponseValidator;
use App\Services\Auth\Saml\XmlSecurityException;
use App\Support\ErrorCodes;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Cache;
use Illuminate\Testing\TestResponse;
use RobRichards\XMLSecLibs\XMLSecurityDSig;
use RobRichards\XMLSecLibs\XMLSecurityKey;
use Tests\Support\SamlFixture;
use Tests\TestCase;

/**
 * SAML 2.0 against a FAKE identity provider whose crypto is entirely real.
 *
 * Nothing about the signing is stubbed: a self-signed RSA keypair is generated
 * once, the assertion is really signed with it through xmlseclibs, and the
 * certificate the connection trusts really is that key's. Every rejection test
 * therefore starts from a response that WOULD be accepted and breaks exactly
 * one thing — which is the only way "the expired assertion was rejected"
 * proves anything at all.
 *
 * One test per attack, named after the attack.
 */
class SamlSsoTest extends TestCase
{
    use RefreshDatabase;

    private const IDP_ENTITY_ID = 'https://idp.example.test/metadata';

    private const IDP_SSO_URL = 'https://idp.example.test/sso';

    private const STUDIO = 'https://studio.example.test';

    private Organization $org;

    private SsoConnection $connection;

    protected function setUp(): void
    {
        parent::setUp();

        config([
            'app.url' => 'https://bi.example.test',
            'mad-dash.notifications.studio_url' => self::STUDIO,
        ]);

        $this->org = Organization::create(['name' => 'Acme BI', 'slug' => 'acme-bi-'.fake()->unique()->lexify('????')]);

        $this->connection = new SsoConnection([
            'enabled' => true,
            'idp_entity_id' => self::IDP_ENTITY_ID,
            'idp_sso_url' => self::IDP_SSO_URL,
            'idp_certificates' => [SamlFixture::certificateBody('idp')],
            'nameid_format' => SamlFixture::NAMEID_EMAIL,
            'want_assertions_signed' => true,
            'allow_idp_initiated' => true,
            'clock_skew_s' => 60,
            'jit_provisioning' => true,
            'default_role' => 'viewer',
        ]);
        $this->connection->organization_id = $this->org->id;
        $this->connection->save();
        $this->connection->refresh();
    }

    // ---- happy path --------------------------------------------------------

    public function test_a_valid_signed_assertion_signs_the_user_in_and_hands_the_token_over_in_the_fragment(): void
    {
        $response = $this->postAcs(SamlFixture::encoded($this->connection, ['email' => 'ana@acme.example']));

        $response->assertRedirect();
        $location = $response->headers->get('Location');

        $this->assertStringStartsWith(self::STUDIO.'/sso/callback#token=', (string) $location);
        // The token rides in the FRAGMENT — never the query string.
        $this->assertStringNotContainsString('?token=', (string) $location);

        $user = User::query()->where('email', 'ana@acme.example')->first();
        $this->assertNotNull($user);
        $this->assertSame('viewer', $user->roleIn($this->org));
        $this->assertSame('saml', $this->membershipSource($user));
    }

    public function test_the_metadata_endpoint_publishes_the_acs_url_and_entity_id(): void
    {
        $response = $this->get('/api/v1/auth/saml/'.$this->connection->ulid.'/metadata');

        $response->assertOk();
        $xml = $response->getContent();

        $this->assertStringContainsString('entityID="'.$this->connection->entityId().'"', $xml);
        $this->assertStringContainsString('Location="'.$this->connection->acsUrl().'"', $xml);
        $this->assertStringContainsString('urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST', $xml);
    }

    public function test_metadata_of_an_unknown_connection_is_not_found(): void
    {
        $this->get('/api/v1/auth/saml/01hzzzzzzzzzzzzzzzzzzzzzzz/metadata')->assertNotFound();
    }

    public function test_sp_initiated_login_redirects_to_the_idp_with_a_deflated_authn_request(): void
    {
        $response = $this->get('/api/v1/auth/saml/'.$this->connection->ulid.'/login');

        $response->assertRedirect();
        $location = (string) $response->headers->get('Location');

        $this->assertStringStartsWith(self::IDP_SSO_URL.'?', $location);

        parse_str((string) parse_url($location, PHP_URL_QUERY), $query);
        $this->assertArrayHasKey('SAMLRequest', $query);
        $this->assertArrayHasKey('RelayState', $query);

        $xml = gzinflate((string) base64_decode((string) $query['SAMLRequest'], true));
        $this->assertStringContainsString('<samlp:AuthnRequest', (string) $xml);
        $this->assertStringContainsString('AssertionConsumerServiceURL="'.$this->connection->acsUrl().'"', (string) $xml);
    }

    public function test_the_post_binding_answers_a_self_submitting_form(): void
    {
        $this->connection->forceFill(['request_binding' => 'post'])->save();

        $response = $this->get('/api/v1/auth/saml/'.$this->connection->ulid.'/login');

        $response->assertOk();
        $html = (string) $response->getContent();

        $this->assertStringContainsString('action="'.self::IDP_SSO_URL.'"', $html);
        $this->assertStringContainsString('name="SAMLRequest"', $html);
        $this->assertStringContainsString('no-store', (string) $response->headers->get('Cache-Control'));
    }

    public function test_sp_initiated_login_binds_the_response_to_the_request_it_answered(): void
    {
        $login = $this->get('/api/v1/auth/saml/'.$this->connection->ulid.'/login');
        parse_str((string) parse_url((string) $login->headers->get('Location'), PHP_URL_QUERY), $query);

        $requestId = $this->authnRequestId((string) $query['SAMLRequest']);

        $accepted = $this->postAcs(
            SamlFixture::encoded($this->connection, ['inResponseTo' => $requestId]),
            (string) $query['RelayState'],
        );

        $this->assertTokenIssued($accepted);
    }

    // ---- attacks -----------------------------------------------------------

    public function test_attack_unsigned_assertion_is_rejected(): void
    {
        $this->assertRejected(['sign' => 'none'], 'neither the Response nor the Assertion is signed');
    }

    public function test_attack_assertion_signed_by_an_unknown_key_is_rejected(): void
    {
        // A perfectly valid XML signature — by a certificate nobody configured.
        $this->assertRejected(['signWith' => 'attacker'], 'does not verify against any configured certificate');
    }

    public function test_attack_tampered_assertion_is_rejected(): void
    {
        $xml = SamlFixture::response($this->connection, ['email' => 'ana@acme.example']);
        $tampered = str_replace('ana@acme.example', 'attacker@evil.example', $xml);

        $this->assertRejectedRaw(base64_encode($tampered), 'digest does not match');
    }

    public function test_attack_wrong_audience_is_rejected(): void
    {
        $this->assertRejected(
            ['audience' => 'https://other-service.example.test/metadata'],
            'audience does not include this service provider',
        );
    }

    public function test_attack_missing_audience_restriction_is_rejected(): void
    {
        $this->assertRejected(['audience' => null], 'no AudienceRestriction');
    }

    public function test_attack_expired_assertion_is_rejected(): void
    {
        $this->assertRejected(
            ['notOnOrAfter' => gmdate('Y-m-d\TH:i:s\Z', time() - 3600)],
            'has expired',
        );
    }

    public function test_attack_not_yet_valid_assertion_is_rejected(): void
    {
        $this->assertRejected(
            ['notBefore' => gmdate('Y-m-d\TH:i:s\Z', time() + 3600)],
            'is not valid yet',
        );
    }

    public function test_clock_skew_is_bounded_and_never_widens_past_the_ceiling(): void
    {
        // 4 minutes stale. Inside the configured 60s skew? No. Inside the
        // hard ceiling? Also no — which is the point: a mistyped skew cannot
        // turn a 10-minute assertion into a day-long one.
        $this->connection->forceFill(['clock_skew_s' => 99999])->save();
        $this->connection->refresh();

        $this->assertSame(SsoConnection::MAX_CLOCK_SKEW, $this->connection->clockSkew());

        $this->assertRejected(
            ['notOnOrAfter' => gmdate('Y-m-d\TH:i:s\Z', time() - 3600)],
            'has expired',
        );
    }

    public function test_a_slightly_stale_assertion_inside_the_skew_is_still_accepted(): void
    {
        // 30 seconds past expiry, 60 seconds of allowed skew.
        $encoded = SamlFixture::encoded($this->connection, [
            'notOnOrAfter' => gmdate('Y-m-d\TH:i:s\Z', time() - 30),
            'confirmationNotOnOrAfter' => gmdate('Y-m-d\TH:i:s\Z', time() - 30),
        ]);

        $this->assertTokenIssued($this->postAcs($encoded));
    }

    public function test_attack_replayed_assertion_id_is_rejected_the_second_time(): void
    {
        $encoded = SamlFixture::encoded($this->connection, ['assertionId' => '_replayme0001']);

        $this->assertTokenIssued($this->postAcs($encoded));

        // Byte-identical POST, second time.
        $this->assertRejectedRaw($encoded, 'already been used (replay)');
    }

    public function test_attack_signature_wrapping_is_rejected(): void
    {
        $wrapped = SamlFixture::wrapped($this->connection, ['email' => 'ana@acme.example']);

        $this->assertRejectedRaw($wrapped, 'exactly one assertion');

        // And nothing was provisioned for the address the attacker wanted.
        $this->assertNull(User::query()->where('email', 'attacker@evil.example')->first());
    }

    public function test_attack_signature_referencing_another_element_is_rejected(): void
    {
        // Signed, by the right key — but the Reference points at the Response
        // while the Signature hangs off the Assertion.
        $encoded = SamlFixture::encoded($this->connection, [
            'responseId' => '_resp0001',
            'assertionId' => '_assert0001',
            'referenceId' => '_resp0001',
        ]);

        $this->assertRejectedRaw($encoded, 'does not reference the element it is attached to');
    }

    public function test_attack_xxe_doctype_is_rejected_before_parsing(): void
    {
        $secret = tempnam(sys_get_temp_dir(), 'md-xxe');
        file_put_contents((string) $secret, 'TOP-SECRET-FILE-CONTENT');

        try {
            $this->assertRejectedRaw(
                SamlFixture::xxe($this->connection, (string) $secret),
                'DOCTYPE is not allowed',
            );
        } finally {
            @unlink((string) $secret);
        }
    }

    public function test_attack_xslt_transform_in_the_signature_is_rejected(): void
    {
        $this->assertRejectedRaw(SamlFixture::xsltTransform($this->connection), 'refused transform');
    }

    public function test_attack_sha1_signature_is_rejected(): void
    {
        $this->assertRejected(
            [
                'signatureAlgorithm' => XMLSecurityKey::RSA_SHA1,
                'digestAlgorithm' => XMLSecurityDSig::SHA1,
            ],
            'refused signature algorithm',
        );
    }

    public function test_attack_sha1_digest_with_a_strong_signature_is_still_rejected(): void
    {
        $this->assertRejected(['digestAlgorithm' => XMLSecurityDSig::SHA1], 'refused digest algorithm');
    }

    public function test_attack_wrong_destination_is_rejected(): void
    {
        $this->assertRejected(
            ['destination' => 'https://bi.example.test/api/v1/auth/saml/other/acs'],
            'Destination does not match',
        );
    }

    public function test_attack_wrong_recipient_is_rejected(): void
    {
        $this->assertRejected(
            ['recipient' => 'https://evil.example/acs'],
            'no usable bearer SubjectConfirmation',
        );
    }

    public function test_attack_wrong_issuer_is_rejected(): void
    {
        $this->assertRejected(['issuer' => 'https://other-idp.example/metadata'], 'Issuer is not the configured');
    }

    public function test_attack_failed_status_is_rejected(): void
    {
        $this->assertRejected(
            ['status' => 'urn:oasis:names:tc:SAML:2.0:status:Requester'],
            'status is not Success',
        );
    }

    public function test_attack_response_for_another_request_is_rejected(): void
    {
        $login = $this->get('/api/v1/auth/saml/'.$this->connection->ulid.'/login');
        parse_str((string) parse_url((string) $login->headers->get('Location'), PHP_URL_QUERY), $query);

        $mismatched = SamlFixture::encoded($this->connection, ['inResponseTo' => '_someone-elses-request']);

        $response = $this->postAcs($mismatched, (string) $query['RelayState']);
        $this->assertBounced($response);
    }

    public function test_unsolicited_response_is_rejected_when_idp_initiated_login_is_off(): void
    {
        $this->connection->forceFill(['allow_idp_initiated' => false])->save();

        $this->assertRejected([], 'IdP-initiated login is disabled');
    }

    public function test_attack_missing_nameid_is_rejected(): void
    {
        $this->assertRejected(['nameId' => null], 'Subject has no NameID');
    }

    // ---- certificate rotation ---------------------------------------------

    public function test_a_rotation_window_accepts_either_configured_certificate(): void
    {
        $this->connection->forceFill([
            'idp_certificates' => [
                SamlFixture::certificateBody('idp'),
                SamlFixture::certificateBody('rotated'),
            ],
        ])->save();
        $this->connection->refresh();

        $this->assertTokenIssued($this->postAcs(SamlFixture::encoded($this->connection, ['signWith' => 'idp'])));

        Cache::flush();

        $this->assertTokenIssued($this->postAcs(SamlFixture::encoded($this->connection, [
            'signWith' => 'rotated',
            'email' => 'bruno@acme.example',
        ])));
    }

    // ---- encrypted assertions ---------------------------------------------

    public function test_an_encrypted_assertion_is_decrypted_and_validated(): void
    {
        $this->giveConnectionAKeypair();

        $encoded = SamlFixture::encrypted($this->connection, ['email' => 'carla@acme.example']);

        $this->assertTokenIssued($this->postAcs($encoded));
        $this->assertNotNull(User::query()->where('email', 'carla@acme.example')->first());
    }

    public function test_an_encrypted_assertion_whose_plaintext_carries_a_doctype_is_rejected(): void
    {
        // Anyone can encrypt to our PUBLIC key, so the decrypted plaintext is
        // hostile input and has to go back through the hardened parser.
        $this->giveConnectionAKeypair();

        $validator = new SamlResponseValidator($this->connection);

        $this->expectException(XmlSecurityException::class);
        $this->expectExceptionMessage('DOCTYPE is not allowed');

        $validator->validate(
            (string) base64_decode(SamlFixture::encryptedWithDoctype($this->connection), true),
            null,
        );
    }

    // ---- provisioning + roles ---------------------------------------------

    public function test_group_membership_maps_to_a_role_and_conflicts_resolve_upward(): void
    {
        $this->connection->forceFill([
            'group_role_map' => ['BI-Viewers' => 'viewer', 'BI-Admins' => 'admin'],
            'default_role' => 'viewer',
        ])->save();
        $this->connection->refresh();

        $this->postAcs(SamlFixture::encoded($this->connection, [
            'email' => 'duda@acme.example',
            'groups' => ['BI-Viewers', 'BI-Admins'],
        ]));

        $user = User::query()->where('email', 'duda@acme.example')->firstOrFail();
        // Highest wins, deterministically — not "whichever group came first".
        $this->assertSame('admin', $user->roleIn($this->org));
    }

    public function test_an_unmapped_group_falls_back_to_the_default_role(): void
    {
        $this->connection->forceFill([
            'group_role_map' => ['BI-Admins' => 'admin'],
            'default_role' => 'editor',
        ])->save();
        $this->connection->refresh();

        $this->postAcs(SamlFixture::encoded($this->connection, [
            'email' => 'edu@acme.example',
            'groups' => ['Sales'],
        ]));

        $this->assertSame('editor', User::query()->where('email', 'edu@acme.example')->firstOrFail()->roleIn($this->org));
    }

    public function test_sso_never_grants_owner_however_the_map_is_written(): void
    {
        // `owner` is not an assignable role, so a map that names it is ignored
        // and the default applies.
        $this->connection->forceFill([
            'group_role_map' => ['Everyone' => 'owner'],
            'default_role' => 'viewer',
        ])->save();
        $this->connection->refresh();

        $this->postAcs(SamlFixture::encoded($this->connection, [
            'email' => 'fabio@acme.example',
            'groups' => ['Everyone'],
        ]));

        $this->assertSame('viewer', User::query()->where('email', 'fabio@acme.example')->firstOrFail()->roleIn($this->org));
    }

    public function test_sso_never_rewrites_a_role_an_admin_granted_by_hand(): void
    {
        $local = User::factory()->create(['email' => 'gabi@acme.example']);
        $this->org->users()->attach($local->id, [
            'role' => 'admin',
            'joined_at' => now(),
            'provision_source' => 'local',
        ]);

        $this->connection->forceFill([
            'group_role_map' => ['BI-Viewers' => 'viewer'],
            'default_role' => 'viewer',
        ])->save();
        $this->connection->refresh();

        $this->postAcs(SamlFixture::encoded($this->connection, [
            'email' => 'gabi@acme.example',
            'groups' => ['BI-Viewers'],
        ]));

        // The directory logged them in; it did not demote them.
        $this->assertSame('admin', $local->fresh()->roleIn($this->org));
    }

    public function test_jit_provisioning_off_refuses_an_unknown_account(): void
    {
        $this->connection->forceFill(['jit_provisioning' => false])->save();
        $this->connection->refresh();

        $this->assertBounced($this->postAcs(SamlFixture::encoded($this->connection, ['email' => 'nobody@acme.example'])));
        $this->assertNull(User::query()->where('email', 'nobody@acme.example')->first());
    }

    public function test_a_deactivated_account_cannot_walk_back_in_through_saml(): void
    {
        $this->postAcs(SamlFixture::encoded($this->connection, ['email' => 'helo@acme.example']));
        $user = User::query()->where('email', 'helo@acme.example')->firstOrFail();

        $user->forceFill(['deactivated_at' => now()])->save();
        $this->org->users()->updateExistingPivot($user->id, ['deactivated_at' => now()]);

        // Just-in-time provisioning stays ON: it is for people the directory
        // has never sent before, never for reviving a membership somebody
        // deliberately ended.
        $this->assertTrue((bool) $this->connection->jit_provisioning);

        $this->assertBounced($this->postAcs(SamlFixture::encoded($this->connection, ['email' => 'helo@acme.example'])));
        $this->assertNull($user->fresh()->roleIn($this->org));
    }

    public function test_a_membership_deprovisioned_in_this_organization_is_not_revived_by_a_login(): void
    {
        $this->postAcs(SamlFixture::encoded($this->connection, ['email' => 'iris@acme.example']));
        $user = User::query()->where('email', 'iris@acme.example')->firstOrFail();

        // Membership ended here; the account itself is still live (they might
        // work in another workspace of the same install).
        $this->org->users()->updateExistingPivot($user->id, ['deactivated_at' => now()]);

        $this->assertBounced($this->postAcs(SamlFixture::encoded($this->connection, ['email' => 'iris@acme.example'])));
        $this->assertNull($user->fresh()->roleIn($this->org));
    }

    // ---- disabled / unknown connection ------------------------------------

    public function test_a_disabled_connection_bounces_with_sso_disabled(): void
    {
        $this->connection->forceFill(['enabled' => false])->save();

        $response = $this->postAcs(SamlFixture::encoded($this->connection));

        $this->assertStringContainsString('#error='.ErrorCodes::SSO_DISABLED, (string) $response->headers->get('Location'));
    }

    public function test_every_rejection_reports_the_same_opaque_code(): void
    {
        foreach ([['sign' => 'none'], ['audience' => 'https://elsewhere.test'], ['signWith' => 'attacker']] as $break) {
            Cache::flush();
            $response = $this->postAcs(SamlFixture::encoded($this->connection, $break));

            // Never "bad signature" vs "bad audience": one code for all of them.
            $this->assertStringContainsString('#error='.ErrorCodes::SSO_FAILED, (string) $response->headers->get('Location'));
        }
    }

    // ---- helpers -----------------------------------------------------------

    private function postAcs(string $samlResponse, ?string $relayState = null): TestResponse
    {
        $payload = ['SAMLResponse' => $samlResponse];

        if ($relayState !== null) {
            $payload['RelayState'] = $relayState;
        }

        return $this->post('/api/v1/auth/saml/'.$this->connection->ulid.'/acs', $payload);
    }

    private function assertTokenIssued(TestResponse $response): void
    {
        $response->assertRedirect();
        $this->assertStringContainsString('#token=', (string) $response->headers->get('Location'));
    }

    private function assertBounced(TestResponse $response): void
    {
        $response->assertRedirect();
        $this->assertStringContainsString('#error=', (string) $response->headers->get('Location'));
        $this->assertStringNotContainsString('#token=', (string) $response->headers->get('Location'));
    }

    /**
     * Asserts BOTH halves of the contract: the validator refuses it for the
     * stated reason, and the HTTP surface says nothing about which reason.
     *
     * @param  array<string, mixed>  $options
     */
    private function assertRejected(array $options, string $expectedReason): void
    {
        $this->assertRejectedRaw(SamlFixture::encoded($this->connection, $options), $expectedReason);
    }

    private function assertRejectedRaw(string $encoded, string $expectedReason): void
    {
        $xml = (string) base64_decode($encoded, true);

        try {
            (new SamlResponseValidator($this->connection))->validate($xml, null);
            $this->fail('the validator accepted a response it should have rejected ('.$expectedReason.')');
        } catch (XmlSecurityException $e) {
            $this->assertStringContainsString($expectedReason, $e->getMessage());
        }

        $this->assertBounced($this->postAcs($encoded));
    }

    private function membershipSource(User $user): ?string
    {
        return $this->org->users()->where('users.id', $user->id)->first()?->pivot?->provision_source;
    }

    private function authnRequestId(string $samlRequest): string
    {
        $xml = (string) gzinflate((string) base64_decode($samlRequest, true));
        preg_match('/ID="([^"]+)"/', $xml, $m);

        return $m[1];
    }

    private function giveConnectionAKeypair(): void
    {
        $pair = SamlFixture::key('sp');

        $this->connection->forceFill([
            'sp_certificate' => $pair['certificate'],
            'sp_private_key' => $pair['private'],
        ])->save();
        $this->connection->refresh();
    }
}
