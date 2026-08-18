<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Support\Carbon;

/**
 * One organization's AI spend for one month and one surface.
 *
 * Not BelongsToOrganization, for the same reason as OrganizationLlmKey: the
 * embed/public channels and the queue worker read it, and "which organization
 * is being billed" must be an explicit argument everywhere, never inherited
 * from whatever context happens to be primed.
 */
class AiUsageCounter extends Model
{
    /** The embedded, customer-facing assistant (embed tokens + public links). */
    public const SURFACE_EMBED_ASSISTANT = 'embed_assistant';

    /** The scheduled insight digest's narration pass. */
    public const SURFACE_DIGEST = 'digest';

    protected $fillable = [
        'organization_id', 'period', 'surface', 'questions', 'input_tokens', 'output_tokens',
    ];

    protected function casts(): array
    {
        return [
            'questions' => 'integer',
            'input_tokens' => 'integer',
            'output_tokens' => 'integer',
        ];
    }

    /** The billing month a given instant belongs to, in UTC. */
    public static function period(?\DateTimeInterface $at = null): string
    {
        return ($at === null ? now() : Carbon::instance($at))->utc()->format('Y-m');
    }

    public function organization(): BelongsTo
    {
        return $this->belongsTo(Organization::class);
    }
}
