<?php

namespace App\Services\Notifications;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use DateTimeImmutable;
use DateTimeInterface;
use DateTimeZone;

/** Age of the latest observed value in an explicitly selected table date column. */
class DataAge
{
    /** Date candidates only; discovery does not assert that a future value is usable. */
    public function names(array $block): array
    {
        $names = [];
        foreach ($this->columns($block) as $name => $values) {
            $present = array_values(array_filter($values, fn ($value) => $value !== null && $value !== ''));
            if ($present !== [] && count(array_filter($present, fn ($value) => $this->date($value) !== null)) === count($present)) {
                $names[] = (string) $name;
            }
        }
        sort($names);

        return $names;
    }

    public function reading(array $block, string $metric, array $meta = [], ?DateTimeInterface $at = null): array
    {
        if (($meta['truncated'] ?? false) || in_array('cells_truncated', $meta['warnings'] ?? [], true)) {
            $this->invalid('data_age_truncated');
        }
        $matches = array_filter($this->columns($block), fn ($key) => strcasecmp((string) $key, $metric) === 0, ARRAY_FILTER_USE_KEY);
        if (count($matches) !== 1) {
            $this->invalid();
        }
        $latest = null;
        foreach (reset($matches) as $value) {
            if ($value === null || $value === '') {
                continue;
            }
            $date = $this->date($value);
            if ($date === null) {
                $this->invalid();
            }
            if ($latest === null || $date > $latest) {
                $latest = $date;
            }
        }
        if ($latest === null) {
            $this->invalid();
        }
        $at ??= now();
        if ($latest > $at) {
            $this->invalid('data_age_future');
        }
        $hours = ((float) $at->format('U.u') - (float) $latest->format('U.u')) / 3600;

        return ['value' => $hours, 'freshness' => [
            'latestAt' => $latest->setTimezone(new DateTimeZone('UTC'))->format('Y-m-d\TH:i:s.u\Z'),
            'evaluatedAt' => $at->format(DateTimeInterface::ATOM),
            'unit' => 'hours',
        ]];
    }

    private function columns(array $block): array
    {
        if (($block['type'] ?? '') !== 'table') {
            return [];
        }
        $columns = [];
        foreach ($block['rows'] ?? [] as $row) {
            foreach ($row as $key => $value) {
                $columns[$key][] = $value;
            }
        }

        return $columns;
    }

    /** Unambiguous calendar dates or timestamps. Unzoned database values use UTC. */
    private function date(mixed $value): ?DateTimeImmutable
    {
        if (! is_string($value) || ! preg_match('/^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,6}))?(Z|[+-]\d{2}:\d{2})?)?$/D', $value, $parts)) {
            return null;
        }
        if (! checkdate((int) $parts[2], (int) $parts[3], (int) $parts[1])
            || (isset($parts[4]) && ((int) $parts[4] > 23 || (int) $parts[5] > 59 || (int) $parts[6] > 59))) {
            return null;
        }
        $zone = $parts[8] ?? '';
        if ($zone !== '' && $zone !== 'Z' && ((int) substr($zone, 1, 2) > 14
            || (int) substr($zone, 4, 2) > 59 || ((int) substr($zone, 1, 2) === 14 && substr($zone, 4, 2) !== '00'))) {
            return null;
        }

        return new DateTimeImmutable($value, new DateTimeZone('UTC'));
    }

    private function invalid(string $reason = 'data_age_unavailable'): never
    {
        throw new ApiException(ErrorCodes::ALERT_METRIC_UNAVAILABLE,
            'Data age needs a complete table result and a date column with a latest non-future date. Use YYYY-MM-DD or ISO timestamps; unzoned values are UTC.',
            422, ['reason' => $reason]);
    }
}
