<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;

/**
 * One line of the diff. Carries everything the apply step needs (so the apply
 * never re-parses or re-decides) and nothing a client should not see: the
 * resolved definition stays on the PHP side, the wire shape is names only.
 */
final class ModelPlanEntry
{
    /**
     * @param  string  $status  one of ModelPlan::STATUSES
     * @param  string  $model  the model slug — the identity in every environment
     * @param  string|null  $file  path of the file this came from, relative to the root
     * @param  list<array{section: string, added?: list<string>, removed?: list<string>, changed?: list<string>}>  $changes
     * @param  array{code: string, message: string, details: array}|null  $error
     * @param  array<string, mixed>  $payload  resolved attributes for the apply step
     */
    private function __construct(
        public readonly string $status,
        public readonly string $model,
        public readonly string $name,
        public readonly ?string $file,
        public readonly array $changes = [],
        public readonly ?array $error = null,
        public readonly array $payload = [],
    ) {}

    public static function created(string $model, string $name, string $file, array $payload): self
    {
        return new self(ModelPlan::CREATED, $model, $name, $file, [], null, $payload);
    }

    public static function updated(string $model, string $name, string $file, array $changes, array $payload): self
    {
        return new self(ModelPlan::UPDATED, $model, $name, $file, $changes, null, $payload);
    }

    public static function unchanged(string $model, string $name, string $file): self
    {
        return new self(ModelPlan::UNCHANGED, $model, $name, $file);
    }

    /**
     * A file that cannot be applied. The error keeps the ORIGINAL code and
     * details, so a broken expression reports `dataset.invalid_expression`
     * with its {line, col} here exactly as it does in the model builder.
     */
    public static function conflict(string $model, string $name, ?string $file, ApiException $exception): self
    {
        return new self(ModelPlan::CONFLICT, $model, $name, $file, [], [
            'code' => $exception->errorCode,
            'message' => $exception->getMessage(),
            'details' => $exception->details,
        ]);
    }

    public static function removed(string $model, string $name, int $datasetId): self
    {
        return new self(ModelPlan::REMOVED, $model, $name, null, [], null, ['dataset_id' => $datasetId]);
    }

    public static function unmanaged(string $model, string $name): self
    {
        return new self(ModelPlan::UNMANAGED, $model, $name, null);
    }

    public function toApiArray(): array
    {
        return array_filter([
            'status' => $this->status,
            'model' => $this->model,
            'name' => $this->name,
            'file' => $this->file,
            'changes' => $this->changes,
            'error' => $this->error,
        ], fn (mixed $value): bool => $value !== null && $value !== []);
    }
}
