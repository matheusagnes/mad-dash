<?php

namespace App\Support\Tools;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Validation\ValidationException;
use Throwable;

/**
 * The permission and error rules shared by every agent-facing tool, whatever
 * protocol it speaks: the studio assistant (App\Ai\Tools\StudioTool) and the
 * MCP Gateway (App\Mcp\Tools\McpTool).
 *
 * It exists so those two surfaces cannot drift. A tool that is admin-only for
 * the in-app assistant must be admin-only for Claude Code as well, and a
 * restricted data source must be equally invisible to both — one rule, two
 * consumers.
 *
 * Two invariants live here:
 *
 *  - GRANULAR PERMISSIONS. Every resource lookup goes through the *Query()
 *    helpers, which apply the same AccessPolicy the HTTP controllers do. A
 *    resource the caller was not granted is ABSENT rather than forbidden, so
 *    asking for one by ulid returns the ordinary resource.not_found — existence
 *    must not leak, to an agent no less than to a browser.
 *  - ERRORS ARE RESULTS. Failures are translated into the same
 *    `{"error":{code,message,details}}` envelope the HTTP API returns, so the
 *    model reads real feedback (`widget.invalid_spec`, `dataset.unknown_field`
 *    + suggestion, …) and self-corrects instead of the run dying.
 *
 * The consumer supplies the acting user through `toolUser()`.
 */
trait ScopesOrganizationAccess
{
    private const ROLE_HIERARCHY = ['viewer' => 0, 'editor' => 1, 'admin' => 2, 'owner' => 3];

    private ?AccessPolicy $accessPolicy = null;

    /** The human this tool acts as. Every scope and role check hangs off it. */
    abstract protected function toolUser(): User;

    /**
     * Role gate. Returns an `auth.forbidden` PAYLOAD rather than throwing — a
     * permission problem is something the agent should explain to its user,
     * not crash on.
     *
     * @return array<string, mixed>|null the error payload, or null when allowed
     */
    protected function insufficientRole(string $minimumRole): ?array
    {
        $organization = app(TenantContext::class)->organization();
        $role = $organization !== null ? $this->toolUser()->roleIn($organization) : null;

        if ($role !== null && (self::ROLE_HIERARCHY[$role] ?? -1) >= (self::ROLE_HIERARCHY[$minimumRole] ?? PHP_INT_MAX)) {
            return null;
        }

        return $this->errorPayload(
            ErrorCodes::AUTH_FORBIDDEN,
            "This action requires the {$minimumRole} role; tell the user to ask an administrator.",
            ['requiredRole' => $minimumRole, 'role' => $role],
        );
    }

    /**
     * Data sources the caller may see — restricted connectors they were not
     * granted are simply absent, so a by-ulid lookup 404s like any unknown id.
     */
    protected function dataSourceQuery(): Builder
    {
        return $this->access()->scopeDataSources(DataSource::query(), $this->toolUser());
    }

    /** Datasets, minus those over a hidden data source or in a hidden folder. */
    protected function datasetQuery(): Builder
    {
        return $this->access()->scopeItems(Dataset::query(), $this->toolUser());
    }

    /** Widgets, minus those over a hidden data source or in a hidden folder. */
    protected function widgetQuery(): Builder
    {
        return $this->access()->scopeItems(Widget::query(), $this->toolUser());
    }

    /** Dashboards, minus those filed in a hidden folder. */
    protected function dashboardQuery(): Builder
    {
        return $this->access()->scopeByCollection(Dashboard::query(), $this->toolUser());
    }

    /** The same policy the HTTP controllers apply — resolved once per tool. */
    protected function access(): AccessPolicy
    {
        return $this->accessPolicy ??= app(AccessPolicy::class);
    }

    /**
     * Run the tool body, translating anything it throws into the shared error
     * envelope. This is what makes a 422 with rich `details` reach the model as
     * readable, actionable feedback.
     *
     * @param  callable(): array<string, mixed>  $body
     * @return array<string, mixed>
     */
    protected function guarded(callable $body): array
    {
        try {
            return $body();
        } catch (ApiException $e) {
            return $this->errorPayload($e->errorCode, $e->getMessage(), $e->details);
        } catch (ModelNotFoundException) {
            return $this->errorPayload(
                ErrorCodes::RESOURCE_NOT_FOUND,
                'No such resource in this organization (check the ulid).',
            );
        } catch (ValidationException $e) {
            return $this->errorPayload(ErrorCodes::VALIDATION_FAILED, $e->getMessage(), $e->errors());
        } catch (Throwable $e) {
            report($e);

            // NOT $e->getMessage(). Everything translated is already handled
            // above, so what reaches here is an INTERNAL failure — typically a
            // QueryException, whose message embeds our own statement with its
            // bindings interpolated. Returning that would hand SQL (and any
            // PII inside the bindings) to an MCP client and, from there,
            // straight into a model's context window. The class name is
            // enough to triage; the full exception is in the log.
            return $this->errorPayload(
                ErrorCodes::INTERNAL_ERROR,
                'The operation failed unexpectedly. Check the server logs.',
                ['exception' => class_basename($e)],
            );
        }
    }

    /**
     * @param  array<string, mixed>  $details
     * @return array<string, mixed>
     */
    protected function errorPayload(string $code, string $message, array $details = []): array
    {
        return ['error' => array_filter([
            'code' => $code,
            'message' => $message,
            'details' => $details ?: null,
        ])];
    }
}
