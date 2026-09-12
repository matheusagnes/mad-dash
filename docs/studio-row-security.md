# Studio row security: implementation status

**Status: rule preparation, compiler and runtime integration. Studio row-level
security is not ready for activation.** A reviewed, single-table person preview is
available; connection approval and the complete enforcement audit are unfinished. The additive migration
creates disabled-by-default storage. Administrators can inspect dependencies and
prepare reviewed rules through the editor/API; there is no supported activation
command or control. Ordinary
connection CRUD cannot toggle the flag. Existing installations retain their
behavior. Do not manually activate this unfinished feature for customer isolation.

The intended product behavior is that an administrator can configure, for example,
which seller identifiers each person may read, and that the same restriction
applies to charts, pivots, underlying rows and exports. A filter a reader can
remove is not an access policy. See [resource permissions](access-groups.md) for
the separate View / Edit / Manage controls already available.

## Implemented foundation

`TableRowScope` is an internal input to `SqlBuilder::build` and
`PivotQueryPlanner::plan`. Callers supply already-resolved restrictions through a
separate PHP argument, never through a widget/query/pivot spec. The internal
`RowAccessResolver` now supplies it to model/pivot rendering, model previews and
dataset field-value queries when a connection has the internal flag enabled.

Each entry identifies an exact physical table by `name` and optional `schema`:

```php
$scope = new TableRowScope([
    ['name' => 'orders', 'schema' => null, 'mode' => 'filter',
        'column' => 'seller_id', 'values' => [17, 24]],
    ['name' => 'countries', 'schema' => null, 'mode' => 'all'],
]);
```

This is a compiler example, **not an API payload or a policy configuration**.
The compiler has no user, organization or connection identity and cannot decide
who is allowed to supply these values. `ResolvedRowAccess` binds its resolved
input to the current organization, connection and person before execution.

- Every physical table actually read needs an explicit `all` or `filter` entry.
  Missing entries fail with HTTP 403 when compiled. Unused joins are still pruned.
- Table aliases do not grant access. Both occurrences of a self-join receive the
  same physical-table restriction. Explicit and absent schemas are distinct;
  there is no wildcard, case folding or default-schema guessing.
- A filtered table becomes a derived table with a bound `IN` predicate before
  joins, dimensions, metric conditions, aggregation or fan-out deduplication.
  An empty allowed-value list produces no source rows. Null values are refused.
- Restricting the right side of a left join preserves left-side rows and replaces
  unavailable related values with null. It does **not** implicitly restrict the
  left table. Each table needs the appropriate policy for the business rule.
- Values stay positional bindings, including strings containing SQL syntax.
  Types are preserved; duplicates and list ordering do not change a scope's
  fingerprint. Identifiers use the existing semantic-model identifier grammar.
- SQL-based models are refused whenever a scope is supplied. Wrapping an arbitrary
  SQL result would filter after its aggregates and cannot establish table-level
  isolation. No SQL parsing/rewrite fallback is implemented.
- Model and pivot compilation share the mechanism, including pivot average
  companion sums/counts. Scoped values participate in the compiled fingerprint.
  The memoized dataset definition itself is never modified.
- `QueryCache::key` accepts a separate optional scope fingerprint. Existing keys
  remain identical when it is absent. WidgetRenderer and the separate field-value
  cache now include the resolved identity/scope fingerprint before lookup.

The first contract permits one column/value set per table. It does not implement
attribute management, cross-column policy unions, relation-based rules, column masking,
arbitrary boolean policy expressions or native database RLS.

## Internal runtime integration

The migration adds `data_sources.row_security_enabled`, table rules in
`data_source_row_rules`, and direct/group assignments in `data_source_row_grants`.
Composite foreign keys keep rules and assignments in the same organization.
Removing a membership or group deletes its assignments. SSO deactivation also
deletes direct row assignments so reactivation does not restore them.

`RowAccessResolver` reads the persisted flag and active membership each time.
It combines the person's direct and current group values. No matching assignment
means an empty set. Owner/admin roles retain unrestricted access; resource Manage
does not confer that bypass. Neither audit `user_id` nor request parameters select
the principal. An explicit internal User object cannot replace a different
authenticated user. The scoped fingerprint includes organization, connection,
person, reviewed connection settings and the resolved table restrictions. Managed
uploads also include the latest import revisions, so replacement invalidates
scoped caches and permits through every connection alias.

Connection review is now an organization-wide prerequisite once row security is
used. `organizations.row_security_enforced` remains set after a protected source
is deleted or purged; removing that source must not reopen its surviving aliases.
Each connection requires an administrator's decision: use table restrictions, or
explicitly allow unrestricted access. An unreviewed connection is refused for
non-admins and external/userless contexts, even if it existed before activation
or points to the same database as another connection. This avoids guessing which
DNS names, tunnels or paths identify the same database.

`row_security_connection_hash` binds that decision to all connection settings and
stored encrypted credentials. Changes to the target, account, options or secrets
invalidate the review; a name or status change does not. The resolver compares
the persisted settings with the in-memory connection before using a cache or
executing SQL, and the permit fingerprint changes after settings are reapproved.
The hash is internal and not returned by the connection serializer. Ordinary CRUD
cannot set either row-security field. In an enforced organization, HTTP and
assistant connection writes require a current administrator, including service
calls with an explicit User context. Resource Manage grants do not bypass this.

An explicit unrestricted review is an authorization to read the whole connection;
it does not inherit another connection's table rules. The future administration
flow must make that decision and its effects clear, especially for shared data.
The rule-writing endpoint below does not approve connections or activate protection.

`QueryRunner` re-resolves access immediately before executing SQL. Restricted
execution requires an in-process `RowQueryPermit` issued from a query compiled
with that scope. Changing the statement, positional bindings, connection,
principal or effective values invalidates the permit. The SQL guard and ordinary
resource permissions remain in force. This is an application authorization
boundary, not a native database security barrier.

The current integration supports real model/pivot rendering, unsaved model
previews, dataset query previews, distinct field values, table previews, column
profiles and foreign-key labels. Scope changes produce different cache keys
without waiting for old entries to expire. Restricted renders skip global
materialization and rollup routing.

`ScopedTableCompiler` applies table restrictions before preview limits and before
the sample used for column statistics. Profiles have identity/scope-specific
cache keys. Related labels use their target table's own restriction; an unavailable
label falls back to the already-visible raw identifier. Missing table rules refuse
table previews/profiles before cache access, even when an administrator previously
warmed a global profile.

Schema reads expose structural metadata, including all table and column names,
but no global row counts. `SchemaMetadata` positively selects supported structural
fields and removes unknown statistics from both cached and newly introspected
schemas. A warm read does not mutate the administrator's cached snapshot. A cold
read or explicit refresh introspects without counts and stores the complete shared
structure with null counts; the browse index remains complete. An administrator
can refresh with counts again. Row security does not implement schema or column
masking. Direct introspection requests for global counts remain forbidden.

Several paths currently refuse access instead of returning global data:
arbitrary SQL, SQL-based models, EXPLAIN, global-count introspection,
external embed/public rendering and jobs without an authorized
User context. The shared managed upload file requires a reviewed restricted
connection for non-admins; an unrestricted review cannot open it. A table enters
its scope only when it has import history bound to the same organization and
canonical file path and uses an ordinary upload name. Symlink aliases resolve to
that path. A changed upload root does not remove the guard from old managed files,
and importing a same-named table into a new file does not authorize an old one.
Old/global copies without that provenance are excluded,
even if a stored policy gives them an explicit `all` rule. The `mat_`, `rollup_`
and `sqlite_` namespaces are excluded even if old import history claims them.
Upload writers reject those names, and acceleration writers cannot replace or
drop ordinary upload tables. Browse estimates are masked
for protected, unreviewed and managed-store connections; other statistics and
historical result surfaces still require the broader audit.

CSV and XLSX import, replacement preview and import history require an active
administrator in an enforced organization. These operations operate on complete
tables and report global totals; resource Edit/Manage does not authorize them.
An upload does not automatically approve its connection or give a new table a
policy. Admin replacement preserves the existing table name and its policy,
while changing the storage revision used by scoped reads, including aliases.

Legacy uploaded tables without file-bound import records remain unavailable to restricted
readers until an administrator reimports them. Ordinary table names can be kept,
preserving dependent models. Previously uploaded tables with reserved names need
renaming and dependent-model updates. There is no automatic adoption or migration
flow yet; policy activation must explain these cases instead of treating every
existing table as an upload. Existing disabled installations retain ordinary
editor imports, apart from the namespace reservation that protects stored copies.
The additive `storage_fingerprint` migration leaves old history unbound rather
than guessing whether its source connection still points to the original file.

## Administrator planning inventory

Settings → **Data access** (`/settings/data-access`) lists each live connection,
its separate resource-access setting and current row-review status. Search matches
connection names, model and physical table references, analyses and dashboards.
Expandable dependencies link to the existing connection, model, analysis and
publication-history screens. Refresh reloads current platform metadata without
querying a client database or changing permissions.

The read-only `GET /api/v1/organizations/current/data-access-inventory` endpoint
requires an active administrator or owner in the current organization, independently
of whether row security is enforced. It reports current model/analysis sources,
the current publication of each dashboard and older versions referenced by active
embed credentials. Public links and latest embeds follow the current publication;
pinned embeds retain their exact version. Revoked/expired embeds, revoked/disabled
public links and disabled subscriptions do not count as active destinations.
Counts repeat under each source used by the same publication and must not be
summed across connections.

Frozen source bindings, table references and SQL-model definitions are inspected
separately from live drafts. Missing publication versions, deleted dependencies
and unavailable dashboards remain visible as issues rather than silently dropping
their destinations. The response excludes SQL text, connection addresses, secrets,
credential values, embed subjects and locked parameters. Managed spreadsheet
connections carry the import-provenance guidance.

This is an impact inventory, not a policy validator or delivery-health report.
Table names in the inventory come from saved model definitions. Each connection
now offers **Configure rules**, which loads live structural metadata and the saved
policy. Reviewed rules can now be tested against real table rows for a selected
person. Connection review, explicit credential revocation and supported activation
remain unfinished.

## Reviewed rule editor and API

Settings → Data access → **Configure rules** lets an administrator select exact
physical tables, optional schema qualification, filter columns and direct people or
groups. New tables start in filter mode with no grants. The explicit **Every row**
choice explains that every otherwise authorized reader gets the complete table or
view. Owners/administrators bypass row filters; resource access remains separate.
The editor supports Portuguese, English and Spanish, keyboard controls and mobile
scrolling with persistent review/save actions.

Review shows each table, person/group and exact values before replacement. Returning
to editing discards the review. Conflicts preserve unsaved work and offer an explicit
reload-and-discard action; background focus refreshes never reset the form. The
editor distinguishes inactive prepared rules from internally enabled protection.

The administrator-only API uses `/api/v1/datasources/{ulid}/row-policy`:

- `GET` loads current rules, active/inactive people, groups and count-free structural
  metadata. No client rows, connection settings or credentials are returned. A
  metadata failure returns `schemaAvailable: false`, while retaining saved rules.
- `POST /review` accepts `rules` and the load response's required `baseline` token.
  It validates the document and returns `reviewToken` without writing rules.
- `PUT` requires the same `rules`, `baseline` and `reviewToken`. It atomically
  replaces the complete rule set after revalidation.
- `POST /preview` requires the reviewed `rules`, `baseline`, `reviewToken`, an
  active member's `person` ULID and the zero-based `tableIndex` in that document.
  It executes a generated, scoped read of that exact table, returning at most
  20 rows and whether more rows were available. It never saves or activates rules.

The actor-bound load baseline prevents overwriting changes made before review;
review tokens also detect input/schema/state changes between review and saving.
Both respond with 409 on a conflict. Missing baselines or tokens are refused. The
writer's internal callers may omit the load baseline when no interactive load step
exists, but still require a valid review token to replace rules.

`RowPolicyWriter::load()`, `review()` and `replace()` back these endpoints. None
enables a connection, approves its settings or changes organization enforcement.
No activation command is exposed. Saving rules on a disabled source leaves them
inactive; replacing rules on an internally enabled source changes its next resolved
scope. Corrupt assignments that cannot be represented are flagged in the load
response; the editor permits only an explicit removal of all rules in that case.

HTTP whitespace trimming and empty-string-to-null conversion are disabled only on
these policy endpoints so stored access keys match the review. Existing large
integer keys are serialized as strings before reaching JavaScript. Unedited values
retain scalar types and embedded newlines/empty strings; edited input accepts one
exact value per nonempty line, preserving spaces and leading zeros. Boolean columns
accept `true` and `false`. The review displays quoted strings, including empty ones.

Both methods require a current, active owner or administrator from the source's
organization. Resource Manage cannot substitute for that role. Nonempty rules are
validated against fresh, count-free introspection of the selected connection,
including exact table and column names. The current introspectors cover the
connection's default namespace; an explicit schema must match that namespace.
Other namespaces require future introspection support, not guessing. Unqualified
and explicitly qualified rules remain distinct, as they are in the compiler.
Filtered views are refused because a predicate on a view's output can follow its
aggregation. An explicit `all` rule grants the table/view's whole result to every
otherwise authorized reader and cannot carry assignments or a filter column.

Each filtered table accepts direct active members or current groups, with exactly
one subject per assignment. Unknown/foreign subjects, duplicate rules/assignments,
extra keys and incompatible scalar values fail before writes. Text identifiers keep
leading zeroes; integral strings preserve keys beyond JavaScript's safe integer
range. Integer bounds use decimal string arithmetic, including wide warehouse
keys. Numeric scalars, booleans, UUIDs and calendar dates are type-checked; types
without an implemented validator, including timestamps and binary/structured
columns, are refused for filtering. Precision/scale information omitted by an
engine's introspection is not inferred from data samples. Complete native-type
and external-engine validation remains part of the release audit.

Limits are 256 rules, 1,000 assignments per rule, 1,000 input values per assignment,
50,000 input values per document and 1,000 combined distinct typed values per
currently affected person/table. Direct/group overlap is deduplicated before the
runtime limit too. A later group membership change must still satisfy the runtime
limit; exceeding it refuses the read. Managed spreadsheet rules require file-bound
import provenance and cannot authorize unknown or reserved acceleration copies.

The review HMAC binds the actor, organization, connection settings, current policy,
input, live schema and current members/group composition. Replacement revalidates
the document, locks organization/source rows and checks state again before changing
rules and assignments in one transaction. A stale or altered review is refused;
a failed insertion restores the previous complete policy. Client metadata reads
happen before platform row locks. This does not make external database schema
changes transactional with platform writes. Removing every rule requires no client
connection, so administrators can revoke a policy even when that database is down;
an enabled source then has no permitted tables rather than reopening global access.

## Testing a reviewed rule for a person

After **Review rules**, choose **Person to test**, a reviewed table and **Test
access**. The sample uses current direct and group assignments from the proposal.
An empty union returns no rows. An explicit Every row rule returns a limited sample
of the whole table. Owners and administrators retain their bypass, which is shown
in the result. A person without resource access to the connection receives an
explanation and no table query. Changing the selection removes the previous sample;
returning to editing invalidates the review and removes the preview entirely.

This is a preview of the proposed table policy, including when protection is still
disabled. It is not an impersonated session or a promise that a complete dashboard
is usable. It does not simulate model/collection permissions, joins, SQL analyses,
connection approval, external delegation or delivery. The UI states these limits.

The endpoint requires an active administrator. It revalidates the actor-bound
review against the rules, source settings, live structural metadata and current
membership before executing. The selected person only determines which reviewed
assignments apply; it cannot replace the authenticated principal. The shared typed
union helper and `ScopedTableCompiler` apply a bound predicate before the limit.
No arbitrary SQL or table name comes from the preview request. The administrator
remains the query audit actor (`policy_preview`), and no result cache is read
or populated. Results contain no SQL or connection settings. Long cells use the
same response caps as table previews.

Before returning rows the service checks policy/source/membership state, the
administrator's current role and the selected person's current connection access
again. A changed review yields 409 and no sample. UI conflicts retain the proposal,
disable saving/testing and offer explicit reload. Tests compare actual preview rows
with the saved policy's real resolver/permit execution, cover direct/group unions,
empty assignments, administrator bypass, resource denial, inactive/foreign people,
row limits, altered reviews and deactivation during query execution. A browser
journey reviews, tests and saves in an isolated organization on a phone.

## Historical queries and SQL tools

Query history keeps a person's own activity timestamps, status, duration and current
connection label. In a governed organization, the SQL statement, driver error,
row count, binding count and related-content identifiers are withheld unless the
connection is live, explicitly reviewed as unrestricted, outside managed storage,
and matches the execution's recorded settings fingerprint. Owners/administrators
retain full audit access. For live connections, resource-access revocation continues to hide the entire
record through the existing connection guard.

SQL-text search applies that same fingerprint/review condition before matching;
otherwise result ids or pagination counts could disclose hidden literal values.
Connection-name search remains available. Trashed, purged and missing connections
cannot reopen the details, and approving a changed connection does not authorize
old history from its previous target. The additive history migration leaves legacy
runs unbound. No bound parameter values or connection fingerprint are returned by
history responses; existing audit retention still applies.

The UI explains restricted details, displays unknown counts as a dash and disables
restore/insert for those records. List/detail opens revalidate against the server;
previously cached server statements are concealed during refresh or after an error.
This does not erase text already received, copied or saved in a user's local editor.

HTTP ad-hoc SQL, the assistant's SQL-model probe and MCP `run_sql` all reach
QueryRunner's live principal/permit guard. Arbitrary SQL remains unsupported for
restricted people; previous administrator queries do not authorize it. SqlProbeRunner
now forwards the explicit service User as well as its audit id, so an authenticated
administrator cannot silently replace a different editor identity. An explicit
administrator can still run a legitimate service probe without a browser session.
The rule-preview audit source is `policy_preview`, within the audit table's
16-character limit on engines that enforce column lengths.

`QueryRunHistoryTest` verifies masked details, activity retention, search side
channels, current unrestricted reviews, setting changes, legacy rows, managed
storage, deletion, real execution fingerprints and administrator behavior.
`ScopedSqlToolsTest` exercises real SQLite HTTP/assistant probes, the actual MCP
JSON-RPC/token route, conflicting principals and an explicit admin service context.
These checks close the audited history/probe cases; export, stored-query and
acceleration surfaces still require the wider audit below.

## Global materializations and pre-aggregations

Acceleration copies currently contain complete model results and have no delegated
per-person execution identity. In a governed organization, only a current owner or
administrator can inspect their run statistics or operate the acceleration controls.
Non-admin Studio readers and external channels bypass both copy routers and query
the approved source instead, with ordinary row rules still applied. This also
covers explicitly unrestricted source reviews: those authorize the source, not a
raw read of the shared managed file. Scoped/global cache keys stay distinct.

Dataset responses and the materialization state endpoint mask the previous global
row count, timestamp and error and mark `detailsRestricted`. The rollup listing
withholds stored definitions/statistics and usage suggestions for these readers.
The UI explains that queries use the source and omits acceleration controls and
freshness claims. It revalidates on mount without resetting an open configuration
form on incidental browser focus changes.

Every acceleration configuration, refresh and delete HTTP action now requires
resource Edit permission as well as its existing organization role. A View grant
on the model's collection permits inspection but cannot configure, refresh or
delete its copies. Source View still permits otherwise-authorized model work; it
is not interchangeable with editing the connection configuration.

Materializer and rollup builder refreshes also enforce the governed-organization
administrator boundary internally, before failure handling can overwrite the
state of a healthy copy. Userless governed scheduled runs are refused: no owner
identity is inferred. Adding a reviewed execution identity and operational recovery
for those jobs remains required before activation. Internal cleanup of copies when
models change, are removed, or lose their storage remains available; that cleanup
must not be mistaken for a new global read authorization.

`DatasetMaterializationTest` and `DatasetRollupTest` build real SQLite copies,
warm their render caches as an administrator and then query as an editor after the
source changes. They verify execution against the original source, new values,
masked metadata, unchanged copies after refused actions, collection View denial
and refusal of an unidentified governed refresh before run-state writes. Existing
scoped model/pivot tests continue to exercise row-filtered source execution.
This does not implement per-person acceleration or finish external-engine,
export, delivery-job and activation checks.

## Remaining enforcement work

These are release requirements, not optional refinements to an enabled feature:

| Boundary | Required integration |
| --- | --- |
| Policy administration | The internal writer validates live default-schema columns/types and current subjects, binds review to state and atomically replaces rules/assignments. Composite foreign-key rejection and rollback are tested. The administrator editor/API now loads, reviews and saves rules with an optimistic load baseline. Single-table previews exercise reviewed rules with real rows for active people. Add connection approval, broader preview coverage and complete engine/type validation before activation. |
| Connection administration UX | Review enforcement, settings fingerprints, administrator-only writes and a read-only connection/dependency/publication inventory are implemented. Add explicit unrestricted/restricted decisions, stale-review recovery and matching role-aware controls. Explain that unrestricted approval is a deliberate data-access grant; do not silently approve aliases. |
| Execution | Extend the tested permit boundary to each supported query producer; audit all other producers for explicit denial before any cache read. Verify changed scope during execution, frozen dashboards, exports and tool contexts. |
| Render and cache | Model/pivot and field-value paths are integrated. Complete versioned dashboard, export, materialization and tool regression with warmed caches; ensure every cached result has the correct scope. |
| Accelerated models | Scoped renders skip global routing. Managed reads permit only importer-recorded ordinary tables with reviewed restrictions; reserved/unknown copies stay blocked. Global-copy metadata/control access and non-admin source fallback are audited. Complete legacy-upload adoption, delegated scheduled-refresh identities and the remaining metadata/statistics audit. |
| Browse and field values | Field values, scoped table previews/profiles, target-scoped foreign-key labels and metadata-only schema reads are integrated. Complete the audit of every other schema/index estimate and materialized-result statistic. |
| SQL tools | QueryRunner and SQL rendering refuse unprepared restricted calls. HTTP ad-hoc SQL, assistant probes, MCP run_sql and historical details/search are audited with live identity checks. Complete stored SQL entry-point and acceleration audits, and expose unsupported-operation explanations before users enter those flows. |
| Exports and delivery | Alert/subscription jobs, attachments and insight drill queries now use the last configuration editor's current identity and revalidate before dispatch/narration. Legacy schedules require review and a new save. Complete scoped synchronous-export regression and operational failure/recovery UX. |
| Public links and embed | Issuance, public-link retrieval, bootstrap, rendering and assistant scope creation now refuse protected/unreviewed/managed sources using the actual frozen graph. Explicitly reviewed unrestricted sources remain usable. Complete activation-impact UX for existing credentials; delegation of Studio row policies remains unsupported. |
| Administration and UX | Show affected tables and unsupported existing SQL analyses before activation. Missing assignments should explain why no rows are available. The reviewed table preview uses the shared scope compiler and checks current resource access; extend validation across the full model/dashboard graph. Translate controls and errors in all three locales. |

Important code paths for this work include `WidgetRenderer`, `QueryRunner`,
`TableProbe`, `BrowseCatalog`, `SchemaCache`, `FkLabelResolver`,
`DatasetFieldValuesController`, `DatasetPreviewController`,
`DataSourceQueryController`, `CheckWidgetAlert`, `SendDashboardSubscription`,
`InsightDriller`, `MaterializationRouter` and `RollupRouter`.

Before activation, verify two identities against the same source and warm caches:
charts, pivots, filter choices, drill-through, browse statistics, exports, AI/MCP,
jobs and sharing must either return that identity's allowed rows or explicitly
refuse an unsupported operation. Repeat after assignment changes, group removal,
offboarding, source remapping and publication. Neither client parameters nor an
old request may widen the newly resolved scope.

## Evidence for this stage

`tests/Feature/Semantic/TableRowScopeTest.php` executes generated queries against
the real SQLite sales fixture. It verifies restricted aggregate values, empty
assignments, missing-table denial, left/inner/self joins, schema identity,
fan-out totals, binding order, SQL-looking values, SQL-base refusal and pivot
average companions. It also verifies cache-key separation/invalidation and
rejects malformed scope inputs.

`tests/Feature/StudioRowAccessTest.php` exercises the real API with two people,
warm render/field-value caches, assignment changes, group removal, offboarding,
pivots, previews and unsupported SQL. It checks exact permit binding, stale
principal/source objects, cross-organization denial, global-router avoidance,
managed-file reads and refusal of userless/external rendering. It is runtime
evidence for these paths, not an activation or complete-security certification.

`tests/Feature/RowConnectionPolicyTest.php` verifies editor write denial, existing
alias caches and estimates, explicit unrestricted review, settings/secret changes,
stale permits, in-memory connection changes, sticky enforcement after source
purge, service principals and ordinary editor behavior outside enforced
organizations.

`tests/Feature/ScopedBrowseTest.php` verifies two people's previews and profiles,
warm global/scoped caches, assignment revocation, empty sets, missing rules and
restriction before sampling. It verifies related-label revocation and fallback,
positive metadata filtering, cold schema indexing, explicit refresh, and direct
global-count denial. Generated preview/profile/label queries pass compilation and
binding checks for all seven dialects; actual database execution uses SQLite.

`tests/Feature/ScopedUploadsTest.php` covers real CSV/XLSX imports, scoped model
previews and browsing, import-provenance revocation, alias review and storage
revisions, changed roots and canonical file identity, old/reserved copy denial, administrator-only import/history, stale
review submission, legacy reimport and separation of the two writer namespaces.

`tests/Feature/ExternalRowDelegationTest.php` covers credential issuance and
retrieval, old credentials and warm caches, bootstrap and assistant guards,
explicit unrestricted review, connection changes, frozen versus draft sources,
pinned/latest versions, rollback, mixed-source publications, deleted sources,
managed storage and MCP sharing without a failed-publication side effect.

`tests/Feature/ScopedDeliveryTest.php` covers two-person alert results and warm
caches, destination-edit ownership, published/tabbed digests and CSV/XLSX
attachments, deprovisioning, role/resource/review loss, legacy resave, atomic
channel validation, stale jobs/publications and mid-run configuration or grant
changes. It also checks historical-reading masking and actual scoped insight
drill queries, including refusal before narration when access changes.

`tests/Feature/RowSecurityInventoryTest.php` checks the read-only administrator
boundary, tenant isolation, secret omission, current/alias review status, actual
model sources, frozen table references, pinned/latest destination counts and missing
dependencies. The browser inventory journey searches live published dependencies,
opens their version history and checks phone-width containment.

`tests/Feature/RowPolicyWriterTest.php` exercises reviewed replacement against real
SQLite tables, two people, direct/group unions, revocation, exact large integer and
text identifiers, stale reviews, schema changes, a mutation during metadata loading,
rollback, active-principal checks, tenant foreign keys, offline revocation and
managed-table provenance. `tests/Unit/Semantic/RowPolicyValuesTest.php` covers native
type categories and integer boundaries without claiming external-engine execution.

`tests/Feature/RowPolicyApiTest.php` covers HTTP role/tenant boundaries, exact
whitespace and empty keys, large integer serialization, inactive-member visibility,
required load baselines, stale edits/reviews and offline removal. Frontend tests
exercise staged review, exact payloads, actionable errors, conflict recovery and
value preservation. The live `e2e/row-policy.spec.ts` journey selects a real SQLite
table, saves a reviewed rule, reloads it and confirms protection stays disabled,
including desktop/mobile visual checks.

The compiler suite compiles plain and fan-out queries for all seven existing dialects and
runs the read-only guard over the generated SQL. That is compilation coverage;
this stage does not claim execution of scoped queries against six external
database engines, or complete Studio isolation.

## External-channel behavior

Studio table policies cannot be delegated through an embed JWT or public link.
Issuance refuses a published graph containing a protected, unreviewed or managed
connection, including issuance by an administrator. Signed visual parameters do
not waive that requirement. Explicitly reviewed unrestricted connections remain
available to these existing channels.

Every external version resolution rechecks the complete frozen widget graph
against current source settings before bootstrap metadata, render caches or
assistant context are returned. This also applies to credentials issued before
row security was enabled. Pinned tokens inspect their pinned version; latest
tokens and public links inspect the current publication, including after rollback.
A mixed graph is refused as a whole. Public responses keep the existing uniform
404; embed responses refuse access without returning source data. A browser's
administrator session is not a substitute for external delegation.

Studio retrieval/update of an existing protected public link is refused too.
Revocation remains available. MCP sharing checks before automatically publishing
an unpublished protected draft. Publishing a Studio version itself remains
allowed; it can make an existing public/latest credential temporarily unusable.
Credentials are not silently deleted: explicitly approving unrestricted access
or following a new compatible publication can make them usable again. The future
activation UI must explain this effect and offer explicit revocation.
