<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Access\RowSecurityInventory;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

class RowSecurityInventoryController extends ApiController
{
    public function show(Request $request, RowSecurityInventory $inventory): JsonResponse
    {
        return $this->ok($inventory->inspect($request->user()));
    }
}
