<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\DemoSession;
use App\Services\Demo\DemoSessions;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

class DemoController extends ApiController
{
    public function config(DemoSessions $sessions): JsonResponse
    {
        return $this->ok(['enabled' => (bool) config('demo.enabled'), 'runtimeSupported' => $sessions->runtimeSupported(), 'minutes' => $sessions->minutes()]);
    }

    public function start(Request $request, DemoSessions $sessions): JsonResponse
    {
        abort_unless(config('demo.enabled'), 404);
        $data = $request->validate(['locale' => ['required', 'in:pt-BR,en,es']]);

        return $this->created($sessions->start($data['locale']));
    }

    public function reset(Request $request, DemoSessions $sessions): JsonResponse
    {
        $session = $request->attributes->get('demoSession');
        abort_unless($session instanceof DemoSession, 404);

        return $this->created($sessions->start($request->user()->locale, $session));
    }
}
