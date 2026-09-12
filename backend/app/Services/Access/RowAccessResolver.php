<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\User;
use App\Services\Semantic\TableRowScope;
use App\Services\Uploads\UploadStore;
use App\Support\ErrorCodes;
use App\Support\Json;
use App\Support\TenantContext;
use Illuminate\Support\Facades\DB;
use InvalidArgumentException;

/**
 * Resolve on every operation, before cache lookup and again before execution.
 * Audit user_id and browser parameters never establish a principal. A trusted
 * User object supports AI/MCP/service callers; an authenticated request cannot
 * switch identities through that seam.
 */
class RowAccessResolver
{
    public function resolve(DataSource $source, array $context = []): ?ResolvedRowAccess
    {
        $connections = app(RowConnectionPolicy::class);
        // Load the persisted settings as well as the flag: a permit must not
        // authorize a stale or modified in-memory connection with the same id.
        $state = DataSource::withoutGlobalScopes()->withTrashed()->find($source->id);
        $organization = app(TenantContext::class)->organization();
        $sourceOrganization = $state?->organization_id ?? $source->organization_id;
        if ($sourceOrganization === null || ! $connections->governed((int) $sourceOrganization)) {
            return null;
        }
        if ($organization === null || (int) $source->organization_id !== (int) $organization->id
            || (int) $sourceOrganization !== (int) $organization->id) {
            $this->deny('row_scope_organization');
        }
        if ($state === null || $state->trashed()) {
            $this->deny('row_scope_connection_review');
        }
        $connectionFingerprint = $connections->fingerprint($state);
        if ($connectionFingerprint !== $connections->fingerprint($source)) {
            $this->deny('row_scope_connection_changed');
        }
        // Materialized models and rollups share the upload file. Old copies
        // can outlive their model's configuration, so checking fresh routing
        // metadata alone cannot establish that this file has no global rows.
        $managedStore = $connections->managedStore($source);
        $reviewed = $connections->reviewed($state);
        // Unrestricted access is an explicit administrator decision tied to
        // these settings, never the default for an unconfigured/alias source.
        if (! $state->row_security_enabled && $reviewed && ! $managedStore) {
            return null;
        }
        // External credentials and jobs need their own explicit delegation
        // integration. Until then, they cannot inherit a browser session or
        // fall back to an unrestricted render on a protected connection.
        if (in_array($context['source'] ?? '', ['embed', 'public'], true)) {
            $this->deny('row_scope_delegation_required');
        }
        $explicit = $context['user'] ?? null;
        if ($explicit !== null && ! $explicit instanceof User) {
            $this->deny('row_scope_principal');
        }
        $user = $connections->principal($explicit);

        // Do not trust a cached User instance after deactivation either.
        $role = $connections->role($user, (int) $organization->id);
        if (! in_array($role, ['owner', 'admin', 'editor', 'viewer'], true)) {
            $this->deny('row_scope_principal');
        }
        app(AccessPolicy::class)->assertDataSourceUsable($user, $source);
        if (in_array($role, ['owner', 'admin'], true)) {
            return null;
        }
        if (! $state->row_security_enabled || ! $reviewed) {
            $this->deny('row_scope_connection_review');
        }

        $rules = DataSourceRowRule::query()->where('organization_id', $organization->id)
            ->where('data_source_id', $source->id)->orderBy('id')->get();
        $groups = DB::table('access_group_members')->where('organization_id', $organization->id)
            ->where('user_id', $user->id)->pluck('access_group_id');
        $grants = DataSourceRowGrant::query()->where('organization_id', $organization->id)
            ->whereIn('row_rule_id', $rules->pluck('id'))
            ->where(fn ($q) => $q->where('user_id', $user->id)->orWhereIn('access_group_id', $groups))
            ->get()->groupBy('row_rule_id');

        // Only importer-recorded ordinary tables may enter a managed-file
        // scope. Old/orphaned copies and reserved acceleration tables remain
        // inaccessible even if an administrator stored an explicit all rule.
        $uploadRevisions = $managedStore ? (new UploadStore($organization))->recordedTableRevisions((string) $source->database) : null;
        $tables = [];
        foreach ($rules as $rule) {
            if ($uploadRevisions !== null && (! array_key_exists($rule->table_name, $uploadRevisions)
                || ! in_array($rule->schema_name, ['', 'main'], true))) {
                continue;
            }
            $table = ['name' => $rule->table_name, 'schema' => $rule->schema_name === '' ? null : $rule->schema_name,
                'mode' => $rule->mode];
            if ($rule->mode === 'filter') {
                $sets = [];
                foreach ($grants->get($rule->id, []) as $grant) {
                    if (($grant->user_id === null) === ($grant->access_group_id === null)
                        || ! is_array($grant->allowed_values) || ! array_is_list($grant->allowed_values)) {
                        $this->deny('row_scope_invalid_policy');
                    }
                    $sets[] = $grant->allowed_values;
                }
                $table += ['column' => $rule->column_name, 'values' => RowPolicyValues::combine($sets)];
            }
            $tables[] = $table;
        }

        try {
            $scope = new TableRowScope($tables);
        } catch (InvalidArgumentException) {
            $this->deny('row_scope_invalid_policy');
        }

        return new ResolvedRowAccess((int) $organization->id, (int) $source->id, (int) $user->id, $scope, $connectionFingerprint,
            $uploadRevisions === null ? null : Json::hash($uploadRevisions));
    }

    public function assertUnrestricted(DataSource $source, array $context = []): void
    {
        if ($this->resolve($source, $context) !== null) {
            $this->deny('row_scope_prepared_query_required');
        }
    }

    public function assertQuery(DataSource $source, string $sql, array $bindings, array $context): void
    {
        $access = $this->resolve($source, $context);
        if ($access === null) {
            return;
        }
        $permit = $context['row_permit'] ?? null;
        if (! $permit instanceof RowQueryPermit || ! $permit->allows($access, $sql, $bindings)) {
            $this->deny('row_scope_prepared_query_required');
        }
    }

    private function deny(string $reason): never
    {
        throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'This operation is not authorized under the current row access policy.', 403,
            ['reason' => $reason]);
    }
}
