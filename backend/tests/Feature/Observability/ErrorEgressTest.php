<?php

namespace Tests\Feature\Observability;

use App\Jobs\CheckWidgetAlert;
use App\Jobs\SendDashboardSubscription;
use App\Jobs\SyncDataSourceSchema;
use App\Logging\RedactingProcessor;
use App\Models\DataSource;
use App\Models\Mcp\McpAccessLog;
use App\Models\Mcp\McpAccessToken;
use App\Models\NotificationChannel;
use App\Services\DatabaseManager\ClientDbIntrospector;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Notifications\ChannelDispatcher;
use App\Services\Notifications\NotificationMessage;
use App\Services\Query\CacheStatsRecorder;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Log\Events\MessageLogged;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Schema;
use Symfony\Component\Mailer\Exception\TransportException;
use Tests\TestCase;

/**
 * Call sites must not hand a secret to the log pipeline in the first place.
 *
 * {@see RedactingProcessor} scrubs whatever reaches a handler and
 * stays where it is — but a redactor is a net, not a policy: it is
 * pattern-based, it runs on a string that already held the secret, and a
 * self-hoster who adds a handler ahead of it, or a message shape the patterns
 * do not know, gets no protection at all. So the fixed call sites are pinned
 * here directly, one test per egress, against the exception shapes that
 * actually produce the leak:
 *
 *  - `QueryException::getMessage()` appends the statement WITH its bindings
 *    interpolated — every failed write to our own tables is one;
 *  - Symfony Mailer's transport exceptions spell out every recipient and the
 *    SMTP username;
 *  - PDO connect failures name the DSN, the login and the client address.
 *
 * The assertion is deliberately blunt: the exception's own message must not
 * appear ANYWHERE in the log context, and the class must.
 */
class ErrorEgressTest extends TestCase
{
    use RefreshDatabase;

    /** @var list<array{message:string,context:array<string,mixed>}> */
    private array $lines = [];

    protected function setUp(): void
    {
        parent::setUp();

        Log::listen(function (MessageLogged $logged): void {
            $this->lines[] = ['message' => $logged->message, 'context' => $logged->context];
        });
    }

    /** The one line whose message contains `$needle`. */
    private function line(string $needle): array
    {
        foreach ($this->lines as $line) {
            if (str_contains($line['message'], $needle)) {
                return $line;
            }
        }

        $this->fail("no log line matching '{$needle}' (got: ".implode(' | ', array_column($this->lines, 'message')).')');
    }

    /**
     * The context names the exception CLASS and quotes nothing of its
     * message — checked fragment by fragment so a partial copy fails too.
     *
     * @param  array<string, mixed>  $context
     * @param  list<string>  $fragments  substrings of the message that must be absent
     */
    private function assertSafe(array $context, string $class, array $fragments): void
    {
        $this->assertSame($class, $context['exception'] ?? null);

        $flat = json_encode($context, JSON_THROW_ON_ERROR);
        foreach ($fragments as $fragment) {
            $this->assertStringNotContainsString($fragment, $flat, "leaked: {$fragment}");
        }
    }

    // ── mailer exceptions: the recipient list ─────────────────────────────

    /**
     * Symfony phrases an SMTP rejection as "Expected response code 250 but
     * got code 550 … for <ana@acme.example>", so a failed digest would
     * otherwise publish the very distribution list this job goes to the
     * trouble of never putting in a To: header.
     */
    public function test_a_failed_subscription_logs_the_mailer_class_not_the_recipients(): void
    {
        $exception = new TransportException(
            'Expected response code "250" but got code "550", with message '
            .'"550 5.1.1 <ana@acme.example>: Recipient address rejected" (SMTP user smtp-bi@acme.example)'
        );

        (new SendDashboardSubscription(42))->failed($exception);

        $context = $this->line('dashboard subscription delivery failed')['context'];

        $this->assertSame(42, $context['subscription']);
        $this->assertSafe($context, TransportException::class, [
            'ana@acme.example', 'smtp-bi@acme.example', 'Recipient address rejected',
        ]);
    }

    public function test_a_failed_alert_logs_the_mailer_class_not_the_recipients(): void
    {
        $exception = new TransportException('Connection could not be established with host smtp.acme.example: '
            .'authentication failed for user smtp-bi@acme.example');

        (new CheckWidgetAlert(7))->failed($exception);

        $context = $this->line('widget alert evaluation failed')['context'];

        $this->assertSame(7, $context['alert']);
        $this->assertSafe($context, TransportException::class, ['smtp-bi@acme.example']);
    }

    /** `failed()` is also called with null (a job killed by the queue). */
    public function test_a_failed_job_without_an_exception_still_logs_its_identity(): void
    {
        (new CheckWidgetAlert(9))->failed(null);

        $context = $this->line('widget alert evaluation failed')['context'];

        $this->assertSame(9, $context['alert']);
        $this->assertArrayNotHasKey('exception', $context);
    }

    // ── QueryException: the statement with its bindings ───────────────────

    /**
     * A health-stamp write is a write to OUR database, so its failure is a
     * QueryException whose message carries the UPDATE together with the
     * bindings — one of which is `last_error`, the text the remote answered.
     */
    public function test_a_failed_channel_stamp_logs_the_class_not_the_statement(): void
    {
        $this->actingAsOrgUser('admin');

        $channel = NotificationChannel::create([
            'type' => 'email', 'name' => 'Ops', 'config' => ['recipients' => []],
        ]);

        // The stamp is the only write left once the table is gone.
        Schema::drop('notification_channels');

        app(ChannelDispatcher::class)->deliver($channel, new NotificationMessage(
            kind: NotificationMessage::KIND_TEST,
            title: 'Acme',
            url: 'https://studio.example.com/settings',
            generatedAt: 'now',
            generatedAtIso: '2026-08-17T09:00:00+00:00',
        ), maxAttempts: 1);

        $context = $this->line('could not stamp notification channel health')['context'];

        $this->assertSame($channel->ulid, $context['channel']);
        $this->assertSame('email', $context['type']);
        $this->assertSame('Illuminate\Database\QueryException', $context['exception']);
        $this->assertStringNotContainsString(
            'update',
            mb_strtolower(json_encode($context, JSON_THROW_ON_ERROR)),
        );
    }

    /** The same shape on the render hot path: the upsert, and its counters. */
    public function test_a_failed_cache_stat_flush_logs_the_class_not_the_statement(): void
    {
        $this->actingAsOrgUser('owner');

        $recorder = app(CacheStatsRecorder::class);
        $recorder->record($this->organization->id, 1, 'miss', 120);

        Schema::drop('dashboard_cache_stats');
        $recorder->flush();

        $context = $this->line('could not record counter')['context'];

        $this->assertSame('Illuminate\Database\QueryException', $context['exception']);
        $this->assertStringNotContainsString(
            'dashboard_cache_stats',
            json_encode($context, JSON_THROW_ON_ERROR),
        );
    }

    /**
     * The MCP audit row's bindings are `args_summary` — the arguments an
     * agent passed to a tool.
     */
    public function test_a_failed_mcp_audit_write_logs_the_class_not_the_statement(): void
    {
        $this->actingAsOrgUser('owner');

        $token = McpAccessToken::issueFor($this->organization->id, $this->user->id, 'test', null, null);

        Schema::drop('mcp_access_logs');

        McpAccessLog::record($token, 'run_widget', false, 12, 'query.failed', ['secretParam' => 'value']);

        $context = $this->line('failed to write access log')['context'];

        $this->assertSame('run_widget', $context['tool']);
        $this->assertSame('Illuminate\Database\QueryException', $context['exception']);
        $this->assertStringNotContainsString('secretParam', json_encode($context, JSON_THROW_ON_ERROR));
    }

    // ── PDO connect failures: DSN, login, client address ──────────────────

    /**
     * Schema sync runs against a CUSTOMER database, so the throwable names
     * the login and the address the server refused it from. This was the one
     * driver path in the jobs that logged the message verbatim.
     */
    public function test_a_failed_schema_sync_logs_the_class_not_the_driver_message(): void
    {
        $this->actingAsOrgUser('owner');

        $dataSource = DataSource::create([
            'organization_id' => $this->organization->id,
            'name' => 'Warehouse',
            'engine' => 'sqlite',
            // A path that cannot be opened: the driver answers with it, and
            // with the DSN it built around it.
            'database' => '/nonexistent/mad-dash-egress-fixture.sqlite',
        ]);

        (new SyncDataSourceSchema($dataSource->id))->handle(
            app(SchemaCache::class),
            app(TenantContext::class),
        );

        $context = $this->line('schema sync failed')['context'];

        $this->assertSame($dataSource->ulid, $context['data_source']);
        $this->assertSame('sqlite', $context['engine']);
        $this->assertArrayHasKey('exception', $context);
        $this->assertStringNotContainsString(
            'mad-dash-egress-fixture',
            json_encode($context, JSON_THROW_ON_ERROR),
        );

        // The status stamp — what the UI actually reads — still happened.
        $this->assertSame('offline', $dataSource->fresh()->status);
    }

    // ── the schema payload, which is an API response ──────────────────────

    /**
     * One unreadable table must not take the introspection down — but the
     * per-table note lands in the `/datasources/{ulid}/schema` response, so
     * it is a summary and never the driver's message.
     */
    public function test_an_unreadable_table_reports_a_summary_not_the_driver_message(): void
    {
        $this->actingAsOrgUser('owner');

        $path = sys_get_temp_dir().'/md-egress-'.bin2hex(random_bytes(6)).'.sqlite';
        $pdo = new \PDO('sqlite:'.$path);
        $pdo->setAttribute(\PDO::ATTR_ERRMODE, \PDO::ERRMODE_EXCEPTION);
        $pdo->exec('CREATE TABLE customers (id INTEGER PRIMARY KEY, secret_column TEXT)');
        // A view over a table that is not there: listable, but unreadable.
        $pdo->exec('CREATE VIEW broken_view AS SELECT * FROM gone_missing');

        $tables = (new ClientDbIntrospector)->introspect($pdo);
        $broken = collect($tables['tables'])->firstWhere('name', 'broken_view');

        @unlink($path);

        $this->assertNotNull($broken);
        $this->assertArrayHasKey('error', $broken);
        $this->assertStringStartsWith('PDOException', $broken['error']);
        $this->assertStringNotContainsString('gone_missing', $broken['error']);
        $this->assertStringNotContainsString('SELECT', $broken['error']);
    }
}
