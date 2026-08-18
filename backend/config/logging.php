<?php

use App\Logging\RedactSensitiveData;
use App\Logging\RequestContextProcessor;
use App\Logging\StructuredJsonFormatter;
use Monolog\Handler\NullHandler;
use Monolog\Handler\StreamHandler;
use Monolog\Handler\SyslogUdpHandler;
use Monolog\Processor\PsrLogMessageProcessor;

/*
|--------------------------------------------------------------------------
| mad-dash: redaction and correlation
|--------------------------------------------------------------------------
|
| `tap` installs App\Logging\RedactingProcessor on a channel; `processors`
| adds the request_id / org_id / user_id stamp. Both are applied to every
| shipped channel, and Laravel's `stack` driver inherits the PROCESSORS of the
| channels it stacks — so the default `LOG_CHANNEL=stack` is covered.
|
| The redactor removes SQL text (Laravel's QueryException message embeds the
| statement WITH its bindings), URL query strings, e-mail addresses, JWTs and
| any value under a secret-shaped key. Drop the tap from a channel only if you
| genuinely need verbatim output on a machine nobody else reads.
|
| For production, set LOG_CHANNEL=json: one JSON object per line on stderr,
| with the schema documented in docs/self-hosting.md.
*/
$madDashTaps = [RedactSensitiveData::class];
$madDashProcessors = [PsrLogMessageProcessor::class, RequestContextProcessor::class];

return [

    /*
    |--------------------------------------------------------------------------
    | Default Log Channel
    |--------------------------------------------------------------------------
    |
    | This option defines the default log channel that is utilized to write
    | messages to your logs. The value provided here should match one of
    | the channels present in the list of "channels" configured below.
    |
    */

    'default' => env('LOG_CHANNEL', 'stack'),

    /*
    |--------------------------------------------------------------------------
    | Deprecations Log Channel
    |--------------------------------------------------------------------------
    |
    | This option controls the log channel that should be used to log warnings
    | regarding deprecated PHP and library features. This allows you to get
    | your application ready for upcoming major versions of dependencies.
    |
    */

    'deprecations' => [
        'channel' => env('LOG_DEPRECATIONS_CHANNEL', 'null'),
        'trace' => env('LOG_DEPRECATIONS_TRACE', false),
    ],

    /*
    |--------------------------------------------------------------------------
    | Log Channels
    |--------------------------------------------------------------------------
    |
    | Here you may configure the log channels for your application. Laravel
    | utilizes the Monolog PHP logging library, which includes a variety
    | of powerful log handlers and formatters that you're free to use.
    |
    | Available drivers: "single", "daily", "slack", "syslog",
    |                    "errorlog", "monolog", "custom", "stack"
    |
    */

    'channels' => [

        'stack' => [
            'driver' => 'stack',
            'channels' => explode(',', (string) env('LOG_STACK', 'single')),
            'ignore_exceptions' => false,
        ],

        'single' => [
            'driver' => 'single',
            'path' => storage_path('logs/laravel.log'),
            'level' => env('LOG_LEVEL', 'debug'),
            'replace_placeholders' => true,
            'tap' => $madDashTaps,
            'processors' => $madDashProcessors,
        ],

        'daily' => [
            'driver' => 'daily',
            'path' => storage_path('logs/laravel.log'),
            'level' => env('LOG_LEVEL', 'debug'),
            'max_files' => env('LOG_DAILY_DAYS', 14),
            'replace_placeholders' => true,
            'tap' => $madDashTaps,
            'processors' => $madDashProcessors,
        ],

        'monthly' => [
            'driver' => 'monthly',
            'path' => storage_path('logs/laravel.log'),
            'level' => env('LOG_LEVEL', 'debug'),
            'max_files' => 3,
            'replace_placeholders' => true,
            'tap' => $madDashTaps,
            'processors' => $madDashProcessors,
        ],

        /*
         * Structured logging: one JSON object per line on stderr, which is
         * what a container wants — the runtime already collects stderr, so
         * there is no log file to rotate, mount or lose on a redeploy.
         *
         * The schema is a contract (see App\Logging\StructuredJsonFormatter
         * and docs/self-hosting.md); correlation ids are promoted to
         * top-level fields so `request_id:…` is an indexed query rather than
         * a substring search.
         */
        'json' => [
            'driver' => 'monolog',
            'level' => env('LOG_LEVEL', 'debug'),
            'handler' => StreamHandler::class,
            'handler_with' => ['stream' => env('LOG_JSON_STREAM', 'php://stderr')],
            'formatter' => StructuredJsonFormatter::class,
            'tap' => $madDashTaps,
            'processors' => $madDashProcessors,
        ],

        'slack' => [
            'driver' => 'slack',
            'url' => env('LOG_SLACK_WEBHOOK_URL'),
            'username' => env('LOG_SLACK_USERNAME', env('APP_NAME', 'Laravel')),
            'emoji' => env('LOG_SLACK_EMOJI', ':boom:'),
            'level' => env('LOG_LEVEL', 'critical'),
            'replace_placeholders' => true,
        ],

        'papertrail' => [
            'driver' => 'monolog',
            'level' => env('LOG_LEVEL', 'debug'),
            'handler' => env('LOG_PAPERTRAIL_HANDLER', SyslogUdpHandler::class),
            'handler_with' => [
                'host' => env('PAPERTRAIL_URL'),
                'port' => env('PAPERTRAIL_PORT'),
                'connectionString' => 'tls://'.env('PAPERTRAIL_URL').':'.env('PAPERTRAIL_PORT'),
            ],
            'processors' => [PsrLogMessageProcessor::class],
        ],

        'stderr' => [
            'driver' => 'monolog',
            'level' => env('LOG_LEVEL', 'debug'),
            'handler' => StreamHandler::class,
            'handler_with' => [
                'stream' => 'php://stderr',
            ],
            'formatter' => env('LOG_STDERR_FORMATTER'),
            'tap' => $madDashTaps,
            'processors' => $madDashProcessors,
        ],

        'syslog' => [
            'driver' => 'syslog',
            'level' => env('LOG_LEVEL', 'debug'),
            'facility' => env('LOG_SYSLOG_FACILITY', LOG_USER),
            'replace_placeholders' => true,
            'tap' => $madDashTaps,
            'processors' => $madDashProcessors,
        ],

        'errorlog' => [
            'driver' => 'errorlog',
            'level' => env('LOG_LEVEL', 'debug'),
            'replace_placeholders' => true,
            'tap' => $madDashTaps,
            'processors' => $madDashProcessors,
        ],

        'null' => [
            'driver' => 'monolog',
            'handler' => NullHandler::class,
        ],

        'emergency' => [
            'path' => storage_path('logs/laravel.log'),
        ],

    ],

];
