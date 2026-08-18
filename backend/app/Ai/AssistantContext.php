<?php

namespace App\Ai;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\Widget;
use Illuminate\Database\Eloquent\Model;

/**
 * Where the user is standing in the Studio when they type. The frontend sends
 * it with every chat turn so "add this widget to the dashboard" resolves
 * without a round of questions. Every field is optional — the assistant works
 * fine with an empty context.
 *
 * The wire payload only carries ulids (never names — the client has no
 * authority over what an ulid IS). `withResolvedNames()` turns them into
 * display names with org-scoped queries, so the instructions can say
 * `Open dashboard: "Vendas 2026" (ulid …)` instead of a bare identifier the
 * model then has to look up with a tool call. Resolution is best-effort: an
 * ulid from another organization (or a deleted record) simply resolves to
 * nothing and the fragment falls back to the ulid alone.
 */
final class AssistantContext
{
    public function __construct(
        public readonly ?string $route = null,
        public readonly ?string $dashboardUlid = null,
        public readonly ?string $datasetUlid = null,
        public readonly ?string $widgetUlid = null,
        public readonly ?string $dashboardName = null,
        public readonly ?string $datasetName = null,
        public readonly ?string $widgetName = null,
    ) {}

    /**
     * @param  array<string, mixed>|null  $data
     */
    public static function fromArray(?array $data): self
    {
        return new self(
            self::str($data['route'] ?? null),
            self::str($data['dashboardUlid'] ?? null),
            self::str($data['datasetUlid'] ?? null),
            self::str($data['widgetUlid'] ?? null),
        );
    }

    public function isEmpty(): bool
    {
        return $this->route === null
            && $this->dashboardUlid === null
            && $this->datasetUlid === null
            && $this->widgetUlid === null;
    }

    /**
     * A copy with the display names filled in from the database. Queries run
     * through the BelongsToOrganization global scope, so an ulid belonging to
     * another organization resolves to null exactly like an unknown one.
     */
    public function withResolvedNames(): self
    {
        return new self(
            $this->route,
            $this->dashboardUlid,
            $this->datasetUlid,
            $this->widgetUlid,
            $this->dashboardUlid === null ? null : self::nameOf(Dashboard::class, $this->dashboardUlid),
            $this->datasetUlid === null ? null : self::nameOf(Dataset::class, $this->datasetUlid),
            $this->widgetUlid === null ? null : self::nameOf(Widget::class, $this->widgetUlid),
        );
    }

    /** Appended to the agent instructions; never sent as a user message. */
    public function toInstructionFragment(): string
    {
        if ($this->isEmpty()) {
            return '';
        }

        $lines = ['', '## Current page', ''];

        if ($this->route !== null) {
            $lines[] = "The user is currently on {$this->route}.";
            $lines[] = '';
        }

        $anchors = [];

        if ($this->dashboardUlid !== null) {
            $lines[] = '- Open dashboard: '.self::anchor($this->dashboardName, $this->dashboardUlid);
            $anchors[] = '"this dashboard" / "este dashboard"';
        }
        if ($this->datasetUlid !== null) {
            $lines[] = '- Open dataset (semantic model): '.self::anchor($this->datasetName, $this->datasetUlid);
            $anchors[] = '"this model" / "este modelo"';
        }
        if ($this->widgetUlid !== null) {
            $lines[] = '- Focused widget: '.self::anchor($this->widgetName, $this->widgetUlid);
            $anchors[] = '"this widget" / "este widget"';
        }

        $lines[] = '';

        if ($anchors !== []) {
            $lines[] = 'When the user says '.implode(', ', $anchors)
                .', act on the object above without asking which one they mean.';
        }

        $lines[] = 'Resolve deictic references ("this dashboard", "the model I am editing") against these ulids.';

        return implode("\n", $lines);
    }

    /** `"Vendas 2026" (ulid 01H…)`, or the bare ulid when the name is unknown. */
    private static function anchor(?string $name, string $ulid): string
    {
        return $name === null ? "ulid {$ulid}" : '"'.$name."\" (ulid {$ulid})";
    }

    /**
     * @param  class-string<Model>  $model
     */
    private static function nameOf(string $model, string $ulid): ?string
    {
        $name = $model::query()->where('ulid', $ulid)->value('name');

        return is_string($name) && $name !== '' ? mb_substr($name, 0, 120) : null;
    }

    private static function str(mixed $value): ?string
    {
        if (! is_string($value)) {
            return null;
        }

        $value = trim($value);

        return $value === '' ? null : mb_substr($value, 0, 200);
    }
}
