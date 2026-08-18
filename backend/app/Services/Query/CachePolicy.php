<?php

namespace App\Services\Query;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use App\Support\ScheduleDoc;

/**
 * One caching decision, and where it came from.
 *
 * A policy is `{mode, ttlS?, schedule?}`:
 *
 *  - `off`       — never read, never write. The widget always executes.
 *  - `ttl`       — serve a stored answer for `ttlS` seconds, then re-execute
 *                  on the next visitor (who pays for the refresh).
 *  - `scheduled` — serve the stored answer until `mad-dash:warm-cache`
 *                  replaces it. The entry is stored under
 *                  `cache.scheduled_ttl` (long by design) and refreshed by the
 *                  sweep at `schedule`, so NO human ever waits for a cold
 *                  query. This is the mode that makes a dashboard over a big
 *                  table open instantly.
 *
 * `source` is the level the decision was read from (widget | dashboard |
 * datasource | organization | default). It is not decoration: inheritance you
 * cannot see is a support ticket, so every surface that shows an effective
 * policy shows which level produced it.
 *
 * Instances are only ever produced by {@see parse()} (stored documents, lenient
 * — an unreadable document degrades to "this level says nothing") or by
 * {@see validate()} (API payloads, strict — a malformed document is a 422).
 * Both funnel through the same normalization, so a policy that round-trips
 * through the API and back out of the database is byte-identical.
 */
final class CachePolicy
{
    public const MODE_OFF = 'off';

    public const MODE_TTL = 'ttl';

    public const MODE_SCHEDULED = 'scheduled';

    public const MODES = [self::MODE_OFF, self::MODE_TTL, self::MODE_SCHEDULED];

    public const SOURCE_WIDGET = 'widget';

    public const SOURCE_DASHBOARD = 'dashboard';

    public const SOURCE_DATASOURCE = 'datasource';

    public const SOURCE_ORGANIZATION = 'organization';

    public const SOURCE_DEFAULT = 'default';

    /** @param array{kind: string, hour: int, weekday: ?int, monthday: ?int, timezone: string}|null $schedule */
    public function __construct(
        public readonly string $mode,
        public readonly int $ttlS,
        public readonly ?array $schedule,
        public readonly string $source,
    ) {}

    /** Same policy, re-attributed to the level it was inherited from. */
    public function from(string $source): self
    {
        return new self($this->mode, $this->ttlS, $this->schedule, $source);
    }

    public function isScheduled(): bool
    {
        return $this->mode === self::MODE_SCHEDULED;
    }

    /**
     * The stored document (what goes into the `cache_policy` column). Null
     * would mean "inherit", so this never returns null — a level that answers
     * `off` is saying something.
     *
     * @return array{mode: string, ttl_s: int, schedule?: array}
     */
    public function toStorageArray(): array
    {
        $stored = ['mode' => $this->mode, 'ttl_s' => $this->ttlS];

        if ($this->schedule !== null) {
            $stored['schedule'] = $this->schedule;
        }

        return $stored;
    }

    /** Wire shape — camelCase, and always carrying its provenance. */
    public function toApiArray(): array
    {
        return [
            'mode' => $this->mode,
            'ttlS' => $this->ttlS,
            'schedule' => $this->schedule === null ? null : [
                'kind' => $this->schedule['kind'],
                'hour' => $this->schedule['hour'],
                'weekday' => $this->schedule['weekday'],
                'monthday' => $this->schedule['monthday'],
                'timezone' => $this->schedule['timezone'],
            ],
            'source' => $this->source,
        ];
    }

    /**
     * Read a STORED document. Lenient on purpose: a row edited out of band, or
     * written by an older version, must not be able to break the render path —
     * anything unreadable simply means this level has nothing to say and
     * resolution continues to the next one up.
     */
    public static function parse(mixed $stored, string $source): ?self
    {
        if (! is_array($stored)) {
            return null;
        }

        $mode = $stored['mode'] ?? null;
        if (! is_string($mode) || ! in_array($mode, self::MODES, true)) {
            return null;
        }

        $ttl = $stored['ttl_s'] ?? $stored['ttlS'] ?? null;
        $schedule = ScheduleDoc::parse($stored['schedule'] ?? null);

        // A scheduled policy with no readable cadence is not a scheduled
        // policy — degrade to a plain TTL rather than pretend the warm-up will
        // ever visit it.
        if ($mode === self::MODE_SCHEDULED && $schedule === null) {
            $mode = self::MODE_TTL;
        }

        return new self(
            $mode,
            $mode === self::MODE_OFF ? 0 : max(0, is_numeric($ttl) ? (int) $ttl : self::defaultTtl()),
            $mode === self::MODE_SCHEDULED ? $schedule : null,
            $source,
        );
    }

    /**
     * Read an API payload. Strict: every problem is a 422 `cache.policy_invalid`
     * carrying the offending field, because the caller is a form the user is
     * looking at and silently normalizing their input away would be a lie.
     *
     * @param  array<string, mixed>  $payload
     */
    public static function validate(array $payload, string $source): self
    {
        $mode = $payload['mode'] ?? null;
        if (! is_string($mode) || ! in_array($mode, self::MODES, true)) {
            self::fail('mode', 'Cache mode must be one of: '.implode(', ', self::MODES).'.');
        }

        if ($mode === self::MODE_OFF) {
            return new self(self::MODE_OFF, 0, null, $source);
        }

        $schedule = null;
        if ($mode === self::MODE_SCHEDULED) {
            $schedule = ScheduleDoc::validate($payload['schedule'] ?? null, ErrorCodes::CACHE_POLICY_INVALID);
        }

        $ttl = $payload['ttlS'] ?? $payload['ttl_s'] ?? null;
        if ($ttl === null) {
            $ttl = self::defaultTtl();
        }
        if (! is_numeric($ttl) || (int) $ttl < 0) {
            self::fail('ttlS', 'The cache TTL must be a non-negative number of seconds.');
        }

        return new self($mode, (int) $ttl, $schedule, $source);
    }

    /** The instance-wide fallback when no level says anything. */
    public static function default(): self
    {
        return new self(self::MODE_TTL, self::defaultTtl(), null, self::SOURCE_DEFAULT);
    }

    private static function defaultTtl(): int
    {
        return max(0, (int) config('mad-dash.cache.default_ttl', 60));
    }

    private static function fail(string $field, string $message): never
    {
        throw new ApiException(ErrorCodes::CACHE_POLICY_INVALID, $message, 422, ['field' => $field]);
    }
}
