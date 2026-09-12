<?php

namespace App\Services\Access;

use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\DataSource;
use App\Models\GroupAccessGrant;
use App\Models\User;
use App\Support\TenantContext;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Facades\DB;

/** UI capabilities, batched per response. Never used to authorize a write. */
class ResourceCapabilities
{
    public function for(?User $user, Model $resource): array
    {
        $tenant = app(TenantContext::class);
        $none = ['canEdit' => false, 'canManageAccess' => false];
        if ($user === null || $tenant->organization() === null || (int) $resource->organization_id !== $tenant->organizationId()) {
            return $none;
        }
        $request = request();
        $key = 'resource_capabilities.'.$tenant->organizationId().'.'.$user->id;
        $snapshot = $request->route() === null ? null : $request->attributes->get($key);
        if ($snapshot === null) {
            $role = $user->roleIn($tenant->organization());
            $snapshot = ['role' => $role, 'levels' => [], 'sources' => [], 'collections' => []];
            if ($role === 'editor') {
                $snapshot['sources'] = DataSource::query()->pluck('restricted', 'id')->all();
                $snapshot['collections'] = Collection::query()->pluck('restricted', 'id')->all();
                $direct = AccessGrant::query()->where('user_id', $user->id)->get();
                $groups = GroupAccessGrant::query()->whereIn('access_group_id', DB::table('access_group_members')
                    ->where('organization_id', $tenant->organizationId())->where('user_id', $user->id)->select('access_group_id'))->get();
                foreach ($direct->concat($groups) as $grant) {
                    $id = $grant->subject_type.':'.$grant->subject_id;
                    $level = ['view' => 1, 'edit' => 2, 'manage' => 3][$grant->permission] ?? 0;
                    $snapshot['levels'][$id] = max($snapshot['levels'][$id] ?? 0, $level);
                }
            }
            if ($request->route() !== null) {
                $request->attributes->set($key, $snapshot);
            }
        }
        $subject = $resource instanceof DataSource ? 'datasource' : ($resource instanceof Collection ? 'collection' : null);
        if (in_array($snapshot['role'], ['owner', 'admin'], true)) {
            return ['canEdit' => true, 'canManageAccess' => $subject !== null];
        }
        if ($snapshot['role'] !== 'editor') {
            return $none;
        }
        if ($subject !== null) {
            $level = $snapshot['levels'][$subject.':'.$resource->id] ?? 0;

            return ['canEdit' => ! $resource->restricted || $level >= 2, 'canManageAccess' => $level >= 3];
        }
        $collection = $resource->getAttribute('collection_id');
        $source = $resource->getAttribute('data_source_id');
        $sourceVisible = $source === null || ! ($snapshot['sources'][$source] ?? true)
            || ($snapshot['levels']['datasource:'.$source] ?? 0) >= 1;
        $collectionEditable = $collection === null || ! ($snapshot['collections'][$collection] ?? true)
            || ($snapshot['levels']['collection:'.$collection] ?? 0) >= 2;

        return ['canEdit' => $sourceVisible && $collectionEditable, 'canManageAccess' => false];
    }
}
