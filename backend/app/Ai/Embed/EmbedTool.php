<?php

namespace App\Ai\Embed;

use App\Exceptions\ApiException;
use App\Services\Embed\EmbedAssistantScope;
use App\Services\Widgets\WidgetRenderer;
use Illuminate\Support\Str;
use Laravel\Ai\Contracts\Tool;
use Laravel\Ai\Tools\Request;

/**
 * Base for the embedded assistant's tools — a separate hierarchy from
 * `App\Ai\Tools\StudioTool` ON PURPOSE.
 *
 * The studio tool base grants an authenticated User and applies that user's
 * permissions; this one grants an {@see EmbedAssistantScope} and nothing else.
 * Because the two never share a base class, there is no inheritance path by
 * which a studio tool (create, update, delete, SQL probing, schema browsing,
 * data-source listing) could be added to the embedded belt by accident: it
 * would not type-check. `EmbedAssistant::tools()` is declared to return
 * `EmbedTool`s, and a test asserts every entry is one.
 *
 * Three invariants live here:
 *
 *  - **READ ONLY, structurally.** An EmbedTool has no access to a User, to
 *    TenantContext, to a repository or to any writer service. The only
 *    capability the base hands down is the scope and (for the subclasses that
 *    need it) the reader, which itself only renders.
 *  - **ERRORS ARE RESULTS.** A refusal comes back as the same
 *    `{"error":{code,message}}` envelope the HTTP API uses, so the model reads
 *    "that widget is not part of this dashboard" and says so, instead of the
 *    run dying and the customer seeing a spinner.
 *  - **NOTHING SQL-SHAPED LEAVES.** Every encoded result passes
 *    assertNoSqlKey, so even a future subclass that forgets cannot leak a
 *    statement into a customer-facing chat.
 */
abstract class EmbedTool implements Tool
{
    public function __construct(protected readonly EmbedAssistantScope $scope) {}

    /** Serialized tool name — snake_case of the class basename. */
    public function name(): string
    {
        return Str::snake(class_basename($this));
    }

    public function handle(Request $request): string
    {
        try {
            $payload = $this->run($request);
        } catch (ApiException $exception) {
            $payload = [
                'error' => [
                    'code' => $exception->errorCode,
                    'message' => $exception->getMessage(),
                ],
            ];
        } catch (\Throwable) {
            // A driver failure is the customer's own database misbehaving. The
            // message would carry the statement and the bindings, so it never
            // reaches a tool result on this channel — only the fact of it.
            $payload = [
                'error' => [
                    'code' => 'query.failed',
                    'message' => 'This widget could not be read right now.',
                ],
            ];
        }

        WidgetRenderer::assertNoSqlKey($payload);

        return (string) json_encode($payload, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
    }

    /**
     * The tool's real work.
     *
     * @return array<string, mixed>
     */
    abstract protected function run(Request $request): array;

    /** One tool argument, tolerant of a missing key. */
    protected function arg(Request $request, string $key, mixed $default = null): mixed
    {
        return $request->all()[$key] ?? $default;
    }

    protected function stringArg(Request $request, string $key): string
    {
        $value = $this->arg($request, $key);

        return is_scalar($value) ? trim((string) $value) : '';
    }

    /**
     * A JSON-object argument (filter maps travel as JSON text — providers
     * handle a string far more reliably than a recursive schema). Anything
     * unparseable reads as "no filters", which is the SAFE direction: the
     * scope's own params still apply.
     *
     * @return array<string, mixed>
     */
    protected function objectArg(Request $request, string $key): array
    {
        $raw = $this->arg($request, $key);

        if (is_array($raw)) {
            return $raw;
        }

        if (! is_string($raw) || trim($raw) === '') {
            return [];
        }

        $decoded = json_decode($raw, true);

        return is_array($decoded) ? $decoded : [];
    }
}
