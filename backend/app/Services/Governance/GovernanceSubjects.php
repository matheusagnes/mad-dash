<?php

namespace App\Services\Governance;

use App\Models\Collection as CollectionModel;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;

/**
 * The one place that knows what a "governable subject" is: which four domains
 * can be starred, pinned or verified, how each one is permission-scoped, and
 * how each one collapses into the single card shape the favorites / pinned /
 * recents sections render.
 *
 * WHY A REGISTRY and not four services: favorites, pins and recents are the
 * same query three times over — take a list of (type, id) pairs, load the real
 * rows the caller may see, drop the rest. Centralising it means the permission
 * filter is written ONCE and cannot be forgotten by the next section that
 * needs it, which matters more here than anywhere: the whole point of recents
 * is showing names, and a name is exactly what a revoked user must not see.
 *
 * Loading is BATCHED per type ({@see load()}): at most one query per domain
 * present in the input, never one per item.
 */
class GovernanceSubjects
{
    public const DASHBOARD = 'dashboard';

    public const WIDGET = 'widget';

    public const DATASET = 'dataset';

    public const COLLECTION = 'collection';

    /** Everything a star can be put on, in the order sections render them. */
    public const ALL = [self::DASHBOARD, self::WIDGET, self::DATASET, self::COLLECTION];

    /** Subjects that can additionally carry a verification badge. */
    public const VERIFIABLE = [self::DASHBOARD, self::DATASET];

    /** Subjects that can be pinned. Pins are cards, and a folder is a card. */
    public const PINNABLE = [self::DASHBOARD, self::WIDGET, self::DATASET, self::COLLECTION];

    /** @var array<string, class-string<Model>> */
    private const MODELS = [
        self::DASHBOARD => Dashboard::class,
        self::WIDGET => Widget::class,
        self::DATASET => Dataset::class,
        self::COLLECTION => CollectionModel::class,
    ];

    public function __construct(private readonly AccessPolicy $access) {}

    public function isKnown(string $type): bool
    {
        return isset(self::MODELS[$type]);
    }

    public function isVerifiable(string $type): bool
    {
        return in_array($type, self::VERIFIABLE, true);
    }

    /** @return class-string<Model> */
    public function modelClass(string $type): string
    {
        return self::MODELS[$type];
    }

    /**
     * A base query for one subject type, already narrowed to what this user is
     * allowed to see (tenancy comes from the model's global scope) and already
     * decorated with the star/pin state a card needs.
     */
    public function query(string $type, ?User $user): Builder
    {
        /** @var Builder $query */
        $query = $this->modelClass($type)::query();

        $query = match ($type) {
            self::DASHBOARD => $this->access->scopeByCollection($query->with('collection'), $user),
            self::WIDGET, self::DATASET => $this->access->scopeItems($query->with('collection'), $user),
            self::COLLECTION => $this->access->scopeCollections($query, $user),
        };

        return $query->withGovernance($user);
    }

    /**
     * Resolves one subject by public id. A cross-tenant ulid, a soft-deleted
     * row and a resource hidden by a granular permission are all the same 404 —
     * existence must not leak.
     */
    public function resolve(string $type, string $ulid, ?User $user): Model
    {
        return $this->query($type, $user)->where('ulid', $ulid)->firstOrFail();
    }

    /**
     * Batch-loads the visible subjects behind a list of (type, id) pairs.
     * One query per DOMAIN present in the input — the input can be a hundred
     * pairs and this stays four queries.
     *
     * @param  list<array{type: string, id: int}>  $refs
     * @return array<string, array<int, Model>> type => [internal id => model]
     */
    public function load(array $refs, ?User $user): array
    {
        $byType = [];
        foreach ($refs as $ref) {
            if ($this->isKnown($ref['type'])) {
                $byType[$ref['type']][] = $ref['id'];
            }
        }

        $loaded = [];
        foreach ($byType as $type => $ids) {
            $loaded[$type] = $this->query($type, $user)
                ->whereIn($this->modelClass($type)::query()->qualifyColumn('id'), array_unique($ids))
                ->get()
                ->keyBy(fn (Model $model) => (int) $model->getKey())
                ->all();
        }

        return $loaded;
    }

    /**
     * The uniform card payload every governance section renders. Deliberately
     * small: a card is a name, a place to go and the three trust signals.
     * `extra` carries whatever that domain's card chrome needs.
     */
    public function card(string $type, Model $model): array
    {
        return [
            'type' => $type,
            'ulid' => $model->getAttribute('ulid'),
            'name' => $model->getAttribute('name'),
            'description' => $model->getAttribute('description'),
            'collection' => method_exists($model, 'collection')
                ? $model->getRelationValue('collection')?->toRefArray()
                : null,
            'verification' => $this->isVerifiable($type) ? $model->verificationArray() : null,
            'extra' => $this->extra($type, $model),
        ] + $model->governanceArray();
    }

    /**
     * Turns loaded models back into cards, preserving the ORDER of the refs
     * (recency for recents, position for pins) and silently dropping anything
     * the user may no longer see.
     *
     * @param  list<array{type: string, id: int}>  $refs
     * @return list<array<string, mixed>>
     */
    public function cards(array $refs, ?User $user): array
    {
        $loaded = $this->load($refs, $user);
        $cards = [];

        foreach ($refs as $ref) {
            $model = $loaded[$ref['type']][$ref['id']] ?? null;

            if ($model !== null) {
                $cards[] = $this->card($ref['type'], $model);
            }
        }

        return $cards;
    }

    /** @return array<string, mixed> */
    private function extra(string $type, Model $model): array
    {
        return match ($type) {
            self::DASHBOARD => [
                'slug' => $model->getAttribute('slug'),
                'published' => $model->getAttribute('published_at') !== null,
            ],
            self::WIDGET => ['kind' => $model->getAttribute('kind')],
            self::DATASET => ['status' => $model->getAttribute('status')],
            self::COLLECTION => ['color' => $model->getAttribute('color')],
        };
    }
}
