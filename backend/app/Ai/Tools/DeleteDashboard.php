<?php

namespace App\Ai\Tools;

use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Approvals\Approval;
use Laravel\Ai\Concerns\InteractsWithApprovals;
use Laravel\Ai\Contracts\Approvable;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Destructive: always pauses for a human decision, and mirrors the HTTP
 * route's admin-only gate (routes/api/dashboards.php).
 */
class DeleteDashboard extends StudioTool implements Approvable
{
    use InteractsWithApprovals;

    public function description(): Stringable|string
    {
        return 'Delete a dashboard. Requires the user to approve the deletion, and the admin role. '
            .'The widgets it places are NOT deleted — only the dashboard and its published versions.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dashboardUlid' => $schema->string()->description('Ulid of the dashboard to delete.')->required(),
        ];
    }

    /** Deletes are never auto-approved. */
    protected function needsApproval(Request $request): Approval|bool
    {
        return Approval::required('Delete the dashboard '.((string) $this->arg($request, 'dashboardUlid')).'?');
    }

    protected function run(Request $request): array
    {
        if ($denied = $this->insufficientRole('admin')) {
            return $denied;
        }

        $dashboard = $this->dashboardQuery()
            ->where('ulid', (string) $this->arg($request, 'dashboardUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dashboard);

        $ulid = $dashboard->ulid;
        $name = $dashboard->name;
        $dashboard->delete();

        return ['deleted' => true, 'resource' => 'dashboard', 'ulid' => $ulid, 'name' => $name];
    }
}
