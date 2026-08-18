<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * SAML 2.0 service-provider configuration, one row per organization.
 *
 * WHY PER-ORGANIZATION and not env like OIDC — a SAML federation is a
 * negotiated pair of metadata documents. The IdP registers OUR entity id and
 * ACS URL, and both have to differ per tenant so one broken certificate does
 * not take every workspace down with it. The row's ULID is what makes the ACS
 * URL tenant-specific (`/api/v1/auth/saml/{ulid}/acs`), which is also how an
 * IdP-initiated POST — a request that carries no session and no header —
 * finds the connection it belongs to.
 *
 * The signing certificates are a LIST, not a column: an IdP rotates by
 * publishing the new certificate alongside the old one, and a validator that
 * only knows one of them turns every rotation into an outage.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('sso_connections')) {
            return;
        }

        Schema::create('sso_connections', function (Blueprint $table): void {
            $table->id();
            // One connection per organization: the ACS URL has to resolve to
            // exactly one configuration, deterministically.
            $table->foreignId('organization_id')->unique()->constrained()->cascadeOnDelete();
            $table->char('ulid', 26)->unique();
            // Disabled connections are still editable — an admin configures
            // the whole thing, tests it, and only then turns it on.
            $table->boolean('enabled')->default(false);

            // ---- identity provider -------------------------------------
            $table->string('idp_entity_id')->nullable();
            $table->text('idp_sso_url')->nullable();
            $table->text('idp_slo_url')->nullable();
            // Base64 DER bodies (PEM without the armour), newest first.
            $table->json('idp_certificates')->nullable();
            $table->string('nameid_format', 160)->default('urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress');

            // ---- service provider (us) ---------------------------------
            // Only needed when the IdP encrypts assertions or demands signed
            // AuthnRequests. Both are optional; the key is encrypted at rest.
            $table->text('sp_certificate')->nullable();
            $table->text('sp_private_key')->nullable();

            // ---- protocol policy ---------------------------------------
            // Which binding the AuthnRequest leaves on: redirect | post.
            $table->string('request_binding', 16)->default('redirect');
            $table->boolean('want_assertions_signed')->default(true);
            $table->boolean('want_response_signed')->default(false);
            $table->boolean('sign_authn_requests')->default(false);
            // IdP-initiated login skips InResponseTo, so it also skips the
            // strongest binding between a login and the browser that asked
            // for it. Opt-in, never the default.
            $table->boolean('allow_idp_initiated')->default(false);
            // Clock skew allowance in seconds; clamped by the service.
            $table->unsignedSmallInteger('clock_skew_s')->default(60);

            // ---- provisioning -------------------------------------------
            // Just-in-time: create the account on first successful assertion.
            // Off means SAML only authenticates users SCIM already created.
            $table->boolean('jit_provisioning')->default(true);
            // {email, name, groups} → SAML attribute names.
            $table->json('attribute_map')->nullable();
            // {group name → role}. Shared with SCIM: the same directory group
            // has to mean the same role however the user arrives.
            $table->json('group_role_map')->nullable();
            $table->string('default_role', 16)->default('viewer');

            $table->timestamp('last_login_at')->nullable();
            $table->timestamps();
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('sso_connections');
    }
};
