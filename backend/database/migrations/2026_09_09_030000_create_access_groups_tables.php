<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('access_groups', function (Blueprint $table): void {
            $table->id();
            $table->char('ulid', 26)->unique();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->string('name', 160);
            $table->string('description', 1000)->nullable();
            $table->timestamps();
            $table->unique(['organization_id', 'name']);
            $table->unique(['organization_id', 'id']);
        });

        Schema::create('access_group_members', function (Blueprint $table): void {
            $table->unsignedBigInteger('organization_id');
            $table->unsignedBigInteger('access_group_id');
            $table->unsignedBigInteger('user_id');
            $table->primary(['access_group_id', 'user_id']);
            $table->index(['organization_id', 'user_id'], 'agm_member_idx');
            $table->foreign(['organization_id', 'access_group_id'], 'agm_group_fk')
                ->references(['organization_id', 'id'])->on('access_groups')->cascadeOnDelete();
            // Removing an organization membership also removes every group link.
            $table->foreign(['organization_id', 'user_id'], 'agm_member_fk')
                ->references(['organization_id', 'user_id'])->on('organization_user')->cascadeOnDelete();
        });

        Schema::create('group_access_grants', function (Blueprint $table): void {
            $table->id();
            $table->unsignedBigInteger('organization_id');
            $table->unsignedBigInteger('access_group_id');
            $table->string('subject_type', 16);
            $table->unsignedBigInteger('subject_id');
            $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
            $table->timestamps();
            $table->foreign(['organization_id', 'access_group_id'], 'gag_group_fk')
                ->references(['organization_id', 'id'])->on('access_groups')->cascadeOnDelete();
            $table->unique(['subject_type', 'subject_id', 'access_group_id'], 'gag_subject_group_unique');
            $table->index(['organization_id', 'subject_type', 'subject_id'], 'gag_subject_idx');
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('group_access_grants');
        Schema::dropIfExists('access_group_members');
        Schema::dropIfExists('access_groups');
    }
};
