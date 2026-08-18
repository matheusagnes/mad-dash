<?php

namespace App\Http\Controllers;

use Illuminate\Contracts\Pagination\LengthAwarePaginator;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Resources\Json\JsonResource;
use Illuminate\Routing\Controller;

/**
 * Base controller enforcing the single response envelope:
 *   success: {data, meta?}   error: {error:{code,message,details}}
 * Controllers must never call response()->json() directly.
 */
abstract class ApiController extends Controller
{
    protected function ok(mixed $data, array $meta = []): JsonResponse
    {
        $payload = ['data' => $data instanceof JsonResource ? $data->resolve() : $data];

        if ($meta !== []) {
            $payload['meta'] = $meta;
        }

        return response()->json($payload);
    }

    protected function created(mixed $data, array $meta = []): JsonResponse
    {
        return $this->ok($data, $meta)->setStatusCode(201);
    }

    protected function noContent(): JsonResponse
    {
        return response()->json(null, 204);
    }

    protected function paginated(LengthAwarePaginator $paginator, ?callable $map = null): JsonResponse
    {
        $items = collect($paginator->items());

        if ($map !== null) {
            $items = $items->map($map);
        }

        return response()->json([
            'data' => $items->values(),
            'meta' => [
                'page' => $paginator->currentPage(),
                'perPage' => $paginator->perPage(),
                'total' => $paginator->total(),
            ],
        ]);
    }
}
