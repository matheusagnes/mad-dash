package contract

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/engine/ordered"
	"app/engine/reference"
	"app/models"
	"app/tests"
)

// The variable behind each setting the recorded tests change. One that no ported route
// reads maps to "".
var variables = map[string]string{
	"ai.providers.openrouter.key":                 "",
	"ai.providers.openrouter.url":                 "OPENROUTER_URL",
	"app.debug":                                   "",
	"app.url":                                     "APP_URL",
	"auth.defaults.guard":                         "",
	"demo.enabled":                                "MD_DEMO_MODE",
	"demo.max_sessions":                           "MD_DEMO_MAX_SESSIONS",
	"demo.starts_per_minute":                      "MD_DEMO_STARTS_PER_MINUTE",
	"mad-dash.ai.digest.max_drills":               "MD_AI_DIGEST_MAX_DRILLS",
	"mad-dash.ai.embed.enabled":                   "MD_AI_EMBED_ENABLED",
	"mad-dash.ai.embed.monthly_questions":         "MD_AI_EMBED_MONTHLY",
	"mad-dash.ai.embed.per_credential_per_minute": "MD_AI_EMBED_PER_CREDENTIAL",
	"mad-dash.ai.embed.per_org_per_minute":        "MD_AI_EMBED_PER_ORG",
	"mad-dash.auth.registration_enabled":          "MD_REGISTRATION_ENABLED",
	"mad-dash.browse.currency":                    "MD_DEFAULT_CURRENCY",
	"mad-dash.browse.preview_rows":                "MD_BROWSE_PREVIEW_ROWS",
	"mad-dash.browse.profile.max_columns":         "MD_BROWSE_PROFILE_MAX_COLUMNS",
	"mad-dash.browse.profile.sample_rows":         "MD_BROWSE_PROFILE_SAMPLE",
	"mad-dash.browse.profile.skip_over_columns":   "MD_BROWSE_PROFILE_SKIP_OVER_COLUMNS",
	"mad-dash.browse.xray.max_widgets":            "MD_XRAY_MAX_WIDGETS",
	"mad-dash.limits.pivot_cells":                 "MD_PIVOT_CELLS",
	"mad-dash.limits.pivot_rows":                  "MD_PIVOT_ROWS",
	"mad-dash.limits.preview_rows":                "MD_PREVIEW_ROWS",
	"mad-dash.limits.render_rows":                 "MD_RENDER_ROWS",
	"mad-dash.lineage.max_nodes":                  "MD_LINEAGE_MAX_NODES",
	"mad-dash.lineage.max_overview_nodes":         "MD_LINEAGE_OVERVIEW_NODES",
	"mad-dash.materialize.enabled":                "MD_MATERIALIZE_ENABLED",
	"mad-dash.materialize.max_age_s":              "MD_MATERIALIZE_MAX_AGE_S",
	"mad-dash.materialize.max_rows":               "MD_MATERIALIZE_MAX_ROWS",
	"mad-dash.notifications.delivery.attempts":    "MD_NOTIFY_ATTEMPTS",
	"mad-dash.notifications.max_attachment_kb":    "MD_MAIL_MAX_ATTACHMENT_KB",
	"mad-dash.notifications.max_rows":             "MD_MAIL_MAX_ROWS",
	"mad-dash.notifications.studio_url":           "MD_STUDIO_URL",
	"mad-dash.observability.metrics.enabled":      "MD_METRICS_ENABLED",
	"mad-dash.observability.metrics.queues":       "MD_METRICS_QUEUES",
	"mad-dash.observability.metrics.token":        "MD_METRICS_TOKEN",
	"mad-dash.observability.ready.token":          "MD_PROBE_TOKEN",
	"mad-dash.observability.trusted_ips.0":        "MD_OBSERVABILITY_TRUSTED_IPS",
	"mad-dash.security.allow_sqlite":              "MD_ALLOW_SQLITE",
	"mad-dash.security.block_private_networks":    "MD_BLOCK_PRIVATE_NETWORKS",
	"mad-dash.security.expose_driver_errors":      "MD_EXPOSE_DRIVER_ERRORS",
	"mad-dash.security.sqlite_root":               "MD_SQLITE_ROOT",
	"mad-dash.sso.button_label":                   "MD_OIDC_BUTTON_LABEL",
	"mad-dash.sso.client_id":                      "MD_OIDC_CLIENT_ID",
	"mad-dash.sso.client_secret":                  "MD_OIDC_CLIENT_SECRET",
	"mad-dash.sso.issuer":                         "MD_OIDC_ISSUER",
	"mad-dash.sso.saml.show_on_login":             "MD_SAML_SHOW_ON_LOGIN",
	"mad-dash.uploads.max_rows":                   "MD_UPLOAD_MAX_ROWS",
	"mad-dash.usage.enabled":                      "MD_USAGE_ENABLED",
	"mad-dash.usage.sample_renders":               "MD_USAGE_SAMPLE_RENDERS",
	"mad-dash.usage.view_dedupe_seconds":          "MD_USAGE_VIEW_DEDUPE_S",
	"queue.default":                               "QUEUE_CONNECTION",
}

// better lists the cases where Go does not repeat PHP on purpose, and why.
var better = map[string]string{
	"Feature/DrillDownTest/test-unknown-mode-and-bad-as-are-rejected-at-save-61d4c9-01":                                                     "a click may go down through levels, or do nothing",
	"Feature/RouteAuthenticationTest/test-every-role-restricted-route-rejects-a-viewer-de29c0-34":                                           "whoever only reads asks a model too",
	"Feature/RouteAuthenticationTest/test-every-role-restricted-route-rejects-a-viewer-de29c0-43":                                           "whoever only reads asks a model too",
	"Feature/RowConnectionPolicyTest/test-existing-alias-caches-queries-and-browse-estimates-require-review-c19038-05":                      "the member learns nothing of the tables that no rule opens to them",
	"Feature/ScopedBrowseTest/test-cold-or-refreshed-schema-reads-no-counts-and-populates-the-complete-shared-structure-550f85-01":          "the member learns nothing of the tables that no rule opens to them",
	"Feature/ScopedBrowseTest/test-cold-or-refreshed-schema-reads-no-counts-and-populates-the-complete-shared-structure-550f85-02":          "the member learns nothing of the tables that no rule opens to them",
	"Feature/ScopedBrowseTest/test-cold-or-refreshed-schema-reads-no-counts-and-populates-the-complete-shared-structure-550f85-03":          "the member learns nothing of the tables that no rule opens to them",
	"Feature/ScopedBrowseTest/test-fk-labels-use-their-own-table-scope-and-keep-raw-ids-when-a-label-is-not-allowed-bc4943-04":              "the member learns nothing of the tables that no rule opens to them",
	"Feature/ScopedBrowseTest/test-missing-table-rules-refuse-warm-profiles-and-previews-cc8437-02":                                         "a table that no rule opens does not exist for the member",
	"Feature/ScopedBrowseTest/test-missing-table-rules-refuse-warm-profiles-and-previews-cc8437-03":                                         "a table that no rule opens does not exist for the member",
	"Feature/ScopedBrowseTest/test-warm-schema-uses-metadata-allowlists-without-mutating-the-global-cached-snapshot-f56b2e-01":              "the member learns nothing of the tables that no rule opens to them",
	"Feature/ScopedUploadsTest/test-admin-can-reimport-an-unregistered-legacy-table-without-changing-its-name-891c8e-02":                    "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-an-import-in-a-new-root-does-not-authorize-a-same-named-table-in-an-old-file-1cb0bb-04":                 "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-an-import-in-a-new-root-does-not-authorize-a-same-named-table-in-an-old-file-1cb0bb-05":                 "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-imported-rows-and-profiles-are-scoped-and-provenance-revocation-invalidates-warm-reads-3150f3-10":       "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-imported-rows-and-profiles-are-scoped-and-provenance-revocation-invalidates-warm-reads-3150f3-11":       "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-orphaned-and-reserved-copies-are-refused-even-with-explicit-all-rules-and-old-import-records-357484-03": "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-orphaned-and-reserved-copies-are-refused-even-with-explicit-all-rules-and-old-import-records-357484-04": "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-orphaned-and-reserved-copies-are-refused-even-with-explicit-all-rules-and-old-import-records-357484-05": "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-orphaned-and-reserved-copies-are-refused-even-with-explicit-all-rules-and-old-import-records-357484-06": "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-orphaned-and-reserved-copies-are-refused-even-with-explicit-all-rules-and-old-import-records-357484-07": "a table that no rule opens does not exist for the member",
	"Feature/ScopedUploadsTest/test-orphaned-and-reserved-copies-are-refused-even-with-explicit-all-rules-and-old-import-records-357484-08": "a table that no rule opens does not exist for the member",
	"Feature/StudioRowAccessTest/test-warm-schema-profiles-and-browse-estimates-do-not-leak-global-counts-68d071-04":                        "the member learns nothing of the tables that no rule opens to them",
	"Feature/StudioRowAccessTest/test-warm-schema-profiles-and-browse-estimates-do-not-leak-global-counts-68d071-05":                        "the member learns nothing of the tables that no rule opens to them",

	"Feature/WidgetTest/test-unknown-display-type-is-rejected-d2bc39-01":                                                                 "there is a type more, the histogram",
	"Feature/TimelineTest/test-creating-an-all-day-event-anchors-it-in-the-organization-timezone-b7547d-01":                              "a whole day is a date, and PHP moved it to another one when the time zone changed",
	"Feature/TimelineTest/test-an-event-can-be-moved-with-a-full-iso-instant-3d5ea5-01":                                                  "a whole day is a date, and PHP moved it to another one when the time zone changed",
	"Feature/AccessGroupTest/test-group-access-flows-downstream-and-both-restrictions-must-be-satisfied-a051cf-09":                       "the widget has a kind of chart that does not exist, and cannot be stored now",
	"Feature/Ai/AiChatStreamTest/test-a-delete-pauses-the-stream-with-an-approval-request-fa69a2-01":                                     "the person reads the name of what goes away, not the words of the model",
	"Feature/Ai/AiChatStreamTest/test-a-rejection-carries-its-reason-back-to-the-model-41e260-01":                                        "the person reads the name of what goes away, not the words of the model",
	"Feature/Ai/AiChatStreamTest/test-a-rejection-carries-its-reason-back-to-the-model-41e260-02":                                        "what waits for the person is stored in another way",
	"Feature/Ai/AiChatStreamTest/test-a-tool-call-streams-its-name-input-and-output-3534cf-01":                                           "what a tool gives is an object, where the studio finds what changed, and each answer of the model is a message",
	"Feature/Ai/AiChatStreamTest/test-a-tool-result-carries-the-affected-ulid-feaa16-01":                                                 "what a tool gives is an object, where the studio finds what changed, and each answer of the model is a message",
	"Feature/Ai/AiChatStreamTest/test-approving-a-pending-call-resumes-the-same-conversation-830e91-01":                                  "the person reads the name of what goes away, not the words of the model",
	"Feature/Ai/AiChatStreamTest/test-approving-a-pending-call-resumes-the-same-conversation-830e91-02":                                  "what waits for the person is stored in another way",
	"Feature/Ai/EmbedAssistantEndpointTest/test-a-token-for-another-dashboard-cannot-ask-this-one-01823d-01":                             "a token that was tried at another dashboard was used, and whoever made it can see that",
	"Feature/BusinessKitTest/test-reviewed-notes-are-saved-and-rendered-unchanged-without-inventing-a-source-2afebb-03":                  "PHP cut the number at 14 digits",
	"Feature/BusinessKitTest/test-sales-respects-the-explicit-status-mapping-and-currency-and-all-cards-render-ffb214-02":                "PHP cut the number at 14 digits",
	"Feature/BusinessSampleTest/test-role-validation-and-sqlite-policy-apply-to-business-profile-1a4d40-02":                              "the only example is the one of a small business",
	"Feature/CachePolicyTest/test-an-invalid-policy-is-refused-with-the-offending-field-364b54-03":                                       "what is wrong with a schedule is said in the same words everywhere",
	"Feature/CacheWarmupTest/test-an-editor-can-warm-a-dashboard-on-demand-82dc28-02":                                                    "an answer made ahead of people is not a visit that waited for it",
	"Feature/ClickHouseDataSourceTest/test-test-connection-pings-version-and-then-select-one-c1abc0-01":                                  "PHP went on after a host that does not exist, because the test answered for the server",
	"Feature/CollectionTest/test-list-endpoints-filter-by-collection-and-default-to-everything-2375ab-14":                                "of two changed in the same second, the one created last comes first",
	"Feature/CollectionTest/test-list-endpoints-filter-by-collection-and-default-to-everything-2375ab-17":                                "of two changed in the same second, the one created last comes first",
	"Feature/ConnectionTestErrorTest/test-a-working-connector-is-unchanged-3a28b1-01":                                                    "PHP forgot who tested a connection",
	"Feature/CsvUploadTest/test-payload-validation-and-editor-gate-8fe1f1-01":                                                            "PHP answered with the pattern of the name",
	"Feature/CsvUploadTest/test-payload-validation-and-editor-gate-8fe1f1-02":                                                            "PHP answered with the pattern of the name",
	"Feature/CsvUploadTest/test-payload-validation-and-editor-gate-8fe1f1-05":                                                            "what is wrong with a spreadsheet is said in the same words in both routes",
	"Feature/CsvUploadTest/test-row-cap-rolls-the-whole-import-back-2b34ab-01":                                                           "what is wrong with a spreadsheet is said in the same words in both routes",
	"Feature/CsvUploadTest/test-semicolon-delimiter-is-sniffed-and-headers-are-slugified-d1a74b-01":                                      "the names of the columns are stored with their accents as they are, not as \\u escapes",
	"Feature/DashboardFieldBindingTest/test-public-link-uses-published-field-filters-and-rejects-values-that-are-not-objects-e64750-03":  "every problem with a parameter is told in the same words",
	"Feature/DashboardPublishTest/test-publishing-an-invalid-draft-reports-every-issue-at-once-593117-01":                                "the problems of a card come in the order of the names of the filters",
	"Feature/DashboardPublishTest/test-republishing-unchanged-content-dedups-and-creates-no-new-version-9f476f-02":                       "the version was stored by PHP, with another hash",
	"Feature/DashboardPublishTest/test-show-falls-back-to-the-draft-while-nothing-is-published-c500e4-02":                                "PHP showed the draft to readers, and then refused each card of it",
	"Feature/DashboardPublishTest/test-show-serves-the-published-document-and-mode-draft-the-live-draft-51ccbd-04":                       "that somebody just looked is in the cache, which the recording does not have",
	"Feature/DashboardSubscriptionTest/test-bad-emails-and-oversized-lists-are-rejected-caa583-03":                                       "a subscription may leave every hour",
	"Feature/DashboardSubscriptionTest/test-inconsistent-cadences-report-the-offending-field-c11649-01":                                  "what is wrong with a schedule is said in the same words everywhere",
	"Feature/DashboardSubscriptionTest/test-inconsistent-cadences-report-the-offending-field-c11649-02":                                  "what is wrong with a schedule is said in the same words everywhere",
	"Feature/DashboardSubscriptionTest/test-inconsistent-cadences-report-the-offending-field-c11649-03":                                  "what is wrong with a schedule is said in the same words everywhere",
	"Feature/DashboardSubscriptionTest/test-monthday-beyond-28-is-clamped-on-write-f71242-01":                                            "the 31st is the last day of a shorter month, and PHP made it the 28th of every month",
	"Feature/DashboardTest/test-layout-is-sanitized-aa8518-02":                                                                           "PHP let a card go over the edge of the page",
	"Feature/DashboardTest/test-layout-is-sanitized-aa8518-03":                                                                           "PHP let a card go over the edge of the page",
	"Feature/DashboardTest/test-tabs-are-normalized-and-capped-1eece6-02":                                                                "PHP threw away the tabs over the limit without a word",
	"Feature/DataAgeAlertTest/test-effective-partial-conditions-reject-negative-age-and-nonfinite-limits-f9e095-01":                      "PHP did not say which field was wrong",
	"Feature/DataAgeAlertTest/test-effective-partial-conditions-reject-negative-age-and-nonfinite-limits-f9e095-02":                      "PHP did not say which field was wrong",
	"Feature/DataAgeAlertTest/test-effective-partial-conditions-reject-negative-age-and-nonfinite-limits-f9e095-03":                      "PHP gave the rule the name of a class",
	"Feature/DataAgeAlertTest/test-effective-partial-conditions-reject-negative-age-and-nonfinite-limits-f9e095-05":                      "PHP did not say which field was wrong",
	"Feature/DataAgeAlertTest/test-effective-partial-conditions-reject-negative-age-and-nonfinite-limits-f9e095-07":                      "PHP did not say which field was wrong",
	"Feature/DataSourceTest/test-test-endpoint-returns-steps-for-sqlite-fixture-88784d-01":                                               "PHP forgot who tested a connection",
	"Feature/DatasetMaterializationTest/test-a-dataset-and-the-store-holding-it-purge-in-either-order-f76262-05":                         "copies are in no data source that people could read or delete",
	"Feature/DatasetMaterializationTest/test-a-dataset-and-the-store-holding-it-purge-in-either-order-f76262-06":                         "copies are in no data source that people could read or delete",
	"Feature/DatasetMaterializationTest/test-a-dataset-with-a-required-parameter-is-refused-49fe63-02":                                   "PHP forgot when a run failed",
	"Feature/DatasetMaterializationTest/test-a-failed-run-reports-the-failure-and-stops-routing-2d1313-03":                               "an administrator reads what the database said, and a run that failed has no rows",
	"Feature/DatasetMaterializationTest/test-destroying-the-managed-store-invalidates-every-materialization-02ad00-03":                   "copies are in no data source that people could read or delete",
	"Feature/DatasetMaterializationTest/test-destroying-the-managed-store-invalidates-every-materialization-02ad00-04":                   "copies are in no data source that people could read or delete",
	"Feature/DatasetMaterializationTest/test-materialization-can-be-switched-off-at-the-instance-level-9a6f85-02":                        "PHP wrote in the model that a run failed, when the server does not make copies",
	"Feature/DatasetMaterializationTest/test-purging-a-connection-drops-the-tables-of-the-models-it-cascades-8cb36b-03":                  "a copy goes away with its data source, before somebody erases it",
	"Feature/DatasetMaterializationTest/test-the-row-cap-refuses-the-run-and-keeps-the-previous-table-5c8b22-03":                         "a run that failed has no rows",
	"Feature/DatasetRollupTest/test-a-failed-rebuild-is-reported-and-stops-the-routing-83140d-03":                                        "an administrator reads what the database said, and a run that failed has no rows",
	"Feature/DatasetTest/test-definition-edit-bumps-version-and-hash-but-cosmetic-edits-do-not-580f78-04":                                "the model was stored by PHP, with a key for the schema it does not have",
	"Feature/DemoSessionTest/test-external-side-effects-and-alternate-authentication-channels-are-refused-6051f2-03":                     "PHP counted what the demonstration refuses",
	"Feature/DemoSessionTest/test-external-side-effects-and-alternate-authentication-channels-are-refused-6051f2-09":                     "PHP counted what the demonstration refuses",
	"Feature/DemoSessionTest/test-mode-is-opt-in-and-turning-it-off-does-not-upgrade-temporary-users-to-normal-accounts-05f137-01":       "there is no server where the demonstration cannot run",
	"Feature/DrillDownTest/test-embed-keeps-filter-mode-but-strips-navigation-modes-6a7c1b-02":                                           "PHP kept the values that a click would send, and there is no click",
	"Feature/DrillDownTest/test-pivot-block-carries-per-depth-axis-key-names-470827-01":                                                  "PHP put the columns of a pivot in the order of the first row that has each",
	"Feature/EmbedTest/test-cors-echoes-only-allowed-origins-d62267-02":                                                                  "that somebody just looked is in the cache, which the recording does not have",
	"Feature/EmbedTest/test-integration-rejects-incomplete-coverage-duplicates-and-stale-publications-96f57f-01":                         "PHP did not say what was wrong",
	"Feature/EmbedTest/test-integration-rejects-incomplete-coverage-duplicates-and-stale-publications-96f57f-03":                         "PHP did not say what was wrong",
	"Feature/EmbedTest/test-integration-rejects-incomplete-coverage-duplicates-and-stale-publications-96f57f-05":                         "PHP did not say what was wrong",
	"Feature/EmbedTest/test-issue-endpoint-then-dashboard-bootstrap-and-frozen-render-c9fb08-03":                                         "that somebody just looked is in the cache, which the recording does not have",
	"Feature/EmbedTest/test-issuing-for-an-unpublished-dashboard-is-a-409-658143-01":                                                     "a dashboard that is not published is told in the same words",
	"Feature/ExternalRowDelegationTest/test-deleted-sources-refuse-previously-usable-credentials-86c069-04":                              "what the rules about rows do not allow is refused in the same words",
	"Feature/ExternalRowDelegationTest/test-missing-frozen-widget-entries-fail-closed-instead-of-returning-partial-metadata-fd40f7-03":   "what the rules about rows do not allow is refused in the same words",
	"Feature/ExternalRowDelegationTest/test-missing-frozen-widget-entries-fail-closed-instead-of-returning-partial-metadata-fd40f7-05":   "what the rules about rows do not allow is refused in the same words",
	"Feature/GovernanceTest/test-a-scope-refuses-more-pins-than-it-can-show-9bae7e-13":                                                   "PHP did not say what was wrong",
	"Feature/GovernanceTest/test-a-widget-cannot-be-verified-7dad6f-01":                                                                  "PHP did not say what was wrong",
	"Feature/GovernanceTest/test-list-pages-do-not-issue-a-query-per-card-fe848e-15":                                                     "of two changed in the same second, the one created last comes first",
	"Feature/GovernanceTest/test-list-pages-do-not-issue-a-query-per-card-fe848e-16":                                                     "of two changed in the same second, the one created last comes first",
	"Feature/GovernanceTest/test-list-pages-do-not-issue-a-query-per-card-fe848e-17":                                                     "of two changed in the same second, the one created last comes first",
	"Feature/GovernanceTest/test-list-pages-do-not-issue-a-query-per-card-fe848e-18":                                                     "of two changed in the same second, the one created last comes first",
	"Feature/GovernanceTest/test-publishing-a-new-version-expires-the-badge-without-erasing-it-8d3bb6-03":                                "the version was stored by PHP, with another hash",
	"Feature/GovernanceTest/test-publishing-a-new-version-expires-the-badge-without-erasing-it-8d3bb6-07":                                "that somebody just looked is in the cache, which the recording does not have",
	"Feature/Mcp/McpGatewayTest/test-a-destructive-tool-still-needs-the-confirm-flag-c7b791-01":                                          "the same words for every tool that takes something away",
	"Feature/Mcp/McpGatewayTest/test-a-granted-destructive-tool-is-reachable-d2bf76-01":                                                  "an agent is told that it may also be something this person does not see",
	"Feature/Mcp/McpGatewayTest/test-a-token-cannot-see-another-organizations-resources-0eb0c1-01":                                       "an agent is told that it may also be something this person does not see",
	"Feature/Mcp/McpTokenApiTest/test-an-allowlist-is-stored-and-validated-0bfd4b-02":                                                    "the list has the tools that PHP did not have",
	"Feature/Mcp/McpTokenApiTest/test-the-config-endpoint-describes-the-connection-87aac3-01":                                            "the recording ran at another address",
	"Feature/Mcp/McpTokenApiTest/test-the-tool-catalog-marks-what-is-grantable-by-default-62ca3c-01":                                     "the descriptions say what the tools do here",
	"Feature/MetricsEndpointTest/test-a-configured-token-is-the-only-way-in-a2f15c-01":                                                   "nothing of the metrics is kept by anybody on the way, not even a refusal",
	"Feature/MetricsEndpointTest/test-a-configured-token-is-the-only-way-in-a2f15c-02":                                                   "nothing of the metrics is kept by anybody on the way, not even a refusal",
	"Feature/MetricsEndpointTest/test-metrics-are-disabled-by-default-and-the-route-answers-404-29b4a8-01":                               "nothing of the metrics is kept by anybody on the way, not even a refusal",
	"Feature/MetricsEndpointTest/test-without-a-token-only-trusted-addresses-may-scrape-3c6ece-01":                                       "Go also tells of its own memory, and has no version of PHP",
	"Feature/MetricsEndpointTest/test-without-a-token-only-trusted-addresses-may-scrape-3c6ece-02":                                       "nothing of the metrics is kept by anybody on the way, not even a refusal",
	"Feature/ModelWidgetRenderTest/test-param-filter-narrows-rows-a61de8-03":                                                             "every problem with a parameter is told in the same words",
	"Feature/OnboardingTest/test-sample-data-creates-a-real-working-dashboard-2f814f-01":                                                 "the only example is the one of a small business",
	"Feature/OnboardingTest/test-sample-data-demonstrates-drill-down-0d85c3-01":                                                          "the only example is the one of a small business",
	"Feature/OnboardingTest/test-sample-data-indexes-the-browse-catalog-immediately-b62649-01":                                           "the only example is the one of a small business",
	"Feature/OnboardingTest/test-sample-data-is-idempotent-a15c61-01":                                                                    "the only example is the one of a small business",
	"Feature/OnboardingTest/test-sample-data-is-idempotent-a15c61-02":                                                                    "the only example is the one of a small business",
	"Feature/OnboardingTest/test-sample-data-lands-in-the-callers-organization-only-7f2520-01":                                           "the only example is the one of a small business",
	"Feature/OnboardingTest/test-sample-data-ticks-the-connect-step-and-reports-the-snapshot-76edd5-01":                                  "the only example is the one of a small business",
	"Feature/OnboardingTest/test-sample-data-ticks-the-connect-step-and-reports-the-snapshot-76edd5-02":                                  "the only example is the one of a small business",
	"Feature/OperationalMonitoringTest/test-deleted-organizations-and-inactive-accounts-cannot-monitor-357bbc-03":                        "every route says it with the same words",
	"Feature/PeriodGoalTest/test-empty-sum-is-unavailable-while-an-actual-zero-is-renderable-191648-02":                                  "nothing was sold in a period without rows, and the gauge of its goal says so",
	"Feature/PeriodGoalTest/test-goal-validation-refuses-ambiguous-periods-dimensions-and-non-date-fields-4627fd-14":                     "the metrics are not a list, and that is said first",
	"Feature/PivotWidgetRenderTest/test-param-filter-narrows-the-pivot-8ef757-01":                                                        "PHP put the columns of a pivot in the order of the first row that has each",
	"Feature/PivotWidgetRenderTest/test-pivot-renders-summed-cells-and-totals-from-one-flat-query-e768ba-01":                             "PHP put the columns of a pivot in the order of the first row that has each",
	"Feature/PivotWidgetRenderTest/test-second-render-hits-the-cache-99fea4-01":                                                          "PHP put the columns of a pivot in the order of the first row that has each",
	"Feature/PublicLinkTest/test-bootstrap-serves-the-published-snapshot-and-sets-the-org-context-00ae8d-03":                             "that somebody just looked is in the cache, which the recording does not have",
	"Feature/QueryRunHistoryTest/test-the-stored-driver-error-honours-the-expose-switch-2bd82b-01":                                       "why it failed is written with the query, and the recording does not have it",
	"Feature/QueryRunHistoryTest/test-the-stored-driver-error-honours-the-expose-switch-2bd82b-02":                                       "why it failed is written with the query, and the recording does not have it",
	"Feature/ReaderNotesTest/test-authoring-limits-reader-text-and-allows-clearing-it-7b7bb7-05":                                         "notes with nothing in them are not stored",
	"Feature/ResourcePermissionTest/test-deleting-a-widget-does-not-rewrite-a-read-only-dashboard-6ae0fe-02":                             "PHP did not say what could not be changed",
	"Feature/RouteAuthenticationTest/test-every-role-restricted-route-rejects-a-viewer-de29c0-41":                                        "it takes an administrator, and PHP asked for an editor first",
	"Feature/RowPolicyApiTest/test-preview-cannot-grant-resource-access-or-select-foreign-inactive-people-267079-03":                     "truncatedCells was 0 instead of false when nothing was read",
	"Feature/RowPolicyApiTest/test-preview-combines-direct-and-group-grants-and-explains-empty-and-admin-results-c1a29f-07":              "without rows, PHP called every column a text",
	"Feature/SamlSsoTest/test-an-encrypted-assertion-is-decrypted-and-validated-393d4e-01":                                               "the private key is encrypted with the APP_KEY of the recording",
	"Feature/SamlSsoTest/test-sso-never-rewrites-a-role-an-admin-granted-by-hand-5c565a-01":                                              "PHP wrote the id of the provider in a membership made by hand",
	"Feature/ScimProvisioningTest/test-deprovisioning-revokes-every-session-and-token-but-keeps-the-content-916afb-02":                   "PHP also deleted its cookie sessions, which this server does not have",
	"Feature/ScopedBrowseTest/test-preview-and-profile-cache-are-scoped-for-two-people-and-current-assignments-a44843-06":                "without rows, PHP called every column a text",
	"Feature/ScopedDeliveryTest/test-old-readings-are-hidden-from-other-people-and-after-scope-changes-061751-02":                        "PHP wrote the hash of the access that the number was read with",
	"Feature/ScopedUploadsTest/test-import-preview-replacement-and-history-require-admin-even-with-a-previously-issued-review-1cecb8-07": "the review was signed with the key of the recording",
	"Feature/ScopedUploadsTest/test-import-preview-replacement-and-history-require-admin-even-with-a-previously-issued-review-1cecb8-08": "the review was signed with the key of the recording",
	"Feature/ScopedUploadsTest/test-imports-cannot-claim-or-overwrite-acceleration-tables-through-either-api-or-the-importer-c7f312-02":  "PHP answered with the pattern of the name",
	"Feature/ScopedUploadsTest/test-imports-cannot-claim-or-overwrite-acceleration-tables-through-either-api-or-the-importer-c7f312-03":  "PHP answered with the pattern of the name",
	"Feature/ScopedUploadsTest/test-imports-cannot-claim-or-overwrite-acceleration-tables-through-either-api-or-the-importer-c7f312-04":  "PHP answered with the pattern of the name",
	"Feature/ScopedUploadsTest/test-imports-cannot-claim-or-overwrite-acceleration-tables-through-either-api-or-the-importer-c7f312-05":  "PHP answered with the pattern of the name",
	"Feature/ScopedUploadsTest/test-xlsx-replacement-retains-reviewed-table-restrictions-40815b-03":                                      "the review was signed with the key of the recording",
	"Feature/SemanticCode/ModelRoundTripTest/test-export-import-export-is-identical-and-renders-the-same-numbers-7e44aa-02":              "PHP put the columns of a pivot in the order of the first row that has each",
	"Feature/SemanticCode/ModelRoundTripTest/test-export-import-export-is-identical-and-renders-the-same-numbers-7e44aa-05":              "PHP put the columns of a pivot in the order of the first row that has each",
	"Feature/SemanticCode/SemanticCodeApiTest/test-import-is-admin-only-and-applies-the-archive-e91a4c-02":                               "the model was stored by PHP, with a key for the schema it does not have",
	"Feature/SessionAndSharingTest/test-dashboard-sharing-can-be-opened-restricted-to-origins-and-closed-c0071a-02":                      "PHP answered with the pattern of the address",
	"Feature/SolutionPackageTest/test-complete-graph-round-trip-renders-in-a-different-organization-and-is-idempotent-ae4bb0-13":         "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-complete-graph-round-trip-renders-in-a-different-organization-and-is-idempotent-ae4bb0-14":         "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-local-edits-and-stale-reviews-cannot-be-overwritten-89244a-06":                                     "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-local-edits-and-stale-reviews-cannot-be-overwritten-89244a-08":                                     "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-renaming-origin-content-preserves-package-identities-and-updates-the-installation-a15fba-06":       "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-renaming-origin-content-preserves-package-identities-and-updates-the-installation-a15fba-07":       "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-upgrades-update-owned-resources-and-leave-absent-ones-unmanaged-c9a226-06":                         "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-upgrades-update-owned-resources-and-leave-absent-ones-unmanaged-c9a226-07":                         "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-upgrades-update-owned-resources-and-leave-absent-ones-unmanaged-c9a226-08":                         "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SolutionPackageTest/test-upgrades-update-owned-resources-and-leave-absent-ones-unmanaged-c9a226-09":                         "PHP installed what is there, and remembered it by hashes of its own",
	"Feature/SpreadsheetUploadTest/test-full-file-types-and-explicit-type-errors-do-not-replace-previous-data-9e3f1d-02":                 "the review was signed with the key of the recording",
	"Feature/SpreadsheetUploadTest/test-review-is-bound-to-file-table-types-and-previous-import-revision-8947b6-05":                      "the review was signed with the key of the recording",
	"Feature/SpreadsheetUploadTest/test-review-is-bound-to-file-table-types-and-previous-import-revision-8947b6-10":                      "the review was signed with the key of the recording",
	"Feature/SpreadsheetUploadTest/test-uncalculated-formulas-errors-extra-cells-and-oversized-archives-are-rejected-9c7e42-05":          "it is not too large, it is invalid",
	"Feature/SpreadsheetUploadTest/test-xlsx-sheet-selection-dates-text-ids-and-history-are-real-5f5871-02":                              "the review was signed with the key of the recording",
	"Feature/SqlSnippetTest/test-names-are-unique-per-organization-8e6ff6-02":                                                            "the rule did not say in which organization the name is unique",
	"Feature/SqlSnippetTest/test-names-are-unique-per-organization-8e6ff6-05":                                                            "the rule did not say in which organization the name is unique",
	"Feature/TableMetadataTest/test-a-connection-the-member-cannot-see-is-a-404-47ec65-02":                                               "an object with nothing in it was a list",
	"Feature/TableMetadataTest/test-a-model-created-from-a-table-starts-from-the-metadata-3981cd-02":                                     "the model is stored with its accents as they are, not as \\u escapes",
	"Feature/TableMetadataTest/test-a-non-admin-may-read-the-map-but-never-write-it-9509c2-02":                                           "an object with nothing in it was a list",
	"Feature/TableMetadataTest/test-a-vanished-column-is-orphaned-and-keeps-its-label-when-it-returns-1064e1-03":                         "an object with nothing in it was a list",
	"Feature/TimelineRenderTest/test-publishing-does-not-freeze-the-dashboard-timeline-selection-b8ae50-02":                              "choosing the timelines is not a change to publish, and PHP said it was",
	"Feature/TimelineRenderTest/test-publishing-does-not-freeze-the-dashboard-timeline-selection-b8ae50-03":                              "the version was stored by PHP, with another hash",
	"Feature/TimelineTest/test-a-dashboard-stores-which-timelines-it-shows-2eafb0-02":                                                    "choosing the timelines is not a change to publish, and PHP said it was",
	"Feature/TimelineTest/test-deleting-a-timeline-takes-its-events-to-the-trash-and-restore-brings-both-back-cae0c9-03":                 "PHP forgot who deleted the events",
	"Feature/TimelineTest/test-restoring-a-timeline-leaves-an-individually-deleted-event-deleted-99ef8a-03":                              "PHP forgot who deleted the events",
	"Feature/UsageAnalyticsTest/test-a-broken-events-table-never-reaches-the-caller-4eff77-01":                                           "the recorded test had no table for the events",
	"Feature/UsageAnalyticsTest/test-repeated-views-inside-the-window-count-once-but-renders-do-not-b2144a-02":                           "that somebody just looked is in the cache, which the recording does not have",
	"Feature/UsageAnalyticsTest/test-repeated-views-inside-the-window-count-once-but-renders-do-not-b2144a-03":                           "that somebody just looked is in the cache, which the recording does not have",
	"Feature/WidgetAlertPreviewTest/test-unknown-column-name-and-incomparable-periods-return-actionable-outcomes-072cc2-01":              "the column of a number names it too, so that an alert outlives a new label",
	"Feature/WidgetAlertPreviewTest/test-incomplete-or-nonfinite-conditions-are-rejected-before-rendering-562ee8-02":                     "PHP gave the rule the name of a class",
	"Feature/WidgetAlertPreviewTest/test-incomplete-or-nonfinite-conditions-are-rejected-before-rendering-562ee8-03":                     "an alert may count the rows",
	"Feature/WidgetAlertTest/test-bad-operator-aggregation-and-emails-are-rejected-3cc2c4-02":                                            "an alert may count the rows",
	"Feature/WidgetRenderTest/test-select-param-outside-options-is-rejected-d872ac-01":                                                   "every problem with a parameter is told in the same words",
	"Feature/WidgetTest/test-index-filters-by-kind-and-search-c8f843-03":                                                                 "of two changed in the same second, the one created last comes first",
	"Feature/WidgetTest/test-pivot-kind-requires-a-dataset-and-saves-with-one-22872d-02":                                                 "a pivot is stored in its full form",

	"Feature/DatasetRollupTest/test-a-query-the-rollup-cannot-prove-falls-back-to-the-source-with-data-set-ordering-by-a-re-derived-average--f57b08-04": "an average is made of its sum and its count in the query, so it can be ordered by",
	"Feature/PivotWidgetRenderTest/test-count-distinct-totals-are-null-with-a-warning-577e9e-01":                                                        "the totals that the cells do not add up to are asked for",

	"Feature/UserLlmKeyTest/test-index-lists-every-supported-provider-even-when-unconfigured-3db982-01":          "there are more providers, and an account may have an address",
	"Feature/Ai/EmbedAssistantEndpointTest/test-a-public-link-with-the-flag-answers-and-reports-usage-268683-01": "a link is counted apart from an embed",
	"Feature/Ai/EmbedAssistantEndpointTest/test-a-cap-of-zero-means-uncapped-c84d91-01":                          "a visitor does not read how much was asked when nothing limits it",
	"Feature/Ai/OrgLlmKeyTest/test-an-admin-sees-one-entry-per-provider-and-the-months-usage-12865c-01":          "there are more providers, and an account may have an address",
	"Feature/Ai/OrgLlmKeyTest/test-a-model-only-row-does-not-count-as-a-configured-key-d9a81b-01":                "there are more providers, and an account may have an address",
	"Feature/Ai/OrgLlmKeyTest/test-the-key-is-stored-encrypted-and-only-its-suffix-comes-back-a36ca7-01":         "there are more providers, and an account may have an address",
	"Feature/UserLlmKeyTest/test-delete-removes-the-stored-key-0d77f3-03":                                        "there are more providers, and an account may have an address",
	"Feature/UserLlmKeyTest/test-storing-a-key-returns-only-its-suffix-and-never-the-key-bcd815-02":              "there are more providers, and an account may have an address",
	"Feature/UserLlmKeyTest/test-unknown-provider-is-rejected-on-every-verb-4d5ff5-01":                           "anthropic is a provider now",
	"Feature/UserLlmKeyTest/test-unknown-provider-is-rejected-on-every-verb-4d5ff5-02":                           "anthropic is a provider now",
	"Feature/UserLlmKeyTest/test-unknown-provider-is-rejected-on-every-verb-4d5ff5-03":                           "anthropic is a provider now",
	"Feature/Ai/AiChatTest/test-an-unsupported-provider-is-rejected-13f26b-01":                                   "anthropic is a provider now",
	"Feature/UserLlmKeyTest/test-keys-are-scoped-to-the-user-not-the-organization-59a256-02":                     "there are more providers, and an account may have an address",
	"Feature/Ai/OrgLlmKeyTest/test-an-unknown-provider-is-refused-with-the-supported-list-0807ba-01":             "anthropic is a provider now",
}

// waiting lists the tests that need something still to be ported.
var waiting = map[string]string{}

const since = "PHP did not have it"

// unrecorded routes answer what no recording can repeat. Their tests are in tests/feature.
var unrecorded = map[string]string{
	"PUT /api/v1/mcp/config":                             since,
	"GET /api/v1/mcp/authorization":                      since,
	"POST /api/v1/mcp/authorization":                     since,
	"GET /api/v1/ai/assistant":                           since,
	"GET /api/v1/ai/studies":                             since,
	"POST /api/v1/ai/studies":                            since,
	"GET /api/v1/ai/studies/{}":                          since,
	"DELETE /api/v1/ai/studies/{}":                       since,
	"POST /api/v1/ai/studies/{}/start":                   since,
	"POST /api/v1/ai/studies/{}/stop":                    since,
	"GET /api/v1/ai/studies/{}/file":                     since,
	"GET /api/v1/ai/settings":                            since,
	"PUT /api/v1/ai/settings":                            since,
	"GET /api/v1/ai/usage":                               since,
	"GET /api/v1/ai/reviews":                             since,
	"GET /api/v1/ai/reviews/{}":                          since,
	"POST /api/v1/ai/org-keys/{}/test":                   since,
	"POST /api/v1/me/llm-keys/{}/test":                   since,
	"PUT /api/v1/ai/conversations/{}/messages/{}/rating": since,

	"GET /api/v1/organizations/members/{}/attributes":   since,
	"PUT /api/v1/organizations/members/{}/attributes":   since,
	"GET /api/v1/organizations/current/attributes":      since,
	"DELETE /api/v1/organizations/current/row-security": since,
	"PUT /api/v1/datasources/{}/row-policy/protection":  since,

	"OPTIONS /api/embed/v1/{}":       "no test of PHP asks what a browser asks first",
	"GET /api/v1/auth/oidc/redirect": "the state and the nonce are other ones each time",
	"GET /api/v1/auth/saml/{}/login": "the request is another one each time",
	"GET /api/v1/auth/oidc/callback": "it depends on a provider and on the browser that started",

	"POST /api/v1/auth/passkey/question":                    since,
	"POST /api/v1/auth/passkey":                             since,
	"GET /api/v1/me/passkeys":                               since,
	"POST /api/v1/me/passkeys":                              since,
	"POST /api/v1/me/passkeys/question":                     since,
	"DELETE /api/v1/me/passkeys/{}":                         since,
	"POST /api/v1/auth/login/code":                          since,
	"POST /api/v1/me/second-factor":                         since,
	"POST /api/v1/me/second-factor/confirm":                 since,
	"POST /api/v1/me/second-factor/remove":                  since,
	"POST /api/v1/me/second-factor/recovery-codes":          since,
	"GET /api/v1/organizations/members/{}/second-factor":    since,
	"DELETE /api/v1/organizations/members/{}/second-factor": since,
	"GET /api/v1/organizations/current/sign-in-rules":       since,
	"PUT /api/v1/organizations/current/sign-in-rules":       since,
	"GET /api/v1/auth/social/{}/redirect":                   since,
	"GET /api/v1/auth/social/{}/callback":                   since,
	"POST /api/v1/auth/password/forgot":                     since,
	"POST /api/v1/auth/password/reset":                      since,
	"GET /api/v1/me/account":                                since,
	"PUT /api/v1/me/password":                               since,
	"GET /api/v1/me/sessions":                               since,
	"DELETE /api/v1/me/sessions":                            since,
	"DELETE /api/v1/me/sessions/{}":                         since,
	"GET /api/v1/me/sign-ins":                               since,
	"GET /api/v1/organizations/current/sign-ins":            since,
	"GET /api/v1/organizations/members/{}/sessions":         since,
	"GET /api/v1/organizations/current/api-keys":            since,
	"POST /api/v1/organizations/current/api-keys":           since,
	"GET /api/v1/organizations/current/api-keys/{}/opened":  since,
	"DELETE /api/v1/organizations/current/api-keys/{}":      since,
	"DELETE /api/v1/organizations/members/{}/sessions":      since,
	"DELETE /api/v1/organizations/members/{}/sessions/{}":   since,

	"GET /api/v1/customers":                 since,
	"POST /api/v1/customers":                since,
	"GET /api/v1/customers/{}":              since,
	"PATCH /api/v1/customers/{}":            since,
	"DELETE /api/v1/customers/{}":           since,
	"POST /api/v1/customers/{}/archive":     since,
	"POST /api/v1/customers/{}/reopen":      since,
	"POST /api/v1/customers/{}/resume":      since,
	"PUT /api/v1/customers/{}/team":         since,
	"POST /api/v1/customers/{}/people":      since,
	"DELETE /api/v1/customers/{}/people/{}": since,

	"POST /api/v1/organizations/current/pictures":     since,
	"GET /api/v1/organizations/current/brand":         since,
	"PUT /api/v1/organizations/current/brand":         since,
	"POST /api/v1/organizations/current/brand/files":  since,
	"GET /api/v1/organizations/current/themes":        since,
	"POST /api/v1/organizations/current/themes":       since,
	"POST /api/v1/organizations/current/themes/check": since,
	"PUT /api/v1/organizations/current/themes/{}":     since,
	"DELETE /api/v1/organizations/current/themes/{}":  since,
	"GET /api/public/v1/brand/{}":                     since,
	"GET /api/public/v1/places/{}":                    since,

	"GET /api/v1/lake":                             since,
	"GET /api/v1/lake/datasources/{}/table":        since,
	"GET /api/v1/lake/datasources/{}/pace":         since,
	"PUT /api/v1/lake/datasources/{}/pace":         since,
	"GET /api/v1/lake/tables":                      since,
	"POST /api/v1/lake/tables":                     since,
	"GET /api/v1/lake/tables/{}":                   since,
	"PUT /api/v1/lake/tables/{}":                   since,
	"DELETE /api/v1/lake/tables/{}":                since,
	"GET /api/v1/lake/tables/{}/runs":              since,
	"POST /api/v1/lake/tables/{}/runs":             since,
	"POST /api/v1/lake/tables/{}/runs/{}/cancel":   since,
	"POST /api/v1/lake/tables/{}/runs/{}/publish":  since,
	"POST /api/v1/lake/tables/{}/runs/{}/discard":  since,
	"GET /api/v1/dashboards/{}/pictures/{}":        since,
	"GET /api/embed/v1/dashboards/{}/pictures/{}":  since,
	"GET /api/public/v1/dashboards/{}/pictures/{}": since,

	"GET /api/v1/dashboards/{}/filters/{}/options":        since,
	"GET /api/embed/v1/dashboards/{}/filters/{}/options":  since,
	"GET /api/public/v1/dashboards/{}/filters/{}/options": since,
	"PUT /api/v1/dashboards/{}/chosen-filters":            since,
	"DELETE /api/v1/dashboards/{}/chosen-filters":         since,
	"GET /api/v1/widgets/{}/summary":                      since,
	"GET /api/embed/v1/widgets/{}/summary":                since,
	"GET /api/v1/widgets/{}/question":                     since,
	"GET /api/public/v1/dashboards/{}/widgets/{}/summary": since,
	"POST /api/v1/widgets/{}/exports":                     since,
	"POST /api/v1/dashboards/{}/exports":                  since,
	"POST /api/v1/widgets/preview/report":                 since,
	"POST /api/public/v1/dashboards/{}/exports":           since,
	"GET /api/public/v1/dashboards/{}/exports/{}":         since,
	"GET /api/public/v1/dashboards/{}/exports/{}/file":    since,
	"POST /api/embed/v1/exports":                          since,
	"GET /api/embed/v1/exports/{}":                        since,
	"GET /api/embed/v1/exports/{}/file":                   since,
	"POST /api/v1/dashboards/{}/subscriptions/{}/send":    since,
	"GET /api/public/v1/pictures/{}":                      since,
	"GET /api/v1/exports":                                 since,
	"GET /api/v1/exports/{}":                              since,
	"GET /api/v1/exports/{}/file":                         since,
	"DELETE /api/v1/exports/{}":                           since,
	"POST /api/v1/exports/{}/close":                       since,
	"GET /api/v1/widgets/{}/closed-reports":               since,
	"GET /api/v1/widgets/{}/closed-reports/{}/file":       since,
	"DELETE /api/v1/widgets/{}/closed-reports/{}":         since,

	"POST /api/v1/downloads":                       since,
	"GET /api/v1/dashboards/{}/public-links":       since,
	"POST /api/public/v1/dashboards/{}/unlock":     since,
	"POST /api/public/v1/dashboards/{}/visits":     since,
	"POST /api/embed/v1/downloads":                 since,
	"POST /api/public/v1/dashboards/{}/downloads":  since,
	"GET /api/v1/organizations/current/audit":      since,
	"GET /api/v1/organizations/current/audit/file": since,
	"GET /api/v1/datasets/{}/versions":             since,
	"GET /api/v1/datasets/{}/versions/{}":          since,
	"POST /api/v1/datasets/{}/versions/{}/restore": since,
	"GET /api/v1/widgets/{}/versions":              since,
	"GET /api/v1/widgets/{}/versions/{}":           since,
	"POST /api/v1/widgets/{}/versions/{}/restore":  since,
	"GET /api/v1/glossary":                         since,
	"GET /api/v1/goals":                            since,
	"POST /api/v1/goals":                           since,
	"POST /api/v1/goals/spreadsheet":               since,
	"GET /api/v1/goals/{}":                         since,
	"GET /api/v1/goals/{}/now":                     since,
	"PATCH /api/v1/goals/{}":                       since,
	"DELETE /api/v1/goals/{}":                      since,
	"PUT /api/v1/goals/{}/values":                  since,
	"GET /api/v1/letterheads":                      since,
	"POST /api/v1/letterheads":                     since,
	"PATCH /api/v1/letterheads/{}":                 since,
	"DELETE /api/v1/letterheads/{}":                since,
	"POST /api/v1/glossary":                        since,
	"PATCH /api/v1/glossary/{}":                    since,
	"DELETE /api/v1/glossary/{}":                   since,
	"GET /api/v1/questions/source":                 since,
	"GET /api/v1/questions/joins":                  since,
	"GET /api/v1/formulas/functions":               since,
	"POST /api/v1/formulas/check":                  since,
	"POST /api/v1/formulas/draft":                  since,

	"GET /api/v1/connectors":                         since,
	"GET /api/v1/connectors/accounts":                since,
	"POST /api/v1/connectors/accounts":               since,
	"DELETE /api/v1/connectors/accounts/{}":          since,
	"GET /api/v1/connectors/accounts/{}":             since,
	"PATCH /api/v1/connectors/accounts/{}":           since,
	"POST /api/v1/connectors/accounts/{}/cancel":     since,
	"POST /api/v1/connectors/accounts/{}/redo":       since,
	"GET /api/v1/connectors/accounts/{}/runs":        since,
	"POST /api/v1/connectors/accounts/{}/sync":       since,
	"GET /api/v1/connectors/apps":                    since,
	"DELETE /api/v1/connectors/apps/{}":              since,
	"PUT /api/v1/connectors/apps/{}":                 since,
	"GET /api/v1/connectors/connections":             since,
	"POST /api/v1/connectors/connections":            since,
	"DELETE /api/v1/connectors/connections/{}":       since,
	"PATCH /api/v1/connectors/connections/{}":        since,
	"GET /api/v1/connectors/connections/{}/accounts": since,
	"POST /api/v1/connectors/connections/{}/check":   since,
	"POST /api/v1/connectors/connections/{}/explore": since,
	"POST /api/v1/connectors/logins":                 since,
	"POST /api/v1/connectors/logins/finish":          since,
}

func TestPortedRoutesAnswerAsPHPDid(t *testing.T) {
	dir := reference.Dir(t)
	shapes := ported(t)
	cases := load(t, dir, shapes)

	covered := map[string]int{}
	for _, c := range cases {
		covered[shape(c.Request.Method, c.Route)]++
		t.Run(c.Name, func(t *testing.T) {
			if reason := cmp.Or(better[c.Name], unrecorded[shape(c.Request.Method, c.Route)]); reason != "" {
				t.Skip(reason)
			}
			for prefix, reason := range waiting {
				if strings.HasPrefix(c.Name, prefix) {
					t.Skip(reason)
				}
			}
			if tests.Server() != "" && strings.Contains(c.Name, "test-clock-skew-is-bounded-and-never-widens") {
				t.Skip("PostgreSQL does not store a number this big, which is what the case is about")
			}
			t.Parallel()
			c.dir = dir
			c.replay(t)
		})
	}
	t.Logf("%d cases, %d routes", len(cases), len(covered))
}

func ported(t *testing.T) map[string]bool {
	t.Helper()
	shapes := map[string]bool{}
	shapes[shape(http.MethodPost, "/mcp/v1")] = true // it answers every method
	for _, route := range tests.Routes(t) {
		for _, method := range route.Methods {
			channel, _, _ := strings.Cut(strings.TrimPrefix(route.URI, "/"), "/v1/")
			ours := slices.Contains([]string{"api", "api/embed", "api/public"}, channel) || strings.HasPrefix(route.URI, "/scim/v2/")
			if method != http.MethodHead && ours {
				shapes[shape(method, route.URI)] = true
			}
		}
	}

	return shapes
}

// start is the application as it was before the case.
func (c *recorded) start(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := tests.New(t, c.environment(t)).WithIP("127.0.0.1")
	if err := db.Transaction(client.Context(), func(ctx context.Context) error { return c.fill(t, ctx) }); err != nil {
		t.Fatal(err)
	}
	c.makeCopies(t, client)
	client.TravelTo(c.Now)
	if c.ClockFrozen {
		client.Freeze()
	}
	if c.Actor != nil && c.Request.Headers["authorization"] == nil {
		user := client.Find[models.User](c.Actor.ID)
		client = client.ActingAs(&user)
	}

	return client
}

func (c *recorded) replay(t *testing.T) {
	c.placeDatabases(t)
	c.sign(t)
	c.signSolution(t)
	c.sealChannels(t)
	c.sealKeys(t)
	client := c.start(t)
	c.answerOutside(t, client)
	c.answerAsModel(t, client)
	before := rows(t, client.Context())
	response := client.Do(c.request(t))
	if response.Status != c.Response.Status {
		t.Fatalf("status %d, PHP answered %d\n%s", response.Status, c.Response.Status, response.Body)
	}
	if location := response.Header.Get("Location"); location != "" {
		// A browser does not look at anything else.
		readable := func(address string) string { text, _ := url.PathUnescape(address); return c.comparable(text) }
		differ(t, "address", readable(fmt.Sprint(c.Response.Headers["location"])), readable(location))
		differ(t, "rows", c.recordedChanges(t, client.Context()), c.changes(before, rows(t, client.Context())))

		return
	}
	c.compareHeaders(t, response.Header)
	want := ""
	if c.Response.Body != nil {
		want = c.Response.Body.Value
	}
	if strings.HasSuffix(c.Route, "/ready") {
		want = strings.Replace(want, `"detail":"array"`, `"detail":"memory"`, 1)
		if tests.Server() != "" {
			want = strings.Replace(want, `"detail":"sqlite"`, `"detail":"pgsql"`, 1)
		}
	}
	if c.Response.Status != http.StatusNoContent && (c.Response.Body == nil || c.Response.Body.Kind != "binary") {
		want, got := alike(written(without(t, goneFields[shape(c.Request.Method, c.Route)], told(want))), written(without(t, newFields[shape(c.Request.Method, c.Route)], told(response.Body))))
		want, got = familiar(want, got)
		differ(t, "body", c.comparable(want), c.comparable(got))
	}
	differ(t, "rows", c.recordedChanges(t, client.Context()), c.changes(before, rows(t, client.Context())))
}

// headers a client or a proxy acts on. How many attempts are left is not one of them:
// the limits here refill little by little, not all at once.
var headers = []string{
	"Content-Type", "Content-Disposition", "Location", "Cache-Control", "Etag", "Www-Authenticate",
	"X-Ratelimit-Limit", "Content-Security-Policy", "Access-Control-Allow-Origin", "Mcp-Session-Id",
}

func (c *recorded) compareHeaders(t *testing.T, got http.Header) {
	t.Helper()
	recorded := http.Header{}
	for name, value := range c.Response.Headers {
		recorded.Set(name, fmt.Sprint(value))
	}
	for _, name := range headers {
		want, got := recorded.Get(name), strings.Join(got.Values(name), ", ")
		if name == "Content-Type" {
			want, got = strings.ToLower(want), strings.TrimSuffix(strings.ToLower(got), "; charset=utf-8")
			want = strings.TrimSuffix(want, "; charset=utf-8")
		}
		if name == "X-Ratelimit-Limit" && want != "" && strings.Contains(c.Route, "/row-policy") {
			// It shared the ten of the screen of connections, and an administrator who tries the
			// rules as one person after another ran out of them.
			want = "60"
		}
		if name == "Www-Authenticate" && c.Route == "mcp/v1" {
			continue // it tells a program where to ask the person for access
		}
		if want = c.comparable(want); want != c.comparable(got) {
			t.Errorf("PHP answered %s: %q, Go %q", name, want, got)
		}
	}
	if id := recorded.Get("X-Request-Id"); id == fmt.Sprint(c.Request.Headers["x-request-id"]) && got.Get("X-Request-Id") != id {
		t.Errorf("the request came with the id %s and left with %s", id, got.Get("X-Request-Id"))
	}
}

// recordedRoot is where PHP kept its own files when nobody chose a place.
var recordedRoot = regexp.MustCompile(`"[^"]*/storage/app/mad-dash/`)

func (c *recorded) environment(t *testing.T) map[string]string {
	// The ones that PHP was tested with.
	environment := map[string]string{
		"MD_STUDIO_URL":   "http://localhost:8000",
		"MD_EMBED_SECRET": "470d659fb5dd94f369697a636601e63aeb0250904ebce998d15147a39e2206c7",
	}
	for key, value := range c.Config {
		name, known := variables[key]
		if !known {
			t.Fatalf("the test changed %s: say in variables which variable that is", key)
		}
		if name != "" {
			environment[name] = strings.Trim(string(value), `"`)
		}
	}

	if environment["MD_SQLITE_ROOT"] == "" && (strings.HasSuffix(c.Route, "/sample-data") && len(c.Databases) == 0 || strings.Contains(c.Route, "/uploads/")) {
		root := t.TempDir() // what is made would stay in the repository
		environment["MD_SQLITE_ROOT"] = root
		c.Before = recordedRoot.ReplaceAll(c.Before, []byte(`"`+root+`/`))
	}

	return environment
}

func (c *recorded) request(t *testing.T) *http.Request {
	t.Helper()
	content := ""
	if c.Request.Body != nil {
		content = c.Request.Body.Value
		// The test of PHP wrote an empty object as a list, which the protocol does not allow.
		content = strings.Replace(content, `clientCapabilities":[]`, `clientCapabilities":{}`, 1)
	}
	if strings.Contains(c.Route, "/dashboards") {
		if sent, err := ordered.Decode([]byte(content)); err == nil && isObject(sent) {
			arrange(sent.(*ordered.Map), "layout")
			written, err := plain(sent)
			if err != nil {
				t.Fatal(err)
			}
			content = string(written)
		}
	}
	form := c.form(t, &content)
	uri, err := url.Parse(c.Request.URI)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(c.Request.Method, uri.RequestURI(), strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range c.Request.Headers {
		if name != "content-length" {
			request.Header.Set(name, fmt.Sprint(value))
		}
	}
	if form != "" {
		request.Header.Set("Content-Type", form)
	}
	// PHP allows other origins on every answer, Go only on those to a browser that is on
	// one, which always says so.
	if request.Header.Get("Origin") == "" && !strings.HasPrefix(c.Request.URI, "/api/embed/") {
		request.Header.Set("Origin", "https://elsewhere.example.test")
	}

	return request
}

// form writes the form of a request that has one, with its files, and returns its type.
func (c *recorded) form(t *testing.T, content *string) string {
	t.Helper()
	var written strings.Builder
	form := multipart.NewWriter(&written)
	files := 0
	for field, value := range c.Request.Files {
		var file upload
		// The recording of a request with JSON has the shape of its body here.
		if json.Unmarshal(value, &file) != nil || file.Name == "" {
			continue
		}
		files++
		part, err := form.CreateFormFile(field, file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(file.Contents); err != nil {
			t.Fatal(err)
		}
	}
	parameters, err := ordered.Decode(c.Request.Parameters)
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		if c.Request.Method == http.MethodGet || *content != "" {
			return ""
		}
		fields := url.Values{}
		for field, value := range ordered.Entries(parameters) {
			fields.Set(field, fmt.Sprint(value))
		}
		*content = fields.Encode()

		return "application/x-www-form-urlencoded"
	}
	for field, value := range ordered.Entries(parameters) {
		if err := form.WriteField(field, fmt.Sprint(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	*content = written.String()

	return form.FormDataContentType()
}

// changes lists the rows that appeared and disappeared, one in each line.
func (c *recorded) changes(before, after map[string][]string) string {
	var lines []string
	add := func(verb string, from, to map[string][]string) {
		for table, rows := range to {
			for _, row := range rows {
				// PHP did not count the questions to the account of the person.
				if !slices.Contains(from[table], row) && !strings.Contains(row, `"surface":"studio_own_account"`) {
					lines = append(lines, c.change(verb, table, row))
				}
			}
		}
	}
	add("added", before, after)
	add("removed", after, before)
	slices.Sort(lines)

	return strings.Join(lines, "\n")
}

// recordedChanges are the ones of PHP, but for what sampled changes.
func (c *recorded) recordedChanges(t *testing.T, ctx context.Context) string {
	t.Helper()
	all, err := columns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	today := tablesOf(all)
	var lines []string
	tables, err := ordered.Decode(c.Changes)
	if err != nil {
		t.Fatal(err)
	}
	for table, change := range ordered.Entries(tables) {
		for verb, rows := range ordered.Entries(change) {
			for _, row := range ordered.Entries(rows) {
				if row = today.now(t, table, row); row.(*ordered.Map) == nil {
					continue
				}
				modern(t, table, row, ordered.Canonical)
				if !place(table, row.(*ordered.Map)) && !strings.Contains(c.Route, "uploads") {
					continue
				}
				if table == "widgets" {
					fullPivot(t, row)
				}
				text, err := json.Marshal(row)
				if err != nil {
					t.Fatal(err)
				}
				lines = append(lines, c.change(verb, table, c.sampled(verb, table, string(text))))
			}
		}
	}
	slices.Sort(lines)

	return strings.Join(lines, "\n")
}

func (c *recorded) change(verb, table, row string) string {
	if table == "dashboard_versions" {
		row = inOrder(row)
	}

	return table + " " + verb + " " + c.comparable(written(row))
}

func differ(t *testing.T, what, want, got string) {
	t.Helper()
	if want == got {
		return
	}
	at := 0
	for at < min(len(want), len(got)) && want[at] == got[at] {
		at++
	}
	around := func(text string) string { return text[max(0, at-120):min(len(text), at+400)] }
	t.Errorf("other %s, from byte %d\nPHP: %s\nGo:  %s", what, at, around(want), around(got))
}
