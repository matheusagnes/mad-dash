<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * An organization's LLM credential for one provider — the key that funds the
 * surfaces with no user behind them (the embedded assistant, the insight
 * digest). Read and written only through App\Services\Ai\OrgLlmKeyService.
 *
 * Deliberately NOT BelongsToOrganization: the digest runs in a queue worker
 * and the embedded assistant runs on the embed/public channels, none of which
 * necessarily has a primed TenantContext at the moment the key is read. Every
 * query therefore names `organization_id` explicitly, which is also what keeps
 * "which org pays for this call" a visible decision at each call site rather
 * than an ambient one.
 */
class OrganizationLlmKey extends Model
{
    protected $fillable = [
        'organization_id', 'provider', 'encrypted_key', 'key_suffix', 'default_model', 'updated_by',
    ];

    /** Ciphertext never travels through toArray()/toJson() by accident. */
    protected $hidden = ['encrypted_key'];

    public function organization(): BelongsTo
    {
        return $this->belongsTo(Organization::class);
    }

    public function editor(): BelongsTo
    {
        return $this->belongsTo(User::class, 'updated_by');
    }
}
