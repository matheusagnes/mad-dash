<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;

/**
 * What `mad-dash:validate` found, in a shape a CI job can act on.
 *
 * Two severities, and the distinction is load-bearing:
 *
 *   issue    the file cannot be applied — fails the check (exit 1)
 *   warning  the file is applicable but something is untidy (a model whose
 *            file is named differently, a stale index) — reported, never a
 *            failed build. A PR check that blocks on tidiness gets bypassed,
 *            and then it blocks on nothing at all.
 *
 * Every issue carries the ORIGINAL error code, so `dataset.invalid_expression`
 * in CI is the same string the model builder shows the person who wrote the
 * expression, and the same key the frontend translates.
 */
final class ModelLintReport
{
    /** @var list<array{severity: string, file: ?string, model: ?string, code: string, message: string, details: array}> */
    public array $findings = [];

    private int $models = 0;

    public function counted(): void
    {
        $this->models++;
    }

    public function issue(?string $file, ?string $model, string $code, string $message, array $details = []): void
    {
        $this->findings[] = [
            'severity' => 'error',
            'file' => $file,
            'model' => $model,
            'code' => $code,
            'message' => $message,
            'details' => $details,
        ];
    }

    public function warn(?string $file, ?string $model, string $code, string $message, array $details = []): void
    {
        $this->findings[] = [
            'severity' => 'warning',
            'file' => $file,
            'model' => $model,
            'code' => $code,
            'message' => $message,
            'details' => $details,
        ];
    }

    /** Keeps the exception's own code and details — no re-wording. */
    public function fromException(?string $file, ?string $model, ApiException $exception): void
    {
        $this->issue($file, $model, $exception->errorCode, $exception->getMessage(), $exception->details);
    }

    /** @return list<array<string, mixed>> */
    public function errors(): array
    {
        return array_values(array_filter($this->findings, fn (array $f) => $f['severity'] === 'error'));
    }

    /** @return list<array<string, mixed>> */
    public function warnings(): array
    {
        return array_values(array_filter($this->findings, fn (array $f) => $f['severity'] === 'warning'));
    }

    public function ok(): bool
    {
        return $this->errors() === [];
    }

    public function toArray(): array
    {
        return [
            'ok' => $this->ok(),
            'models' => $this->models,
            'errors' => count($this->errors()),
            'warnings' => count($this->warnings()),
            'findings' => $this->findings,
        ];
    }
}
