<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Models\AccessGroup;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\Organization;
use App\Models\User;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\DatabaseManager\Transport\SnowflakeIdentifier;
use App\Services\Query\ResultLimiter;
use App\Services\Query\ResultNormalizer;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\ScopedTableCompiler;
use App\Services\Semantic\TableRowScope;
use App\Services\Uploads\UploadStore;
use App\Support\ErrorCodes;
use App\Support\Json;
use App\Support\TenantContext;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Validator;
use InvalidArgumentException;

/** Internal reviewed rule replacement. Does not enable or approve a connection. */
class RowPolicyWriter
{
    public function __construct(private readonly QueryRunner $runner) {}

    public function review(DataSource $source, array $rules, ?User $actor = null, ?string $baseline = null): array
    {
        return $this->prepare($source, $rules, $actor, $baseline)['review'];
    }

    /** Execute the reviewed proposal as an administrator, without impersonation or writes. */
    public function preview(DataSource $source, array $rules, string $reviewToken, string $person, int $tableIndex, User $actor, string $baseline): array
    {
        $prepared = $this->prepare($source, $rules, $actor, $baseline);
        if (! hash_equals($prepared['review']['reviewToken'], $reviewToken)) {
            $this->fail('rules', 'review_stale', 409);
        }
        $member = collect($prepared['state']['members'])->firstWhere('ulid', $person);
        if ($member === null) {
            $this->fail('person', 'subject_not_active');
        }
        $rule = $prepared['rules'][$tableIndex] ?? null;
        if ($rule === null) {
            $this->fail('tableIndex', 'table_not_in_schema');
        }
        $subject = User::findOrFail($member['id']);
        $admin = in_array($member['role'], ['owner', 'admin'], true);
        $accessible = app(AccessPolicy::class)->canSeeDataSource($subject, $prepared['source']);
        $groups = collect($prepared['state']['groups'])->filter(fn ($group) => in_array($member['id'], $group['members'], true))->pluck('id')->all();
        $values = RowPolicyValues::combine(array_map(fn ($grant) => $grant['values'], array_values(array_filter(
            $rule['grants'] ?? [], fn ($grant) => ($grant['user_id'] ?? null) === $member['id']
                || in_array($grant['access_group_id'] ?? null, $groups, true)
        ))));
        $mode = ! $accessible ? 'no_resource_access' : ($admin ? 'administrator' : ($rule['mode'] === 'all' ? 'all' : ($values === [] ? 'no_assignment' : 'filtered')));
        $columns = [];
        $rows = [];
        $truncated = false;
        $truncatedCells = 0;
        $this->assertPreviewState($prepared, $actor, $subject, $accessible);
        if ($accessible) {
            $table = ['name' => $rule['name'], 'schema' => $rule['schema'] ?? null, 'mode' => $admin ? 'all' : $rule['mode']];
            if ($table['mode'] === 'filter') {
                $table += ['column' => $rule['column'], 'values' => $values];
            }
            $current = $prepared['source'];
            $compiled = (new ScopedTableCompiler($current->engine, $current->server_version))
                ->preview(new TableRowScope([$table]), ($table['schema'] === null ? '' : $table['schema'].'.').$table['name'], 20);
            // The principal stays the administrator. Only this generated, reviewed
            // table read simulates the selected person's proposed assignments.
            $result = $this->runner->run($current, $compiled->sql, $compiled->bindings,
                ['user' => $actor, 'user_id' => $actor->id, 'source' => 'policy_preview']);
            $normalized = app(ResultNormalizer::class)->normalize($result['rows'] ?? [],
                array_map(fn ($column) => ['name' => $column['name'], 'native_type' => $column['type']], $result['columns'] ?? []));
            $columns = $normalized['columns'];
            $limiter = app(ResultLimiter::class);
            ['rows' => $rows, 'truncated' => $truncated] = $limiter->truncate($normalized['rows'], 20);
            ['rows' => $rows, 'truncatedCells' => $truncatedCells] = $limiter->capCells($rows, (int) config('mad-dash.limits.cell_bytes', 4096));
        }
        // Do not publish a result if membership, assignments, source or actor
        // changed during the client query. This path never reads a global cache.
        $this->assertPreviewState($prepared, $actor, $subject, $accessible);

        return ['person' => $person, 'tableIndex' => $tableIndex, 'mode' => $mode,
            'columns' => $columns, 'rows' => $rows,
            'meta' => ['limit' => 20, 'rowCount' => count($rows), 'truncated' => $truncated, 'truncatedCells' => $truncatedCells]];
    }

    private function assertPreviewState(array $prepared, User $actor, User $subject, bool $accessible): void
    {
        $fresh = DataSource::whereKey($prepared['source']->id)->firstOrFail();
        $this->administrator($fresh, $actor);
        if (Json::hash($prepared['state']) !== Json::hash($this->state($fresh))
            || app(AccessPolicy::class)->canSeeDataSource($subject, $fresh) !== $accessible) {
            $this->fail('rules', 'review_stale', 409);
        }
    }

    /** A token binds the exact input, current policy, schema, people and source. */
    public function replace(DataSource $source, array $rules, string $reviewToken, ?User $actor = null, ?string $baseline = null): array
    {
        // Client metadata calls happen before locking the platform database.
        $prepared = $this->prepare($source, $rules, $actor, $baseline);

        return DB::transaction(function () use ($source, $prepared, $reviewToken, $actor): array {
            Organization::whereKey($prepared['source']->organization_id)->lockForUpdate()->firstOrFail();
            $current = DataSource::whereKey($source->id)->lockForUpdate()->firstOrFail();
            $this->administrator($current, $actor);
            $state = $this->state($current);
            if (! hash_equals($prepared['review']['reviewToken'], $reviewToken)
                || Json::hash($state) !== Json::hash($prepared['state'])) {
                $this->fail('rules', 'review_stale', 409);
            }
            DataSourceRowRule::where('data_source_id', $current->id)->delete();
            foreach ($prepared['rules'] as $entry) {
                $rule = DataSourceRowRule::create(['data_source_id' => $current->id,
                    'schema_name' => $entry['schema'] ?? '', 'table_name' => $entry['name'],
                    'mode' => $entry['mode'], 'column_name' => $entry['column'] ?? null]);
                foreach ($entry['grants'] ?? [] as $grant) {
                    DataSourceRowGrant::create(['row_rule_id' => $rule->id,
                        'user_id' => $grant['user_id'] ?? null, 'access_group_id' => $grant['access_group_id'] ?? null,
                        'allowed_values' => $grant['values']]);
                }
            }

            // Freshly resolved rules already change scoped cache/permit hashes.
            // No source flag, connection review or organization mode is changed.
            return ['rulesCount' => count($prepared['rules']), 'enabled' => (bool) $current->row_security_enabled];
        });
    }

    /** Read the current document even when metadata is unavailable, allowing revocation. */
    public function load(DataSource $source, ?User $actor = null): array
    {
        $user = $this->administrator($source, $actor);
        $source = DataSource::whereKey($source->id)->firstOrFail();
        $state = $this->state($source);
        $organization = app(TenantContext::class)->organization();
        $people = $organization->users()->orderBy('users.name')->get(['users.id', 'users.ulid', 'users.name', 'users.email', 'users.deactivated_at']);
        $groups = AccessGroup::orderBy('name')->get(['id', 'ulid', 'name']);
        $peopleById = $people->keyBy('id');
        $groupsById = $groups->keyBy('id');
        $rules = [];
        $invalid = false;
        $grants = collect($state['grants'])->groupBy('row_rule_id');
        foreach ($state['rules'] as $rule) {
            $entry = ['name' => $rule['table_name'], 'schema' => $rule['schema_name'] === '' ? null : $rule['schema_name'], 'mode' => $rule['mode']];
            if ($rule['mode'] === 'filter') {
                $entry += ['column' => $rule['column_name'], 'grants' => []];
                foreach ($grants->get($rule['id'], []) as $grant) {
                    $person = $peopleById->get($grant['user_id']);
                    $group = $groupsById->get($grant['access_group_id']);
                    $values = json_decode($grant['allowed_values'], true);
                    if (($person === null) === ($group === null) || ! is_array($values) || ! array_is_list($values)) {
                        $invalid = true;

                        continue;
                    }
                    if (array_filter($values, fn ($value) => ! is_string($value) && ! is_int($value) && ! is_float($value) && ! is_bool($value))) {
                        $invalid = true;

                        continue;
                    }
                    $entry['grants'][] = [($person !== null ? 'user' : 'group') => ($person ?? $group)->ulid,
                        'values' => array_map(fn ($value) => is_int($value) && abs($value) > 9007199254740991 ? (string) $value : $value, $values)];
                }
            } elseif ($rule['mode'] !== 'all') {
                $invalid = true;
            }
            $rules[] = $entry;
        }
        $schemaAvailable = true;
        $namespace = null;
        $tables = [];
        try {
            $catalog = $this->runner->introspect($source, false, ['user' => $user, 'user_id' => $user->id]);
            $namespace = $this->namespace($source, $user);
            $policy = app(RowConnectionPolicy::class);
            $uploads = $policy->managedStore($source) ? (new UploadStore($organization))->recordedTableRevisions((string) $source->database) : null;
            foreach ($catalog['tables'] ?? [] as $table) {
                $name = $table['name'] ?? '';
                $eligible = is_string($name) && preg_match(DatasetValidator::IDENTIFIER, $name) && ! isset($table['error'])
                    && ($uploads === null || array_key_exists($name, $uploads));
                $columns = [];
                foreach ($table['columns'] ?? [] as $column) {
                    if (is_string($column['name'] ?? null) && preg_match(DatasetValidator::IDENTIFIER, $column['name'])) {
                        $columns[] = ['name' => $column['name'], 'type' => $column['type'] ?? '',
                            'inputKind' => RowPolicyValues::inputKind($column['type'] ?? '')];
                    }
                }
                $tables[] = ['name' => $name, 'type' => $table['type'] ?? 'table', 'eligible' => (bool) $eligible, 'columns' => $columns];
            }
        } catch (\Throwable) {
            // The editor can still load/remove its saved rules without exposing
            // transport messages or pretending an empty catalog is authoritative.
            $schemaAvailable = false;
            $tables = [];
            $namespace = null;
        }
        $fresh = DataSource::whereKey($source->id)->firstOrFail();
        $this->administrator($fresh, $actor);
        if (Json::hash($state) !== Json::hash($this->state($fresh))) {
            $this->fail('rules', 'baseline_stale', 409);
        }

        return ['source' => ['ulid' => $source->ulid, 'name' => $source->name],
            'enabled' => (bool) $source->row_security_enabled, 'connectionReviewed' => app(RowConnectionPolicy::class)->reviewed($source),
            'baseline' => $this->baseline($state, $user), 'rules' => $rules, 'invalidStoredRules' => $invalid,
            'defaultSchema' => $namespace, 'schemaAvailable' => $schemaAvailable, 'tables' => $tables,
            'members' => $people->map(fn ($person) => ['ulid' => $person->ulid, 'name' => $person->name, 'email' => $person->email,
                'role' => $person->pivot->role, 'active' => $person->deactivated_at === null && $person->pivot->deactivated_at === null])->all(),
            'groups' => $groups->map(fn ($group) => ['ulid' => $group->ulid, 'name' => $group->name])->all()];
    }

    private function baseline(array $state, User $user): string
    {
        return hash_hmac('sha256', Json::canonical([$user->id, $state]), (string) config('app.key'));
    }

    private function prepare(DataSource $source, array $rules, ?User $actor, ?string $baseline = null): array
    {
        $user = $this->administrator($source, $actor);
        $current = DataSource::whereKey($source->id)->firstOrFail();
        $policy = app(RowConnectionPolicy::class);
        if ($policy->fingerprint($source) !== $policy->fingerprint($current)) {
            $this->fail('rules', 'connection_changed', 409);
        }
        Validator::make(['rules' => $rules], [
            'rules' => ['present', 'array', 'list', 'max:256'],
            'rules.*' => ['required', 'array:name,schema,mode,column,grants'],
            'rules.*.name' => ['required', 'string', 'regex:'.DatasetValidator::IDENTIFIER],
            'rules.*.schema' => ['nullable', 'string', 'regex:'.DatasetValidator::IDENTIFIER],
            'rules.*.mode' => ['required', 'in:all,filter'],
            'rules.*.column' => ['nullable', 'string', 'regex:'.DatasetValidator::IDENTIFIER],
            'rules.*.grants' => ['sometimes', 'array', 'list', 'max:1000'],
            'rules.*.grants.*' => ['required', 'array:user,group,values'],
            'rules.*.grants.*.user' => ['sometimes', 'string', 'size:26'],
            'rules.*.grants.*.group' => ['sometimes', 'string', 'size:26'],
            'rules.*.grants.*.values' => ['present', 'array', 'list', 'max:1000'],
        ])->validate();
        $total = 0;
        foreach ($rules as $entry) {
            foreach ($entry['grants'] ?? [] as $grant) {
                $total += count($grant['values']);
            }
        }
        if ($total > 50000) {
            $this->fail('rules', 'too_many_values');
        }

        $state = $this->state($current);
        if ($baseline !== null && ! hash_equals($this->baseline($state, $user), $baseline)) {
            $this->fail('rules', 'baseline_stale', 409);
        }
        $members = collect($state['members'])->keyBy('ulid');
        $groups = collect($state['groups'])->keyBy('ulid');
        // Removing every rule is a denial, and must remain possible when the
        // client database is offline. Nonempty policies require fresh metadata.
        $catalog = $rules === [] ? ['tables' => []] : $this->runner->introspect($current, false, ['user' => $user, 'user_id' => $user->id]);
        $namespace = $rules === [] ? null : $this->namespace($current, $user);
        $tables = collect($catalog['tables'] ?? [])->keyBy('name');
        $managed = $policy->managedStore($current);
        $uploads = $managed ? (new UploadStore(app(TenantContext::class)->organization()))->recordedTableRevisions((string) $current->database) : null;
        $normalized = [];
        $compiled = [];
        $seenTables = [];
        foreach ($rules as $index => $entry) {
            $field = 'rules.'.$index;
            $schema = $entry['schema'] ?? null;
            $table = $tables->get($entry['name']);
            if ($table === null || isset($table['error']) || ($schema !== null && $schema !== $namespace)) {
                $this->fail($field.'.name', 'table_not_in_schema');
            }
            if ($uploads !== null && ! array_key_exists($entry['name'], $uploads)) {
                $this->fail($field.'.name', 'table_not_imported');
            }
            $key = Json::canonical([$schema, $entry['name']]);
            if (isset($seenTables[$key])) {
                $this->fail($field.'.name', 'duplicate_table');
            }
            $seenTables[$key] = true;
            $rule = ['name' => $entry['name'], 'schema' => $schema, 'mode' => $entry['mode']];
            if ($entry['mode'] === 'all') {
                if (array_key_exists('column', $entry) || array_key_exists('grants', $entry)) {
                    $this->fail($field, 'all_has_assignments');
                }
                $compiled[] = $rule;
            } else {
                if (($table['type'] ?? null) !== 'table') {
                    $this->fail($field.'.name', 'filtered_view_unsupported');
                }
                $column = collect($table['columns'] ?? [])->firstWhere('name', $entry['column'] ?? null);
                if ($column === null || ! isset($entry['grants'])) {
                    $this->fail($field.'.column', 'column_or_assignments_missing');
                }
                $rule += ['column' => $entry['column'], 'grants' => []];
                $seenGrants = [];
                $effective = [];
                // Reject an unsupported column even when no values are assigned.
                RowPolicyValues::normalize([], $column['type'] ?? '', $field.'.column', $current->engine);
                foreach ($entry['grants'] as $grantIndex => $grant) {
                    $grantField = $field.'.grants.'.$grantIndex;
                    if (isset($grant['user']) === isset($grant['group'])) {
                        $this->fail($grantField, 'assignment_subject_required');
                    }
                    $isUser = isset($grant['user']);
                    $subject = $isUser ? $members->get($grant['user']) : $groups->get($grant['group']);
                    if ($subject === null) {
                        $this->fail($grantField, 'subject_not_active');
                    }
                    $subjectKey = ($isUser ? 'user:' : 'group:').$subject['id'];
                    if (isset($seenGrants[$subjectKey])) {
                        $this->fail($grantField, 'duplicate_assignment');
                    }
                    $seenGrants[$subjectKey] = true;
                    $values = RowPolicyValues::normalize($grant['values'], $column['type'] ?? '', $grantField.'.values', $current->engine);
                    $rule['grants'][] = [($isUser ? 'user_id' : 'access_group_id') => $subject['id'], 'values' => $values];
                    foreach ($isUser ? [$subject['id']] : $subject['members'] as $memberId) {
                        foreach ($values as $value) {
                            $effective[$memberId][Json::canonical([get_debug_type($value), $value])] = true;
                        }
                        if (count($effective[$memberId] ?? []) > 1000) {
                            $this->fail($grantField.'.values', 'effective_values_exceeded');
                        }
                    }
                }
                $compiled[] = ['name' => $rule['name'], 'schema' => $schema, 'mode' => 'filter', 'column' => $rule['column'], 'values' => []];
            }
            $normalized[] = $rule;
        }
        try {
            new TableRowScope($compiled);
        } catch (InvalidArgumentException) {
            $this->fail('rules', 'invalid_scope');
        }
        // Only structural metadata influences schema review, never counts or errors.
        $structure = array_map(fn ($table) => ['name' => $table['name'] ?? null, 'type' => $table['type'] ?? null,
            'columns' => array_map(fn ($column) => [$column['name'] ?? null, $column['type'] ?? null], $table['columns'] ?? [])], $catalog['tables'] ?? []);
        $token = hash_hmac('sha256', Json::canonical([$user->id, $state, $rules, $normalized, $namespace, $structure, $uploads]), (string) config('app.key'));

        return ['source' => $current, 'rules' => $normalized, 'state' => $state,
            'review' => ['reviewToken' => $token, 'rules' => $rules, 'defaultSchema' => $namespace,
                'rulesCount' => count($rules), 'enabled' => (bool) $current->row_security_enabled,
                'connectionReviewed' => $policy->reviewed($current)]];
    }

    private function administrator(DataSource $source, ?User $actor): User
    {
        $organizationId = app(TenantContext::class)->organizationId();
        $policy = app(RowConnectionPolicy::class);
        $user = $policy->principal($actor);
        if ($organizationId === null || (int) $source->organization_id !== $organizationId
            || ! in_array($policy->role($user, $organizationId), ['owner', 'admin'], true)) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'An active administrator is required to configure row rules.', 403);
        }

        return $user;
    }

    /** State is read twice around metadata calls; concurrent changes invalidate review. */
    private function state(DataSource $source): array
    {
        $organization = app(TenantContext::class)->organization();
        $members = $organization->activeUsers()->whereNull('users.deactivated_at')->orderBy('users.id')->get(['users.id', 'users.ulid'])
            ->map(fn ($member) => ['id' => (int) $member->id, 'ulid' => $member->ulid, 'role' => $member->pivot->role])->all();
        $activeIds = array_column($members, 'id');
        $groupMembers = DB::table('access_group_members')->where('organization_id', $organization->id)
            ->whereIn('user_id', $activeIds)->orderBy('user_id')->get()->groupBy('access_group_id');
        $groups = AccessGroup::orderBy('id')->get(['id', 'ulid'])->map(fn ($group) => [
            'id' => (int) $group->id, 'ulid' => $group->ulid,
            'members' => $groupMembers->get($group->id, collect())->pluck('user_id')->map(intval(...))->all(),
        ])->all();
        $rules = DataSourceRowRule::where('data_source_id', $source->id)->orderBy('id')->get();

        return ['organization' => (int) $organization->id, 'source' => (int) $source->id,
            'enforced' => app(RowConnectionPolicy::class)->governed((int) $organization->id),
            'connection' => app(RowConnectionPolicy::class)->fingerprint($source),
            'enabled' => (bool) $source->row_security_enabled, 'review' => $source->row_security_connection_hash,
            'members' => $members, 'groups' => $groups, 'rules' => $rules->map->getAttributes()->all(),
            'grants' => DataSourceRowGrant::whereIn('row_rule_id', $rules->pluck('id'))->orderBy('id')->get()->map->getAttributes()->all()];
    }

    private function namespace(DataSource $source, User $user): ?string
    {
        if ($source->engine === 'sqlite') {
            return 'main';
        }
        if ($source->engine === 'bigquery') {
            return (string) $source->database;
        }
        if ($source->engine === 'snowflake') {
            $configured = (string) ($source->options['schema'] ?? '');

            return SnowflakeIdentifier::stored(trim($configured) === '' ? 'PUBLIC' : $configured, 'schema');
        }
        $sql = match ($source->engine) {
            'pgsql' => 'SELECT current_schema() AS namespace',
            'mysql' => 'SELECT DATABASE() AS namespace',
            'sqlsrv' => 'SELECT SCHEMA_NAME() AS namespace',
            'clickhouse' => 'SELECT currentDatabase() AS namespace',
            default => null,
        };
        if ($sql === null) {
            $this->fail('rules', 'schema_unsupported');
        }
        $result = $this->runner->run($source, $sql, [], ['user' => $user, 'user_id' => $user->id]);
        $value = $result['rows'][0][0] ?? null;

        return is_string($value) && $value !== '' ? $value : null;
    }

    private function fail(string $field, string $reason, int $status = 422): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Review a valid row policy before saving it.', $status,
            ['field' => $field, 'reason' => 'row_policy_'.$reason]);
    }
}
