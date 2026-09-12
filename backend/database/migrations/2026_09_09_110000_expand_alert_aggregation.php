<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('widget_alerts', fn (Blueprint $table) => $table->string('aggregation', 20)->default('first')->change());
    }

    public function down(): void
    {
        if (DB::table('widget_alerts')->whereNotIn('aggregation', ['first', 'max', 'min', 'sum'])->exists()) {
            throw new RuntimeException('Convert or remove percentage-change alerts and date-age alerts before rolling back the alert aggregation migration.');
        }
        Schema::table('widget_alerts', fn (Blueprint $table) => $table->string('aggregation', 5)->default('first')->change());
    }
};
