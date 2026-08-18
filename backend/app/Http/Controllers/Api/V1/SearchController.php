<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;

/**
 * Global search across everything the command palette can jump to, inside the
 * current organization only (every model carries the tenant global scope).
 *
 * Contract: `{data: {dashboards, widgets, datasets, datasources, collections}}`
 * — the five groups are ALWAYS present (an empty group is an empty list, never
 * a missing key) so the client can render stable sections. Each hit is
 * `{ulid, name, description, extra}`; `extra` is a per-group metadata bag the
 * palette shows as the secondary line.
 *
 * RANKING: within the dashboards and datasets groups, currently-VERIFIED rows
 * come first (see HasVerification::scopeOrderByVerified) and everything else
 * follows in the previous alphabetical order. In a workspace with four
 * dashboards called "Vendas", the one an admin vouched for is the answer — and
 * a badge that expired on the last publish is not verified, so it does not win.
 * `extra.verified` carries the flag so the palette can mark the row.
 *
 * Matching is a case-insensitive LIKE over name + description. `lower(col)`
 * makes it behave identically on sqlite / mysql / postgres (the app database
 * — not a client one — so no Dialect is involved); it costs the index, which
 * is fine at the 8-rows-per-group cap.
 */
class SearchController extends ApiController
{
    /** Hits returned per group. */
    private const PER_GROUP = 8;

    /** Shortest useful term — anything below matches half the workspace. */
    private const MIN_TERM = 2;

    /**
     * Granular permissions apply to every group: the palette must never
     * surface a restricted data source, a restricted collection, or anything
     * downstream of either, to a member who was not granted access.
     */
    public function __construct(private readonly AccessPolicy $access) {}

    public function index(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'q' => ['required', 'string', 'min:'.self::MIN_TERM, 'max:120'],
        ]);

        $term = trim((string) $validated['q']);

        if (mb_strlen($term) < self::MIN_TERM) {
            return $this->ok($this->emptyGroups());
        }

        return $this->ok([
            'dashboards' => $this->dashboards($term),
            'widgets' => $this->widgets($term),
            'datasets' => $this->datasets($term),
            'datasources' => $this->datasources($term),
            'collections' => $this->collections($term),
        ]);
    }

    /** @return array<string, list<array<string, mixed>>> */
    private function emptyGroups(): array
    {
        return [
            'dashboards' => [], 'widgets' => [], 'datasets' => [],
            'datasources' => [], 'collections' => [],
        ];
    }

    /** @return list<array<string, mixed>> */
    private function dashboards(string $term): array
    {
        return $this->match(
            $this->access->scopeByCollection(Dashboard::query(), Auth::user())
                // Trust ranks above alphabet: in a workspace with four
                // dashboards called "Vendas", the verified one is the answer.
                ->orderByVerified()
                ->orderBy('name'),
            $term,
        )
            ->get()
            ->map(fn (Dashboard $dashboard) => $this->hit($dashboard->ulid, $dashboard->name, $dashboard->description, [
                'slug' => $dashboard->slug,
                'published' => $dashboard->published_at !== null,
                'verified' => $dashboard->isVerified(),
            ]))
            ->values()
            ->all();
    }

    /** @return list<array<string, mixed>> */
    private function widgets(string $term): array
    {
        return $this->match($this->access->scopeItems(Widget::query()->with('dataset'), Auth::user())->orderBy('name'), $term)
            ->get()
            ->map(fn (Widget $widget) => $this->hit($widget->ulid, $widget->name, $widget->description, [
                'kind' => $widget->kind,
                'dataset' => $widget->dataset?->name,
            ]))
            ->values()
            ->all();
    }

    /** @return list<array<string, mixed>> */
    private function datasets(string $term): array
    {
        return $this->match(
            $this->access->scopeItems(Dataset::query()->with('dataSource'), Auth::user())
                // Same rule as dashboards: the official model wins the tie.
                ->orderByVerified()
                ->orderBy('name'),
            $term,
        )
            ->get()
            ->map(fn (Dataset $dataset) => $this->hit($dataset->ulid, $dataset->name, $dataset->description, [
                'dataSource' => $dataset->dataSource?->name,
                'verified' => $dataset->isVerified(),
            ]))
            ->values()
            ->all();
    }

    /**
     * Data sources have no description column — name only, by design (host and
     * database are connection secrets' neighbours and stay out of search).
     *
     * @return list<array<string, mixed>>
     */
    private function datasources(string $term): array
    {
        return $this->match($this->access->scopeDataSources(DataSource::query(), Auth::user())->orderBy('name'), $term, withDescription: false)
            ->get()
            ->map(fn (DataSource $dataSource) => $this->hit($dataSource->ulid, $dataSource->name, null, [
                'engine' => $dataSource->engine,
                'status' => $dataSource->status,
            ]))
            ->values()
            ->all();
    }

    /** @return list<array<string, mixed>> */
    private function collections(string $term): array
    {
        return $this->match($this->access->scopeCollections(Collection::query(), Auth::user())->orderBy('name'), $term)
            ->get()
            ->map(fn (Collection $collection) => $this->hit($collection->ulid, $collection->name, $collection->description, [
                'color' => $collection->color,
            ]))
            ->values()
            ->all();
    }

    /** Case-insensitive LIKE over name (+ description), capped per group. */
    private function match(Builder $query, string $term, bool $withDescription = true): Builder
    {
        // Bound value — injection-safe. LIKE wildcards typed into the search
        // box stay wildcards (harmless, and escaping them portably needs an
        // ESCAPE clause whose literal differs per engine) — same call the
        // widget and dataset indexes already make.
        $pattern = '%'.mb_strtolower($term).'%';

        return $query
            ->where(function (Builder $inner) use ($pattern, $withDescription): void {
                $inner->whereRaw('lower('.$inner->qualifyColumn('name').') like ?', [$pattern]);

                if ($withDescription) {
                    $inner->orWhereRaw('lower('.$inner->qualifyColumn('description').') like ?', [$pattern]);
                }
            })
            ->limit(self::PER_GROUP);
    }

    /** @return array<string, mixed> */
    private function hit(string $ulid, string $name, ?string $description, array $extra): array
    {
        return [
            'ulid' => $ulid,
            'name' => $name,
            'description' => $description,
            'extra' => $extra,
        ];
    }
}
