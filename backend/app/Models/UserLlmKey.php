<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * A user's BYOK credential for one LLM provider. Read and written only through
 * App\Services\Ai\ByokKeyService — `encrypted_key` is hidden from array/JSON
 * serialization so an accidental `->toArray()` can never leak the ciphertext.
 *
 * Per USER, not per organization: no tenant scope applies here.
 */
class UserLlmKey extends Model
{
    protected $fillable = ['user_id', 'provider', 'encrypted_key', 'key_suffix', 'default_model'];

    protected $hidden = ['encrypted_key'];

    public function user(): BelongsTo
    {
        return $this->belongsTo(User::class);
    }
}
