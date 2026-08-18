<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * The embedded assistant switch, per credential.
 *
 * It is deliberately NOT an organization-wide setting: an embed token and a
 * public link are two different audiences (one authenticated end customer of
 * the host application, one anonymous stranger with a URL), and a host must be
 * able to give the first an assistant without giving it to the second. Both
 * default to FALSE — enabling AI for someone else's customers is an explicit,
 * per-credential act.
 *
 * For embed tokens the column is only the LEDGER copy: the authoritative flag
 * travels inside the signed JWT (`ai` claim), because the token is what the
 * request presents. The row exists so the studio can show which live tokens
 * carry the assistant, and so revocation/reporting can reason about it.
 */
return new class extends Migration
{
    public function up(): void
    {
        Schema::table('embed_tokens', function (Blueprint $table): void {
            $table->boolean('ai_enabled')->default(false)->after('allow_json');
        });

        Schema::table('public_links', function (Blueprint $table): void {
            $table->boolean('ai_enabled')->default(false)->after('enabled');
        });
    }

    public function down(): void
    {
        Schema::table('embed_tokens', function (Blueprint $table): void {
            $table->dropColumn('ai_enabled');
        });

        Schema::table('public_links', function (Blueprint $table): void {
            $table->dropColumn('ai_enabled');
        });
    }
};
