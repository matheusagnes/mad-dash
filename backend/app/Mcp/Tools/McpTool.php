<?php

namespace App\Mcp\Tools;

use App\Exceptions\ApiException;
use App\Mcp\ToolCatalog;
use App\Models\Mcp\McpAccessLog;
use App\Models\Mcp\McpAccessToken;
use App\Models\User;
use App\Support\ErrorCodes;
use App\Support\Tools\ScopesOrganizationAccess;
use Illuminate\Support\Str;
use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Tool;
use RuntimeException;

/**
 * Base for every MCP Gateway tool — what an EXTERNAL agent (Claude Code, an
 * IDE, a script) can do to this organization.
 *
 * The permission rules are not reimplemented here: ScopesOrganizationAccess is
 * the same trait the in-app assistant's StudioTool uses, so the two agent
 * surfaces cannot grant different things.
 *
 * Three conventions the individual tools rely on:
 *
 *  - NAME. snake_case of the class basename (`ListWidgets` → `list_widgets`),
 *    overriding the package's kebab-case default. It matches the assistant's
 *    wire names, and a token's allowlist is stored by that name — so renaming
 *    a tool class silently invalidates saved allowlists.
 *  - ERRORS ARE RESULTS. A failure comes back as `isError` carrying the same
 *    `{"error":{code,message,details}}` envelope the HTTP API returns, so the
 *    agent reads real feedback (`widget.invalid_spec`, `dataset.unknown_field`
 *    + suggestion) and fixes its own call instead of giving up.
 *  - TENANCY IS AMBIENT. Tools take no organization argument: McpTokenAuth has
 *    already pinned TenantContext from the token, so the
 *    BelongsToOrganization global scope confines every query to that one
 *    organization.
 */
abstract class McpTool extends Tool
{
    use ScopesOrganizationAccess;

    private ?User $actingUser = null;

    /**
     * Whether this tool can destroy work. Destructive tools are excluded from
     * a token's DEFAULT allowlist — enabling one is a deliberate checkbox when
     * the token is minted.
     */
    public static function destructive(): bool
    {
        return false;
    }

    /** Minimum organization role. Enforced in handle(), before run(). */
    public static function minimumRole(): string
    {
        return 'viewer';
    }

    public function name(): string
    {
        return Str::snake(class_basename($this));
    }

    final public function handle(Request $request): Response
    {
        // The user is resolved from the guard McpTokenAuth primed; every scope
        // and role check below hangs off it.
        $user = $request->user();
        if (! $user instanceof User) {
            throw new RuntimeException('MCP tools require an authenticated user.');
        }
        $this->actingUser = $user;

        $token = $this->presentedToken();
        $startedAt = microtime(true);

        $payload = $this->guarded(function () use ($request, $token): array {
            // The allowlist is checked BEFORE the role: a token that was never
            // granted this tool should hear that, not "ask an administrator".
            if ($token !== null && ! $token->allows($this->name(), ToolCatalog::defaultAllowed())) {
                return $this->errorPayload(
                    ErrorCodes::AUTH_FORBIDDEN,
                    "This MCP token is not allowed to call `{$this->name()}`. "
                    .'Its allowlist is set where the token was created, in Settings › MCP.',
                    ['tool' => $this->name(), 'reason' => 'tool_not_allowed'],
                );
            }

            if ($denied = $this->insufficientRole(static::minimumRole())) {
                return $denied;
            }

            return $this->run($request);
        });

        if ($token !== null) {
            McpAccessLog::record(
                $token,
                $this->name(),
                ok: ! isset($payload['error']),
                durationMs: (int) round((microtime(true) - $startedAt) * 1000),
                errorCode: $payload['error']['code'] ?? null,
                args: $request->all(),
            );
        }

        // isError so the agent can tell "you asked wrong" from "here is data",
        // while still receiving the machine-readable code and details.
        return isset($payload['error'])
            ? Response::error((string) json_encode($payload, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE))
            : Response::json($payload);
    }

    /**
     * The tool's real work. Anything it throws becomes an error result.
     *
     * @return array<string, mixed>
     */
    abstract protected function run(Request $request): array;

    /**
     * The credential this call arrived on. Absent when a tool is invoked
     * directly (tests, an artisan harness), in which case there is no
     * allowlist to enforce and nothing to audit.
     */
    private function presentedToken(): ?McpAccessToken
    {
        $token = request()?->attributes->get('mcpToken');

        return $token instanceof McpAccessToken ? $token : null;
    }

    protected function toolUser(): User
    {
        return $this->actingUser ?? throw new RuntimeException('No acting user; handle() was bypassed.');
    }

    /**
     * A nested-document argument. MCP schemas model these as real objects (an
     * external agent composes JSON natively), but a string is still accepted
     * so a client that stringifies is not punished for it.
     *
     * @return array<string|int, mixed>
     */
    protected function doc(Request $request, string $key, bool $required = true): array
    {
        $raw = $request->all()[$key] ?? null;

        if ($raw === null || $raw === '') {
            if (! $required) {
                return [];
            }

            $this->fail("The `{$key}` argument is required.", $key);
        }

        if (is_array($raw)) {
            return $raw;
        }

        $decoded = json_decode((string) $raw, true);

        if (! is_array($decoded)) {
            $this->fail("The `{$key}` argument must be a JSON object: ".json_last_error_msg(), $key);
        }

        return $decoded;
    }

    /** @throws ApiException */
    protected function fail(string $message, ?string $field = null): never
    {
        throw new ApiException(
            ErrorCodes::VALIDATION_FAILED,
            $message,
            422,
            $field !== null ? ['field' => $field] : [],
        );
    }
}
