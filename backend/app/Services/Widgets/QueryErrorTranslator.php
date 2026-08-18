<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use Throwable;

/**
 * QueryErrorTranslator — driver/transport errors NEVER go on the wire
 * verbatim. Every failure from the client-database funnel is mapped to a
 * stable error code plus a heuristic `details.hint`
 * (unknown_column | permission_denied | syntax_error | timeout); the raw
 * driver message is included as `details.driverMessage` only when the caller
 * says so (owner/admin role + config `security.expose_driver_errors`).
 *
 * Classification:
 *   - connect-phase failures (refused/DNS/auth/unreachable) → 502 datasource.unreachable
 *   - statement-timeout kills → 504 query.timeout
 *   - a refused COST cap (BigQuery maximumBytesBilled) → 422 query.cost_limit
 *   - everything else (bad column, syntax, denied SELECT, …) → 422 query.failed
 *
 * Shared by WidgetRenderer (render/preview) and DataSourceQueryController
 * (SQL studio) so both funnels degrade identically. The audit row already
 * carries the full error (QueryRunner wrote it before rethrowing).
 */
final class QueryErrorTranslator
{
    /**
     * Connect-phase failures — the data source cannot be used at all.
     *
     * The clickhouse arm is HTTP-shaped: Guzzle reports unreachable hosts as
     * "cURL error N: …" and ClickHouse answers bad credentials with a 403 body
     * saying "Authentication failed", which is a connect-phase failure exactly
     * like mysql's "access denied for user".
     */
    private const UNREACHABLE_PATTERN = '/connection refused|could not connect|unable to connect|failed to connect'
        .'|getaddrinfo|name or service not known|nodename nor servname|no such host'
        .'|connection timed out|server has gone away|unable to open database'
        .'|access denied for user|password authentication failed|SQLSTATE\[HY000\] \[2002\]'
        .'|could not resolve host|cURL error|authentication failed|AUTHENTICATION_FAILED'
        .'|REQUIRED_PASSWORD|UNKNOWN_DATABASE'
        // BigQuery / Snowflake: the credential itself was rejected, or the
        // project/account does not exist — all connect-phase, none of them a
        // problem with the query the user wrote.
        .'|Invalid JWT|JWT token is invalid|invalid_grant|invalid_client'
        .'|could not sign the token request|private key could not be read'
        .'|no service-account credentials|no private key stored'
        .'|Not found: Project|was not found in location/i';

    /**
     * The statement time budget killed the query. ClickHouse enforces the
     * mad-dash budget as the `max_execution_time` setting and reports the kill
     * as "Timeout exceeded: elapsed … (TIMEOUT_EXCEEDED)".
     */
    private const TIMEOUT_PATTERN = '/statement timeout|max_execution_time|max_statement_time'
        .'|maximum statement execution time|query execution was interrupted|canceling statement due to'
        .'|timeout exceeded|TIMEOUT_EXCEEDED|TOO_SLOW'
        // Snowflake reports the STATEMENT_TIMEOUT_IN_SECONDS kill this way;
        // BigQuery's jobTimeoutMs kill says "exceeded limit for job execution".
        .'|reached its statement or warehouse timeout'
        .'|exceeded the statement time budget|exceeded the time budget'
        .'|Job execution was cancelled|exceeded limit for job/i';

    /**
     * A cost ceiling refused the job BEFORE it ran. Today only BigQuery has
     * one (`maximumBytesBilled`); it answers with reason `bytesBilledLimitExceeded`
     * and a message naming the limit. Nothing was scanned and nothing was
     * billed, which is why this is not a failure of the query so much as a
     * budget decision the user can act on.
     */
    private const COST_LIMIT_PATTERN = '/maximumBytesBilled|bytesBilledLimitExceeded'
        .'|exceeded limit for bytes billed|would scan more data than/i';

    private const HINT_PATTERNS = [
        'unknown_column' => '/unknown column|no such column|column .* does not exist|undefined column'
            .'|unknown identifier|UNKNOWN_IDENTIFIER|there.s no column'
            // BigQuery: "Unrecognized name: totl at [1:8]".
            // Snowflake: "invalid identifier 'TOTL'".
            .'|Unrecognized name|invalid identifier/i',
        'permission_denied' => '/permission denied|command denied|denied to user|must be owner'
            .'|read.?only|attempt to write a readonly database'
            .'|not enough privileges|ACCESS_DENIED'
            // BigQuery answers a missing IAM role with reason `accessDenied`;
            // Snowflake with "Insufficient privileges to operate on …".
            .'|accessDenied|Insufficient privileges|does not have bigquery/i',
        'syntax_error' => '/syntax error|near "|check the manual that corresponds'
            .'|cannot parse|SYNTAX_ERROR|UNKNOWN_FUNCTION'
            // Snowflake wraps every compile failure in this prefix.
            .'|SQL compilation error/i',
    ];

    /**
     * Connect-phase diagnosis, one level finer than {@see translate()}.
     *
     * `datasource.unreachable` is the right ERROR CODE for every failure in
     * this family — the connector cannot be used, and a rendering client has
     * the same thing to say about all of them. It is the wrong DIAGNOSIS for
     * a human setting a connector up, where the four failures that account
     * for almost every attempt (wrong host, wrong credentials, wrong port,
     * TLS) each have a different fix and must not be flattened into "could
     * not reach the data source".
     *
     * The reasons are stable tokens, safe to put on the wire: they are
     * derived FROM the driver message and contain nothing of it. Order is
     * significant — a refused login and a refused socket both mention
     * "connection", and TLS failures often quote a host — so the most
     * specific cause is matched first.
     */
    private const CONNECT_REASONS = [
        // The server answered and rejected who we are. Includes the cloud
        // warehouses, where the "password" is a signed JWT or a key pair.
        'auth_failed' => '/access denied for user|password authentication failed|authentication failed'
            .'|AUTHENTICATION_FAILED|REQUIRED_PASSWORD|login failed for user|incorrect user name or password'
            .'|role .* does not exist|invalid_grant|invalid_client|Invalid JWT|JWT token is invalid'
            .'|could not sign the token request|private key could not be read'
            .'|no service-account credentials|no private key stored/i',
        // A handshake that never got as far as credentials.
        'tls_failed' => '/\bSSL\b|\bTLS\b|certificate|self.signed|handshake failure|ssl3_'
            .'|cURL error (35|58|60|66|77)/i',
        'host_unresolved' => '/getaddrinfo|name or service not known|nodename nor servname|no such host'
            .'|could not resolve host|could not translate host name|temporary failure in name resolution'
            .'|cURL error 6/i',
        // Before `connection_refused`: MySQL reports BOTH under the same
        // "[HY000] [2002]" prefix, and only the tail says which it was.
        'timed_out' => '/timed out|connection timeout|timeout expired|cURL error 28/i',
        'connection_refused' => '/connection refused|actively refused|no route to host|network is unreachable'
            .'|SQLSTATE\[HY000\] \[2002\]|cURL error 7/i',
        // Reached, authenticated, but pointed at something that is not there
        // (or that this user is not allowed to know exists).
        'unknown_database' => '/unknown database|UNKNOWN_DATABASE|database .* does not exist'
            .'|cannot open database|unable to open database|Not found: (Project|Dataset)'
            .'|does not exist or not authorized/i',
        'permission_denied' => '/permission denied|not enough privileges|ACCESS_DENIED'
            .'|Insufficient privileges|accessDenied|does not have bigquery/i',
    ];

    /**
     * Which of {@see CONNECT_REASONS} the failure is, or null when the
     * message matches none of them (the caller then falls back to the
     * translated sentence, which is always safe to show).
     */
    public function connectReason(Throwable $e): ?string
    {
        $message = $e->getMessage();

        foreach (self::CONNECT_REASONS as $reason => $pattern) {
            if (preg_match($pattern, $message)) {
                return $reason;
            }
        }

        return null;
    }

    /**
     * @param  bool  $exposeDriverMessage  include the raw driver message
     *                                     (owner/admin + config gate — decided by the caller)
     */
    public function translate(Throwable $e, bool $exposeDriverMessage): ApiException
    {
        if ($e instanceof ApiException) {
            return $e;
        }

        $message = $e->getMessage();

        if (preg_match(self::TIMEOUT_PATTERN, $message)) {
            return new ApiException(
                ErrorCodes::QUERY_TIMEOUT,
                'The query exceeded the execution time limit.',
                504,
                $this->details('timeout', $message, $exposeDriverMessage),
            );
        }

        // BEFORE the generic branch: a refused cost cap is a distinct,
        // actionable outcome (nothing ran, nothing was billed) and deserves its
        // own code rather than being flattened into "the query failed".
        if (preg_match(self::COST_LIMIT_PATTERN, $message)) {
            return new ApiException(
                ErrorCodes::QUERY_COST_LIMIT,
                'The query would scan more data than this connection allows.',
                422,
                $this->details('cost_limit', $message, $exposeDriverMessage),
            );
        }

        if (preg_match(self::UNREACHABLE_PATTERN, $message)) {
            return new ApiException(
                ErrorCodes::DATASOURCE_UNREACHABLE,
                'Could not reach the data source.',
                502,
                $this->details(null, $message, $exposeDriverMessage),
            );
        }

        return new ApiException(
            ErrorCodes::QUERY_FAILED,
            'The query failed to execute.',
            422,
            $this->details($this->hint($message), $message, $exposeDriverMessage),
        );
    }

    private function hint(string $message): ?string
    {
        foreach (self::HINT_PATTERNS as $hint => $pattern) {
            if (preg_match($pattern, $message)) {
                return $hint;
            }
        }

        return null;
    }

    private function details(?string $hint, string $message, bool $exposeDriverMessage): array
    {
        $details = [];
        if ($hint !== null) {
            $details['hint'] = $hint;
        }
        if ($exposeDriverMessage) {
            $details['driverMessage'] = $message;
        }

        return $details;
    }
}
