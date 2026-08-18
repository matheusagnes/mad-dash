<?php

namespace Tests\Feature;

use App\Models\Organization;
use App\Models\OrganizationInvitation;
use App\Models\User;
use Firebase\JWT\JWT;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use OpenSSLAsymmetricKey;
use Tests\TestCase;

/**
 * OIDC single sign-on against a FAKED identity provider.
 *
 * The point of these tests is that nothing about the crypto is stubbed: a
 * real RSA keypair is generated once for the class, the id_token is really
 * signed with it, and the JWKS the service fetches really is that key in JWK
 * form. Only the network is faked (discovery, JWKS, token endpoint), so the
 * rejection cases — wrong signature, wrong nonce, wrong algorithm, replayed
 * state — exercise the verifier itself rather than a mock of it.
 */
class SsoTest extends TestCase
{
    use RefreshDatabase;

    private const ISSUER = 'https://idp.example.test';

    private const CLIENT_ID = 'mad-dash-test';

    private const STUDIO = 'https://studio.example.test';

    private const KID = 'test-signing-key';

    private static ?OpenSSLAsymmetricKey $key = null;

    private static ?OpenSSLAsymmetricKey $otherKey = null;

    private bool $idpFaked = false;

    private ?string $idToken = null;

    private int $tokenStatus = 200;

    protected function setUp(): void
    {
        parent::setUp();

        config([
            'mad-dash.sso.issuer' => self::ISSUER,
            'mad-dash.sso.client_id' => self::CLIENT_ID,
            'mad-dash.sso.client_secret' => 'super-secret',
            'mad-dash.sso.button_label' => 'Acme ID',
            'mad-dash.notifications.studio_url' => self::STUDIO,
            'app.url' => 'https://api.example.test',
        ]);
    }

    // ---- discovery endpoint ------------------------------------------------

    public function test_sso_config_reports_disabled_when_unconfigured(): void
    {
        config([
            'mad-dash.sso.issuer' => null,
            'mad-dash.sso.client_id' => null,
            'mad-dash.sso.client_secret' => null,
            'mad-dash.sso.button_label' => null,
        ]);

        $this->getJson('/api/v1/auth/sso-config')
            ->assertOk()
            ->assertJsonPath('data.enabled', false)
            ->assertJsonPath('data.label', 'SSO');
    }

    public function test_sso_config_reports_enabled_with_the_configured_label(): void
    {
        $this->getJson('/api/v1/auth/sso-config')
            ->assertOk()
            ->assertJsonPath('data.enabled', true)
            ->assertJsonPath('data.label', 'Acme ID');
    }

    public function test_a_partial_configuration_never_counts_as_enabled(): void
    {
        config(['mad-dash.sso.client_secret' => null]);

        $this->getJson('/api/v1/auth/sso-config')->assertJsonPath('data.enabled', false);
    }

    // ---- redirect ----------------------------------------------------------

    public function test_redirect_is_a_404_when_sso_is_off(): void
    {
        config(['mad-dash.sso.issuer' => null]);

        $this->getJson('/api/v1/auth/oidc/redirect')
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'sso.disabled');
    }

    public function test_redirect_builds_an_authorization_url_with_state_and_nonce(): void
    {
        $this->fakeIdp();

        $response = $this->get('/api/v1/auth/oidc/redirect');
        $response->assertStatus(302);

        $params = $this->queryOf($response->headers->get('Location'));

        $this->assertStringStartsWith(self::ISSUER.'/authorize', (string) $response->headers->get('Location'));
        $this->assertSame('code', $params['response_type']);
        $this->assertSame(self::CLIENT_ID, $params['client_id']);
        $this->assertSame('openid email profile', $params['scope']);
        $this->assertSame('https://api.example.test/api/v1/auth/oidc/callback', $params['redirect_uri']);
        $this->assertNotEmpty($params['state']);
        $this->assertNotEmpty($params['nonce']);
        $this->assertNotSame($params['state'], $params['nonce']);
    }

    // ---- callback: happy paths ---------------------------------------------

    public function test_a_first_time_user_gets_an_account_and_their_own_workspace(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken(['nonce' => $nonce, 'email' => 'new@example.test', 'name' => 'Nova Silva']));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $token = $this->tokenFromRedirect($response->headers->get('Location'));
        $this->assertNotSame('', $token);

        $user = User::where('email', 'new@example.test')->firstOrFail();
        $this->assertSame('Nova Silva', $user->name);
        $this->assertNotNull($user->current_organization_id);
        $this->assertSame("Nova Silva's workspace", $user->organizations->first()->name);
        $this->assertSame('owner', $user->roleIn($user->organizations->first()));

        // The token in the fragment is a working session.
        $this->withHeader('Authorization', 'Bearer '.$token)
            ->getJson('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.user.email', 'new@example.test');
    }

    public function test_a_portuguese_locale_claim_names_the_workspace_in_portuguese(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken([
            'nonce' => $nonce, 'email' => 'br@example.test', 'name' => 'Ana', 'locale' => 'pt-BR',
        ]));

        $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $user = User::where('email', 'br@example.test')->firstOrFail();
        $this->assertSame('pt-BR', $user->locale);
        $this->assertSame('Espaço de Ana', $user->organizations->first()->name);
    }

    public function test_a_known_address_signs_in_without_creating_anything(): void
    {
        $organization = Organization::create(['name' => 'Acme', 'slug' => 'acme-sso']);
        $user = User::factory()->create([
            'email' => 'known@example.test',
            'name' => 'Original Name',
            'current_organization_id' => $organization->id,
        ]);
        $organization->users()->attach($user->id, ['role' => 'admin', 'joined_at' => now()]);

        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken([
            'nonce' => $nonce, 'email' => 'known@example.test', 'name' => 'Renamed At The IdP',
        ]));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertNotSame('', $this->tokenFromRedirect($response->headers->get('Location')));
        $this->assertSame(1, User::count());
        $this->assertSame(1, Organization::count());
        // SSO authenticates; it does not overwrite the local profile.
        $this->assertSame('Original Name', $user->fresh()->name);
    }

    public function test_a_first_time_user_with_a_pending_invitation_joins_that_organization(): void
    {
        $organization = Organization::create(['name' => 'Invited Corp', 'slug' => 'invited-corp']);
        OrganizationInvitation::create([
            'organization_id' => $organization->id,
            'email' => 'joiner@example.test',
            'role' => 'editor',
            'token' => OrganizationInvitation::newToken(),
            'expires_at' => now()->addDays(7),
        ]);

        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken(['nonce' => $nonce, 'email' => 'joiner@example.test', 'name' => 'Joiner']));

        $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $user = User::where('email', 'joiner@example.test')->firstOrFail();

        // Joined the inviting organization with the invited role — and did NOT
        // get a workspace of their own.
        $this->assertSame(1, Organization::count());
        $this->assertSame('editor', $user->roleIn($organization));
        $this->assertSame($organization->id, $user->current_organization_id);
        $this->assertNotNull(
            OrganizationInvitation::withoutGlobalScope('organization')->firstOrFail()->accepted_at,
        );
    }

    // ---- callback: rejections ----------------------------------------------

    public function test_an_unknown_state_is_rejected(): void
    {
        $this->beginHandshake();
        $this->fakeIdp($this->idToken(['nonce' => 'whatever']));

        $response = $this->get('/api/v1/auth/oidc/callback?code=abc&state=not-a-real-state');

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
        $this->assertSame(0, User::count());
    }

    public function test_a_state_can_only_be_used_once(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken(['nonce' => $nonce, 'email' => 'replay@example.test']));

        $first = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");
        $this->assertNotSame('', $this->tokenFromRedirect($first->headers->get('Location')));

        $replay = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");
        $this->assertSame('sso.failed', $this->errorFromRedirect($replay->headers->get('Location')));

        $this->assertSame(1, User::count());
    }

    public function test_an_id_token_minted_for_another_session_is_rejected(): void
    {
        [$state] = $this->beginHandshake();
        // Valid signature, valid issuer/audience — wrong nonce.
        $this->fakeIdp($this->idToken(['nonce' => 'a-nonce-from-somewhere-else', 'email' => 'x@example.test']));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
        $this->assertSame(0, User::count());
    }

    public function test_an_id_token_signed_by_a_foreign_key_is_rejected(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken(['nonce' => $nonce, 'email' => 'x@example.test'], forged: true));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
        $this->assertSame(0, User::count());
    }

    public function test_an_unsigned_id_token_is_rejected_by_the_algorithm_allowlist(): void
    {
        [$state, $nonce] = $this->beginHandshake();

        $payload = $this->claims(['nonce' => $nonce, 'email' => 'x@example.test']);
        $none = $this->b64(json_encode(['alg' => 'none', 'typ' => 'JWT']))
            .'.'.$this->b64(json_encode($payload)).'.';

        $this->fakeIdp($none);

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
        $this->assertSame(0, User::count());
    }

    public function test_an_id_token_for_a_different_client_is_rejected(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken([
            'nonce' => $nonce, 'email' => 'x@example.test', 'aud' => 'some-other-client',
        ]));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
    }

    public function test_an_id_token_from_a_different_issuer_is_rejected(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken([
            'nonce' => $nonce, 'email' => 'x@example.test', 'iss' => 'https://evil.example.test',
        ]));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
    }

    public function test_an_id_token_without_an_email_claim_is_rejected(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken(['nonce' => $nonce, 'email' => null]));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
        $this->assertSame(0, User::count());
    }

    public function test_an_unverified_email_claim_is_rejected(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken([
            'nonce' => $nonce, 'email' => 'unverified@example.test', 'email_verified' => false,
        ]));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
        $this->assertSame(0, User::count());
    }

    public function test_an_expired_id_token_is_rejected(): void
    {
        [$state, $nonce] = $this->beginHandshake();
        $this->fakeIdp($this->idToken([
            'nonce' => $nonce, 'email' => 'x@example.test',
            'iat' => now()->subHours(2)->timestamp, 'exp' => now()->subHour()->timestamp,
        ]));

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
    }

    public function test_a_refused_consent_comes_back_as_a_failed_handshake(): void
    {
        [$state] = $this->beginHandshake();

        $response = $this->get("/api/v1/auth/oidc/callback?error=access_denied&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
    }

    public function test_the_callback_bounces_with_sso_disabled_when_sso_is_off(): void
    {
        config(['mad-dash.sso.client_id' => null]);

        $response = $this->get('/api/v1/auth/oidc/callback?code=abc&state=xyz');

        $this->assertSame('sso.disabled', $this->errorFromRedirect($response->headers->get('Location')));
    }

    public function test_a_token_endpoint_failure_is_reported_as_a_failed_handshake(): void
    {
        [$state] = $this->beginHandshake();
        $this->fakeIdp(tokenStatus: 400);

        $response = $this->get("/api/v1/auth/oidc/callback?code=abc&state={$state}");

        $this->assertSame('sso.failed', $this->errorFromRedirect($response->headers->get('Location')));
    }

    // ---- fake identity provider --------------------------------------------

    /** Runs the redirect leg and returns the [state, nonce] the service minted. */
    private function beginHandshake(): array
    {
        $this->fakeIdp();

        $params = $this->queryOf($this->get('/api/v1/auth/oidc/redirect')->headers->get('Location'));

        return [$params['state'], $params['nonce']];
    }

    /**
     * Discovery + JWKS + token endpoint.
     *
     * One closure-based stub installed once, answering from mutable state:
     * the id_token can only be built AFTER the redirect leg has minted the
     * nonce, and Http::fake() ACCUMULATES stubs (first match wins), so
     * re-faking a URL later would silently keep serving the first stub.
     */
    private function fakeIdp(?string $idToken = null, ?int $tokenStatus = null): void
    {
        if ($idToken !== null) {
            $this->idToken = $idToken;
        }

        if ($tokenStatus !== null) {
            $this->tokenStatus = $tokenStatus;
        }

        if ($this->idpFaked) {
            return;
        }

        $this->idpFaked = true;

        Http::fake(fn (Request $request) => match (true) {
            str_contains($request->url(), '/.well-known/openid-configuration') => Http::response([
                'issuer' => self::ISSUER,
                'authorization_endpoint' => self::ISSUER.'/authorize',
                'token_endpoint' => self::ISSUER.'/token',
                'jwks_uri' => self::ISSUER.'/jwks',
            ]),
            str_contains($request->url(), '/jwks') => Http::response(['keys' => [$this->publicJwk()]]),
            str_contains($request->url(), '/token') => Http::response([
                'access_token' => 'opaque-access-token',
                'token_type' => 'Bearer',
                'id_token' => $this->idToken ?? 'not-a-token',
            ], $this->tokenStatus),
            default => Http::response([], 404),
        });
    }

    /** A REAL RS256 id_token. `forged` signs with a key the JWKS does not publish. */
    private function idToken(array $overrides = [], bool $forged = false): string
    {
        return JWT::encode(
            $this->claims($overrides),
            $forged ? self::otherKey() : self::key(),
            'RS256',
            self::KID,
        );
    }

    private function claims(array $overrides = []): array
    {
        $claims = [
            'iss' => self::ISSUER,
            'aud' => self::CLIENT_ID,
            'sub' => 'idp-subject-1',
            'iat' => now()->timestamp,
            'exp' => now()->addMinutes(5)->timestamp,
            'email' => 'someone@example.test',
            'email_verified' => true,
            ...$overrides,
        ];

        // `null` means "omit the claim entirely".
        return array_filter($claims, fn (mixed $value) => $value !== null);
    }

    private function publicJwk(): array
    {
        $details = openssl_pkey_get_details(self::key());

        return [
            'kty' => 'RSA',
            'kid' => self::KID,
            'use' => 'sig',
            'alg' => 'RS256',
            'n' => $this->b64($details['rsa']['n']),
            'e' => $this->b64($details['rsa']['e']),
        ];
    }

    private function b64(string $bytes): string
    {
        return rtrim(strtr(base64_encode($bytes), '+/', '-_'), '=');
    }

    /** Generated once per class — 2048-bit keygen is the slow part of this suite. */
    private static function key(): OpenSSLAsymmetricKey
    {
        return self::$key ??= openssl_pkey_new([
            'private_key_bits' => 2048,
            'private_key_type' => OPENSSL_KEYTYPE_RSA,
        ]);
    }

    private static function otherKey(): OpenSSLAsymmetricKey
    {
        return self::$otherKey ??= openssl_pkey_new([
            'private_key_bits' => 2048,
            'private_key_type' => OPENSSL_KEYTYPE_RSA,
        ]);
    }

    // ---- redirect helpers --------------------------------------------------

    private function queryOf(?string $url): array
    {
        parse_str((string) parse_url((string) $url, PHP_URL_QUERY), $params);

        return $params;
    }

    private function tokenFromRedirect(?string $location): string
    {
        $this->assertStringStartsWith(self::STUDIO.'/sso/callback#token=', (string) $location);

        return rawurldecode(explode('#token=', (string) $location, 2)[1] ?? '');
    }

    private function errorFromRedirect(?string $location): string
    {
        $this->assertStringStartsWith(self::STUDIO.'/sso/callback#error=', (string) $location);

        return rawurldecode(explode('#error=', (string) $location, 2)[1] ?? '');
    }
}
