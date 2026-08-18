<?php

namespace Tests\Feature\SemanticCode;

use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Services\Materialization\DatasetMaterialization;
use App\Services\Semantic\DatasetWriter;
use Tests\ClientDatabaseTestCase;

/**
 * Shared fixtures for the models-as-code suite.
 *
 * The "full" model is deliberately the hardest one the format has to carry:
 * three tables, a to-one and a to-many join with cardinality and uniqueness
 * keys, a calculated field over another calculated field, semantic types with
 * format options, a filtered metric, a duplication-immune metric, and
 * materialization configured. If it round-trips, the simple ones do.
 */
abstract class ModelCodeTestCase extends ClientDatabaseTestCase
{
    protected string $workspace = '';

    protected function setUp(): void
    {
        parent::setUp();

        $this->workspace = sys_get_temp_dir().'/mad-dash-code-'.bin2hex(random_bytes(6));
        mkdir($this->workspace, 0o755, true);
    }

    protected function tearDown(): void
    {
        $this->rmdir($this->workspace);

        parent::tearDown();
    }

    protected function dir(string $name = 'out'): string
    {
        return $this->workspace.'/'.$name;
    }

    protected function rmdir(string $path): void
    {
        if (! is_dir($path)) {
            @unlink($path);

            return;
        }

        foreach (scandir($path) ?: [] as $entry) {
            if ($entry !== '.' && $entry !== '..') {
                $this->rmdir($path.'/'.$entry);
            }
        }

        @rmdir($path);
    }

    /** Table-mode model: joins + cardinality + keys + calculated fields. */
    protected function fullDefinition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => 'id'],
                ['alias' => 'c', 'name' => 'customers', 'key' => ['id']],
                ['alias' => 'i', 'name' => 'order_items', 'key' => ['id']],
            ],
            'joins' => [
                [
                    'left' => 'o', 'right' => 'c', 'type' => 'left', 'cardinality' => 'one',
                    'on' => [['left' => 'customer_id', 'right' => 'id']],
                ],
                [
                    'left' => 'o', 'right' => 'i', 'type' => 'left', 'cardinality' => 'many',
                    'on' => [['left' => 'id', 'right' => 'order_id']],
                ],
            ],
            'fields' => [
                ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                [
                    'name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total',
                    'semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL', 'decimals' => 2, 'compact' => false],
                ],
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country', 'semanticType' => 'country'],
                ['name' => 'product', 'label' => 'Product', 'type' => 'string', 'table' => 'i', 'column' => 'product'],
                ['name' => 'qty', 'label' => 'Quantity', 'type' => 'number', 'table' => 'i', 'column' => 'qty', 'semanticType' => 'quantity'],
                ['name' => 'total_with_tax', 'label' => 'Total with tax', 'type' => 'number', 'expression' => 'total * 1.1'],
                ['name' => 'net_total', 'label' => 'Net total', 'type' => 'number', 'expression' => 'round(coalesce(total_with_tax, 0) - 5, 2)'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                [
                    'name' => 'paid_revenue', 'label' => 'Paid revenue', 'agg' => 'sum', 'field' => 'total',
                    'filter' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
                ],
                ['name' => 'orders_count', 'agg' => 'count', 'field' => '*'],
                ['name' => 'biggest', 'label' => 'Biggest order', 'agg' => 'max', 'field' => 'total'],
                ['name' => 'buyers', 'label' => 'Buyers', 'agg' => 'countDistinct', 'field' => 'country'],
            ],
        ];
    }

    /** SQL-mode model with an optional param. */
    protected function sqlDefinition(): array
    {
        return [
            'base' => 'sql',
            'sql' => "SELECT o.id AS id, o.total AS total, o.order_date AS order_date, c.country AS country\n"
                ."FROM orders o JOIN customers c ON c.id = o.customer_id\n"
                ."WHERE o.status = 'paid' AND (:country IS NULL OR c.country = :country)",
            'params' => [
                ['name' => 'country', 'type' => 'string', 'default' => null, 'required' => false],
            ],
            'fields' => [
                ['name' => 'id', 'label' => 'Order id', 'type' => 'number', 'column' => 'id'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'column' => 'total'],
                ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'column' => 'order_date'],
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'column' => 'country'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
            ],
        ];
    }

    /**
     * Saved through DatasetWriter, exactly like the model builder does, so the
     * stored definition is the NORMALIZED one a real installation holds.
     */
    protected function makeDataset(DataSource $dataSource, string $slug, array $definition, array $overrides = []): Dataset
    {
        return app(DatasetWriter::class)->create($dataSource, array_merge([
            'name' => ucfirst(str_replace('-', ' ', $slug)),
            'slug' => $slug,
            'definition' => $definition,
            'status' => 'active',
        ], $overrides));
    }

    /** Configure daily persistence on a dataset (config half only). */
    protected function materialize(Dataset $dataset): Dataset
    {
        $dataset->materialization = DatasetMaterialization::of($dataset)->withConfig([
            'mode' => 'table',
            'schedule' => ['kind' => 'daily', 'hour' => 5, 'timezone' => 'America/Sao_Paulo'],
        ])->toStorageArray();
        $dataset->saveQuietly();

        return $dataset->refresh();
    }

    /** A second, empty organization to import into. */
    protected function otherOrganization(string $slug = 'target'): Organization
    {
        return Organization::create(['name' => 'Target', 'slug' => $slug]);
    }
}
