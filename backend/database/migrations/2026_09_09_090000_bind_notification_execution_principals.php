<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        foreach (['widget_alerts', 'dashboard_subscriptions'] as $name) {
            Schema::table($name, function (Blueprint $table): void {
                // Old created_by cannot identify who last changed destinations.
                $table->foreignId('run_as_user_id')->nullable()->constrained('users')->nullOnDelete();
                $table->boolean('execution_bound')->default(false);
            });
        }
        Schema::table('widget_alerts', fn (Blueprint $table) => $table->char('last_value_scope_hash', 64)->nullable());
    }

    public function down(): void
    {
        Schema::table('widget_alerts', fn (Blueprint $table) => $table->dropColumn('last_value_scope_hash'));
        foreach (['widget_alerts', 'dashboard_subscriptions'] as $name) {
            Schema::table($name, function (Blueprint $table): void {
                $table->dropConstrainedForeignId('run_as_user_id');
                $table->dropColumn('execution_bound');
            });
        }
    }
};
