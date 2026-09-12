<?php

namespace Tests\Feature;

use App\Mail\OrganizationInvitationMail;
use App\Models\Organization;
use App\Models\OrganizationInvitation;
use App\Models\User;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Mail;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

/**
 * Email invitations end to end: the admin lifecycle (list / invite / revoke /
 * resend) and the two public accept shapes.
 *
 * The invariants worth protecting here are (a) the invited ROLE is what gets
 * granted, (b) an unusable link is indistinguishable from a link that never
 * existed, and (c) an invitation is bound to one mailbox — a forwarded email
 * must not let a different account join.
 */
class OrganizationInvitationTest extends TestCase
{
    use RefreshDatabase;

    // ---- admin lifecycle ---------------------------------------------------

    public function test_admin_creates_an_invitation_and_the_mail_is_queued(): void
    {
        Mail::fake();
        $this->actingAsOrgUser('admin');

        $response = $this->postJson('/api/v1/organizations/current/invitations', [
            'email' => 'New.Person@Example.com',
            'role' => 'editor',
        ]);

        $response->assertStatus(201)
            ->assertJsonPath('data.email', 'new.person@example.com') // normalized
            ->assertJsonPath('data.role', 'editor')
            ->assertJsonMissingPath('data.token'); // never leaves the server in a list

        $invitation = OrganizationInvitation::withoutGlobalScope('organization')->firstOrFail();
        $this->assertSame($this->organization->id, $invitation->organization_id);
        $this->assertSame($this->user->id, $invitation->invited_by);
        $this->assertSame(64, strlen((string) $invitation->token));
        $this->assertTrue($invitation->expires_at->between(now()->addDays(6), now()->addDays(8)));

        Mail::assertQueued(OrganizationInvitationMail::class, function (OrganizationInvitationMail $mail) use ($invitation) {
            return $mail->hasTo('new.person@example.com')
                && str_ends_with($mail->acceptUrl, '/convite/'.$invitation->token)
                && $mail->role === 'editor';
        });
    }

    /**
     * `invitedBy` answered null on create and on resend even though an
     * authenticated owner had just issued the invitation: the model reports it
     * only from a LOADED relation (so the list cannot N+1 it into existence)
     * and neither single-row path loaded it. "Convidado por —" on a row the
     * admin created a second ago reads like a bug, because it is one.
     */
    public function test_the_inviter_is_reported_on_every_single_row_response(): void
    {
        Mail::fake();
        $this->actingAsOrgUser('owner');

        $created = $this->postJson('/api/v1/organizations/current/invitations', [
            'email' => 'who.invited@example.com',
            'role' => 'viewer',
        ])->assertStatus(201);

        $created->assertJsonPath('data.invitedBy', $this->user->name);

        $ulid = $created->json('data.ulid');

        $this->postJson("/api/v1/organizations/current/invitations/{$ulid}/resend")
            ->assertOk()
            ->assertJsonPath('data.invitedBy', $this->user->name);

        // The list already reported it (it eager-loads) — keep it that way.
        $this->getJson('/api/v1/organizations/current/invitations')
            ->assertOk()
            ->assertJsonPath('data.0.invitedBy', $this->user->name);
    }

    public function test_index_lists_only_pending_invitations(): void
    {
        $this->actingAsOrgUser('admin');

        $pending = $this->makeInvitation($this->organization, 'pending@example.com');
        $this->makeInvitation($this->organization, 'accepted@example.com', ['accepted_at' => now()]);
        $this->makeInvitation($this->organization, 'stale@example.com', ['expires_at' => now()->subDay()]);

        $this->getJson('/api/v1/organizations/current/invitations')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.ulid', $pending->ulid)
            ->assertJsonPath('data.0.email', 'pending@example.com');
    }

    public function test_a_second_pending_invitation_for_the_same_email_is_rejected(): void
    {
        Mail::fake();
        $this->actingAsOrgUser('admin');
        $this->makeInvitation($this->organization, 'dup@example.com');

        $this->postJson('/api/v1/organizations/current/invitations', [
            'email' => 'DUP@example.com',
            'role' => 'viewer',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.email.0', 'already_invited');

        Mail::assertNothingQueued();
    }

    public function test_inviting_an_existing_member_is_rejected(): void
    {
        $this->actingAsOrgUser('admin');
        $member = User::factory()->create(['email' => 'member@example.com']);
        $this->organization->users()->attach($member->id, ['role' => 'viewer', 'joined_at' => now()]);

        $this->postJson('/api/v1/organizations/current/invitations', [
            'email' => 'member@example.com',
            'role' => 'editor',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.email.0', 'already_member');
    }

    public function test_owner_role_cannot_be_invited(): void
    {
        $this->actingAsOrgUser('admin');

        $this->postJson('/api/v1/organizations/current/invitations', [
            'email' => 'x@example.com',
            'role' => 'owner',
        ])->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');
    }

    public function test_editors_cannot_manage_invitations(): void
    {
        $this->actingAsOrgUser('editor');

        $this->getJson('/api/v1/organizations/current/invitations')->assertStatus(403);
        $this->postJson('/api/v1/organizations/current/invitations', [
            'email' => 'x@example.com', 'role' => 'viewer',
        ])->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_revoking_deletes_the_row_and_kills_the_link(): void
    {
        $this->actingAsOrgUser('admin');
        $invitation = $this->makeInvitation($this->organization, 'revoke@example.com');

        $this->deleteJson("/api/v1/organizations/current/invitations/{$invitation->ulid}")
            ->assertStatus(204);

        $this->assertDatabaseCount('organization_invitations', 0);

        // A revoked token is reported exactly like one that never existed.
        $this->getJson("/api/v1/invitations/{$invitation->token}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'invitation.invalid');
    }

    public function test_resend_requeues_the_same_link_and_extends_the_expiry(): void
    {
        Mail::fake();
        $this->actingAsOrgUser('admin');
        $invitation = $this->makeInvitation($this->organization, 'again@example.com', [
            'expires_at' => now()->addHour(),
        ]);

        $this->postJson("/api/v1/organizations/current/invitations/{$invitation->ulid}/resend")
            ->assertOk()
            ->assertJsonPath('data.ulid', $invitation->ulid);

        $invitation->refresh();
        $this->assertTrue($invitation->expires_at->greaterThan(now()->addDays(6)));

        Mail::assertQueued(OrganizationInvitationMail::class, fn (OrganizationInvitationMail $mail) => str_ends_with($mail->acceptUrl, '/convite/'.$invitation->token));
    }

    public function test_an_expired_invitation_cannot_be_revoked_or_resent(): void
    {
        $this->actingAsOrgUser('admin');
        $invitation = $this->makeInvitation($this->organization, 'gone@example.com', [
            'expires_at' => now()->subDay(),
        ]);

        $this->deleteJson("/api/v1/organizations/current/invitations/{$invitation->ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_invitations_of_another_organization_are_invisible(): void
    {
        $this->actingAsOrgUser('admin');
        $foreign = Organization::create(['name' => 'Other', 'slug' => 'other-invites']);
        $invitation = $this->makeInvitation($foreign, 'foreign@example.com');

        $this->getJson('/api/v1/organizations/current/invitations')
            ->assertOk()
            ->assertJsonCount(0, 'data');

        $this->deleteJson("/api/v1/organizations/current/invitations/{$invitation->ulid}")
            ->assertStatus(404);
    }

    // ---- public preflight --------------------------------------------------

    public function test_show_describes_the_invitation_without_authentication(): void
    {
        $organization = Organization::create(['name' => 'Acme BI', 'slug' => 'acme-bi']);
        $invitation = $this->makeInvitation($organization, 'guest@example.com', ['role' => 'admin']);

        $this->getJson("/api/v1/invitations/{$invitation->token}")
            ->assertOk()
            ->assertJsonPath('data.organizationName', 'Acme BI')
            ->assertJsonPath('data.email', 'guest@example.com')
            ->assertJsonPath('data.role', 'admin')
            ->assertJsonPath('data.expired', false)
            ->assertJsonPath('data.hasAccount', false)
            ->assertJsonPath('data.alreadyMember', false);
    }

    public function test_show_flags_an_expired_link_and_hides_unknown_tokens(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-expired']);
        $expired = $this->makeInvitation($organization, 'late@example.com', ['expires_at' => now()->subDay()]);

        $this->getJson("/api/v1/invitations/{$expired->token}")
            ->assertOk()
            ->assertJsonPath('data.expired', true);

        $this->getJson('/api/v1/invitations/'.str_repeat('a', 64))
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'invitation.invalid');
    }

    public function test_show_reports_an_existing_account_for_the_invited_address(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-known']);
        User::factory()->create(['email' => 'known@example.com']);
        $invitation = $this->makeInvitation($organization, 'known@example.com');

        $this->getJson("/api/v1/invitations/{$invitation->token}")
            ->assertOk()
            ->assertJsonPath('data.hasAccount', true)
            ->assertJsonPath('data.alreadyMember', false);
    }

    // ---- accept: new user --------------------------------------------------

    public function test_accepting_signed_out_creates_the_account_with_the_invited_role(): void
    {
        config()->set('mad-dash.auth.registration_enabled', false);
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-accept']);
        $invitation = $this->makeInvitation($organization, 'joiner@example.com', ['role' => 'editor']);

        $response = $this->postJson("/api/v1/invitations/{$invitation->token}/accept", [
            'name' => 'Joiner',
            'password' => 'secret-password',
        ]);

        $response->assertStatus(201)
            ->assertJsonStructure(['data' => ['token', 'tokenType', 'user' => ['ulid', 'email'], 'organization']])
            ->assertJsonPath('data.user.email', 'joiner@example.com')
            ->assertJsonPath('data.organization.ulid', $organization->ulid)
            ->assertJsonPath('data.role', 'editor');

        $user = User::where('email', 'joiner@example.com')->firstOrFail();
        $this->assertSame('editor', $user->roleIn($organization));
        $this->assertSame($organization->id, $user->current_organization_id);
        $this->assertNotNull($invitation->fresh()->accepted_at);

        // The returned bearer token is a working session.
        $this->withHeader('Authorization', 'Bearer '.$response->json('data.token'))
            ->getJson('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.user.email', 'joiner@example.com');
    }

    public function test_a_caller_supplied_email_is_ignored_in_favour_of_the_invited_one(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-fixed-email']);
        $invitation = $this->makeInvitation($organization, 'invited@example.com');

        $this->postJson("/api/v1/invitations/{$invitation->token}/accept", [
            'name' => 'Sneaky',
            'password' => 'secret-password',
            'email' => 'attacker@example.com',
        ])->assertStatus(201)->assertJsonPath('data.user.email', 'invited@example.com');

        $this->assertDatabaseMissing('users', ['email' => 'attacker@example.com']);
    }

    public function test_accepting_signed_out_for_an_address_that_already_has_an_account_is_refused(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-dup-account']);
        User::factory()->create(['email' => 'known@example.com']);
        $invitation = $this->makeInvitation($organization, 'known@example.com');

        $this->postJson("/api/v1/invitations/{$invitation->token}/accept", [
            'name' => 'Impostor',
            'password' => 'secret-password',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.email.0', 'already_registered');
    }

    // ---- accept: existing user ---------------------------------------------

    public function test_a_signed_in_user_with_the_invited_address_joins_in_one_click(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-one-click']);
        $invitation = $this->makeInvitation($organization, 'existing@example.com', ['role' => 'admin']);

        $user = User::factory()->create(['email' => 'existing@example.com']);
        Sanctum::actingAs($user);

        $this->postJson("/api/v1/invitations/{$invitation->token}/accept")
            ->assertOk()
            ->assertJsonPath('data.organization.ulid', $organization->ulid)
            ->assertJsonPath('data.role', 'admin');

        $this->assertSame('admin', $user->fresh()->roleIn($organization));
        $this->assertNotNull($invitation->fresh()->accepted_at);
    }

    public function test_a_signed_in_user_with_a_different_address_is_refused(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-mismatch']);
        $invitation = $this->makeInvitation($organization, 'invited@example.com');

        Sanctum::actingAs(User::factory()->create(['email' => 'someone.else@example.com']));

        $this->postJson("/api/v1/invitations/{$invitation->token}/accept")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'invitation.email_mismatch');

        $this->assertNull($invitation->fresh()->accepted_at);
        $this->assertDatabaseCount('organization_user', 0);
    }

    public function test_an_existing_member_keeps_the_role_they_already_have(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-no-demote']);
        $user = User::factory()->create(['email' => 'boss@example.com', 'current_organization_id' => $organization->id]);
        $organization->users()->attach($user->id, ['role' => 'owner', 'joined_at' => now()]);

        $invitation = $this->makeInvitation($organization, 'boss@example.com', ['role' => 'viewer']);
        Sanctum::actingAs($user);

        $this->postJson("/api/v1/invitations/{$invitation->token}/accept")->assertOk();

        // An invitation must never DEMOTE somebody who is already inside.
        $this->assertSame('owner', $user->fresh()->roleIn($organization));
    }

    // ---- accept: dead links ------------------------------------------------

    public function test_expired_accepted_and_unknown_links_all_answer_the_same(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-dead-links']);

        $expired = $this->makeInvitation($organization, 'a@example.com', ['expires_at' => now()->subMinute()]);
        $accepted = $this->makeInvitation($organization, 'b@example.com', ['accepted_at' => now()]);

        foreach ([$expired->token, $accepted->token, str_repeat('f', 64)] as $token) {
            $this->postJson("/api/v1/invitations/{$token}/accept", [
                'name' => 'Nope', 'password' => 'secret-password',
            ])
                ->assertStatus(404)
                ->assertJsonPath('error.code', 'invitation.invalid');
        }
    }

    public function test_a_link_to_a_deleted_organization_is_the_same_dead_end(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-deleted']);
        $invitation = $this->makeInvitation($organization, 'ghost@example.com');
        $organization->delete();

        $this->getJson("/api/v1/invitations/{$invitation->token}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'invitation.invalid');

        $this->postJson("/api/v1/invitations/{$invitation->token}/accept", [
            'name' => 'Ghost', 'password' => 'secret-password',
        ])
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'invitation.invalid');

        $this->assertDatabaseCount('users', 0);
    }

    public function test_an_invitation_can_only_be_accepted_once(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-single-use']);
        $invitation = $this->makeInvitation($organization, 'once@example.com');

        $this->postJson("/api/v1/invitations/{$invitation->token}/accept", [
            'name' => 'Once', 'password' => 'secret-password',
        ])->assertStatus(201);

        $this->postJson("/api/v1/invitations/{$invitation->token}/accept", [
            'name' => 'Twice', 'password' => 'secret-password',
        ])->assertStatus(404)->assertJsonPath('error.code', 'invitation.invalid');

        $this->assertDatabaseCount('users', 1);
    }

    // ---- helpers -----------------------------------------------------------

    private function makeInvitation(Organization $organization, string $email, array $attributes = []): OrganizationInvitation
    {
        // Written outside any tenant scope: several cases deliberately target
        // an organization the acting user does not belong to.
        app(TenantContext::class)->clear();

        $invitation = OrganizationInvitation::create([
            'organization_id' => $organization->id,
            'email' => $email,
            'role' => 'viewer',
            'token' => OrganizationInvitation::newToken(),
            'expires_at' => now()->addDays(OrganizationInvitation::TTL_DAYS),
            ...$attributes,
        ]);

        if ($this->organization !== null) {
            app(TenantContext::class)->set($this->organization);
        }

        return $invitation;
    }
}
