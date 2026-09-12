<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Http\Controllers\Concerns\HandlesCollections;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Widgets\WidgetWriter;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * CRUD for widgets. Saves go through WidgetWriter, which resolves the
 * dataset/data source and runs WidgetSpecValidator on every save (store AND
 * update). Model widgets attach to a dataset (datasetUlid); their data source
 * is the dataset's unless explicitly (and consistently) provided.
 * Serialization rules:
 *  - index: summary WITHOUT the spec (lists stay light);
 *  - show:  includes the spec ONLY for a caller who could edit it (editor+) —
 *           the builder needs the SQL, a viewer never does. The route itself
 *           stays open to any member because the assistant's context chip
 *           resolves a widget's NAME through it; what changes is what the
 *           payload carries, not who may call it;
 *  - render/preview (separate controllers): NEVER include the SQL.
 * No secrets live on widgets; the linked data source serializes as
 * ulid/name/engine only, the dataset as ulid/name.
 *
 * Granular permissions flow DOWNSTREAM here: a widget over a restricted data
 * source, or filed in a restricted collection, is absent from the index (which
 * is also the dashboard editor's widget library) and 404s by ulid for a member
 * without the grant (AccessPolicy).
 */
class WidgetController extends ApiController
{
    use HandlesCollections;

    public function __construct(
        private readonly WidgetWriter $writer,
        private readonly AccessPolicy $access,
    ) {}

    public function index(Request $request): JsonResponse
    {
        $filters = $request->validate([
            'kind' => ['sometimes', 'string', Rule::in(Widget::KINDS)],
            'search' => ['sometimes', 'string', 'max:255'],
            'perPage' => ['sometimes', 'integer', 'between:1,100'],
            // Optional collection narrowing — absent keeps every widget.
            'collection' => $this->collectionFilterRules(),
            // Governance narrowing: the widgets this user starred.
            'favorite' => ['sometimes', 'boolean'],
        ]);

        $widgets = Widget::query()
            ->with(['dataSource', 'dataset', 'collection'])
            ->tap(fn ($q) => $this->access->scopeItems($q, $request->user()))
            // Star/pin state ships WITH the list: two existence subqueries for
            // the whole page, never a request per card.
            ->withGovernance($request->user())
            ->when($filters['favorite'] ?? false, fn ($q) => $q->onlyFavorited($request->user()))
            ->tap(fn ($q) => $this->applyCollectionFilter($q, $filters['collection'] ?? null))
            ->when($filters['kind'] ?? null, fn ($q, string $kind) => $q->where('kind', $kind))
            ->when(
                $filters['search'] ?? null,
                // Bound value — injection-safe; LIKE wildcards in a search box
                // are harmless (and escaping them portably needs ESCAPE).
                fn ($q, string $search) => $q->where('name', 'like', '%'.$search.'%'),
            )
            ->orderByDesc('updated_at')
            ->paginate($filters['perPage'] ?? 25);

        return $this->paginated($widgets, fn (Widget $widget) => $this->serialize($widget, withSpec: false));
    }

    public function store(Request $request): JsonResponse
    {
        $widget = $this->writer->create(
            $this->validated($request, creating: true),
            $request->user()->id,
        );

        return $this->created($this->serialize($widget->load(['dataSource', 'dataset']), withSpec: true));
    }

    public function show(Request $request, string $widget): JsonResponse
    {
        return $this->ok($this->serialize(
            $this->find($request, $widget),
            withSpec: $this->mayReadSpec($request),
        ));
    }

    public function update(Request $request, string $widget): JsonResponse
    {
        $validated = $this->validated($request, creating: false);

        $model = $this->writer->update($this->find($request, $widget), $validated);
        $this->assignCollection($model, $validated);

        return $this->ok($this->serialize($model->load(['dataSource', 'dataset', 'collection']), withSpec: true));
    }

    public function destroy(Request $request, string $widget): JsonResponse
    {
        // Through the writer: deleting also prunes the widget from every
        // dashboard draft that referenced it (see WidgetWriter::delete).
        $this->writer->delete($this->find($request, $widget));

        return $this->noContent();
    }

    /**
     * Tenant scope applies — a cross-tenant ulid is a 404, never a 403 — and
     * so does the downstream access scope, for the same reason.
     */
    private function find(Request $request, string $ulid): Widget
    {
        return $this->access
            ->scopeItems(Widget::query()->with(['dataSource', 'dataset']), $request->user())
            // So the builder draws the same star the card did.
            ->withGovernance($request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }

    /**
     * May this caller receive the raw spec (which, for kind=sql, IS the SQL)?
     *
     * Every route that WRITES a widget is `org.role:editor`, so anything below
     * editor can never act on a spec — handing one over would only put the
     * statement (and the table/column names it discloses) in front of somebody
     * whose whole contract is "look at the rendered blocks". The read route
     * deliberately stays open to every member, because the assistant resolves
     * a widget's display name through it; a viewer simply gets the same
     * envelope the index returns, minus the spec.
     */
    private function mayReadSpec(Request $request): bool
    {
        $organization = app(TenantContext::class)->organization();
        $role = $organization !== null ? $request->user()?->roleIn($organization) : null;

        return in_array($role, ['editor', 'admin', 'owner'], true);
    }

    private function validated(Request $request, bool $creating): array
    {
        $required = $creating ? 'required' : 'sometimes';

        return $request->validate([
            'name' => [$required, 'string', 'max:255'],
            'description' => ['sometimes', 'nullable', 'string', 'max:2000'],
            'dataSourceUlid' => [$creating ? 'required_without:datasetUlid' : 'sometimes', 'string', 'max:26'],
            'datasetUlid' => ['sometimes', 'nullable', 'string', 'max:26'],
            'kind' => [$required, 'string', Rule::in(Widget::KINDS)],
            'spec' => [$required, 'array'],
            // Filing, not editing: an explicit null uncollects the widget.
            'collectionUlid' => $this->collectionAssignmentRules(),
        ]);
    }

    private function serialize(Widget $widget, bool $withSpec): array
    {
        $data = [
            'ulid' => $widget->ulid,
            'permissions' => $this->access->permissionsFor(auth()->user(), $widget),
            'name' => $widget->name,
            'description' => $widget->description,
            'kind' => $widget->kind,
            'dataSource' => $widget->dataSource === null ? null : [
                'ulid' => $widget->dataSource->ulid,
                'name' => $widget->dataSource->name,
                'engine' => $widget->dataSource->engine,
            ],
            'dataset' => $widget->dataset === null ? null : [
                'ulid' => $widget->dataset->ulid,
                'name' => $widget->dataset->name,
            ],
            'collection' => $widget->collection?->toRefArray(),
            'specHash' => $widget->spec_hash,
            // Declared parameter metadata only (name/label/kind/type) — feeds
            // the dashboard binding matrix. Never the SQL, never full specs.
            'params' => $this->paramMetadata($widget),
            'createdAt' => $widget->created_at?->toIso8601String(),
            'updatedAt' => $widget->updated_at?->toIso8601String(),
            // Governance: the star/pin state travels WITH the object, never as
            // a second round trip per card (see HasGovernance).
        ] + $widget->governanceArray();

        if ($withSpec) {
            $data['spec'] = $widget->spec;
        }

        return $data;
    }

    /**
     * Accepted param names with display metadata: the spec's own declarations
     * plus — for widgets over a SQL-BASED dataset — the dataset's base params
     * (extra accepted names the render pipeline resolves; spec declarations
     * win on a name collision). Never the SQL, never defaults/required flags.
     *
     * @return list<array{name: string, label: string, kind: string, type: string}>
     */
    private function paramMetadata(Widget $widget): array
    {
        $params = [];
        foreach (is_array($widget->spec['params'] ?? null) ? $widget->spec['params'] : [] as $param) {
            if (is_array($param) && is_string($param['name'] ?? null)) {
                $params[$param['name']] = [
                    'name' => $param['name'],
                    'label' => $param['label'] ?? $param['name'],
                    'kind' => $param['kind'] ?? 'search',
                    'type' => $param['type'] ?? 'string',
                ];
            }
        }

        $definition = $widget->dataset?->definition;
        if (is_array($definition) && ($definition['base'] ?? 'tables') === 'sql') {
            foreach (is_array($definition['params'] ?? null) ? $definition['params'] : [] as $param) {
                $name = is_array($param) ? ($param['name'] ?? null) : null;
                if (is_string($name) && ! isset($params[$name])) {
                    $params[$name] = [
                        'name' => $name,
                        'label' => $name,
                        'kind' => 'search',
                        'type' => is_string($param['type'] ?? null) ? $param['type'] : 'string',
                    ];
                }
            }
        }

        return array_values($params);
    }
}
