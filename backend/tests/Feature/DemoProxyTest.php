<?php

namespace Tests\Feature;

use Illuminate\Http\Request;
use Illuminate\Support\Facades\Route;
use Tests\TestCase;

class DemoProxyTest extends TestCase
{
    public function test_forwarded_client_identity_requires_a_configured_trusted_proxy(): void
    {
        Route::get('/proxy-review', fn (Request $request) => response()->json(['ip' => $request->ip()]));
        config(['trustedproxy.proxies' => null]);
        $this->withServerVariables(['REMOTE_ADDR' => '192.0.2.1'])
            ->withHeader('X-Forwarded-For', '198.51.100.7')
            ->getJson('/proxy-review')->assertOk()->assertJsonPath('ip', '192.0.2.1');
        config(['trustedproxy.proxies' => '192.0.2.1']);
        $this->getJson('/proxy-review')->assertOk()->assertJsonPath('ip', '198.51.100.7');
        $this->withServerVariables(['REMOTE_ADDR' => '192.0.2.2'])
            ->getJson('/proxy-review')->assertOk()->assertJsonPath('ip', '192.0.2.2');
    }
}
