<?php

namespace App\Services\Timelines;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\Organization;
use App\Models\Timeline;
use App\Models\TimelineEvent;
use App\Models\User;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Exception;
use Illuminate\Contracts\Pagination\LengthAwarePaginator;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * Timelines & events: writes, scoping and the CSV bulk import.
 *
 * Two invariants live here and nowhere else.
 *
 * 1. THE EPOCH. Every write bumps `organizations.timelines_epoch`. That single
 *    counter is what makes the read path free: it is null until the first
 *    timeline exists (so {@see TimelineEventResolver} can skip the database
 *    entirely on a fresh install), and its value is part of the cache key of
 *    the per-organization event index (so a write invalidates that index
 *    without anybody having to remember to forget it).
 *
 * 2. LOCAL TIME IN, UTC OUT. The studio sends `at` as the human wrote it —
 *    'YYYY-MM-DD' for an all-day event, 'YYYY-MM-DDTHH:MM' otherwise — which
 *    is a reading in the ORGANIZATION's timezone. It is anchored there and
 *    stored in UTC, so the marker lands on the same bucket the chart's date
 *    truncation produced for that zone. An organization with no timezone set
 *    keeps the pre-existing "no conversion anywhere" behaviour. A third shape,
 *    full ISO-8601 WITH an offset, is an absolute instant and is converted
 *    into that zone rather than read in it — see resolveAt.
 */
class TimelineService
{
    /** Accepted `at` shapes — no free-text strtotime on a write path. */
    private const DATE_PATTERN = '/^\d{4}-\d{2}-\d{2}$/';

    private const DATETIME_PATTERN = '/^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2})?$/';

    /**
     * Full ISO-8601 WITH an explicit offset ('…Z', '…+00:00', '…-0300'), which
     * is what `Date.toISOString()` produces — the single most likely value a
     * client that is not our own studio will send. It carries its own zone, so
     * it is an absolute instant: it is NOT read in the organization's timezone,
     * it is converted TO it (see resolveAt).
     */
    private const ISO_OFFSET_PATTERN = '/^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2})?(\.\d{1,9})?(Z|[+-]\d{2}:?\d{2})$/i';

    /** Header names the CSV import recognizes, per column, lowercased. */
    private const CSV_DATE_HEADERS = ['date', 'data', 'fecha', 'when', 'quando', 'at', 'timestamp'];

    private const CSV_TITLE_HEADERS = ['title', 'titulo', 'título', 'name', 'nome', 'event', 'evento'];

    private const CSV_DESCRIPTION_HEADERS = ['description', 'descricao', 'descrição', 'descripcion', 'descripción', 'notes', 'notas'];

    // ------------------------------------------------------------- timelines

    /** @param array{search?: string, archived?: bool, scope?: string, perPage?: int} $filters */
    public function list(array $filters = []): LengthAwarePaginator
    {
        $search = trim((string) ($filters['search'] ?? ''));

        return Timeline::query()
            ->with(['dashboard', 'dataset'])
            ->withCount('events')
            ->when($search !== '', fn ($q) => $q->where('name', 'like', '%'.$search.'%'))
            // Archived timelines are kept out of the default listing the same
            // way they are kept off charts: present, not in the way.
            ->when(($filters['archived'] ?? false) !== true, fn ($q) => $q->where('archived', false))
            ->when(($filters['scope'] ?? null) === 'org', fn ($q) => $q->whereNull('dashboard_id')->whereNull('dataset_id'))
            ->when(($filters['scope'] ?? null) === 'dashboard', fn ($q) => $q->whereNotNull('dashboard_id'))
            ->when(($filters['scope'] ?? null) === 'dataset', fn ($q) => $q->whereNotNull('dataset_id'))
            ->orderBy('archived')
            ->orderBy('name')
            ->paginate(max(1, min(100, (int) ($filters['perPage'] ?? 25))));
    }

    /** @param array<string, mixed> $attributes */
    public function create(array $attributes, ?User $user = null): Timeline
    {
        $timeline = Timeline::create([
            'name' => (string) $attributes['name'],
            'description' => $attributes['description'] ?? null,
            'icon' => $this->icon($attributes['icon'] ?? null) ?? Timeline::DEFAULT_ICON,
            'color' => $this->color($attributes['color'] ?? null) ?? Timeline::DEFAULT_COLOR,
            'archived' => (bool) ($attributes['archived'] ?? false),
            'dashboard_id' => $this->scopeId(Dashboard::class, $attributes['dashboard'] ?? null),
            'dataset_id' => $this->scopeId(Dataset::class, $attributes['dataset'] ?? null),
            'created_by' => $user?->id,
        ]);

        $this->bumpEpoch();

        return $timeline->load(['dashboard', 'dataset'])->loadCount('events');
    }

    /** @param array<string, mixed> $attributes */
    public function update(Timeline $timeline, array $attributes): Timeline
    {
        foreach (['name', 'description'] as $key) {
            if (array_key_exists($key, $attributes)) {
                $timeline->{$key} = $attributes[$key];
            }
        }

        if (array_key_exists('icon', $attributes)) {
            $timeline->icon = $this->icon($attributes['icon']) ?? Timeline::DEFAULT_ICON;
        }
        if (array_key_exists('color', $attributes)) {
            $timeline->color = $this->color($attributes['color']) ?? Timeline::DEFAULT_COLOR;
        }
        if (array_key_exists('archived', $attributes)) {
            $timeline->archived = (bool) $attributes['archived'];
        }
        // A scope change is allowed (a timeline authored org-wide is often
        // narrowed later); `null` explicitly widens it back to org-wide.
        if (array_key_exists('dashboard', $attributes)) {
            $timeline->dashboard_id = $this->scopeId(Dashboard::class, $attributes['dashboard']);
        }
        if (array_key_exists('dataset', $attributes)) {
            $timeline->dataset_id = $this->scopeId(Dataset::class, $attributes['dataset']);
        }

        $timeline->save();
        $this->bumpEpoch();

        return $timeline->load(['dashboard', 'dataset'])->loadCount('events');
    }

    public function delete(Timeline $timeline): void
    {
        DB::transaction(function () use ($timeline): void {
            // The events go to the trash WITH their timeline instead of being
            // cascaded away, so restoring the timeline restores its notes.
            // They are hidden from every read path meanwhile, because every
            // read path joins through the timeline.
            $timeline->events()->delete();
            $timeline->delete();
        });

        $this->bumpEpoch();
    }

    // ---------------------------------------------------------------- events

    /** @param array{timeline?: string, from?: string, to?: string, search?: string, perPage?: int} $filters */
    public function listEvents(array $filters = []): LengthAwarePaginator
    {
        $search = trim((string) ($filters['search'] ?? ''));

        return TimelineEvent::query()
            ->with('timeline')
            ->whereHas('timeline')
            ->when(
                ($filters['timeline'] ?? null) !== null,
                fn ($q) => $q->whereIn(
                    'timeline_id',
                    Timeline::query()->select('id')->where('ulid', $filters['timeline']),
                ),
            )
            ->when($search !== '', fn ($q) => $q->where('title', 'like', '%'.$search.'%'))
            ->orderByDesc('occurred_at')
            ->orderByDesc('id')
            ->paginate(max(1, min(200, (int) ($filters['perPage'] ?? 50))));
    }

    /** @param array<string, mixed> $attributes */
    public function createEvent(Timeline $timeline, array $attributes, ?User $user = null): TimelineEvent
    {
        [$occurredAt, $allDay] = $this->resolveAt((string) $attributes['at']);

        $event = TimelineEvent::create([
            'timeline_id' => $timeline->id,
            'title' => (string) $attributes['title'],
            'description' => $attributes['description'] ?? null,
            'icon' => $this->icon($attributes['icon'] ?? null),
            'color' => $this->color($attributes['color'] ?? null),
            'occurred_at' => $occurredAt,
            'all_day' => $allDay,
            'created_by' => $user?->id,
        ]);

        $this->bumpEpoch();

        return $event->load('timeline');
    }

    /** @param array<string, mixed> $attributes */
    public function updateEvent(TimelineEvent $event, array $attributes): TimelineEvent
    {
        foreach (['title', 'description'] as $key) {
            if (array_key_exists($key, $attributes)) {
                $event->{$key} = $attributes[$key];
            }
        }

        if (array_key_exists('icon', $attributes)) {
            $event->icon = $this->icon($attributes['icon']);
        }
        if (array_key_exists('color', $attributes)) {
            $event->color = $this->color($attributes['color']);
        }
        if (array_key_exists('at', $attributes)) {
            [$occurredAt, $allDay] = $this->resolveAt((string) $attributes['at']);
            $event->occurred_at = $occurredAt;
            $event->all_day = $allDay;
        }
        if (array_key_exists('timeline', $attributes) && $attributes['timeline'] !== null) {
            $event->timeline_id = $this->timeline((string) $attributes['timeline'])->id;
        }

        $event->save();
        $this->bumpEpoch();

        return $event->load('timeline');
    }

    public function deleteEvent(TimelineEvent $event): void
    {
        $event->delete();
        $this->bumpEpoch();
    }

    /**
     * Bulk import from a pasted/uploaded CSV with (at least) a date column and
     * a title column.
     *
     * Deliberately forgiving about SHAPE and strict about CONTENT: the header
     * names are matched in three languages, the delimiter is sniffed, and a
     * row whose date does not parse is REPORTED (with its line number) rather
     * than silently skipped — an import that quietly drops half a release
     * history is worse than one that refuses.
     *
     * @return array{imported: int, skipped: list<array{line: int, reason: string}>}
     */
    public function importCsv(Timeline $timeline, string $csv, ?User $user = null): array
    {
        $maxRows = (int) config('mad-dash.timelines.import_max_rows', 500);
        $rows = $this->parseCsv($csv);

        if ($rows === []) {
            throw new ApiException(
                ErrorCodes::TIMELINE_IMPORT_INVALID,
                'The CSV is empty.',
                422,
                ['reason' => 'empty'],
            );
        }

        $header = array_map(
            fn (string $cell) => mb_strtolower(trim($cell, " \t\n\r\0\x0B\"'\u{FEFF}")),
            array_shift($rows),
        );

        $dateAt = $this->headerIndex($header, self::CSV_DATE_HEADERS);
        $titleAt = $this->headerIndex($header, self::CSV_TITLE_HEADERS);

        if ($dateAt === null || $titleAt === null) {
            throw new ApiException(
                ErrorCodes::TIMELINE_IMPORT_INVALID,
                'The CSV needs a date column and a title column.',
                422,
                ['reason' => 'missing_columns', 'header' => $header],
            );
        }

        $descriptionAt = $this->headerIndex($header, self::CSV_DESCRIPTION_HEADERS);

        if (count($rows) > $maxRows) {
            throw new ApiException(
                ErrorCodes::TIMELINE_IMPORT_INVALID,
                "A single import may carry at most {$maxRows} rows.",
                422,
                ['reason' => 'too_many_rows', 'rows' => count($rows), 'max' => $maxRows],
            );
        }

        $skipped = [];
        $payload = [];
        $now = now();
        $organizationId = app(TenantContext::class)->organizationId();

        foreach ($rows as $i => $row) {
            $line = $i + 2; // 1-based, plus the header row
            $title = trim((string) ($row[$titleAt] ?? ''));
            $raw = trim((string) ($row[$dateAt] ?? ''));

            if ($title === '' && $raw === '') {
                continue; // a trailing blank line is not an error
            }
            if ($title === '') {
                $skipped[] = ['line' => $line, 'reason' => 'title_missing'];

                continue;
            }

            $parsed = $this->parseImportedDate($raw);
            if ($parsed === null) {
                $skipped[] = ['line' => $line, 'reason' => 'date_invalid'];

                continue;
            }

            [$occurredAt, $allDay] = $parsed;

            $payload[] = [
                'ulid' => strtolower((string) Str::ulid()),
                'organization_id' => $organizationId,
                'timeline_id' => $timeline->id,
                'title' => mb_substr($title, 0, 255),
                'description' => $descriptionAt === null
                    ? null
                    : (mb_substr(trim((string) ($row[$descriptionAt] ?? '')), 0, 1000) ?: null),
                'occurred_at' => $occurredAt,
                'all_day' => $allDay,
                'created_by' => $user?->id,
                'created_at' => $now,
                'updated_at' => $now,
            ];
        }

        // One INSERT for the whole file: an import of 500 release notes must
        // not be 500 round trips.
        foreach (array_chunk($payload, 200) as $chunk) {
            TimelineEvent::insert($chunk);
        }

        $this->bumpEpoch();

        return ['imported' => count($payload), 'skipped' => $skipped];
    }

    // --------------------------------------------------------------- helpers

    /** Tenant-scoped lookup; a cross-tenant ulid is a 404, never a 403. */
    public function timeline(string $ulid): Timeline
    {
        return Timeline::query()->where('ulid', $ulid)->firstOrFail();
    }

    public function event(string $ulid): TimelineEvent
    {
        return TimelineEvent::query()->where('ulid', $ulid)->firstOrFail();
    }

    /**
     * Bumps the organization's timeline epoch — the cache key of the event
     * index AND the "has this organization ever used timelines?" gate.
     *
     * Written with a raw UPDATE so concurrent writers can never lose a bump to
     * a read-modify-write race, and mirrored onto the in-memory TenantContext
     * organization so the SAME request sees its own write (the resolver would
     * otherwise keep the pre-write epoch and serve a stale index).
     */
    public function bumpEpoch(?Organization $organization = null): void
    {
        $organization ??= app(TenantContext::class)->organization();

        if ($organization === null) {
            return;
        }

        $next = (int) ($organization->timelines_epoch ?? 0) + 1;

        Organization::query()
            ->whereKey($organization->id)
            ->update(['timelines_epoch' => DB::raw('coalesce(timelines_epoch, 0) + 1')]);

        $organization->setAttribute('timelines_epoch', $next);
        $organization->syncOriginalAttribute('timelines_epoch');

        // The resolver reads the epoch off the TenantContext's row. When the
        // caller handed us a DIFFERENT instance of the same organization (the
        // trash loads its own), that row would keep the stale value for the
        // rest of the request and the index would not refresh.
        $ambient = app(TenantContext::class)->organization();
        if ($ambient !== null && $ambient->id === $organization->id && $ambient !== $organization) {
            $ambient->setAttribute('timelines_epoch', $next);
            $ambient->syncOriginalAttribute('timelines_epoch');
        }
    }

    /**
     * One of three accepted shapes → [UTC CarbonImmutable, allDay]:
     *
     *   'YYYY-MM-DD'             a local calendar day, read in the org's
     *                            timezone → all-day event;
     *   'YYYY-MM-DDTHH:MM[:SS]'  a local wall-clock reading, same zone;
     *   full ISO-8601 + offset   an ABSOLUTE instant ('2026-02-14T12:00:00Z',
     *                            '…+02:00'). It already knows its zone, so it
     *                            is converted INTO the organization's, not
     *                            re-read there: the marker lands on the bucket
     *                            a viewer in that organization actually sees.
     *
     * The third shape is what `Date.toISOString()` emits, so any client that
     * builds `at` from a Date object works without a bespoke formatter. It is
     * never all-day: an instant carries a time of day by definition.
     *
     * Still no free-text strtotime on a write path — every shape is matched by
     * an explicit pattern first.
     *
     * @return array{0: CarbonImmutable, 1: bool}
     */
    public function resolveAt(string $at): array
    {
        $at = trim($at);
        $zone = $this->organizationTimezone() ?? 'UTC';

        if (preg_match(self::DATE_PATTERN, $at) === 1) {
            return [CarbonImmutable::createFromFormat('Y-m-d H:i:s', $at.' 00:00:00', $zone)->utc(), true];
        }

        if (preg_match(self::ISO_OFFSET_PATTERN, $at) === 1) {
            // The offset in the string wins; ->utc() is the storage form and
            // toApiArray renders it back in $zone.
            return [CarbonImmutable::parse(str_replace(' ', 'T', $at))->utc(), false];
        }

        if (preg_match(self::DATETIME_PATTERN, $at) === 1) {
            $normalized = str_replace('T', ' ', $at);
            if (strlen($normalized) === 16) {
                $normalized .= ':00';
            }

            return [CarbonImmutable::createFromFormat('Y-m-d H:i:s', $normalized, $zone)->utc(), false];
        }

        throw new ApiException(
            ErrorCodes::VALIDATION_FAILED,
            'The event date must be YYYY-MM-DD, YYYY-MM-DDTHH:MM, or a full ISO-8601 timestamp with an offset.',
            422,
            ['field' => 'at'],
        );
    }

    public function organizationTimezone(): ?string
    {
        $timezone = app(TenantContext::class)->organization()?->timezone;

        return is_string($timezone) && $timezone !== '' ? $timezone : null;
    }

    private function icon(mixed $icon): ?string
    {
        return is_string($icon) && in_array($icon, Timeline::ICONS, true) ? $icon : null;
    }

    /** Same allowlist the block contract uses — these values reach a style attribute. */
    private function color(mixed $color): ?string
    {
        if (! is_string($color)) {
            return null;
        }
        $trimmed = trim($color);

        return preg_match('/^(#[0-9a-f]{3,8}|var\(--[a-z0-9-]+\))$/i', $trimmed) === 1 ? $trimmed : null;
    }

    /**
     * Resolves a scope ulid to a local row id. Unknown (or cross-tenant) ulids
     * are a 404 through the global scope, exactly like every other reference.
     *
     * @param  class-string  $model
     */
    private function scopeId(string $model, mixed $ulid): ?int
    {
        if (! is_string($ulid) || $ulid === '') {
            return null;
        }

        return (int) $model::query()->where('ulid', $ulid)->firstOrFail()->id;
    }

    /** @param list<string> $candidates */
    private function headerIndex(array $header, array $candidates): ?int
    {
        foreach ($header as $i => $name) {
            if (in_array($name, $candidates, true)) {
                return (int) $i;
            }
        }

        return null;
    }

    /**
     * Sniffs the delimiter (`,` or `;` — European exports use the latter) and
     * parses. Bounded by the configured row cap before anything is inserted.
     *
     * @return list<list<string>>
     */
    private function parseCsv(string $csv): array
    {
        $csv = trim($csv);
        if ($csv === '') {
            return [];
        }

        $firstLine = strtok($csv, "\n") ?: '';
        $delimiter = substr_count($firstLine, ';') > substr_count($firstLine, ',') ? ';' : ',';

        $rows = [];
        $handle = fopen('php://memory', 'r+');
        if ($handle === false) {
            return [];
        }
        fwrite($handle, $csv);
        rewind($handle);

        while (($row = fgetcsv($handle, 0, $delimiter, '"', '\\')) !== false) {
            if ($row === [null]) {
                continue;
            }
            $rows[] = array_map(fn ($cell) => (string) ($cell ?? ''), $row);
        }

        fclose($handle);

        return $rows;
    }

    /**
     * The date shapes a spreadsheet realistically exports, in the
     * organization's timezone. Anything else is reported, never guessed:
     * `strtotime` would happily read "13/08/2026" as a US date and put the
     * marker four months away.
     *
     * @return array{0: CarbonImmutable, 1: bool}|null
     */
    private function parseImportedDate(string $raw): ?array
    {
        $raw = trim($raw);
        $zone = $this->organizationTimezone() ?? 'UTC';

        // dd/mm/yyyy — the shape a pt-BR/es spreadsheet writes.
        if (preg_match('#^(\d{2})/(\d{2})/(\d{4})$#', $raw, $m) === 1) {
            $raw = "{$m[3]}-{$m[2]}-{$m[1]}";
        }

        foreach (['Y-m-d H:i:s' => false, 'Y-m-d H:i' => false, 'Y-m-d\TH:i:s' => false, 'Y-m-d\TH:i' => false, 'Y-m-d' => true] as $format => $allDay) {
            try {
                $parsed = CarbonImmutable::createFromFormat(
                    $allDay ? $format.' H:i:s' : $format,
                    $allDay ? $raw.' 00:00:00' : $raw,
                    $zone,
                );
            } catch (Exception) {
                continue;
            }

            // createFromFormat is lenient about trailing garbage; the
            // round-trip is what actually rejects "2026-08-13-oops".
            if ($parsed !== false && $parsed->format($allDay ? $format : $format) === ($allDay ? $raw : $raw)) {
                return [$parsed->utc(), $allDay];
            }
        }

        return null;
    }
}
