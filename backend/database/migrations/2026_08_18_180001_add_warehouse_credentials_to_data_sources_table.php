<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * `data_sources.credentials` — the cloud-warehouse credential.
 *
 * The five original engines authenticate with a username + password, and the
 * SSH tunnel adds a key; the two cloud warehouses authenticate with a KEY FILE
 * that is neither:
 *
 *   bigquery   the service-account JSON (a document: type, client_email,
 *              private_key, project_id, …)
 *   snowflake  the RSA private key PEM registered on the user
 *
 * They get their own column instead of overloading `password` for three
 * reasons: a Snowflake key may itself be encrypted, in which case `password`
 * holds its PASSPHRASE and both are needed at once; the frontend has to know
 * whether a credential is stored (`hasCredentials`) separately from whether a
 * password is; and a text blob in a column named `password` is exactly the
 * kind of overload that gets logged by accident one day.
 *
 * Like every other secret it is TEXT (Laravel `encrypted` cast → ciphertext at
 * rest), lives in the model's `$hidden`, and is never serialized — the API
 * exposes only the `hasCredentials` boolean.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('data_sources') && ! Schema::hasColumn('data_sources', 'credentials')) {
            Schema::table('data_sources', function (Blueprint $table): void {
                $table->text('credentials')->nullable()->after('password');
            });
        }
    }

    public function down(): void
    {
        if (Schema::hasTable('data_sources') && Schema::hasColumn('data_sources', 'credentials')) {
            Schema::table('data_sources', function (Blueprint $table): void {
                $table->dropColumn('credentials');
            });
        }
    }
};
