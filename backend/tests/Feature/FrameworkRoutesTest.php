<?php

namespace Tests\Feature;

use Tests\TestCase;

/** Small routes that a proxy, a load balancer or an MCP client relies on. */
class FrameworkRoutesTest extends TestCase
{
    public function test_landing_liveness_and_csrf_routes_answer_without_a_database(): void
    {
        $this->get('/')->assertOk();
        $this->get('/up')->assertOk();
        $this->get('/sanctum/csrf-cookie')->assertNoContent();
    }

    public function test_the_mcp_endpoint_only_accepts_post(): void
    {
        $this->get('/mcp/v1')->assertStatus(405);
        $this->delete('/mcp/v1')->assertStatus(405);
    }
}
