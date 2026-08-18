<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;
use App\Services\Semantic\DatasetValidator;
use App\Support\ErrorCodes;

/**
 * "Models as code": the stable, human-authored YAML representation of a
 * semantic model, and the two pure transforms between it and the canonical
 * dataset definition {@see DatasetValidator}.
 *
 * DESIGN RULES (all of them exist to make git diffs meaningful):
 *
 *  1. **Explicit version.** Every document carries `version: 1`. An unknown
 *     version is REFUSED, never guessed at — a file written by a newer
 *     mad-dash may use keys this build would silently drop, and silently
 *     dropping half a model is worse than refusing to read it.
 *  2. **No ULIDs.** A model is identified by its slug (`model:`), its
 *     connection by a slug derived from the connection name (`source:`) and
 *     its folder by the folder slug (`collection:`). Slugs are what a human
 *     types in a pull request; ULIDs are database plumbing.
 *  3. **Stable key order.** Every level emits its keys in the fixed order
 *     declared here, so a rename never reshuffles a file.
 *  4. **Defaults are omitted.** A key whose value the validator would
 *     re-derive (a label equal to the field name, an empty metric filter, a
 *     null schema, `required: false`) is left out. That keeps files short AND
 *     keeps the round trip byte-identical: export omits it, import lets the
 *     validator put it back.
 *  5. **Unknown keys are errors.** A typo (`semanticType` instead of
 *     `semantic_type`) must fail loudly at review time, not be ignored until
 *     someone notices the money column is not formatted as money.
 *
 * KEY NAMING. The document is snake_case where the stored definition is
 * camelCase, and one key is renamed for readability. The complete list of
 * deliberate differences — there are no others:
 *
 *   document                definition            why
 *   ----------------------  --------------------  ----------------------------
 *   tables[].table          tables[].name         `name` already means "field
 *                                                 name" three keys down
 *   fields[].semantic_type  fields[].semanticType snake_case
 *   fields[].format         fields[].formatOptions snake_case + shorter
 *   metrics[].filters       metrics[].filter      it is a list
 *
 * ENUM VALUES are NOT renamed (`agg: countDistinct` stays camelCase): they are
 * the vocabulary the validator, the API errors and the UI already share, and
 * forking it here would mean two spellings for one concept.
 */
final class ModelFormat
{
    /** Bump only for a change that older builds cannot read. */
    public const VERSION = 1;

    /** Top-level keys, in emission order. */
    public const DOCUMENT_KEYS = [
        'version', 'model', 'name', 'description', 'source', 'collection', 'status',
        'base', 'sql', 'params', 'primary', 'tables', 'joins', 'fields', 'metrics',
        'materialization',
    ];

    public const TABLE_KEYS = ['alias', 'table', 'schema', 'key'];

    public const JOIN_KEYS = ['left', 'right', 'type', 'cardinality', 'on'];

    public const JOIN_ON_KEYS = ['left', 'right'];

    public const FIELD_KEYS = [
        'name', 'label', 'type', 'table', 'column', 'expression', 'semantic_type', 'format',
    ];

    public const FORMAT_KEYS = ['currency', 'decimals', 'compact'];

    public const METRIC_KEYS = ['name', 'label', 'agg', 'field', 'filters'];

    public const FILTER_KEYS = ['field', 'op', 'value'];

    public const PARAM_KEYS = ['name', 'type', 'default', 'required'];

    public const MATERIALIZATION_KEYS = ['mode', 'schedule'];

    public const SCHEDULE_KEYS = ['kind', 'hour', 'weekday', 'monthday', 'timezone'];

    /**
     * Slug shape for `model:`, `source:` and `collection:`. Matches what
     * Str::slug produces, which is what the studio already stores.
     */
    public const SLUG = '/^[a-z0-9]+(?:-[a-z0-9]+)*$/';

    /** A dataset's lifecycle column. Kept loose on purpose — it is not ours. */
    public const STATUS = '/^[a-z_]{1,16}$/';

    /**
     * Build the ordered document for one dataset.
     *
     * @param  array  $definition  the STORED (already normalized) definition
     * @param  array{mode: string, schedule: ?array}|null  $materialization  config half only
     */
    public static function toDocument(
        array $attributes,
        array $definition,
        ?array $materialization,
    ): array {
        $document = [
            'version' => self::VERSION,
            'model' => $attributes['model'],
            'name' => $attributes['name'],
        ];

        if (($attributes['description'] ?? null) !== null && $attributes['description'] !== '') {
            $document['description'] = $attributes['description'];
        }

        $document['source'] = $attributes['source'];

        if (($attributes['collection'] ?? null) !== null) {
            $document['collection'] = $attributes['collection'];
        }

        $document['status'] = $attributes['status'];

        if (($definition['base'] ?? 'tables') === 'sql') {
            $document['base'] = 'sql';
            $document['sql'] = (string) ($definition['sql'] ?? '');
            $params = self::documentParams($definition['params'] ?? []);
            if ($params !== []) {
                $document['params'] = $params;
            }
        } else {
            $document['primary'] = $definition['primary'];
            $document['tables'] = self::documentTables($definition['tables'] ?? []);
            $joins = self::documentJoins($definition['joins'] ?? []);
            if ($joins !== []) {
                $document['joins'] = $joins;
            }
        }

        $document['fields'] = self::documentFields($definition['fields'] ?? []);
        $metrics = self::documentMetrics($definition['metrics'] ?? []);
        if ($metrics !== []) {
            $document['metrics'] = $metrics;
        }

        if ($materialization !== null && ($materialization['mode'] ?? 'off') !== 'off') {
            $document['materialization'] = self::documentMaterialization($materialization);
        }

        return $document;
    }

    /** @return list<array<string, mixed>> */
    private static function documentTables(array $tables): array
    {
        return array_map(function (array $table): array {
            $entry = ['alias' => $table['alias'], 'table' => $table['name']];
            if (($table['schema'] ?? null) !== null) {
                $entry['schema'] = $table['schema'];
            }
            if (array_key_exists('key', $table)) {
                $entry['key'] = array_values((array) $table['key']);
            }

            return $entry;
        }, array_values($tables));
    }

    /** @return list<array<string, mixed>> */
    private static function documentJoins(array $joins): array
    {
        return array_map(function (array $join): array {
            $entry = [
                'left' => $join['left'],
                'right' => $join['right'],
                'type' => $join['type'] ?? 'left',
            ];
            if (array_key_exists('cardinality', $join)) {
                $entry['cardinality'] = $join['cardinality'];
            }
            $entry['on'] = array_map(
                fn (array $pair): array => ['left' => $pair['left'], 'right' => $pair['right']],
                array_values($join['on'] ?? []),
            );

            return $entry;
        }, array_values($joins));
    }

    /** @return list<array<string, mixed>> */
    private static function documentFields(array $fields): array
    {
        return array_map(function (array $field): array {
            $entry = ['name' => $field['name']];
            // A label equal to the name is what the validator invents when
            // none was given — writing it back would be noise in every diff.
            if (($field['label'] ?? null) !== null && $field['label'] !== $field['name']) {
                $entry['label'] = $field['label'];
            }
            $entry['type'] = $field['type'];

            if (array_key_exists('table', $field)) {
                $entry['table'] = $field['table'];
            }
            if (array_key_exists('column', $field)) {
                $entry['column'] = $field['column'];
            }
            if (array_key_exists('expression', $field)) {
                $entry['expression'] = $field['expression'];
            }
            if (array_key_exists('semanticType', $field)) {
                $entry['semantic_type'] = $field['semanticType'];
            }
            if (array_key_exists('formatOptions', $field)) {
                $entry['format'] = self::pick($field['formatOptions'], self::FORMAT_KEYS);
            }

            return $entry;
        }, array_values($fields));
    }

    /** @return list<array<string, mixed>> */
    private static function documentMetrics(array $metrics): array
    {
        return array_map(function (array $metric): array {
            $entry = ['name' => $metric['name']];
            if (($metric['label'] ?? null) !== null && $metric['label'] !== $metric['name']) {
                $entry['label'] = $metric['label'];
            }
            $entry['agg'] = $metric['agg'];
            $entry['field'] = $metric['field'];

            $filters = array_values($metric['filter'] ?? []);
            if ($filters !== []) {
                $entry['filters'] = array_map(function (array $condition): array {
                    $pair = ['field' => $condition['field'], 'op' => $condition['op']];
                    if (array_key_exists('value', $condition)) {
                        $pair['value'] = $condition['value'];
                    }

                    return $pair;
                }, $filters);
            }

            return $entry;
        }, array_values($metrics));
    }

    /** @return list<array<string, mixed>> */
    private static function documentParams(array $params): array
    {
        return array_map(function (array $param): array {
            $entry = ['name' => $param['name'], 'type' => $param['type'] ?? 'string'];
            if (($param['default'] ?? null) !== null) {
                $entry['default'] = $param['default'];
            }
            if (($param['required'] ?? false) === true) {
                $entry['required'] = true;
            }

            return $entry;
        }, array_values($params));
    }

    private static function documentMaterialization(array $materialization): array
    {
        $entry = ['mode' => $materialization['mode']];

        $schedule = $materialization['schedule'] ?? null;
        if (is_array($schedule)) {
            $entry['schedule'] = array_filter(
                self::pick($schedule, self::SCHEDULE_KEYS),
                fn (mixed $value): bool => $value !== null,
            );
        }

        return $entry;
    }

    /**
     * Document → canonical dataset definition, ready for DatasetValidator.
     *
     * This does NOT validate the semantics (that is the validator's job and
     * building a second one here would guarantee the two drift). It validates
     * the SHAPE: known version, known keys, right container types — the class
     * of mistake a hand-edited YAML file makes and the validator would report
     * as a confusing type error three levels down.
     *
     * @throws ApiException
     */
    public static function toDefinition(array $document): array
    {
        $base = $document['base'] ?? 'tables';
        if (! is_string($base) || ! in_array($base, ['tables', 'sql'], true)) {
            self::fail('"base" must be either "tables" or "sql".', ['field' => 'base']);
        }

        $definition = [];

        if ($base === 'sql') {
            $definition['base'] = 'sql';
            $definition['sql'] = $document['sql'] ?? null;
            if (array_key_exists('params', $document)) {
                $definition['params'] = self::definitionParams($document['params']);
            }
        } else {
            if (array_key_exists('primary', $document)) {
                $definition['primary'] = $document['primary'];
            }
            $definition['tables'] = self::definitionTables($document['tables'] ?? null);
            if (array_key_exists('joins', $document)) {
                $definition['joins'] = self::definitionJoins($document['joins']);
            }
        }

        $definition['fields'] = self::definitionFields($document['fields'] ?? null, $base === 'sql');

        if (array_key_exists('metrics', $document)) {
            $definition['metrics'] = self::definitionMetrics($document['metrics']);
        }

        return $definition;
    }

    private static function definitionTables(mixed $tables): array
    {
        $rows = self::list($tables, 'tables');

        return array_map(function (array $table, int $i): array {
            self::assertKeys($table, self::TABLE_KEYS, "tables[$i]");
            $entry = [];
            foreach (['alias', 'schema', 'key'] as $key) {
                if (array_key_exists($key, $table)) {
                    $entry[$key] = $table[$key];
                }
            }
            if (array_key_exists('table', $table)) {
                $entry['name'] = $table['table'];
            }

            return $entry;
        }, $rows, array_keys($rows));
    }

    private static function definitionJoins(mixed $joins): array
    {
        $rows = self::list($joins, 'joins');

        return array_map(function (array $join, int $i): array {
            self::assertKeys($join, self::JOIN_KEYS, "joins[$i]");
            $entry = [];
            foreach (['left', 'right', 'type', 'cardinality'] as $key) {
                if (array_key_exists($key, $join)) {
                    $entry[$key] = $join[$key];
                }
            }
            $pairs = self::list($join['on'] ?? null, "joins[$i].on");
            foreach ($pairs as $j => $pair) {
                self::assertKeys($pair, self::JOIN_ON_KEYS, "joins[$i].on[$j]");
            }
            $entry['on'] = $pairs;

            return $entry;
        }, $rows, array_keys($rows));
    }

    private static function definitionFields(mixed $fields, bool $sqlBase): array
    {
        $rows = self::list($fields, 'fields');

        return array_map(function (array $field, int $i) use ($sqlBase): array {
            $allowed = $sqlBase
                ? array_values(array_diff(self::FIELD_KEYS, ['table']))
                : self::FIELD_KEYS;
            self::assertKeys($field, $allowed, "fields[$i]");

            $entry = [];
            foreach (['name', 'label', 'type', 'table', 'column', 'expression'] as $key) {
                if (array_key_exists($key, $field)) {
                    $entry[$key] = $field[$key];
                }
            }
            if (array_key_exists('semantic_type', $field)) {
                $entry['semanticType'] = $field['semantic_type'];
            }
            if (array_key_exists('format', $field)) {
                if (! is_array($field['format'])) {
                    self::fail("fields[$i].format must be a mapping.", ['field' => "fields[$i].format"]);
                }
                self::assertKeys($field['format'], self::FORMAT_KEYS, "fields[$i].format");
                $entry['formatOptions'] = $field['format'];
            }

            return $entry;
        }, $rows, array_keys($rows));
    }

    private static function definitionMetrics(mixed $metrics): array
    {
        $rows = self::list($metrics, 'metrics');

        return array_map(function (array $metric, int $i): array {
            self::assertKeys($metric, self::METRIC_KEYS, "metrics[$i]");

            $entry = [];
            foreach (['name', 'label', 'agg', 'field'] as $key) {
                if (array_key_exists($key, $metric)) {
                    $entry[$key] = $metric[$key];
                }
            }
            if (array_key_exists('filters', $metric)) {
                $conditions = self::list($metric['filters'], "metrics[$i].filters");
                foreach ($conditions as $j => $condition) {
                    self::assertKeys($condition, self::FILTER_KEYS, "metrics[$i].filters[$j]");
                }
                $entry['filter'] = $conditions;
            }

            return $entry;
        }, $rows, array_keys($rows));
    }

    private static function definitionParams(mixed $params): array
    {
        $rows = self::list($params, 'params');

        return array_map(function (array $param, int $i): array {
            self::assertKeys($param, self::PARAM_KEYS, "params[$i]");

            return $param;
        }, $rows, array_keys($rows));
    }

    /**
     * The scalar half of a document — everything that is not the definition
     * itself — validated and normalized. Shared by the importer and the
     * offline linter so `mad-dash:validate` and `mad-dash:import` can never
     * disagree about what a well-formed header is.
     *
     * @return array{model: string, name: string, description: ?string, source: string, collection: ?string, status: string}
     *
     * @throws ApiException
     */
    public static function header(array $document): array
    {
        return [
            'model' => self::slug($document['model'] ?? null, 'model'),
            'name' => self::text($document['name'] ?? null, 'name', 255),
            'description' => array_key_exists('description', $document) && $document['description'] !== null
                ? self::text($document['description'], 'description', 2000)
                : null,
            'source' => self::text($document['source'] ?? null, 'source', 255),
            'collection' => array_key_exists('collection', $document) && $document['collection'] !== null
                ? self::slug($document['collection'], 'collection')
                : null,
            'status' => self::status($document['status'] ?? 'draft'),
        ];
    }

    public static function slug(mixed $value, string $field): string
    {
        if (! is_string($value) || preg_match(self::SLUG, $value) !== 1 || strlen($value) > 255) {
            self::fail("\"$field\" must be a slug (lowercase letters, digits and single dashes).", [
                'field' => $field,
                'value' => is_scalar($value) ? $value : null,
            ]);
        }

        return $value;
    }

    public static function text(mixed $value, string $field, int $max): string
    {
        if (! is_string($value) || trim($value) === '') {
            self::fail("\"$field\" is required.", ['field' => $field]);
        }
        if (mb_strlen($value) > $max) {
            self::fail("\"$field\" is too long (max $max characters).", ['field' => $field]);
        }

        return $value;
    }

    public static function status(mixed $value): string
    {
        if (! is_string($value) || preg_match(self::STATUS, $value) !== 1) {
            self::fail('"status" must be a short lowercase word (for example "draft" or "active").', [
                'field' => 'status',
                'value' => is_scalar($value) ? $value : null,
            ]);
        }

        return $value;
    }

    /**
     * Version gate. A document with no `version` is refused too: guessing that
     * an unversioned file means v1 is exactly the kind of leniency that makes
     * a format impossible to evolve later.
     *
     * @throws ApiException
     */
    public static function assertVersion(mixed $version): void
    {
        if ($version === null) {
            self::fail(
                'Missing "version". Every mad-dash model file must declare one (currently '.self::VERSION.').',
                ['field' => 'version', 'reason' => 'missing_version', 'supported' => self::VERSION],
            );
        }

        if (! is_int($version) || $version !== self::VERSION) {
            self::fail(
                'Unsupported model format version '.self::scalar($version).
                '. This build reads version '.self::VERSION.' only.',
                [
                    'field' => 'version',
                    'reason' => 'unsupported_version',
                    'version' => is_scalar($version) ? $version : null,
                    'supported' => self::VERSION,
                ],
            );
        }
    }

    /**
     * Rejects unknown keys at one level, with the closest known key as a hint
     * — the same "did you mean" affordance the field validator gives.
     *
     * @param  list<string>  $allowed
     *
     * @throws ApiException
     */
    public static function assertKeys(mixed $node, array $allowed, string $at): void
    {
        if (! is_array($node) || array_is_list($node)) {
            self::fail("$at must be a mapping.", ['field' => $at]);
        }

        $unknown = array_values(array_diff(array_keys($node), $allowed));
        if ($unknown === []) {
            return;
        }

        $suggestion = null;
        foreach ($unknown as $key) {
            $suggestion ??= self::nearest((string) $key, $allowed);
        }

        self::fail(
            "$at has unknown keys: ".implode(', ', array_map(self::scalar(...), $unknown)).'.'.
            ($suggestion === null ? '' : " Did you mean \"$suggestion\"?"),
            array_filter([
                'field' => $at,
                'unknown' => $unknown,
                'suggestion' => $suggestion,
            ]),
        );
    }

    /** @return list<array<string, mixed>> */
    private static function list(mixed $value, string $at): array
    {
        if (! is_array($value) || ! array_is_list($value)) {
            self::fail("\"$at\" must be a list.", ['field' => $at]);
        }

        foreach ($value as $i => $entry) {
            if (! is_array($entry) || array_is_list($entry)) {
                self::fail("$at"."[$i] must be a mapping.", ['field' => $at]);
            }
        }

        return $value;
    }

    /** @param  list<string>  $keys */
    private static function pick(array $source, array $keys): array
    {
        $picked = [];
        foreach ($keys as $key) {
            if (array_key_exists($key, $source)) {
                $picked[$key] = $source[$key];
            }
        }

        return $picked;
    }

    /** @param  list<string>  $candidates */
    private static function nearest(string $key, array $candidates): ?string
    {
        $best = null;
        $bestDistance = PHP_INT_MAX;
        foreach ($candidates as $candidate) {
            $distance = levenshtein(strtolower($key), strtolower($candidate));
            if ($distance < $bestDistance) {
                $bestDistance = $distance;
                $best = $candidate;
            }
        }

        return $bestDistance <= 3 ? $best : null;
    }

    private static function scalar(mixed $value): string
    {
        return is_scalar($value) ? (string) $value : gettype($value);
    }

    /**
     * Format problems speak the SAME error vocabulary a user already sees in
     * the model builder — `validation.failed` with a field pointer — so a
     * mistake made in YAML and the identical mistake made in the UI report
     * the same code.
     */
    private static function fail(string $message, array $details = []): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, $message, 422, $details);
    }
}
