<?php

namespace App\Services\Widgets;

use App\Models\Widget;

/**
 * Renders an UNSAVED widget spec (the builder's live preview and the AI
 * assistant's dry-run). Same validation and pipeline as a saved render, on a
 * transient Widget instance — nothing is persisted; the audit row carries
 * widget_id null and source 'preview', capped at the preview row limit.
 *
 * AD-HOC SOURCE (additive). `table` — a table of the given data source, with
 * no dataset at all — makes the previewer synthesize a transient model over
 * that table ({@see AdhocDatasetFactory}) and run the ordinary kind=model
 * path. It powers ad-hoc exploration ("ask without saving") off a raw
 * connection; every existing caller, which sends `datasetUlid` or neither,
 * is unaffected.
 */
class WidgetPreviewer
{
    public function __construct(
        private readonly WidgetWriter $writer,
        private readonly WidgetSpecValidator $specValidator,
        private readonly WidgetRenderer $renderer,
        private readonly AdhocDatasetFactory $adhoc = new AdhocDatasetFactory,
    ) {}

    /**
     * @param  array{kind: string, spec: array, dataSourceUlid?: string, datasetUlid?: ?string, table?: ?string, params?: array}  $data
     * @param  array<string, mixed>  $context  renderer context (source, user, user_id)
     * @return array{block: array, columns: array, meta: array}
     */
    public function preview(array $data, array $context): array
    {
        // Tenant scope applies — a cross-tenant ulid is a 404.
        $dataset = isset($data['datasetUlid']) && $data['datasetUlid'] !== null
            ? $this->writer->findDataset($data['datasetUlid'])
            : null;
        $dataSource = isset($data['dataSourceUlid'])
            ? $this->writer->findDataSource($data['dataSourceUlid'])
            : $dataset?->dataSource;

        // A saved dataset always wins: `table` only applies when the question
        // is asked straight off a connection.
        $table = isset($data['table']) && is_string($data['table']) ? trim($data['table']) : '';
        if ($dataset === null && $table !== '' && $dataSource !== null) {
            $dataset = $this->adhoc->forTable($dataSource, $table, [
                'user_id' => $context['user_id'] ?? null,
            ]);
        }

        $this->writer->assertConsistentSource(
            $dataset,
            $dataSource,
            'The dataset\'s data source no longer exists.',
        );

        $this->specValidator->validate($data['spec'], $data['kind'], $dataSource->engine, $dataset);

        $widget = new Widget(['kind' => $data['kind'], 'spec' => $data['spec']]);
        $widget->setRelation('dataSource', $dataSource);
        $widget->setRelation('dataset', $dataset);

        $result = $this->renderer->render($widget, $data['params'] ?? [], $context + ['source' => 'preview']);

        WidgetRenderer::assertNoSqlKey($result);

        return [
            'block' => $result['block'],
            'columns' => $result['columns'],
            'meta' => $result['meta'],
        ];
    }
}
