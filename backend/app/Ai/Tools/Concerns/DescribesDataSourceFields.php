<?php

namespace App\Ai\Tools\Concerns;

use App\Exceptions\ApiException;
use App\Services\DataSources\DataSourceWriter;
use App\Support\ErrorCodes;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Illuminate\JsonSchema\Types\Type;
use Laravel\Ai\Tools\Request;

/**
 * The connection fields shared by create_data_source and update_data_source,
 * plus the argument → payload mapping. Validation is not duplicated here: the
 * enum-ish choices live in the schema and everything else is enforced by
 * DataSourceWriter's guards and the database.
 */
trait DescribesDataSourceFields
{
    /** @return array<string, Type> */
    protected function dataSourceFields(JsonSchema $schema, bool $creating): array
    {
        $name = $schema->string()->description('Display name of the connector.');
        $engine = $schema->string()->enum(DataSourceWriter::ENGINES)->description('Database engine.');
        $database = $schema->string()->description('Database name, or the file path for sqlite.');

        return [
            'name' => $creating ? $name->required() : $name,
            'engine' => $creating ? $engine->required() : $engine,
            'database' => $creating ? $database->required() : $database,
            'mode' => $schema->string()->enum(DataSourceWriter::MODES)
                ->description('direct (default) or ssh for a tunnelled connection.'),
            'host' => $schema->string()->description('Hostname or IP (unused for sqlite).'),
            'port' => $schema->integer()->description('Port (defaults to the engine default when omitted).'),
            'username' => $schema->string(),
            'password' => $schema->string()->description('Stored encrypted. Never echo it back to the user.'),
            'sshHost' => $schema->string()->description('SSH bastion host (mode=ssh).'),
            'sshPort' => $schema->integer(),
            'sshUser' => $schema->string(),
            'sshPassword' => $schema->string()->description('Stored encrypted. Never echo it back.'),
            'sshPrivateKey' => $schema->string()->description('PEM private key, stored encrypted. Never echo it back.'),
            'sshUseKey' => $schema->boolean()->description('Authenticate the tunnel with the private key instead of a password.'),
            'readOnly' => $schema->boolean()->description('Defaults to true; keep it true unless the user insists.'),
        ];
    }

    /**
     * Only the keys the model actually sent are forwarded, so an update never
     * clears a secret it did not mention.
     *
     * @return array<string, mixed>
     */
    protected function dataSourcePayload(Request $request, bool $creating): array
    {
        $keys = [
            'name', 'engine', 'database', 'mode', 'host', 'port', 'username', 'password',
            'sshHost', 'sshPort', 'sshUser', 'sshPassword', 'sshPrivateKey', 'sshUseKey', 'readOnly',
        ];

        $payload = [];
        foreach ($keys as $key) {
            $value = $this->arg($request, $key);
            if ($value !== null) {
                $payload[$key] = $value;
            }
        }

        if ($creating) {
            foreach (['name', 'engine', 'database'] as $required) {
                if (! isset($payload[$required]) || $payload[$required] === '') {
                    throw new ApiException(
                        ErrorCodes::VALIDATION_FAILED,
                        "The `{$required}` argument is required.",
                        422,
                        ['field' => $required],
                    );
                }
            }
        }

        if (isset($payload['engine']) && ! in_array($payload['engine'], DataSourceWriter::ENGINES, true)) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'Unsupported engine.',
                422,
                ['field' => 'engine', 'supported' => DataSourceWriter::ENGINES],
            );
        }

        if (isset($payload['mode']) && ! in_array($payload['mode'], DataSourceWriter::MODES, true)) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'Unsupported mode.',
                422,
                ['field' => 'mode', 'supported' => DataSourceWriter::MODES],
            );
        }

        return $payload;
    }
}
