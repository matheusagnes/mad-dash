<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Models\User;
use App\Services\Uploads\UploadStore;
use App\Support\ErrorCodes;
use App\Support\Json;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;

/** Administrative review of connection settings, separate from resource grants. */
class RowConnectionPolicy
{
    private const SETTINGS = ['engine', 'mode', 'host', 'port', 'database', 'username',
        'ssh_host', 'ssh_port', 'ssh_user', 'ssh_use_key', 'read_only', 'options'];

    private const SECRETS = ['password', 'credentials', 'ssh_password', 'ssh_private_key'];

    public function governed(int $organizationId): bool
    {
        // Trashing one protected connection must not silently remove review
        // requirements from its existing aliases in the same organization.
        return DB::table('organizations')->where('id', $organizationId)
            ->where(fn ($q) => $q->where('row_security_enforced', true)->orWhereExists(
                fn ($sources) => $sources->selectRaw('1')->from('data_sources')
                    ->whereColumn('data_sources.organization_id', 'organizations.id')->where('row_security_enabled', true)
            ))->exists();
    }

    /** Hash settings and stored ciphertext, never decrypt or serialize secrets. */
    public function fingerprint(DataSource $source): string
    {
        $settings = [];
        foreach (self::SETTINGS as $key) {
            $settings[$key] = $source->getAttribute($key);
        }
        $raw = $source->getAttributes();
        foreach (self::SECRETS as $key) {
            $settings[$key] = $raw[$key] ?? null;
        }

        return hash('sha256', Json::canonical($settings));
    }

    public function reviewed(DataSource $source): bool
    {
        $review = $source->getAttribute('row_security_connection_hash');

        return is_string($review) && hash_equals($review, $this->fingerprint($source));
    }

    /** Current authenticated/explicit service principal; audit ids do not count. */
    public function principal(?User $explicit = null): User
    {
        $authenticated = Auth::user();
        if ($authenticated !== null && $explicit !== null && $authenticated->id !== $explicit->id) {
            $this->deny('row_scope_principal');
        }
        $user = $explicit ?? $authenticated;
        if (! $user instanceof User) {
            $this->deny('row_scope_principal');
        }

        return $user;
    }

    public function role(User $user, int $organizationId): ?string
    {
        return DB::table('organization_user')->join('users', 'users.id', '=', 'organization_user.user_id')
            ->where('organization_user.organization_id', $organizationId)
            ->where('organization_user.user_id', $user->id)
            ->whereNull('organization_user.deactivated_at')->whereNull('users.deactivated_at')
            ->value('organization_user.role');
    }

    public function assertManagement(?User $actor = null, ?DataSource $source = null): void
    {
        $organizationId = app(TenantContext::class)->organizationId();
        $sourceOrganization = $source?->organization_id ?? $organizationId;
        if ($sourceOrganization === null || ! $this->governed((int) $sourceOrganization)) {
            return;
        }
        if ($organizationId === null || (int) $sourceOrganization !== $organizationId) {
            $this->deny('row_scope_organization');
        }
        if (! in_array($this->role($this->principal($actor), $organizationId), ['owner', 'admin'], true)) {
            $this->deny('row_scope_connection_administration');
        }
    }

    public function managedStore(DataSource $source): bool
    {
        $organization = app(TenantContext::class)->organization();
        if ($organization === null || $source->engine !== 'sqlite') {
            return false;
        }
        $path = (new UploadStore($organization))->path();
        $database = (string) $source->database;
        $resolved = realpath($database);
        // A configuration change may move the current upload root while old
        // managed files and reviewed aliases remain. Their organization-owned
        // filename keeps the boundary in force independently of that root.
        $suffix = DIRECTORY_SEPARATOR.'uploads'.DIRECTORY_SEPARATOR.'org_'.strtolower($organization->ulid).'.sqlite';

        return $database === $path || str_ends_with($database, $suffix)
            || ($resolved !== false && ($resolved === realpath($path) || str_ends_with($resolved, $suffix)));
    }

    /** Mask global estimates in a page with one governance/role check, not per table. */
    public function maskedEstimateSources(array $sources, ?User $user): array
    {
        $organizationId = app(TenantContext::class)->organizationId();
        if ($organizationId === null || $sources === [] || ! $this->governed($organizationId)) {
            return [];
        }
        if (in_array($this->role($this->principal($user), $organizationId), ['owner', 'admin'], true)) {
            return [];
        }
        $masked = [];
        foreach ($sources as $source) {
            if ($source->row_security_enabled || ! $this->reviewed($source) || $this->managedStore($source)) {
                $masked[] = (int) $source->id;
            }
        }

        return $masked;
    }

    private function deny(string $reason): never
    {
        throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'Connection changes require an administrator while row security is in use.',
            403, ['reason' => $reason]);
    }
}
