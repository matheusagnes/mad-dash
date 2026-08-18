<?php

namespace App\Models;

use App\Models\Concerns\HasUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * Per-dashboard sharing configuration. `mode` selects the channel:
 *  - org:   visible to every organization member (viewer render path)
 *  - link:  tokenized public link (token_hash; post-M3)
 *  - embed: iframe embedding — `allowed_origins` is the CORS allowlist the
 *           EmbedCors middleware enforces (empty/null falls back to
 *           config mad-dash.embed.allowed_origins).
 *
 * No BelongsToOrganization: tenancy is inherited through the dashboard.
 */
class DashboardShare extends Model
{
    use HasUlid;

    public const MODES = ['org', 'link', 'embed'];

    protected $fillable = [
        'dashboard_id', 'mode', 'token_hash', 'allowed_origins',
        'allow_params', 'expires_at', 'created_by',
    ];

    protected function casts(): array
    {
        return [
            'allowed_origins' => 'array',
            'allow_params' => 'array',
            'expires_at' => 'datetime',
        ];
    }

    public function dashboard(): BelongsTo
    {
        return $this->belongsTo(Dashboard::class);
    }

    public function toApiArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'mode' => $this->mode,
            'allowedOrigins' => $this->allowed_origins ?? [],
            'allowParams' => $this->allow_params ?? [],
            'expiresAt' => $this->expires_at?->toIso8601String(),
            'createdAt' => $this->created_at?->toIso8601String(),
        ];
    }
}
