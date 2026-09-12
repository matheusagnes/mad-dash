<?php

namespace App\Support;

use App\Exceptions\ApiException;
use Illuminate\Http\Request;

final class DashboardFilterInput
{
    /** Values keyed by dashboard filter key, separate from SQL parameters. */
    public static function read(Request $request): array
    {
        $raw = $request->query('filters');
        if ($raw === null || $raw === '') {
            return [];
        }
        if (is_string($raw)) {
            $decoded = json_decode($raw);
            if (! $decoded instanceof \stdClass) {
                throw new ApiException(ErrorCodes::PARAMS_INVALID, 'The filters query argument must be a JSON object.', 422);
            }

            return (array) $decoded;
        }
        if (is_array($raw) && ($raw === [] || ! array_is_list($raw))) {
            return $raw;
        }
        throw new ApiException(ErrorCodes::PARAMS_INVALID, 'The filters query argument must be a JSON object.', 422);
    }
}
