<?php

namespace App\Services\Access;

use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use Illuminate\Http\Request;

/** HTTP operation boundary. Agent tools call the same AccessPolicy after their role and confirmation checks. */
class ResourceWriteAuthorization
{
    private const RESOURCES = [
        'datasource' => DataSource::class, 'collection' => Collection::class,
        'dataset' => Dataset::class, 'widget' => Widget::class, 'dashboard' => Dashboard::class,
    ];

    // POST requests that execute reads, without changing content or delegation.
    private const READ_ACTIONS = ['v1.datasources.query', 'v1.datasources.test', 'v1.datasets.preview'];

    public function __construct(private readonly AccessPolicy $access) {}

    public function request(Request $request): void
    {
        if ($request->isMethodSafe() || in_array($request->route()?->getName(), self::READ_ACTIONS, true)) {
            return;
        }
        foreach (self::RESOURCES as $parameter => $class) {
            $ulid = $request->route($parameter);
            if (is_string($ulid) && $ulid !== '') {
                $resource = $class::query()->where('ulid', $ulid)->firstOrFail();
                $this->access->assertResourceEditable($request->user(), $resource);
            }
        }
        // Check the destination BEFORE the controller writes a rename or spec.
        $collection = $request->input('collectionUlid');
        if (is_string($collection) && $collection !== '') {
            $this->access->assertResourceEditable($request->user(),
                Collection::query()->where('ulid', $collection)->firstOrFail());
        }
    }
}
