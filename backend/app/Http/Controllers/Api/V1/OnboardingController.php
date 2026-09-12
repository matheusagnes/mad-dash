<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Organization;
use App\Services\Onboarding\BusinessSampleInstaller;
use App\Services\Onboarding\OnboardingService;
use App\Services\Onboarding\SampleDataInstaller;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * First-run setup.
 *
 *   GET    /onboarding                 the checklist snapshot (never mutates)
 *   POST   /onboarding/start           "I opened the flow" — silences the prompt
 *   POST   /onboarding/steps/{step}    mark one step done (idempotent)
 *   POST   /onboarding/skip            "pular por agora"
 *   POST   /onboarding/reset           replay the flow from the help menu
 *   POST   /onboarding/sample-data     load the demo warehouse in one click
 *
 * Everything except the sample load is viewer-safe: the checklist is personal
 * progress, and a viewer who cannot create content still benefits from being
 * told what the studio is. Loading sample data writes real objects, so it
 * carries the ordinary editor gate.
 */
class OnboardingController extends ApiController
{
    public function __construct(
        private readonly OnboardingService $onboarding,
        private readonly SampleDataInstaller $installer,
    ) {}

    public function show(Request $request): JsonResponse
    {
        return $this->ok($this->onboarding->snapshot($this->organization(), $request->user()));
    }

    public function start(Request $request): JsonResponse
    {
        $organization = $this->organization();
        $this->onboarding->markStarted($this->onboarding->stateFor($organization, $request->user()));

        return $this->ok($this->onboarding->snapshot($organization, $request->user()));
    }

    /** A personal suggestion preference, never an authorization or completion flag. */
    public function intent(Request $request): JsonResponse
    {
        $data = $request->validate(['intent' => ['present', 'nullable', 'in:business,embed']]);
        $organization = $this->organization();
        $this->onboarding->stateFor($organization, $request->user())
            ->update(['intent' => $data['intent']]);

        return $this->ok($this->onboarding->snapshot($organization, $request->user()));
    }

    public function completeStep(Request $request, string $step): JsonResponse
    {
        $organization = $this->organization();
        $this->onboarding->completeStep(
            $this->onboarding->stateFor($organization, $request->user()),
            $step,
        );

        return $this->ok($this->onboarding->snapshot($organization, $request->user()));
    }

    public function skip(Request $request): JsonResponse
    {
        $organization = $this->organization();
        $this->onboarding->skip($this->onboarding->stateFor($organization, $request->user()));

        return $this->ok($this->onboarding->snapshot($organization, $request->user()));
    }

    public function reset(Request $request): JsonResponse
    {
        $organization = $this->organization();
        $this->onboarding->reset($this->onboarding->stateFor($organization, $request->user()));

        return $this->ok($this->onboarding->snapshot($organization, $request->user()));
    }

    /**
     * Loads the sample warehouse. Idempotent: a second call re-uses the
     * existing objects and answers with the same ulids, so a double click
     * cannot mint a second copy.
     */
    public function sampleData(Request $request): JsonResponse
    {
        $organization = $this->organization();
        $user = $request->user();

        $data = $request->validate([
            'profile' => ['sometimes', 'required', 'in:classic,business'],
            'locale' => ['sometimes', 'required', 'in:pt-BR,en,es'],
        ]);
        $result = ($data['profile'] ?? 'classic') === 'business'
            ? app(BusinessSampleInstaller::class)->install($organization, $user, $data['locale'] ?? $user->locale ?? 'en')
            : $this->installer->install($organization, $user);

        $this->onboarding->markSampleData($this->onboarding->stateFor($organization, $user));

        return $this->ok(
            [
                'dataSource' => ['ulid' => $result['dataSource']->ulid, 'name' => $result['dataSource']->name],
                'dataset' => ['ulid' => $result['dataset']->ulid, 'name' => $result['dataset']->name],
                'dashboard' => ['ulid' => $result['dashboard']->ulid, 'name' => $result['dashboard']->name],
                'created' => $result['created'],
            ],
            ['onboarding' => $this->onboarding->snapshot($organization, $user)],
        );
    }

    /** The `org` middleware always resolved one before this controller runs. */
    private function organization(): Organization
    {
        $organization = app(TenantContext::class)->organization();

        abort_if($organization === null, 404);

        return $organization;
    }
}
