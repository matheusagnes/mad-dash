<?php

namespace App\Services\Notifications;

use App\Models\User;

/** In-process proof captured before rendering, rechecked before delivery. */
final readonly class DeliveryPermit
{
    public function __construct(public User $user, public string $fingerprint) {}

    public function context(): array
    {
        return ['user' => $this->user, 'user_id' => $this->user->id];
    }
}
