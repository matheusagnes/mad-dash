<?php

namespace App\Support;

/**
 * Stable, dot-namespaced machine codes. They are the frontend's i18n keys —
 * renaming one is a breaking API change. `docs/api-errors.md` is generated
 * from this catalog and a test asserts they stay in sync.
 */
class ErrorCodes
{
    // 400
    public const REQUEST_MALFORMED = 'request.malformed';

    // 401
    public const AUTH_UNAUTHENTICATED = 'auth.unauthenticated';

    public const EMBED_INVALID_TOKEN = 'embed.invalid_token';

    public const SSO_FAILED = 'sso.failed';

    // 403
    public const AUTH_FORBIDDEN = 'auth.forbidden';

    public const AUTH_REGISTRATION_CLOSED = 'auth.registration_closed';

    public const PLAN_UPGRADE_REQUIRED = 'plan.upgrade_required';

    public const EMBED_WIDGET_OUT_OF_SCOPE = 'embed.widget_out_of_scope';

    public const AI_EMBED_DISABLED = 'ai.embed_disabled';

    // 404
    public const RESOURCE_NOT_FOUND = 'resource.not_found';

    public const AI_CONVERSATION_NOT_FOUND = 'ai.conversation_not_found';

    public const INVITATION_INVALID = 'invitation.invalid';

    public const SSO_DISABLED = 'sso.disabled';

    // 409
    public const DASHBOARD_NOT_PUBLISHED = 'dashboard.not_published';

    public const VERSION_CONFLICT = 'version.conflict';

    public const UPLOADS_TABLE_EXISTS = 'uploads.table_exists';

    public const TRASH_RESTORE_BLOCKED = 'trash.restore_blocked';

    public const TRASH_PURGE_BLOCKED = 'trash.purge_blocked';

    // 422
    public const VALIDATION_FAILED = 'validation.failed';

    public const INVITATION_EMAIL_MISMATCH = 'invitation.email_mismatch';

    public const DATASET_UNKNOWN_FIELD = 'dataset.unknown_field';

    public const DATASET_INVALID_EXPRESSION = 'dataset.invalid_expression';

    public const SEMANTIC_FANOUT_KEY_MISSING = 'semantic.fanout_key_missing';

    public const DASHBOARD_INVALID_DRAFT = 'dashboard.invalid_draft';

    public const WIDGET_INVALID_SPEC = 'widget.invalid_spec';

    public const WIDGET_PARAM_NOT_BINDABLE = 'widget.param_not_bindable';

    public const PARAMS_INVALID = 'params.invalid';

    public const SQL_FORBIDDEN = 'sql.forbidden';

    public const QUERY_FAILED = 'query.failed';

    public const QUERY_COST_LIMIT = 'query.cost_limit';

    public const PIVOT_TOO_LARGE = 'pivot.too_large';

    public const DATASOURCE_INVALID = 'datasource.invalid';

    public const UPLOADS_DISABLED = 'uploads.disabled';

    public const UPLOADS_TOO_LARGE = 'uploads.too_large';

    public const AI_KEY_REQUIRED = 'ai.key_required';

    public const AI_PROVIDER_INVALID = 'ai.provider_invalid';

    public const SUBSCRIPTION_SCHEDULE_INVALID = 'subscription.schedule_invalid';

    public const ALERT_METRIC_UNAVAILABLE = 'alert.metric_unavailable';

    public const NOTIFICATION_CHANNEL_INVALID = 'notification.channel_invalid';

    public const NOTIFICATION_NO_DESTINATION = 'notification.no_destination';

    public const CACHE_POLICY_INVALID = 'cache.policy_invalid';

    public const MATERIALIZATION_DISABLED = 'materialization.disabled';

    public const MATERIALIZATION_PARAMS_REQUIRED = 'materialization.params_required';

    public const MATERIALIZATION_TOO_LARGE = 'materialization.too_large';

    public const SSO_METADATA_INVALID = 'sso.metadata_invalid';

    public const ROLLUP_INVALID = 'rollup.invalid';

    public const TIMELINE_IMPORT_INVALID = 'timeline.import_invalid';

    // 429
    public const RATE_LIMIT_EXCEEDED = 'rate_limit.exceeded';

    public const AI_EMBED_LIMIT_REACHED = 'ai.embed_limit_reached';

    // 5xx
    public const INTERNAL_ERROR = 'internal.error';

    public const INTERNAL_UNEXPECTED = 'internal.unexpected';

    public const DATASOURCE_UNREACHABLE = 'datasource.unreachable';

    public const AI_CATALOG_UNAVAILABLE = 'ai.catalog_unavailable';

    public const AI_EMBED_UNAVAILABLE = 'ai.embed_unavailable';

    public const QUERY_TIMEOUT = 'query.timeout';

    public const SERVICE_NOT_READY = 'service.not_ready';

    public const MATERIALIZATION_FAILED = 'materialization.failed';

    /** @return array<string, string> constant name => code */
    public static function all(): array
    {
        return (new \ReflectionClass(self::class))->getConstants();
    }
}
