<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Data sources domain:
 *  - `data_sources`         connections to CLIENT databases (mysql|pgsql|sqlite,
 *                           direct or via SSH tunnel). Secrets (password, ssh
 *                           password/key) are stored via Laravel `encrypted`
 *                           casts, hence text columns.
 *  - `data_source_schemas`  read-through cache of the introspected client
 *                           schema (one row per data source).
 *  - `query_runs`           append-only audit of every execution against a
 *                           client database (success AND error). No updated_at,
 *                           no FKs — audit rows must outlive their subjects.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('data_sources')) {
            Schema::create('data_sources', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
                $table->string('name');
                $table->string('engine', 16); // mysql | pgsql | sqlite
                $table->string('mode', 16)->default('direct'); // direct | ssh
                $table->string('host')->nullable();
                $table->unsignedInteger('port')->nullable();
                $table->string('database')->nullable(); // db name, or file path for sqlite
                $table->string('username')->nullable();
                $table->text('password')->nullable(); // encrypted cast
                $table->string('ssh_host')->nullable();
                $table->unsignedInteger('ssh_port')->nullable();
                $table->string('ssh_user')->nullable();
                $table->text('ssh_password')->nullable(); // encrypted cast
                $table->text('ssh_private_key')->nullable(); // encrypted cast
                $table->boolean('ssh_use_key')->default(false);
                $table->boolean('read_only')->default(true);
                $table->json('options')->nullable();
                $table->string('status', 16)->default('unknown'); // unknown | online | offline
                $table->string('server_version')->nullable();
                $table->timestamp('last_checked_at')->nullable();
                $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
                $table->timestamps();
                $table->softDeletes();

                $table->index(['organization_id', 'name']);
            });
        }

        if (! Schema::hasTable('data_source_schemas')) {
            Schema::create('data_source_schemas', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('data_source_id')->unique()->constrained()->cascadeOnDelete();
                $table->longText('schema_json');
                $table->unsignedInteger('tables_count')->default(0);
                $table->timestamp('introspected_at')->nullable();
                $table->timestamps();
            });
        }

        if (! Schema::hasTable('query_runs')) {
            Schema::create('query_runs', function (Blueprint $table): void {
                $table->id();
                $table->unsignedBigInteger('organization_id')->index();
                $table->unsignedBigInteger('data_source_id')->index();
                $table->unsignedBigInteger('widget_id')->nullable();
                $table->unsignedBigInteger('dashboard_id')->nullable();
                $table->unsignedBigInteger('dataset_id')->nullable();
                $table->string('source', 16); // render | preview | test | introspect | embed | pivot | ...
                $table->unsignedBigInteger('user_id')->nullable();
                $table->string('embed_jti')->nullable();
                $table->text('sql');
                $table->unsignedInteger('bindings_count')->default(0);
                $table->string('status', 8); // ok | error
                $table->integer('row_count')->nullable();
                $table->integer('exec_ms')->nullable();
                $table->boolean('cache_hit')->default(false);
                $table->text('error')->nullable();
                $table->timestamp('created_at')->nullable(); // append-only: no updated_at

                $table->index(['organization_id', 'created_at']);
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('query_runs');
        Schema::dropIfExists('data_source_schemas');
        Schema::dropIfExists('data_sources');
    }
};
