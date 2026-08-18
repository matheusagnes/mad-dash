<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * The laravel/ai conversation table only knows about a polymorphic
 * participant, so a conversation started in organization A would otherwise be
 * resumable from organization B by the same user. mad-dash conversations are
 * scoped to the organization they were started in: the chat route creates the
 * row itself (id + participant + title + this column) and every read filters
 * on it.
 *
 * Nullable on purpose — rows the SDK creates on its own (nothing in mad-dash
 * does today) stay valid and simply never match an org-scoped lookup.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::table($this->table(), function (Blueprint $table): void {
            $table->foreignId('organization_id')->nullable()->after('id')
                ->constrained()->nullOnDelete();
        });
    }

    public function down(): void
    {
        Schema::table($this->table(), function (Blueprint $table): void {
            $table->dropConstrainedForeignId('organization_id');
        });
    }

    private function table(): string
    {
        return config('ai.conversations.tables.conversations', 'agent_conversations');
    }
};
