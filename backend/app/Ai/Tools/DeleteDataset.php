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
 * route's admin-only gate (routes/api/datasets.php).
 */
class DeleteDataset extends StudioTool implements Approvable
{
    use InteractsWithApprovals;

    public function description(): Stringable|string
    {
        return 'Delete a dataset (semantic model). Requires the user to approve the deletion, and the admin role. '
            .'Model and pivot widgets built on it stop rendering.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'datasetUlid' => $schema->string()->description('Ulid of the dataset to delete.')->required(),
        ];
    }

    /** Deletes are never auto-approved. */
    protected function needsApproval(Request $request): Approval|bool
    {
        return Approval::required('Delete the dataset '.((string) $this->arg($request, 'datasetUlid')).'?');
    }

    protected function run(Request $request): array
    {
        if ($denied = $this->insufficientRole('admin')) {
            return $denied;
        }

        $dataset = $this->datasetQuery()
            ->where('ulid', (string) $this->arg($request, 'datasetUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dataset);

        $ulid = $dataset->ulid;
        $name = $dataset->name;
        $dataset->delete();

        return ['deleted' => true, 'resource' => 'dataset', 'ulid' => $ulid, 'name' => $name];
    }
}
