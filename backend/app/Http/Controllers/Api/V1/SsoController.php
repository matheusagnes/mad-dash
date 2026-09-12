<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Organization;
use App\Models\SsoConnection;
use App\Models\User;
use App\Services\Auth\InvitationAcceptor;
use App\Services\Auth\OidcService;
use App\Support\ErrorCodes;
use App\Support\OrganizationSlug;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\RedirectResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * Instance-level OIDC single sign-on.
 *
 * THE HAND-OFF — the studio is a SPA holding a Sanctum bearer token, but the
 * OIDC callback arrives as a browser navigation. So the callback issues the
 * token server-side and bounces the browser to
 * `{MD_STUDIO_URL}/sso/callback#token=…`. The FRAGMENT is deliberate: unlike
 * a query string it is never sent to a server, never lands in an access log,
 * a proxy log or a `Referer` header, and the SPA can read it and immediately
 * scrub it from the address bar.
 *
 * FAILURES take the same road: `#error=<code>` with one of the catalog's
 * codes, which the studio localizes exactly like any other API error. Nothing
 * here renders a JSON error to the browser — a raw envelope on a redirect
 * chain is a dead end for the user.
 */
class SsoController extends ApiController
{
    public function __construct(
        private readonly OidcService $oidc,
        private readonly InvitationAcceptor $acceptor,
    ) {}

    /**
     * Public: lets the login page decide which SSO buttons to render.
     *
     * `saml` lists the organizations with a usable SAML connection, each with
     * the URL that starts an SP-initiated login. It is a LIST because a SAML
     * federation is negotiated per organization (OIDC is instance-wide), and
     * an anonymous visitor has no way to tell us which workspace they belong
     * to before they authenticate.
     *
     * That does mean workspace NAMES are visible to anyone who can reach the
     * login page. `MD_SAML_SHOW_ON_LOGIN=false` suppresses the list for
     * installs where that matters; SAML then still works IdP-initiated, or
     * from a bookmarked login URL.
     */
    public function config(): JsonResponse
    {
        return $this->ok([
            'enabled' => $this->oidc->enabled(),
            'label' => $this->oidc->label(),
            'registrationEnabled' => (bool) config('mad-dash.auth.registration_enabled', true),
            'saml' => $this->samlConnections(),
        ]);
    }

    /** @return list<array{name: string, loginUrl: string}> */
    private function samlConnections(): array
    {
        if (! config('mad-dash.sso.saml.show_on_login', true)) {
            return [];
        }

        return SsoConnection::query()
            ->withoutGlobalScopes()
            ->where('enabled', true)
            ->with('organization')
            ->orderBy('id')
            ->get()
            ->filter(fn (SsoConnection $connection): bool => $connection->isUsable())
            ->map(fn (SsoConnection $connection): array => [
                'name' => (string) ($connection->organization?->name ?? 'SSO'),
                'loginUrl' => $connection->loginUrl(),
            ])
            ->values()
            ->all();
    }

    /** Starts the handshake. A browser navigation, so it answers with a 302. */
    public function redirect(): RedirectResponse
    {
        $this->assertEnabled();

        return redirect()->away($this->oidc->authorizationUrl());
    }

    public function callback(Request $request): RedirectResponse
    {
        if (! $this->oidc->enabled()) {
            return $this->bounceError(ErrorCodes::SSO_DISABLED);
        }

        // The IdP reports a refused/cancelled consent as ?error=… — treat it
        // like any other failed handshake rather than exchanging a null code.
        if ($request->query('error') !== null) {
            return $this->bounceError(ErrorCodes::SSO_FAILED);
        }

        try {
            $claims = $this->oidc->completeHandshake(
                $request->query('state'),
                $request->query('code'),
            );

            $email = $this->oidc->emailFrom($claims);
            $user = $this->resolveUser($email, $claims);
            $token = $user->createToken('studio')->plainTextToken;
        } catch (ApiException $exception) {
            return $this->bounceError($exception->errorCode);
        }

        return redirect()->away(
            $this->oidc->studioUrl().'/sso/callback#token='.rawurlencode($token),
        );
    }

    // ---- provisioning ------------------------------------------------------

    /**
     * Existing address → that account, untouched (SSO never rewrites a
     * profile: the local name/locale are the user's own settings).
     *
     * New address → a fresh account with NO password of its own. It joins a
     * pending invitation when one exists for the address — otherwise a user
     * invited by a colleague would land in an empty workspace of their own
     * and never see the dashboards they were invited to. With no invitation
     * they get their own organization, exactly like registration does.
     *
     * @param  array<string, mixed>  $claims
     */
    private function resolveUser(string $email, array $claims): User
    {
        $existing = User::query()->whereRaw('LOWER(email) = ?', [$email])->first();

        if ($existing instanceof User) {
            // Deprovisioned by the directory — a valid IdP login must not be
            // a way back in past an offboarding.
            if (! $existing->isActive()) {
                throw new ApiException(ErrorCodes::SSO_FAILED, 'Single sign-on could not be completed.', 401);
            }

            return $existing;
        }

        $name = $this->oidc->nameFrom($claims, $email);
        $locale = $this->oidc->localeFrom($claims);

        return DB::transaction(function () use ($email, $name, $locale): User {
            $user = User::create([
                'name' => $name,
                'email' => $email,
                // Login is federated; a random secret keeps the column
                // non-null while remaining unusable at /auth/login (nobody,
                // including this process, ever learns it).
                'password' => Str::random(64),
                'locale' => $locale,
            ]);

            $invitation = $this->acceptor->pendingFor($email);

            if ($invitation !== null) {
                $this->acceptor->accept($invitation, $user);

                return $user->fresh();
            }

            $organization = Organization::create([
                'name' => self::workspaceName($name, $locale),
                'slug' => OrganizationSlug::unique($name.'-workspace'),
            ]);

            $organization->users()->attach($user->id, ['role' => 'owner', 'joined_at' => now()]);
            $user->forceFill(['current_organization_id' => $organization->id])->save();

            return $user->fresh();
        });
    }

    /**
     * SSO has no "organization name" field to fill in — the IdP does not have
     * one — so the first workspace is auto-named after the person, in the
     * locale their claims suggest. It is editable in the settings afterwards.
     */
    public static function workspaceName(string $name, string $locale): string
    {
        return $locale === 'pt-BR' ? 'Espaço de '.$name : $name."'s workspace";
    }

    // ---- internals ---------------------------------------------------------

    private function assertEnabled(): void
    {
        if (! $this->oidc->enabled()) {
            throw new ApiException(
                ErrorCodes::SSO_DISABLED,
                'Single sign-on is not configured on this instance.',
                404,
            );
        }
    }

    private function bounceError(string $code): RedirectResponse
    {
        return redirect()->away(
            $this->oidc->studioUrl().'/sso/callback#error='.rawurlencode($code),
        );
    }
}
