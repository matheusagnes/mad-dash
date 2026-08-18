<?php

namespace App\Models\Mcp;

use App\Services\Observability\ExceptionSummary;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * One audit row per MCP tool call — the answer to "what did the agent actually
 * do, and with which token".
 *
 * Append-only (`$timestamps = false`, only `created_at` is written). Writing is
 * best-effort by design: a logging failure must never turn a successful tool
 * call into an error, so `record()` swallows and reports instead of throwing.
 */
class McpAccessLog extends Model
{
    protected $table = 'mcp_access_logs';

    public $timestamps = false;

    protected $guarded = ['id'];

    /** Arguments are summarized, never stored whole. */
    private const MAX_ARGS_SUMMARY = 500;

    protected function casts(): array
    {
        return [
            'ok' => 'boolean',
            'duration_ms' => 'integer',
            'created_at' => 'datetime',
        ];
    }

    public function token(): BelongsTo
    {
        return $this->belongsTo(McpAccessToken::class, 'token_id');
    }

    /**
     * Persist one call. `$args` is redacted and truncated here so no caller
     * has to remember to do it.
     *
     * @param  array<string, mixed>  $args
     */
    public static function record(
        McpAccessToken $token,
        string $tool,
        bool $ok,
        int $durationMs,
        ?string $errorCode = null,
        array $args = [],
    ): void {
        try {
            self::create([
                'token_id' => $token->id,
                'organization_id' => $token->organization_id,
                'tool' => $tool,
                'ok' => $ok,
                'duration_ms' => $durationMs,
                'error_code' => $errorCode,
                'args_summary' => self::summarize($args),
                'created_at' => now(),
            ]);
        } catch (Throwable $e) {
            // An audit row is worth less than the call it describes — and the
            // failed INSERT is a QueryException, whose message is the
            // statement with its bindings interpolated. Those bindings are
            // this row: `args_summary`, i.e. the arguments an agent passed to
            // a tool. The class + SQLSTATE separate "table missing" from
            // "database down", which is all this warning is for.
            Log::warning('mcp: failed to write access log', ExceptionSummary::context($e) + ['tool' => $tool]);
        }
    }

    /**
     * A short, safe rendering of the call arguments: secrets are dropped
     * outright and long documents (a widget spec, a layout) collapse to their
     * size, because the point is "which widget did it touch", not a replay log.
     *
     * @param  array<string, mixed>  $args
     */
    private static function summarize(array $args): ?string
    {
        if ($args === []) {
            return null;
        }

        $safe = [];
        foreach ($args as $key => $value) {
            if (preg_match('/pass|secret|token|key/i', (string) $key) === 1) {
                $safe[$key] = '[redacted]';
            } elseif (is_scalar($value) || $value === null) {
                $safe[$key] = $value;
            } else {
                $safe[$key] = '['.gettype($value).': '.strlen((string) json_encode($value)).' bytes]';
            }
        }

        return mb_substr((string) json_encode($safe, JSON_UNESCAPED_UNICODE), 0, self::MAX_ARGS_SUMMARY);
    }

    /** @return array<string, mixed> */
    public function toApiArray(): array
    {
        return [
            'id' => $this->id,
            'tool' => $this->tool,
            'ok' => $this->ok,
            'durationMs' => $this->duration_ms,
            'errorCode' => $this->error_code,
            'args' => $this->args_summary,
            'createdAt' => $this->created_at?->toIso8601String(),
        ];
    }
}
