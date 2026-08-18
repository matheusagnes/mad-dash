<?php

namespace Tests\Unit\Ai;

use App\Ai\AssistantContext;
use PHPUnit\Framework\TestCase;

/** The page context the dock sends with every turn. */
class AssistantContextTest extends TestCase
{
    public function test_an_absent_payload_produces_an_empty_context(): void
    {
        $context = AssistantContext::fromArray(null);

        $this->assertTrue($context->isEmpty());
        $this->assertSame('', $context->toInstructionFragment());
    }

    public function test_blank_and_non_string_values_are_dropped(): void
    {
        $context = AssistantContext::fromArray([
            'route' => '   ',
            'dashboardUlid' => 123,
            'datasetUlid' => null,
        ]);

        $this->assertTrue($context->isEmpty());
    }

    public function test_the_fragment_names_every_provided_anchor(): void
    {
        $context = AssistantContext::fromArray([
            'route' => '/dashboards/sales/edit',
            'dashboardUlid' => str_repeat('a', 26),
            'datasetUlid' => str_repeat('b', 26),
        ]);

        $fragment = $context->toInstructionFragment();

        $this->assertFalse($context->isEmpty());
        $this->assertStringContainsString('/dashboards/sales/edit', $fragment);
        $this->assertStringContainsString(str_repeat('a', 26), $fragment);
        $this->assertStringContainsString(str_repeat('b', 26), $fragment);
    }

    public function test_values_are_length_capped(): void
    {
        $context = AssistantContext::fromArray(['route' => str_repeat('x', 500)]);

        $this->assertSame(200, mb_strlen((string) $context->route));
    }

    public function test_a_widget_ulid_alone_is_a_non_empty_context(): void
    {
        $context = AssistantContext::fromArray(['widgetUlid' => str_repeat('w', 26)]);

        $this->assertFalse($context->isEmpty());
        $this->assertStringContainsString(str_repeat('w', 26), $context->toInstructionFragment());
    }

    public function test_resolved_names_are_rendered_next_to_the_ulid(): void
    {
        $context = new AssistantContext(
            route: '/dashboards/abc/edit',
            dashboardUlid: str_repeat('a', 26),
            datasetUlid: str_repeat('b', 26),
            widgetUlid: str_repeat('c', 26),
            dashboardName: 'Sales Demo',
            datasetName: 'Vendas',
            widgetName: 'Receita por mês',
        );

        $fragment = $context->toInstructionFragment();

        $this->assertStringContainsString('The user is currently on /dashboards/abc/edit.', $fragment);
        $this->assertStringContainsString('Open dashboard: "Sales Demo" (ulid '.str_repeat('a', 26).')', $fragment);
        $this->assertStringContainsString('Open dataset (semantic model): "Vendas" (ulid '.str_repeat('b', 26).')', $fragment);
        $this->assertStringContainsString('Focused widget: "Receita por mês" (ulid '.str_repeat('c', 26).')', $fragment);
        $this->assertStringContainsString('"this dashboard" / "este dashboard"', $fragment);
        $this->assertStringContainsString('without asking which one', $fragment);
    }

    public function test_an_unresolved_name_falls_back_to_the_bare_ulid(): void
    {
        $context = new AssistantContext(dashboardUlid: str_repeat('a', 26));

        $this->assertStringContainsString('Open dashboard: ulid '.str_repeat('a', 26), $context->toInstructionFragment());
    }
}
