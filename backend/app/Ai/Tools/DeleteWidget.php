<?php

namespace App\Ai\Tools;

use App\Services\Widgets\WidgetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Approvals\Approval;
use Laravel\Ai\Concerns\InteractsWithApprovals;
use Laravel\Ai\Contracts\Approvable;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Destructive: always pauses for a human decision. Mirrors the HTTP route's
 * editor+ gate (routes/api/widgets.php).
 */
class DeleteWidget extends StudioTool implements Approvable
{
    use InteractsWithApprovals;

    public function description(): Stringable|string
    {
        return 'Delete a widget. Requires the user to approve the deletion. '
            .'Dashboards referencing it lose the tile from their draft; already '
            .'published versions keep rendering it until they are republished.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'widgetUlid' => $schema->string()->description('Ulid of the widget to delete.')->required(),
        ];
    }

    /** Deletes are never auto-approved. */
    protected function needsApproval(Request $request): Approval|bool
    {
        return Approval::required('Delete the widget '.((string) $this->arg($request, 'widgetUlid')).'?');
    }

    protected function run(Request $request): array
    {
        if ($denied = $this->insufficientRole('editor')) {
            return $denied;
        }

        $widget = $this->widgetQuery()
            ->where('ulid', (string) $this->arg($request, 'widgetUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $widget);

        $ulid = $widget->ulid;
        $name = $widget->name;

        // Same write path as DELETE /widgets/{ulid}: the deletion also prunes
        // the widget from every dashboard draft that referenced it.
        app(WidgetWriter::class)->delete($widget);

        return ['deleted' => true, 'resource' => 'widget', 'ulid' => $ulid, 'name' => $name];
    }
}
