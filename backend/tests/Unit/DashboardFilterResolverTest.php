<?php

namespace Tests\Unit;

use App\Exceptions\ApiException;
use App\Models\Widget;
use App\Services\Dashboards\DashboardFilterResolver;
use Tests\TestCase;

class DashboardFilterResolverTest extends TestCase
{
    private function widget(array $defs, array $bindings): Widget
    {
        $names = array_unique(array_map(fn ($binding) => $binding['param'] ?? '', $bindings));
        $widget = new Widget(['kind' => 'sql', 'spec' => ['params' => array_map(fn ($name) => ['name' => $name, 'type' => 'string'], $names)]]);
        $widget->ulid = 'w1';
        $widget->dashboardRenderDocument = ['filters' => $defs, 'layout' => [['widget' => 'w1', 'bindings' => $bindings]]];

        return $widget;
    }

    public function test_canonical_selections_win_over_defaults_and_keep_raw_sql_names_separate(): void
    {
        $widget = $this->widget([
            ['key' => 'selection', 'default' => 'DE'],
        ], ['selection' => ['target' => 'param', 'param' => 'region']]);
        $resolved = app(DashboardFilterResolver::class)->resolve($widget, ['selection' => 'paid', 'region' => 'JP'], [
            'dashboard_filter_values' => ['selection' => 'BR'],
        ]);
        $this->assertSame('BR', $resolved['params']['region']);
        $this->assertSame('paid', $resolved['params']['selection']);
    }

    public function test_an_explicit_selection_is_not_overwritten_by_another_filters_default(): void
    {
        $widget = $this->widget([['key' => 'first'], ['key' => 'second', 'default' => 'JP']], [
            'first' => ['target' => 'param', 'param' => 'region'], 'second' => ['target' => 'param', 'param' => 'region'],
        ]);
        $resolved = app(DashboardFilterResolver::class)->resolve($widget, [], ['dashboard_filter_values' => ['first' => 'BR']]);
        $this->assertSame('BR', $resolved['params']['region']);
        $this->assertSame(['first' => 'BR', 'second' => 'BR'], $resolved['applied']);
    }

    public function test_a_lock_propagates_to_shared_parameter_destinations_but_not_unrelated_field_names(): void
    {
        $widget = $this->widget([['key' => 'first'], ['key' => 'second'], ['key' => 'region']], [
            'first' => ['target' => 'param', 'param' => 'region'],
            'second' => ['target' => 'param', 'param' => 'region'],
            'region' => ['target' => 'field', 'field' => 'status'],
        ]);
        $context = ['dashboard_allowed_keys' => ['second', 'region'], 'dashboard_locked_values' => ['first' => 'BR'],
            'dashboard_filter_values' => ['second' => 'JP', 'region' => 'paid']];
        $resolver = app(DashboardFilterResolver::class);
        $resolved = $resolver->resolve($widget, [], $context);
        $this->assertSame('BR', $resolved['params']['region']);
        $this->assertSame(['region' => 'paid'], $resolved['fields']);
        $meta = $resolver->describe($widget->dashboardRenderDocument, ['second', 'region'], ['first' => 'BR']);
        $this->assertTrue($meta[1]['locked']);
        $this->assertSame('BR', $meta[1]['default']);
        $this->assertFalse($meta[2]['locked']);
    }

    public function test_public_raw_params_can_only_reach_a_published_binding_destination(): void
    {
        $widget = $this->widget([['key' => 'selection']], ['selection' => ['target' => 'param', 'param' => 'region']]);
        $resolved = app(DashboardFilterResolver::class)->resolve($widget, ['selection' => 'hidden', 'internal' => 'paid', 'region' => 'BR'], [
            'source' => 'public', 'dashboard_allowed_keys' => ['selection'], 'dashboard_filter_values' => [],
        ]);
        $this->assertSame(['region' => 'BR'], $resolved['params']);
    }

    public function test_distinct_pinned_values_are_described_per_chart_instead_of_as_all(): void
    {
        $document = ['filters' => [['key' => 'country']], 'layout' => [
            ['widget' => 'w1', 'bindings' => ['country' => ['target' => 'param', 'param' => 'region1']]],
            ['widget' => 'w2', 'bindings' => ['country' => ['target' => 'param', 'param' => 'region2']]],
        ]];
        $meta = app(DashboardFilterResolver::class)->describe($document, ['country'], ['region1' => 'BR', 'region2' => 'JP']);
        $this->assertTrue($meta[0]['locked']);
        $this->assertTrue($meta[0]['fixedPerWidget']);
        $this->assertSame('', $meta[0]['default']);
    }

    public function test_read_only_metadata_uses_a_frozen_widget_parameter_default_when_no_dashboard_default_exists(): void
    {
        $widget = $this->widget([['key' => 'country']], ['country' => ['target' => 'param', 'param' => 'region']]);
        $document = $widget->dashboardRenderDocument;
        $document['widgets'] = ['w1' => ['spec' => ['params' => [['name' => 'region', 'default' => 'BR']]]]];
        $meta = app(DashboardFilterResolver::class)->describe($document, [], []);
        $this->assertTrue($meta[0]['locked']);
        $this->assertSame('BR', $meta[0]['default']);
    }

    public function test_two_explicit_conflicting_filter_selections_fail_instead_of_silently_using_the_last(): void
    {
        $widget = $this->widget([['key' => 'first'], ['key' => 'second']], [
            'first' => ['target' => 'param', 'param' => 'region'], 'second' => ['target' => 'param', 'param' => 'region'],
        ]);
        $this->expectException(ApiException::class);
        app(DashboardFilterResolver::class)->resolve($widget, [], ['dashboard_filter_values' => ['first' => 'BR', 'second' => 'JP']]);
    }
}
