<?php

namespace App\Services\Auth;

use App\Models\Organization;
use App\Models\User;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * Creates and updates the accounts an identity provider tells us about.
 *
 * ONE PATH FOR TWO CHANNELS — SAML just-in-time provisioning and SCIM both
 * land here, so a person who first arrives through a login and a person the
 * directory pushed ahead of time end up with exactly the same row, the same
 * membership shape and the same `provision_source`.
 *
 * WHAT IT WILL NOT DO
 *  - It never gives an SSO account a usable password. The column is filled
 *    with CSPRNG noise nobody (this process included) ever learns, so
 *    `/auth/login` cannot be used against a federated identity.
 *  - It never rewrites the profile of an account that already exists locally
 *    beyond what the directory legitimately owns (name), and it never touches
 *    a role — that is RoleMapper's decision, with its own precedence rules.
 *  - It never re-uses an address case-sensitively: addresses are compared
 *    lower-cased, because `Ana@acme.com` and `ana@acme.com` are one person and
 *    two accounts would be two sets of permissions.
 */
class Provisioner
{
    public function __construct(private readonly RoleMapper $roles) {}

    /**
     * Find-or-create the user and make sure they hold a LIVE membership of
     * this organization with the given source.
     *
     * @param  string  $source  'saml' | 'scim'
     */
    public function provision(
        Organization $organization,
        string $email,
        string $name,
        string $role,
        string $source,
        ?string $externalId = null,
        ?string $locale = null,
    ): User {
        $email = Str::lower(trim($email));

        return DB::transaction(function () use ($organization, $email, $name, $role, $source, $externalId, $locale): User {
            $user = self::findByEmail($email);

            if ($user === null) {
                $user = User::create([
                    'name' => Str::limit($name, 255, ''),
                    'email' => $email,
                    // Federated identity: the column has to be non-null, and
                    // nothing may ever be able to authenticate with it.
                    'password' => Str::random(64),
                    'locale' => $locale ?? 'en',
                ]);
            } elseif ($name !== '' && $user->name !== $name) {
                // The directory owns the display name; everything else about
                // the profile stays the person's own.
                $user->forceFill(['name' => Str::limit($name, 255, '')])->save();
            }

            // Re-provisioning is how a re-hire comes back: the account wakes up
            // rather than a second one being created next to the first.
            if ($user->deactivated_at !== null) {
                $user->forceFill(['deactivated_at' => null])->save();
            }

            $existing = $organization->users()->where('users.id', $user->id)->first();

            if ($existing === null) {
                $organization->users()->attach($user->id, [
                    'role' => $role,
                    'joined_at' => now(),
                    'provision_source' => $source,
                    'external_id' => $externalId,
                ]);
            } else {
                $attributes = [
                    'deactivated_at' => null,
                    // A membership a human created stays `local`; the
                    // directory does not get to claim it and start managing
                    // its role (see RoleMapper rule 3).
                    'provision_source' => $existing->pivot->provision_source === 'local' && $existing->pivot->deactivated_at === null
                        ? 'local'
                        : $source,
                ];

                if ($externalId !== null) {
                    $attributes['external_id'] = $externalId;
                }

                $organization->users()->updateExistingPivot($user->id, $attributes);
            }

            $this->roles->apply($organization, $user, $role, $source);

            if ($user->current_organization_id === null) {
                $user->forceFill(['current_organization_id' => $organization->id])->save();
            }

            return $user->fresh();
        });
    }

    /** Case-insensitive address lookup — the only way a user is ever resolved from an IdP. */
    public static function findByEmail(string $email): ?User
    {
        return User::query()
            ->whereRaw('LOWER(email) = ?', [Str::lower(trim($email))])
            ->first();
    }
}
