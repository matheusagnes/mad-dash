<?php

namespace App\Services\Trash;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\TimelineEvent;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Materialization\DatasetMaterializer;
use App\Services\Query\QueryCache;
use App\Services\Timelines\TimelineService;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Contracts\Pagination\LengthAwarePaginator;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Facades\DB;

/**
 * The trash: one read model over every soft-deleting table, plus the
 * restore and permanent-delete paths.
 *
 * WHY A UNION. The listing is "everything this organization deleted, newest
 * first" — a single ordering across nine tables. Fetching each table
 * separately and merging in PHP would either over-fetch (every trashed row of
 * every type, on every page) or paginate wrongly; a `UNION ALL` of nine
 * normalized selects wrapped in one outer query lets the database do the
 * ordering, the search and the LIMIT/OFFSET exactly once. Each part is
 * indexed by (organization_id, deleted_at) — see the 2026_08_18_140001
 * migration.
 *
 * The union carries only what the ordering and the search need (type, ulid,
 * deleted_at, deleted_by, label); the models for the PAGE are then hydrated
 * type by type, which is at most nine extra queries regardless of how much
 * is in the trash.
 *
 * VISIBILITY. A member may only see what they could have seen before the
 * deletion, so the same AccessPolicy scopes that hide a restricted data
 * source (and everything downstream of it) apply here. One rule is stricter
 * than the live one and deliberately so: a RESTRICTED data source or
 * collection is admin-only in the trash, because {@see AccessGrant::purge()}
 * runs on the soft delete — the grants that would have proved access are gone
 * by the time the row reaches this listing.
 *
 * RESTORE is the inverse of delete, so it needs the same role the resource's
 * DELETE endpoint needs (TrashRegistry::role) — never less.
 */
class TrashService
{
    /** Same ladder EnsureOrganizationRole uses; restore mirrors delete. */
    private const HIERARCHY = ['viewer' => 0, 'editor' => 1, 'admin' => 2, 'owner' => 3];

    public function __construct(
        private readonly AccessPolicy $access,
        private readonly QueryCache $cache,
        private readonly DatasetMaterializer $materializer,
    ) {}

    /** Configured retention window in days (minimum 1). */
    public function retentionDays(): int
    {
        return max(1, (int) config('mad-dash.trash.retention_days', 30));
    }

    /**
     * One page of the trash, newest deletion first.
     *
     * @param  array{type?: string, search?: string, perPage?: int}  $filters
     * @return LengthAwarePaginator<int, array<string, mixed>>
     */
    public function list(?User $user, array $filters = []): LengthAwarePaginator
    {
        $types = isset($filters['type']) && TrashRegistry::has($filters['type'])
            ? [$filters['type']]
            : TrashRegistry::types();

        $search = trim((string) ($filters['search'] ?? ''));

        $paginator = DB::query()
            ->fromSub($this->union($user, $types), 'trash')
            ->when($search !== '', fn ($query) => $query->where('label', 'like', '%'.$search.'%'))
            // Deletion time is the only ordering that makes sense here; the
            // two tie-breakers keep pagination stable when a bulk delete
            // stamps many rows with the same second.
            ->orderByDesc('deleted_at')
            ->orderBy('trash_type')
            ->orderBy('ulid')
            ->paginate(max(1, min(100, (int) ($filters['perPage'] ?? 25))));

        $paginator->setCollection(
            collect($this->describe(collect($paginator->items())->all()))
        );

        return $paginator;
    }

    /**
     * Restores one object and repairs what the deletion broke.
     *
     * Returns the restored object plus NOTES: machine keys the studio turns
     * into copy, because a restore is rarely a clean undo — a widget comes
     * back but its dashboard placement did not, a collection comes back empty,
     * a data source comes back with its grants gone.
     *
     * @return array{type: string, ulid: string, name: ?string, notes: list<array{key: string, count?: int}>}
     */
    public function restore(?User $user, string $type, string $ulid): array
    {
        $model = $this->find($user, $type, $ulid);
        $this->assertRole($user, TrashRegistry::role($type));
        $resource = match ($type) {
            'widget', 'dataset', 'dashboard', 'datasource', 'collection' => $model,
            'alert' => $model->widget,
            'subscription' => $model->dashboard,
            default => null,
        };
        if ($resource !== null) {
            app(AccessPolicy::class)->assertResourceEditable($user, $resource);
        }

        $notes = DB::transaction(function () use ($type, $model): array {
            $notes = match ($type) {
                'widget' => $this->restoreWidget($model),
                'dataset' => $this->restoreDataset($model),
                'datasource' => $this->restoreDataSource($model),
                'dashboard' => $this->restoreDashboard($model),
                'collection' => $this->restoreCollection($model),
                'alert' => $this->restoreChildOf($model, 'widget'),
                'subscription' => $this->restoreChildOf($model, 'dashboard'),
                'channel' => $this->restoreChannel($model),
                'timeline' => $this->restoreTimeline($model),
                'event' => $this->restoreChildOf($model, 'timeline'),
                default => $this->restorePlain($model),
            };

            return $notes;
        });

        // A timeline coming back changes what every chart draws, so the
        // organization's cached event index has to be invalidated — the epoch
        // IS that cache key.
        $this->bumpTimelineEpoch($type, $model);

        return [
            'type' => $type,
            'ulid' => $model->getAttribute('ulid'),
            'name' => $this->displayName($type, $model),
            'notes' => $notes,
        ];
    }

    /**
     * Permanent delete. Admin-only at the route, and irreversible: the row and
     * everything the database cascades from it (a data source takes its
     * datasets and widgets with it) are gone.
     */
    public function purge(?User $user, string $type, string $ulid): void
    {
        $model = $this->find($user, $type, $ulid);

        $this->forceDelete($model);
        $this->bumpTimelineEpoch($type, $model);
    }

    /**
     * Restoring or purging a timeline/event changes what every temporal chart
     * draws. The organization's epoch is the cache key of the resolver's event
     * index, so bumping it here is what makes the change visible at once.
     */
    private function bumpTimelineEpoch(string $type, Model $model): void
    {
        if ($type !== 'timeline' && $type !== 'event') {
            return;
        }

        $organization = Organization::query()->find($model->getAttribute('organization_id'));

        if ($organization !== null) {
            app(TimelineService::class)->bumpEpoch($organization);
        }
    }

    /**
     * Retention sweep, unscoped across every organization — retention is an
     * instance-level policy and the scheduler carries no tenant context.
     *
     * Chunked by type for the same reason the usage sweep is: a first run
     * against months of backlog must stay interruptible and must never hold a
     * long lock. Killing it mid-sweep just leaves the rest for tomorrow.
     *
     * @return array<string, int> type => rows removed (or that would be)
     */
    public function prune(CarbonImmutable $cutoff, int $chunk = 200, bool $dryRun = false): array
    {
        $removed = [];

        foreach (TrashRegistry::types() as $type) {
            $expired = fn () => TrashRegistry::model($type)::query()
                ->withoutGlobalScope('organization')
                ->onlyTrashed()
                ->where('deleted_at', '<', $cutoff);

            if ($dryRun) {
                $removed[$type] = (int) $expired()->count();

                continue;
            }

            $count = 0;

            do {
                // Oldest first, so the sweep always makes forward progress.
                $batch = $expired()->orderBy('deleted_at')->limit($chunk)->get();

                foreach ($batch as $model) {
                    $this->forceDelete($model);
                    $count++;
                }
            } while ($batch->count() === $chunk);

            $removed[$type] = $count;
        }

        return $removed;
    }

    /**
     * The trashed row addressed by (type, ulid), or a 404.
     *
     * A row the caller may not see 404s exactly like a cross-tenant one —
     * existence must not leak, in the trash least of all.
     */
    public function find(?User $user, string $type, string $ulid): Model
    {
        if (! TrashRegistry::has($type)) {
            throw (new ModelNotFoundException)->setModel(Model::class);
        }

        $model = $this->scoped($type, $user)->where('ulid', $ulid)->first();

        if ($model === null) {
            throw (new ModelNotFoundException)->setModel(TrashRegistry::model($type));
        }

        return $model;
    }

    // ---------------------------------------------------------------- listing

    /**
     * Normalized `UNION ALL` over the requested types.
     *
     * @param  list<string>  $types
     */
    private function union(?User $user, array $types): \Illuminate\Database\Query\Builder
    {
        $parts = [];

        foreach ($types as $type) {
            $table = TrashRegistry::table($type);

            // The type literal is a registry constant, never user input.
            $parts[] = $this->scoped($type, $user)
                ->select([
                    DB::raw("'".$type."' as trash_type"),
                    $table.'.ulid as ulid',
                    $table.'.deleted_at as deleted_at',
                    $table.'.deleted_by as deleted_by',
                    DB::raw(TrashRegistry::label($type).' as label'),
                ])
                ->toBase();
        }

        $union = array_shift($parts);

        foreach ($parts as $part) {
            $union->unionAll($part);
        }

        return $union;
    }

    /**
     * Trashed rows of one type this user is allowed to see.
     *
     * Admins and owners bypass everything (they manage the grants, so they can
     * never lock themselves out of the trash either).
     */
    private function scoped(string $type, ?User $user): Builder
    {
        /** @var Builder $query */
        $query = TrashRegistry::model($type)::query()->onlyTrashed();

        if ($this->access->isPrivileged($user)) {
            return $query;
        }

        return match ($type) {
            // Grants were purged on the delete — nobody can prove access any
            // more, so a restricted subject is admin-only once trashed.
            'datasource', 'collection' => $query->where('restricted', false),
            'dashboard', 'widget', 'dataset' => $this->access->scopeItems($query, $user),
            'alert' => $query->whereIn(
                'widget_id',
                $this->access->scopeItems(Widget::query()->withTrashed()->select('widgets.id'), $user),
            ),
            'subscription' => $query->whereIn(
                'dashboard_id',
                $this->access->scopeItems(Dashboard::query()->withTrashed()->select('dashboards.id'), $user),
            ),
            default => $query,
        };
    }

    /**
     * Hydrates one page of union rows into API payloads.
     *
     * Batched on purpose: one model query per type present on the page, one
     * lookup for every deleter, and one impact pass per type — never a query
     * per row.
     *
     * @param  list<object>  $rows
     * @return list<array<string, mixed>>
     */
    private function describe(array $rows): array
    {
        if ($rows === []) {
            return [];
        }

        $byType = [];
        foreach ($rows as $row) {
            $byType[$row->trash_type][] = $row->ulid;
        }

        /** @var array<string, array<string, Model>> $models type => ulid => model */
        $models = [];
        foreach ($byType as $type => $ulids) {
            $models[$type] = $this->hydrate($type, $ulids);
        }

        $deleters = User::query()
            ->whereIn('id', array_values(array_filter(array_map(
                fn (object $row) => $row->deleted_by === null ? null : (int) $row->deleted_by,
                $rows,
            ))))
            ->get(['id', 'ulid', 'name'])
            ->keyBy('id');

        $impact = [];
        foreach ($models as $type => $collection) {
            $impact[$type] = $this->impact($type, array_values($collection));
        }

        $retention = $this->retentionDays();
        $items = [];

        foreach ($rows as $row) {
            $model = $models[$row->trash_type][$row->ulid] ?? null;

            if ($model === null) {
                continue; // purged between the union and the hydration
            }

            $deletedAt = $model->getAttribute('deleted_at');
            $deleter = $row->deleted_by === null ? null : $deleters->get((int) $row->deleted_by);

            $items[] = [
                'type' => $row->trash_type,
                'ulid' => $model->getAttribute('ulid'),
                'name' => $this->displayName($row->trash_type, $model),
                'deletedAt' => $deletedAt?->toIso8601String(),
                'expiresAt' => $deletedAt === null
                    ? null
                    : CarbonImmutable::instance($deletedAt)->addDays($retention)->toIso8601String(),
                'deletedBy' => $deleter === null ? null : [
                    'ulid' => $deleter->ulid,
                    'name' => $deleter->name,
                ],
                // Machine keys — the studio renders them in the reader's
                // language; the API never emits UI copy.
                'impact' => $impact[$row->trash_type][$model->getAttribute('ulid')] ?? [],
            ];
        }

        return $items;
    }

    /**
     * @param  list<string>  $ulids
     * @return array<string, Model> ulid => model
     */
    private function hydrate(string $type, array $ulids): array
    {
        $query = TrashRegistry::model($type)::query()->onlyTrashed()->whereIn('ulid', $ulids);

        // The parent of an alert/subscription is often trashed too (deleting a
        // dashboard does not delete its subscriptions), so both relations are
        // loaded WITH trashed or the name would come back null.
        match ($type) {
            'alert' => $query->with(['widget' => fn ($q) => $q->withTrashed()]),
            'subscription' => $query->with(['dashboard' => fn ($q) => $q->withTrashed()]),
            'event' => $query->with(['timeline' => fn ($q) => $q->withTrashed()]),
            default => null,
        };

        return $query->get()->keyBy('ulid')->all();
    }

    /**
     * "What will break if this stays deleted" — one batched pass per type.
     *
     * @param  list<Model>  $models
     * @return array<string, list<array{key: string, count?: int}>> ulid => notes
     */
    private function impact(string $type, array $models): array
    {
        if ($models === []) {
            return [];
        }

        $ids = array_map(fn (Model $model) => (int) $model->getKey(), $models);
        $notes = [];

        switch ($type) {
            case 'widget':
                $referenced = $this->draftReferences();
                foreach ($models as $model) {
                    $count = $referenced[$model->getAttribute('ulid')] ?? 0;
                    // WidgetWriter prunes a deleted widget out of every draft,
                    // so this is normally zero — and the studio has to say so
                    // BEFORE the restore, not after.
                    $notes[$model->getAttribute('ulid')] = $count === 0
                        ? [['key' => 'widget.reattach']]
                        : [['key' => 'widget.returns', 'count' => $count]];
                }
                break;

            case 'dataset':
                $counts = $this->countBy(Widget::query()->withTrashed(), 'dataset_id', $ids);
                foreach ($models as $model) {
                    $count = $counts[(int) $model->getKey()] ?? 0;
                    $notes[$model->getAttribute('ulid')] = $count === 0
                        ? []
                        : [['key' => 'dataset.widgets', 'count' => $count]];
                }
                break;

            case 'datasource':
                $widgets = $this->countBy(Widget::query()->withTrashed(), 'data_source_id', $ids);
                $datasets = $this->countBy(Dataset::query()->withTrashed(), 'data_source_id', $ids);
                foreach ($models as $model) {
                    $id = (int) $model->getKey();
                    $rows = [];
                    if (($widgets[$id] ?? 0) > 0) {
                        $rows[] = ['key' => 'datasource.widgets', 'count' => $widgets[$id]];
                    }
                    if (($datasets[$id] ?? 0) > 0) {
                        $rows[] = ['key' => 'datasource.datasets', 'count' => $datasets[$id]];
                    }
                    $notes[$model->getAttribute('ulid')] = $rows;
                }
                break;

            case 'collection':
                foreach ($models as $model) {
                    $notes[$model->getAttribute('ulid')] = [['key' => 'collection.uncollected']];
                }
                break;

            case 'channel':
                // Nothing to count: the pivots were detached on the delete, so
                // the number of digests that lost this destination is not
                // recoverable — only the fact that they did.
                foreach ($models as $model) {
                    $notes[$model->getAttribute('ulid')] = [['key' => 'channel.detached']];
                }
                break;

            case 'dashboard':
                $wanted = [];
                foreach ($models as $model) {
                    /** @var Dashboard $model */
                    $wanted = [...$wanted, ...$model->widgetUlids()];
                }
                $trashed = $wanted === [] ? [] : Widget::query()->onlyTrashed()
                    ->whereIn('ulid', array_values(array_unique($wanted)))
                    ->pluck('ulid')
                    ->flip()
                    ->all();
                foreach ($models as $model) {
                    /** @var Dashboard $model */
                    $missing = count(array_intersect($model->widgetUlids(), array_keys($trashed)));
                    $notes[$model->getAttribute('ulid')] = $missing === 0
                        ? []
                        : [['key' => 'dashboard.trashedWidgets', 'count' => $missing]];
                }
                break;

            case 'timeline':
                // How many of this timeline's notes went to the trash with it
                // — the number that comes back on restore.
                $counts = $this->countBy(TimelineEvent::query()->onlyTrashed(), 'timeline_id', $ids);
                foreach ($models as $model) {
                    $count = $counts[(int) $model->getKey()] ?? 0;
                    $notes[$model->getAttribute('ulid')] = $count === 0
                        ? []
                        : [['key' => 'timeline.events', 'count' => $count]];
                }
                break;

            case 'alert':
            case 'subscription':
            case 'event':
                $relation = match ($type) {
                    'alert' => 'widget',
                    'subscription' => 'dashboard',
                    default => 'timeline',
                };
                foreach ($models as $model) {
                    $parent = $model->relationLoaded($relation) ? $model->getRelation($relation) : null;
                    $notes[$model->getAttribute('ulid')] = $parent === null || $parent->trashed()
                        ? [['key' => $type.'.parentTrashed']]
                        : [];
                }
                break;

            default:
                foreach ($models as $model) {
                    $notes[$model->getAttribute('ulid')] = [];
                }
        }

        return $notes;
    }

    /**
     * How many DRAFT layouts still reference each widget ulid of the
     * organization. One query — dashboards are counted in the dozens, and the
     * alternative is a scan per row.
     *
     * @return array<string, int> widget ulid => referencing drafts
     */
    private function draftReferences(): array
    {
        $counts = [];

        Dashboard::query()
            ->withTrashed()
            ->select(['id', 'ulid', 'layout_json'])
            ->orderBy('id')
            ->chunk(200, function ($dashboards) use (&$counts): void {
                foreach ($dashboards as $dashboard) {
                    foreach ($dashboard->widgetUlids() as $ulid) {
                        $counts[$ulid] = ($counts[$ulid] ?? 0) + 1;
                    }
                }
            });

        return $counts;
    }

    /**
     * @param  list<int>  $ids
     * @return array<int, int>
     */
    private function countBy(Builder $query, string $column, array $ids): array
    {
        return $query
            ->whereIn($column, $ids)
            ->selectRaw($column.' as group_id, count(*) as aggregate')
            ->groupBy($column)
            ->pluck('aggregate', 'group_id')
            ->map(fn ($value) => (int) $value)
            ->all();
    }

    // ---------------------------------------------------------------- restore

    /** @return list<array{key: string, count?: int}> */
    private function restorePlain(Model $model): array
    {
        $model->restore();

        return [];
    }

    /**
     * A widget comes back, but its PLACEMENT does not: WidgetWriter prunes the
     * layout item on delete (otherwise the dashboard becomes unsavable), and
     * an immutable published version cannot be edited to re-add it. So the
     * honest answer is "restored — put it back on the dashboard yourself",
     * unless some draft still happens to reference it.
     *
     * @return list<array{key: string, count?: int}>
     */
    private function restoreWidget(Model $model): array
    {
        $references = $this->draftReferences()[$model->getAttribute('ulid')] ?? 0;

        $model->restore();
        // The widget was cached out on delete; renders must re-execute.
        $this->cache->forgetWidget((int) $model->getKey());

        return $references === 0
            ? [['key' => 'widget.reattach']]
            : [['key' => 'widget.returns', 'count' => $references]];
    }

    /**
     * Model widgets keep their `dataset_id` across a soft delete (the FK only
     * nullifies on a hard one), so restoring the dataset is all it takes to
     * make them render again — but their cached failures have to go.
     *
     * @return list<array{key: string, count?: int}>
     */
    private function restoreDataset(Model $model): array
    {
        $model->restore();
        $this->cache->forgetDataset((int) $model->getKey());

        $widgets = Widget::query()->where('dataset_id', $model->getKey())->count();

        return $widgets === 0 ? [] : [['key' => 'dataset.reenabled', 'count' => $widgets]];
    }

    /**
     * Same shape one level up, plus one thing the user must know: the access
     * grants were purged when the connector was deleted (they carry no FK to
     * cascade), so a RESTRICTED connector comes back visible to admins only
     * until someone re-grants it.
     *
     * @return list<array{key: string, count?: int}>
     */
    private function restoreDataSource(Model $model): array
    {
        $model->restore();
        $this->cache->forgetDataSource((int) $model->getKey());

        $notes = [];

        $widgets = Widget::query()->where('data_source_id', $model->getKey())->count();
        if ($widgets > 0) {
            $notes[] = ['key' => 'datasource.reenabled', 'count' => $widgets];
        }

        if ((bool) $model->getAttribute('restricted')) {
            $notes[] = ['key' => 'datasource.grantsLost'];
        }

        return $notes;
    }

    /**
     * The dashboard's own document survives untouched, so the only thing worth
     * reporting is a cell that will render empty: a widget still in the trash.
     *
     * @return list<array{key: string, count?: int}>
     */
    private function restoreDashboard(Model $model): array
    {
        $model->restore();

        /** @var Dashboard $model */
        $ulids = $model->widgetUlids();

        $missing = $ulids === [] ? 0 : Widget::query()->onlyTrashed()->whereIn('ulid', $ulids)->count();

        return $missing === 0 ? [] : [['key' => 'dashboard.trashedWidgets', 'count' => $missing]];
    }

    /**
     * A collection is a LABEL: CollectionWriter uncollects its items on delete
     * rather than cascading, and nothing recorded which items those were. It
     * therefore always comes back empty, and saying so is the whole point.
     *
     * @return list<array{key: string, count?: int}>
     */
    private function restoreCollection(Model $model): array
    {
        $model->restore();

        return [['key' => 'collection.uncollected']];
    }

    /**
     * A notification channel comes back with its CREDENTIAL — the Slack or
     * webhook URL nobody can read back out of the product — which is the whole
     * reason it is restorable at all. What does NOT come back is the wiring:
     * App\Models\NotificationChannel detaches every subscription and alert on
     * delete precisely so a later restore cannot silently re-arm a destination
     * somebody removed. The note says so before the user goes looking for
     * digests that stopped arriving.
     *
     * @return list<array{key: string, count?: int}>
     */
    private function restoreChannel(Model $model): array
    {
        $model->restore();

        return [['key' => 'channel.detached']];
    }

    /**
     * A timeline comes back WITH the notes that went to the trash with it:
     * TimelineService soft-deletes the events alongside the timeline rather
     * than cascading them away, precisely so a mis-click does not cost a year
     * of release history. Only the events deleted in the SAME sweep are
     * revived — an event the user deleted on its own stays deleted, and is
     * restorable on its own from the same screen.
     *
     * @return list<array{key: string, count?: int}>
     */
    private function restoreTimeline(Model $model): array
    {
        // Read BEFORE the restore: `restore()` nulls the column, and this
        // stamp is the only thing that separates "went to the trash with the
        // timeline" from "was deleted on its own last week".
        $deletedAt = $model->getAttribute('deleted_at');

        $model->restore();

        $revived = TimelineEvent::query()
            ->onlyTrashed()
            ->where('timeline_id', $model->getKey())
            ->when(
                $deletedAt !== null,
                // A one-minute window: the timeline and its events are deleted
                // inside one transaction, so their stamps differ by rounding at
                // most.
                fn (Builder $query) => $query
                    ->where('deleted_at', '>=', CarbonImmutable::instance($deletedAt)->subMinute())
                    ->where('deleted_at', '<=', CarbonImmutable::instance($deletedAt)->addMinute()),
            )
            ->restore();

        return $revived === 0 ? [] : [['key' => 'timeline.events', 'count' => (int) $revived]];
    }

    /**
     * An alert or a subscription is a setting ON something. Restoring one
     * whose subject is still in the trash would resurrect a scheduler job that
     * evaluates a widget nobody can see, so it is refused with the one 409
     * this feature owns — restore the parent first.
     *
     * @return list<array{key: string, count?: int}>
     */
    private function restoreChildOf(Model $model, string $relation): array
    {
        $parent = $model->{$relation}()->withTrashed()->first();

        if ($parent === null || $parent->trashed()) {
            throw new ApiException(
                ErrorCodes::TRASH_RESTORE_BLOCKED,
                'Restore the parent object first — it is still in the trash.',
                409,
                ['parent' => $relation],
            );
        }

        $model->restore();

        return [];
    }

    // ------------------------------------------------------------------ purge

    /**
     * Force-deletes one row and everything it left OUTSIDE the schema.
     *
     * Database cascades do the structural work (a data source takes its
     * datasets and widgets with it), but two artifacts have no FK to ride on
     * and would leak forever if this method did not remove them by hand:
     *
     *  - the managed CSV-upload database, which is a FILE;
     *  - the `mat_{ulid}` tables inside that file, each one a copy of customer
     *    data. Destroying a DATASET is already covered by its own delete hook,
     *    but destroying a CONNECTION takes its datasets through an FK cascade
     *    — a database-level DELETE that fires no model events at all — so
     *    those tables have to be dropped here or they outlive every object
     *    that knew about them.
     *
     * ORDER MATTERS, because a dataset and the connection whose file holds its
     * table can expire in the same sweep, in either order. Tables are dropped
     * BEFORE the file is unlinked (afterwards there would be nothing left to
     * drop them from, and a file kept alive by a second connection would keep
     * the leak), and every drop goes through {@see MaterializedStore::drop()},
     * which is best-effort by design: dropping a table out of a file that is
     * already gone is a no-op, never an error.
     */
    private function forceDelete(Model $model): void
    {
        if ($model instanceof DataSource) {
            $this->purgeMaterializedTables($model);

            if ($this->purgeUploadFile($model)) {
                // The file that held every materialized table of this
                // organization is gone; no document may keep claiming one.
                $this->materializer->forgetOrganization((int) $model->organization_id);
            }
        }

        $model->forceDelete();
    }

    /**
     * Drops the materialized table of every dataset this connection is about
     * to take with it through the FK cascade.
     *
     * The cascade is a database-level DELETE: no model events fire, so the
     * datasets' own delete hooks never run and their tables — which live in
     * the ORGANIZATION's managed store, a different file from the connection
     * being destroyed — would survive the objects that owned them.
     */
    private function purgeMaterializedTables(DataSource $dataSource): void
    {
        Dataset::query()
            ->withoutGlobalScope('organization')
            ->withTrashed()
            ->where('data_source_id', $dataSource->getKey())
            ->whereNotNull('materialization')
            ->chunkById(200, function ($datasets): void {
                foreach ($datasets as $dataset) {
                    $this->materializer->purge($dataset);
                }
            });
    }

    /**
     * Deletes the organization's managed upload database when the connection
     * that pointed at it is going away for good.
     *
     * Two guards, both load-bearing: the path must sit inside the managed
     * uploads directory (a user-configured SQLite source points at a file we
     * do not own and must never be touched), and no other connection — trashed
     * or live, in any organization — may still reference it.
     *
     * @return bool true when the managed file was actually removed — the
     *              caller then has materialized tables to forget about
     */
    private function purgeUploadFile(DataSource $dataSource): bool
    {
        if ($dataSource->engine !== 'sqlite') {
            return false;
        }

        $path = (string) $dataSource->database;
        $managed = rtrim(
            (string) (config('mad-dash.security.sqlite_root') ?: storage_path('app/mad-dash')),
            DIRECTORY_SEPARATOR,
        ).DIRECTORY_SEPARATOR.'uploads'.DIRECTORY_SEPARATOR;

        if ($path === '' || ! str_starts_with($path, $managed) || ! is_file($path)) {
            return false;
        }

        $others = DataSource::query()
            ->withoutGlobalScope('organization')
            ->withTrashed()
            ->where('database', $path)
            ->whereKeyNot($dataSource->getKey())
            ->exists();

        if ($others) {
            return false;
        }

        return @unlink($path);
    }

    // ----------------------------------------------------------------- shared

    /** Human name for the row — borrowed from the parent for alerts/subs. */
    private function displayName(string $type, Model $model): ?string
    {
        // An event has no `name` of its own — its title IS its name, the same
        // way an alert borrows its widget's.
        if ($type === 'event') {
            return $model->getAttribute('title');
        }

        $relation = match ($type) {
            'alert' => 'widget',
            'subscription' => 'dashboard',
            default => null,
        };

        if ($relation === null) {
            return $model->getAttribute('name');
        }

        $parent = $model->relationLoaded($relation)
            ? $model->getRelation($relation)
            : $model->{$relation}()->withTrashed()->first();

        return $parent?->name;
    }

    /** 403 when the caller's role is below what deleting this type required. */
    private function assertRole(?User $user, string $minimum): void
    {
        $organization = app(TenantContext::class)->organization();
        $role = $organization !== null && $user !== null ? $user->roleIn($organization) : null;

        if ($role === null || (self::HIERARCHY[$role] ?? -1) < (self::HIERARCHY[$minimum] ?? PHP_INT_MAX)) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'Insufficient role.', 403, [
                'requiredRole' => $minimum,
            ]);
        }
    }
}
