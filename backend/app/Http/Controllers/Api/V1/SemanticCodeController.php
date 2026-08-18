<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Semantic\Code\ModelArchive;
use App\Services\Semantic\Code\ModelExporter;
use App\Services\Semantic\Code\ModelImporter;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;

/**
 * Models as code, over HTTP — the half of the workflow that does not happen in
 * a terminal.
 *
 *   GET  /semantic-code/archive   download every model as a .zip of YAML
 *   POST /semantic-code/plan      upload an archive, get the dry-run diff back
 *   POST /semantic-code/import    upload an archive and apply it
 *
 * DELIBERATELY NOT A GIT CLIENT. There is no remote to configure, no token to
 * store, no webhook to receive. mad-dash does not clone, pull, push or
 * authenticate against a forge — that is what the CLI plus your existing CI is
 * for, and it is the part your organization already has audited. What this adds
 * is the two moments a browser is genuinely better than a shell: pulling the
 * current state out of an instance you are looking at, and reviewing a diff
 * before applying someone else's file to it.
 *
 * The plan endpoint is STATELESS: it stores nothing, so the archive is uploaded
 * again for the apply. That is a deliberate trade — a server-side staging area
 * for half-applied imports is a whole lifecycle (expiry, quotas, cleanup, a way
 * to leak a model definition to the next caller) bought for one saved upload of
 * a few kilobytes.
 *
 * Roles: reading and planning are editor+ (the same people who may edit a model
 * in the builder); applying is admin+, because one archive can rewrite the
 * organization's entire semantic layer and, with prune, move models to the
 * trash.
 */
class SemanticCodeController extends ApiController
{
    public function __construct(
        private readonly ModelExporter $exporter,
        private readonly ModelImporter $importer,
    ) {}

    /** The whole semantic layer as a .zip of YAML files. */
    public function archive(TenantContext $tenant): Response
    {
        $organization = $tenant->organization();
        $bytes = ModelArchive::pack($this->exporter->files($organization));

        $filename = 'mad-dash-models-'.$organization->slug.'.zip';

        return response()->make($bytes, 200, [
            'Content-Type' => 'application/zip',
            'Content-Disposition' => 'attachment; filename="'.$filename.'"',
            'Content-Length' => (string) strlen($bytes),
            // The archive is a snapshot of live models — never cached by a
            // proxy that would then hand it to a different organization.
            'Cache-Control' => 'no-store',
        ]);
    }

    /** Dry run: what would applying this archive do? Writes nothing. */
    public function plan(Request $request, TenantContext $tenant): JsonResponse
    {
        [$files, $prune] = $this->uploaded($request);

        return $this->ok($this->importer->plan($tenant->organization(), $files, $prune)->toApiArray());
    }

    /**
     * Apply. The plan is recomputed here rather than trusted from the client:
     * the database may have moved since the browser asked, and a plan built
     * from a payload the caller controls is not a plan, it is a request.
     */
    public function import(Request $request, TenantContext $tenant): JsonResponse
    {
        [$files, $prune] = $this->uploaded($request);

        $organization = $tenant->organization();
        $plan = $this->importer->plan($organization, $files, $prune);

        // Conflicts throw with the full list — the client already saw them in
        // the dry run, so this is the guard for a file that changed underneath.
        $this->importer->apply($organization, $plan, $request->user()?->id);

        return $this->ok($plan->toApiArray() + ['applied' => true]);
    }

    /**
     * @return array{0: array<string, string>, 1: bool}
     */
    private function uploaded(Request $request): array
    {
        $validated = $request->validate([
            'file' => [
                'required', 'file', 'mimes:zip',
                'max:'.(int) config('mad-dash.uploads.max_file_kb', 10240),
            ],
            'prune' => ['sometimes', 'boolean'],
        ]);

        return [
            ModelArchive::unpack($validated['file']->getRealPath()),
            $request->boolean('prune'),
        ];
    }
}
