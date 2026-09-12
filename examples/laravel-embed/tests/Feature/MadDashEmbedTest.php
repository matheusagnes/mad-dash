<?php

namespace Tests\Feature;

use App\Http\Controllers\MadDashEmbedSessionController;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Foundation\Auth\User as Authenticatable;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Route;
use Illuminate\Support\Facades\Schema;
use Tests\TestCase;

class MadDashEmbedTest extends TestCase
{
    use RefreshDatabase;

    protected function setUp(): void
    {
        parent::setUp();
        config(['mad-dash' => ['api_url' => 'https://analytics.example.test', 'api_token' => 'server-only-fixture',
            'dashboard' => '01J00000000000000000000001', 'parameter' => 'customer']]);
        foreach (['users', 'accounts'] as $table) {
            Schema::create('maddash_example_'.$table, function ($schema) use ($table) {
                $schema->id();
                if ($table === 'accounts') {
                    $schema->string('mad_dash_customer_id');
                }
            });
        }
        Schema::create('maddash_example_memberships', function ($schema) {
            $schema->unsignedBigInteger('user_id');
            $schema->unsignedBigInteger('account_id');
            $schema->boolean('analytics_enabled')->default(true);
        });
        Route::middleware(['web', 'auth'])->post('/example/analytics/session', MadDashEmbedSessionController::class);
        Http::preventStrayRequests();
    }

    private function principal(string $customer): array
    {
        $user = MadDashExampleUser::create();
        $account = MadDashExampleAccount::create(['mad_dash_customer_id' => $customer]);
        $user->reportingAccounts()->attach($account->id, ['analytics_enabled' => true]);

        return [$user, $account];
    }

    public function test_customer_scope_comes_from_current_membership_even_with_forged_browser_input(): void
    {
        Http::fake(fn ($request) => Http::response(['data' => ['token' => 'scoped-'.$request['params']['customer'], 'expiresIn' => 300, 'internal' => 'not for the browser']]));
        foreach (['customer-a', 'customer-b'] as $customer) {
            [$user, $account] = $this->principal($customer);
            $this->actingAs($user)->withSession(['active_account_id' => $account->id])
                ->postJson('/example/analytics/session', ['customer' => 'someone-else', 'dashboard' => 'forged', 'params' => ['customer' => 'forged'], 'allow' => ['customer'], 'latest' => true])
                ->assertOk()->assertExactJson(['token' => 'scoped-'.$customer, 'expiresIn' => 300])
                ->assertHeader('Cache-Control', 'no-store, private');
            Http::assertSent(fn ($request) => $request->url() === 'https://analytics.example.test/api/v1/dashboards/01J00000000000000000000001/embed-token'
                && $request->hasHeader('Authorization', 'Bearer server-only-fixture')
                && $request->data() === ['ttl' => 300, 'subject' => 'user:'.$user->id.':account:'.$account->id,
                    'params' => ['customer' => $customer], 'allow' => [], 'latest' => false]);
        }
        Http::assertSentCount(2);
    }

    public function test_foreign_missing_and_revoked_memberships_do_not_mint_tokens(): void
    {
        Http::fake();
        [$a, $accountA] = $this->principal('customer-a');
        [, $accountB] = $this->principal('customer-b');
        $this->actingAs($a)->withSession(['active_account_id' => $accountB->id])->postJson('/example/analytics/session')->assertForbidden();
        $this->withSession(['active_account_id' => null])->postJson('/example/analytics/session')->assertForbidden();
        DB::table('maddash_example_memberships')->where('user_id', $a->id)->update(['analytics_enabled' => false]);
        $this->withSession(['active_account_id' => $accountA->id])->postJson('/example/analytics/session')->assertForbidden();
        Http::assertNothingSent();
    }

    public function test_unauthenticated_requests_do_not_mint_tokens(): void
    {
        Http::fake();
        $this->postJson('/example/analytics/session')->assertUnauthorized();
        Http::assertNothingSent();
    }

    public function test_upstream_errors_redirects_and_bad_tokens_are_not_exposed_as_sessions(): void
    {
        [$user, $account] = $this->principal('customer-a');
        $this->actingAs($user)->withSession(['active_account_id' => $account->id]);
        foreach ([
            [302, ['secret' => 'upstream-debug']], [503, ['secret' => 'upstream-debug']],
            [200, ['data' => ['token' => '', 'expiresIn' => 300]]],
            [200, ['data' => ['token' => 'bad', 'expiresIn' => 301]]],
            [200, ['data' => ['token' => 'bad', 'expiresIn' => '300']]],
        ] as [$status, $body]) {
            Http::fake(fn () => Http::response($body, $status));
            $this->postJson('/example/analytics/session')->assertStatus(503)
                ->assertExactJson(['message' => 'Analytics is temporarily unavailable.']);
        }
    }

    public function test_connection_failures_and_invalid_server_configuration_return_a_generic_error(): void
    {
        [$user, $account] = $this->principal('customer-a');
        $this->actingAs($user)->withSession(['active_account_id' => $account->id]);
        Http::fake(fn () => throw new ConnectionException('private connection details'));
        $this->postJson('/example/analytics/session')->assertStatus(503)
            ->assertExactJson(['message' => 'Analytics is temporarily unavailable.']);
        Http::fake();
        config(['mad-dash.dashboard' => 'invalid']);
        $this->postJson('/example/analytics/session')->assertStatus(503)
            ->assertExactJson(['message' => 'Analytics is temporarily unavailable.']);
        Http::assertNothingSent();
    }
}

class MadDashExampleUser extends Authenticatable
{
    protected $table = 'maddash_example_users';

    protected $guarded = [];

    public $timestamps = false;

    public function reportingAccounts(): BelongsToMany
    {
        return $this->belongsToMany(MadDashExampleAccount::class, 'maddash_example_memberships', 'user_id', 'account_id')
            ->wherePivot('analytics_enabled', true);
    }
}

class MadDashExampleAccount extends Model
{
    protected $table = 'maddash_example_accounts';

    protected $guarded = [];

    public $timestamps = false;
}
