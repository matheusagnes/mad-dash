<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * Provenance of ONE auto-generated dashboard: which model and which widgets
 * X-ray minted for it.
 *
 * It exists for two user-visible behaviours and nothing else:
 *  - the editor banner ("Gerado automaticamente — edite à vontade") survives a
 *    reload, because the fact is stored rather than carried in the URL;
 *  - "descartar" trashes exactly what X-ray created — the dashboard, its
 *    widgets, and the model ONLY when X-ray generated it too — in one action.
 *
 * Everything it points at is an ordinary object: deleting the run row leaves a
 * perfectly normal dashboard behind, which is the whole point of building
 * X-ray output out of real widgets instead of a special "x-ray object".
 */
class XrayRun extends Model
{
    use BelongsToOrganization;

    protected $fillable = [
        'organization_id', 'dashboard_id', 'dataset_id', 'dataset_generated',
        'widget_ulids', 'source_table', 'created_by',
    ];

    protected function casts(): array
    {
        return [
            'widget_ulids' => 'array',
            'dataset_generated' => 'boolean',
        ];
    }

    public function dashboard(): BelongsTo
    {
        return $this->belongsTo(Dashboard::class);
    }

    public function dataset(): BelongsTo
    {
        return $this->belongsTo(Dataset::class);
    }

    /** @return list<string> */
    public function widgetUlids(): array
    {
        $ulids = $this->widget_ulids;

        return is_array($ulids) ? array_values(array_filter($ulids, is_string(...))) : [];
    }

    /** @return array<string, mixed> */
    public function toApiArray(): array
    {
        return [
            'dashboard' => $this->dashboard?->ulid,
            'dataset' => $this->dataset?->ulid,
            'datasetGenerated' => (bool) $this->dataset_generated,
            'sourceTable' => $this->source_table,
            'widgets' => $this->widgetUlids(),
            'createdAt' => $this->created_at?->toIso8601String(),
        ];
    }
}
