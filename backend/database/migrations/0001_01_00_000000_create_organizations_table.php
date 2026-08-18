<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

// Organizations = the tenancy root. Billing tables come later; the plan seam
// is just `plan_code` resolved against config/entitlements.
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('organizations')) {
            Schema::create('organizations', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->string('name');
                $table->string('slug')->unique();
                $table->string('plan_code', 32)->default('free');
                $table->json('settings')->nullable();
                $table->timestamp('trial_ends_at')->nullable();
                $table->timestamps();
                $table->softDeletes();
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('organizations');
    }
};
