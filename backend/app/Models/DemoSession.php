<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;

/** Internal lifecycle registry; never accepts visitor-provided identities or paths. */
class DemoSession extends Model
{
    protected $guarded = ['id'];

    protected function casts(): array
    {
        return ['expires_at' => 'datetime'];
    }

    public function toSafeArray(): array
    {
        return ['expiresAt' => $this->expires_at->toIso8601String(), 'dashboardUlid' => $this->dashboard_ulid];
    }
}
