<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use Illuminate\Http\JsonResponse;

class HealthController extends ApiController
{
    public function show(): JsonResponse
    {
        return $this->ok(['status' => 'ok', 'version' => config('app.version', 'dev')]);
    }
}
