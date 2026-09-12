<?php

namespace Tests\Feature;

use App\Models\AccessGroup;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\Organization;
use App\Models\QueryRun;
use App\Models\User;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Access\RowPolicyWriter;
use App\Services\Access\RowQueryPermit;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\Semantic\ScopedTableCompiler;
use Laravel\Sanctum\Sanctum;
use RuntimeException;
use Tests\ClientDatabaseTestCase;

class RowPolicyApiTest extends ClientDatabaseTestCase
{
    private DataSource $source;

    private User $owner;

    private User $member;

    private string $path;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
        $this->owner = $this->actingAsOrgUser();
        $this->member = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($this->member->id, ['role' => 'editor']);
        $this->source = $this->dataSource();
        $this->path = '/api/v1/datasources/'.$this->source->ulid.'/row-policy';
    }

    private function document(): array
    {
        return $this->getJson($this->path)->assertOk()->json('data');
    }

    private function rules(): array
    {
        return [['name' => 'customers', 'mode' => 'filter', 'column' => 'country',
            'grants' => [['user' => $this->member->ulid, 'values' => [' BR ', '', '001', 'BR']]]]];
    }

    public function test_http_review_roundtrip_preserves_exact_keys_and_never_activates(): void
    {
        $document = $this->document();
        $this->assertTrue($document['schemaAvailable']);
        $this->assertSame('main', $document['defaultSchema']);
        $this->assertCount(2, $document['members']);
        $column = collect(collect($document['tables'])->firstWhere('name', 'customers')['columns'])->firstWhere('name', 'country');
        $this->assertSame('text', $column['inputKind']);
        $before = $this->source->fresh()->getAttributes();
        $input = ['rules' => $this->rules(), 'baseline' => $document['baseline'], 'row_security_enabled' => true];
        $review = $this->postJson($this->path.'/review', $input)->assertOk()->json('data');
        $this->assertSame($this->rules(), $review['rules']);
        $this->assertSame(0, DataSourceRowRule::count());
        $this->putJson($this->path, $input + ['reviewToken' => $review['reviewToken']])->assertOk()->assertJsonPath('data.enabled', false);
        $stored = DataSourceRowGrant::firstOrFail()->allowed_values;
        $this->assertEqualsCanonicalizing([' BR ', '', '001', 'BR'], $stored);
        $loaded = $this->document();
        $this->assertEqualsCanonicalizing($stored, $loaded['rules'][0]['grants'][0]['values']);
        $this->assertNotSame($document['baseline'], $loaded['baseline']);
        $this->assertSame($before, $this->source->fresh()->getAttributes());
        $this->assertStringNotContainsString($this->clientDbPath, json_encode($loaded));
    }

    public function test_review_cannot_overwrite_changes_made_after_the_editor_loaded(): void
    {
        $document = $this->document();
        $writer = app(RowPolicyWriter::class);
        $other = [['name' => 'orders', 'mode' => 'all']];
        $review = $writer->review($this->source, $other);
        $writer->replace($this->source, $other, $review['reviewToken']);
        $this->postJson($this->path.'/review', ['rules' => $this->rules(), 'baseline' => $document['baseline']])
            ->assertStatus(409)->assertJsonPath('error.details.reason', 'row_policy_baseline_stale');
        $this->assertSame('orders', DataSourceRowRule::firstOrFail()->table_name);
    }

    public function test_review_is_bound_to_input_and_active_members_at_save(): void
    {
        $input = ['rules' => $this->rules(), 'baseline' => $this->document()['baseline']];
        $review = $this->postJson($this->path.'/review', $input)->assertOk()->json('data');
        $changed = $input;
        $changed['rules'][0]['grants'][0]['values'] = ['DE'];
        $this->putJson($this->path, $changed + ['reviewToken' => $review['reviewToken']])
            ->assertStatus(409)->assertJsonPath('error.details.reason', 'row_policy_review_stale');
        $this->organization->users()->updateExistingPivot($this->member->id, ['deactivated_at' => now()]);
        $this->putJson($this->path, $input + ['reviewToken' => $review['reviewToken']])
            ->assertStatus(409)->assertJsonPath('error.details.reason', 'row_policy_baseline_stale');
        $this->assertSame(0, DataSourceRowRule::count());
    }

    public function test_admin_only_and_foreign_sources_are_not_disclosed(): void
    {
        Sanctum::actingAs($this->member);
        $this->getJson($this->path)->assertForbidden();
        $this->postJson($this->path.'/review', [])->assertForbidden();
        $this->postJson($this->path.'/preview', [])->assertForbidden();
        $this->putJson($this->path, [])->assertForbidden();
        Sanctum::actingAs($this->owner);
        $otherOrg = Organization::create(['name' => 'Other', 'slug' => 'other']);
        $foreign = $this->dataSource(['organization_id' => $otherOrg->id]);
        $this->getJson('/api/v1/datasources/'.$foreign->ulid.'/row-policy')->assertNotFound();
        $this->organization->users()->updateExistingPivot($this->owner->id, ['role' => 'editor']);
        $this->getJson($this->path)->assertForbidden();
    }

    private function previewInput(?array $rules = null): array
    {
        $input = ['rules' => $rules ?? $this->rules(), 'baseline' => $this->document()['baseline']];
        $review = $this->postJson($this->path.'/review', $input)->assertOk()->json('data');

        return $input + ['reviewToken' => $review['reviewToken'], 'person' => $this->member->ulid, 'tableIndex' => 0];
    }

    public function test_preview_executes_the_reviewed_filter_without_saving_or_impersonating(): void
    {
        $before = $this->source->fresh()->getAttributes();
        $input = $this->previewInput();
        $result = $this->postJson($this->path.'/preview', $input)->assertOk()->assertJsonPath('data.mode', 'filtered')->json('data');
        $this->assertSame([[1, 'José Álvarez', 'BR']], $result['rows']);
        $this->assertSame(1, $result['meta']['rowCount']);
        $this->assertSame($before, $this->source->fresh()->getAttributes());
        $this->assertSame(0, DataSourceRowRule::count());
        $this->assertSame(0, DataSourceRowGrant::count());
        $this->assertSame($this->owner->id, auth()->id());
        $this->assertSame($this->owner->id, QueryRun::where('source', 'policy_preview')->firstOrFail()->user_id);
        $this->assertStringNotContainsString($this->clientDbPath, json_encode($result));
        $this->assertArrayNotHasKey('sql', $result);
        $changed = $input;
        $changed['rules'][0]['grants'][0]['values'] = ['JP'];
        $this->postJson($this->path.'/preview', $changed)->assertConflict();
    }

    public function test_preview_combines_direct_and_group_grants_and_explains_empty_and_admin_results(): void
    {
        $group = AccessGroup::create(['name' => 'Japan']);
        $group->members()->attach($this->member->id, ['organization_id' => $this->organization->id]);
        $rules = $this->rules();
        $rules[0]['grants'][] = ['group' => $group->ulid, 'values' => ['JP', 'BR']];
        $input = $this->previewInput($rules);
        $result = $this->postJson($this->path.'/preview', $input)->assertOk()->json('data');
        $this->assertSame(['BR', 'JP'], array_column($result['rows'], 2));
        $other = User::factory()->create();
        $this->organization->users()->attach($other->id, ['role' => 'viewer']);
        $this->postJson($this->path.'/preview', $input)->assertConflict();
        $input = $this->previewInput($rules);
        $input['person'] = $other->ulid;
        $this->postJson($this->path.'/preview', $input)->assertOk()->assertJsonPath('data.mode', 'no_assignment')->assertJsonPath('data.rows', []);
        $input['person'] = $this->owner->ulid;
        $this->postJson($this->path.'/preview', $input)->assertOk()->assertJsonPath('data.mode', 'administrator')->assertJsonCount(4, 'data.rows');
        $group->members()->detach($this->member->id);
        $this->postJson($this->path.'/preview', $input)->assertConflict();
    }

    public function test_preview_cannot_grant_resource_access_or_select_foreign_inactive_people(): void
    {
        $this->source->forceFill(['restricted' => true])->save();
        $input = $this->previewInput();
        $this->postJson($this->path.'/preview', $input)->assertOk()->assertJsonPath('data.mode', 'no_resource_access')->assertJsonPath('data.rows', []);
        $this->assertSame(0, QueryRun::where('source', 'policy_preview')->count());
        $input['person'] = User::factory()->create()->ulid;
        $this->postJson($this->path.'/preview', $input)->assertUnprocessable();
        $input['person'] = $this->member->ulid;
        $this->member->forceFill(['deactivated_at' => now()])->save();
        $this->postJson($this->path.'/preview', $input)->assertConflict();
    }

    public function test_preview_caps_rows_and_refuses_unreviewed_table_indices(): void
    {
        for ($i = 5; $i <= 30; $i++) {
            $this->clientPdo->exec("INSERT INTO customers VALUES ($i, 'Extra', 'BR')");
        }
        $input = $this->previewInput([['name' => 'customers', 'schema' => 'main', 'mode' => 'all']]);
        $this->postJson($this->path.'/preview', $input)->assertOk()->assertJsonPath('data.mode', 'all')
            ->assertJsonPath('data.meta.truncated', true)->assertJsonCount(20, 'data.rows');
        $input['tableIndex'] = 1;
        $this->postJson($this->path.'/preview', $input)->assertUnprocessable();
        unset($input['reviewToken']);
        $this->postJson($this->path.'/preview', $input)->assertUnprocessable();
    }

    public function test_preview_matches_live_scoped_execution_after_the_reviewed_policy_is_saved(): void
    {
        $input = $this->previewInput();
        $preview = $this->postJson($this->path.'/preview', $input)->assertOk()->json('data.rows');
        $this->putJson($this->path, $input)->assertOk();
        // Activation remains internal; compare the real resolver/permit path.
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
        Sanctum::actingAs($this->member);
        $access = app(RowAccessResolver::class)->resolve($this->source);
        $query = (new ScopedTableCompiler('sqlite'))->preview($access->scope, 'customers', 20);
        $actual = app(QueryRunner::class)->run($this->source, $query->sql, $query->bindings,
            ['row_permit' => RowQueryPermit::issue($access, $query)]);
        $this->assertSame($preview, $actual['rows']);
    }

    public function test_preview_discards_rows_when_selected_membership_changes_during_execution(): void
    {
        $input = $this->previewInput();
        $this->app->instance(QueryRunner::class, new class($this->member) extends QueryRunner
        {
            public function __construct(private User $member)
            {
                parent::__construct();
            }

            public function run(DataSource $source, string $sql, array $bindings = [], array $context = []): array
            {
                $result = parent::run($source, $sql, $bindings, $context);
                if (($context['source'] ?? '') === 'policy_preview') {
                    $this->member->forceFill(['deactivated_at' => now()])->save();
                }

                return $result;
            }
        });
        $this->postJson($this->path.'/preview', $input)->assertConflict()->assertJsonMissingPath('data.rows');
    }

    public function test_subjects_are_tenant_bound_and_baseline_is_required(): void
    {
        $this->postJson($this->path.'/review', ['rules' => []])->assertUnprocessable();
        $otherOrg = Organization::create(['name' => 'Other', 'slug' => 'other']);
        $foreign = new AccessGroup(['name' => 'Other']);
        $foreign->forceFill(['organization_id' => $otherOrg->id])->save();
        $rules = $this->rules();
        $rules[0]['grants'] = [['group' => $foreign->ulid, 'values' => ['BR']]];
        $this->postJson($this->path.'/review', ['rules' => $rules, 'baseline' => $this->document()['baseline']])->assertUnprocessable();
        $this->assertSame(0, DataSourceRowGrant::count());
    }

    public function test_offline_load_can_revoke_rules_without_opening_the_database_again(): void
    {
        DataSourceRowRule::create(['data_source_id' => $this->source->id, 'table_name' => 'customers', 'mode' => 'all']);
        $this->mock(QueryRunner::class)->shouldReceive('introspect')->once()->andThrow(new RuntimeException('private host and credentials'));
        $document = $this->document();
        $this->assertFalse($document['schemaAvailable']);
        $this->assertSame([], $document['tables']);
        $this->assertCount(1, $document['rules']);
        $this->assertStringNotContainsString('private host', json_encode($document));
        $input = ['rules' => [], 'baseline' => $document['baseline']];
        $review = $this->postJson($this->path.'/review', $input)->assertOk()->json('data');
        $this->putJson($this->path, $input + ['reviewToken' => $review['reviewToken']])->assertOk();
        $this->assertSame(0, DataSourceRowRule::count());
    }

    public function test_large_integer_keys_are_sent_as_strings_and_inactive_members_remain_visible(): void
    {
        $rule = DataSourceRowRule::create(['data_source_id' => $this->source->id, 'table_name' => 'orders', 'mode' => 'filter', 'column_name' => 'customer_id']);
        DataSourceRowGrant::create(['row_rule_id' => $rule->id, 'user_id' => $this->member->id, 'allowed_values' => [9007199254740993]]);
        $this->organization->users()->updateExistingPivot($this->member->id, ['deactivated_at' => now()]);
        $document = $this->document();
        $this->assertSame(['9007199254740993'], $document['rules'][0]['grants'][0]['values']);
        $this->assertFalse(collect($document['members'])->firstWhere('ulid', $this->member->ulid)['active']);
    }
}
