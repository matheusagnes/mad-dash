<?php

namespace App\Models\Concerns;

use App\Models\User;
use App\Services\Access\RowConnectionPolicy;
use Illuminate\Support\Facades\Auth;

trait BindsNotificationExecution
{
    public function needsExecutionReview(): bool
    {
        if (! $this->execution_bound || $this->run_as_user_id === null) {
            return true;
        }
        $user = User::find($this->run_as_user_id);

        return $user === null || ! in_array(app(RowConnectionPolicy::class)->role($user, (int) $this->organization_id),
            ['owner', 'admin', 'editor'], true);
    }

    protected static function bootBindsNotificationExecution(): void
    {
        static::creating(function ($model): void {
            if (($actor = Auth::user()) instanceof User) {
                $model->forceFill(['run_as_user_id' => $actor->id, 'execution_bound' => true]);
            }
        });
        static::updating(function ($model): void {
            // Evaluation values and send timestamps never transfer ownership.
            if ($model->isDirty([...$model->getFillable(), 'run_as_user_id', 'execution_bound'])
                && ($actor = Auth::user()) instanceof User) {
                $model->forceFill(['run_as_user_id' => $actor->id, 'execution_bound' => true]);
            }
        });
    }
}
