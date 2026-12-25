<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Organization;
use App\Models\ScimGroup;
use App\Models\ScimToken;
use App\Models\SsoConnection;
use App\Models\User;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Illuminate\Testing\TestResponse;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

/**
 * SCIM 2.0 provisioning against the shapes RFC 7643/7644 actually define.
 *
 * The assertions that matter here are the ones a mistake is expensive in:
 *
 *  - **Deprovisioning revokes access and keeps content.** The single most
 *    important test in this file. HR offboards somebody; their dashboards do
 *    NOT disappear with them.
 *  - **The last owner cannot be deprovisioned.** A directory that deactivates
 *    every account would otherwise leave a workspace nobody can administer —
 *    the exact lockout the escape hatch exists to prevent.
 *  - **`roles` is read-only.** A provisioning token must not be one PATCH away
 *    from making an account an admin.
 *  - **Tenancy comes from the credential.** One organization's token can never
 *    see, still less deprovision, another organization's people.
 */
class ScimProvisioningTest extends TestCase
{
    use RefreshDatabase;

    private const BASE = '/scim/v2';

    private Organization $org;

    private User $owner;

    private string $token;

    protected function setUp(): void
    {
        parent::setUp();

        config(['app.url' => 'https://bi.example.test']);

        $this->org = Organization::create(['name' => 'Acme BI', 'slug' => 'acme-scim-'.fake()->unique()->lexify('????')]);
        $this->owner = User::factory()->create([
            'email' => 'owner@acme.example',
            'current_organization_id' => $this->org->id,
        ]);
        $this->org->users()->attach($this->owner->id, ['role' => 'owner', 'joined_at' => now()]);

        $minted = ScimToken::issueFor($this->org->id, $this->owner->id, 'Okta');
        $this->token = (string) $minted->plainSecret;
    }

    // ---- authentication ----------------------------------------------------

    public function test_a_request_without_a_token_is_rejected_in_scims_own_error_shape(): void
    {
        $response = $this->getJson(self::BASE.'/Users');

        $response->assertStatus(401)
            ->assertJsonPath('schemas.0', 'urn:ietf:params:scim:api:messages:2.0:Error')
            // `status` is a STRING in SCIM, not a number. Clients parse it.
            ->assertJsonPath('status', '401');

        $this->assertStringContainsString('application/scim+json', (string) $response->headers->get('Content-Type'));
    }

    public function test_an_unknown_a_revoked_and_an_expired_token_are_indistinguishable(): void
    {
        $revoked = ScimToken::issueFor($this->org->id, $this->owner->id, 'old');
        $revokedSecret = (string) $revoked->plainSecret;
        $revoked->revoke();

        $expired = ScimToken::issueFor($this->org->id, $this->owner->id, 'expired');
        $expiredSecret = (string) $expired->plainSecret;
        $expired->forceFill(['expires_at' => now()->subDay()])->save();

        foreach ([ScimToken::PREFIX.str_repeat('0', 64), $revokedSecret, $expiredSecret] as $secret) {
            $this->withToken($secret)->getJson(self::BASE.'/Users')
                ->assertStatus(401)
                ->assertJsonPath('detail', 'Invalid or revoked SCIM token.');
        }
    }

    public function test_a_freshly_minted_token_works_and_records_its_use(): void
    {
        $this->scim('GET', '/Users')->assertOk();

        $this->assertNotNull(ScimToken::query()->where('name', 'Okta')->first()?->last_used_at);
    }

    public function test_rotation_leaves_the_old_token_working_until_it_is_revoked(): void
    {
        $rotated = ScimToken::issueFor($this->org->id, $this->owner->id, 'Okta (new)');
        $newSecret = (string) $rotated->plainSecret;

        // Both live: that overlap is what makes a rotation a non-event.
        $this->scim('GET', '/Users')->assertOk();
        $this->withToken($newSecret)->getJson(self::BASE.'/Users')->assertOk();

        ScimToken::query()->where('name', 'Okta')->first()?->revoke();

        $this->scim('GET', '/Users')->assertStatus(401);
        $this->withToken($newSecret)->getJson(self::BASE.'/Users')->assertOk();
    }

    // ---- discovery ---------------------------------------------------------

    public function test_service_provider_config_advertises_exactly_what_is_implemented(): void
    {
        $this->scim('GET', '/ServiceProviderConfig')
            ->assertOk()
            ->assertJsonPath('schemas.0', 'urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig')
            ->assertJsonPath('patch.supported', true)
            ->assertJsonPath('filter.supported', true)
            ->assertJsonPath('etag.supported', true)
            ->assertJsonPath('bulk.supported', false)
            ->assertJsonPath('sort.supported', false)
            ->assertJsonPath('changePassword.supported', false)
            ->assertJsonPath('authenticationSchemes.0.type', 'oauthbearertoken');
    }

    public function test_resource_types_and_schemas_are_listed_and_individually_addressable(): void
    {
        $this->scim('GET', '/ResourceTypes')
            ->assertOk()
            ->assertJsonPath('schemas.0', 'urn:ietf:params:scim:api:messages:2.0:ListResponse')
            ->assertJsonPath('totalResults', 2);

        $this->scim('GET', '/ResourceTypes/User')->assertOk()->assertJsonPath('endpoint', '/Users');

        $this->scim('GET', '/Schemas')->assertOk()->assertJsonPath('totalResults', 2);
        $this->scim('GET', '/Schemas/urn:ietf:params:scim:schemas:core:2.0:User')
            ->assertOk()
            ->assertJsonPath('name', 'User');
    }

    // ---- users: CRUD -------------------------------------------------------

    public function test_creating_a_user_answers_201_with_a_location_an_etag_and_the_core_schema(): void
    {
        $response = $this->createUser('ana@acme.example', 'Ana Souza', '00u1abc');

        $response->assertStatus(201)
            ->assertJsonPath('schemas.0', 'urn:ietf:params:scim:schemas:core:2.0:User')
            ->assertJsonPath('userName', 'ana@acme.example')
            ->assertJsonPath('displayName', 'Ana Souza')
            ->assertJsonPath('name.givenName', 'Ana')
            ->assertJsonPath('name.familyName', 'Souza')
            ->assertJsonPath('emails.0.value', 'ana@acme.example')
            ->assertJsonPath('emails.0.primary', true)
            ->assertJsonPath('externalId', '00u1abc')
            ->assertJsonPath('active', true)
            ->assertJsonPath('meta.resourceType', 'User');

        $id = $response->json('id');
        $this->assertSame(
            'https://bi.example.test/scim/v2/Users/'.$id,
            $response->headers->get('Location'),
        );
        $this->assertStringStartsWith('W/"', (string) $response->headers->get('ETag'));

        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();
        $this->assertSame('viewer', $user->roleIn($this->org));
        $this->assertSame('scim', $this->source($user));
    }

    public function test_creating_the_same_user_twice_is_a_409_uniqueness(): void
    {
        $this->createUser('ana@acme.example')->assertStatus(201);

        $this->createUser('ana@acme.example')
            ->assertStatus(409)
            ->assertJsonPath('scimType', 'uniqueness');
    }

    public function test_a_user_without_a_usable_email_is_refused(): void
    {
        $this->scim('POST', '/Users', [
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:User'],
            'userName' => 'not-an-email',
        ])->assertStatus(400)->assertJsonPath('scimType', 'invalidValue');
    }

    public function test_reading_an_unknown_user_is_a_404_in_the_scim_shape(): void
    {
        $this->scim('GET', '/Users/01j0000000000000000000nope')
            ->assertStatus(404)
            ->assertJsonPath('status', '404');
    }

    public function test_put_replaces_the_profile(): void
    {
        $id = $this->createUser('ana@acme.example', 'Ana Souza')->json('id');

        $this->scim('PUT', '/Users/'.$id, [
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:User'],
            'userName' => 'ana.souza@acme.example',
            'name' => ['givenName' => 'Ana', 'familyName' => 'Souza Lima'],
            'externalId' => '00u-new',
            'active' => true,
        ])->assertOk()
            ->assertJsonPath('userName', 'ana.souza@acme.example')
            ->assertJsonPath('displayName', 'Ana Souza Lima')
            ->assertJsonPath('externalId', '00u-new');

        $this->assertNull(User::query()->where('email', 'ana@acme.example')->first());
    }

    public function test_patch_with_a_path_and_patch_with_a_bare_value_map_both_work(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');

        // Shape 1 — Okta / Google.
        $this->patchUser($id, [['op' => 'replace', 'path' => 'displayName', 'value' => 'Ana S.']])
            ->assertOk()
            ->assertJsonPath('displayName', 'Ana S.');

        // Shape 2 — Entra ID sends no path at all.
        $this->patchUser($id, [['op' => 'replace', 'value' => ['active' => false]]])
            ->assertOk()
            ->assertJsonPath('active', false);
    }

    public function test_an_unsupported_patch_path_fails_loudly_instead_of_being_ignored(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');

        // A patch we silently swallowed would be a leaver who keeps access.
        $this->patchUser($id, [['op' => 'replace', 'path' => 'wildlyUnknown', 'value' => 'x']])
            ->assertStatus(400)
            ->assertJsonPath('scimType', 'invalidSyntax');
    }

    public function test_a_profile_attribute_we_do_not_store_is_accepted_and_ignored(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');

        // An IdP pushes its whole profile; failing the sync over `title`
        // would break provisioning for a field nobody asked for.
        $this->patchUser($id, [['op' => 'replace', 'path' => 'title', 'value' => 'Analyst']])
            ->assertOk();
    }

    public function test_a_patch_body_without_the_patchop_schema_is_rejected(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');

        $this->scim('PATCH', '/Users/'.$id, [
            'Operations' => [['op' => 'replace', 'path' => 'active', 'value' => false]],
        ])->assertStatus(400)->assertJsonPath('scimType', 'invalidSyntax');
    }

    // ---- users: filter + pagination ---------------------------------------

    public function test_filtering_by_username_returns_the_list_response_shape(): void
    {
        $this->createUser('ana@acme.example');
        $this->createUser('bruno@acme.example');

        $response = $this->scim('GET', '/Users?filter='.rawurlencode('userName eq "ana@acme.example"'));

        $response->assertOk()
            ->assertJsonPath('schemas.0', 'urn:ietf:params:scim:api:messages:2.0:ListResponse')
            ->assertJsonPath('totalResults', 1)
            ->assertJsonPath('startIndex', 1)
            ->assertJsonPath('itemsPerPage', 1)
            ->assertJsonPath('Resources.0.userName', 'ana@acme.example');
    }

    public function test_filtering_is_case_insensitive_and_also_works_on_external_id_and_active(): void
    {
        $id = $this->createUser('ana@acme.example', 'Ana', '00u1abc')->json('id');
        $this->createUser('bruno@acme.example', 'Bruno', '00u2def');

        $this->scim('GET', '/Users?filter='.rawurlencode('userName eq "ANA@ACME.EXAMPLE"'))
            ->assertOk()->assertJsonPath('totalResults', 1);

        $this->scim('GET', '/Users?filter='.rawurlencode('externalId eq "00u2def"'))
            ->assertOk()->assertJsonPath('Resources.0.userName', 'bruno@acme.example');

        $this->patchUser($id, [['op' => 'replace', 'path' => 'active', 'value' => false]]);

        // `active eq false` — unquoted boolean, which is what Entra sends.
        $this->scim('GET', '/Users?filter='.rawurlencode('active eq false'))
            ->assertOk()
            ->assertJsonPath('totalResults', 1)
            ->assertJsonPath('Resources.0.userName', 'ana@acme.example');
    }

    public function test_an_unsupported_filter_is_a_400_invalid_filter_not_a_wrong_answer(): void
    {
        // Answering the wrong result set during a deprovisioning sync
        // deactivates the wrong people, so we refuse rather than guess.
        $this->scim('GET', '/Users?filter='.rawurlencode('userName eq "a" and active eq true'))
            ->assertStatus(400)
            ->assertJsonPath('scimType', 'invalidFilter');

        $this->scim('GET', '/Users?filter='.rawurlencode('password eq "x"'))
            ->assertStatus(400)
            ->assertJsonPath('scimType', 'invalidFilter');
    }

    public function test_pagination_is_one_based_and_reports_the_full_total(): void
    {
        foreach (range(1, 5) as $n) {
            $this->createUser('user'.$n.'@acme.example');
        }

        // 5 created + the owner from setUp.
        $first = $this->scim('GET', '/Users?startIndex=1&count=2');
        $first->assertOk()
            ->assertJsonPath('totalResults', 6)
            ->assertJsonPath('startIndex', 1)
            ->assertJsonPath('itemsPerPage', 2);

        $second = $this->scim('GET', '/Users?startIndex=3&count=2');
        $second->assertOk()->assertJsonPath('startIndex', 3);

        // startIndex is 1-based: page two must not repeat page one.
        $this->assertNotSame($first->json('Resources.0.id'), $second->json('Resources.0.id'));

        // `count=0` asks for the total only.
        $this->scim('GET', '/Users?count=0')
            ->assertOk()
            ->assertJsonPath('totalResults', 6)
            ->assertJsonPath('itemsPerPage', 0);

        // A count above the ceiling is clamped, never honoured.
        $this->scim('GET', '/Users?count=99999')->assertOk()->assertJsonPath('itemsPerPage', 6);
    }

    // ---- etags -------------------------------------------------------------

    public function test_a_conditional_get_answers_304_and_a_stale_if_match_answers_412(): void
    {
        $created = $this->createUser('ana@acme.example');
        $id = $created->json('id');
        $version = (string) $created->headers->get('ETag');

        $this->withToken($this->token)
            ->withHeaders(['If-None-Match' => $version])
            ->get(self::BASE.'/Users/'.$id)
            ->assertStatus(304);

        $this->withToken($this->token)
            ->withHeaders(['If-Match' => 'W/"deadbeef"'])
            ->patchJson(self::BASE.'/Users/'.$id, $this->patchBody([
                ['op' => 'replace', 'path' => 'displayName', 'value' => 'Nope'],
            ]))
            ->assertStatus(412);

        // The current version is accepted.
        $this->withToken($this->token)
            ->withHeaders(['If-Match' => $version])
            ->patchJson(self::BASE.'/Users/'.$id, $this->patchBody([
                ['op' => 'replace', 'path' => 'displayName', 'value' => 'Ana S.'],
            ]))
            ->assertOk();
    }

    // ---- deprovisioning ----------------------------------------------------

    public function test_deprovisioning_revokes_every_session_and_token_but_keeps_the_content(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');
        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();

        // She has a live studio session and she built a dashboard.
        $user->createToken('studio');
        DB::table('sessions')->insert([
            'id' => 'sess-ana', 'user_id' => $user->id, 'ip_address' => '127.0.0.1',
            'user_agent' => 'test', 'payload' => '', 'last_activity' => time(),
        ]);

        app(TenantContext::class)->set($this->org);
        $dashboard = Dashboard::create([
            'organization_id' => $this->org->id,
            'name' => 'Receita mensal',
            'slug' => 'receita-mensal',
            'created_by' => $user->id,
        ]);

        $this->patchUser($id, [['op' => 'replace', 'path' => 'active', 'value' => false]])
            ->assertOk()
            ->assertJsonPath('active', false);

        // Access: gone, now, not at the end of some TTL.
        $this->assertSame(0, $user->tokens()->count());
        $this->assertSame(0, DB::table('sessions')->where('user_id', $user->id)->count());
        $this->assertNull($user->fresh()->roleIn($this->org));
        $this->assertNotNull($user->fresh()->deactivated_at);

        // Content: untouched, still the organization's.
        $this->assertDatabaseHas('dashboards', [
            'id' => $dashboard->id,
            'organization_id' => $this->org->id,
            'created_by' => $user->id,
            'deleted_at' => null,
        ]);
        $this->assertNotNull(User::query()->find($user->id), 'the account row itself survives');
    }

    public function test_delete_deprovisions_and_keeps_the_content_too(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');
        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();

        app(TenantContext::class)->set($this->org);
        Dashboard::create([
            'organization_id' => $this->org->id,
            'name' => 'Churn',
            'slug' => 'churn',
            'created_by' => $user->id,
        ]);

        $this->scim('DELETE', '/Users/'.$id)->assertStatus(204);

        $this->assertNull($user->fresh()->roleIn($this->org));
        $this->assertDatabaseHas('dashboards', ['slug' => 'churn', 'created_by' => $user->id, 'deleted_at' => null]);

        // Soft by design — the resource is still readable, marked inactive.
        $this->scim('GET', '/Users/'.$id)->assertOk()->assertJsonPath('active', false);
    }

    public function test_a_deprovisioned_user_cannot_use_the_studio_api_any_more(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');
        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();
        $token = $user->createToken('studio')->plainTextToken;

        $this->withToken($token)->getJson('/api/v1/organizations/current')->assertOk();

        $this->patchUser($id, [['op' => 'replace', 'path' => 'active', 'value' => false]]);

        // The token row is gone — "revoked in an hour" is not a revocation.
        $this->assertSame(0, $user->fresh()->tokens()->count());

        // Laravel's request guard caches the resolved user for the lifetime of
        // the test process, so a second call would otherwise reuse the
        // identity the FIRST request resolved and prove nothing.
        $this->app['auth']->forgetGuards();

        $this->withToken($token)->getJson('/api/v1/organizations/current')->assertStatus(401);
    }

    public function test_reactivating_restores_the_membership(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');

        $this->patchUser($id, [['op' => 'replace', 'path' => 'active', 'value' => false]]);
        $this->patchUser($id, [['op' => 'replace', 'path' => 'active', 'value' => true]])
            ->assertOk()
            ->assertJsonPath('active', true);

        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();
        $this->assertSame('viewer', $user->roleIn($this->org));
        $this->assertNull($user->deactivated_at);
    }

    public function test_the_last_owner_cannot_be_deprovisioned(): void
    {
        $ownerScimId = $this->owner->ulid;

        $this->patchUser($ownerScimId, [['op' => 'replace', 'path' => 'active', 'value' => false]])
            ->assertStatus(400)
            ->assertJsonPath('scimType', 'mutability');

        $this->assertSame('owner', $this->owner->fresh()->roleIn($this->org));

        $this->scim('DELETE', '/Users/'.$ownerScimId)->assertStatus(400);
    }

    // ---- roles and groups --------------------------------------------------

    public function test_roles_are_read_only_over_scim(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');

        $this->patchUser($id, [['op' => 'replace', 'path' => 'roles', 'value' => [['value' => 'admin']]]])
            ->assertStatus(400)
            ->assertJsonPath('scimType', 'mutability');

        $this->assertSame('viewer', User::query()->where('email', 'ana@acme.example')->firstOrFail()->roleIn($this->org));
    }

    public function test_group_membership_drives_the_role_and_removing_it_takes_the_role_back(): void
    {
        $this->connectionWithMap(['BI-Admins' => 'admin', 'BI-Editors' => 'editor']);

        $userId = $this->createUser('ana@acme.example')->json('id');

        $group = $this->scim('POST', '/Groups', [
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:Group'],
            'displayName' => 'BI-Admins',
            'externalId' => 'grp-1',
            'members' => [['value' => $userId]],
        ]);

        $group->assertStatus(201)
            ->assertJsonPath('displayName', 'BI-Admins')
            ->assertJsonPath('members.0.value', $userId);

        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();
        $this->assertSame('admin', $user->roleIn($this->org));

        // Removal through the value path Okta and Entra actually send.
        $this->scim('PATCH', '/Groups/'.$group->json('id'), $this->patchBody([
            ['op' => 'remove', 'path' => 'members[value eq "'.$userId.'"]'],
        ]))->assertOk()->assertJsonPath('members', []);

        $this->assertSame('viewer', $user->fresh()->roleIn($this->org));
    }

    public function test_membership_of_two_mapped_groups_resolves_upward_deterministically(): void
    {
        $this->connectionWithMap(['BI-Viewers' => 'viewer', 'BI-Admins' => 'admin']);

        $userId = $this->createUser('ana@acme.example')->json('id');

        foreach (['BI-Viewers', 'BI-Admins'] as $name) {
            $this->scim('POST', '/Groups', [
                'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:Group'],
                'displayName' => $name,
                'members' => [['value' => $userId]],
            ])->assertStatus(201);
        }

        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();
        $this->assertSame('admin', $user->roleIn($this->org));

        // Order of removal must not change the outcome for the other group.
        $admins = ScimGroup::query()->withoutGlobalScopes()->where('display_name', 'BI-Admins')->firstOrFail();
        $this->scim('PATCH', '/Groups/'.$admins->ulid, $this->patchBody([
            ['op' => 'remove', 'path' => 'members[value eq "'.$userId.'"]'],
        ]))->assertOk();

        $this->assertSame('viewer', $user->fresh()->roleIn($this->org));
    }

    public function test_a_group_never_confers_owner_and_never_demotes_one(): void
    {
        $this->connectionWithMap(['Everyone' => 'admin']);

        $this->scim('POST', '/Groups', [
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:Group'],
            'displayName' => 'Everyone',
            'members' => [['value' => $this->owner->ulid]],
        ])->assertStatus(201);

        // The owner is in a group mapped to admin and stays the owner.
        $this->assertSame('owner', $this->owner->fresh()->roleIn($this->org));
    }

    public function test_a_group_does_not_overwrite_a_role_an_admin_granted_by_hand(): void
    {
        $this->connectionWithMap(['BI-Viewers' => 'viewer']);

        $local = User::factory()->create(['email' => 'gabi@acme.example']);
        $this->org->users()->attach($local->id, [
            'role' => 'admin', 'joined_at' => now(), 'provision_source' => 'local',
        ]);

        $this->scim('POST', '/Groups', [
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:Group'],
            'displayName' => 'BI-Viewers',
            'members' => [['value' => $local->ulid]],
        ])->assertStatus(201);

        $this->assertSame('admin', $local->fresh()->roleIn($this->org));
    }

    public function test_groups_can_be_listed_filtered_replaced_and_deleted(): void
    {
        $this->connectionWithMap(['BI-Admins' => 'admin']);
        $userId = $this->createUser('ana@acme.example')->json('id');

        $group = $this->scim('POST', '/Groups', [
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:Group'],
            'displayName' => 'BI-Admins',
            'members' => [['value' => $userId]],
        ])->json('id');

        $this->scim('GET', '/Groups?filter='.rawurlencode('displayName eq "BI-Admins"'))
            ->assertOk()
            ->assertJsonPath('totalResults', 1)
            ->assertJsonPath('Resources.0.id', $group);

        $this->scim('GET', '/Groups/'.$group)->assertOk()
            ->assertJsonPath('displayName', 'BI-Admins')
            ->assertJsonPath('members.0.value', $userId);

        $this->scim('PUT', '/Groups/'.$group, [
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:Group'],
            'displayName' => 'BI-Admins',
            'members' => [],
        ])->assertOk()->assertJsonPath('members', []);

        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();
        $this->assertSame('viewer', $user->roleIn($this->org));

        $this->scim('DELETE', '/Groups/'.$group)->assertStatus(204);
        $this->scim('GET', '/Groups/'.$group)->assertStatus(404);
    }

    public function test_a_group_member_from_another_organization_is_refused(): void
    {
        $other = Organization::create(['name' => 'Other', 'slug' => 'other-scim']);
        $outsider = User::factory()->create();
        $other->users()->attach($outsider->id, ['role' => 'owner', 'joined_at' => now()]);

        $this->scim('POST', '/Groups', [
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:Group'],
            'displayName' => 'BI-Admins',
            'members' => [['value' => $outsider->ulid]],
        ])->assertStatus(400)->assertJsonPath('scimType', 'invalidValue');
    }

    public function test_an_sso_provisioned_user_cannot_raise_their_own_role(): void
    {
        $this->createUser('ana@acme.example');
        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();
        $this->assertSame('viewer', $user->roleIn($this->org));

        // Signed in as themselves, against the studio API — the only surface
        // they can reach. The role gate refuses before any handler runs, so
        // there is no request shape that reaches RoleMapper from the outside.
        Sanctum::actingAs($user);
        app(TenantContext::class)->set($this->org);

        $this->patchJson('/api/v1/organizations/members/'.$user->ulid, ['role' => 'admin'])
            ->assertStatus(403);

        $this->assertSame('viewer', $user->fresh()->roleIn($this->org));
    }

    public function test_an_admin_can_bring_a_deprovisioned_member_back(): void
    {
        $id = $this->createUser('ana@acme.example')->json('id');
        $user = User::query()->where('email', 'ana@acme.example')->firstOrFail();

        $this->scim('DELETE', '/Users/'.$id)->assertStatus(204);
        $this->assertNull($user->fresh()->roleIn($this->org));

        Sanctum::actingAs($this->owner);
        app(TenantContext::class)->set($this->org);

        // "Already a member" would be a dead end for a re-hire, so adding
        // them back revives the membership instead.
        $this->postJson('/api/v1/organizations/members', [
            'email' => 'ana@acme.example',
            'role' => 'editor',
        ])->assertStatus(201);

        $this->assertSame('editor', $user->fresh()->roleIn($this->org));
    }

    // ---- tenancy -----------------------------------------------------------

    public function test_a_token_can_only_ever_see_and_touch_its_own_organization(): void
    {
        $other = Organization::create(['name' => 'Other', 'slug' => 'other-tenant']);
        $outsider = User::factory()->create(['email' => 'outsider@other.example']);
        $other->users()->attach($outsider->id, ['role' => 'owner', 'joined_at' => now()]);

        $this->scim('GET', '/Users?filter='.rawurlencode('userName eq "outsider@other.example"'))
            ->assertOk()
            ->assertJsonPath('totalResults', 0);

        // Not "forbidden" — not found. Existence must not leak across tenants.
        $this->scim('GET', '/Users/'.$outsider->ulid)->assertStatus(404);
        $this->scim('DELETE', '/Users/'.$outsider->ulid)->assertStatus(404);

        $this->assertSame('owner', $outsider->fresh()->roleIn($other));
    }

    // ---- helpers -----------------------------------------------------------

    private function scim(string $method, string $path, array $body = []): TestResponse
    {
        $request = $this->withToken($this->token)->withHeaders(['Accept' => 'application/scim+json']);
        $url = self::BASE.$path;

        return match ($method) {
            'GET' => $request->get($url),
            'POST' => $request->postJson($url, $body),
            'PUT' => $request->putJson($url, $body),
            'PATCH' => $request->patchJson($url, $body),
            'DELETE' => $request->delete($url),
            default => throw new \InvalidArgumentException($method),
        };
    }

    private function createUser(string $email, string $name = 'Ana Souza', ?string $externalId = null): TestResponse
    {
        [$given, $family] = array_pad(explode(' ', $name, 2), 2, '');

        return $this->scim('POST', '/Users', array_filter([
            'schemas' => ['urn:ietf:params:scim:schemas:core:2.0:User'],
            'userName' => $email,
            'name' => ['givenName' => $given, 'familyName' => $family],
            'emails' => [['value' => $email, 'type' => 'work', 'primary' => true]],
            'externalId' => $externalId,
            'active' => true,
        ], fn ($value) => $value !== null));
    }

    private function patchUser(string $id, array $operations): TestResponse
    {
        return $this->scim('PATCH', '/Users/'.$id, $this->patchBody($operations));
    }

    /** @param list<array<string, mixed>> $operations */
    private function patchBody(array $operations): array
    {
        return [
            'schemas' => ['urn:ietf:params:scim:api:messages:2.0:PatchOp'],
            'Operations' => $operations,
        ];
    }

    /** @param array<string, string> $map */
    private function connectionWithMap(array $map): void
    {
        $connection = new SsoConnection(['group_role_map' => $map, 'default_role' => 'viewer']);
        $connection->organization_id = $this->org->id;
        $connection->save();
    }

    private function source(User $user): ?string
    {
        return $this->org->users()->where('users.id', $user->id)->first()?->pivot?->provision_source;
    }
}
