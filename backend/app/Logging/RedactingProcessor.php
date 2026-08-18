<?php

namespace App\Logging;

use App\Services\Observability\LogRedactor;
use Monolog\LogRecord;
use Monolog\Processor\ProcessorInterface;
use Throwable;

/**
 * Scrubs every record on its way to a handler.
 *
 * A processor is the right layer for this: it runs once, before any
 * formatter, so it protects the plain text log, the JSON log and anything a
 * self-hoster bolts on (syslog, Papertrail, Slack) with one registration —
 * and it cannot be forgotten at a call site, which is exactly how log leaks
 * happen in practice. See {@see LogRedactor} for what is removed and what is
 * deliberately kept.
 *
 * It is fail-open by design: a redaction that throws must not swallow the log
 * line an operator is about to need, so the original record is returned
 * unchanged. That is the one case where the raw message survives, and it can
 * only be reached by a bug in the redactor itself.
 */
class RedactingProcessor implements ProcessorInterface
{
    public function __invoke(LogRecord $record): LogRecord
    {
        try {
            return $record->with(
                message: LogRedactor::text($record->message),
                context: LogRedactor::context($record->context),
                extra: LogRedactor::context($record->extra),
            );
        } catch (Throwable) {
            return $record;
        }
    }
}
