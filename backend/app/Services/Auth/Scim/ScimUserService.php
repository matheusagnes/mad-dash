<?php

namespace App\Services\Auth\Scim;

use App\Models\Organization;
use App\Models\ScimGroup;
use App\Models\SsoConnection;
use App\Models\User;
use App\Services\Auth\Deprovisioner;
use App\Services\Auth\Provisioner;
use App\Services\Auth\ProvisioningException;
use App\Services\Auth\RoleMapper;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * `/scim/v2/Users` — the directory's view of who works here.
 *
 * A SCIM "User" is a MEMBERSHIP, not an account. The same person can hold
 * accounts in two organizations of one install; each directory sees only its
 * own, and `active` means "still a member here", not "still exists". That is
 * what makes deprovisioning safe to run: it can never reach across a tenant
 * boundary, and it can never delete a human record that another workspace
 * still depends on.
 *
 * ROLES ARE READ-ONLY over this API. A directory can put someone in a group;
 * RoleMapper turns groups into a role. There is deliberately no writable
 * `roles` attribute, because a provisioning connector with a bearer token
 * would otherwise be one PATCH away from making any account an admin.
 */
class ScimUserService
{
    /** SCIM attribute → SQL column, for filtering. `active` is handled separately. */
    private const FILTERABLE = [
        'userName' => 'users.email',
        'emails.value' => 'users.email',
        'externalId' => 'organization_user.external_id',
        'displayName' => 'users.name',
        'id' => 'users.ulid',
        'active' => 'active',
    ];

    public function __construct(
        private readonly Provisioner $provisioner,
        private readonly Deprovisioner $deprovisioner,
        private readonly RoleMapper $roles,
    ) {}

    /**
     * @return array{resources: list<array<string, mixed>>, total: int}
     *
     * @throws ScimException
     */
    public function list(Organization $organization, ?string $filter, ScimPagination $page): array
    {
        $query = $this->members($organization);

        if ($filter !== null && trim($filter) !== '') {
            $parsed = ScimFilter::parse($filter, self::FILTERABLE);

            if ($parsed->attribute === 'active') {
                $wantActive = in_array(Str::lower((string) $parsed->value), ['true', '1'], true);
                // `ne` inverts the question — the spec allows both spellings
                // of "show me the leavers".
                $wantActive = $parsed->operator === 'ne' ? ! $wantActive : $wantActive;

                $wantActive
                    ? $query->wherePivotNull('deactivated_at')
                    : $query->wherePivotNotNull('deactivated_at');
            } else {
                $parsed->apply($query, self::FILTERABLE[$parsed->attribute]);
            }
        }

        $total = (clone $query)->count();

        if ($page->count === 0) {
            return ['resources' => [], 'total' => $total];
        }

        $users = $query->orderBy('users.id')
            ->skip($page->offset())
            ->take($page->count)
            ->get();

        return [
            'resources' => $users->map(fn (User $user) => $this->toResource($organization, $user))->all(),
            'total' => $total,
        ];
    }

    /** @throws ScimException */
    public function findOrFail(Organization $organization, string $id): User
    {
        $user = $this->members($organization)->where('users.ulid', Str::lower($id))->first();

        if ($user === null) {
            throw ScimException::notFound('No such user in this organization.');
        }

        return $user;
    }

    /**
     * POST /Users.
     *
     * @param  array<string, mixed>  $payload
     *
     * @throws ScimException
     */
    public function create(Organization $organization, array $payload): User
    {
        $email = $this->emailFrom($payload);
        $existing = $this->members($organization)->whereRaw('LOWER(users.email) = ?', [$email])->first();

        if ($existing !== null) {
            throw ScimException::uniqueness('A user with that userName already belongs to this organization.');
        }

        $connection = SsoConnection::forOrganization($organization->id);
        $externalId = $this->stringOrNull($payload['externalId'] ?? null);

        $user = $this->provisioner->provision(
            organization: $organization,
            email: $email,
            name: $this->nameFrom($payload, $email),
            role: $this->roles->roleFor($connection, []),
            source: 'scim',
            externalId: $externalId,
        );

        // A directory that creates a user already flagged inactive means it —
        // usually a staged onboarding. Honour it rather than granting access
        // and taking it away a second later.
        if (array_key_exists('active', $payload) && $this->boolean($payload['active']) === false) {
            $this->setActive($organization, $user, false);
        }

        return $user->fresh();
    }

    /**
     * PUT /Users/{id} — a full replace.
     *
     * @param  array<string, mixed>  $payload
     *
     * @throws ScimException
     */
    public function replace(Organization $organization, User $user, array $payload): User
    {
        $email = $this->emailFrom($payload);

        DB::transaction(function () use ($organization, $user, $payload, $email): void {
            $this->rename($organization, $user, $email);

            $name = $this->nameFrom($payload, $email);

            if ($name !== '' && $name !== $user->name) {
                $user->forceFill(['name' => Str::limit($name, 255, '')])->save();
            }

            if (array_key_exists('externalId', $payload)) {
                $organization->users()->updateExistingPivot($user->id, [
                    'external_id' => $this->stringOrNull($payload['externalId']),
                ]);
            }

            // A PUT with no `active` means "active" — it is a full replace,
            // and the attribute's default is true.
            $this->setActive($organization, $user, ! array_key_exists('active', $payload) || $this->boolean($payload['active']));
        });

        return $user->fresh();
    }

    /**
     * PATCH /Users/{id}.
     *
     * @param  list<ScimPatch>  $operations
     *
     * @throws ScimException
     */
    public function patch(Organization $organization, User $user, array $operations): User
    {
        DB::transaction(function () use ($organization, $user, $operations): void {
            foreach ($operations as $operation) {
                $this->applyOperation($organization, $user, $operation);
            }
        });

        return $user->fresh();
    }

    /**
     * DELETE /Users/{id}.
     *
     * SOFT by design, and the one place this implementation knowingly departs
     * from a literal reading of RFC 7644 §3.6 (which lets a server return 404
     * afterwards). Here the membership stays readable with `active: false`,
     * because:
     *   - the person's dashboards, models and collections belong to the
     *     organization and must keep a valid `created_by`;
     *   - an HR mistake is then one PATCH away from being undone, instead of
     *     a re-onboarding that loses every ownership record;
     *   - the directory gets what it actually asked for either way — the
     *     access is gone, immediately.
     * Documented in docs/sso-saml-scim.md under "supported vs skipped".
     *
     * @throws ScimException
     */
    public function delete(Organization $organization, User $user): void
    {
        $this->setActive($organization, $user, false);
    }

    // ---- representation ----------------------------------------------------

    /**
     * @return array<string, mixed>
     */
    public function toResource(Organization $organization, User $user): array
    {
        $membership = $organization->users()->where('users.id', $user->id)->first();
        $pivot = $membership?->pivot;
        $active = $pivot !== null && $pivot->deactivated_at === null;

        $groups = ScimGroup::query()
            ->withoutGlobalScopes()
            ->where('organization_id', $organization->id)
            ->whereHas('members', fn ($q) => $q->where('users.id', $user->id))
            ->orderBy('display_name')
            ->get();

        [$given, $family] = $this->splitName((string) $user->name);

        $resource = [
            'schemas' => [ScimSchemas::USER],
            'id' => $user->ulid,
            'externalId' => $pivot?->external_id,
            'userName' => $user->email,
            'name' => [
                'formatted' => $user->name,
                'givenName' => $given,
                'familyName' => $family,
            ],
            'displayName' => $user->name,
            'emails' => [['value' => $user->email, 'type' => 'work', 'primary' => true]],
            'active' => $active,
            'groups' => $groups->map(fn (ScimGroup $group) => [
                'value' => $group->ulid,
                'display' => $group->display_name,
                '$ref' => SsoConnection::scimBaseUrl().'/Groups/'.$group->ulid,
                'type' => 'direct',
            ])->all(),
            // Read-only: derived from the groups above by RoleMapper.
            'roles' => [[
                'value' => (string) ($pivot->role ?? 'viewer'),
                'primary' => true,
                'type' => 'organization',
            ]],
        ];

        $created = $pivot?->created_at ?? $user->created_at;
        $modified = $this->latest($pivot?->updated_at, $user->updated_at);

        $resource['meta'] = [
            'resourceType' => 'User',
            'created' => $created instanceof Carbon ? $created->toIso8601ZuluString() : null,
            'lastModified' => $modified instanceof Carbon ? $modified->toIso8601ZuluString() : null,
            'location' => SsoConnection::scimBaseUrl().'/Users/'.$user->ulid,
            'version' => self::version($resource),
        ];

        return $resource;
    }

    /**
     * A WEAK ETag over the resource's own content, with `meta` excluded so the
     * version does not depend on itself. Weak because two representations of
     * the same state are semantically equal even if the JSON differs.
     *
     * @param  array<string, mixed>  $resource
     */
    public static function version(array $resource): string
    {
        unset($resource['meta']);

        return 'W/"'.substr(hash('sha256', (string) json_encode($resource)), 0, 32).'"';
    }

    // ---- internals ---------------------------------------------------------

    /** Every membership of this organization — deactivated ones included. */
    private function members(Organization $organization): BelongsToMany
    {
        return $organization->users();
    }

    /** @throws ScimException */
    private function applyOperation(Organization $organization, User $user, ScimPatch $operation): void
    {
        if ($operation->pathIs('active')) {
            if ($operation->op === 'remove') {
                throw ScimException::invalidValue('`active` cannot be removed.');
            }

            $this->setActive($organization, $user, $operation->booleanValue());

            return;
        }

        if ($operation->pathIs('userName') || $operation->pathIs('emails.value')) {
            $this->rename($organization, $user, $this->assertEmail((string) $operation->value));

            return;
        }

        if ($operation->pathIs('externalId')) {
            $organization->users()->updateExistingPivot($user->id, [
                'external_id' => $operation->op === 'remove' ? null : $this->stringOrNull($operation->value),
            ]);

            return;
        }

        if ($operation->pathIs('displayName') || $operation->pathIs('name.formatted')) {
            $user->forceFill(['name' => Str::limit(trim((string) $operation->value), 255, '')])->save();

            return;
        }

        if ($operation->pathIs('name.givenName') || $operation->pathIs('name.familyName')) {
            [$given, $family] = $this->splitName((string) $user->name);
            $value = trim((string) $operation->value);

            $name = $operation->pathIs('name.givenName')
                ? trim($value.' '.$family)
                : trim($given.' '.$value);

            $user->forceFill(['name' => Str::limit($name, 255, '')])->save();

            return;
        }

        if ($operation->pathIs('name')) {
            $map = is_array($operation->value) ? $operation->value : [];
            $name = $this->nameFrom(['name' => $map], (string) $user->email);

            if ($name !== '') {
                $user->forceFill(['name' => Str::limit($name, 255, '')])->save();
            }

            return;
        }

        // `roles` is readOnly in the schema we publish — refusing it loudly is
        // what turns "the directory tried to grant itself admin" into a
        // visible sync error instead of a silent no-op.
        if ($operation->pathIs('roles')) {
            throw ScimException::mutability('`roles` is read-only — it is derived from group membership.');
        }

        // Attributes we simply do not store (locale, timezone, title, …) are
        // accepted and ignored: an IdP sends its whole profile, and refusing
        // the write would fail the entire sync over a field nobody asked for.
        if ($this->isIgnorable((string) $operation->path)) {
            return;
        }

        throw ScimException::invalidSyntax('Unsupported patch path "'.$operation->path.'".');
    }

    /** @throws ScimException */
    private function setActive(Organization $organization, User $user, bool $active): void
    {
        try {
            $active
                ? $this->deprovisioner->reactivate($organization, $user)
                : $this->deprovisioner->deactivate($organization, $user);
        } catch (ProvisioningException $e) {
            throw ScimException::mutability($e->getMessage());
        }
    }

    /** @throws ScimException */
    private function rename(Organization $organization, User $user, string $email): void
    {
        if (Str::lower((string) $user->email) === $email) {
            return;
        }

        if (Provisioner::findByEmail($email) !== null) {
            throw ScimException::uniqueness('Another account already uses that userName.');
        }

        $user->forceFill(['email' => $email])->save();
        // Keep the membership pointing at the same directory identity.
        $organization->users()->updateExistingPivot($user->id, ['provision_source' => 'scim']);
    }

    /**
     * @param  array<string, mixed>  $payload
     *
     * @throws ScimException
     */
    private function emailFrom(array $payload): string
    {
        $candidates = [];

        if (isset($payload['userName'])) {
            $candidates[] = (string) $payload['userName'];
        }

        foreach ((array) ($payload['emails'] ?? []) as $entry) {
            if (! is_array($entry) || ! isset($entry['value'])) {
                continue;
            }

            // A primary address jumps the queue; anything else is a fallback.
            if (($entry['primary'] ?? false) === true) {
                array_unshift($candidates, (string) $entry['value']);
            } else {
                $candidates[] = (string) $entry['value'];
            }
        }

        foreach ($candidates as $candidate) {
            $email = Str::lower(trim($candidate));

            if ($email !== '' && filter_var($email, FILTER_VALIDATE_EMAIL) !== false) {
                return $email;
            }
        }

        throw ScimException::invalidValue('`userName` must be an email address, or `emails` must carry one.');
    }

    /** @throws ScimException */
    private function assertEmail(string $value): string
    {
        $email = Str::lower(trim($value));

        if ($email === '' || filter_var($email, FILTER_VALIDATE_EMAIL) === false) {
            throw ScimException::invalidValue('`userName` must be an email address.');
        }

        return $email;
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    private function nameFrom(array $payload, string $email): string
    {
        $name = $payload['name'] ?? [];

        if (is_array($name)) {
            $formatted = trim((string) ($name['formatted'] ?? ''));

            if ($formatted !== '') {
                return $formatted;
            }

            $parts = array_filter([
                trim((string) ($name['givenName'] ?? '')),
                trim((string) ($name['familyName'] ?? '')),
            ]);

            if ($parts !== []) {
                return implode(' ', $parts);
            }
        }

        $display = trim((string) ($payload['displayName'] ?? ''));

        return $display !== '' ? $display : Str::before($email, '@');
    }

    /** @return array{0: string, 1: string} */
    private function splitName(string $name): array
    {
        $name = trim($name);

        if ($name === '' || ! str_contains($name, ' ')) {
            return [$name, ''];
        }

        return [Str::before($name, ' '), trim(Str::after($name, ' '))];
    }

    private function boolean(mixed $value): bool
    {
        if (is_bool($value)) {
            return $value;
        }

        return is_string($value) && in_array(Str::lower(trim($value)), ['true', '1'], true);
    }

    private function stringOrNull(mixed $value): ?string
    {
        $value = trim((string) (is_scalar($value) ? $value : ''));

        return $value === '' ? null : $value;
    }

    private function latest(mixed $a, mixed $b): ?Carbon
    {
        $a = $a instanceof Carbon ? $a : null;
        $b = $b instanceof Carbon ? $b : null;

        if ($a === null) {
            return $b;
        }

        if ($b === null) {
            return $a;
        }

        return $a->gt($b) ? $a : $b;
    }

    /** Profile attributes an IdP sends that mad-dash simply has nowhere to put. */
    private function isIgnorable(string $path): bool
    {
        return in_array(Str::lower($path), [
            'locale', 'timezone', 'title', 'usertype', 'preferredlanguage', 'nickname',
            'profileurl', 'phonenumbers', 'addresses', 'photos', 'entitlements', 'ims', 'x509certificates',
        ], true);
    }
}
