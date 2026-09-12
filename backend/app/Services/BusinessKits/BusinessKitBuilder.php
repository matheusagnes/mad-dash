<?php

namespace App\Services\BusinessKits;

use App\Exceptions\ApiException;
use App\Models\BrowseTable;
use App\Models\Dashboard;
use App\Models\DataSource;
use App\Models\User;
use App\Services\Browse\TableModelBuilder;
use App\Services\Browse\XrayPlanner;
use App\Services\Dashboards\DashboardService;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\DatasetWriter;
use App\Services\Widgets\WidgetWriter;
use App\Support\ErrorCodes;
use Illuminate\Support\Facades\DB;

/** Explicit business recipes over a single table, using ordinary editable models and cards. */
class BusinessKitBuilder
{
    public const KITS = ['sales', 'receivables', 'operations'];

    public function __construct(
        private readonly TableModelBuilder $tables,
        private readonly DatasetValidator $validator,
        private readonly DatasetWriter $datasets,
        private readonly WidgetWriter $widgets,
        private readonly DashboardService $dashboards,
        private readonly XrayPlanner $layout,
    ) {}

    /** Cached schema only; no customer query and no model creation. */
    public function fields(BrowseTable $table): array
    {
        return array_map(fn (array $field) => [
            'name' => $field['name'], 'label' => $field['label'], 'type' => $field['type'],
        ], $this->tables->definition($table)['fields']);
    }

    /** Validate all mappings before writes. Canonical aliases prevent field/metric collisions. */
    public function plan(BrowseTable $table, array $data): array
    {
        $available = array_column($this->tables->definition($table)['fields'], null, 'name');
        $fields = [];
        foreach (['date', 'value', 'group', 'status'] as $slot) {
            $name = $data['mapping'][$slot] ?? null;
            if ($name === null && in_array($slot, ['group', 'status'], true)) {
                continue;
            }
            $field = $available[$name ?? ''] ?? null;
            $types = match ($slot) {
                'date' => ['date', 'datetime'],
                'value' => ['number'],
                'status' => ['string'],
                default => ['string', 'boolean', 'number'],
            };
            if ($field === null || ! in_array($field['type'], $types, true)) {
                throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Choose a compatible column for each required field.', 422, ['field' => 'mapping.'.$slot]);
            }
            $mapped = array_intersect_key($field, array_flip(['type', 'table', 'column', 'label']));
            $mapped['name'] = 'kit_'.$slot;
            if ($slot === 'value' && $data['kit'] !== 'operations' && isset($data['currency'])) {
                $mapped['semanticType'] = 'currency';
                $mapped['formatOptions'] = ['currency' => $data['currency'], 'decimals' => 2];
            }
            $fields[] = $mapped;
        }

        $labels = array_merge([
            'count' => 'Records', 'sum' => 'Total', 'avg' => 'Average', 'kpis' => 'Indicators',
            'trend' => 'Monthly trend', 'breakdown' => 'By category', 'detail' => 'Daily summary',
        ], $data['labels'] ?? []);
        $metrics = [
            ['name' => 'kit_count', 'label' => $labels['count'], 'agg' => 'count', 'field' => '*'],
            ['name' => 'kit_sum', 'label' => $labels['sum'], 'agg' => 'sum', 'field' => 'kit_value'],
            ['name' => 'kit_avg', 'label' => $labels['avg'], 'agg' => 'avg', 'field' => 'kit_value'],
        ];
        $definition = $this->validator->validate([
            'primary' => 't', 'tables' => [['alias' => 't', 'name' => $table->table_name]],
            'joins' => [], 'fields' => $fields, 'metrics' => $metrics,
        ], $table->dataSource->engine);
        $filters = $data['kit'] === 'receivables'
            ? [['field' => 'kit_value', 'op' => '>', 'value' => 0]] : [];
        if (isset($data['mapping']['status'])) {
            if (! isset($data['statusValue']) || trim((string) $data['statusValue']) === '') {
                throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'Provide the exact status value to include.', 422, ['field' => 'statusValue']);
            }
            $filters[] = ['field' => 'kit_status', 'op' => '=', 'value' => $data['statusValue']];
        }
        $primary = $data['kit'] === 'operations' ? 'kit_count' : 'kit_sum';
        $kpis = $data['kit'] === 'operations' ? ['kit_count', 'kit_avg'] : ['kit_count', 'kit_sum', 'kit_avg'];
        $metricLabels = array_column($metrics, 'label', 'name');
        $card = fn (string $name, string $type, array $query, array $map, int $h) => [
            'name' => $name, 'w' => 12, 'h' => $h,
            'spec' => [
                'query' => $query + ['filters' => $filters], 'params' => [], 'map' => $map,
                'display' => ['type' => $type, 'style' => ['title' => $name]],
            ],
        ];
        $cards = [
            $card($labels['kpis'], 'kpis', ['dimensions' => [], 'metrics' => $kpis], [
                'items' => array_map(fn ($metric) => ['label' => $metricLabels[$metric], 'col' => $metric], $kpis),
            ], 2),
            $card($labels['trend'], 'area', [
                'dimensions' => [['field' => 'kit_date', 'bucket' => 'month']], 'metrics' => [$primary],
                'orderBy' => [['ref' => 'kit_date', 'dir' => 'asc']],
            ], ['xCol' => 'kit_date', 'series' => [['name' => $metricLabels[$primary], 'col' => $primary, 'area' => true]]], 4),
        ];
        if (isset($data['mapping']['group'])) {
            $breakdown = $data['kit'] === 'operations' ? 'kit_avg' : $primary;
            $cards[] = $card($labels['breakdown'], 'bar', [
                'dimensions' => [['field' => 'kit_group']], 'metrics' => [$breakdown],
                'orderBy' => [['ref' => $breakdown, 'dir' => 'desc']], 'limit' => 10,
            ], ['labelCol' => 'kit_group', 'valueCol' => $breakdown], 4);
        }
        $cards[] = $card($labels['detail'], 'table', [
            'dimensions' => [['field' => 'kit_date', 'bucket' => 'day']], 'metrics' => $kpis,
            'orderBy' => [['ref' => 'kit_date', 'dir' => 'desc']], 'limit' => 50,
        ], [], 5);

        foreach ($cards as &$generated) {
            $generated['spec']['display']['style']['readerNotes'] = KitReaderNotes::build(
                $generated['spec'], $definition, $data['locale'] ?? 'en', $data['readerSource'] ?? null,
            );
        }
        unset($generated);

        return ['definition' => $definition, 'cards' => $cards];
    }

    /** One atomic draft: failed validation/writes cannot leave a partial kit behind. */
    public function create(DataSource $source, BrowseTable $table, User $user, array $data): Dashboard
    {
        $plan = $this->plan($table, $data);

        return DB::transaction(function () use ($source, $user, $data, $plan) {
            $dataset = $this->datasets->create($source, [
                'name' => $data['name'], 'description' => $data['description'] ?? null,
                'definition' => $plan['definition'],
            ], $user->id);
            $ulids = [];
            foreach ($plan['cards'] as $card) {
                $ulids[] = $this->widgets->create([
                    'name' => $card['name'], 'kind' => 'model', 'spec' => $card['spec'],
                    'datasetUlid' => $dataset->ulid, 'dataSourceUlid' => $source->ulid,
                ], $user->id)->ulid;
            }
            $dashboard = $this->dashboards->create([
                'name' => $data['name'], 'description' => $data['description'] ?? null,
            ], $user->id);

            return $this->dashboards->update($dashboard, [
                'layout' => ['tabs' => [], 'items' => $this->layout->layout($plan['cards'], $ulids)],
            ]);
        });
    }
}
