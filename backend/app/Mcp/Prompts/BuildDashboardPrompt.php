<?php

namespace App\Mcp\Prompts;

use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Attributes\Description;
use Laravel\Mcp\Server\Prompt;
use Laravel\Mcp\Server\Prompts\Argument;

/**
 * The build recipe as a slash-command the human can fire, rather than a
 * paragraph they have to remember to type.
 */
#[Description('Build a dashboard end to end from a plain-language brief, and return a shareable link.')]
class BuildDashboardPrompt extends Prompt
{
    /** @return array<int, Argument> */
    public function arguments(): array
    {
        return [
            new Argument(
                name: 'brief',
                description: 'What the dashboard should answer, in plain language.',
                required: true,
            ),
            new Argument(
                name: 'dataSourceUlid',
                description: 'Which connection to use. Omit to let the agent pick when there is only one.',
                required: false,
            ),
        ];
    }

    /** @return array<int, Response> */
    public function handle(Request $request): array
    {
        $brief = (string) $request->get('brief');
        $source = $request->get('dataSourceUlid');
        $where = is_string($source) && $source !== ''
            ? "Use the connection {$source}."
            : 'Use list_data_sources to choose the connection; ask if it is ambiguous.';

        return [
            Response::text(<<<MARKDOWN
            Build a mad-dash dashboard for this brief:

            > {$brief}

            {$where}

            Work in this order, and do not skip the preview step:

            1. Read `mad-dash://reference/widget-spec`.
            2. `get_data_source_schema` to see what exists, then `run_sql` to look at
               actual rows. Base the design on the data you saw, not on the names.
            3. For each widget: `preview_widget` until it is clean, then `create_widget`.
               Prefer few, well-chosen widgets over many.
            4. `create_dashboard`, then `update_dashboard` to lay them out. Use a
               `heading` text card to separate sections.
            5. `share_dashboard` and give me the URL.

            Tell me what you found in the data along the way — the numbers matter more
            than the fact that the dashboard was built.
            MARKDOWN),
        ];
    }
}
