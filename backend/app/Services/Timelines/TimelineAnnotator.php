<?php

namespace App\Services\Timelines;

use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Exception;

/**
 * Turns "these events exist" into "these events belong on THIS chart, at
 * these positions" — server-side, so the client never queries for annotations
 * and never has to know what a bucket is.
 *
 * WHY THE SERVER DECIDES. The block already carries the axis it drew
 * (`xLabels` / `categories` / bar labels), and only the server knows the
 * organization's timezone and the truncation the dialect applied. Letting the
 * client match dates to labels would mean re-implementing date bucketing in
 * three channels and getting the DST edge wrong in all of them. So the
 * annotator resolves indices here and the block ships them under `events` —
 * part of the block payload, like `k` drill keys. (`annotations` would have
 * been the obvious name; a stages block already owns that key for its
 * between-step captions.)
 *
 * THE AXIS IS TEMPORAL OR IT IS NOT. Detection is on the LABELS, not on the
 * column type: a frozen embed render, a SQL widget and a semantic model all
 * arrive here as strings, and the only thing that matters is whether those
 * strings are dates in ascending order. A category axis of product names, or a
 * date axis sorted by value, produces no annotations at all — a marker at a
 * meaningless x is worse than no marker.
 *
 * BUCKET MATH. Label i covers [t_i, t_{i+1}); the last label covers
 * [t_n-1, t_n-1 + (t_n-1 − t_n-2)), i.e. it is as wide as the step before it.
 * That makes the boundary rule unambiguous and testable: an event stamped
 * exactly at a bucket's start belongs to that bucket, an event exactly at the
 * chart's right edge is OUTSIDE the range, and nothing lands in two buckets.
 */
class TimelineAnnotator
{
    /** Block types with a temporal x-axis worth annotating. */
    public const ANNOTATABLE = ['line', 'area', 'bar', 'bars', 'combo', 'trend'];

    /** The leading date/datetime a bucket label can be. */
    private const LABEL_PATTERN = '/^(\d{4})(?:-(\d{2})(?:-(\d{2})(?:[ T](\d{2}):(\d{2})(?::(\d{2}))?)?)?)?/';

    public function __construct(
        private readonly TimelineEventResolver $resolver = new TimelineEventResolver,
    ) {}

    /**
     * Annotates one rendered block in place and returns it.
     *
     * Returns the block untouched — with zero queries — when the organization
     * has no timelines, when the block is not one of ANNOTATABLE, or when its
     * axis is not an ascending temporal one.
     *
     * @param  array<string, mixed>  $block
     * @return array<string, mixed>
     */
    public function annotate(array $block, ?int $dashboardId, ?int $datasetId): array
    {
        $type = $block['type'] ?? null;

        if (! is_string($type) || ! in_array($type, self::ANNOTATABLE, true)) {
            return $block;
        }

        // The free path: no timeline has ever existed here.
        if ($this->resolver->isEmpty()) {
            return $block;
        }

        $labels = $this->axisLabels($block);
        if ($labels === null) {
            return $block;
        }

        $starts = $this->bucketStarts($labels);
        if ($starts === null) {
            return $block;
        }

        $events = $this->resolver->forRender($dashboardId, $datasetId);
        if ($events === []) {
            return $block;
        }

        $timezone = $this->organizationTimezone();
        $rangeEnd = $this->rangeEnd($starts);
        $max = max(1, (int) config('mad-dash.timelines.max_events_per_block', 60));

        $matched = [];
        $dropped = 0;

        foreach ($events as $event) {
            $at = $this->localInstant($event['occurredAt'], $timezone);
            if ($at === null) {
                continue;
            }

            $index = $this->bucketOf($at, $starts, $rangeEnd);
            if ($index === null) {
                continue;
            }

            if (count($matched) >= $max) {
                $dropped++;

                continue;
            }

            $matched[] = [
                'id' => $event['ulid'],
                'x' => $index,
                'title' => $event['title'],
                // Always a full local datetime, never a bare date: 'YYYY-MM-DD'
                // is parsed as UTC midnight by JS `Date`, which would render
                // the day before in every negative-offset timezone.
                'date' => $at->format('Y-m-d\TH:i:s'),
                'allDay' => $event['allDay'],
                'color' => $event['color'],
                'icon' => $event['icon'],
                'timeline' => $event['timeline'],
            ] + ($event['description'] === null || $event['description'] === ''
                ? []
                : ['description' => $event['description']]);
        }

        if ($matched === []) {
            return $block;
        }

        // Stable order: by position, then by instant — the collapsing rule on
        // the client groups by x and expects them adjacent.
        usort($matched, fn (array $a, array $b) => [$a['x'], $a['date']] <=> [$b['x'], $b['date']]);

        // Flat, like every other block field — and `annotations` is already
        // taken on a stages block (its between-step captions).
        $block['events'] = $matched;
        if ($dropped > 0) {
            $block['eventsDropped'] = $dropped;
        }

        return $block;
    }

    /**
     * The block's category axis, or null when it has none.
     *
     * A HORIZONTAL bar chart is excluded on purpose: its category axis is
     * vertical, so a "vertical marker line at a date" would be drawn across
     * the wrong axis.
     *
     * @param  array<string, mixed>  $block
     * @return list<string>|null
     */
    private function axisLabels(array $block): ?array
    {
        if (($block['horizontal'] ?? false) === true) {
            return null;
        }

        $raw = match ($block['type']) {
            'line', 'area', 'trend' => $block['xLabels'] ?? null,
            'bars', 'combo' => $block['categories'] ?? null,
            'bar' => array_map(
                fn ($item) => is_array($item) ? ($item['label'] ?? null) : null,
                is_array($block['data'] ?? null) ? $block['data'] : [],
            ),
            default => null,
        };

        if (! is_array($raw) || count($raw) < 2) {
            return null;
        }

        $labels = [];
        foreach ($raw as $label) {
            if (! is_string($label)) {
                return null;
            }
            $labels[] = $label;
        }

        return $labels;
    }

    /**
     * Parses every label into an instant, refusing the axis unless ALL of them
     * parse and they are strictly ascending. Strictness is the point: a chart
     * ordered by value happens to hold dates too, and putting a "deploy"
     * marker between two unordered days would be a lie drawn confidently.
     *
     * @param  list<string>  $labels
     * @return list<CarbonImmutable>|null
     */
    private function bucketStarts(array $labels): ?array
    {
        $starts = [];
        $previous = null;

        foreach ($labels as $label) {
            $at = $this->parseLabel($label);
            if ($at === null) {
                return null;
            }
            if ($previous !== null && $at <= $previous) {
                return null;
            }
            $previous = $at;
            $starts[] = $at;
        }

        return $starts;
    }

    /**
     * The exclusive right edge of the whole range: the last bucket is as wide
     * as the step that precedes it.
     *
     * @param  list<CarbonImmutable>  $starts
     */
    private function rangeEnd(array $starts): CarbonImmutable
    {
        $last = $starts[count($starts) - 1];
        $previous = $starts[count($starts) - 2];

        return $last->addSeconds(max(1, $last->getTimestamp() - $previous->getTimestamp()));
    }

    /**
     * Index of the bucket containing `$at`, or null when it falls outside.
     * Half-open on purpose: [start_i, start_{i+1}).
     *
     * @param  list<CarbonImmutable>  $starts
     */
    private function bucketOf(CarbonImmutable $at, array $starts, CarbonImmutable $end): ?int
    {
        if ($at < $starts[0] || $at >= $end) {
            return null;
        }

        // Binary search — an axis may legitimately be 1000 buckets wide and
        // the organization may have thousands of events.
        $low = 0;
        $high = count($starts) - 1;

        while ($low < $high) {
            $mid = intdiv($low + $high + 1, 2);
            if ($starts[$mid] <= $at) {
                $low = $mid;
            } else {
                $high = $mid - 1;
            }
        }

        return $low;
    }

    /** A bucket label → instant, in the organization's own clock. */
    private function parseLabel(string $label): ?CarbonImmutable
    {
        $label = trim($label);

        if (preg_match(self::LABEL_PATTERN, $label, $m) !== 1) {
            return null;
        }

        // Plausible-year guard. Without it a bar chart of numeric categories
        // ("1000", "2000", "3000") would read as an ascending year axis and
        // collect markers it has no business showing.
        $year = (int) $m[1];
        if ($year < 1900 || $year > 2200) {
            return null;
        }

        $month = isset($m[2]) && $m[2] !== '' ? (int) $m[2] : 1;
        $day = isset($m[3]) && $m[3] !== '' ? (int) $m[3] : 1;
        $hour = isset($m[4]) && $m[4] !== '' ? (int) $m[4] : 0;
        $minute = isset($m[5]) && $m[5] !== '' ? (int) $m[5] : 0;
        $second = isset($m[6]) && $m[6] !== '' ? (int) $m[6] : 0;

        if ($month < 1 || $month > 12 || $day < 1 || $day > 31 || $hour > 23 || $minute > 59 || $second > 59) {
            return null;
        }

        // Whatever followed the timestamp must be separator-ish; a label like
        // "2026-08-14 (prévia)" is still the 14th, "2026x" is not a date.
        $consumed = strlen($m[0]);
        $rest = substr($label, $consumed);
        if ($rest !== '' && preg_match('/^[\s.,:+\-Z(\[]/i', $rest) !== 1) {
            return null;
        }

        try {
            // Labels are already expressed in the organization's clock (the
            // dialect converted before truncating), so they are parsed as
            // NAIVE local time — no second conversion here.
            return CarbonImmutable::create($year, $month, $day, $hour, $minute, $second, 'UTC');
        } catch (Exception) {
            return null;
        }
    }

    /**
     * The event's instant on the same clock the labels are on.
     *
     * Events are stored in UTC; the labels are already local, so the event is
     * shifted into the organization's zone and then read as a naive local
     * instant (same base zone as the labels above).
     */
    private function localInstant(string $occurredAt, ?string $timezone): ?CarbonImmutable
    {
        try {
            $at = CarbonImmutable::parse($occurredAt, 'UTC');
        } catch (Exception) {
            return null;
        }

        if ($timezone !== null) {
            $at = $at->setTimezone($timezone);
        }

        return CarbonImmutable::create(
            (int) $at->format('Y'),
            (int) $at->format('n'),
            (int) $at->format('j'),
            (int) $at->format('G'),
            (int) $at->format('i'),
            (int) $at->format('s'),
            'UTC',
        );
    }

    private function organizationTimezone(): ?string
    {
        $timezone = app(TenantContext::class)->organization()?->timezone;

        return is_string($timezone) && $timezone !== '' ? $timezone : null;
    }
}
