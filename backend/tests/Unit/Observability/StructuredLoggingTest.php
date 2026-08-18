<?php

namespace Tests\Unit\Observability;

use App\Logging\RedactingProcessor;
use App\Logging\StructuredJsonFormatter;
use App\Services\Observability\LogRedactor;
use App\Services\Observability\RequestContext;
use DateTimeImmutable;
use Monolog\Level;
use Monolog\LogRecord;
use Tests\TestCase;

/**
 * The log pipeline has two jobs and this pins both: produce a schema an
 * operator can index on, and never write down a secret.
 *
 * The redaction cases are not hypothetical — each one is a message shape that
 * PHP's own ecosystem produces (Laravel's QueryException, Guzzle's connection
 * errors, Symfony Mailer's transport errors).
 */
class StructuredLoggingTest extends TestCase
{
    private function record(string $message, array $context = [], array $extra = []): LogRecord
    {
        return new LogRecord(
            datetime: new DateTimeImmutable('2026-08-17T12:34:56.789012+00:00'),
            channel: 'testing',
            level: Level::Warning,
            message: $message,
            context: $context,
            extra: $extra,
        );
    }

    private function format(LogRecord $record): array
    {
        $json = (new StructuredJsonFormatter)->format($record);

        $this->assertStringEndsWith("\n", $json);

        return json_decode(trim($json), true, 512, JSON_THROW_ON_ERROR);
    }

    public function test_the_formatter_emits_the_documented_schema(): void
    {
        $line = $this->format($this->record('render failed', ['widget' => '01ABC']));

        $this->assertSame('warning', $line['level']);
        $this->assertSame(Level::Warning->value, $line['severity']);
        $this->assertSame('testing', $line['logger']);
        $this->assertSame('render failed', $line['message']);
        $this->assertSame('mad-dash', $line['service']);
        $this->assertSame(config('app.env'), $line['env']);
        $this->assertStringStartsWith('2026-08-17T12:34:56', $line['ts']);
        $this->assertSame(['widget' => '01ABC'], $line['context']);
    }

    public function test_correlation_fields_are_promoted_out_of_the_context_bag(): void
    {
        // `request_id:…` has to be a field query in a log pipeline, not a
        // substring search inside a nested object.
        $line = $this->format($this->record('hello', [], [
            'request_id' => '01JABCDEF',
            'org_id' => '01JORGULID',
            'user_id' => 42,
            'source' => RequestContext::SOURCE_EMBED,
        ]));

        $this->assertSame('01JABCDEF', $line['request_id']);
        $this->assertSame('01JORGULID', $line['org_id']);
        $this->assertSame(42, $line['user_id']);
        $this->assertSame('embed', $line['source']);
        $this->assertArrayNotHasKey('extra', $line);
    }

    public function test_a_caller_cannot_collide_with_the_schema(): void
    {
        // `extra` is machine-owned (processors); `context` is whatever a call
        // site passed. The machine wins.
        $line = $this->format($this->record('hello', ['request_id' => 'from-caller'], ['request_id' => 'from-processor']));

        $this->assertSame('from-processor', $line['request_id']);
    }

    public function test_one_json_object_per_line_even_with_a_multiline_message(): void
    {
        $line = (new StructuredJsonFormatter)->format($this->record("first\nsecond"));

        $this->assertSame(1, substr_count($line, "\n"));
    }

    public function test_invalid_utf8_still_produces_a_line(): void
    {
        // Silence is the one outcome an operator can never debug.
        $line = $this->format($this->record("bad \xB1\x31 bytes"));

        $this->assertArrayHasKey('message', $line);
    }

    public function test_the_query_exception_tail_never_reaches_the_log(): void
    {
        // Laravel's QueryException::getMessage() interpolates the BINDINGS
        // into the statement — this is the single biggest PII leak in a
        // Laravel app, and it is produced by the framework, not by us.
        $leaky = 'SQLSTATE[23505]: Unique violation: 7 ERROR: duplicate key '
            ."(Connection: pgsql, SQL: insert into users (email) values ('ana@acme.com'))";

        $scrubbed = LogRedactor::text($leaky);

        $this->assertStringNotContainsString('ana@acme.com', $scrubbed);
        $this->assertStringNotContainsString('insert into users', $scrubbed);
        // …while keeping what makes the line diagnosable.
        $this->assertStringContainsString('SQLSTATE[23505]', $scrubbed);
        $this->assertStringContainsString('Unique violation', $scrubbed);
    }

    public function test_url_query_strings_are_stripped_because_clickhouse_puts_bindings_there(): void
    {
        // ClickHouseHttpTransport passes bind values as `param_x=…` URL
        // parameters, and Guzzle appends the full URI to connection errors.
        $leaky = 'cURL error 7: Failed to connect for '
            .'http://ch.internal:8123/?param_email=ana%40acme.com&password=hunter2';

        $scrubbed = LogRedactor::text($leaky);

        $this->assertStringNotContainsString('param_email', $scrubbed);
        $this->assertStringNotContainsString('hunter2', $scrubbed);
        $this->assertStringContainsString('ch.internal:8123', $scrubbed);
    }

    public function test_credentials_in_a_connection_string_are_masked(): void
    {
        $scrubbed = LogRedactor::text('could not connect to postgres://analytics:s3cr3t@db.internal:5432/warehouse');

        $this->assertStringNotContainsString('s3cr3t', $scrubbed);
        $this->assertStringContainsString('db.internal', $scrubbed);
    }

    public function test_jwts_and_long_opaque_tokens_are_masked(): void
    {
        $jwt = 'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk';

        $scrubbed = LogRedactor::text('embed token rejected: '.$jwt);

        $this->assertStringNotContainsString('eyJhbGci', $scrubbed);
        $this->assertStringContainsString(LogRedactor::MASK, $scrubbed);
    }

    public function test_recipient_addresses_from_a_mailer_failure_are_masked(): void
    {
        $scrubbed = LogRedactor::text('Expected response code 250 but got 550 for <alice@acme.com>');

        $this->assertStringNotContainsString('alice@acme.com', $scrubbed);
        $this->assertStringContainsString('550', $scrubbed);
    }

    public function test_secret_shaped_context_keys_lose_their_value_entirely(): void
    {
        $scrubbed = LogRedactor::context([
            'password' => 'hunter2',
            'ssh_private_key' => '-----BEGIN OPENSSH PRIVATE KEY-----',
            'api_key' => 'sk-live-abc',
            'sql' => 'select * from customers',
            'bindings' => ['ana@acme.com'],
            'dashboard' => '01JDASHULID',
            'rows' => 42,
        ]);

        $this->assertSame(LogRedactor::MASK, $scrubbed['password']);
        $this->assertSame(LogRedactor::MASK, $scrubbed['ssh_private_key']);
        $this->assertSame(LogRedactor::MASK, $scrubbed['api_key']);
        $this->assertSame(LogRedactor::MASK, $scrubbed['sql']);
        $this->assertSame(LogRedactor::MASK, $scrubbed['bindings']);
        // What survives is what an operator needs: public ids and counts.
        $this->assertSame('01JDASHULID', $scrubbed['dashboard']);
        $this->assertSame(42, $scrubbed['rows']);
    }

    public function test_nested_context_is_scrubbed_too(): void
    {
        $scrubbed = LogRedactor::context([
            'channel' => ['type' => 'slack', 'token' => 'xoxb-secret', 'url' => 'https://hooks.slack.com/services/T/B/xyz?x=1'],
        ]);

        $this->assertSame(LogRedactor::MASK, $scrubbed['channel']['token']);
        $this->assertStringNotContainsString('x=1', $scrubbed['channel']['url']);
    }

    public function test_the_processor_applies_the_redaction_to_message_and_context(): void
    {
        $processed = (new RedactingProcessor)(
            $this->record(
                'insert failed (Connection: pgsql, SQL: insert into x values (\'ana@acme.com\'))',
                ['password' => 'hunter2'],
            )
        );

        $this->assertStringNotContainsString('ana@acme.com', $processed->message);
        $this->assertSame(LogRedactor::MASK, $processed->context['password']);
    }

    public function test_redaction_survives_a_hostile_payload_without_throwing(): void
    {
        // Fail-open: a redactor that blows up must not swallow the log line
        // an operator is about to need.
        $processed = (new RedactingProcessor)($this->record('x', ['deep' => $this->deepArray(20)]));

        $this->assertNotNull($processed);
    }

    /** @return array<string, mixed> */
    private function deepArray(int $depth): array
    {
        $node = ['leaf' => 'value'];

        for ($i = 0; $i < $depth; $i++) {
            $node = ['child' => $node];
        }

        return $node;
    }
}
