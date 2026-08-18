<?php

namespace Tests\Feature\SemanticCode;

use App\Exceptions\ApiException;
use App\Models\Collection;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Services\Semantic\Code\ModelBundle;
use App\Services\Semantic\Code\ModelImporter;
use App\Services\Semantic\Code\ModelPlan;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\DatasetWriter;
use App\Support\ErrorCodes;
use App\Support\TenantContext;

/**
 * The import half: the dry-run diff, the prune flag, the transaction boundary,
 * and every way a file can be refused.
 */
class ModelImportTest extends ModelCodeTestCase
{
    /** Export the acting organization's models into $dir. */
    private function exportTo(string $dir): void
    {
        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $dir])
            ->assertExitCode(0);
    }

    private function plan(string $dir, Organization $organization, bool $prune = false): ModelPlan
    {
        return app(ModelImporter::class)->plan($organization, ModelBundle::read($dir), $prune);
    }

    private function statuses(ModelPlan $plan): array
    {
        $statuses = [];
        foreach ($plan->entries as $entry) {
            $statuses[$entry->model] = $entry->status;
        }
        ksort($statuses);

        return $statuses;
    }

    private function edit(string $dir, string $slug, callable $mutate): void
    {
        $path = $dir.'/models/'.$slug.'.yaml';
        file_put_contents($path, $mutate((string) file_get_contents($path)));
    }

    public function test_dry_run_reports_every_category_and_writes_nothing(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition());
        $this->makeDataset($dataSource, 'untouched', $this->fullDefinition());
        $this->exportTo($this->dir());

        // `sales` gains a metric → updated. `paid-orders` is deleted from the
        // directory → unmanaged. A brand-new file → created. `untouched` is
        // byte-identical → unchanged. A broken file → conflict.
        $this->edit($this->dir(), 'sales', fn (string $yaml) => $yaml."  - name: avg_ticket\n    agg: avg\n    field: total\n");
        unlink($this->dir().'/models/paid-orders.yaml');
        copy($this->dir().'/models/untouched.yaml', $this->dir().'/models/fresh.yaml');
        $this->edit($this->dir(), 'fresh', fn (string $yaml) => str_replace('model: untouched', 'model: fresh', $yaml));
        $this->edit($this->dir(), 'untouched', fn (string $yaml) => $yaml); // no-op, keeps it unchanged
        file_put_contents($this->dir().'/models/broken.yaml', "version: 1\nmodel: broken\nname: Broken\nsource: client-sqlite\nstatus: draft\nprimary: o\ntables:\n  - alias: o\n    table: orders\nfields:\n  - name: bad\n    type: number\n    expression: total * *\n");

        $plan = $this->plan($this->dir(), $this->organization);

        $this->assertSame([
            'broken' => ModelPlan::CONFLICT,
            'fresh' => ModelPlan::CREATED,
            'paid-orders' => ModelPlan::UNMANAGED,
            'sales' => ModelPlan::UPDATED,
            'untouched' => ModelPlan::UNCHANGED,
        ], $this->statuses($plan));

        // The update names what moved, and only names it.
        $sales = $plan->of(ModelPlan::UPDATED)[0];
        $this->assertSame([['section' => 'metrics', 'added' => ['avg_ticket']]], $sales->changes);

        // The conflict keeps the ORIGINAL error vocabulary.
        $broken = $plan->of(ModelPlan::CONFLICT)[0];
        $this->assertSame(ErrorCodes::DATASET_INVALID_EXPRESSION, $broken->error['code']);

        // Nothing was written by planning.
        $this->assertSame(3, Dataset::query()->count());

        // …and the command with --dry-run leaves it that way, exiting 1
        // because a file in the directory cannot be applied.
        $this->artisan('mad-dash:import', [
            'dir' => $this->dir(), '--org' => $this->organization->slug, '--dry-run' => true,
        ])->assertExitCode(1);

        $this->assertSame(3, Dataset::query()->count());
    }

    public function test_apply_creates_updates_and_leaves_unmanaged_models_alone(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'keep-me', $this->sqlDefinition());
        $this->exportTo($this->dir());

        unlink($this->dir().'/models/keep-me.yaml');
        $this->edit($this->dir(), 'sales', fn (string $yaml) => str_replace('name: Sales', 'name: Sales (renamed)', $yaml));
        copy($this->dir().'/models/sales.yaml', $this->dir().'/models/sales-copy.yaml');
        $this->edit($this->dir(), 'sales-copy', fn (string $yaml) => str_replace(
            ['model: sales', 'name: Sales (renamed)'],
            ['model: sales-copy', 'name: Sales copy'],
            $yaml,
        ));

        $this->artisan('mad-dash:import', ['dir' => $this->dir(), '--org' => $this->organization->slug])
            ->assertExitCode(0);

        $this->assertSame('Sales (renamed)', Dataset::where('slug', 'sales')->first()->name);
        $this->assertNotNull(Dataset::where('slug', 'sales-copy')->first());
        $this->assertNotNull(Dataset::where('slug', 'keep-me')->first(), 'No file must never mean "delete".');
    }

    public function test_prune_is_behind_the_flag_and_soft_deletes(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'obsolete', $this->sqlDefinition());
        $this->exportTo($this->dir());
        unlink($this->dir().'/models/obsolete.yaml');

        // Without the flag: reported, untouched.
        $this->artisan('mad-dash:import', ['dir' => $this->dir(), '--org' => $this->organization->slug])
            ->assertExitCode(0);
        $this->assertNotNull(Dataset::where('slug', 'obsolete')->first());

        // Declining the confirmation aborts without writing.
        $this->artisan('mad-dash:import', [
            'dir' => $this->dir(), '--org' => $this->organization->slug, '--prune' => true,
        ])
            ->expectsConfirmation('--prune will move 1 model(s) to the trash. Continue?', 'no')
            ->assertExitCode(1);
        $this->assertNotNull(Dataset::where('slug', 'obsolete')->first());

        // Confirming it: moved to the trash, restorable — never a hard delete.
        $this->artisan('mad-dash:import', [
            'dir' => $this->dir(), '--org' => $this->organization->slug, '--prune' => true,
        ])
            ->expectsConfirmation('--prune will move 1 model(s) to the trash. Continue?', 'yes')
            ->assertExitCode(0);

        $this->assertNull(Dataset::where('slug', 'obsolete')->first());
        $this->assertNotNull(Dataset::withTrashed()->where('slug', 'obsolete')->first());
    }

    public function test_a_failure_midway_through_the_apply_rolls_the_whole_import_back(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());

        // Three files, none of which exist in the target organization yet.
        foreach (['alpha', 'beta', 'gamma'] as $slug) {
            copy($this->dir().'/models/sales.yaml', $this->dir().'/models/'.$slug.'.yaml');
            $this->edit($this->dir(), $slug, fn (string $yaml) => str_replace('model: sales', 'model: '.$slug, $yaml));
        }
        unlink($this->dir().'/models/sales.yaml');

        $target = $this->otherOrganization();
        app(TenantContext::class)->set($target);
        DataSource::create([
            'name' => 'Client SQLite', 'engine' => 'sqlite', 'mode' => 'direct',
            'database' => $this->clientDbPath, 'read_only' => true,
        ]);
        app(TenantContext::class)->clear();

        // The SECOND create explodes. Everything before it must disappear.
        $this->app->bind(DatasetWriter::class, fn ($app) => new class($app->make(DatasetValidator::class)) extends DatasetWriter
        {
            private int $calls = 0;

            public function create(DataSource $dataSource, array $data, ?int $createdBy = null): Dataset
            {
                if (++$this->calls === 2) {
                    throw new ApiException(ErrorCodes::INTERNAL_ERROR, 'the disk caught fire', 500);
                }

                return parent::create($dataSource, $data, $createdBy);
            }
        });

        $importer = app(ModelImporter::class);
        $plan = $importer->plan($target, ModelBundle::read($this->dir()));
        $this->assertSame(3, $plan->counts()[ModelPlan::CREATED]);

        try {
            $importer->apply($target, $plan);
            $this->fail('The import should have failed.');
        } catch (ApiException $exception) {
            $this->assertSame(ErrorCodes::INTERNAL_ERROR, $exception->errorCode);
        }

        $this->assertSame(
            0,
            Dataset::withoutGlobalScope('organization')->where('organization_id', $target->id)->count(),
            'A half-applied directory is a state nobody reviewed.',
        );
    }

    public function test_an_unknown_format_version_is_refused_rather_than_guessed_at(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        $this->edit($this->dir(), 'sales', fn (string $yaml) => str_replace('version: 1', 'version: 2', $yaml));

        $plan = $this->plan($this->dir(), $this->organization);
        $conflict = $plan->of(ModelPlan::CONFLICT)[0];

        $this->assertSame(ErrorCodes::VALIDATION_FAILED, $conflict->error['code']);
        $this->assertSame('unsupported_version', $conflict->error['details']['reason']);
        $this->assertStringContainsString('version 2', $conflict->error['message']);
    }

    public function test_a_document_without_a_version_is_refused_too(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        $this->edit($this->dir(), 'sales', fn (string $yaml) => str_replace("version: 1\n", '', $yaml));

        $conflict = $this->plan($this->dir(), $this->organization)->of(ModelPlan::CONFLICT)[0];
        $this->assertSame('missing_version', $conflict->error['details']['reason']);
    }

    public function test_malformed_yaml_and_unknown_keys_speak_the_existing_error_vocabulary(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());

        file_put_contents($this->dir().'/models/torn.yaml', "version: 1\nmodel: torn\n  name: [oops\n");
        $this->edit($this->dir(), 'sales', fn (string $yaml) => str_replace('semantic_type:', 'semanticType:', $yaml));

        $plan = $this->plan($this->dir(), $this->organization);
        $errors = [];
        foreach ($plan->of(ModelPlan::CONFLICT) as $entry) {
            $errors[$entry->model] = $entry->error;
        }

        $this->assertSame(ErrorCodes::VALIDATION_FAILED, $errors['torn']['code']);
        $this->assertSame('malformed_yaml', $errors['torn']['details']['reason']);
        $this->assertIsInt($errors['torn']['details']['line']);

        $this->assertSame(ErrorCodes::VALIDATION_FAILED, $errors['sales']['code']);
        $this->assertContains('semanticType', $errors['sales']['details']['unknown']);
        $this->assertSame('semantic_type', $errors['sales']['details']['suggestion']);
    }

    public function test_an_unknown_field_in_a_metric_keeps_its_suggestion(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        $this->edit($this->dir(), 'sales', fn (string $yaml) => str_replace('field: total', 'field: totl', $yaml));

        $conflict = $this->plan($this->dir(), $this->organization)->of(ModelPlan::CONFLICT)[0];

        $this->assertSame(ErrorCodes::DATASET_UNKNOWN_FIELD, $conflict->error['code']);
        $this->assertSame('total', $conflict->error['details']['suggestion']);
    }

    public function test_two_files_claiming_the_same_model_slug_conflict(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        copy($this->dir().'/models/sales.yaml', $this->dir().'/models/zz-duplicate.yaml');

        $plan = $this->plan($this->dir(), $this->organization);
        $conflict = $plan->of(ModelPlan::CONFLICT)[0];

        $this->assertSame('duplicate_model', $conflict->error['details']['reason']);
        $this->assertSame('models/zz-duplicate.yaml', $conflict->file);
    }

    public function test_a_slug_held_by_a_trashed_model_is_a_conflict_not_a_silent_overwrite(): void
    {
        $dataSource = $this->dataSource();
        $dataset = $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        $dataset->delete();

        $conflict = $this->plan($this->dir(), $this->organization)->of(ModelPlan::CONFLICT)[0];
        $this->assertSame('slug_in_trash', $conflict->error['details']['reason']);
    }

    public function test_connections_that_slugify_alike_get_stable_distinct_slugs(): void
    {
        $first = $this->dataSource(['name' => 'Client SQLite']);
        $second = $this->dataSource(['name' => 'client sqlite']);

        $this->makeDataset($first, 'one', $this->fullDefinition());
        $this->makeDataset($second, 'two', $this->fullDefinition());
        $this->exportTo($this->dir());

        $this->assertStringContainsString(
            'source: client-sqlite'."\n",
            (string) file_get_contents($this->dir().'/models/one.yaml'),
        );
        $this->assertStringContainsString(
            'source: client-sqlite-2'."\n",
            (string) file_get_contents($this->dir().'/models/two.yaml'),
        );

        // …and both resolve back to the connection they came from.
        $plan = $this->plan($this->dir(), $this->organization);
        $this->assertSame(['one' => ModelPlan::UNCHANGED, 'two' => ModelPlan::UNCHANGED], $this->statuses($plan));
    }

    public function test_an_unresolvable_connection_is_a_conflict_and_lists_what_exists(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        $this->edit($this->dir(), 'sales', fn (string $yaml) => str_replace('source: client-sqlite', 'source: warehouse', $yaml));

        $conflict = $this->plan($this->dir(), $this->organization)->of(ModelPlan::CONFLICT)[0];

        $this->assertSame('unknown_source', $conflict->error['details']['reason']);
        $this->assertSame(['client-sqlite'], $conflict->error['details']['available']);
    }

    public function test_moving_a_model_to_another_connection_is_refused(): void
    {
        $first = $this->dataSource(['name' => 'Client SQLite']);
        $this->dataSource(['name' => 'Warehouse']);
        $this->makeDataset($first, 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        $this->edit($this->dir(), 'sales', fn (string $yaml) => str_replace('source: client-sqlite', 'source: warehouse', $yaml));

        $conflict = $this->plan($this->dir(), $this->organization)->of(ModelPlan::CONFLICT)[0];
        $this->assertSame('source_change_unsupported', $conflict->error['details']['reason']);
    }

    public function test_a_connection_can_also_be_named_outright(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        $this->edit($this->dir(), 'sales', fn (string $yaml) => str_replace('source: client-sqlite', "source: 'Client SQLite'", $yaml));

        // Resolves to the same connection, so nothing changed.
        $this->assertSame(['sales' => ModelPlan::UNCHANGED], $this->statuses($this->plan($this->dir(), $this->organization)));
    }

    public function test_a_missing_folder_is_created_but_a_missing_connection_never_is(): void
    {
        $dataSource = $this->dataSource();
        $collection = Collection::create(['name' => 'Vendas BR', 'slug' => 'vendas-br']);
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition(), [
            'collection_id' => $collection->id,
        ]);
        $this->exportTo($this->dir());

        $this->assertStringContainsString(
            'collection: vendas-br',
            (string) file_get_contents($this->dir().'/models/sales.yaml'),
        );

        $target = $this->otherOrganization();
        app(TenantContext::class)->set($target);
        DataSource::create([
            'name' => 'Client SQLite', 'engine' => 'sqlite', 'mode' => 'direct',
            'database' => $this->clientDbPath, 'read_only' => true,
        ]);
        app(TenantContext::class)->clear();

        $importer = app(ModelImporter::class);
        $importer->apply($target, $importer->plan($target, ModelBundle::read($this->dir())));

        $created = Collection::withoutGlobalScope('organization')
            ->where('organization_id', $target->id)->where('slug', 'vendas-br')->first();

        $this->assertNotNull($created);
        $this->assertSame('Vendas Br', $created->name, 'A folder carries no configuration — only a name derived from its slug.');
    }

    public function test_an_index_that_drifted_is_a_warning_not_a_failure(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());

        copy($this->dir().'/models/sales.yaml', $this->dir().'/models/extra.yaml');
        $this->edit($this->dir(), 'extra', fn (string $yaml) => str_replace('model: sales', 'model: extra', $yaml));

        $plan = $this->plan($this->dir(), $this->organization);

        $this->assertFalse($plan->hasConflicts());
        $this->assertSame('index_drift', $plan->warnings[0]['code']);
    }

    public function test_import_refuses_a_directory_that_does_not_exist(): void
    {
        $this->actingAsOrgUser();

        $this->artisan('mad-dash:import', [
            'dir' => $this->workspace.'/nope', '--org' => $this->organization->slug,
        ])->assertExitCode(2);
    }
}
