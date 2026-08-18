<?php

namespace Tests\Feature;

use App\Console\Commands\GenerateErrorCodesDoc;
use App\Support\ErrorCodes;
use Tests\TestCase;

/**
 * docs/api-errors.md is generated from the ErrorCodes catalog. This test is
 * the sync contract: regenerate in memory and byte-compare against the
 * committed file. It fails when (a) a code was added/renamed without running
 * the command, (b) the command's status/description maps miss a code (the
 * generator throws), or (c) someone edited the doc by hand.
 */
class ErrorCodesDocTest extends TestCase
{
    public function test_every_code_has_a_status_and_a_description(): void
    {
        foreach (ErrorCodes::all() as $constant => $code) {
            $this->assertArrayHasKey(
                $code,
                GenerateErrorCodesDoc::STATUSES,
                "ErrorCodes::$constant ('$code') has no HTTP status in GenerateErrorCodesDoc::STATUSES.",
            );
            $this->assertArrayHasKey(
                $code,
                GenerateErrorCodesDoc::DESCRIPTIONS,
                "ErrorCodes::$constant ('$code') has no description in GenerateErrorCodesDoc::DESCRIPTIONS.",
            );
        }

        $known = array_values(ErrorCodes::all());
        foreach ([...array_keys(GenerateErrorCodesDoc::STATUSES), ...array_keys(GenerateErrorCodesDoc::DESCRIPTIONS)] as $code) {
            $this->assertContains(
                $code,
                $known,
                "GenerateErrorCodesDoc maps '$code', which is not an ErrorCodes constant.",
            );
        }
    }

    public function test_api_errors_doc_is_in_sync_with_the_catalog(): void
    {
        $path = GenerateErrorCodesDoc::docPath();

        $this->assertFileExists(
            $path,
            'docs/api-errors.md is missing — run `php artisan mad-dash:error-codes`.',
        );

        $this->assertSame(
            GenerateErrorCodesDoc::markdown(),
            file_get_contents($path),
            'docs/api-errors.md is stale — run `php artisan mad-dash:error-codes` and commit the result.',
        );
    }

    public function test_check_option_reports_in_sync(): void
    {
        $this->artisan('mad-dash:error-codes', ['--check' => true])->assertExitCode(0);
    }
}
