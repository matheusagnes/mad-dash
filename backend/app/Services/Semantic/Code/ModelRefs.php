<?php

namespace App\Services\Semantic\Code;

use App\Models\Collection;
use App\Models\DataSource;
use App\Models\Organization;
use App\Services\Semantic\DatasetWriter;
use Illuminate\Support\Str;

/**
 * ULIDs ↔ slugs, in one place, for the two objects a model file points at:
 * its connection (`source:`) and its folder (`collection:`).
 *
 * WHY NOT ULIDs. A ULID is meaningless in a pull request and is different in
 * every environment, so a file carrying one could only ever be applied back to
 * the database it came from. A slug is what a human types, survives a
 * staging → production promotion, and is already how the studio addresses a
 * collection.
 *
 * COLLISION RULES.
 *
 *  - **Collections** already own a `slug` column, unique per organization.
 *    Nothing to derive, nothing to collide: the file carries that slug.
 *  - **Connections** do not (they are addressed by ULID everywhere else), so
 *    the slug is derived from the name: `Str::slug(name)`. Two connections can
 *    legitimately slugify to the same value ("Sales DB" and "sales-db"), so
 *    the derivation is disambiguated deterministically — the connections are
 *    walked in `id` order, the first keeps the bare slug and each later
 *    collision gets `-2`, `-3`, … exactly like {@see DatasetWriter::uniqueSlug()}.
 *    The SAME walk runs on import, so the mapping is stable in both
 *    directions as long as the set of connections is stable.
 *  - A reference that resolves to nothing on import is a CONFLICT, never an
 *    auto-creation: a connection carries credentials, and inventing one would
 *    mean inventing a database to point it at. Folders are the opposite —
 *    they hold nothing but a name — so a missing one is created.
 *
 * Trashed rows take part in the derivation (they still hold their name and the
 * unique index spans them) but importing ONTO one is refused; restore it first.
 */
final class ModelRefs
{
    /** @var array<string, DataSource> slug → connection */
    private array $sourcesBySlug = [];

    /** @var array<int, string> connection id → slug */
    private array $slugsBySourceId = [];

    /** @var array<string, Collection> slug → folder */
    private array $collectionsBySlug = [];

    public function __construct(private readonly Organization $organization)
    {
        $this->loadSources();
        $this->loadCollections();
    }

    /** The slug a model file should carry for this connection. */
    public function sourceSlug(?DataSource $dataSource): ?string
    {
        return $this->sourceSlugById($dataSource?->id);
    }

    /**
     * By id, so a dataset whose connection is in the trash still exports (the
     * relation would read null under the soft-delete scope, and refusing to
     * serialize a model because its connection was archived would be a
     * surprising way to lose a backup).
     */
    public function sourceSlugById(int|string|null $id): ?string
    {
        return $id === null ? null : ($this->slugsBySourceId[(int) $id] ?? null);
    }

    /**
     * Resolve a `source:` reference. The derived-slug map first; failing that
     * an exact, case-insensitive match on the connection NAME, which is what
     * someone hand-writing a file naturally types.
     */
    public function source(string $reference): ?DataSource
    {
        if (isset($this->sourcesBySlug[$reference])) {
            return $this->sourcesBySlug[$reference];
        }

        foreach ($this->sourcesBySlug as $dataSource) {
            if (mb_strtolower($dataSource->name) === mb_strtolower($reference)) {
                return $dataSource;
            }
        }

        return null;
    }

    /** Every connection slug this organization currently offers, sorted. */
    public function sourceSlugs(): array
    {
        $slugs = array_keys($this->sourcesBySlug);
        sort($slugs);

        return $slugs;
    }

    public function collectionSlug(?Collection $collection): ?string
    {
        return $collection?->slug;
    }

    public function collection(string $slug): ?Collection
    {
        return $this->collectionsBySlug[$slug] ?? null;
    }

    /**
     * Get or create the folder for a slug. Folders carry no configuration —
     * only a display name — so a missing one is created from its slug rather
     * than failing an import that is otherwise perfectly applicable.
     */
    public function ensureCollection(string $slug): Collection
    {
        $existing = $this->collection($slug);
        if ($existing !== null) {
            return $existing;
        }

        $collection = Collection::create([
            'organization_id' => $this->organization->id,
            'name' => Str::headline(str_replace('-', ' ', $slug)),
            'slug' => $slug,
        ]);

        $this->collectionsBySlug[$slug] = $collection;

        return $collection;
    }

    private function loadSources(): void
    {
        $sources = DataSource::query()
            ->withoutGlobalScope('organization')
            ->withTrashed()
            ->where('organization_id', $this->organization->id)
            ->orderBy('id')
            ->get();

        foreach ($sources as $source) {
            $base = Str::slug((string) $source->name) ?: 'connection';
            $slug = $base;
            for ($i = 2; isset($this->sourcesBySlug[$slug]); $i++) {
                $slug = $base.'-'.$i;
            }

            $this->sourcesBySlug[$slug] = $source;
            $this->slugsBySourceId[$source->id] = $slug;
        }
    }

    private function loadCollections(): void
    {
        $collections = Collection::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $this->organization->id)
            ->orderBy('id')
            ->get();

        foreach ($collections as $collection) {
            $this->collectionsBySlug[(string) $collection->slug] = $collection;
        }
    }
}
