<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('data_sources', function (Blueprint $table): void {
            $table->boolean('row_security_enabled')->default(false);
            $table->unique(['organization_id', 'id'], 'ds_row_security_org_unique');
        });

        Schema::create('data_source_row_rules', function (Blueprint $table): void {
            $table->id();
            $table->unsignedBigInteger('organization_id');
            $table->unsignedBigInteger('data_source_id');
            $table->string('schema_name', 64)->default('');
            $table->string('table_name', 64);
            $table->string('mode', 16);
            $table->string('column_name', 64)->nullable();
            $table->timestamps();
            $table->unique(['data_source_id', 'schema_name', 'table_name'], 'dsrr_table_unique');
            $table->unique(['organization_id', 'id'], 'dsrr_org_unique');
            $table->foreign(['organization_id', 'data_source_id'], 'dsrr_source_fk')
                ->references(['organization_id', 'id'])->on('data_sources')->cascadeOnDelete();
        });

        Schema::create('data_source_row_grants', function (Blueprint $table): void {
            $table->id();
            $table->unsignedBigInteger('organization_id');
            $table->unsignedBigInteger('row_rule_id');
            $table->unsignedBigInteger('user_id')->nullable();
            $table->unsignedBigInteger('access_group_id')->nullable();
            $table->json('allowed_values');
            $table->timestamps();
            $table->unique(['row_rule_id', 'user_id'], 'dsrg_user_unique');
            $table->unique(['row_rule_id', 'access_group_id'], 'dsrg_group_unique');
            $table->foreign(['organization_id', 'row_rule_id'], 'dsrg_rule_fk')
                ->references(['organization_id', 'id'])->on('data_source_row_rules')->cascadeOnDelete();
            $table->foreign(['organization_id', 'user_id'], 'dsrg_member_fk')
                ->references(['organization_id', 'user_id'])->on('organization_user')->cascadeOnDelete();
            $table->foreign(['organization_id', 'access_group_id'], 'dsrg_group_fk')
                ->references(['organization_id', 'id'])->on('access_groups')->cascadeOnDelete();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('data_source_row_grants');
        Schema::dropIfExists('data_source_row_rules');
        Schema::table('data_sources', function (Blueprint $table): void {
            $table->dropUnique('ds_row_security_org_unique');
            $table->dropColumn('row_security_enabled');
        });
    }
};
