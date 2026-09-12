<?php

namespace App\Services\Dashboards;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use App\Support\ErrorCodes;
use App\Support\Json;

/**
 * Decides WHICH spec (and dataset definition) a widget render executes:
 *
 *  - standalone render (no dashboard): the live draft — current behavior,
 *    untouched.
 *  - embed (pinned version id from the token claim): the frozen snapshot of
 *    exactly that version.
 *  - dashboard-scoped viewer: the published snapshot; an unpublished
 *    dashboard is a 409 dashboard.not_published.
 *  - dashboard-scoped editor+: the published snapshot by default (editors
 *    SEE what viewers see), the live draft with ?mode=draft — and the live
 *    draft as a fallback when nothing is published yet.
 *
 * Freezing produces a TRANSIENT widget clone carrying the snapshot's spec
 * (and, for model/pivot kinds, a transient dataset clone carrying the frozen
 * definition + version) while the DATA SOURCE is always resolved live by ulid
 * — credentials/hosts are never frozen. The clone's spec_hash/definition_hash
 * are recomputed from the frozen content, so QueryCache keys discriminate
 * frozen from live renders for free. Nothing here is ever persisted.
 */
class SpecSourceResolver
{
    private const EDITOR_ROLES = ['editor', 'admin', 'owner'];

    public function resolve(
        Widget $widget,
        ?Dashboard $dashboard,
        ?int $pinnedVersionId,
        string $viewerRole,
        bool $wantDraft,
    ): Widget {
        if ($dashboard === null) {
            return $widget; // standalone: live draft, unchanged behavior
        }

        if ($pinnedVersionId !== null) {
            $version = $dashboard->versions()->whereKey($pinnedVersionId)->first();
            if ($version === null) {
                throw $this->notPublished();
            }

            return $this->freeze($widget, $version);
        }

        $isEditor = in_array($viewerRole, self::EDITOR_ROLES, true);

        if ($isEditor && $wantDraft) {
            return $this->draft($widget, $dashboard);
        }

        $published = $dashboard->publishedVersion;

        if ($published === null) {
            if ($isEditor) {
                return $this->draft($widget, $dashboard); // nothing published yet — editors see the draft
            }

            throw $this->notPublished();
        }

        return $this->freeze($widget, $published);
    }

    /**
     * Which DOCUMENT (layout + filter definitions) a dashboard READ serves.
     *
     * This is the document-level twin of {@see resolve()} and the two MUST
     * agree: the studio draws one cell per layout item and then asks for each
     * cell's render, so a draft-only widget drawn over a published render
     * source is a guaranteed 404 (`resource.not_found` from freeze()). Same
     * inputs, same branch order:
     *
     *  - editor+ asking for ?mode=draft  → the live draft;
     *  - nothing published yet           → the live draft;
     *  - otherwise                       → the published snapshot's document.
     *
     * The ONE deliberate divergence: a viewer reading an unpublished
     * dashboard gets the draft document instead of a 409. The page shell must
     * still render — the 409 belongs on the cells, where resolve() raises it.
     *
     * The layout is passed through in whatever shape it was stored (legacy
     * list or `{tabs, items}` — see LayoutDoc): snapshots are immutable, so
     * old versions keep serving the shape they were published with.
     *
     * @return array{layout: array<mixed>, filters: list<mixed>}
     */
    public function resolveDocument(Dashboard $dashboard, string $viewerRole, bool $wantDraft): array
    {
        $isEditor = in_array($viewerRole, self::EDITOR_ROLES, true);
        $published = $dashboard->publishedVersion;

        if (($isEditor && $wantDraft) || $published === null) {
            return [
                'layout' => $dashboard->layout_json ?? [],
                'filters' => $dashboard->filters_json ?? [],
            ];
        }

        $snapshot = $published->snapshot ?? [];

        return [
            'layout' => is_array($snapshot['layout'] ?? null) ? $snapshot['layout'] : [],
            'filters' => is_array($snapshot['filters'] ?? null) ? $snapshot['filters'] : [],
        ];
    }

    /**
     * Build the transient frozen widget for one snapshot. Public because the
     * embed render path resolves its version through EmbedScopeGuard first
     * and then freezes directly.
     */
    public function freeze(Widget $widget, DashboardVersion $version): Widget
    {
        $snapshot = $version->snapshot ?? [];
        $entry = $snapshot['widgets'][$widget->ulid] ?? null;

        if (! is_array($entry)) {
            throw new ApiException(
                ErrorCodes::RESOURCE_NOT_FOUND,
                'The widget is not part of the published dashboard version.',
                404,
            );
        }

        $frozen = clone $widget;
        $frozen->dashboardRenderDocument = [
            'layout' => $snapshot['layout'] ?? [],
            'filters' => $snapshot['filters'] ?? [],
        ];
        $frozen->kind = (string) ($entry['kind'] ?? $widget->kind);
        $frozen->spec = is_array($entry['spec'] ?? null) ? $entry['spec'] : [];
        $frozen->spec_hash = Json::hash($frozen->spec);

        $source = $this->liveDataSource((string) ($entry['dataSource'] ?? ''), $widget);
        $frozen->setRelation('dataSource', $source);

        $datasetUlid = $entry['dataset'] ?? null;

        if (is_string($datasetUlid) && $datasetUlid !== '') {
            $def = $snapshot['datasets'][$datasetUlid] ?? [];

            $dataset = $widget->dataset !== null ? clone $widget->dataset : new Dataset;
            $dataset->definition = is_array($def['definition'] ?? null) ? $def['definition'] : [];
            $dataset->definition_hash = Json::hash($dataset->definition);
            $dataset->version = (int) ($def['version'] ?? 1);
            $dataset->setRelation('dataSource', $source);

            $frozen->setRelation('dataset', $dataset);
        } else {
            $frozen->setRelation('dataset', null);
        }

        return $frozen;
    }

    /**
     * The LIVE connection for the snapshot's data source ulid. Prefer already
     * loaded relations; fall back to an (org-scoped) lookup — the widget may
     * have been repointed at a different source since publishing, and the
     * frozen spec must keep executing against the source it was published
     * with. A deleted source returns null and the renderer refuses with
     * datasource.invalid (access is never frozen).
     */
    private function liveDataSource(string $ulid, Widget $widget): ?DataSource
    {
        if ($ulid === '') {
            return null;
        }

        foreach ([$widget->dataset?->dataSource, $widget->dataSource] as $candidate) {
            if ($candidate !== null && $candidate->ulid === $ulid) {
                return $candidate;
            }
        }

        return DataSource::query()->where('ulid', $ulid)->first();
    }

    private function draft(Widget $widget, Dashboard $dashboard): Widget
    {
        $draft = clone $widget;
        $draft->dashboardRenderDocument = [
            'layout' => $dashboard->layout_json ?? [],
            'filters' => $dashboard->filters_json ?? [],
        ];

        return $draft;
    }

    private function notPublished(): ApiException
    {
        return new ApiException(
            ErrorCodes::DASHBOARD_NOT_PUBLISHED,
            'This dashboard has no published version.',
            409,
        );
    }
}
