<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Models\AccessGrant;
use App\Models\AccessGroup;
use App\Models\GroupAccessGrant;
use App\Models\User;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;

/**
 * Write side of granular permissions: flips a subject's `restricted` flag and
 * reconciles its grant list in one transaction.
 *
 * The grant list is a full REPLACEMENT, not a delta — the admin UI edits a
 * member multi-select and sends what the list should be. Grants are kept even
 * while `restricted` is false: un-restricting a subject and restricting it
 * again should not silently lose who was allowed in.
 *
 * Only members of the CURRENT organization can be granted; a foreign ulid is a
 * 422 rather than a silent drop, so a mistyped id never looks like it worked.
 */
class AccessGrantWriter
{
    /**
     * @param  list<string>  $userUlids  members that should hold a grant
     * @return array{restricted: bool, members: list<array{ulid: string, name: string, email: string}>, groups: list<array{ulid: string, name: string}>}
     */
    public function sync(Model $subject, string $subjectType, bool $restricted, array $userUlids, ?int $createdBy = null, ?array $groupUlids = null, array $userPermissions = [], array $groupPermissions = []): array
    {
        $members = $this->resolveMembers($userUlids);
        foreach ([[$userPermissions, $userUlids], [$groupPermissions, $groupUlids ?? []]] as [$levels, $selected]) {
            if (array_diff(array_keys($levels), $selected) !== [] || array_diff(array_values($levels), AccessPolicy::PERMISSIONS) !== []) {
                throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Permissions must refer to selected members or groups.', 422);
            }
        }
        // Omission preserves group grants for clients predating this additive field.
        $groups = $groupUlids === null ? null : AccessGroup::query()->whereIn('ulid', $groupUlids)->get();
        if ($groups !== null && array_diff($groupUlids, $groups->pluck('ulid')->all()) !== []) {
            throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Every groupId must belong to this organization.', 422,
                ['groupIds' => ['not_a_group']]);
        }

        DB::transaction(function () use ($subject, $subjectType, $restricted, $members, $createdBy, $groups, $userPermissions, $groupPermissions): void {
            $subject->restricted = $restricted;
            $subject->save();

            $keep = $members->pluck('id')->all();

            AccessGrant::query()
                ->where('subject_type', $subjectType)
                ->where('subject_id', $subject->id)
                ->when($keep !== [], fn ($query) => $query->whereNotIn('user_id', $keep))
                ->delete();

            if ($groups !== null) {
                $groupIds = $groups->pluck('id')->all();
                GroupAccessGrant::query()->where('subject_type', $subjectType)->where('subject_id', $subject->id)
                    ->when($groupIds !== [], fn ($query) => $query->whereNotIn('access_group_id', $groupIds))->delete();
                foreach ($groupIds as $groupId) {
                    $grant = GroupAccessGrant::query()->firstOrCreate([
                        'subject_type' => $subjectType, 'subject_id' => $subject->id, 'access_group_id' => $groupId,
                    ], ['created_by' => $createdBy]);
                    $ulid = $groups->firstWhere('id', $groupId)->ulid;
                    if (isset($groupPermissions[$ulid])) {
                        $grant->update(['permission' => $groupPermissions[$ulid]]);
                    }
                }
            }

            foreach ($keep as $userId) {
                $grant = AccessGrant::query()->firstOrCreate(
                    [
                        'subject_type' => $subjectType,
                        'subject_id' => $subject->id,
                        'user_id' => $userId,
                    ],
                    ['created_by' => $createdBy],
                );
                $ulid = $members->firstWhere('id', $userId)->ulid;
                if (isset($userPermissions[$ulid])) {
                    $grant->update(['permission' => $userPermissions[$ulid]]);
                }
            }
        });

        return $this->state($subject, $subjectType);
    }

    /**
     * Current access state of a subject, for the GET half of the endpoint.
     *
     * @return array{restricted: bool, members: list<array{ulid: string, name: string, email: string}>, groups: list<array{ulid: string, name: string}>}
     */
    public function state(Model $subject, string $subjectType): array
    {
        $grants = AccessGrant::query()
            ->with('user')
            ->where('subject_type', $subjectType)
            ->where('subject_id', $subject->id)
            ->get();

        return [
            'restricted' => (bool) $subject->restricted,
            'availableGroups' => AccessGroup::query()->with('members')->orderBy('name')->get()->map(fn ($group) => $group->toSafeArray())->all(),
            'groups' => GroupAccessGrant::query()->with('group')->where('subject_type', $subjectType)
                ->where('subject_id', $subject->id)->get()->filter(fn ($grant) => $grant->group !== null)
                ->sortBy('group.name')->map(fn ($grant) => [
                    'ulid' => $grant->group->ulid, 'name' => $grant->group->name, 'permission' => $grant->permission,
                ])->values()->all(),
            'members' => $grants
                ->map(fn (AccessGrant $grant) => $grant->user)
                ->filter()
                ->sortBy('name')
                ->map(fn (User $user) => [
                    'ulid' => $user->ulid,
                    'name' => $user->name,
                    'email' => $user->email,
                    'permission' => $grants->firstWhere('user_id', $user->id)->permission,
                ])
                ->values()
                ->all(),
        ];
    }

    /**
     * Ulids → member models. Every ulid must belong to the current
     * organization; the first that does not fails the whole request.
     *
     * @param  list<string>  $userUlids
     * @return Collection<int, User>
     */
    public function resolveMembers(array $userUlids)
    {
        $wanted = array_values(array_unique(array_filter(
            array_map(fn ($ulid) => is_string($ulid) ? trim($ulid) : '', $userUlids),
            fn (string $ulid) => $ulid !== '',
        )));

        if ($wanted === []) {
            return collect();
        }

        $organization = app(TenantContext::class)->organization();

        $members = $organization === null
            ? collect()
            : $organization->activeUsers()->whereIn('users.ulid', $wanted)->get();

        $unknown = array_values(array_diff($wanted, $members->pluck('ulid')->all()));

        if ($unknown !== []) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'Every userId must be a member of this organization.',
                422,
                ['userIds' => ['not_a_member'], 'unknown' => $unknown],
            );
        }

        return $members;
    }
}
