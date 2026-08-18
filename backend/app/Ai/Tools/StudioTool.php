<?php

namespace App\Ai\Tools;

use App\Exceptions\ApiException;
use App\Models\User;
use App\Support\ErrorCodes;
use App\Support\Tools\ScopesOrganizationAccess;
use Illuminate\Support\Str;
use Laravel\Ai\Contracts\Tool;
use Laravel\Ai\Tools\Request;

/**
 * Base for every Studio assistant tool.
 *
 * Three invariants live here so the individual tools stay tiny:
 *
 *  - NAME. The serialized tool name is the snake_case class basename
 *    (`CreateWidget` → `create_widget`). The frontend keys its query-cache
 *    invalidation off the resource substring in that name, so renaming a tool
 *    class is a wire change.
 *  - ERRORS ARE RESULTS, NOT EXCEPTIONS. Every failure comes back as the same
 *    `{"error":{code,message,details}}` envelope the HTTP API returns, so the
 *    model reads the real validation feedback (`widget.invalid_spec`,
 *    `dataset.unknown_field` + suggestion, …) and self-corrects instead of
 *    killing the run.
 *  - TENANCY. Tools never take an organization argument. They run inside the
 *    synchronous chat request, where the `org` middleware already primed
 *    TenantContext, so the BelongsToOrganization global scope confines every
 *    query to the caller's organization.
 *  - GRANULAR PERMISSIONS. The assistant sees exactly what its user sees, no
 *    more: every resource lookup goes through the *Query() helpers below,
 *    which apply the same AccessPolicy the HTTP controllers do. A restricted
 *    data source or collection the user was not granted is invisible to the
 *    agent too, and asking for one by ulid returns the ordinary
 *    resource.not_found result — existence must not leak, to a model no less
 *    than to a browser.
 *
 * Results are compact JSON — ulids plus the few fields the model needs to
 * carry on. Data source results always come from toSafeArray(): secrets are
 * reduced to hasPassword/hasSshKey booleans.
 */
abstract class StudioTool implements Tool
{
    // Permission scoping, role gating and error mapping are SHARED with the
    // MCP Gateway (App\Mcp\Tools\McpTool) so the two agent surfaces can never
    // grant different things.
    use ScopesOrganizationAccess;

    public function __construct(protected readonly User $user) {}

    protected function toolUser(): User
    {
        return $this->user;
    }

    /** Serialized tool name — snake_case of the class basename. */
    public function name(): string
    {
        return Str::snake(class_basename($this));
    }

    public function handle(Request $request): string
    {
        return $this->encode($this->guarded(fn () => $this->run($request)));
    }

    /**
     * The tool's real work. Anything it throws is translated into an error
     * tool-result by {@see handle()}.
     *
     * @return array<string, mixed>
     */
    abstract protected function run(Request $request): array;

    /**
     * One tool argument. `Laravel\Ai\Tools\Request` exposes typed accessors
     * and array access but no forgiving getter, and a missing key on array
     * access is a notice — so every read goes through here.
     */
    protected function arg(Request $request, string $key, mixed $default = null): mixed
    {
        return $request->all()[$key] ?? $default;
    }

    /**
     * Decodes a JSON-object argument. Deeply nested documents (widget specs,
     * dataset definitions, dashboard layouts) travel as JSON TEXT rather than
     * as a modelled object schema — providers handle a string far more
     * reliably than a recursive schema, and a syntax error comes back as a
     * fixable tool result.
     *
     * @return array<string|int, mixed>
     */
    protected function json(Request $request, string $key, bool $required = true): array
    {
        $raw = $this->arg($request, $key);

        if ($raw === null || $raw === '') {
            if ($required) {
                throw new ApiException(
                    ErrorCodes::VALIDATION_FAILED,
                    "The `{$key}` argument is required and must be a JSON object.",
                    422,
                    ['field' => $key],
                );
            }

            return [];
        }

        if (is_array($raw)) {
            return $raw;
        }

        $decoded = json_decode((string) $raw, true);

        if (! is_array($decoded)) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                "The `{$key}` argument must be valid JSON: ".json_last_error_msg(),
                422,
                ['field' => $key],
            );
        }

        return $decoded;
    }

    protected function error(string $code, string $message, array $details = []): string
    {
        return $this->encode($this->errorPayload($code, $message, $details));
    }

    /** @param  array<string, mixed>  $payload */
    protected function encode(array $payload): string
    {
        return (string) json_encode($payload, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
    }
}
