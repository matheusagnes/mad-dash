<?php

namespace App\Services\DatabaseManager\Transport;

use App\Models\DataSource;
use App\Services\DatabaseManager\ClientDbIntrospector;
use PDO;

/**
 * SSH mode: opens an `ssh -L` tunnel (local port-forward) to the client's
 * database host and connects PDO to 127.0.0.1:local-port. For databases
 * behind a firewall, reachable only through an SSH bastion.
 *
 * The tunnel itself lives in {@see SshTunnel} — it forwards raw TCP and is
 * shared with ClickHouseHttpTransport, which needs the same hop for a protocol
 * PDO cannot speak. This class is only the PDO half.
 */
class SshTunnelTransport extends PdoTransport
{
    private ?SshTunnel $tunnel = null;

    private int $localPort = 0;

    public function __construct(
        private readonly string $driver,
        private readonly string $dbHost,
        private readonly int $dbPort,
        private readonly ?string $database,
        private readonly ?string $username,
        private readonly ?string $password,
        private readonly string $sshHost,
        private readonly int $sshPort,
        private readonly string $sshUser,
        private readonly ?string $sshPassword,
        private readonly ?string $sshPrivateKey,
        private readonly bool $useKey,
        bool $readOnly = false,
        ClientDbIntrospector $introspector = new ClientDbIntrospector,
        /** @var array<string, mixed> engine-specific extras (sqlsrv TLS flags) */
        private readonly array $options = [],
    ) {
        parent::__construct($readOnly, $introspector);
    }

    public static function fromDataSource(DataSource $dataSource): self
    {
        return new self(
            driver: $dataSource->pdoDriver(),
            dbHost: (string) $dataSource->host,
            dbPort: (int) ($dataSource->port ?: self::defaultDbPort($dataSource->pdoDriver())),
            database: $dataSource->database,
            username: $dataSource->username,
            password: $dataSource->password,
            sshHost: (string) $dataSource->ssh_host,
            sshPort: (int) ($dataSource->ssh_port ?: 22),
            sshUser: (string) $dataSource->ssh_user,
            sshPassword: $dataSource->ssh_password,
            sshPrivateKey: $dataSource->ssh_private_key,
            useKey: (bool) $dataSource->ssh_use_key,
            readOnly: (bool) $dataSource->read_only,
            options: is_array($dataSource->options) ? $dataSource->options : [],
        );
    }

    /**
     * Port to forward to when the data source leaves it blank. The tunnel is
     * engine-agnostic — only the far end's default listener differs.
     */
    private static function defaultDbPort(string $driver): int
    {
        return match ($driver) {
            'pgsql' => 5432,
            'sqlsrv' => SqlSrvDsn::DEFAULT_PORT,
            default => 3306,
        };
    }

    /** Is the ssh binary available on this host (and sshpass when password-based)? */
    public static function sshAvailable(): bool
    {
        return SshTunnel::available();
    }

    protected function connect(): PDO
    {
        $this->tunnel = new SshTunnel(
            targetHost: $this->dbHost,
            targetPort: $this->dbPort,
            sshHost: $this->sshHost,
            sshPort: $this->sshPort,
            sshUser: $this->sshUser,
            sshPassword: $this->sshPassword,
            sshPrivateKey: $this->sshPrivateKey,
            useKey: $this->useKey,
        );
        $this->localPort = $this->tunnel->open();

        return new PDO($this->dsn(), $this->username, $this->password, $this->pdoOptions($this->driver));
    }

    public function close(): void
    {
        parent::close();
        $this->tunnel?->close();
        $this->tunnel = null;
    }

    /**
     * Builds the ssh argv. Kept as the public entry point callers and tests
     * already know; the implementation lives in {@see SshTunnel::buildArgs()}.
     *
     * @return string[]
     */
    public static function buildSshArgs(int $localPort, string $dbHost, int $dbPort, string $sshHost, int $sshPort, string $sshUser, ?string $keyFile, bool $withSshpass): array
    {
        return SshTunnel::buildArgs($localPort, $dbHost, $dbPort, $sshHost, $sshPort, $sshUser, $keyFile, $withSshpass);
    }

    private function dsn(): string
    {
        return match ($this->driver) {
            'pgsql' => sprintf('pgsql:host=127.0.0.1;port=%d;dbname=%s', $this->localPort, $this->database),
            // The tunnel terminates locally, so the server certificate is
            // validated against 127.0.0.1 and will not match the real host
            // name — tunnelled sqlsrv sources normally set
            // options.trust_server_certificate (the SSH hop is the transport
            // security here).
            'sqlsrv' => SqlSrvDsn::build('127.0.0.1', $this->localPort, (string) $this->database, $this->options),
            default => sprintf('mysql:host=127.0.0.1;port=%d;dbname=%s;charset=utf8mb4', $this->localPort, $this->database),
        };
    }
}
