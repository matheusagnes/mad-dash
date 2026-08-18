<?php

namespace App\Mcp\Resources;

use App\Support\ErrorCodes;
use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Attributes\Description;
use Laravel\Mcp\Server\Attributes\MimeType;
use Laravel\Mcp\Server\Attributes\Uri;
use Laravel\Mcp\Server\Resource;

/**
 * The stable error vocabulary, read straight from the catalog rather than
 * duplicated — an agent that recognises `dataset.unknown_field` fixes the ref
 * it got wrong instead of retrying the same call.
 */
#[Uri('mad-dash://reference/errors')]
#[MimeType('text/markdown')]
#[Description('Every stable error code a tool can return, and what to do about the common ones.')]
class ErrorCodeReference extends Resource
{
    public function handle(Request $request): Response
    {
        $codes = implode("\n", array_map(
            fn (string $code) => "- `{$code}`",
            array_values(ErrorCodes::all()),
        ));

        return Response::text(<<<MARKDOWN
        # Error codes

        A failed tool call returns `{"error": {"code", "message", "details"}}`. The
        code is stable; `details` names the offending field. Read it and fix the
        call — most of these are not worth retrying unchanged.

        The ones you will actually hit, and the fix:

        | code | what to do |
        |---|---|
        | `widget.invalid_spec` | `details.field` says which key is wrong. Check the widget-spec resource. |
        | `dataset.unknown_field` | A field/metric name that is not in the model. `details` usually carries a suggestion; `get_dataset` lists the real names. |
        | `dataset.invalid_expression` | A calculated field failed to parse. |
        | `sql.forbidden` | The statement is not a single read-only SELECT. |
        | `params.invalid` | A param value did not match its declared type. |
        | `validation.failed` | `details` is a field → rule map. |
        | `resource.not_found` | Wrong ulid — OR the resource exists but this user was not granted it. Restricted resources are invisible, not forbidden. |
        | `auth.forbidden` | `details.requiredRole` says the role you would need. Not retryable; tell the human. |
        | `dashboard.not_published` | Publish first. `share_dashboard` does that for you. |
        | `dashboard.invalid_draft` | The layout references a widget that does not exist. |
        | `rate_limit.exceeded` | Slow down; honor `Retry-After`. |
        | `datasource.unreachable` / `query.timeout` | The client database, not your call. Report it. |

        ## Full catalog

        {$codes}
        MARKDOWN);
    }
}
