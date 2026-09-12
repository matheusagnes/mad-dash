<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\AccessGroup;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\User;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Access\RowPolicyWriter;
use App\Services\Access\RowQueryPermit;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Semantic\ScopedTableCompiler;
use App\Services\Uploads\UploadStore;
use App\Support\TenantContext;
use Illuminate\Database\QueryException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\File;
use Illuminate\Validation\ValidationException;
use Laravel\Sanctum\Sanctum;
use RuntimeException;
use Tests\ClientDatabaseTestCase;

class RowPolicyWriterTest extends ClientDatabaseTestCase
{
    private User $owner;

    private User $first;

    private User $second;

    private DataSource $source;

    private AccessGroup $group;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
        $this->owner = $this->actingAsOrgUser();
        $this->first = $this->member();
        $this->second = $this->member();
        $this->source = $this->dataSource();
        $this->group = AccessGroup::create(['name' => 'Sales']);
        $this->group->members()->syncWithPivotValues([$this->first->id, $this->second->id], ['organization_id' => $this->organization->id]);
    }

    private function member(string $role = 'editor'): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => $role]);

        return $user;
    }

    private function rules(): array
    {
        return [
            ['name' => 'orders', 'mode' => 'filter', 'column' => 'customer_id', 'grants' => [
                ['user' => $this->first->ulid, 'values' => [1]], ['group' => $this->group->ulid, 'values' => [2]],
            ]],
            ['name' => 'customers', 'mode' => 'all'],
        ];
    }

    private function save(array $rules): array
    {
        Sanctum::actingAs($this->owner);
        $writer = app(RowPolicyWriter::class);
        $review = $writer->review($this->source->fresh(), $rules);

        return $writer->replace($this->source->fresh(), $rules, $review['reviewToken']);
    }

    private function activate(): void
    {
        // The writer deliberately never enables or approves a source.
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
    }

    private function rows(User $user, string $table = 'orders'): array
    {
        Sanctum::actingAs($user);
        $access = app(RowAccessResolver::class)->resolve($source = $this->source->fresh());
        $compiled = (new ScopedTableCompiler('sqlite'))->preview($access->scope, $table, 100);
        $result = app(QueryRunner::class)->run($source, $compiled->sql, $compiled->bindings,
            ['row_permit' => RowQueryPermit::issue($access, $compiled)]);

        return $result['rows'];
    }

    private function denied(callable $operation, int $status = 422, ?string $reason = null): void
    {
        try {
            $operation();
            $this->fail('Expected policy validation to fail.');
        } catch (ApiException $exception) {
            $this->assertSame($status, $exception->status);
            if ($reason !== null) {
                $this->assertSame($reason, $exception->details['reason']);
            }
        } catch (ValidationException $exception) {
            $this->assertSame(422, $status);
        }
    }

    public function test_review_and_replace_preserve_disabled_mode_and_use_real_schema_without_counts(): void
    {
        $writer = app(RowPolicyWriter::class);
        $before = $this->source->fresh()->getAttributes();
        $review = $writer->review($this->source, $this->rules());
        $this->assertSame('main', $review['defaultSchema']);
        $this->assertSame(0, DataSourceRowRule::count());
        $this->assertFalse($review['enabled']);
        $this->assertFalse($review['connectionReviewed']);
        $saved = $writer->replace($this->source, $this->rules(), $review['reviewToken']);
        $this->assertSame(['rulesCount' => 2, 'enabled' => false], $saved);
        $this->assertSame($before, $this->source->fresh()->getAttributes());
        $this->assertFalse(app(RowConnectionPolicy::class)->governed($this->organization->id));
        $this->assertSame(2, DataSourceRowGrant::count());
    }

    public function test_replaced_rules_drive_real_two_person_queries_and_revoke_previous_values(): void
    {
        $this->save($this->rules());
        $this->activate();
        $this->assertSame([1, 2, 3, 6], array_column($this->rows($this->first), 0));
        $this->assertSame([3, 6], array_column($this->rows($this->second), 0));
        $changed = $this->rules();
        $changed[0]['grants'] = [['user' => $this->first->ulid, 'values' => [3]]];
        $this->save($changed);
        $this->assertSame([4], array_column($this->rows($this->first), 0));
        $this->assertSame([], $this->rows($this->second));
        $this->assertCount(4, $this->rows($this->second, 'customers'));
        $this->save([]);
        $this->denied(fn () => $this->rows($this->first), 403);
    }

    public function test_live_schema_validation_rejects_unknown_columns_namespaces_and_filtered_views(): void
    {
        $this->clientPdo->exec('CREATE VIEW order_totals AS SELECT customer_id, SUM(total) AS total FROM orders GROUP BY customer_id');
        $writer = app(RowPolicyWriter::class);
        foreach ([['name', 'absent'], ['column', 'missing_key'], ['schema', 'other'], ['name', 'order_totals']] as [$key, $value]) {
            $rules = $this->rules();
            $rules[0][$key] = $value;
            $this->denied(fn () => $writer->review($this->source, $rules));
        }
        $qualified = $this->rules();
        $qualified[0]['schema'] = 'main';
        $this->save($qualified);
        $this->activate();
        $this->assertSame([1, 2, 3, 6], array_column($this->rows($this->first, 'main.orders'), 0));
        $this->denied(fn () => $this->rows($this->first), 403);
    }

    public function test_invalid_shapes_and_ambiguous_assignments_are_never_silently_dropped(): void
    {
        $writer = app(RowPolicyWriter::class);
        $cases = [];
        $rules = $this->rules();
        $rules[0]['grants'][0]['group'] = $this->group->ulid;
        $cases[] = $rules;
        $rules = $this->rules();
        $rules[0]['grants'][] = $rules[0]['grants'][0];
        $cases[] = $rules;
        $rules = $this->rules();
        $rules[] = $rules[0];
        $cases[] = $rules;
        $rules = $this->rules();
        $rules[1]['grants'] = [];
        $cases[] = $rules;
        $rules = $this->rules();
        $rules[0]['grants'][0]['values'] = [null];
        $cases[] = $rules;
        $rules = $this->rules();
        $rules[0]['grants'][0]['values'] = ['1 OR 1=1'];
        $cases[] = $rules;
        $rules = $this->rules();
        $rules[0]['grants'][0]['values'] = [1.5];
        $cases[] = $rules;
        $rules = $this->rules();
        $rules[0]['grants'][0]['values'] = [true];
        $cases[] = $rules;
        $rules = $this->rules();
        $rules[0]['expression'] = '1=1';
        $cases[] = $rules;
        foreach ($cases as $case) {
            $this->denied(fn () => $writer->review($this->source, $case));
        }
        $this->assertSame(0, DataSourceRowRule::count());
    }

    public function test_review_is_invalidated_by_policy_connection_schema_and_membership_changes(): void
    {
        $this->save($this->rules());
        $writer = app(RowPolicyWriter::class);
        $rules = $this->rules();
        $token = $writer->review($this->source, $rules)['reviewToken'];
        DataSourceRowGrant::first()->update(['allowed_values' => [3]]);
        $this->denied(fn () => $writer->replace($this->source, $rules, $token), 409, 'row_policy_review_stale');
        $token = $writer->review($this->source, $rules)['reviewToken'];
        $this->group->members()->detach($this->second->id);
        $this->denied(fn () => $writer->replace($this->source, $rules, $token), 409);
        $token = $writer->review($this->source, $rules)['reviewToken'];
        $this->source->update(['username' => 'new-account']);
        $this->denied(fn () => $writer->replace($this->source, $rules, $token), 409);
        $token = $writer->review($this->source, $rules)['reviewToken'];
        $this->clientPdo->exec('ALTER TABLE orders ADD COLUMN new_column TEXT');
        $this->denied(fn () => $writer->replace($this->source, $rules, $token), 409);
        $token = $writer->review($this->source, $rules)['reviewToken'];
        $rules[0]['grants'][0]['values'] = [4];
        $this->denied(fn () => $writer->replace($this->source, $rules, $token), 409);
    }

    public function test_failed_write_rolls_back_deleted_rules_and_every_prior_grant(): void
    {
        $this->save($this->rules());
        $before = DataSourceRowRule::get()->toArray();
        $grants = DataSourceRowGrant::get()->toArray();
        $writer = app(RowPolicyWriter::class);
        $token = $writer->review($this->source, $this->rules())['reviewToken'];
        DataSourceRowGrant::creating(function () {
            throw new RuntimeException('Injected write failure');
        });
        try {
            $writer->replace($this->source, $this->rules(), $token);
            $this->fail('The write must fail.');
        } catch (RuntimeException $exception) {
            $this->assertSame('Injected write failure', $exception->getMessage());
        }
        $this->assertSame($before, DataSourceRowRule::get()->toArray());
        $this->assertSame($grants, DataSourceRowGrant::get()->toArray());
    }

    public function test_a_change_during_metadata_loading_is_rechecked_inside_the_write_transaction(): void
    {
        $this->save($this->rules());
        $token = app(RowPolicyWriter::class)->review($this->source, $this->rules())['reviewToken'];
        $runner = new QueryRunner;
        $this->mock(QueryRunner::class)->shouldReceive('introspect')->once()->withArgs(fn ($source, $counts, $context) => $counts === false && $context['user']->id === $this->owner->id)
            ->andReturnUsing(function ($source, $counts, $context) use ($runner) {
                $schema = $runner->introspect($source, $counts, $context);
                DataSourceRowGrant::first()->update(['allowed_values' => [4]]);

                return $schema;
            });
        $this->denied(fn () => app(RowPolicyWriter::class)->replace($this->source, $this->rules(), $token), 409, 'row_policy_review_stale');
        $this->assertSame([4], DataSourceRowGrant::first()->allowed_values);
    }

    public function test_all_rules_can_be_revoked_without_opening_an_unavailable_client_database(): void
    {
        $this->save($this->rules());
        $this->activate();
        $this->mock(QueryRunner::class)->shouldNotReceive('introspect', 'run');
        $this->assertSame(['rulesCount' => 0, 'enabled' => true], $this->save([]));
        $this->assertSame(0, DataSourceRowRule::count());
        $this->assertSame(0, DataSourceRowGrant::count());
        $this->assertTrue(app(RowConnectionPolicy::class)->governed($this->organization->id));
    }

    public function test_current_admin_and_active_subjects_are_required_before_writes(): void
    {
        $writer = app(RowPolicyWriter::class);
        Sanctum::actingAs($this->first);
        $this->denied(fn () => $writer->review($this->source, $this->rules()), 403);
        $this->denied(fn () => $writer->review($this->source, $this->rules(), $this->owner), 403);
        Sanctum::actingAs($this->owner);
        $this->first->forceFill(['deactivated_at' => now()])->save();
        $this->denied(fn () => $writer->review($this->source, $this->rules()));
        $this->first->forceFill(['deactivated_at' => null])->save();
        DB::table('organization_user')->where('organization_id', $this->organization->id)->where('user_id', $this->first->id)->update(['deactivated_at' => now()]);
        $this->denied(fn () => $writer->review($this->source, $this->rules()));
        DB::table('organization_user')->where('organization_id', $this->organization->id)->where('user_id', $this->owner->id)->update(['role' => 'editor']);
        $this->denied(fn () => $writer->review($this->source, []), 403);
    }

    public function test_overlapping_group_and_direct_values_are_deduplicated_before_the_effective_limit(): void
    {
        $rules = $this->rules();
        $rules[0]['grants'][0]['values'] = range(1, 600);
        $rules[0]['grants'][1]['values'] = range(1, 600);
        $this->save($rules);
        $this->activate();
        $this->assertCount(6, $this->rows($this->first));
        Sanctum::actingAs($this->owner);
        $rules[0]['grants'][1]['values'] = range(601, 1200);
        $this->denied(fn () => app(RowPolicyWriter::class)->review($this->source, $rules), 422, 'row_policy_effective_values_exceeded');
    }

    public function test_large_integer_keys_and_text_identifiers_preserve_exact_values_in_real_reads(): void
    {
        $this->clientPdo->exec("CREATE TABLE accounts (id INTEGER PRIMARY KEY, code TEXT); INSERT INTO accounts VALUES (9007199254740992, '001'), (9007199254740993, '01')");
        $rules = [['name' => 'accounts', 'mode' => 'filter', 'column' => 'id', 'grants' => [['user' => $this->first->ulid, 'values' => ['9007199254740993']]]]];
        $this->save($rules);
        $this->activate();
        $this->assertSame([[9007199254740993, '01']], $this->rows($this->first, 'accounts'));
        $rules[0]['column'] = 'code';
        $rules[0]['grants'][0]['values'] = ['001'];
        $this->save($rules);
        $this->assertSame([[9007199254740992, '001']], $this->rows($this->first, 'accounts'));
    }

    public function test_foreign_groups_members_and_sources_cannot_be_used_in_policy_configuration(): void
    {
        $original = $this->organization;
        $foreignUser = $this->actingAsOrgUser();
        $foreignGroup = AccessGroup::create(['name' => 'Other group']);
        $foreignSource = $this->dataSource();
        app(TenantContext::class)->set($original);
        Sanctum::actingAs($this->owner);
        $writer = app(RowPolicyWriter::class);
        $rules = $this->rules();
        $rules[0]['grants'][0]['user'] = $foreignUser->ulid;
        $this->denied(fn () => $writer->review($this->source, $rules));
        $rules = $this->rules();
        $rules[0]['grants'][1]['group'] = $foreignGroup->ulid;
        $this->denied(fn () => $writer->review($this->source, $rules));
        $this->denied(fn () => $writer->review($foreignSource, []), 403);
    }

    public function test_composite_database_constraints_refuse_cross_organization_rule_and_assignment_rows(): void
    {
        $this->save($this->rules());
        $ownRule = DataSourceRowRule::first();
        $original = $this->organization;
        $foreignUser = $this->actingAsOrgUser();
        $foreignGroup = AccessGroup::create(['name' => 'Foreign group']);
        $foreignSource = $this->dataSource();
        $foreignRule = DataSourceRowRule::create(['data_source_id' => $foreignSource->id, 'table_name' => 'orders', 'mode' => 'all']);
        app(TenantContext::class)->set($original);
        Sanctum::actingAs($this->owner);
        foreach ([
            ['row_rule_id' => $ownRule->id, 'user_id' => $foreignUser->id],
            ['row_rule_id' => $ownRule->id, 'access_group_id' => $foreignGroup->id],
            ['row_rule_id' => $foreignRule->id, 'user_id' => $this->first->id],
        ] as $attributes) {
            try {
                DB::transaction(fn () => DataSourceRowGrant::create($attributes + ['allowed_values' => [1]]));
                $this->fail('A cross-organization grant must fail at the database boundary.');
            } catch (QueryException $exception) {
                $this->assertSame('23000', $exception->errorInfo[0]);
            }
        }
        $this->assertSame(2, DataSourceRowGrant::count());
    }

    public function test_managed_policies_require_import_provenance_and_never_accept_reserved_or_old_copies(): void
    {
        $root = sys_get_temp_dir().'/md-row-policy-'.bin2hex(random_bytes(6));
        mkdir($root);
        config(['mad-dash.security.sqlite_root' => $root]);
        try {
            $this->post('/api/v1/uploads/csv', [
                'file' => UploadedFile::fake()->createWithContent('sales.csv', "seller,total\n1,10\n2,90\n"),
                'table' => 'sales', 'mode' => 'create',
            ], ['Accept' => 'application/json'])->assertCreated();
            $store = new UploadStore($this->organization);
            $source = DataSource::where('database', $store->path())->firstOrFail();
            $rules = [['name' => 'sales', 'mode' => 'filter', 'column' => 'seller', 'grants' => [['user' => $this->first->ulid, 'values' => [1]]]]];
            $writer = app(RowPolicyWriter::class);
            $review = $writer->review($source, $rules);
            $this->assertSame(1, $writer->replace($source, $rules, $review['reviewToken'])['rulesCount']);
            $pdo = $store->connect();
            $pdo->exec('CREATE TABLE old_copy AS SELECT * FROM sales');
            $pdo->exec('CREATE TABLE mat_copy AS SELECT * FROM sales');
            foreach (['old_copy', 'mat_copy'] as $name) {
                $this->denied(fn () => $writer->review($source, [['name' => $name, 'mode' => 'all']]), 422, 'row_policy_table_not_imported');
            }
            $pdo = null;
        } finally {
            File::deleteDirectory($root);
        }
    }
}
