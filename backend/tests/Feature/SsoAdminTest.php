<?php

namespace Tests\Feature;

use App\Models\ScimToken;
use App\Models\SsoConnection;
use App\Models\User;
use App\Support\ErrorCodes;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Artisan;
use Tests\Support\SamlFixture;
use Tests\TestCase;

/**
 * Settings › SSO — the admin surface, and the guarantee underneath it.
 *
 * The last two tests are the important ones. A broken SSO configuration must
 * never be able to lock the people who can fix it out of the instance that
 * holds the configuration, so there is no "SSO only" switch to get wrong and
 * there is a console command that turns SAML off without the studio.
 */
class SsoAdminTest extends TestCase
{
    use RefreshDatabase;

    private const BASE = '/api/v1/sso';

    protected function setUp(): void
    {
        parent::setUp();

        config([
            'app.url' => 'https://bi.example.test',
            'mad-dash.notifications.studio_url' => 'https://studio.example.test',
        ]);
    }

    // ---- access ------------------------------------------------------------

    public function test_the_whole_panel_is_admin_only(): void
    {
        $this->actingAsOrgUser('editor');

        $this->getJson(self::BASE.'/connection')->assertStatus(403);
        $this->putJson(self::BASE.'/connection', ['enabled' => true])->assertStatus(403);
        $this->getJson(self::BASE.'/scim/tokens')->assertStatus(403);
        $this->postJson(self::BASE.'/scim/tokens', ['name' => 'x'])->assertStatus(403);
        $this->getJson(self::BASE.'/members')->assertStatus(403);
    }

    // ---- connection --------------------------------------------------------

    public function test_an_unconfigured_organization_still_gets_the_urls_it_has_to_paste(): void
    {
        $this->actingAsOrgUser('admin');

        $this->getJson(self::BASE.'/connection')
            ->assertOk()
            ->assertJsonPath('data.connection', null)
            ->assertJsonPath('data.urls.scimBaseUrl', 'https://bi.example.test/scim/v2');
    }

    public function test_saving_a_connection_normalizes_a_pasted_pem_and_publishes_the_sp_urls(): void
    {
        $this->actingAsOrgUser('admin');

        $response = $this->putJson(self::BASE.'/connection', [
            'enabled' => true,
            'idpEntityId' => 'https://idp.example.test/metadata',
            'idpSsoUrl' => 'https://idp.example.test/sso',
            // Pasted straight out of a terminal, armour and all.
            'certificates' => [SamlFixture::key('idp')['certificate']],
            'groupRoleMap' => ['BI-Admins' => 'admin'],
            'defaultRole' => 'viewer',
        ]);

        $response->assertOk()
            ->assertJsonPath('data.enabled', true)
            // `usable` is the state /login is actually in — enabled AND
            // carrying an entity id, an SSO URL and a certificate. The
            // settings screen reads THIS, not the switch position.
            ->assertJsonPath('data.usable', true)
            ->assertJsonPath('data.defaultRole', 'viewer')
            ->assertJsonPath('data.groupRoleMap.BI-Admins', 'admin');

        $ulid = $response->json('data.ulid');
        $this->assertSame(
            'https://bi.example.test/api/v1/auth/saml/'.$ulid.'/acs',
            $response->json('data.sp.acsUrl'),
        );
        $this->assertSame(
            'https://bi.example.test/api/v1/auth/saml/'.$ulid.'/metadata',
            $response->json('data.sp.entityId'),
        );

        // Stored as bare base64 DER whichever shape was pasted.
        $stored = SsoConnection::forOrganization($this->organization->id);
        $this->assertSame([SamlFixture::certificateBody('idp')], $stored->idp_certificates);

        // And the fingerprint is surfaced instead of the body.
        $this->assertNotEmpty($response->json('data.certificates.0.fingerprint'));
    }

    public function test_an_unreadable_certificate_is_refused(): void
    {
        $this->actingAsOrgUser('admin');

        $this->putJson(self::BASE.'/connection', ['certificates' => ['not base64 at all !!!']])
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::VALIDATION_FAILED);
    }

    public function test_a_role_outside_the_assignable_set_is_refused(): void
    {
        $this->actingAsOrgUser('admin');

        // `owner` is not assignable by a directory, at any layer.
        $this->putJson(self::BASE.'/connection', ['groupRoleMap' => ['Everyone' => 'owner']])
            ->assertStatus(422);

        $this->putJson(self::BASE.'/connection', ['defaultRole' => 'owner'])->assertStatus(422);
    }

    public function test_the_clock_skew_cannot_be_set_past_the_ceiling(): void
    {
        $this->actingAsOrgUser('admin');

        $this->putJson(self::BASE.'/connection', ['clockSkewS' => 99999])->assertStatus(422);
    }

    // ---- metadata ----------------------------------------------------------

    public function test_pasted_idp_metadata_is_parsed_into_the_form_prefill(): void
    {
        $this->actingAsOrgUser('admin');

        $this->postJson(self::BASE.'/connection/metadata', ['metadata' => $this->idpMetadata()])
            ->assertOk()
            ->assertJsonPath('data.idpEntityId', 'https://idp.example.test/metadata')
            ->assertJsonPath('data.idpSsoUrl', 'https://idp.example.test/sso')
            ->assertJsonPath('data.certificates.0', SamlFixture::certificateBody('idp'))
            ->assertJsonPath('data.nameIdFormat', SamlFixture::NAMEID_EMAIL);
    }

    public function test_metadata_carrying_a_doctype_is_refused_like_any_other_hostile_xml(): void
    {
        $this->actingAsOrgUser('admin');

        $hostile = '<!DOCTYPE x [<!ENTITY e SYSTEM "file:///etc/passwd">]>'.$this->idpMetadata();

        $this->postJson(self::BASE.'/connection/metadata', ['metadata' => $hostile])
            ->assertStatus(422)
            ->assertJsonPath('error.code', ErrorCodes::SSO_METADATA_INVALID);
    }

    public function test_metadata_that_describes_no_identity_provider_is_refused_with_a_usable_reason(): void
    {
        $this->actingAsOrgUser('admin');

        $response = $this->postJson(self::BASE.'/connection/metadata', [
            'metadata' => '<?xml version="1.0"?><md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="x"/>',
        ]);

        $response->assertStatus(422);
        $this->assertStringContainsString('identity provider', (string) $response->json('error.message'));
    }

    public function test_the_sp_metadata_endpoint_is_public_and_downloadable(): void
    {
        $this->actingAsOrgUser('admin');
        $connection = $this->connection();

        $response = $this->get('/api/v1/auth/saml/'.$connection->ulid.'/metadata');

        $response->assertOk();
        $this->assertStringContainsString('application/samlmetadata+xml', (string) $response->headers->get('Content-Type'));
        $this->assertStringContainsString('mad-dash-sp-metadata.xml', (string) $response->headers->get('Content-Disposition'));
    }

    // ---- SP keypair --------------------------------------------------------

    public function test_generating_the_sp_keypair_publishes_the_certificate_and_never_the_key(): void
    {
        $this->actingAsOrgUser('admin');
        $this->connection();

        $response = $this->postJson(self::BASE.'/connection/keypair');

        $response->assertOk()->assertJsonPath('data.hasSpKeypair', true);

        $body = (string) $response->getContent();
        $this->assertStringContainsString('BEGIN CERTIFICATE', $body);
        $this->assertStringNotContainsString('PRIVATE KEY', $body);

        // And the published metadata now advertises the signing key.
        $ulid = $response->json('data.ulid');
        $metadata = (string) $this->get('/api/v1/auth/saml/'.$ulid.'/metadata')->getContent();
        $this->assertStringContainsString('<md:KeyDescriptor use="signing">', $metadata);
    }

    // ---- diagnostics -------------------------------------------------------

    public function test_the_connection_test_reports_each_check_separately(): void
    {
        $this->actingAsOrgUser('admin');
        $this->connection();

        $response = $this->postJson(self::BASE.'/connection/test');

        $response->assertOk();
        $checks = collect($response->json('data.checks'))->keyBy('key');

        $this->assertTrue($checks['entityId']['ok']);
        $this->assertTrue($checks['ssoUrl']['ok']);
        $this->assertTrue($checks['certificate']['ok']);
        $this->assertTrue($checks['certificateValidity']['ok']);
    }

    public function test_the_connection_test_flags_a_missing_certificate(): void
    {
        $this->actingAsOrgUser('admin');
        $connection = $this->connection();
        $connection->forceFill(['idp_certificates' => []])->save();

        $checks = collect($this->postJson(self::BASE.'/connection/test')->json('data.checks'))->keyBy('key');

        $this->assertFalse($checks['certificate']['ok']);
    }

    public function test_probing_a_real_response_reports_the_exact_reason_it_failed(): void
    {
        $this->actingAsOrgUser('admin');
        $connection = $this->connection();

        $response = $this->postJson(self::BASE.'/connection/test', [
            'samlResponse' => SamlFixture::encoded($connection, ['audience' => 'https://somewhere-else.test']),
        ]);

        $response->assertOk()->assertJsonPath('data.probe.ok', false);
        // Admin-only, so unlike the login path it names the failing check.
        $this->assertStringContainsString('audience', (string) $response->json('data.probe.message'));
    }

    public function test_probing_a_good_response_reports_the_identity_and_the_role_it_would_get(): void
    {
        $this->actingAsOrgUser('admin');
        $connection = $this->connection();
        $connection->forceFill(['group_role_map' => ['BI-Admins' => 'admin']])->save();
        $connection->refresh();

        $response = $this->postJson(self::BASE.'/connection/test', [
            'samlResponse' => SamlFixture::encoded($connection, [
                'email' => 'ana@acme.example',
                'groups' => ['BI-Admins'],
            ]),
        ]);

        $response->assertOk()
            ->assertJsonPath('data.probe.ok', true)
            ->assertJsonPath('data.probe.email', 'ana@acme.example')
            ->assertJsonPath('data.probe.role', 'admin')
            ->assertJsonPath('data.probe.signedElements.0', 'Assertion');
    }

    // ---- SCIM tokens -------------------------------------------------------

    public function test_a_scim_token_is_shown_exactly_once_and_never_again(): void
    {
        $this->actingAsOrgUser('admin');

        $created = $this->postJson(self::BASE.'/scim/tokens', ['name' => 'Okta']);

        $created->assertStatus(201);
        $secret = (string) $created->json('data.token');
        $this->assertStringStartsWith(ScimToken::PREFIX, $secret);

        $list = $this->getJson(self::BASE.'/scim/tokens');
        $list->assertOk()->assertJsonPath('data.0.name', 'Okta');

        // The list carries the prefix, never the secret.
        $this->assertStringNotContainsString($secret, (string) $list->getContent());
        $this->assertSame(substr($secret, 0, 18), $list->json('data.0.tokenPrefix'));
    }

    public function test_revoking_a_token_stops_it_immediately_and_keeps_the_ledger_row(): void
    {
        $this->actingAsOrgUser('admin');

        $created = $this->postJson(self::BASE.'/scim/tokens', ['name' => 'Okta']);
        $secret = (string) $created->json('data.token');
        $id = (int) $created->json('data.id');

        $this->withToken($secret)->getJson('/scim/v2/Users')->assertOk();

        $this->deleteJson(self::BASE.'/scim/tokens/'.$id)->assertNoContent();

        $this->withToken($secret)->getJson('/scim/v2/Users')->assertStatus(401);
        $this->assertDatabaseHas('scim_tokens', ['id' => $id]);
    }

    // ---- provisioned members ----------------------------------------------

    public function test_the_members_table_reports_where_each_membership_came_from(): void
    {
        $admin = $this->actingAsOrgUser('admin');

        $provisioned = User::factory()->create(['name' => 'Bruno', 'email' => 'bruno@acme.example']);
        $this->organization->users()->attach($provisioned->id, [
            'role' => 'viewer', 'joined_at' => now(), 'provision_source' => 'scim', 'external_id' => '00u9',
        ]);

        $response = $this->getJson(self::BASE.'/members?perPage=50');

        $response->assertOk();
        $rows = collect($response->json('data'))->keyBy('email');

        $this->assertSame('local', $rows[$admin->email]['source']);
        $this->assertSame('scim', $rows['bruno@acme.example']['source']);
        $this->assertSame('00u9', $rows['bruno@acme.example']['externalId']);
        $this->assertTrue($rows['bruno@acme.example']['active']);
        $this->assertSame(2, $response->json('meta.total'));
    }

    public function test_an_enabled_connection_without_a_certificate_reports_itself_unusable(): void
    {
        $this->actingAsOrgUser('admin');

        // The exact shape that used to earn a green "SAML ligado" badge for a
        // provider /login would never offer: switched on, no certificate.
        $this->putJson(self::BASE.'/connection', [
            'enabled' => true,
            'idpEntityId' => 'https://idp.example.test/metadata',
            'idpSsoUrl' => 'https://idp.example.test/sso',
            'certificates' => [],
        ])
            ->assertOk()
            ->assertJsonPath('data.enabled', true)
            ->assertJsonPath('data.usable', false)
            ->assertJsonPath('data.certificates', []);

        // …and the login screen agrees: the SAML provider list is empty.
        $this->getJson('/api/v1/auth/sso-config')
            ->assertOk()
            ->assertJsonPath('data.saml', []);
    }

    // ---- the escape hatch --------------------------------------------------

    public function test_a_local_admin_can_always_still_sign_in_with_a_password_however_broken_sso_is(): void
    {
        $admin = $this->actingAsOrgUser('admin');
        $admin->forceFill(['password' => 'a-real-password'])->save();

        // As broken as a connection gets: enabled, and nothing else usable.
        $connection = new SsoConnection([
            'enabled' => true,
            'idp_entity_id' => 'https://idp.example.test/metadata',
            'idp_sso_url' => 'https://idp.example.test/sso',
            'idp_certificates' => ['not-a-certificate'],
        ]);
        $connection->organization_id = $this->organization->id;
        $connection->save();

        // SAML is dead…
        $this->post('/api/v1/auth/saml/'.$connection->ulid.'/acs', ['SAMLResponse' => 'garbage'])
            ->assertRedirect();

        // …and the password door is untouched. There is no setting anywhere
        // that could have closed it.
        $this->postJson('/api/v1/auth/login', [
            'email' => $admin->email,
            'password' => 'a-real-password',
        ])->assertOk()->assertJsonStructure(['data' => ['token']]);
    }

    public function test_the_console_command_disables_sso_without_touching_password_login(): void
    {
        $admin = $this->actingAsOrgUser('admin');
        $admin->forceFill(['password' => 'a-real-password'])->save();

        $connection = $this->connection();
        $this->assertTrue($connection->fresh()->enabled);

        Artisan::call('mad-dash:sso-disable', ['--org' => $this->organization->slug]);

        $this->assertFalse($connection->fresh()->enabled);

        $this->postJson('/api/v1/auth/login', [
            'email' => $admin->email,
            'password' => 'a-real-password',
        ])->assertOk();
    }

    public function test_the_console_command_can_report_without_changing_anything(): void
    {
        $this->actingAsOrgUser('admin');
        $connection = $this->connection();

        Artisan::call('mad-dash:sso-disable', ['--list' => true]);

        $this->assertTrue($connection->fresh()->enabled);
    }

    public function test_the_login_page_learns_which_workspaces_offer_saml(): void
    {
        $this->actingAsOrgUser('admin');
        $connection = $this->connection();

        $this->getJson('/api/v1/auth/sso-config')
            ->assertOk()
            ->assertJsonPath('data.saml.0.name', $this->organization->name)
            ->assertJsonPath('data.saml.0.loginUrl', $connection->loginUrl());

        config(['mad-dash.sso.saml.show_on_login' => false]);

        $this->getJson('/api/v1/auth/sso-config')->assertOk()->assertJsonPath('data.saml', []);
    }

    // ---- helpers -----------------------------------------------------------

    private function connection(): SsoConnection
    {
        $connection = new SsoConnection([
            'enabled' => true,
            'idp_entity_id' => 'https://idp.example.test/metadata',
            'idp_sso_url' => 'https://idp.example.test/sso',
            'idp_certificates' => [SamlFixture::certificateBody('idp')],
            'nameid_format' => SamlFixture::NAMEID_EMAIL,
            'allow_idp_initiated' => true,
        ]);
        $connection->organization_id = $this->organization->id;
        $connection->save();

        return $connection->refresh();
    }

    private function idpMetadata(): string
    {
        $certificate = SamlFixture::certificateBody('idp');

        return <<<XML
<?xml version="1.0"?>
<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="https://idp.example.test/metadata">
  <md:IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">
    <md:KeyDescriptor use="signing">
      <ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#">
        <ds:X509Data><ds:X509Certificate>{$certificate}</ds:X509Certificate></ds:X509Data>
      </ds:KeyInfo>
    </md:KeyDescriptor>
    <md:NameIDFormat>urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress</md:NameIDFormat>
    <md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://idp.example.test/sso"/>
    <md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://idp.example.test/sso"/>
  </md:IDPSSODescriptor>
</md:EntityDescriptor>
XML;
    }
}
