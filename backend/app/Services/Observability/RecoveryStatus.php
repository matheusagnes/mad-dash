<?php

namespace App\Services\Observability;

use Carbon\CarbonImmutable;
use DateTimeImmutable;
use DateTimeZone;
use Throwable;

/** Reads only an operator-configured minimal report, never the backup bundle. */
final class RecoveryStatus
{
    public function snapshot(CarbonImmutable $now): array
    {
        $path = config('mad-dash.observability.recovery.status_file');
        $backupHours = $this->hours(config('mad-dash.observability.recovery.max_age_hours', 48));
        $drillHours = $this->hours(config('mad-dash.observability.recovery.drill_max_age_hours', 720));
        $empty = [
            'state' => $path ? 'unknown' : 'not_configured',
            'createdAt' => null, 'checkedAt' => null, 'maxAgeHours' => $backupHours,
            'drill' => ['state' => 'unknown', 'finishedAt' => null, 'maxAgeHours' => $drillHours],
        ];
        if (! is_string($path) || $path === '' || $backupHours === null || $drillHours === null) {
            return $empty;
        }

        try {
            if (! is_file($path) || ! is_readable($path)) {
                return $empty;
            }
            $raw = file_get_contents($path, false, null, 0, 8193);
            if ($raw === false || strlen($raw) > 8192) {
                return $empty;
            }
            $data = json_decode($raw, true, 16, JSON_THROW_ON_ERROR);
            if (! is_array($data) || ($data['format'] ?? null) !== 1
                || ! is_string($data['backup_manifest_sha256'] ?? null)
                || ! preg_match('/^[a-f0-9]{64}$/D', $data['backup_manifest_sha256'])
                || ! array_key_exists('drill', $data)) {
                return $empty;
            }
            $created = $this->timestamp($data['backup_created_at'] ?? null);
            $checked = $this->timestamp($data['checked_at'] ?? null);
            if ($created === null || $checked === null || $created > $checked || $checked > $now->getTimestamp()) {
                return $empty;
            }
            $drill = $empty['drill'];
            if ($data['drill'] !== null) {
                $record = $data['drill'];
                if (! is_array($record) || ! is_bool($record['passed'] ?? null)) {
                    return $empty;
                }
                $finished = $this->timestamp($record['finished_at'] ?? null);
                if ($finished === null || $finished < $created || $finished > $checked) {
                    return $empty;
                }
                $drill = [
                    'state' => ! $record['passed'] ? 'failed' : ($now->getTimestamp() - $finished > $drillHours * 3600 ? 'stale' : 'passed'),
                    'finishedAt' => $record['finished_at'], 'maxAgeHours' => $drillHours,
                ];
            }

            return [
                'state' => $now->getTimestamp() - $created > $backupHours * 3600 ? 'stale' : 'recent',
                'createdAt' => $data['backup_created_at'], 'checkedAt' => $data['checked_at'],
                'maxAgeHours' => $backupHours, 'drill' => $drill,
            ];
        } catch (Throwable) {
            // Missing/corrupt/unreadable evidence must not become a success claim
            // or disclose a host path, file contents or parser exception.
            return $empty;
        }
    }

    private function hours(mixed $value): ?int
    {
        return filter_var($value, FILTER_VALIDATE_INT, ['options' => ['min_range' => 1, 'max_range' => 87600]]) ?: null;
    }

    private function timestamp(mixed $value): ?int
    {
        if (! is_string($value)) {
            return null;
        }
        $date = DateTimeImmutable::createFromFormat('!Y-m-d\TH:i:s\Z', $value, new DateTimeZone('UTC'));

        return $date !== false && $date->format('Y-m-d\TH:i:s\Z') === $value ? $date->getTimestamp() : null;
    }
}
