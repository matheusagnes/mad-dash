<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\SqlSnippet;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * CRUD for org-shared SQL snippets.
 *
 * Reading is open to every member (the editor toolbar lists them); writing is
 * gated on `editor` by the route file. The body is stored verbatim — snippets
 * are never parsed or run here, so there is no SQL guard to apply: the guard
 * lives on the endpoints that actually execute a query.
 */
class SqlSnippetController extends ApiController
{
    public function index(Request $request): JsonResponse
    {
        $search = trim((string) $request->query('search', ''));

        return $this->ok(
            SqlSnippet::query()
                ->when($search !== '', function ($query) use ($search): void {
                    $escaped = addcslashes($search, '%_\\');
                    $query->where(function ($inner) use ($escaped): void {
                        $inner->where('name', 'like', "%{$escaped}%")
                            ->orWhere('description', 'like', "%{$escaped}%");
                    });
                })
                ->orderBy('name')
                ->get()
                ->map(fn (SqlSnippet $snippet) => $snippet->toApiArray())
                ->values()
        );
    }

    public function store(Request $request): JsonResponse
    {
        $data = $this->validated($request, creating: true);

        $snippet = SqlSnippet::create([
            'name' => $data['name'],
            'description' => $data['description'] ?? null,
            'sql' => $data['sql'],
            'created_by' => $request->user()->id,
        ]);

        return $this->created($snippet->toApiArray());
    }

    public function show(string $snippet): JsonResponse
    {
        return $this->ok($this->find($snippet)->toApiArray());
    }

    public function update(Request $request, string $snippet): JsonResponse
    {
        $model = $this->find($snippet);
        $data = $this->validated($request, creating: false, ignoring: $model);

        foreach (['name', 'description', 'sql'] as $key) {
            if (array_key_exists($key, $data)) {
                $model->{$key} = $data[$key];
            }
        }

        $model->save();

        return $this->ok($model->toApiArray());
    }

    public function destroy(string $snippet): JsonResponse
    {
        $this->find($snippet)->delete();

        return $this->noContent();
    }

    /** The tenant scope applies — a cross-org ulid is a 404, never a 403. */
    private function find(string $ulid): SqlSnippet
    {
        return SqlSnippet::query()->where('ulid', $ulid)->firstOrFail();
    }

    /**
     * `name` is unique per organization. The rule SPANS soft-deleted rows
     * because the DB index does too — otherwise the insert would fail with a
     * driver error instead of a clean 422.
     */
    private function validated(Request $request, bool $creating, ?SqlSnippet $ignoring = null): array
    {
        $organizationId = app(TenantContext::class)->organizationId();

        $unique = Rule::unique('sql_snippets', 'name')
            ->where(fn ($query) => $query->where('organization_id', $organizationId));

        if ($ignoring !== null) {
            $unique = $unique->ignore($ignoring->id);
        }

        return $request->validate([
            'name' => [
                $creating ? 'required' : 'sometimes',
                'string', 'max:'.SqlSnippet::NAME_MAX, $unique,
            ],
            'description' => ['sometimes', 'nullable', 'string', 'max:2000'],
            'sql' => [
                $creating ? 'required' : 'sometimes',
                'string', 'max:'.SqlSnippet::SQL_MAX,
            ],
        ]);
    }
}
