<?php

namespace App\Services\Onboarding;

use App\Models\BrowseTable;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\User;
use App\Services\Access\AccessPolicy;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Browse\XrayPlanner;
use App\Services\BusinessKits\BusinessKitBuilder;
use App\Services\BusinessKits\KitReaderNotes;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Dashboards\DashboardService;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\DatabaseManager\SqlitePathGuard;
use App\Services\Semantic\DatasetWriter;
use App\Services\Widgets\WidgetWriter;
use App\Support\TenantContext;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use PDO;
use Throwable;

/** A real, editable small-business example. Reopening never rewrites user content. */
class BusinessSampleInstaller
{
    public const REGISTRY = 'business_sample';

    public function __construct(
        private readonly BusinessKitBuilder $kits,
        private readonly DatasetWriter $datasets,
        private readonly WidgetWriter $widgets,
        private readonly DashboardService $dashboards,
        private readonly DashboardPublisher $publisher,
        private readonly SqlitePathGuard $sqliteGuard,
    ) {}

    /** Exact org-owned identities, independent of editable names and slugs. */
    public function existing(Organization $organization): ?array
    {
        $registry = $organization->settings[self::REGISTRY] ?? [];
        // Settings can also be edited through the workspace API. Invalid
        // metadata must not turn find() into a multi-row query or take over content.
        foreach (['source', 'model', 'dashboard'] as $key) {
            if (! is_array($registry) || ! is_int($registry[$key] ?? null) || $registry[$key] < 1) {
                return null;
            }
        }
        $dataSource = DataSource::query()->where('organization_id', $organization->id)->find($registry['source'] ?? null);
        $dataset = Dataset::query()->where('organization_id', $organization->id)->find($registry['model'] ?? null);
        $dashboard = Dashboard::query()->where('organization_id', $organization->id)->find($registry['dashboard'] ?? null);
        if (! $dataSource || ! $dataset || ! $dashboard || $dataset->data_source_id !== $dataSource->id) {
            return null;
        }

        return compact('dataSource', 'dataset', 'dashboard') + ['created' => false];
    }

    public function install(Organization $organization, User $user, string $locale = 'en'): array
    {
        app(TenantContext::class)->set($organization);
        $path = null;
        try {
            return DB::transaction(function () use ($organization, $user, $locale, &$path) {
                // Serialize two first-use requests and merge settings from the locked row.
                $locked = Organization::query()->lockForUpdate()->findOrFail($organization->id);
                if ($existing = $this->existing($locked)) {
                    $access = app(AccessPolicy::class);
                    $access->assertDataSourceVisible($user, $existing['dataSource']);
                    $access->assertItemVisible($user, $existing['dataset']);
                    $access->assertItemVisible($user, $existing['dashboard']);
                    $this->sqliteGuard->assertAllowed($existing['dataSource']);

                    return $existing;
                }

                app(RowConnectionPolicy::class)->assertManagement($user);
                $labels = BusinessSampleLabels::for($locale);
                // Managed sample files follow the same configured confinement
                // root as uploads, including installs that keep data off the app disk.
                $root = (string) (config('mad-dash.security.sqlite_root') ?: storage_path('app'));
                $directory = rtrim($root, DIRECTORY_SEPARATOR).'/demo/business';
                if (! is_dir($directory)) {
                    mkdir($directory, 0755, true);
                }
                $path = $directory.'/'.Str::uuid().'.sqlite';
                $this->database($path);
                $source = new DataSource([
                    'name' => $labels['source'], 'engine' => 'sqlite', 'mode' => 'direct',
                    'database' => $path, 'read_only' => true, 'status' => 'ok', 'created_by' => $user->id,
                ]);
                $this->sqliteGuard->assertAllowed($source);
                $source->save();
                app(SchemaCache::class)->sync($source, ['source' => 'business_sample']);

                $sales = $this->plan($source, 'sales', 'orders', [
                    'date' => 'order_date', 'value' => 'total', 'group' => 'seller', 'status' => 'status',
                ], $labels['sales']);
                $receivables = $this->plan($source, 'receivables', 'receivables', [
                    'date' => 'due_date', 'value' => 'balance', 'group' => 'customer',
                ], $labels['receivables']);
                $salesModel = $this->datasets->create($source, [
                    'name' => $labels['salesModel'], 'description' => $labels['salesNote'], 'definition' => $sales['definition'],
                ], $user->id);
                $receivablesModel = $this->datasets->create($source, [
                    'name' => $labels['receivablesModel'], 'description' => $labels['receivablesNote'], 'definition' => $receivables['definition'],
                ], $user->id);

                // Monthly KPIs and seller breakdown share the exact fixed period.
                $month = [
                    ['field' => 'kit_date', 'op' => '>=', 'value' => '2026-08-01'],
                    ['field' => 'kit_date', 'op' => '<', 'value' => '2026-09-01'],
                ];
                foreach ([0, 2] as $index) {
                    $sales['cards'][$index]['spec']['query']['filters'] = [
                        ...$sales['cards'][$index]['spec']['query']['filters'], ...$month,
                    ];
                }
                $goal = [
                    'name' => $labels['goal'], 'w' => 6, 'h' => 5,
                    'spec' => [
                        'query' => ['dimensions' => [], 'metrics' => ['kit_sum'], 'filters' => $sales['cards'][1]['spec']['query']['filters']],
                        'goal' => ['field' => 'kit_date', 'from' => '2026-08-01', 'to' => '2026-08-31', 'target' => 6000],
                        'params' => [], 'display' => ['type' => 'gauge', 'style' => ['title' => $labels['goal'], 'format' => ['kind' => 'currency', 'currency' => 'BRL']]],
                    ],
                ];
                // A fictional snapshot at the start of Sep 1; due that day is not overdue.
                foreach ($receivables['cards'] as &$card) {
                    $card['spec']['query']['filters'][] = ['field' => 'kit_date', 'op' => '<', 'value' => '2026-09-01'];
                }
                unset($card);
                $sales['cards'][1]['w'] = 6;
                $sales['cards'][1]['h'] = 5;
                $sales['cards'][2]['w'] = 6;
                $sales['cards'][2]['h'] = 5;
                $receivables['cards'][2]['w'] = 6;
                $receivables['cards'][2]['h'] = 5;
                $cards = [$sales['cards'][0], $sales['cards'][1], $goal, $receivables['cards'][0], $sales['cards'][2], $receivables['cards'][2]];
                $ulids = [];
                foreach ($cards as $index => $card) {
                    $model = in_array($index, [3, 5], true) ? $receivablesModel : $salesModel;
                    $card['spec']['display']['style']['readerNotes'] = KitReaderNotes::build(
                        $card['spec'], $model->definition, $locale, $labels['source'],
                    );
                    $ulids[] = $this->widgets->create([
                        'name' => $card['name'], 'description' => $model->description,
                        'kind' => 'model', 'datasetUlid' => $model->ulid, 'spec' => $card['spec'],
                    ], $user->id)->ulid;
                }
                $dashboard = $this->dashboards->create(['name' => $labels['dashboard'], 'description' => $labels['description']], $user->id);
                $dashboard = $this->dashboards->update($dashboard, ['layout' => ['tabs' => [], 'items' => app(XrayPlanner::class)->layout($cards, $ulids)]]);
                $this->publisher->publish($dashboard, 'Business sample', $user);
                $locked->settings = array_replace($locked->settings ?? [], [self::REGISTRY => [
                    'source' => $source->id, 'model' => $salesModel->id, 'dashboard' => $dashboard->id,
                ]]);
                $locked->save();
                $organization->settings = $locked->settings;

                return ['dataSource' => $source, 'dataset' => $salesModel, 'dashboard' => $dashboard, 'created' => true];
            });
        } catch (Throwable $exception) {
            if ($path !== null && is_file($path)) {
                unlink($path);
            }
            throw $exception;
        }
    }

    private function plan(DataSource $source, string $kit, string $table, array $mapping, array $labels): array
    {
        $table = BrowseTable::query()->where('data_source_id', $source->id)->where('table_name', $table)->firstOrFail();

        return $this->kits->plan($table, [
            'kit' => $kit, 'mapping' => $mapping, 'statusValue' => 'paid', 'currency' => 'BRL', 'labels' => $labels,
        ]);
    }

    private function database(string $path): void
    {
        $pdo = new PDO('sqlite:'.$path, options: [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]);
        $pdo->beginTransaction();
        $pdo->exec('CREATE TABLE orders (order_id TEXT PRIMARY KEY, order_date DATE, seller TEXT, channel TEXT, status TEXT, total NUMERIC)');
        $insert = $pdo->prepare('INSERT INTO orders VALUES (?, ?, ?, ?, ?, ?)');
        $csv = fopen(resource_path('demo/business-sales.csv'), 'r');
        try {
            fgetcsv($csv, escape: '');
            while (($row = fgetcsv($csv, escape: '')) !== false) {
                $insert->execute($row);
            }
        } finally {
            fclose($csv);
        }
        $pdo->exec('CREATE TABLE receivables (invoice_id TEXT PRIMARY KEY, due_date DATE, customer TEXT, balance NUMERIC)');
        // Remaining balance, not invoice face value: a partial payment already reduced INV-2.
        $insert = $pdo->prepare('INSERT INTO receivables VALUES (?, ?, ?, ?)');
        foreach ([
            ['INV-1', '2026-08-10', 'Ateliê Aurora', 450],
            ['INV-2', '2026-08-20', 'Café Horizonte', 300],
            ['INV-3', '2026-08-31', 'Oficina Sol', 600],
            ['INV-4', '2026-09-01', 'Mercado Vila', 200],
            ['INV-5', '2026-09-10', 'Ateliê Aurora', 500],
            ['INV-6', '2026-08-15', 'Café Horizonte', 0],
            ['INV-7', '2026-08-18', 'Oficina Sol', -50],
        ] as $row) {
            $insert->execute($row);
        }
        $pdo->commit();
    }
}
