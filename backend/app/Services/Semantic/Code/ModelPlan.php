<?php

namespace App\Services\Semantic\Code;

/**
 * The dry-run diff: what applying a directory of model files would do.
 *
 * A plan is produced BEFORE anything is written and is the single source of
 * truth for both `--dry-run` and the real apply — the apply walks the plan
 * rather than re-deciding, so what you were shown is what happens.
 *
 * Six outcomes, and each of them answers a question a reviewer actually asks:
 *
 *   created    a file for a model this organization does not have
 *   updated    the model exists and the file says something different
 *   unchanged  the file and the database already agree (the common case in CI)
 *   conflict   the file cannot be applied as written — see `error`
 *   removed    the organization has this model, no file does, and --prune was
 *              given: it will be moved to the trash
 *   unmanaged  the same, WITHOUT --prune: reported so nobody is surprised, and
 *              left alone
 *
 * Changes are described by NAME, never by value. A reviewer wants "the fields
 * `net_total` and `margin` changed", and the values live in the diff of the
 * file they are already reading. It also means this structure can be handed to
 * the browser without a model's base SELECT riding along with it.
 */
final class ModelPlan
{
    public const CREATED = 'created';

    public const UPDATED = 'updated';

    public const UNCHANGED = 'unchanged';

    public const CONFLICT = 'conflict';

    public const REMOVED = 'removed';

    public const UNMANAGED = 'unmanaged';

    public const STATUSES = [
        self::CREATED, self::UPDATED, self::UNCHANGED,
        self::CONFLICT, self::REMOVED, self::UNMANAGED,
    ];

    /** @var list<ModelPlanEntry> */
    public array $entries = [];

    /** @var list<array{code: string, message: string, details: array}> */
    public array $warnings = [];

    public function __construct(public readonly bool $prune = false) {}

    public function add(ModelPlanEntry $entry): void
    {
        $this->entries[] = $entry;
    }

    public function warn(string $code, string $message, array $details = []): void
    {
        $this->warnings[] = ['code' => $code, 'message' => $message, 'details' => $details];
    }

    /** @return list<ModelPlanEntry> */
    public function of(string $status): array
    {
        return array_values(array_filter($this->entries, fn (ModelPlanEntry $e) => $e->status === $status));
    }

    /** @return array<string, int> */
    public function counts(): array
    {
        $counts = array_fill_keys(self::STATUSES, 0);
        foreach ($this->entries as $entry) {
            $counts[$entry->status]++;
        }

        return $counts;
    }

    public function hasConflicts(): bool
    {
        return $this->of(self::CONFLICT) !== [];
    }

    /** Would applying this plan change anything at all? */
    public function isNoop(): bool
    {
        $counts = $this->counts();

        return $counts[self::CREATED] === 0
            && $counts[self::UPDATED] === 0
            && $counts[self::REMOVED] === 0;
    }

    /** Wire shape — also what the CLI prints with --json. */
    public function toApiArray(): array
    {
        return [
            'prune' => $this->prune,
            'counts' => $this->counts(),
            'conflicts' => count($this->of(self::CONFLICT)),
            'entries' => array_map(fn (ModelPlanEntry $e) => $e->toApiArray(), $this->entries),
            'warnings' => $this->warnings,
        ];
    }
}
