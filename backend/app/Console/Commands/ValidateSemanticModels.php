<?php

namespace App\Console\Commands;

use App\Exceptions\ApiException;
use App\Services\Semantic\Code\ModelBundle;
use App\Services\Semantic\Code\ModelLinter;
use Illuminate\Console\Command;

/**
 * `mad-dash:validate semantic/` — the pull-request check.
 *
 * Reads a directory of model files and nothing else: no database, no
 * connection, no organization. That is what lets it run on a bare CI runner
 * checked out at the pull request, which is where a modelling mistake is
 * cheapest to fix.
 *
 * Exit codes are the contract:
 *   0  every file parses, versions, and validates
 *   1  at least one file would not import (warnings alone never fail)
 *   2  the directory does not exist — a wrong path in a workflow file
 *
 * `--json=<file>` writes the findings for a step that annotates the diff;
 * `--json=-` puts them on stdout instead of the human summary.
 */
class ValidateSemanticModels extends Command
{
    protected $signature = 'mad-dash:validate
        {dir : Directory holding the model files (models/*.yaml)}
        {--engine= : Target engine for SQL-based models (mysql|pgsql|sqlite|sqlsrv|clickhouse). Strictest when omitted}
        {--json= : Write the machine-readable findings to this path ("-" for stdout)}';

    protected $description = 'Validate a directory of semantic model files (models as code)';

    public function handle(ModelLinter $linter): int
    {
        $dir = (string) $this->argument('dir');

        try {
            $files = ModelBundle::read($dir);
        } catch (ApiException $exception) {
            $this->error($exception->getMessage());

            return self::INVALID;
        }

        $engine = trim((string) $this->option('engine'));
        $report = $linter->lint($files, $engine === '' ? null : $engine);

        $json = trim((string) $this->option('json'));
        $summary = $report->toArray();

        if ($json === '-') {
            $this->output->writeln((string) json_encode(
                $summary,
                JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE,
            ));

            return $report->ok() ? self::SUCCESS : self::FAILURE;
        }

        if ($json !== '') {
            file_put_contents($json, json_encode(
                $summary,
                JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE,
            )."\n");
        }

        foreach ($report->findings as $finding) {
            $where = trim(($finding['file'] ?? '').($finding['model'] === null ? '' : " [{$finding['model']}]"));
            $line = ($where === '' ? '' : $where.': ').$finding['code'].' — '.$finding['message'];
            $finding['severity'] === 'error' ? $this->error($line) : $this->warn($line);
        }

        $this->line(sprintf(
            '%d model file(s): %d error(s), %d warning(s).',
            $summary['models'],
            $summary['errors'],
            $summary['warnings'],
        ));

        return $report->ok() ? self::SUCCESS : self::FAILURE;
    }
}
