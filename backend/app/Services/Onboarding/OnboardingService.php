<?php

namespace App\Services\Onboarding;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\OnboardingState;
use App\Models\Organization;
use App\Models\User;
use App\Services\Access\AccessPolicy;
use Illuminate\Database\QueryException;

/**
 * First-run setup state: what the member has done, what the workspace already
 * shows, and whether the studio should still offer the tour.
 *
 * Two sources of truth, on purpose:
 *
 *  - the STORED row says what the member did *through the flow* (and when the
 *    flow was opened, skipped or finished). It is the only thing that decides
 *    whether the user gets prompted, and it never resets itself;
 *  - the LIVE facts say what the workspace actually contains. A step whose
 *    outcome already exists reads as done even if nobody clicked it, which is
 *    what makes the checklist resumable: connect a database by hand, come
 *    back, and step 1 is already ticked instead of lying to you.
 *
 * Everything here is idempotent. Marking the same step twice keeps the FIRST
 * timestamp, because "when did this workspace get its first dashboard" is a
 * fact about the workspace, not about the last click.
 */
class OnboardingService
{
    public function __construct(private readonly SampleDataInstaller $sample) {}

    /**
     * The member's row, created on first read.
     *
     * `firstOrCreate` races under two tabs opening the studio at once; the
     * unique (organization_id, user_id) index turns that race into a
     * constraint violation, which we resolve by reading the winner's row.
     */
    public function stateFor(Organization $organization, User $user): OnboardingState
    {
        $attributes = ['organization_id' => $organization->id, 'user_id' => $user->id];

        try {
            return OnboardingState::firstOrCreate($attributes, ['steps' => []]);
        } catch (QueryException) {
            return OnboardingState::query()->where($attributes)->firstOrFail();
        }
    }

    /**
     * Stamps `started_at` the first time the flow is opened. This is what
     * makes the auto-redirect fire exactly once per member per workspace —
     * skipping, finishing or simply navigating away all leave it set.
     */
    public function markStarted(OnboardingState $state): OnboardingState
    {
        if ($state->started_at === null) {
            $state->started_at = now();
            $state->save();
        }

        return $state;
    }

    /**
     * Records a step. Unknown steps are ignored rather than stored, so a stale
     * client cannot grow the map with keys nothing reads.
     */
    public function completeStep(OnboardingState $state, string $step): OnboardingState
    {
        if (! in_array($step, OnboardingState::STEPS, true)) {
            return $state;
        }

        $steps = is_array($state->steps) ? $state->steps : [];

        // Idempotent: a repeat click must not move the timestamp.
        if (! isset($steps[$step])) {
            $steps[$step] = now()->toIso8601String();
            $state->steps = $steps;
        }

        if ($state->started_at === null) {
            $state->started_at = now();
        }

        $state->save();

        return $this->settleCompletion($state);
    }

    /** "Pular por agora": stops the prompt without pretending the work is done. */
    public function skip(OnboardingState $state): OnboardingState
    {
        if ($state->skipped_at === null) {
            $state->skipped_at = now();
        }
        if ($state->started_at === null) {
            $state->started_at = now();
        }
        $state->save();

        return $state;
    }

    /** Back to a clean first run — the escape hatch for "show me that again". */
    public function reset(OnboardingState $state): OnboardingState
    {
        $state->forceFill([
            'steps' => [],
            'started_at' => null,
            'skipped_at' => null,
            'completed_at' => null,
            // sample_data_at is a fact about the workspace, not about the
            // tour: replaying the tour must not claim the data is gone.
        ])->save();

        return $state;
    }

    /** Records the one-click sample load (the data itself is the installer's job). */
    public function markSampleData(OnboardingState $state): OnboardingState
    {
        if ($state->sample_data_at === null) {
            $state->sample_data_at = now();
            $state->save();
        }

        return $this->completeStep($state, 'connect');
    }

    /**
     * What the workspace actually contains right now. A handful of `exists()`
     * probes on indexed, org-scoped tables — cheap enough to answer on every
     * studio boot, which is what keeps the checklist honest.
     *
     * The two `sample*` ulids are what let an empty list offer "ver exemplo"
     * only when there is genuinely an example to show: a link to a demo
     * object that was never installed is worse than no link.
     *
     * @return array<string, bool|int|string|null>
     */
    public function facts(Organization $organization, ?User $user = null): array
    {
        $business = app(BusinessSampleInstaller::class)->existing($organization);
        $access = app(AccessPolicy::class);
        if ($business && (! $access->canSeeDataSource($user, $business['dataSource'])
            || ! $access->canSeeItem($user, $business['dataset'])
            || ! $access->canSeeItem($user, $business['dashboard']))) {
            $business = null;
        }
        $sampleDashboard = $business['dashboard']->ulid ?? Dashboard::query()
            ->where('slug', SampleDataInstaller::DASHBOARD_SLUG)
            ->value('ulid');

        $sampleModel = $business['dataset']->ulid ?? Dataset::query()
            ->where('slug', SampleDataInstaller::DATASET_SLUG)
            ->value('ulid');

        return [
            'hasDataSource' => DataSource::query()->exists(),
            'hasModel' => Dataset::query()->exists(),
            'hasDashboard' => Dashboard::query()->exists(),
            'hasPublishedDashboard' => Dashboard::query()->whereNotNull('published_version_id')->exists(),
            'sampleData' => $business !== null || $this->sample->isInstalled($organization),
            'sampleDashboard' => $sampleDashboard === null ? null : (string) $sampleDashboard,
            'sampleModel' => $sampleModel === null ? null : (string) $sampleModel,
            'memberCount' => $organization->users()->count(),
        ];
    }

    /**
     * The full payload the studio renders the checklist from.
     *
     * `shouldPrompt` is the ONLY flag the auto-redirect reads: the flow has
     * never been opened, was not skipped, is not finished, and there is
     * genuinely nothing in the workspace yet. An organization that already has
     * dashboards never greets a new member with a setup wizard.
     */
    public function snapshot(Organization $organization, User $user): array
    {
        $state = $this->stateFor($organization, $user);
        $state = $this->settleCompletion($state);
        $facts = $this->facts($organization, $user);

        $done = [];
        foreach (OnboardingState::STEPS as $step) {
            $done[$step] = $state->hasStep($step) || $this->stepSatisfiedBy($step, $facts);
        }

        $next = null;
        foreach (OnboardingState::STEPS as $step) {
            if ($done[$step] === false) {
                $next = $step;
                break;
            }
        }

        $requiredDone = true;
        foreach (OnboardingState::REQUIRED_STEPS as $step) {
            $requiredDone = $requiredDone && $done[$step];
        }

        return $state->toApiArray() + [
            'done' => $done,
            'nextStep' => $next,
            'facts' => $facts,
            'requiredDone' => $requiredDone,
            'shouldPrompt' => $state->started_at === null
                && $state->skipped_at === null
                && $state->completed_at === null
                && $facts['hasDashboard'] === false,
        ];
    }

    /**
     * A step whose OUTCOME already exists in the workspace counts as done —
     * that is what lets a user leave the flow, build things by hand, and come
     * back to a checklist that agrees with reality.
     *
     * @param  array<string, bool|int>  $facts
     */
    private function stepSatisfiedBy(string $step, array $facts): bool
    {
        return match ($step) {
            'connect' => (bool) $facts['hasDataSource'],
            'dashboard' => (bool) $facts['hasDashboard'],
            'invite' => ((int) $facts['memberCount']) > 1,
            default => false,
        };
    }

    /** Stamps `completed_at` once every required step is recorded. */
    private function settleCompletion(OnboardingState $state): OnboardingState
    {
        if ($state->completed_at !== null) {
            return $state;
        }

        foreach (OnboardingState::REQUIRED_STEPS as $step) {
            if (! $state->hasStep($step)) {
                return $state;
            }
        }

        $state->completed_at = now();
        $state->save();

        return $state;
    }
}
