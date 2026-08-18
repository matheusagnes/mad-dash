<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\SsoConnection;
use App\Services\Auth\Saml\SamlMetadata;
use App\Services\Auth\SamlService;
use App\Services\Observability\ExceptionSummary;
use App\Support\ErrorCodes;
use Illuminate\Http\RedirectResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * SAML 2.0 service provider endpoints. All three are public by necessity —
 * they ARE the authentication, and two of them are entered by a browser that
 * has no session yet.
 *
 *   GET  /auth/saml/{connection}/metadata   the XML an IdP admin uploads
 *   GET  /auth/saml/{connection}/login      SP-initiated: off to the IdP
 *   POST /auth/saml/{connection}/acs        the assertion comes back here
 *
 * THE HAND-OFF is identical to OIDC's, deliberately: the ACS issues a Sanctum
 * token server-side and bounces the browser to
 * `{MD_STUDIO_URL}/sso/callback#token=…`. The FRAGMENT never reaches a
 * server, an access log, a proxy log or a `Referer` header, and the studio
 * already knows how to read it and scrub the address bar — so the SPA needed
 * no changes at all to gain SAML.
 *
 * FAILURES take the same road: `#error=sso.failed`, one code for every
 * rejection. The real reason is logged server-side (and shown to an admin in
 * the settings "test connection" panel), never handed to the browser: telling
 * an attacker whether it was the signature, the audience or the clock that
 * refused their assertion is how a validator gets picked apart.
 */
class SamlController extends ApiController
{
    public function __construct(private readonly SamlService $saml) {}

    /** The SP metadata document — public, and the same for everyone. */
    public function metadata(string $connection): Response
    {
        $sso = SsoConnection::findByUlid($connection);

        if ($sso === null) {
            return new Response('Not found', 404, ['Content-Type' => 'text/plain']);
        }

        return new Response(SamlMetadata::forServiceProvider($sso), 200, [
            'Content-Type' => 'application/samlmetadata+xml',
            'Content-Disposition' => 'inline; filename="mad-dash-sp-metadata.xml"',
        ]);
    }

    /** SP-initiated login. Redirect binding answers 302; POST binding answers a form. */
    public function login(string $connection): RedirectResponse|Response
    {
        $sso = SsoConnection::findByUlid($connection);

        if ($sso === null || ! $sso->isUsable()) {
            return $this->bounce('error='.ErrorCodes::SSO_DISABLED);
        }

        try {
            $start = $this->saml->startLogin($sso);
        } catch (Throwable $e) {
            $this->logFailure('login', $sso, $e);

            return $this->bounce('error='.ErrorCodes::SSO_FAILED);
        }

        if ($start['binding'] === 'post') {
            return new Response($start['html'], 200, [
                'Content-Type' => 'text/html; charset=UTF-8',
                // The page exists for one submit and must never be cached or
                // framed — it carries a live AuthnRequest.
                'Cache-Control' => 'no-store',
                'X-Frame-Options' => 'DENY',
            ]);
        }

        return redirect()->away((string) $start['url']);
    }

    /**
     * Assertion Consumer Service. The IdP POSTs here, cross-site, with no
     * session — which is exactly why the whole security model lives in
     * SamlResponseValidator rather than in anything about this request.
     */
    public function acs(Request $request, string $connection): RedirectResponse
    {
        $sso = SsoConnection::findByUlid($connection);

        if ($sso === null || ! $sso->isUsable()) {
            return $this->bounce('error='.ErrorCodes::SSO_DISABLED);
        }

        $encoded = $request->input('SAMLResponse');

        if (! is_string($encoded) || $encoded === '') {
            return $this->bounce('error='.ErrorCodes::SSO_FAILED);
        }

        $relayState = $request->input('RelayState');

        try {
            $assertion = $this->saml->consume($sso, $encoded, is_string($relayState) ? $relayState : null);
            $user = $this->saml->signIn($sso, $assertion);
            $token = $user->createToken('studio')->plainTextToken;
        } catch (Throwable $e) {
            $this->logFailure('acs', $sso, $e);

            return $this->bounce('error='.ErrorCodes::SSO_FAILED);
        }

        return $this->bounce('token='.rawurlencode($token));
    }

    // ---- internals ---------------------------------------------------------

    private function bounce(string $fragment): RedirectResponse
    {
        return redirect()->away($this->saml->studioUrl().'/sso/callback#'.$fragment);
    }

    /**
     * The rejection reason lives HERE and only here. `getMessage()` on these
     * exceptions is written for this log line — it names the check that
     * failed and never echoes assertion content, so it is safe to keep while
     * the browser learns nothing.
     */
    private function logFailure(string $stage, SsoConnection $connection, Throwable $e): void
    {
        Log::info('saml: handshake rejected', ExceptionSummary::context($e) + [
            'stage' => $stage,
            'connection' => $connection->ulid,
            'reason' => $e->getMessage(),
        ]);
    }
}
