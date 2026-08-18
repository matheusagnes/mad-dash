<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Widget;
use App\Services\Widgets\WidgetPreviewer;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * POST /widgets/preview — renders an UNSAVED spec (the builder's live
 * preview). The pipeline lives in WidgetPreviewer, which the AI assistant's
 * preview_widget tool shares.
 */
class WidgetPreviewController extends ApiController
{
    public function __construct(private readonly WidgetPreviewer $previewer) {}

    public function preview(Request $request): JsonResponse
    {
        $data = $request->validate([
            'dataSourceUlid' => ['required_without:datasetUlid', 'string', 'max:26'],
            'datasetUlid' => ['sometimes', 'nullable', 'string', 'max:26'],
            // Ad-hoc exploration: a table of `dataSourceUlid`, previewed
            // through a transient model (see WidgetPreviewer). Ignored when a
            // dataset is given. The name is matched against the cached
            // introspection, never interpolated as sent.
            'table' => ['sometimes', 'nullable', 'string', 'max:128'],
            'kind' => ['required', 'string', Rule::in(Widget::KINDS)],
            'spec' => ['required', 'array'],
            'params' => ['sometimes', 'array'],
        ]);

        $result = $this->previewer->preview($data, [
            'user' => $request->user(),
            'user_id' => $request->user()?->id,
        ]);

        return $this->ok(
            ['block' => $result['block'], 'columns' => $result['columns']],
            $result['meta'],
        );
    }
}
