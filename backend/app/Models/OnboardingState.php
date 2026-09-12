<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use App\Services\Onboarding\OnboardingService;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * One member's first-run progress inside one organization.
 *
 * Deliberately dumb: it stores WHEN each thing happened and nothing about
 * whether the workspace is actually set up. That second question is answered
 * live by {@see OnboardingService::facts()} from the
 * real content, so a user who connected a database on their own — outside the
 * flow — never sees a checklist that disagrees with their own studio.
 */
class OnboardingState extends Model
{
    use BelongsToOrganization;
    use HasUlid;

    /** Steps the flow walks, in order. `invite` is explicitly optional. */
    public const STEPS = ['connect', 'dashboard', 'invite'];

    /** Steps that must be done before the flow counts as completed. */
    public const REQUIRED_STEPS = ['connect', 'dashboard'];

    protected $fillable = [
        'organization_id', 'user_id', 'steps', 'intent',
        'started_at', 'skipped_at', 'completed_at', 'sample_data_at',
    ];

    protected $attributes = [
        'steps' => '{}',
    ];

    protected function casts(): array
    {
        return [
            'steps' => 'array',
            'started_at' => 'datetime',
            'skipped_at' => 'datetime',
            'completed_at' => 'datetime',
            'sample_data_at' => 'datetime',
        ];
    }

    public function user(): BelongsTo
    {
        return $this->belongsTo(User::class);
    }

    /** ISO-8601 instant a step was marked done, or null. */
    public function stepAt(string $step): ?string
    {
        $steps = is_array($this->steps) ? $this->steps : [];
        $at = $steps[$step] ?? null;

        return is_string($at) && $at !== '' ? $at : null;
    }

    public function hasStep(string $step): bool
    {
        return $this->stepAt($step) !== null;
    }

    /**
     * Wire shape. `facts` and the derived flags are added by the service —
     * the model only knows what it stored.
     */
    public function toApiArray(): array
    {
        $steps = [];
        foreach (self::STEPS as $step) {
            $steps[$step] = $this->stepAt($step);
        }

        return [
            'steps' => $steps,
            'intent' => $this->intent,
            'startedAt' => $this->started_at?->toIso8601String(),
            'skippedAt' => $this->skipped_at?->toIso8601String(),
            'completedAt' => $this->completed_at?->toIso8601String(),
            'sampleDataAt' => $this->sample_data_at?->toIso8601String(),
        ];
    }
}
