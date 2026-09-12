<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Services\Dashboards\LayoutDoc;
use App\Support\ErrorCodes;
use App\Support\TenantContext;

/** External credentials never inherit the issuer's Studio row scope. */
class ExternalSnapshotAccess
{
    public function assertSnapshot(array $snapshot, int $organizationId): void
    {
        if (! app(RowConnectionPolicy::class)->governed($organizationId)) {
            return;
        }
        if (app(TenantContext::class)->organizationId() !== $organizationId) {
            $this->deny();
        }

        $widgets = $snapshot['widgets'] ?? [];
        if (! is_array($widgets)) {
            $this->deny();
        }
        foreach (LayoutDoc::widgetItems($snapshot['layout'] ?? []) as $item) {
            if (! isset($widgets[$item['widget']])) {
                $this->deny();
            }
        }
        $sourceUlids = [];
        foreach ($widgets as $entry) {
            $source = is_array($entry) ? ($entry['dataSource'] ?? null) : null;
            if (! is_string($source) || $source === '') {
                $this->deny();
            }
            $sourceUlids[$source] = true;
        }
        $sources = DataSource::query()->where('organization_id', $organizationId)
            ->whereIn('ulid', array_keys($sourceUlids))->get();
        if ($sources->count() !== count($sourceUlids)) {
            $this->deny();
        }
        foreach ($sources as $source) {
            // Resolves current persisted settings/review before any external
            // bootstrap, render cache or assistant context. The channel marker
            // prevents a logged-in administrator from supplying a bypass.
            app(RowAccessResolver::class)->resolve($source, ['source' => 'public']);
        }
    }

    private function deny(): never
    {
        throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'This publication cannot delegate external data access under the current row policy.',
            403, ['reason' => 'row_scope_delegation_required']);
    }
}
