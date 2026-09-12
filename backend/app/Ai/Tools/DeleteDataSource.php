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
 * route's admin-only gate (routes/api/datasources.php).
 */
class DeleteDataSource extends StudioTool implements Approvable
{
    use InteractsWithApprovals;

    public function description(): Stringable|string
    {
        return 'Delete a data source. Requires the user to approve the deletion, and the admin role. '
            .'Datasets and widgets built on the connector stop rendering, so confirm the intent first.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dataSourceUlid' => $schema->string()->description('Ulid of the data source to delete.')->required(),
        ];
    }

    /** Deletes are never auto-approved. */
    protected function needsApproval(Request $request): Approval|bool
    {
        return Approval::required('Delete the data source '.((string) $this->arg($request, 'dataSourceUlid')).'?');
    }

    protected function run(Request $request): array
    {
        if ($denied = $this->insufficientRole('admin')) {
            return $denied;
        }

        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $this->arg($request, 'dataSourceUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dataSource);

        $ulid = $dataSource->ulid;
        $name = $dataSource->name;
        $dataSource->delete();

        return ['deleted' => true, 'resource' => 'dataSource', 'ulid' => $ulid, 'name' => $name];
    }
}
