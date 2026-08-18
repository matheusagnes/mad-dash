<?php

namespace App\Services\DatabaseManager\Transport;

use RuntimeException;

/**
 * An `ssh -L` local port-forward, as a resource with a lifetime.
 *
 * Extracted from {@see SshTunnelTransport} because the tunnel is PROTOCOL
 * AGNOSTIC — it forwards TCP, so it carries ClickHouse's HTTP just as happily
 * as it carries the MySQL/Postgres/TDS wire protocols. Both transports open
 * one and then talk to 127.0.0.1:{@see localPort()}.
 *
 * Security (unchanged from the original transport):
 *  - private key → chmod-600 temp file, removed in close();
 *  - password → `sshpass -e` (SSHPASS env var), NEVER in argv (would leak in `ps`);
 *  - StrictHostKeyChecking=accept-new (TOFU): accepts a new host, rejects a
 *    changed key (MITM defense on reconnect);
 *  - ExitOnForwardFailure + ConnectTimeout to fail fast and clearly;
 *  - ephemeral: torn down in close() after every execution.
 */
final class SshTunnel
{
    /** @var resource|null */
    private $proc = null;

    private ?string $keyFile = null;

    private int $localPort = 0;

    public function __construct(
        private readonly string $targetHost,
        private readonly int $targetPort,
        private readonly string $sshHost,
        private readonly int $sshPort,
        private readonly string $sshUser,
        private readonly ?string $sshPassword,
        private readonly ?string $sshPrivateKey,
        private readonly bool $useKey,
    ) {}

    /** Is the ssh binary available on this host? */
    public static function available(): bool
    {
        return trim((string) @shell_exec('command -v ssh 2>/dev/null')) !== '';
    }

    /** The local port the forward listens on; 0 until open() succeeded. */
    public function localPort(): int
    {
        return $this->localPort;
    }

    /**
     * Start the forward and block until the local port accepts connections.
     *
     * @return int the local port
     */
    public function open(): int
    {
        if (! self::available()) {
            throw new RuntimeException('SSH tunnel unavailable: `ssh` binary not found on the mad-dash host.');
        }

        $this->localPort = $this->pickFreePort();

        $env = null;
        if ($this->useKey && $this->sshPrivateKey) {
            $this->keyFile = $this->writeKeyFile($this->sshPrivateKey);
        } elseif ($this->sshPassword) {
            if (trim((string) @shell_exec('command -v sshpass 2>/dev/null')) === '') {
                throw new RuntimeException('Password-based SSH requires `sshpass` on the mad-dash host — or use a key.');
            }
            $env = ['SSHPASS' => $this->sshPassword];
        }

        $args = self::buildArgs(
            $this->localPort, $this->targetHost, $this->targetPort,
            $this->sshHost, $this->sshPort, $this->sshUser, $this->keyFile, $env !== null,
        );

        $descriptors = [0 => ['pipe', 'r'], 1 => ['pipe', 'w'], 2 => ['pipe', 'w']];
        $this->proc = proc_open($args, $descriptors, $pipes, null, $env);
        if (! is_resource($this->proc)) {
            $this->close();
            throw new RuntimeException('Failed to start the SSH tunnel.');
        }
        // Never block reading stderr; only drained on readiness failure.
        stream_set_blocking($pipes[2], false);

        $readyTimeout = (float) config('mad-dash.timeouts.ssh_ready_s', 10);
        if (! $this->waitForPort($this->localPort, $readyTimeout)) {
            $err = trim((string) stream_get_contents($pipes[2]));
            $this->close();
            throw new RuntimeException('SSH tunnel did not establish'.($err !== '' ? ": {$err}" : ' (timeout).'));
        }

        return $this->localPort;
    }

    public function close(): void
    {
        if (is_resource($this->proc)) {
            @proc_terminate($this->proc);
            @proc_close($this->proc);
        }
        $this->proc = null;
        if ($this->keyFile && is_file($this->keyFile)) {
            @unlink($this->keyFile);
        }
        $this->keyFile = null;
    }

    /**
     * Builds the ssh argv (no shell — proc_open with an array, no injection).
     * `accept-new` = TOFU. When $withSshpass, prefixes `sshpass -e` (reads SSHPASS).
     *
     * @return string[]
     */
    public static function buildArgs(int $localPort, string $targetHost, int $targetPort, string $sshHost, int $sshPort, string $sshUser, ?string $keyFile, bool $withSshpass): array
    {
        $ssh = [
            'ssh', '-N',
            '-o', 'StrictHostKeyChecking=accept-new',
            '-o', 'ExitOnForwardFailure=yes',
            '-o', 'ConnectTimeout=10',
            '-o', 'BatchMode='.($withSshpass ? 'no' : 'yes'),
            '-L', "{$localPort}:{$targetHost}:{$targetPort}",
            '-p', (string) $sshPort,
        ];
        if ($keyFile) {
            $ssh[] = '-i';
            $ssh[] = $keyFile;
        }
        $ssh[] = "{$sshUser}@{$sshHost}";

        return $withSshpass ? array_merge(['sshpass', '-e'], $ssh) : $ssh;
    }

    private function pickFreePort(): int
    {
        $sock = @stream_socket_server('tcp://127.0.0.1:0', $errno, $errstr);
        if (! $sock) {
            throw new RuntimeException('Could not allocate a local port for the tunnel.');
        }
        $name = stream_socket_get_name($sock, false);
        fclose($sock);
        $port = (int) substr((string) $name, (int) strrpos((string) $name, ':') + 1);
        if ($port <= 0) {
            throw new RuntimeException('Invalid local port for the tunnel.');
        }

        return $port;
    }

    private function waitForPort(int $port, float $timeoutSec): bool
    {
        $deadline = microtime(true) + $timeoutSec;
        while (microtime(true) < $deadline) {
            // Tunnel died? Abort early.
            if (is_resource($this->proc)) {
                $st = proc_get_status($this->proc);
                if (! ($st['running'] ?? false)) {
                    return false;
                }
            }
            $c = @fsockopen('127.0.0.1', $port, $e1, $e2, 0.4);
            if ($c) {
                fclose($c);

                return true;
            }
            usleep(150000);
        }

        return false;
    }

    private function writeKeyFile(string $key): string
    {
        $file = tempnam(sys_get_temp_dir(), 'mdssh');
        if ($file === false) {
            throw new RuntimeException('Failed to write the temporary SSH key.');
        }
        file_put_contents($file, rtrim($key)."\n");
        @chmod($file, 0600);

        return $file;
    }
}
