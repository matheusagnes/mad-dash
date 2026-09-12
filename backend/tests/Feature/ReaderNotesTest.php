<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use Tests\ClientDatabaseTestCase;

class ReaderNotesTest extends ClientDatabaseTestCase
{
    public function test_reader_text_follows_the_rendered_snapshot_and_omits_internal_metadata(): void
    {
        $this->seedSales();
        $source = $this->dataSource();
        $notes = ['definition' => 'Sum of paid orders.', 'source' => 'ERP sales', 'internal' => 'must-not-appear'];
        $widget = Widget::create(['data_source_id' => $source->id, 'kind' => 'sql', 'name' => 'Sales', 'spec' => [
            'sql' => 'SELECT SUM(total) AS total FROM orders', 'params' => [],
            'display' => ['type' => 'kpis', 'style' => ['readerNotes' => $notes, 'format' => ['kind' => 'currency', 'currency' => 'BRL']]],
        ]]);
        $dashboard = Dashboard::create(['name' => 'Sales', 'slug' => 'reader-notes', 'layout_json' => [['widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]], 'filters_json' => []]);
        app(DashboardPublisher::class)->publish($dashboard, null, $this->user);
        $dashboard->refresh();
        $spec = $widget->spec;
        $spec['display']['style']['readerNotes']['definition'] = 'Unpublished definition';
        $widget->update(['spec' => $spec]);
        $path = "/api/v1/widgets/{$widget->ulid}/render";
        $this->getJson($path)->assertOk()->assertJsonPath('meta.readerNotes.definition', 'Unpublished definition');
        $frozen = $this->getJson($path.'?dash='.$dashboard->ulid)->assertOk();
        $frozen->assertJsonPath('meta.readerNotes', ['definition' => 'Sum of paid orders.', 'source' => 'ERP sales']);
        $this->assertStringNotContainsString('must-not-appear', $frozen->getContent());
        $this->assertStringNotContainsString($this->clientDbPath, $frozen->getContent());
        $this->assertStringNotContainsString('SELECT SUM', $frozen->getContent());
        $this->getJson($path.'?dash='.$dashboard->ulid)->assertOk()->assertJsonPath('meta.cache', 'hit')->assertJsonPath('meta.readerNotes.definition', 'Sum of paid orders.');

        $source->forceFill(['restricted' => true])->save();
        // Source authorization is still applied before any reader metadata is returned.
        $this->organization->users()->updateExistingPivot($this->user->id, ['role' => 'viewer']);
        $this->user->unsetRelation('organizations');
        $this->getJson($path)->assertNotFound();
    }

    public function test_authoring_limits_reader_text_and_allows_clearing_it(): void
    {
        $this->seedSales();
        $source = $this->dataSource();
        $body = ['name' => 'Notes', 'kind' => 'sql', 'dataSourceUlid' => $source->ulid, 'spec' => ['sql' => 'SELECT 1 AS total', 'params' => [], 'display' => ['type' => 'kpis', 'style' => []]]];
        foreach ([['definition' => str_repeat('a', 2001)], ['source' => str_repeat('a', 301)], ['definition' => ['secret']], 'text'] as $invalid) {
            $body['spec']['display']['style']['readerNotes'] = $invalid;
            $this->postJson('/api/v1/widgets', $body)->assertUnprocessable();
        }
        $body['spec']['display']['style']['readerNotes'] = ['definition' => '', 'source' => null];
        $saved = $this->postJson('/api/v1/widgets', $body)->assertCreated()->json('data.ulid');
        $this->getJson('/api/v1/widgets/'.$saved.'/render')->assertOk()->assertJsonPath('meta.readerNotes', []);
    }
}
