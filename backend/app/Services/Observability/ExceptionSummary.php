<?php

namespace App\Services\Observability;

use PDOException;
use Throwable;

/**
 * Turns a throwable into the log context a call site is allowed to write.
 *
 * WHY THIS EXISTS. {@see LogRedactor} is installed on every shipped channel
 * and scrubs whatever reaches it, but a redactor is a net, not a policy: it
 * runs on a string that already contained the secret, it is pattern-based,
 * and it is the wrong place to decide what an operator actually needs. This
 * class is the other half — defense in depth. A call site logs
 * `ExceptionSummary::context($e)` and never `$e->getMessage()`, so the secret
 * is never handed over in the first place.
 *
 * WHAT SURVIVES, and why that is enough. The message of a driver failure is
 * mostly noise wrapped around three or four facts:
 *
 *  - WHICH failure it was → the exception CLASS. `QueryException` vs
 *    `ConnectionException` vs `TransportException` already separates "the
 *    database rejected the statement" from "the database was unreachable"
 *    from "the relay refused the mail", which is the first thing an operator
 *    wants to know.
 *  - WHICH driver error → the SQLSTATE and the driver-specific code
 *    (`errorInfo[0]` / `errorInfo[1]`): `42S02` is a missing table, `1045` is
 *    bad credentials, `HY000 [2002]` is a refused socket. Five characters
 *    that carry the whole diagnosis, and not one of them is a credential.
 *  - WHICH HTTP answer → the status of a failed HTTP call.
 *
 * None of those can hold a bind value, an e-mail address, a password or a
 * statement. The identity of the thing that failed (a channel ULID, a job id,
 * a data source) is added by the call site, which is the only place that
 * knows it.
 */
final class ExceptionSummary
{
    /**
     * The log context for a throwable: class plus whatever machine-readable
     * codes it carries. Merge your own identity keys into it.
     *
     * @return array<string, scalar>
     */
    public static function context(Throwable $e): array
    {
        $context = ['exception' => $e::class];

        if (($sqlState = self::sqlState($e)) !== null) {
            $context['sqlstate'] = $sqlState;
        }

        if (($driverCode = self::driverCode($e)) !== null) {
            $context['driver_code'] = $driverCode;
        }

        if (($status = self::httpStatus($e)) !== null) {
            $context['http_status'] = $status;
        }

        return $context;
    }

    /**
     * A one-line rendering of the same facts, for a console command or a
     * message field that has nowhere to put an array.
     */
    public static function line(Throwable $e): string
    {
        $context = self::context($e);
        $class = $context['exception'];
        unset($context['exception']);

        if ($context === []) {
            return (string) $class;
        }

        $pairs = [];
        foreach ($context as $key => $value) {
            $pairs[] = $key.'='.$value;
        }

        return $class.' ('.implode(', ', $pairs).')';
    }

    /**
     * SQLSTATE — five characters, e.g. `42S02` (missing table), `28000` (bad
     * credentials), `HY000` (driver-specific, read `driver_code` next to it).
     *
     * PDO puts it in `errorInfo[0]`; Laravel's QueryException copies both the
     * code and `errorInfo` off the PDOException it wraps, so a wrapped
     * failure answers here without touching the formatted message.
     */
    private static function sqlState(Throwable $e): ?string
    {
        $info = $e instanceof PDOException ? $e->errorInfo : null;

        if (is_array($info) && isset($info[0]) && is_string($info[0]) && $info[0] !== '') {
            return $info[0];
        }

        // PDOException::getCode() is the SQLSTATE string itself.
        $code = $e->getCode();

        return $e instanceof PDOException && is_string($code) && $code !== '' ? $code : null;
    }

    /** The driver's own error number — MySQL 1045, Postgres 7, SQL Server 18456. */
    private static function driverCode(Throwable $e): int|string|null
    {
        $info = $e instanceof PDOException ? $e->errorInfo : null;

        if (is_array($info) && isset($info[1]) && (is_int($info[1]) || is_string($info[1]))) {
            return $info[1];
        }

        return null;
    }

    /**
     * The HTTP status behind a failed request, whichever client raised it.
     * Guzzle exposes the response object, Laravel's client wrapper exposes a
     * `$response`, and both are read reflection-free through the methods and
     * properties they document.
     */
    private static function httpStatus(Throwable $e): ?int
    {
        if (method_exists($e, 'getStatusCode')) {
            $status = $e->getStatusCode();

            return is_int($status) ? $status : null;
        }

        if (method_exists($e, 'getResponse')) {
            $response = $e->getResponse();

            if (is_object($response) && method_exists($response, 'getStatusCode')) {
                return (int) $response->getStatusCode();
            }
        }

        if (property_exists($e, 'response')) {
            $response = $e->response;

            if (is_object($response) && method_exists($response, 'status')) {
                return (int) $response->status();
            }
        }

        return null;
    }
}
