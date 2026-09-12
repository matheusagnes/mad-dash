<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        foreach (['access_grants', 'group_access_grants'] as $name) {
            Schema::table($name, function (Blueprint $table): void {
                // Existing grants retain the ability to edit, within the user's role.
                $table->string('permission', 16)->default('edit');
            });
        }
    }

    public function down(): void
    {
        foreach (['access_grants', 'group_access_grants'] as $name) {
            Schema::table($name, fn (Blueprint $table) => $table->dropColumn('permission'));
        }
    }
};
