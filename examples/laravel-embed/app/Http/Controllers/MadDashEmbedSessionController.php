<?php

namespace App\Http\Controllers;

use App\Services\MadDashEmbed;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use RuntimeException;

final class MadDashEmbedSessionController
{
    public function __invoke(Request $request, MadDashEmbed $broker): JsonResponse
    {
        $user = $request->user();
        abort_unless($user, 401);
        $active = $request->session()->get('active_account_id');
        abort_unless(is_int($active) || is_string($active), 403);
        // This relation must include only current memberships allowed to read reports.
        $account = $user->reportingAccounts()->whereKey($active)->first();
        abort_unless($account && is_string($account->mad_dash_customer_id) && $account->mad_dash_customer_id !== '', 403);

        try {
            $session = $broker->mint($account->mad_dash_customer_id, 'user:'.$user->getAuthIdentifier().':account:'.$account->getKey());
        } catch (ConnectionException|RuntimeException) {
            return response()->json(['message' => 'Analytics is temporarily unavailable.'], 503)
                ->header('Cache-Control', 'no-store, private');
        }

        return response()->json($session)->header('Cache-Control', 'no-store, private');
    }
}
