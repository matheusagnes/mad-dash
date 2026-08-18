<?php

namespace Tests\Unit\Ai;

use App\Ai\Agents\StudioAssistant;
use App\Ai\Tools;
use App\Models\User;
use PHPUnit\Framework\TestCase;

/**
 * The system prompt is a product surface: the "Analisar com IA" buttons send a
 * template that only pays off if the agent knows what an insight dashboard is
 * supposed to look like. These are cheap string assertions guarding that the
 * section (and the tool belt it depends on) does not silently disappear.
 */
class StudioAssistantInstructionsTest extends TestCase
{
    private function instructions(): string
    {
        return (string) (new StudioAssistant(new User))->instructions();
    }

    public function test_the_insight_dashboard_section_is_present(): void
    {
        $instructions = $this->instructions();

        $this->assertStringContainsString('## Insight dashboards', $instructions);
        // Prefer the semantic layer over hand-written SQL.
        $this->assertStringContainsString('kind=model', $instructions);
        // Preview before persisting, cap the widget count, lay out the grid.
        $this->assertStringContainsString('preview_widget', $instructions);
        $this->assertStringContainsString('SIX widgets', $instructions);
        $this->assertStringContainsString('12 columns', $instructions);
        // Close with findings + the ulid the user needs to open the result.
        $this->assertStringContainsString('bullet summary', $instructions);
    }

    public function test_the_tools_the_insight_flow_relies_on_are_registered(): void
    {
        $names = [];
        foreach ((new StudioAssistant(new User))->tools() as $tool) {
            $names[] = class_basename($tool);
        }

        foreach ([
            Tools\ListDatasets::class,
            Tools\GetDataset::class,
            Tools\GetDataSourceSchema::class,
            Tools\PreviewWidget::class,
            Tools\CreateWidget::class,
            Tools\CreateDashboard::class,
            Tools\UpdateDashboardDoc::class,
        ] as $tool) {
            $this->assertContains(class_basename($tool), $names);
        }
    }
}
