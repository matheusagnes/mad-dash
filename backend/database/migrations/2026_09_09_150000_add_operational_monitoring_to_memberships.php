<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('organization_user', function (Blueprint $table): void {
            $table->boolean('operational_monitoring')->default(false);
            $table->timestamp('monitoring_granted_at')->nullable();
            $table->foreignId('monitoring_granted_by')->nullable()->constrained('users')->nullOnDelete();
        });
    }

    public function down(): void
    {
        Schema::table('organization_user', function (Blueprint $table): void {
            $table->dropConstrainedForeignId('monitoring_granted_by');
            $table->dropColumn(['operational_monitoring', 'monitoring_granted_at']);
        });
    }
};
