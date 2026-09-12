<?php

namespace App\Services\Notifications;

/**
 * Block → plain table, for the email digests.
 *
 * Email clients render charts badly or not at all (no JS, no SVG in Outlook,
 * remote images blocked by default), so a subscription digest ships the
 * TABULAR form of every widget instead of a picture — the same reduction the
 * studio's "Dados" tab and the XLSX export already use client-side
 * (frontend/src/shared/blocks/blockToRows.ts). This is the server port of
 * that function; keeping the two aligned means an emailed table matches what
 * the user sees when they open the widget.
 *
 * Everything comes out as strings: an email has no numeric cell type, and the
 * numbers are already canonical (BlockBuilder never locale-formats).
 * Types with no tabular form (callout and anything unknown) return null —
 * the mail template then shows the widget name with an empty-state note.
 */
class BlockTabulator
{
    /**
     * @param  array<string, mixed>  $block
     * @return array{headers: list<string>, rows: list<list<string>>}|null
     */
    public function tabulate(array $block): ?array
    {
        return match ((string) ($block['type'] ?? '')) {
            'table' => $this->fromTable($block),
            'kpis' => $this->pairs($block['items'] ?? [], 'label', 'value'),
            'bar', 'donut' => $this->labelValue($block['data'] ?? [], $block),
            'funnel' => $this->labelValue($block['steps'] ?? [], $block),
            'stages' => $this->labelValue($block['steps'] ?? [], $block),
            'bars' => $this->fromSeries($block['categories'] ?? [], $block['series'] ?? [], 'values'),
            'line', 'area' => $this->fromSeries($block['xLabels'] ?? [], $block['series'] ?? [], 'points'),
            'gauge' => isset($block['goal']) ? [
                'headers' => ['', $this->str($block['unit'] ?? null), 'from', 'to'],
                'rows' => [[$this->str($block['label'] ?? null), $this->str($block['value'] ?? null).' / '.$this->str($block['goal']['target']), $block['goal']['from'], $block['goal']['to']]],
            ] : [
                'headers' => ['', $this->str($block['unit'] ?? null)],
                'rows' => [[$this->str($block['label'] ?? null), $this->str($block['value'] ?? null).' / '.$this->str($block['max'] ?? null)]],
            ],
            'list' => $this->fromList($block['items'] ?? []),
            'progress' => $this->fromProgress($block['items'] ?? []),
            'pivot' => $this->fromPivot($block),
            default => null,
        };
    }

    /** @return array{headers: list<string>, rows: list<list<string>>} */
    private function fromTable(array $block): array
    {
        $columns = is_array($block['columns'] ?? null) ? $block['columns'] : [];
        $headers = [];
        $keys = [];

        foreach ($columns as $column) {
            if (! is_array($column)) {
                continue;
            }
            $keys[] = (string) ($column['key'] ?? '');
            $headers[] = $this->str($column['label'] ?? $column['key'] ?? null);
        }

        $rows = [];
        foreach (is_array($block['rows'] ?? null) ? $block['rows'] : [] as $row) {
            $out = [];
            foreach ($keys as $key) {
                $value = is_array($row) ? ($row[$key] ?? null) : null;
                // Badge cells ({label, tone}) reduce to their label.
                $out[] = is_array($value) ? $this->str($value['label'] ?? null) : $this->str($value);
            }
            $rows[] = $out;
        }

        return ['headers' => $headers, 'rows' => $rows];
    }

    /** @return array{headers: list<string>, rows: list<list<string>>} */
    private function pairs(mixed $items, string $left, string $right): array
    {
        $rows = [];
        foreach (is_array($items) ? $items : [] as $item) {
            if (is_array($item)) {
                $rows[] = [$this->str($item[$left] ?? null), $this->str($item[$right] ?? null)];
            }
        }

        return ['headers' => ['', ''], 'rows' => $rows];
    }

    /** @return array{headers: list<string>, rows: list<list<string>>} */
    private function labelValue(mixed $items, array $block): array
    {
        return [
            'headers' => ['', $this->str($block['unit'] ?? null)],
            'rows' => $this->pairs($items, 'label', 'value')['rows'],
        ];
    }

    /** @return array{headers: list<string>, rows: list<list<string>>} */
    private function fromSeries(mixed $labels, mixed $series, string $valuesKey): array
    {
        $series = array_values(array_filter(is_array($series) ? $series : [], is_array(...)));
        $headers = [''];
        foreach ($series as $one) {
            $headers[] = $this->str($one['name'] ?? null);
        }

        $rows = [];
        foreach (is_array($labels) ? $labels : [] as $index => $label) {
            $row = [$this->str($label)];
            foreach ($series as $one) {
                $values = is_array($one[$valuesKey] ?? null) ? $one[$valuesKey] : [];
                $row[] = $this->str($values[$index] ?? null);
            }
            $rows[] = $row;
        }

        return ['headers' => $headers, 'rows' => $rows];
    }

    /** @return array{headers: list<string>, rows: list<list<string>>} */
    private function fromList(mixed $items): array
    {
        $rows = [];
        foreach (is_array($items) ? $items : [] as $item) {
            if (! is_array($item)) {
                continue;
            }
            $right = $item['right'] ?? (is_array($item['badge'] ?? null) ? ($item['badge']['label'] ?? null) : null);
            $rows[] = [$this->str($item['title'] ?? null), $this->str($item['sub'] ?? null), $this->str($right)];
        }

        return ['headers' => ['', '', ''], 'rows' => $rows];
    }

    /** @return array{headers: list<string>, rows: list<list<string>>} */
    private function fromProgress(mixed $items): array
    {
        $rows = [];
        foreach (is_array($items) ? $items : [] as $item) {
            if (! is_array($item)) {
                continue;
            }
            $value = $this->str($item['value'] ?? null);
            $max = $item['max'] ?? null;
            $rows[] = [$this->str($item['label'] ?? null), $max === null ? $value : $value.' / '.$this->str($max)];
        }

        return ['headers' => ['', ''], 'rows' => $rows];
    }

    /**
     * Flattened pivot: one column per (column group × measure), plus the
     * optional row-total columns and the optional "Total" footer row.
     *
     * @return array{headers: list<string>, rows: list<list<string>>}
     */
    private function fromPivot(array $block): array
    {
        $measures = array_values(array_filter(is_array($block['measures'] ?? null) ? $block['measures'] : [], is_array(...)));
        $rowFields = array_values(is_array($block['rowFields'] ?? null) ? $block['rowFields'] : []);
        $colHeaders = is_array($block['colHeaders'] ?? null) && $block['colHeaders'] !== [] ? $block['colHeaders'] : [[]];
        $multi = count($measures) > 1;

        $headers = array_map($this->str(...), $rowFields);
        foreach ($colHeaders as $path) {
            $group = implode(' / ', array_map($this->str(...), is_array($path) ? $path : []));
            foreach ($measures as $measure) {
                $label = $this->str($measure['label'] ?? null);
                $headers[] = $group === '' ? $label : ($multi ? $group.' — '.$label : $group);
            }
        }

        $rowTotals = is_array($block['rowTotals'] ?? null) ? $block['rowTotals'] : null;
        if ($rowTotals !== null) {
            foreach ($measures as $measure) {
                $headers[] = $multi ? 'Total — '.$this->str($measure['label'] ?? null) : 'Total';
            }
        }

        $cells = is_array($block['cells'] ?? null) ? $block['cells'] : [];
        $rows = [];

        foreach (is_array($block['rowHeaders'] ?? null) ? $block['rowHeaders'] : [] as $index => $tuple) {
            $row = array_map($this->str(...), is_array($tuple) ? $tuple : []);
            foreach (is_array($cells[$index] ?? null) ? $cells[$index] : [] as $cell) {
                $row[] = $this->str($cell);
            }
            if ($rowTotals !== null) {
                foreach (is_array($rowTotals[$index] ?? null) ? $rowTotals[$index] : [] as $total) {
                    $row[] = $this->str($total);
                }
            }
            $rows[] = $row;
        }

        $colTotals = is_array($block['colTotals'] ?? null) ? $block['colTotals'] : null;
        if ($colTotals !== null) {
            $total = [];
            foreach ($rowFields as $position => $_) {
                $total[] = $position === 0 ? 'Total' : '';
            }
            foreach ($colTotals as $value) {
                $total[] = $this->str($value);
            }
            if ($rowTotals !== null) {
                $grand = is_array($block['grandTotal'] ?? null) ? $block['grandTotal'] : array_fill(0, count($measures), null);
                foreach ($grand as $value) {
                    $total[] = $this->str($value);
                }
            }
            $rows[] = $total;
        }

        return ['headers' => $headers, 'rows' => $rows];
    }

    private function str(mixed $value): string
    {
        if ($value === null || is_array($value) || is_object($value)) {
            return '';
        }
        if (is_bool($value)) {
            return $value ? 'true' : 'false';
        }

        return (string) $value;
    }
}
