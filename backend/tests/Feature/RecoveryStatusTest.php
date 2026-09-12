<?php

namespace Tests\Feature;

use App\Services\Observability\RecoveryStatus;
use Carbon\CarbonImmutable;
use Tests\TestCase;

class RecoveryStatusTest extends TestCase
{
    private string $file;

    protected function setUp(): void
    {
        parent::setUp();
        $this->file = tempnam(sys_get_temp_dir(), 'md-recovery-status-');
        config(['mad-dash.observability.recovery.status_file' => $this->file]);
    }

    protected function tearDown(): void
    {
        @unlink($this->file);
        parent::tearDown();
    }

    private function record(array $overrides = []): void
    {
        file_put_contents($this->file, json_encode(array_replace([
            'format' => 1, 'checked_at' => '2026-09-09T12:00:00Z',
            'backup_created_at' => '2026-09-09T11:00:00Z', 'backup_manifest_sha256' => str_repeat('a', 64),
            'drill' => null, 'private' => 'customer password and filename must never appear',
        ], $overrides)));
    }

    private function snapshot(string $at = '2026-09-09T12:00:00Z'): array
    {
        return app(RecoveryStatus::class)->snapshot(CarbonImmutable::parse($at));
    }

    public function test_a_recent_copy_is_not_a_passed_restore_and_no_file_details_are_exposed(): void
    {
        $this->record();
        $value = $this->snapshot();
        $this->assertSame('recent', $value['state']);
        $this->assertSame('unknown', $value['drill']['state']);
        $this->assertSame('2026-09-09T11:00:00Z', $value['createdAt']);
        $this->assertStringNotContainsString('password', json_encode($value));
        $this->assertStringNotContainsString($this->file, json_encode($value));
        $this->assertArrayNotHasKey('backup_manifest_sha256', $value);
    }

    public function test_backup_and_rehearsal_age_boundaries_are_independent(): void
    {
        config(['mad-dash.observability.recovery.max_age_hours' => 2, 'mad-dash.observability.recovery.drill_max_age_hours' => 4]);
        $this->record(['drill' => ['passed' => true, 'finished_at' => '2026-09-09T12:00:00Z']]);
        $this->assertSame('recent', $this->snapshot('2026-09-09T13:00:00Z')['state']);
        $value = $this->snapshot('2026-09-09T13:00:01Z');
        $this->assertSame('stale', $value['state']);
        $this->assertSame('passed', $value['drill']['state']);
        $this->assertSame('passed', $this->snapshot('2026-09-09T16:00:00Z')['drill']['state']);
        $this->assertSame('stale', $this->snapshot('2026-09-09T16:00:01Z')['drill']['state']);
        $this->record(['drill' => ['passed' => false, 'finished_at' => '2026-09-09T12:00:00Z']]);
        $this->assertSame('failed', $this->snapshot('2026-09-10T12:00:00Z')['drill']['state']);
    }

    public function test_missing_oversized_malformed_or_future_evidence_never_becomes_success(): void
    {
        foreach ([['format' => 2], ['checked_at' => '2026-09-10T00:00:00Z'], ['backup_created_at' => '2026-02-31T00:00:00Z'],
            ['backup_created_at' => '2026-09-09T12:00:01Z'], ['backup_manifest_sha256' => 'bad'],
            ['drill' => ['passed' => 'true', 'finished_at' => '2026-09-09T12:00:00Z']],
            ['drill' => ['passed' => true, 'finished_at' => '2026-09-09T10:00:00Z']],
            ['drill' => ['passed' => true, 'finished_at' => '2026-09-09T12:00:01Z']]] as $invalid) {
            $this->record($invalid);
            $this->assertSame('unknown', $this->snapshot()['state']);
            $this->assertNull($this->snapshot()['createdAt']);
        }
        foreach (['not json', str_repeat('x', 8193)] as $raw) {
            file_put_contents($this->file, $raw);
            $this->assertSame('unknown', $this->snapshot()['state']);
        }
        unlink($this->file);
        $this->assertSame('unknown', $this->snapshot()['state']);
        config(['mad-dash.observability.recovery.status_file' => null]);
        $this->assertSame('not_configured', $this->snapshot()['state']);
    }

    public function test_invalid_window_configuration_is_unknown(): void
    {
        $this->record();
        foreach ([0, -1, 'invalid', '2.5', 87601] as $invalid) {
            config(['mad-dash.observability.recovery.max_age_hours' => $invalid]);
            $this->assertSame('unknown', $this->snapshot()['state']);
            $this->assertNull($this->snapshot()['maxAgeHours']);
        }
    }
}
