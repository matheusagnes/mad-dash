<?php

namespace App\Services\Solutions;

use App\Exceptions\ApiException;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Semantic\Code\ModelFormat;
use App\Support\ErrorCodes;
use Illuminate\Support\Facades\Validator;
use JsonException;

/** Versioned portable definitions. References are package keys, never destination IDs. */
final class SolutionDocument
{
    public const KEY = 'regex:/^[a-z0-9][a-z0-9-]{0,79}$/';

    public const MAX_BYTES = 8 * 1024 * 1024;

    public static function parse(string $bytes): array
    {
        if (strlen($bytes) > self::MAX_BYTES) {
            self::fail('package_too_large');
        }
        try {
            $doc = json_decode($bytes, true, 64, JSON_THROW_ON_ERROR);
        } catch (JsonException) {
            self::fail('invalid_json');
        }
        if (! is_array($doc)) {
            self::fail('invalid_document');
        }
        self::validate($doc);

        return $doc;
    }

    public static function validate(array $doc): void
    {
        if (($doc['version'] ?? null) !== 1) {
            self::fail('unsupported_version');
        }
        $rules = [
            'format' => ['required', 'in:mad-dash.solution'],
            'version' => ['required', 'integer', 'in:1'],
            'key' => ['required', self::KEY],
            'name' => ['required', 'string', 'max:255'],
            'sources' => ['present', 'array', 'max:30'],
            'sources.*' => ['array:key,name,engine'],
            'sources.*.engine' => ['required', 'string', 'max:30'],
            'models' => ['present', 'array', 'max:100'],
            'models.*' => ['array:key,name,description,source,definition,status'],
            'models.*.definition' => ['required', 'array'],
            'models.*.status' => ['required', 'string', 'max:16'],
            'widgets' => ['present', 'array', 'max:200'],
            'widgets.*' => ['array:key,name,description,source,model,kind,spec'],
            'widgets.*.kind' => ['required', 'in:sql,model,pivot'],
            'widgets.*.spec' => ['required', 'array'],
            'widgets.*.model' => ['nullable', self::KEY],
            'dashboards' => ['present', 'array', 'max:30'],
            'dashboards.*' => ['array:key,name,description,layout,filters,refreshIntervalS'],
            'dashboards.*.layout' => ['present', 'array:tabs,items'],
            'dashboards.*.layout.tabs' => ['present', 'array', 'max:10'],
            'dashboards.*.layout.tabs.*' => ['array'],
            'dashboards.*.layout.items' => ['present', 'array', 'max:60'],
            'dashboards.*.layout.items.*' => ['array'],
            'dashboards.*.filters' => ['present', 'array'],
            'dashboards.*.filters.*' => ['array'],
            'dashboards.*.refreshIntervalS' => ['nullable', 'integer', 'in:30,60,300,900,1800'],
        ];
        if (array_diff(array_keys($doc), ['format', 'version', 'key', 'name', 'sources', 'models', 'widgets', 'dashboards'])) {
            self::fail('unknown_keys');
        }
        foreach (['sources', 'models', 'widgets', 'dashboards'] as $kind) {
            $rules["$kind.*.key"] = ['required', self::KEY, 'distinct:strict'];
            $rules["$kind.*.name"] = ['required', 'string', 'max:255'];
            if ($kind !== 'sources') {
                $rules["$kind.*.description"] = ['nullable', 'string', 'max:2000'];
            }
            if (in_array($kind, ['models', 'widgets'])) {
                $rules["$kind.*.source"] = ['required', self::KEY];
            }
        }
        Validator::make($doc, $rules)->validate();
        foreach (['sources', 'models', 'widgets', 'dashboards'] as $kind) {
            if (! array_is_list($doc[$kind])) {
                self::fail('invalid_document', $kind);
            }
        }
        // One missing edge refuses the package rather than quietly dropping a card/filter.
        $keys = array_map(fn ($kind) => array_column($doc[$kind], 'key'), ['sources', 'models', 'widgets', 'dashboards']);
        [$sources, $models, $widgets, $dashboards] = $keys;
        foreach ($doc['models'] as $model) {
            ModelFormat::status($model['status']);
            self::ref($model['source'], $sources, 'source');
        }
        foreach ($doc['widgets'] as $widget) {
            self::ref($widget['source'], $sources, 'source');
            if (isset($widget['model'])) {
                self::ref($widget['model'], $models, 'model');
            }
            $target = data_get($widget, 'spec.display.drill.target.dashboard');
            if ($target !== null) {
                self::ref($target, $dashboards, 'drill');
            }
        }
        foreach ($doc['dashboards'] as $dashboard) {
            if (! array_is_list($dashboard['layout']['items']) || ! array_is_list($dashboard['layout']['tabs']) || ! array_is_list($dashboard['filters'])) {
                self::fail('invalid_layout');
            }
            foreach (LayoutDoc::items($dashboard['layout']) as $item) {
                if (($item['kind'] ?? 'widget') !== 'text') {
                    self::ref($item['widget'] ?? null, $widgets, 'layout');
                }
            }
            foreach ($dashboard['filters'] as $filter) {
                $source = data_get($filter, 'optionsSource.dataset');
                if ($source !== null) {
                    self::ref($source, $models, 'optionsSource');
                }
            }
        }
    }

    private static function ref(mixed $key, array $known, string $field): void
    {
        if (! is_string($key) || ! in_array($key, $known, true)) {
            self::fail('unknown_reference', $field);
        }
    }

    public static function fail(string $reason, ?string $field = null): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'The solution package cannot be applied. Review its configuration.', 422,
            array_filter(['reason' => $reason, 'field' => $field]));
    }

    /** Map ONLY declared references; never substitute identifiers inside SQL or text. */
    public static function remap(array $entry, string $kind, array $ids): array
    {
        if ($kind === 'widgets' && data_get($entry, 'spec.display.drill.target.dashboard') !== null) {
            $key = $entry['spec']['display']['drill']['target']['dashboard'];
            $entry['spec']['display']['drill']['target']['dashboard'] = $ids['dashboards'][$key];
        }
        if ($kind === 'dashboards') {
            $layout = LayoutDoc::normalize($entry['layout']);
            foreach ($layout['items'] as &$item) {
                if (($item['kind'] ?? 'widget') !== 'text') {
                    $item['widget'] = $ids['widgets'][$item['widget']];
                }
            }
            unset($item);
            $entry['layout'] = $layout;
            foreach ($entry['filters'] as &$filter) {
                if (isset($filter['optionsSource']['dataset'])) {
                    $filter['optionsSource']['dataset'] = $ids['models'][$filter['optionsSource']['dataset']];
                }
            }
            unset($filter);
        }

        return $entry;
    }
}
