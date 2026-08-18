<?php

namespace App\Services\DatabaseManager\Transport;

use App\Models\DataSource;
use App\Services\DatabaseManager\ClientDbIntrospector;
use PDO;

/**
 * DIRECT mode: opens a PDO straight to host:port of the client database
 * (reachable network). No tunnel, no proxy.
 */
class DirectPdoTransport extends PdoTransport
{
    public function __construct(
        private readonly string $driver,
        private readonly ?string $host,
        private readonly ?int $port,
        private readonly ?string $database,
        private readonly ?string $username,
        private readonly ?string $password,
        bool $readOnly = false,
        ClientDbIntrospector $introspector = new ClientDbIntrospector,
        /** @var array<string, mixed> engine-specific extras (sqlsrv TLS flags) */
        private readonly array $options = [],
    ) {
        parent::__construct($readOnly, $introspector);
    }

    /** Builds from a saved data source (encrypted casts decrypt on read). */
    public static function fromDataSource(DataSource $dataSource): self
    {
        return new self(
            driver: $dataSource->pdoDriver(),
            host: $dataSource->host,
            port: $dataSource->port,
            database: $dataSource->database,
            username: $dataSource->username,
            password: $dataSource->password,
            readOnly: (bool) $dataSource->read_only,
            options: is_array($dataSource->options) ? $dataSource->options : [],
        );
    }

    protected function connect(): PDO
    {
        return new PDO($this->dsn(), $this->username, $this->password, $this->pdoOptions($this->driver));
    }

    private function dsn(): string
    {
        return match ($this->driver) {
            'pgsql' => sprintf('pgsql:host=%s;port=%d;dbname=%s', $this->host, $this->port ?: 5432, $this->database),
            'sqlite' => 'sqlite:'.$this->database, // database = file path
            'sqlsrv' => SqlSrvDsn::build((string) $this->host, $this->port, (string) $this->database, $this->options),
            default => sprintf('mysql:host=%s;port=%d;dbname=%s;charset=utf8mb4', $this->host, $this->port ?: 3306, $this->database),
        };
    }
}
