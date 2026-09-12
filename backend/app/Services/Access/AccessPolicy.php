<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\DataSource;
use App\Models\GroupAccessGrant;
use App\Models\User;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Facades\DB;

/**
 * Granular permissions, read side. Two subjects can be RESTRICTED — a data
 * source and a collection — and a restricted subject is only visible to the
 * members it was granted to. Everything else stays org-visible, so a workspace
 * that never flips the flag behaves exactly as it did before.
 *
 * Invariants:
 *  - ADMIN AND OWNER ALWAYS SEE EVERYTHING. They are the roles that manage the
 *    grants, so they can never lock themselves out.
 *  - HIDDEN MEANS ABSENT, NOT FORBIDDEN. An inaccessible resource 404s exactly
 *    like a cross-tenant one (ModelNotFoundException → resource.not_found):
 *    existence must not leak. The single exception is the dashboard render
 *    path — see {@see assertDataSourceUsable()}.
 *  - RESTRICTION FLOWS DOWNSTREAM. Hiding a data source hides its datasets and
 *    widgets; hiding a collection hides the items filed in it. Items with no
 *    collection (or no data source) are never hidden by that dimension.
 *
 * This is applied explicitly in controllers, services and AI tools rather than
 * as a global scope: the tenant scope can read TenantContext, but there is no
 * ambient "current user" a model boot could rely on (queue jobs and console
 * commands run without one, and they must keep rendering everything).
 */
class AccessPolicy
{
    /** Roles that bypass the mechanism entirely. */
    private const PRIVILEGED_ROLES = ['admin', 'owner'];

    /** Admins and owners see every resource of their organization. */
    public function isPrivileged(?User $user): bool
    {
        if ($user === null) {
            return false;
        }

        $organization = app(TenantContext::class)->organization();

        return $organization !== null
            && in_array($user->roleIn($organization), self::PRIVILEGED_ROLES, true);
    }

    /**
     * Internal ids of restricted data sources this user was NOT granted.
     *
     * @return list<int>
     */
    public function hiddenDataSourceIds(?User $user): array
    {
        return $this->hiddenIds($user, AccessGrant::SUBJECT_DATASOURCE, DataSource::class);
    }

    /**
     * Internal ids of restricted collections this user was NOT granted.
     *
     * @return list<int>
     */
    public function hiddenCollectionIds(?User $user): array
    {
        return $this->hiddenIds($user, AccessGrant::SUBJECT_COLLECTION, Collection::class);
    }

    /** Removes inaccessible data sources from a data-source query. */
    public function scopeDataSources(Builder $query, ?User $user): Builder
    {
        $hidden = $this->hiddenDataSourceIds($user);

        return $hidden === [] ? $query : $query->whereNotIn($query->qualifyColumn('id'), $hidden);
    }

    /** Removes inaccessible collections from a collection query. */
    public function scopeCollections(Builder $query, ?User $user): Builder
    {
        $hidden = $this->hiddenCollectionIds($user);

        return $hidden === [] ? $query : $query->whereNotIn($query->qualifyColumn('id'), $hidden);
    }

    /**
     * Removes items filed in an inaccessible collection. Uncollected items
     * (collection_id IS NULL) always stay — a NOT IN over NULL would drop
     * them, which is the classic three-valued-logic trap.
     */
    public function scopeByCollection(Builder $query, ?User $user): Builder
    {
        $hidden = $this->hiddenCollectionIds($user);

        if ($hidden === []) {
            return $query;
        }

        $column = $query->qualifyColumn('collection_id');

        return $query->where(fn (Builder $inner) => $inner
            ->whereNull($column)
            ->orWhereNotIn($column, $hidden));
    }

    /** Removes items reading from an inaccessible data source (NULL stays). */
    public function scopeByDataSource(Builder $query, ?User $user): Builder
    {
        $hidden = $this->hiddenDataSourceIds($user);

        if ($hidden === []) {
            return $query;
        }

        $column = $query->qualifyColumn('data_source_id');

        return $query->where(fn (Builder $inner) => $inner
            ->whereNull($column)
            ->orWhereNotIn($column, $hidden));
    }

    /** Both downstream dimensions at once — datasets and widgets. */
    public function scopeItems(Builder $query, ?User $user): Builder
    {
        return $this->scopeByCollection($this->scopeByDataSource($query, $user), $user);
    }

    public function canSeeDataSource(?User $user, ?DataSource $dataSource): bool
    {
        return $dataSource === null
            || ! in_array((int) $dataSource->id, $this->hiddenDataSourceIds($user), true);
    }

    public function canSeeCollectionId(?User $user, ?int $collectionId): bool
    {
        return $collectionId === null
            || ! in_array($collectionId, $this->hiddenCollectionIds($user), true);
    }

    /**
     * Whether a downstream item (dataset, widget, dashboard) is visible: its
     * data source and its collection must both be accessible.
     */
    public function canSeeItem(?User $user, Model $item): bool
    {
        $dataSourceId = $item->getAttribute('data_source_id');

        if ($dataSourceId !== null
            && in_array((int) $dataSourceId, $this->hiddenDataSourceIds($user), true)) {
            return false;
        }

        $collectionId = $item->getAttribute('collection_id');

        return $this->canSeeCollectionId($user, $collectionId === null ? null : (int) $collectionId);
    }

    /**
     * 404s an inaccessible data source — the same answer a cross-tenant ulid
     * gets, because existence must not leak.
     */
    public function assertDataSourceVisible(?User $user, ?DataSource $dataSource): void
    {
        if (! $this->canSeeDataSource($user, $dataSource)) {
            $this->notFound(DataSource::class);
        }
    }

    /** 404s a downstream item whose data source or collection is hidden. */
    public function assertItemVisible(?User $user, Model $item): void
    {
        if (! $this->canSeeItem($user, $item)) {
            $this->notFound($item::class);
        }
    }

    /**
     * The ONE place a 403 is right. A dashboard the user legitimately sees may
     * place a widget reading from a data source they were not granted: the
     * dashboard still loads and that single cell reports auth.forbidden, so the
     * client can label it instead of failing the whole page. Nothing leaks —
     * the user already knew the widget was there.
     */
    public function assertDataSourceUsable(?User $user, ?DataSource $dataSource): void
    {
        if (! $this->canSeeDataSource($user, $dataSource)) {
            throw new ApiException(
                ErrorCodes::AUTH_FORBIDDEN,
                'You do not have access to this data source.',
                403,
            );
        }
    }

    /** Same 403, for a widget hidden by either dimension, inside a dashboard. */
    public function assertItemUsable(?User $user, Model $item): void
    {
        if (! $this->canSeeItem($user, $item)) {
            throw new ApiException(
                ErrorCodes::AUTH_FORBIDDEN,
                'You do not have access to this content.',
                403,
            );
        }
    }

    /**
     * Restricted subject ids minus the ones this user was granted. The subject
     * query carries the tenant scope, so the answer is always confined to the
     * current organization.
     *
     * Recomputed on every call, deliberately: the service can outlive a single
     * request (Laravel caches a route's controller instance, and a resident
     * runtime keeps the container warm), so a memo here would keep answering
     * with the state from before an admin edited the grants. Both queries are
     * tiny and indexed, and the common case — nothing restricted at all —
     * costs exactly one of them.
     *
     * @param  class-string<Model>  $subjectModel
     * @return list<int>
     */
    private function hiddenIds(?User $user, string $subjectType, string $subjectModel): array
    {
        if ($this->isPrivileged($user)) {
            return [];
        }

        $restricted = $subjectModel::query()
            ->where('restricted', true)
            ->pluck('id')
            ->map(fn ($id) => (int) $id)
            ->all();

        if ($restricted === []) {
            return [];
        }

        $granted = $user === null ? [] : AccessGrant::query()
            ->where('subject_type', $subjectType)
            ->where('user_id', $user->id)
            ->whereIn('subject_id', $restricted)
            ->pluck('subject_id')
            ->map(fn ($id) => (int) $id)
            ->all();

        $groupGranted = $user === null ? [] : GroupAccessGrant::query()
            ->where('subject_type', $subjectType)->whereIn('subject_id', $restricted)
            ->whereIn('access_group_id', DB::table('access_group_members')
                ->join('organization_user', function ($join): void {
                    $join->on('organization_user.organization_id', '=', 'access_group_members.organization_id')
                        ->on('organization_user.user_id', '=', 'access_group_members.user_id');
                })
                ->where('access_group_members.organization_id', app(TenantContext::class)->organizationId())
                ->where('access_group_members.user_id', $user->id)
                ->whereNull('organization_user.deactivated_at')->select('access_group_id'))
            ->pluck('subject_id')->map(fn ($id) => (int) $id)->all();

        return array_values(array_diff($restricted, $granted, $groupGranted));
    }

    public const PERMISSIONS = ['view', 'edit', 'manage'];

    /** Organization roles remain the ceiling; resource grants only narrow it. */
    public function canEditResource(?User $user, Model $resource): bool
    {
        if ((int) $resource->getAttribute('organization_id') !== app(TenantContext::class)->organizationId() || ! $this->isEditor($user)) {
            return false;
        }
        if ($resource instanceof DataSource || $resource instanceof Collection) {
            return $this->allows($user, $resource, 'edit');
        }

        return $this->canSeeItem($user, $resource)
            && $this->canEditCollectionId($user, $resource->getAttribute('collection_id'));
    }

    public function canManageResource(?User $user, Model $resource): bool
    {
        return (int) $resource->getAttribute('organization_id') === app(TenantContext::class)->organizationId()
            && $this->isEditor($user) && ($resource instanceof DataSource || $resource instanceof Collection)
            && $this->allows($user, $resource, 'manage');
    }

    public function canEditCollectionId(?User $user, ?int $id): bool
    {
        if ($id === null) {
            return $this->isEditor($user);
        }
        $collection = Collection::query()->find($id);

        return $collection !== null && $this->allows($user, $collection, 'edit') && $this->isEditor($user);
    }

    public function permissionsFor(?User $user, Model $resource): array
    {
        return app(ResourceCapabilities::class)->for($user, $resource);
    }

    public function assertResourceEditable(?User $user, Model $resource): void
    {
        if ($resource instanceof DataSource) {
            $this->assertDataSourceVisible($user, $resource);
        } elseif ($resource instanceof Collection) {
            if (! $this->canSeeCollectionId($user, (int) $resource->id)) {
                $this->notFound(Collection::class);
            }
        } else {
            $this->assertItemVisible($user, $resource);
        }
        if (! $this->canEditResource($user, $resource)) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'This resource is read-only for you.', 403,
                ['requiredPermission' => 'edit']);
        }
    }

    public function assertResourceManageable(?User $user, Model $resource): void
    {
        $this->assertResourceEditable($user, $resource);
        if (! $this->canManageResource($user, $resource)) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'Managing access requires a manage grant.', 403,
                ['requiredPermission' => 'manage']);
        }
    }

    public function assertCollectionEditable(?User $user, ?int $id): void
    {
        if ($id !== null) {
            $this->assertResourceEditable($user, Collection::query()->findOrFail($id));
        }
    }

    private function isEditor(?User $user): bool
    {
        $organization = app(TenantContext::class)->organization();

        return $organization !== null && $user !== null
            && in_array($user->roleIn($organization), ['editor', 'admin', 'owner'], true);
    }

    /** Highest applicable direct/group grant wins; open resources allow editing, not delegation. */
    private function allows(?User $user, Model $resource, string $permission): bool
    {
        if ($this->isPrivileged($user)) {
            return true;
        }
        if ($user === null) {
            return false;
        }
        if (! $resource->restricted && $permission === 'edit') {
            return true;
        }
        $levels = $permission === 'manage' ? ['manage'] : ['edit', 'manage'];
        $type = $resource instanceof DataSource ? AccessGrant::SUBJECT_DATASOURCE : AccessGrant::SUBJECT_COLLECTION;
        if (AccessGrant::query()->where('subject_type', $type)->where('subject_id', $resource->id)
            ->where('user_id', $user->id)->whereIn('permission', $levels)->exists()) {
            return true;
        }

        return GroupAccessGrant::query()->where('subject_type', $type)->where('subject_id', $resource->id)
            ->whereIn('permission', $levels)->whereIn('access_group_id', DB::table('access_group_members')
            ->where('organization_id', app(TenantContext::class)->organizationId())->where('user_id', $user->id)
            ->select('access_group_id'))->exists();
    }

    /** @param  class-string<Model>  $model */
    private function notFound(string $model): never
    {
        throw (new ModelNotFoundException)->setModel($model);
    }
}
