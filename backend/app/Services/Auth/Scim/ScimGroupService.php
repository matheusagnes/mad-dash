<?php

namespace App\Services\Auth\Scim;

use App\Models\Organization;
use App\Models\ScimGroup;
use App\Models\SsoConnection;
use App\Models\User;
use App\Services\Auth\RoleMapper;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Carbon;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * `/scim/v2/Groups` — the directory groups the role mapping keys on.
 *
 * WHY GROUPS EXIST HERE AT ALL: they are how an organization above a couple
 * of hundred seats expresses "these people are analysts and those are
 * viewers" without an admin re-typing it in two systems. Every write to a
 * group therefore RE-DERIVES the role of everyone it touched — the member
 * added, the member removed, and every member of a group that was deleted —
 * so a role never drifts from the directory that is supposed to own it.
 *
 * The re-derivation runs through RoleMapper, which means all three of its
 * rules still hold: no group can confer `owner`, a hand-granted `local`
 * membership is never overwritten, and a person in two mapped groups gets the
 * higher role deterministically.
 */
class ScimGroupService
{
    /** SCIM attribute → SQL column, for filtering. */
    private const FILTERABLE = [
        'displayName' => 'scim_groups.display_name',
        'externalId' => 'scim_groups.external_id',
        'id' => 'scim_groups.ulid',
    ];

    public function __construct(private readonly RoleMapper $roles) {}

    /**
     * @return array{resources: list<array<string, mixed>>, total: int}
     *
     * @throws ScimException
     */
    public function list(Organization $organization, ?string $filter, ScimPagination $page): array
    {
        $query = $this->scoped($organization);

        if ($filter !== null && trim($filter) !== '') {
            $parsed = ScimFilter::parse($filter, self::FILTERABLE);
            $parsed->apply($query, self::FILTERABLE[$parsed->attribute]);
        }

        $total = (clone $query)->count();

        if ($page->count === 0) {
            return ['resources' => [], 'total' => $total];
        }

        $groups = $query->with('members')
            ->orderBy('scim_groups.id')
            ->skip($page->offset())
            ->take($page->count)
            ->get();

        return [
            'resources' => $groups->map(fn (ScimGroup $group) => $this->toResource($group))->all(),
            'total' => $total,
        ];
    }

    /** @throws ScimException */
    public function findOrFail(Organization $organization, string $id): ScimGroup
    {
        $group = $this->scoped($organization)->where('scim_groups.ulid', Str::lower($id))->first();

        if ($group === null) {
            throw ScimException::notFound('No such group in this organization.');
        }

        return $group;
    }

    /**
     * @param  array<string, mixed>  $payload
     *
     * @throws ScimException
     */
    public function create(Organization $organization, array $payload): ScimGroup
    {
        $displayName = trim((string) ($payload['displayName'] ?? ''));

        if ($displayName === '') {
            throw ScimException::invalidValue('`displayName` is required.');
        }

        if ($this->scoped($organization)->whereRaw('LOWER(display_name) = ?', [Str::lower($displayName)])->exists()) {
            throw ScimException::uniqueness('A group with that displayName already exists.');
        }

        return DB::transaction(function () use ($organization, $payload, $displayName): ScimGroup {
            $group = new ScimGroup([
                'display_name' => $displayName,
                'external_id' => $this->stringOrNull($payload['externalId'] ?? null),
            ]);
            $group->organization_id = $organization->id;
            $group->save();

            $this->syncMembers($organization, $group, $this->memberIds($payload));

            return $group->fresh(['members']);
        });
    }

    /**
     * PUT /Groups/{id} — displayName and the FULL member list.
     *
     * @param  array<string, mixed>  $payload
     *
     * @throws ScimException
     */
    public function replace(Organization $organization, ScimGroup $group, array $payload): ScimGroup
    {
        $displayName = trim((string) ($payload['displayName'] ?? ''));

        if ($displayName === '') {
            throw ScimException::invalidValue('`displayName` is required.');
        }

        $clash = $this->scoped($organization)
            ->whereRaw('LOWER(display_name) = ?', [Str::lower($displayName)])
            ->where('scim_groups.id', '!=', $group->id)
            ->exists();

        if ($clash) {
            throw ScimException::uniqueness('A group with that displayName already exists.');
        }

        return DB::transaction(function () use ($organization, $group, $payload, $displayName): ScimGroup {
            $group->forceFill([
                'display_name' => $displayName,
                'external_id' => $this->stringOrNull($payload['externalId'] ?? null),
            ])->save();

            $this->syncMembers($organization, $group, $this->memberIds($payload));

            return $group->fresh(['members']);
        });
    }

    /**
     * @param  list<ScimPatch>  $operations
     *
     * @throws ScimException
     */
    public function patch(Organization $organization, ScimGroup $group, array $operations): ScimGroup
    {
        DB::transaction(function () use ($organization, $group, $operations): void {
            foreach ($operations as $operation) {
                $this->applyOperation($organization, $group, $operation);
            }
        });

        return $group->fresh(['members']);
    }

    /** Deleting a group is a real delete — and it re-derives every member's role. */
    public function delete(Organization $organization, ScimGroup $group): void
    {
        DB::transaction(function () use ($organization, $group): void {
            $members = $group->members()->get();
            $group->members()->detach();
            $group->delete();

            foreach ($members as $member) {
                $this->rederive($organization, $member);
            }
        });
    }

    // ---- representation ----------------------------------------------------

    /**
     * @return array<string, mixed>
     */
    public function toResource(ScimGroup $group): array
    {
        $members = $group->relationLoaded('members') ? $group->members : $group->members()->get();

        $resource = [
            'schemas' => [ScimSchemas::GROUP],
            'id' => $group->ulid,
            'displayName' => $group->display_name,
            'externalId' => $group->external_id,
            'members' => $members->map(fn (User $user) => [
                'value' => $user->ulid,
                'display' => $user->name,
                '$ref' => SsoConnection::scimBaseUrl().'/Users/'.$user->ulid,
                'type' => 'User',
            ])->values()->all(),
        ];

        $resource['meta'] = [
            'resourceType' => 'Group',
            'created' => $group->created_at instanceof Carbon ? $group->created_at->toIso8601ZuluString() : null,
            'lastModified' => $group->updated_at instanceof Carbon ? $group->updated_at->toIso8601ZuluString() : null,
            'location' => SsoConnection::scimBaseUrl().'/Groups/'.$group->ulid,
            'version' => ScimUserService::version($resource),
        ];

        return $resource;
    }

    // ---- internals ---------------------------------------------------------

    private function scoped(Organization $organization): Builder
    {
        return ScimGroup::query()->withoutGlobalScopes()->where('organization_id', $organization->id);
    }

    /** @throws ScimException */
    private function applyOperation(Organization $organization, ScimGroup $group, ScimPatch $operation): void
    {
        if ($operation->pathIs('displayName')) {
            $group->forceFill(['display_name' => trim((string) $operation->value)])->save();

            return;
        }

        if ($operation->pathIs('externalId')) {
            $group->forceFill(['external_id' => $this->stringOrNull($operation->value)])->save();

            return;
        }

        if (! $operation->pathIs('members')) {
            throw ScimException::invalidSyntax('Unsupported patch path "'.$operation->path.'".');
        }

        // `remove` with a value path — `members[value eq "…"]` — is how every
        // major IdP removes one person from a group.
        if ($operation->op === 'remove' && $operation->valueFilter !== null) {
            $this->detach($organization, $group, [$operation->valueFilter]);

            return;
        }

        $ids = $this->memberIds(['members' => $operation->value]);

        match ($operation->op) {
            // `replace` on members is a full swap, per RFC 7644 §3.5.2.3.
            'replace' => $this->syncMembers($organization, $group, $ids),
            'add' => $this->attach($organization, $group, $ids),
            // `remove` with no value path and no value clears the group.
            'remove' => $ids === []
                ? $this->syncMembers($organization, $group, [])
                : $this->detach($organization, $group, $ids),
            default => throw ScimException::invalidSyntax('Unsupported operation on members.'),
        };
    }

    /**
     * @param  list<string>  $memberUlids
     *
     * @throws ScimException
     */
    private function syncMembers(Organization $organization, ScimGroup $group, array $memberUlids): void
    {
        $before = $group->members()->pluck('users.id')->all();
        $users = $this->resolveMembers($organization, $memberUlids);

        $group->members()->sync($users->pluck('id')->all());

        $this->rederiveAll($organization, array_unique([...$before, ...$users->pluck('id')->all()]));
    }

    /**
     * @param  list<string>  $memberUlids
     *
     * @throws ScimException
     */
    private function attach(Organization $organization, ScimGroup $group, array $memberUlids): void
    {
        $users = $this->resolveMembers($organization, $memberUlids);

        $group->members()->syncWithoutDetaching($users->pluck('id')->all());

        $this->rederiveAll($organization, $users->pluck('id')->all());
    }

    /**
     * @param  list<string>  $memberUlids
     *
     * @throws ScimException
     */
    private function detach(Organization $organization, ScimGroup $group, array $memberUlids): void
    {
        $users = $this->resolveMembers($organization, $memberUlids);

        $group->members()->detach($users->pluck('id')->all());

        $this->rederiveAll($organization, $users->pluck('id')->all());
    }

    /**
     * @param  array<string, mixed>  $payload
     * @return list<string>
     */
    private function memberIds(array $payload): array
    {
        $members = $payload['members'] ?? [];

        if (! is_array($members)) {
            return [];
        }

        $out = [];

        foreach ($members as $member) {
            $value = is_array($member) ? ($member['value'] ?? null) : $member;
            $value = trim((string) (is_scalar($value) ? $value : ''));

            if ($value !== '') {
                $out[] = $value;
            }
        }

        return array_values(array_unique($out));
    }

    /**
     * @param  list<string>  $ulids
     * @return Collection<int, User>
     *
     * @throws ScimException
     */
    private function resolveMembers(Organization $organization, array $ulids)
    {
        if ($ulids === []) {
            return collect();
        }

        $users = $organization->users()
            ->whereIn('users.ulid', array_map(Str::lower(...), $ulids))
            ->get();

        if ($users->count() !== count($ulids)) {
            // A member id that is not a member of this organization is a
            // genuine integrity error on the directory's side — silently
            // dropping it would leave the two systems disagreeing about who
            // is in the group, which is exactly what breaks role mapping.
            throw ScimException::invalidValue('One or more members do not belong to this organization.');
        }

        return $users;
    }

    /** @param list<int> $userIds */
    private function rederiveAll(Organization $organization, array $userIds): void
    {
        if ($userIds === []) {
            return;
        }

        foreach (User::query()->whereIn('id', $userIds)->get() as $user) {
            $this->rederive($organization, $user);
        }
    }

    private function rederive(Organization $organization, User $user): void
    {
        $this->roles->apply(
            $organization,
            $user,
            $this->roles->roleFromScimGroups($organization, $user),
            'scim',
        );
    }

    private function stringOrNull(mixed $value): ?string
    {
        $value = trim((string) (is_scalar($value) ? $value : ''));

        return $value === '' ? null : $value;
    }
}
