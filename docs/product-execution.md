# Product improvement delivery tracker

Source: [product analysis](product-analysis-2026-09-08.md). Objective: execute the proposed plan to make mad-dash easier to adopt and use, especially for software houses and small businesses. This tracker preserves the full scope across working sessions. A completed implementation is not evidence of comparative usability by itself.

## Workstreams and acceptance evidence

- [x] Visual-first analysis creation: a fresh analysis starts without SQL or a prebuilt model; existing SQL/model/pivot links remain functional.
- [x] Guided questions: reviewed overall metrics, time trends and top-ten comparisons with explicit fields, preserved filters, one-step undo and ordinary analysis saving.
- [x] First dashboard journey: optional personal business/embed intent, CSV on onboarding, explicit source selection, upload-to-dashboard continuation, actionable errors and correct cache refresh.
- [x] Navigation and home: grouped destinations, dedicated useful home, uncluttered library, role-appropriate actions, mobile navigation.
- [x] Settings: addressable sections, permission-aware content and preserved deep links.
- [ ] Editor and dashboard UI: progressive preferences, named recommendations, data/publication distinction and mobile reading are implemented. The [UI/UX acceptance matrix](product-acceptance-ui-ux.md) records remaining semantic-color, explanation-coverage and assistive/user validation gaps.
- [x] Business kits: sales, receivables and operations with field mapping and indicator definitions; editable results using existing query/render services.
- [x] Portable solution packages: models, widgets and dashboards; connection remapping, dry-run diff, safe application and tenant isolation.
- [x] Integration center: complete backend/React example, theme configuration and effective isolation demonstrated with two customers.
- [ ] Access and adoption: registration control, granular group/resource permissions, Studio row-level policies, documented access boundaries.
- [ ] Retention: percentage-change, date-column age, fixed-period goals and latest-attempt status for alerts and dashboard subscriptions are implemented; remaining operational and retention acceptance still needs the broader audit.
- [x] Recurring spreadsheets: XLSX worksheet selection, whole-file type validation, reviewed replacement and import history.
- [ ] Google Sheets: validate automatic synchronization needs with the first pilots; decision criteria are recorded in the spreadsheet import guide.
- [ ] Partner operations: explicitly delegated customer health, permission-aware resource diagnosis and tab-local organization switching are implemented and verified below. Expected alert/report repeats now flag overdue records while respecting cooldowns and report schedules. Single-host PostgreSQL backup/restore and candidate migration rehearsals are reproducible. Dashboard freshness coverage beyond local materializations, scheduler/backup health, real release cutover, deployment-specific recovery and partner acceptance still need evidence.
- [ ] Site and distribution: local small-business story, software-house page, interactive sales example, CSV task guide, sourced comparison and consistent offer are prepared. Authenticated onboarding and a dedicated anonymous Studio demo now open real small-business examples. Isolated sessions, expiration, restart and a local Docker hosting configuration are verified; Portuguese/English first-dashboard and customer-embed guides with real UI videos are now prepared; ERP/Laravel task guides and a tested Laravel/React adapter are also prepared; site dependency updates are verified below; public deployment and publication remain open.
- [ ] Validation: regression suites, browser journeys, accessibility, baseline task measurements, reproducible comparison protocol.
- [ ] External validation: recruit authorized pilots, observe real users, document retention and publish authorized case studies. Outreach/publication requires explicit authorization; preparation can proceed locally.

## Delivered on 2026-09-08

- **Visual-first analysis:** the creation chooser defaults to a fresh visual question;
  explicit SQL/model/pivot destinations remain available. Opening a fresh question
  clears a previously restored question; an empty model list opens the table picker.
- **CSV to value:** upload is offered directly in onboarding. Success stays visible
  with dashboard, exploration and business-kit continuations. The backend refreshes
  the schema and browse index before returning; no manual sync is needed. Onboarding
  asks for a specific table or model, with search and pagination, rather than choosing
  the first candidate. Failures preserve the imported data and offer a retry.
- **Navigation, partially complete:** Home has role-aware shortcuts and deduplicated
  pinned/favorite/recent cards. Sidebar destinations are grouped and work in the mobile
  drawer. The top-level dashboard library is separate from Home. A broader audit of
  existing list/editor actions by role remains in the navigation workstream.
- **Settings:** addressable sections mount only their permitted panels. Editors retain
  models-as-code; administrator panels are gated before mounting.
- **Registration control:** `MD_REGISTRATION_ENABLED=false` prevents public account
  creation on the server and removes signup controls. Password login, signed-out
  invitation acceptance and existing SSO paths remain usable. Default stays enabled
  for compatibility; no deployment configuration was changed.
- **Business kits:** Sales, Receivables and Operations include typed field mapping,
  explicit currency and optional exact status inclusion, indicator explanations and
  validation before creation. Changing the configuration invalidates the review.
  Transactional creation uses ordinary editable models, widgets and dashboard drafts.
  Tests cover rendered values, null handling, access boundaries and rollback.
  See [business kits](business-kits.md) for the exact formulas and scope.
- **Focused SQL/model editing:** the result and a Data / Visual / Interactions
  inspector replace three competing columns. Common preferences precede expandable
  chart-specific options. The compact visualization picker names its compatible
  recommendations and keeps keyboard selection order stable; the full gallery remains
  available. Changing inspector tabs preserves edits, and saved configuration has an
  explicit clean status. Pivot retains its dedicated zone layout.
- **Saved-analysis reading:** a dedicated reader renders without an authoring spec,
  applies safe parameters on submission and offers a readable result table. Viewer
  library links lead there, and legacy edit links redirect. Dashboard edit URLs also
  redirect viewers before mounting the draft editor.
- **Role-action audit, partially complete:** widget/dashboard libraries, collection
  chips, creation shortcuts and empty states now follow their API permissions.
  Dashboard sharing/delivery, timeline configuration, fullscreen alerts and history
  rollback are hidden from viewers; reading, exports and history comparison remain.
  Connection/model management and other existing screens still need the broader audit.
- **Result age:** the editor summary, reader and fullscreen view distinguish render
  calculation time, materialized-copy time and cached responses from saved configuration.
  Timestamps come from render metadata. See [analysis editor](analysis-editor.md).
- **Portable solutions:** Settings → Integrations exports a dashboard's draft and its
  complete model/widget dependency graph, including filter sources and drill destinations.
  Destination connections are selected explicitly; a read-only plan lists changes before
  an administrator applies them. Installation tracking supports updates without duplicate
  content, preserves absent entries and blocks local-edit/trash conflicts. Review tokens
  bind the file and destination state, and failed writes roll back together. Source
  renames retain package identities. Credentials, results, publication history and delivery
  settings are outside the file. See [solution packages](solution-packages.md).
  The additive installation-tracking migration was also applied to the local workspace's
  SQLite application database; no existing customer content was imported or rewritten.

The pre-existing change in `backend/database/seeders/EnterpriseSeeder.php` is preserved.
No comparative performance or usability claim is verified by this delivery alone.

## Initial delivery verification (September 8)

- Frontend: **165 test files / 1,582 tests passed**; TypeScript and production build pass.
- Backend: **2,163 passed / 7 skipped**, 11,967 assertions. The skips remain the existing
  environment-dependent engine checks documented in CONTRIBUTING.
- Browser: **24 Playwright journeys passed** against an isolated migrated/seeded SQLite
  installation, including public links, embedded rendering, exports and mobile flows.
- First-value journey: UI registration → CSV → X-ray dashboard → Home → Settings →
  business-kit mapping → real dashboard. Three sales totaling 600 produce count 3,
  sales value 600 and average ticket 200. Phone viewport checks and screenshots verify
  card containment and readable KPI formatting.
- Editor journeys: SQL and model title edits survive inspector switches, save through
  the live API and reopen in the reader. A separately registered viewer reads the real
  result without a spec, follows the reader link, redirects from a legacy edit URL
  and reads the table on a phone. Screenshots were inspected for layout containment.
- Package journey: download a real dashboard graph → register another workspace →
  create a destination connection → upload/map/review/apply → render every imported
  analysis → open the dashboard editor. Mobile mapping/review is contained and readable.
  Nine backend package tests cover graph remapping, idempotence, rename-stable upgrades,
  conflicts, rollback, invalid files, role/access checks and foreign references.
- PHP Pint and the documentation contract pass. Frontend lint and CSS/i18n guardrails
  pass (3,020 locale keys).
  One existing React Hook Form compiler warning remains; the build retains the existing
  large-chart-chunk advisory. These are not test failures.
- Full accessibility audit and observed-user timing/comparison are still pending.

## Next iteration

Audit the remaining editor, access, retention and partner-operation acceptance
criteria against the implementation and evidence below; the old checklist is not a
claim that every feature in those categories is absent. Finish the distribution
journey around the verified temporary Studio demo, guided tutorials and pilot/
comparison protocol. Public deployment, authorized outreach, observed-user results
and published case studies remain separate requirements. The objective stays active.

### Integration center delivery (September 8)

Implemented published parameter coverage, two independent pinned customer
previews, theme/accent/locale adjustment, and a downloadable Node + React
customer portal starter using the actual SDK source. Token issuance authorizes
the published content and its frozen connection bindings. Automated tests cover
parameter tampering, separate cached results and restricted-content delegation.
See [integration center](integration-center.md). Broader governance, product
validation and distribution milestones remain open.

Integration verification: 1,586 frontend tests and 25 browser journeys pass;
43 SDK tests pass. The extracted starter installs, passes its three broker
tests and builds outside the repository. A real browser run of that extracted
project verifies A/B results, ignores request-body customer/dashboard spoofing,
clears the iframe on logout and denies subsequent minting. Backend regression
passed 2,166 tests (7 skipped), followed by the expanded 16-test embed suite
including frozen model-base parameter isolation. Typecheck, lint, production
build, Pint and documentation checks pass. Existing chart bundle and React Hook
Form compiler warnings remain unchanged.

### Recurring spreadsheet delivery (September 9)

Implemented CSV/XLSX preview over the full selected sheet, editable validated
column types, date and text-identifier handling, cached formula values with
missing-result rejection, paginated import history and reviewed replacement.
Both import APIs share organization write locking, revision history, restricted
source access checks and explicit query-cache invalidation. The browser journey
imports two Excel files into the same table and confirms an existing analysis
changes from 30.5 to 300.5 after its cache was warmed. See
[spreadsheet imports](spreadsheet-imports.md). Google Sheets synchronization is
not shipped; the pilot-dependent decision remains a separate open requirement.

Spreadsheet verification: 2,172 backend tests pass (7 skipped), 1,588 frontend
tests pass, and all 26 browser journeys pass. Focused tests also cover invalid
calendar dates and recovery from column-type errors. Typecheck, lint, production
build, Pint and documentation checks pass. The import-history migration is
applied to the local application database. Existing bundle-size and React Hook
Form compiler warnings remain unchanged.

### Collapsed navigation and connection reading (September 9)

The collapsed Data and More groups now open keyboard-accessible menus with every
destination, active-page indication, Escape dismissal and focus restoration.
Readers retain access to permitted connections, their schema and dependencies,
without mounting configuration, test, cache, access-management or AI creation
controls. A direct creation bookmark redirects to the connection library before
the form mounts. Editors retain configuration and connectivity tests; only
administrators and owners see deletion. Reader empty states explain how to obtain
access, with matching Portuguese, English and Spanish copy.

Navigation remains partially complete: model authoring and auxiliary entry points
still require review. Existing server roles and resource scopes remain authoritative;
these UI changes do not implement new access grants or Studio row-level security.

Verification: the full frontend suite passes **1,598 tests in 168 files**, followed
by seven focused reader-route tests including a legacy-status fallback. All **26
browser journeys** pass; the reader journey now covers collapsed-menu keyboard
navigation, a real connection schema on a phone, forbidden-control absence, no
HTTP 403 responses and creation-bookmark redirection. The mobile screenshot was
visually inspected. Typecheck, lint, production build and the documentation
contract pass. Existing React Hook Form and chart-bundle advisories remain.

### Model dictionary and remaining navigation actions (September 9)

The Models library now offers actions matching the existing API roles. Readers
open a searchable model dictionary with field types, metric aggregations, all
calculation conditions, source links, favorites, verification and dependencies.
The model builder does not mount for readers; model creation bookmarks lead back
to the library. Editors retain editing, while deletion remains administrator-only.

The topbar, assistant dock, setup prompt, search palette, keyboard navigation,
table-browser creation controls and timeline empty-state links now follow those
roles. Creation routes for exploration, new analyses, kits and setup are guarded
before their page effects run. Reading connections, tables, lineage and timelines
remains available. Existing trash controls retain the type-specific restore rule
and administrator-only permanent deletion. Home and the dashboard/analysis
libraries retain their previously verified role-aware actions and reading links.

Live verification uncovered and fixed two model-editor contract mismatches:
canonical filter operators from the API and null table schemas. Metric conditions
now preserve scalar, list, range and valueless shapes, with individual inputs for
list values and readable labels in all three languages. See the Studio section
of [semantic layer](semantic-layer.md).

The navigation workstream is delivered across the primary destinations and
creation entry points. Broader accessibility, editor refinement, group permissions,
Studio row-level security and observed comparative usability remain separate open
workstreams; these navigation checks do not prove them complete.

Verification: **1,624 frontend tests in 171 files** and **27 browser journeys**
pass. The reader journey exercises real model definitions, search, mobile layout,
table previews, hidden authoring actions, creation-bookmark redirects and absence
of HTTP 403 responses. A separate browser journey edits a copied model's metric,
saves it through the API, checks the persisted list condition and confirms the
same computed result before and after. The mobile dictionary screenshot was
visually inspected. Typecheck, lint, production build, documentation contract and
diff whitespace checks pass. Existing React Hook Form and chart-bundle advisories
remain unchanged.


### Group-based resource access (September 9)

Administrators and owners now manage access groups in Settings → Team and access,
with participant search, selected counts, recoverable errors and an explicit deletion
review. Connection and collection access panels accept direct people and groups.
Selections survive opening a resource to the organization and restricting it again.
The existing policy combines direct/group grants and continues to enforce both
connection and collection restrictions for downstream content. Group membership
never raises an organization role.

Composite organization foreign keys reject invalid links and remove group membership
when someone leaves the organization. SSO deactivation also clears group membership;
reactivation does not restore it. Group deletion and resource soft deletion purge
group grants. Older access API clients preserve groups by omitting the new groupIds
field. See [access groups](access-groups.md) for the exact authorization boundaries.
The additive migration was applied to the local application database.

Access remains an open workstream: per-resource view/edit/manage levels and Studio
row-level policies are still pending. This group delivery does not claim either.

Verification: **2,180 backend tests passed / 7 skipped**, **1,631 frontend tests in
172 files passed**, and **28 browser journeys passed**. Eight new backend tests
cover tenant isolation, role ceilings, downstream intersections, grant union,
revocation and offboarding. The new browser journey creates a group on a phone and
verifies the same reader's real connection access changes from 404 to 200 and back
to 404. The mobile screenshot was visually inspected. Typecheck, lint, production
build, Pint, documentation contract and diff whitespace checks pass. Existing React
Hook Form and chart-bundle advisories remain unchanged.


### Resource permission levels (September 9)

Direct and group grants now support View, Edit and Manage access. Existing grants
retain Edit within their organization role. Administrators and owners retain access;
editors can manage a resource only when explicitly delegated, and viewers cannot gain
editing powers through a grant. Resource managers select existing groups without
receiving organization-wide group administration.

A connection's View level permits reading and querying; Edit governs connection
configuration, caching and imports. Collection levels govern folder/content edits,
moves, publication, alerts and deliveries. The highest applicable grant wins, with
source visibility and collection requirements both enforced. HTTP operations and
assistant/MCP mutation tools check the same current policy. Destination permissions
are checked before partial updates, widget deletion cannot indirectly rewrite a
read-only dashboard, and restoring trash respects current collection permissions.
Offboarding removes individual grants as well as group memberships. Import history
remains readable with source View access, while importing requires Edit.

Studio receives batched effective capabilities with resource responses. Read-only
resources open in readers, authoring routes redirect before initialization, resource
menus and delivery actions follow capabilities, and collection move destinations
indicate edit availability. Access panels expose named level selectors and refresh
related capability data after changes. The capability presentation snapshot is scoped
to a response and is never used to authorize writes; list query counts do not grow
with card count. Administrative model import/export remains compatible.

See [access groups](access-groups.md) for the API and exact operation boundaries.
The additive permission migration is applied to the local application database.
Studio row-level policies, broader accessibility and the remaining product/distribution
workstreams are still open; this iteration does not complete the overall goal.

Verification: **2,190 backend tests passed / 7 skipped**, **1,633 frontend tests in
172 files**, and **29 browser journeys** pass.
The new browser journey changes the same group's permission from View to Edit to
Manage access, verifies reader redirection and forbidden uncollection, saves a real
chart change, then opens delegated access management. Its mobile screenshot was
visually inspected. Backend regression includes ten new permission tests plus the
existing access, governance, tools, import/export and upload suites. Typecheck, lint,
production build, Pint and documentation checks pass; existing React Hook Form and
chart-bundle advisories remain unchanged.

### Studio row-security compiler foundation (September 9)

Added a trusted internal table-scope argument to semantic and pivot compilation.
Explicit physical-table restrictions become bound derived tables before joins,
aggregation and fan-out deduplication. Empty value sets return no source rows;
missing entries and SQL-based models are refused. Self-joins cannot evade a rule
by changing aliases. Scope fingerprints preserve binding types and participate
in compiled-query fingerprints. QueryCache has an optional scope-key ingredient
that preserves existing keys when omitted.

This is a tested foundation, **not enabled Studio row-level security**. No runtime
caller resolves a user's table scope yet, and no policy activation UI or endpoint
was added. The [implementation status and enforcement plan](studio-row-security.md)
records the remaining source/principal binding, execution guard, render/cache,
browse, export, job and external-delegation requirements. In particular, existing
alert/subscription jobs render without a user context and global materialization
cannot be used for scoped requests without a verified safe route.

Verification: **2,224 backend tests passed / 7 skipped**, including **34 new
compiler/cache tests**. SQLite execution verifies actual restricted values, join
behavior, binding order, fan-out totals and pivot average companions. All seven
dialects have scoped compilation/SQL-guard coverage; this does not claim external
engine execution. Pint, the documentation contract and diff whitespace checks
pass. No frontend code changed in this stage, so frontend/browser checks retain
the previous delivery's results and were not rerun. The overall goal remains active.

### Studio row-access runtime integration (September 9)

Added disabled-by-default storage for source table rules and direct/group value
assignments. Composite foreign keys constrain organization ownership and remove
assignments on membership/group deletion; SSO deactivation also clears direct
row assignments. The resolver reads the current persisted flag, active person,
organization membership and group values instead of trusting request parameters,
audit user ids or a previously loaded model.

Model/pivot rendering, model previews and field-value queries now compile with
the resolved scope. Their caches separate organization, source, person and scope.
The query runner revalidates an immutable in-process permit against the current
scope, statement and bindings before contacting the database. Restricted renders
skip global acceleration. Raw SQL, SQL bases, EXPLAIN, unscoped schema/profiles,
external rendering and userless jobs are refused for protected sources. Direct
reads of the shared managed file are conservatively refused for non-admins when
the organization has a protected connection, including aliases of that file.

This remains **internal integration, not an available Studio feature**. There is
no policy administration UI/API and no supported activation command. The local
additive migration was applied with every existing source disabled. The next
release requirements include connection alias/configuration controls, usable
scoped browsing and managed storage, the remaining statistics/export/tool audit,
delivery delegation and reviewed policy administration. See the current
[row-security status](studio-row-security.md) for exact supported and refused
paths; the overall access workstream and product goal remain open.

Verification: **2,237 backend tests passed / 7 skipped**, including **13 new
runtime tests** with real API results, two people and warm caches. Tests cover
current grant/group changes, offboarding, pivots/previews/filter choices, permit
binding, stale identities/source objects, cross-organization denial, avoidance
of global routers, shared-file reads and unsupported/userless operations. Pint
and diff whitespace checks pass. Frontend code is unchanged in this stage;
previous frontend/browser verification was not rerun or relabeled as new evidence.

### Connection review for row security (September 9)

Organizations that use row security now retain that enforcement state after the
last protected source is deleted or purged. Non-admin reads require an explicit
connection review: either table restrictions or deliberate unrestricted access.
Existing/new aliases do not inherit permission automatically. Review binds the
connection target, settings and stored encrypted credentials; changes invalidate
it, while cosmetic names/statuses preserve it. In-memory stale settings and old
query permits are refused even after the changed connection is reapproved.

Connection create/update paths shared by HTTP and the assistant require a current
administrator in enforced organizations, including explicit service principals.
Ordinary editor connection management remains available outside that mode. Browse
estimates now also hide global counts from unreviewed and managed-store sources.

This remains internal row-security work: reviewed policy administration and its
UI, scoped browsing/managed storage, delivery and the remaining enforcement audit
are still required before activation. The additive review/enforcement migration
was applied locally; existing sources and organizations remain disabled. The
larger product and distribution goal is still active.

Verification: **2,246 backend tests passed / 7 skipped**, including **nine new
connection-policy tests** and the previous 13 runtime tests. The real API tests
cover forbidden editor mutations, warmed alias reads, deliberate unrestricted
review, review invalidation, permit binding, source purge and service contexts.
Pint and whitespace checks pass. Frontend code did not change in this stage, so
no frontend/browser verification is claimed beyond the prior recorded runs.

### Scoped browsing and structural metadata (September 9)

Table previews and column profiles now compile with the current person's table
scope before limits or sampling. Profiles separate cache entries by resolved
identity and scope, so warmed global statistics or old assignments cannot supply
the current response. Foreign-key labels apply the target table's own policy and
fall back to visible raw identifiers when related labels are unavailable.

Restricted schema reads now provide the complete structural metadata with no
global row counts or unknown statistical fields. Warm reads sanitize without
changing the shared snapshot. Cold reads and explicit refreshes introspect without
counts and populate the full shared browse index; administrators can subsequently
refresh counts. This implements row restrictions, not table-name or column masking.

This remains internal integration with no supported activation UI/API. Managed
spreadsheet storage, policy administration, delivery/delegation and the remaining
enforcement audit are still release requirements. The wider editor, retention,
partner operations, distribution and observed usability work remains open.

Verification: **2,260 backend tests passed / 7 skipped**, including **14 new
browse/compiler tests**. Real SQLite API tests cover two people, warmed caches,
revocation, missing rules, sampling order, related labels, metadata sanitization
and cold/refreshed schema indexing. Compilation and binding checks cover all seven
dialects without claiming external-engine execution. Pint and whitespace checks
pass. No frontend code changed; previous frontend/browser results were not rerun
or relabeled as new evidence.

### Scoped spreadsheet reads and managed storage provenance (September 9)

Reviewed restricted connections can now query ordinary CSV/XLSX tables recorded
by the importer. The allowlist binds organization, table and canonical storage
file; unknown old copies and reserved acceleration tables cannot enter a scope,
even with an explicit `all` rule. Symlink aliases use the same file identity but
require their own connection review. Old managed files retain their guard after
upload-root changes; a new file's imports cannot authorize names in an old file.

Import revisions participate in resolved access fingerprints, invalidating scoped
profile/render caches and execution permits after replacement, including aliases.
The upload and acceleration writers now enforce separate table namespaces. UI
validation and filename suggestions match the server in all three languages.

Full-table import, replacement preview and global import history require an
administrator in an enforced organization. Legacy tables without file-bound
history require administrator reimport; ordinary names and dependent models can
be preserved. The additive storage-fingerprint migration was applied locally and
does not infer provenance from old connection metadata or enable row security.

Verification: **2,272 backend tests passed / 7 skipped**, including **12 new
storage/upload tests**, and **1,633 frontend tests in 172 files passed**. Backend
tests exercise actual CSV and XLSX data, model previews, two-person browsing,
warm caches, stale permits/reviews, aliases, root changes, reserved/unknown copies,
admin-only operations and legacy reimport. Pint, typechecking/production build,
lint/i18n and whitespace checks pass. Existing React Hook Form and bundle-size
advisories remain. Browser journeys were not rerun for this internal backend
integration and input-validation update; the previous 29 journeys remain prior
evidence only.

Row security remains unavailable for supported activation. Policy administration,
legacy-upload guidance, matching role-aware controls, delivery/delegation and the
remaining enforcement audit are still required. The full product goal remains
open.

### External publication and credential boundary (September 9)

An enforced organization's public/embed channels now verify every source in the
actual frozen publication before credential issuance, bootstrap, rendering or
assistant scope creation. Protected, unreviewed and managed sources are refused
even for an administrator issuer/session. Explicitly reviewed unrestricted
sources remain compatible. A draft remapping cannot authorize its old published
source, and a mixed graph cannot expose one widget as a partial bypass.

Existing tokens and warm caches are checked too: pinned tokens retain their
actual version, latest tokens/public links follow publication and rollback.
Public failures remain uniform 404 responses. Studio retrieval/update of a
protected public credential is blocked, while revocation remains available.
MCP sharing checks an unpublished draft before automatically publishing it, so
refusal leaves no new version or credential. Locked parameters are documented
as requiring bound queries; they do not delegate Studio row policies.

Verification: **2,282 backend tests passed / 7 skipped**, including **10 new
external-delegation tests**. Tests exercise live HTTP credentials and renders,
warm caches, bootstrap/assistant gates, settings changes, actual frozen sources,
publish/rollback, mixed graphs, managed/deleted sources, text-only publications,
missing snapshot entries and MCP tool handlers. Pint and whitespace checks pass.
Frontend/browser checks were not rerun for this backend-only stage; their previous
recorded runs remain prior evidence.

The mode remains internal and disabled for existing installations. Activation
impact/revocation UX, validated policy administration, delivery/export enforcement
and the remaining audit are still required; the full product goal stays open.

### Scheduled delivery identity and access-review UX (September 9)

Alerts and subscriptions now execute as the authenticated person who last saved
configuration, including destinations. Original creator attribution is preserved.
The server binds that identity; clients cannot choose another person. Jobs require
current organization role and resource access, carry the resolved identity through
renders, CSV/XLSX attachments and insight drill queries, and recheck configuration,
publication and access before dispatch and before insight narration. A stale job
cannot authorize an older configuration using the permissions of a newer one.

Published digests now include tabbed-layout widgets and retain the published widget
kind when a draft changes its query type. Governed alert histories hide values and
trigger timestamps from another person or after the stored scope changes.

The additive execution-principal migration was applied locally. It intentionally
leaves legacy schedules unbound in every installation; no creator-based backfill
is safe. The forms explain whose access will be used and flag configurations that
require review, in Portuguese, English and Spanish. An editor must verify recipients
and save again. Disabled items remain disabled. Upgrade guidance is documented in
notifications and self-hosting. Row security remains internal and disabled.

Verification: **2,295 backend tests passed / 7 skipped**, including **13 scoped
notification tests**; **1,635 frontend tests in 172 files passed**; **29 browser
journeys passed**. Pint, lint/i18n, typechecking/production build and whitespace
checks pass. Existing React Hook Form and bundle-size advisories remain. A real
isolated API/browser review at 390 px confirmed no horizontal overflow, successful
resave, warning removal and preservation of the disabled state; the desktop result
was visually inspected too. The temporary subscription was removed. Mail and HTTP
were faked in delivery tests; no real notifications were sent.

Remaining work includes validated policy administration and activation/recovery UX,
scoped export/tool/history audits, operational delivery failures, the wider editor
and retention improvements, partner operations, distribution and observed usability.
This stage does not complete the product plan or demonstrate superiority to Metabase.

### Administrator data-access inventory (September 9)

Settings → Data access now provides an administrator-only, searchable inventory of
connections, resource restrictions, row-review status, current models/analyses and
published dependencies. Table references are retained separately for live models
and frozen publications. Public links/latest embeds use the current publication;
active pinned embeds retain their actual older version. Destination counts repeat
under each contributing connection and the UI explains why they must not be added.
Missing versions, deleted dependencies and unavailable dashboards remain visible.

The read-only endpoint checks the current administrator membership even before
row enforcement exists, excludes foreign organizations and returns no SQL text,
connection addresses, secrets, credential values, embed subjects or locked params.
It does not query client databases, approve connections or activate restrictions.
Search, refresh/retry, expandable details and existing resource/history links work
in Portuguese, English and Spanish with phone-width containment.

Visual verification caught a SQL-model detection mismatch: the canonical model
format is `base: "sql"` with top-level `sql`. Both the inventory and notification
preflight now use that format. A new delivery regression proves actual validated
SQL-based models are refused before any render or partial digest under restricted
execution. Existing renderer/compiler denial remains in place.

Verification: **2,306 backend tests passed / 7 skipped**, including **10 inventory
tests** and the additional scoped-delivery regression. The frontend suite passed
**1,639 tests in 173 files**, followed by focused checks after adding frozen table
references. All **30 browser journeys passed**, with the inventory journey rerun
after the final table-reference changes. Desktop and 390 px screenshots were
visually inspected against the real isolated API, including the corrected SQL
model label. Pint, lint/i18n, typechecking/build and whitespace checks pass; existing
React Hook Form and chart-bundle advisories remain.

The inventory is preparation for reviewed policy administration, not a substitute
for it. Schema/type validation, assignment editing, effective-person previews,
transactional policy application, explicit external-credential recovery/revocation
and the remaining enforcement audit are still required. No activation or policy
write API was added; the wider product plan remains open.

### Reviewed row-policy replacement foundation (September 9)

An internal rule writer now validates the selected connection's fresh default-
namespace metadata, exact table/column names and current direct/group subjects.
Review tokens bind input, actor, source settings, existing rules, live schema and
membership. Replacement locks platform organization/source rows, rechecks state
and atomically replaces rules and grants. A failed insertion restores the prior
complete policy. Removing all rules works without opening an unavailable client
database and never reopens unrestricted access.

Value validation preserves text codes and large integral strings, checks native
integer bounds without float rounding, and rejects unsupported types or ambiguous
assignments. Group/direct overlap is deduplicated before the runtime value limit;
the writer also checks the current effective union. Managed spreadsheet policies
require importer-recorded ordinary tables; reserved and unknown copies are refused.
The source's enabled flag, connection approval and organization enforcement are
unchanged by this writer. No policy-writing HTTP endpoint or activation was added.

Verification: the full backend suite passed **2,361 tests / 7 skipped**, followed
by **56 focused writer/value cases** after adding a malformed-date regression.
Fourteen integration tests cover real two-person reads, changes/revocation,
qualified table identity, stale reviews, changes during metadata loading, rollback,
active-principal checks, composite tenant foreign keys, managed upload provenance
and exact identifiers above JavaScript's safe integer range. Type cases include
integer boundaries and representative engine spellings; they do not claim external-
engine execution. Pint, documentation and whitespace checks pass. No frontend code
changed; prior frontend/browser runs remain prior evidence.

The rule editor, current-policy loading, effective-person preview, explicit
connection approval, policy-aware schema/import-change handling and final
activation/enforcement audit remain open. Default-namespace introspection and
incomplete native precision/scale metadata are documented limits that must be
handled explicitly by that flow. The overall product goal remains active.


### Administrator row-rule preparation (September 9)

Settings → Data access now opens a responsive rule editor for each connection.
Administrators select physical tables, schema qualification, a supported filter
column and direct people/groups. New tables default to a filter with no grants;
whole-table access is explicit. The review step lists every table, subject and
exact value before replacing the complete configuration. Returning to editing
invalidates the review. Errors explain relevant corrections in all three languages
and receive focus without clearing input.

The GET/review/PUT API requires current administrator membership and scopes sources
and subjects to the current organization. An actor-bound load baseline prevents
lost updates between opening the editor and reviewing. Save also validates the
review token against current input, schema, source and membership. Conflicts preserve
unsaved work until an explicit reload. Metadata failures still allow all-rule removal.
HTTP normalization no longer trims policy values or converts empty keys to null;
large stored integers become strings before reaching JavaScript. Existing scalar
values retain their exact representation until edited.

Verification: **2,369 backend tests passed / 7 skipped**; **1,644 frontend tests
passed in 174 files**, with the final focused editor/inventory checks expanded after
adding localized validation feedback. All **31 browser journeys passed** against the
isolated backend, including save/reload and disabled-mode assertions. Desktop and
390 px rule-editor/review screenshots were visually inspected. Lint/i18n, build,
Pint and documentation checks pass; existing Hook Form/chart-bundle advisories remain.

Rules on disabled sources remain inactive; no activation or connection approval
control was added. Effective-person previews, supported activation with external-
credential impact/revocation, complete engine/type handling and the enforcement
release audit remain open. This completes rule preparation, not Studio isolation
or the wider product plan.


### Dashboard reading hierarchy and result context (September 9)

The reading toolbar now keeps refresh/sharing visible and groups subscriptions,
embedding, Excel/PDF export and version history in one menu at every width. Role
boundaries and cancellable PDF progress remain intact. Titles use two lines;
publication metadata sits separately and explicitly names the layout. Per-analysis
Data information exposes the server's calculation/copy/cache metadata on demand,
including missing times and failed refreshes, without asserting source freshness.

Manual and automatic refresh target only the current dashboard's reading renders.
Active results refetch with current filters; inactive tab/filter variants become
stale for later use. Other dashboards and draft results remain untouched. Downloads
now name their loaded-result scope. The same shared renderer still resolves mobile
cards, and the browser check waits for that resolution before inspecting screenshots.

Focused tests cover reader/editor action boundaries, keyboard export/focus return,
PDF progress/cancellation, scoped refresh and metadata dialogs. The full frontend
suite passed **1,644 tests in 175 files**; all **32 browser journeys passed**.
Lint/i18n (3,257 keys), TypeScript/production build, focused regression checks and
documentation contracts pass, with the existing Hook Form/chunk-size advisories.
Browser and visual verification includes real filtered refresh, a long title, layout-publication labeling, result details,
downloads and desktop/390 px reading. No backend implementation changed in this stage.

The wider editor/dashboard workstream remains open: pivot preferences, a complete
accessibility audit and alternatives to dragging still need delivery. A code read
also identified an autosave recovery gap to address next: failed saves leave the
layout dirty, but the editor can still show an older saved timestamp; Done flushes
without awaiting success. Add failure/retry and navigation regression coverage
before considering the authoring flow complete. Access activation, retention,
partner operations, site/distribution and observed-user validation remain open.

### Acknowledged dashboard saving and recovery (September 9)

The autosave gap identified above is now addressed. Pending edits and failed saves
no longer display an older saved timestamp. Errors receive keyboard focus and offer
retry without clearing the current draft. Done, Save and leave, and Publish await
acknowledgement; failed persistence keeps editing open and prevents publication.
Discard queues restoration behind earlier writes and retains the draft/backup if
restoration fails. Finishing controls prevent concurrent authoring interactions.

Complete-document writes are serialized per dashboard across editor remounts in the
same browser. Editing-session and authentication-generation checks reject obsolete
queued work and late cache/store updates. In-app navigation provides explicit save,
stay and leave-without-saving choices. A beforeunload handler requests the browser's
unsaved-work warning. This is in-memory recovery, not offline persistence, and does
not provide optimistic concurrency between different browsers or simultaneous authors.
See [analysis editing](analysis-editor.md#saving-a-dashboard-draft).

Verification: the full frontend suite passed **1,658 tests in 178 files**, followed
by **15 focused cases** including the final unload/focus checks. All **34 browser
journeys passed**, including real API writes with simulated save/restore failures,
delayed acknowledgement and publication ordering. Desktop and 390 px error states
were visually inspected. Lint/i18n and production build pass with existing advisories.
Later session-isolation checks below also exercise these authoring flows.

### Separate browser sessions for different people (September 9)

The audit found that sign-in/out removed only membership data from the shared cache.
Authentication transitions now clear the complete query/mutation caches and loaded
editor, model, exploration and assistant state. Protected page content remounts to
clear local forms. Tab scratch storage is removed while interface preferences stay.
Unowned legacy SQL history is no longer imported from localStorage; current query
history remains governed by the server.

Studio JSON/download/SSE transports capture an authentication generation, cancel old
requests and reject late responses. An old success cannot refill the new cache, an
old 401/419 cannot sign out the new person, and old bootstrap/SSO work cannot replace
the newer profile. Assistant event application and cleanup also check the generation.
Dashboard autosave uses it in addition to the editing-session stamp. Ended sessions
do not forward their private route/query into the next login; explicit anonymous
deep links retain their return behavior. See [browser session isolation](session-isolation.md).

Verification: the full frontend suite passed **1,668 tests in 179 files**, followed
by **40 focused cases** after adding mutation/SSE and route-state regressions. The
full browser suite passed **35 journeys**; the **7 affected authentication, session
switching and autosave journeys** passed again after the final route guard changes.
The real session-switch journey delays the second person's dashboard response and
checks that the first person's cached cards never appear, without reloading the SPA.
Final lint/i18n, TypeScript/build, documentation contracts and whitespace checks pass;
the existing React Hook Form and chart-bundle advisories remain. No backend
implementation changed in these two stages.

The product goal remains open. These changes do not activate row restrictions or
prove usability superiority. Next editor work includes pivot preferences, alternatives
to dragging and a full accessibility audit. The separate access activation/enforcement
audit, retention features, partner operations, site/demo/distribution and observed
customer validation also remain required.

### Pivot configuration and alternatives to dragging (September 9)

The pivot editor now uses a result area and the Data / Visual / Interactions
inspector. Model selection/catalog and filters share Data; Visual explains each
total/subtotal preference; Interactions keeps the existing drill configuration.
On phones the inspector comes first and Rows/Columns/Values stack. The row/date
labels wrap, and date grouping uses a standard keyboard-selectable list with an
explicit original-date choice.

Each entry has an action menu for reordering, moving between compatible zones and
removing it. The menu explains type/capacity restrictions, preserves date buckets
between axes and uses the same compatibility rules as dragging. Focus follows a
moved entry and announces its zone/position; removal returns focus to the source
zone's Add action. These operations retain normal spec persistence and undo/redo.

Testing the preferences exposed a shared-renderer/export gap: grand totals could
vanish when row totals were off. The renderer now provides separately labeled
measure totals in that case. Tabular reading/export also retains grand totals when
column totals are off. Values remain server-calculated, including averages and
nulls; the frontend never derives totals by adding visible cells.

Verification: the full frontend suite passed **1,686 tests in 182 files** and all
**36 browser journeys passed**. After the final layout/typing adjustments, **38
focused cases** and the real pivot browser journey passed again. The browser flow
moves/reorders fields, saves/reopens the exact spec and checks independent totals.
Eight total-option combinations verify renderer geometry and export values.
Desktop and 390 px screenshots were inspected, including a visible grand total and
the dark mobile preferences. Lint/i18n (3,280 keys), production build, documentation
and whitespace checks pass; existing Hook Form/chart-bundle advisories remain.
No backend implementation changed in this stage.

This completes the pivot inspector and explicit pivot move/reorder controls. A full
accessibility/contrast/assistive-technology audit and equivalent dashboard geometry
controls remain open, alongside access activation/enforcement, retention, partner
operations, site/demo/distribution and observed customer validation. The product
goal remains active.


### Dashboard position and size without dragging (September 9)

Analysis and text cards now offer Position and size in edit mode, including touch
menus and keyboard operation. The dialog has labeled position/dimension fields,
full/half/third-width presets, one-step moves, a bottom-placement action and a
preview of the original layout. Cancel does not change the draft. Applying uses
normal autosave and returns focus to the card. Invalid bounds, same-tab collisions
and stale editing sessions retain the form values with a focused explanation.

The grid preserves authored gaps in editing and reading instead of automatically
compacting cards upward. Dragging/resizing into occupied space is blocked rather
than displacing another card. New analyses use space beside the last row when it
fits, or start below existing cards. No-op grid callbacks do not mark a draft dirty.
Form updates copy only geometry; text, bindings, styles and other tabs survive.
Legacy overlaps are not automatically repaired. On phones/tablets the form still
edits original coordinates while the page uses its ordinary responsive layout;
reflowed positions are never saved over the desktop document.

Verification: **1,702 frontend tests in 184 files** and **37 browser journeys** pass.
The new browser journey checks blocked dragging, keyboard review/application,
focus return, real API persistence, touch controls, collision recovery, unchanged
other-tab/content/style data and exact desktop placement after publication/reload.
Its initial timeout was a test-device mismatch: viewport resizing alone retained
mouse media features while the test sought a touch-only menu. Explicit touch
emulation resolved that mismatch, and the focused journey plus full suite pass.
Desktop and 390 px dialog screenshots were visually inspected. Lint/i18n (3,302
keys), production build, 10 documentation contract cases and whitespace checks
pass. Existing Hook Form/chart-bundle advisories remain. No backend implementation
changed in this stage. See [analysis editing](analysis-editor.md#arranging-dashboard-cards).

This completes the explicit dashboard geometry controls. The broader accessibility
and contrast audit, Studio access activation/enforcement, retention features,
partner operations, site/demo/distribution and observed customer validation remain
open. The full product objective remains active.

### Core accessibility checks and first audit fixes (September 9)

Added a localized first-tab-stop skip link with main-region focus, main landmarks
and primary headings on authentication/analysis entry screens, and document-language
synchronization. Shared ordinary/pivot tables now expose named keyboard-scrollable
regions with visible focus in Studio, embeds and public pages. These scrolling
controls do not yet make pointer drill-down actions keyboard-operable.

Measured light success/warning text at about 3.3:1/3.2:1 on white, with lower contrast
on tinted badges. Revised semantic status and secondary-text defaults, including
dark neutral badges, and improved the profile initial's dark-theme contrast. A
regression reads the actual shipped Studio/embed tokens and checks ordinary text
and tinted badges against both default surfaces at 4.5:1. Custom accents and every
chart/control combination remain outside that check.

Added axe browser scans for Login, Home, Sales Demo, visual-analysis entry and Team
settings in light/dark themes. JSON reports retain unresolved/incomplete findings.
The keyboard journey verifies the skip link on desktop/390 px, actual table/pivot
Arrow-key scrolling, focus indication and English-to-Portuguese document language.
The audit also identified missing optional form-description references and pointer-
only table/pivot drill-down. These remain explicit next fixes, along with manual
contrast review of uncertain SVG/overlap nodes and assistive-technology validation.
See [accessibility scope and findings](accessibility.md).

Verification: **1,706 frontend tests in 185 files** and **40 browser journeys** pass.
Lint/i18n (3,303 keys) and production build pass; existing Hook Form/chart-bundle
advisories remain. Desktop light/dashboard, dark/Home and focused pivot screenshots
were inspected, and scan reports/screenshots retained as review artifacts. This is
partial accessibility progress, not a complete audit or conformance claim. No backend
implementation changed. Access activation/enforcement, retention, partner operations,
site/demo/distribution and observed customer comparison also remain open.


### Keyboard data actions, form associations and working exploration (September 9)

Table and pivot drill controls now use native buttons with contextual localized
names, Enter/Space support and visible focus. Ordinary rows keep original indices
through grouping; pivot cells/subtotals keep paths, measure and nullable values.
Links remain separate, totals stay plain and missing handlers do not produce fake
actions. Explore focuses its inline actions and restores source/result focus on
cancel/application. Shared block controls work through existing handlers; no access
or server query policy was changed.

Form descriptions/messages register their mounted IDs with the containing field.
Controls combine those IDs with external help, update optional/custom descriptions,
associate focused validation errors and remove obsolete references on recovery.
Login clean/error scans now have no invalid-description findings. Error-state scans
also exposed low dark destructive-text contrast; text/button/hover defaults were
corrected and added to the contrast regression.

The real Explore journey exposed a disposed PreviewRunner reused after StrictMode's
effect replay. The hook now creates a fresh runner per effect setup and disposes
that owned instance on cleanup. Regression tests prove replay can produce results,
old requests are aborted and late old responses cannot replace the new question.
A live browser goes from an aggregate country row through See detail to multiple
actual source records restricted to that country.

Verification: **1,715 frontend tests in 189 files**, **41 browser journeys**, lint,
i18n (3,303 keys) and production build pass. The data-action journey passed again
with an additional real detail-response assertion. Table/pivot keyboard captures
and dark login errors were visually inspected. Existing Hook Form/chart-bundle
advisories remain; no backend implementation changed. Wider accessibility, Studio
row-access activation, retention, partner operations and distribution/customer
validation remain open.

**Next functional priority found by the live test:** a published layout binding
with `target: field` changed the Country selection to BR but left all five countries
in the model result. `paramsForWidget` drops field bindings, claiming future server
compilation, while the current renderer merges declared parameter filters. The UI
already offers these field bindings. Implement and verify their full published/draft,
cache and external-scope behavior; do not present a changed control as a filtered
result. The keyboard regression above uses declared model/pivot parameters and the
supported `target: param` binding, and does not claim to resolve this separate gap.
The full product objective remains active.


### Dataset field filters across rendering channels (September 9)

Resolved the functional gap identified in the preceding live journey: a dashboard
`target: field` binding now changes the actual model/pivot query without declaring
widget parameters. Studio, embed and public clients send a separate `filters` map;
field selections participate in request identity, stale-response checks, fullscreen
queries and export-cache lookup. Saving bindings, publishing and rolling back also
invalidate renders scoped to that dashboard. Optional field defaults can be cleared
in external stores without immediately restoring the default.

SpecSourceResolver carries a trusted transient dashboard document with each scoped
widget, matching the draft/published/pinned spec and dataset. FieldBindingResolver
adds literal semantic conditions before routing and caching and recomputes the
transient spec hash. Definitions/operators never come from a render request. Saved
specs and published snapshots stay unchanged. Frozen delivery renders use the same
field defaults. Existing parameter filters remain a separate input path, including
when the same key is used by a SQL parameter and a dashboard field filter.

Equality, multi-value filters, open calendar ranges, required values and legacy
alphabetic comparison operators are covered. Datetime ranges include the full end
day. Invalid values/references fail instead of quietly returning all rows. Embed
requests are intersected with the token's allow list and locked values win last;
public requests are limited to published filter keys. Embed bootstrap chips now
show the token's effective locked value instead of an unrelated author default.

Verification: **2,381 backend tests pass (7 skipped)**, **1,723 frontend tests in
189 files**, and **42 browser journeys** pass. New backend cases assert real totals,
cache separation, draft/published isolation, viewer restrictions, defaults, pivots,
ranges, parameter-name collisions and external scopes. Additional routing cases
compare filtered blocks on source, materialized and pre-aggregated data. The browser
journey now exercises both binding kinds and changes real table/pivot results in
Studio, a public link and an embed, including a locked embed session. Public table
and mobile pivot screenshots were inspected and retained with the other captures.
Lint/i18n (3,303 keys), production build and whitespace checks pass; existing Hook
Form/chart-bundle advisories remain.

The first full backend run identified a legacy `eq` compatibility expectation;
that spelling now remains persisted and executes as equality. The documentation
index check also caught the missing README link, which was added. A viewer journey
exceeded its 30-second budget during concurrent backend/frontend/browser checks;
the complete browser suite then passed in isolation (34.7 seconds), including that
journey, without changing its timeout or assertions. See [field-filter behavior and
API scope](dashboard-filters.md).

**Next UX follow-up found during this inspection:** embed bootstrap currently marks
explicitly token-pinned filters as locked, but the client does not use `allow` to
hide/disable other non-adjustable filter controls. A key outside `allow` is correctly
ignored on the server yet can still look adjustable. Align those controls with the
credential and avoid offering table/pivot drill buttons when no adjustable target
exists. The wider accessibility audit, Studio row-access activation/enforcement,
retention features, partner operations, site/demo/distribution and observed customer
validation also remain open. The full product objective remains active.


### Embed controls follow credential scope and token renewal (September 9)

Embed bootstrap now marks non-adjustable filters read-only, including when the
token has no allow list. Explicit parameter bindings retain their existing ability
to send an allow-listed destination name. Pinned filter keys still win over allow.
The filter store refuses read-only changes; bootstrap drops selections whose keys
are unknown or no longer adjustable. Embed/public table, pivot and chart handlers
are now omitted when drill metadata has no filter-mode destination in the current
adjustable key set, so those cards no longer advertise an action that cannot apply.
This is a destination-level check; individual null/missing drill hits can still
resolve to no action and remain part of the wider accessibility follow-up.

A refreshed token reloads permission metadata even while the previous token was
still valid. The previous document, cached cells and fullscreen content disappear
during that transition. A session epoch rejects old bootstrap/render successes and
failures, including when old and new render parameter keys are identical. A new
host initialization likewise starts with clean reading state. Tokens remain in
memory and are sent using the existing authorization-header transport.

Verification: the complete frontend suite passes **1,732 tests in 191 files**;
**42 browser journeys** pass (28.1 seconds). Real table/pivot component tests exercise
keyboard activation and unavailable destinations in both external entries. Store
regressions cover active renewal, lost permissions, identical-key late responses
and obsolete authentication failures. The live field-filter journey goes through
adjustable → pinned → no allow list → adjustable credentials in the SAME iframe,
checking both real rows and disappearance/restoration of keyboard actions. A
read-only embed capture was inspected and retained. Lint/i18n (3,303 keys), build
and whitespace checks pass, with existing Hook Form/chart-bundle advisories.
Backend bootstrap tests verify allow lists, pinned values and explicitly mapped
parameter destinations against actual query results. The complete backend suite
passes **2,383 tests (7 skipped)**.

**Next filter-contract audit identified by source inspection:** parameter bindings
still send remapped SQL names, while the public render endpoint intersects request
params with dashboard filter keys. A binding such as `selection → region` can
therefore be dropped on public links; defaults and locked aliases also need a
single explicit server-side mapping contract. The new allow-list UI preserves the
already-supported embed destination-name behavior; it does not claim to resolve
that separate remapping gap. Complete this contract before presenting every binding
kind as equivalent across channels. The broader Studio row-access activation,
accessibility, retention, partner operations, distribution and customer validation
remain unfinished; the full product goal stays active.


### Canonical filter mappings across delivery channels (September 9)

DashboardFilterResolver now resolves the trusted dashboard document before query
compilation. Canonical filter keys map to SQL parameter destinations for SQL,
model and pivot cards, as well as dataset fields. Studio, public links, embeds,
assistant reads and frozen deliveries use the same defaults and binding rules.
Explicit clearing differs from a missing value; a missing dashboard default can
retain the widget's own parameter default. Canonical selections win over legacy
raw destinations. Conflicting assignments and incompatible locks fail explicitly.

Public reads accept only destinations authorized by the publication, including
when a filter key coincides with an unrelated declared SQL parameter. Embed allow
lists recognize filter keys and mapped destinations; locked aliases propagate to
their bound parameters. Read-only chips show the effective value, or “Defined per
chart” when the fixed value differs across cards. Cache and PDF-export lookups
include canonical filter values as well as legacy parameter values.

The backend verification before the subsequent preview stage passed 2,398 tests
(7 skipped). Four PDF test fixtures were updated for the new cache key and passed.
The browser suite passed all 42 journeys, including remapped parameters on public
links and token renewal in the same iframe. A mobile geometry assertion exposed
non-atomic measurements: sequential card reads could straddle a header reflow.
The helper now captures all rectangles in one browser evaluation, preserving every
alignment/overlap threshold; 30 repetitions and the full browser suite passed.
See [dashboard filters](dashboard-filters.md) for the API contract.

### Test a person's proposed table access (September 9)

The reviewed rule editor now offers a person/table selector and a real sample of
up to 20 permitted rows. Direct/group assignments use the same typed union helper
as live resolution; the table scope compiler restricts rows before sampling.
Empty assignments, missing connection permission, whole-table rules and the
administrator bypass have distinct explanations in Portuguese, English and Spanish.
Changing the selection or returning to editing removes the previous sample. Review
headings receive focus only when entering review, preserving keyboard focus during
a preview query.

The administrator-only endpoint binds the sample to the actor's reviewed proposal
and current source/schema/membership state, executes as that administrator and
checks state again before returning results. It never saves rules, activates
protection, impersonates a session or uses a shared result cache. Actual row tests
compare the preview with saved-policy resolver/permit execution and reject changed
membership during the query. The mobile browser journey uses its own organization
so concurrent unrelated membership changes do not invalidate its review baseline.

This closes the single-table preview step. Connection approval, activation-impact
UX and the wider enforcement/engine audit still precede supported activation.
Model/dashboard-wide previews, broader accessibility, retention, partner operations,
distribution and customer validation remain open. The full goal remains active.


Verification after these two stages: **2,404 backend tests pass (7 skipped)**,
**1,738 frontend tests in 191 files** pass, and **42 browser journeys** pass
(25.2 seconds). The final keyboard check caught loss of focus while the preview
fieldset was disabled; successful queries now restore the initiating button once,
and errors retain the actionable alert's focus. The eight editor tests, lint/i18n
(3,321 keys) and production build pass after that correction. Existing Hook Form
and chart-bundle advisories remain. The final mobile sample was inspected and
retained with the product-review captures. No customer installation or published
site was changed.


### Historical query access and SQL tool identities (September 9)

The audit found that ownership of an old query alone exposed its SQL, driver error
and counts after row permissions changed. History now keeps activity metadata while
withholding those details for governed non-admins unless a live, explicitly
unrestricted connection review matches the execution's settings fingerprint. The
same predicate controls SQL-text search, preventing result counts/ids from becoming
a way to inspect hidden literals. Existing resource visibility still applies.

New audit rows record an internal source fingerprint; legacy rows remain unbound.
Changed targets, stale reviews, managed storage and deleted/missing connections do
not reopen historical details. The UI explains the restriction, removes restore
and insert actions, distinguishes hidden counts from zero and conceals cached server
details while checking access again. Local copies already received are not erased.

SqlProbeRunner now forwards its explicit User to QueryRunner, closing a seam where
an administrator's browser identity could replace the service's editor identity.
Real HTTP/assistant and MCP token tests verify denial of arbitrary restricted SQL;
a legitimate explicit administrator service probe still works. The preview audit
source was shortened to `policy_preview` to fit the actual 16-character column.
The new fingerprint migration is additive and was exercised only in isolated tests.

This advances the activation audit. Connection approval/activation UX, remaining
query/export/acceleration paths and external-engine execution still need work;
broader product/distribution/customer validation requirements remain open.


Verification: **2,412 backend tests pass (7 skipped)** and **1,740 frontend tests
in 191 files** pass. The targeted history and SQL-tool cases include real SQLite
execution and the actual MCP JSON-RPC route. React tests verify the explanatory
state, disabled restore/insert controls and suppression of cached SQL while a
reopened detail waits for updated permissions. Pint, lint/i18n (3,322 keys),
production build and whitespace checks pass; existing Hook Form/chart-bundle
advisories remain. This stage did not rerun or claim additional browser journeys
or external-engine execution. No user database was migrated or activated.


### Acceleration access and source fallback (September 9)

Acceleration configuration/refresh/delete endpoints now require model Edit
permission; merely viewing a restricted collection does not authorize those writes.
In governed organizations the global-copy controls and run statistics require a
current administrator. Model payloads mask global counts/timestamps/errors; rollup
listings withhold copy statistics and usage suggestions. Both panels explain the
restriction instead of offering controls the server will refuse.

Non-admin and external renders in governed organizations bypass global rollups and
materializations, including when the original source is explicitly unrestricted.
They use the approved source and its current row rules rather than attempting an
unauthorized read from the shared managed file. Internal refreshes refuse an
unidentified/non-admin actor before their failure handler changes a healthy copy.
Maintenance cleanup remains available when models or storage are removed.

Per-person acceleration and reviewed execution identities for scheduled global
refreshes are still unfinished. This gate is documented as an activation limitation,
not presented as completion of those features. Export/remaining metadata/engine
checks, connection activation UX and the wider product/distribution work remain open.


The full regression run caught a per-card query added to model listing. The
response now resolves the organization/reader decision once for its page; render
and refresh authorization still re-resolve independently. The existing constant
query-count test passes without relaxing its assertion, and the restricted model
listing still masks copy statistics. This is a response snapshot, not a reusable
execution permission.

Verification for acceleration access: **2,417 backend tests passed (7 skipped)**,
13,814 assertions, and **1,742 frontend tests in 191 files passed**. The final
backend rerun includes the constant-query-count fix and masking on model listings.
This evidence is from the completed regression runs; it does not add a browser
journey or external-engine result.

### Fullscreen reading, focus and refresh recovery (September 9)

Studio's expanded analysis now contains keyboard focus, opens on its Close action
and exposes Visualization / Data as named arrow-key tabs. Escape dismisses the
current menu or nested alert dialog before the expanded view. Closing returns to
the invoking control; expansion from a touch menu returns to that card's menu.
Direct links fall back to an available card action or the main region.

The responsive header keeps Refresh and Close visible, with exports and alert
configuration in a labeled actions menu. Data has a named scroll region, table
caption, column scopes and labels for otherwise unnamed headers. The table and
exports still use the existing returned block and dashboard filter/cache scope.

A failed refresh removes the previous result from both fullscreen tabs and its
underlying Studio card. Fullscreen exports are disabled during loading or after
failure; retry keeps the selected tab and displays the recovered result. This
change does not assert the broader dashboard-export or public/embed audit is done.

Verification: **1,747 frontend tests in 192 files passed**. The new component
cases exercise tab focus, menu and alert dismissal, exact exported values, failed
refresh withholding and recovery, including the underlying dashboard card.
**Twelve browser journeys passed**, including the four new fullscreen journeys,
existing dashboard/filter/export and editor/viewer journeys, and core light/dark
accessibility scans. The new Data-state axe scan reported no violations without
rule exclusions. Desktop keyboard, 390 px layout, real touch-menu focus return and
direct-link closure were exercised; mobile screenshots were visually inspected.

Lint/i18n (**3,327 keys**), TypeScript/production build, seven documentation tests
and whitespace checks pass. Existing Hook Form/chunk advisories remain. The test
backend used the existing isolated SQLite installation and applied its pending
audit migration there; no default application database was migrated. No backend
implementation changed in this stage. Wider accessibility and public/embed reading,
retention, partner operations, access activation, distribution and observed-user
validation remain open; the product goal is still active.

### Standalone fullscreen reading (September 9)

The embed and anonymous-page expanded readers now share a modal focus scope,
keyboard tabs and a responsive header. Closing restores the invoking control;
iframe focus can scroll it into view. Data provides a named scroll region, caption
and scoped/fallback column headers. The embed keeps its CSV/XLSX capabilities in
Downloads, while the public reader supplies no download action. The shared reader
imports neither Studio state/styles nor spreadsheet writers.

Loading is announced and repeated refresh/download actions are disabled. A render
error is visible in either tab and withholds the cached table; recovery retains
the selected tab. Expiry/revocation still uses each channel's whole-page terminal
state and removes the fullscreen portal.

Verification: **1,753 frontend tests in 193 files passed**, including six new
component cases. **Nine browser journeys passed**, covering the new standalone
readers, existing embed handshake/integration and anonymous sharing, plus all four
Studio fullscreen journeys. The new tests use the isolated backend: iframe CSV
is a real download, public revocation calls the real API, and embed expiry is a
simulated 401 response. Both readers were inspected at 390 px; the public Data
state had zero axe violations and zero incomplete findings without exclusions.
Lint/i18n, CSS separation and TypeScript/production build pass, with the existing
Hook Form/chunk advisories. No backend implementation changed.

This advances editor/dashboard accessibility and the software-house integration
experience. Full assistive-technology/zoom/chart interaction validation, broader
access activation, retention, partner operations, distribution and observed-user
comparison remain open; the goal remains active.

### Percentage-change alerts (September 9)

Alerts now offer Percentage change and editable drop/rise presets. A drop greater
than 10% sets `< -10`; the interface shows percent units and keeps the detailed
formula/axis requirements in an expandable explanation. The evaluator compares
consecutive daily or monthly buckets on a strictly ascending date axis. It rejects
zero baselines, ambiguous axes, missing final periods and non-finite/missing values
in the returned block, rather than treating an undefined percentage as a trigger.
The comparison uses rendered values; earlier query/render null-to-zero conversions
are not reversed by this feature.

Scheduled messages carry percentage units, both dates and both values. Insight
findings use the same evaluator and retain the comparison. Changing the watched
condition clears its prior reading and trigger time so a percentage is not reused
as a currency amount and an old cooldown does not suppress a new condition. Existing
execution-principal, access, destination and cooldown checks remain in place.

Migration `2026_09_09_110000_expand_alert_aggregation` widens the old five-character
column to twenty while retaining existing settings. Down refuses to truncate a
new-mode configuration, including a soft-deleted one. The migration was applied
only to the isolated browser-test database and automated test databases.

Verification: **2,440 backend tests passed (7 skipped)**, **1,754 frontend tests in
193 files passed**, and **five browser journeys passed**. A real SQLite widget
render proves the 100 → 75 drop is -25%, includes dates/values in fake mail, and
honors cooldown. Invalid categories do not send; unit cases cover gaps, leap dates,
negative and zero bases, non-finite/overflow values and date-axis ambiguity. Insight
text retains units/evidence, and the migration rollback guard is exercised.
The browser creates a disabled rule through the real API, reopens it and verifies
saved mode/operator/threshold; no real message is sent. Mobile layout was visually
inspected. Lint/i18n (3,334 keys), production build, Pint and whitespace checks pass,
with the existing Hook Form/chart-bundle advisories.

Percentage-change configuration is delivered, not the whole retention workstream.
Period goals, stale-data alerts and broader delivery health/controls remain open.
The next delivery below completes condition preflight feedback and metric discovery
for renamed chart series. The full product/access/partner/distribution/customer
validation goal remains active.


### Alert condition preview and metric discovery (September 9)

Alert forms in the analysis editor and fullscreen dashboard now discover numeric
metrics from the saved live widget render. This fixes the mismatch between raw
query columns and renamed series or KPI labels. An old metric that no longer
exists is retained with a warning until the author chooses its replacement.

The new **Test condition** action reports the numeric reading, condition outcome,
comparison dates/values and evaluation time. Unavailable comparisons are explained;
query/access failures can be retried. Previous outcomes are hidden after condition
changes, including late responses. Preview uses default parameters and current
editor access; the interface explains that dashboard filters do not apply. It
refreshes the result cache and shows materialized-copy age and row truncation when
present. It sends no messages and changes no alerts, prior readings or cooldowns.

The endpoint is authenticated, tenant-scoped, edit-gated and render-rate-limited.
It uses the existing renderer and alert evaluator, accepts no client-provided
render block or execution identity, and maintains the current row-access scope.
CRUD remains independent so unavailable data does not block alert maintenance.
There is no new migration or change to deployment configuration.

Verification: **2,446 backend tests passed (7 skipped)** and **1,757 frontend tests
in 193 files passed**. Real SQLite tests verify renamed series, default-parameter
scope, refreshed values after a warm cache, comparable/non-comparable periods,
quiet versus matched conditions, unchanged saved alert rows, no mail/queue/HTTP
transport, viewer/tenant/resource denials and current row grants after changes.
Component tests cover explicit metric replacement, no-recipient condition tests,
late responses, failed-test recovery and truncation/copy-age information.

**Six browser journeys passed**, including a real renamed-series preview (100 to
75 = -25%), threshold editing, rejection of a missing month, correction to a sum,
and saving a disabled alert with no trigger history. Existing percentage-alert
save/reopen and four fullscreen journeys also pass. The new mobile screenshot was
visually inspected at 390 px, and its axe scan reported zero violations without
rule exclusions. TypeScript/production build, lint/i18n (3,350 keys), Pint,
seven documentation tests and whitespace checks pass. Existing chart-bundle and
Hook Form advisories remain. Browser tests used the isolated SQLite installation;
no real message was sent and no default application database was migrated.

This completes the previously noted alert-authoring gap. Period goals, staleness
alerts, delivery health, remaining access/partner work, distribution and real-user
comparison remain open; the overall product goal is still active.


### Local website and reproducible sales example (September 9)

The local Astro site now focuses on small businesses and software houses, with
a guided interactive sales example, a CSV-to-dashboard tutorial, an integration
workflow, a dated comparison with official Metabase sources and an offer that
distinguishes available self-hosted software from unconfirmed managed hosting.
The example runs in the browser with fictional data; it is not the full Studio.
Its CSV is maintained in `examples/sales-dashboard/` and is also exercised through
the actual upload, business-kit creation and widget-render APIs. The fixture has
36 orders, 30 paid orders and BRL 14,130 in paid sales; August has 10 paid orders
and BRL 5,060. Technical reference downloads use this checkout's documentation.

Verification: the final site build succeeded (20 pages), Astro checked 39 files
with zero errors, warnings or hints, and all nine browser tests passed. Coverage
includes filters, exact CSV download, independent tab state, reset, no-JavaScript
reading, mobile navigation and automated accessibility checks on six pages.
The focused backend upload, kit and documentation suite passed 25 tests with
479 assertions. These are focused checks, not a new full-application regression
run or evidence of comparative usability with real users.

The existing `site/` Git ignore rule was preserved: the website changes are local
and are not included in the public repository diff. The example fixture,
comparison protocol and backend verification are in the repository workspace.
Nothing was deployed or published, and no pilot outreach was performed. Full
Studio demo preparation, distribution, remaining product work and observed
user comparisons remain open. The overall goal remains active.


### Date-column age alerts (September 9)

Authors can now choose **Time since latest date (hours)**, select a date column
from a saved table analysis, use 24/48/168-hour presets and test the condition
before saving. The preview reports the latest observed instant, elapsed hours
and the outcome. Changing condition families resets incompatible metric/threshold
selections; reopening an existing rule preserves its selected date and units.
The form explains that it watches the configured result, not ingestion status.

The shared evaluator selects the maximum date independently of row order, honors
explicit offsets and interprets unzoned timestamps/date-only values in UTC.
Invalid dates, future dates, empty results, missing columns and row/cell truncation
refuse evaluation rather than manufacturing a healthy zero or sending an alert.
Numeric epochs, ambiguous local dates and monthly chart buckets are not inferred.
Scheduled checks refresh the result cache, retain the existing execution-access
checks/cooldown and include hours plus the latest date in notification conditions.
An eligible materialized copy can still answer; this does not initiate ingestion
or materialization. Failed evaluations retain the previous reading and use the
existing job error path; a delivery-health interface remains open.

Real SQLite tests cover API discovery/preview, creation, fake-mail delivery,
cooldown, recovery after new records arrive with a warm cache, effective PATCH
validation, future/invalid values and renderer truncation. A model-backed test
proves that the latest date changes with the current editor's row grants and
cannot be replaced by a client-supplied execution identity. Existing editor/tenant
restrictions also cover date discovery. Rollback refuses to narrow the existing
aggregation column while date-age configurations remain. No new migration was
introduced; the previously prepared aggregation-width migration is reused.

Verification: **2,467 backend tests passed (7 skipped)** and **1,759 frontend tests
in 193 files passed** in the full regression runs. **Three browser journeys passed**
for date age, percentage change and alert preview. The date-age journey verifies
a stale result, future-date correction, a fresh result, editable presets and
saving/reopening a disabled rule. Its 390-pixel screenshot was visually inspected;
the dialog has no horizontal overflow and the automated accessibility scan reports
zero violations without exclusions. Production build/typecheck, lint, Pint and
translation parity pass (3,360 keys in Portuguese, English and Spanish). Existing
chart-bundle and Hook Form advisories remain. A final focused check covers
documentation and rollback after clarifying the migration's refusal message.

The browser used a separate temporary SQLite installation and storage directory;
its owned server was stopped. No real notification was sent, no default application
database was migrated and nothing was deployed. Period goals, broader delivery
controls, remaining access/partner work, distribution and real-user comparisons
remain open; the overall goal remains active.


### Latest alert attempt and delivery status (September 9)

The alert list now reports the latest scheduled attempt's time and outcome:
started without a recorded completion, condition not met, sending accepted,
partial delivery, failed, unavailable or skipped. Expandable details explain
what to check next and link to the existing delivery settings when appropriate.
Accepted/failed/skipped counts come from actual channel results and completed
inline-email sends. Interrupted inline mail keeps its existing retry behavior
and reports unknown partial acceptance without invented counts. Acceptance is
explicitly distinguished from an inbox-delivery or read receipt.

Saving an alert clears the previous evaluation, while condition preview remains
read-only with respect to that status. The open, foreground dialog polls the list
every 30 seconds. On mobile, edit/delete/enable actions now sit below the content,
giving diagnostic text the available width. Desktop keeps the compact action row.

The worker records fixed reason codes rather than exception text, SQL, bindings,
addresses or remote response bodies. Governed organizations apply the current
execution-person and scope checks before exposing the result. Run identifiers
and configuration fingerprints prevent late attempts from overwriting newer
results or resaved rules. Shared queue locks serialize simultaneous evaluations
of the same alert; this does not guarantee exactly-once delivery after a partial
transport failure. Recording failure does not itself interrupt or retry delivery.
An abruptly terminated worker may leave a start with no recorded completion, which
the interface describes without claiming the worker is still alive.

Migration `2026_09_09_120000_add_alert_evaluation_status` adds one nullable JSON
column. Existing rules start without a status. A real rollback/reapply test proves
that removing the status record preserves the rule and its prior reading/trigger.
Apply the migration before using the updated application and workers. It was
applied only to the separate temporary browser-test SQLite installation during
this work; the default application database was not migrated.

Verification: the full regression runs passed **2,474 backend tests (7 skipped)**
and **1,763 frontend tests in 194 files**. Subsequent focused checks cover the
rollback/reapply path and documentation. **Four final browser journeys passed**
for evaluation status, date age, percentage change and condition preview; the
status journey executes the real job against its own guarded fixture with mail
and HTTP faked, then reads the result through the normal API. It verifies quiet,
unavailable and accepted outcomes, correction through the UI, and clearing the
old failure after resaving. The final 390-pixel screenshot was visually inspected
and the automated accessibility scan reported zero violations without exclusions.
The final mobile layout also passed the 17 focused notification component tests
and production build. Lint, translation parity (3,389 keys in three languages),
Pint and whitespace checks pass; existing Hook Form and chart-bundle advisories
remain. No real message was sent and nothing was deployed.

This delivers latest-attempt visibility for widget alerts. It is not a historical
delivery log, scheduler heartbeat or dashboard-subscription status interface.
Period goals, those broader operational controls, remaining access/partner work,
distribution and real-user comparisons remain open; the overall goal stays active.


### Fixed-period goals (September 9)

Model analyses with one metric and no grouping can now compare a positive target
against a selected date interval. The Data inspector offers a date field, inclusive
start/end, target and a convenience button that fills the current month. These
are fixed source-calendar bounds, not recurring periods or timezone conversions.
Applying selects a gauge and displays value, target, percentage and period.
Existing filters and row access remain effective; the end uses the next day as an
exclusive bound so fractional timestamps on the last day count. An empty/NULL sum
is unavailable instead of becoming zero, while an actual numeric zero is valid.

The optional `spec.goal` travels through saving, hydration, draft history and cache
identity. Presentation settings cannot override its denominator. Removing the goal
also removes its period bounds; changing the model clears the old goal. A missing
date field stays visible for explicit correction. Other visualizations are disabled
while the goal is active, and grouped/multiple-metric goals cannot run or save.
Validation rejects invalid calendar dates, reversed bounds, nonnumeric/nonpositive
targets, unknown options and unsupported analysis kinds.

Public/embed runtime validation now preserves goal metadata, and frozen published
snapshots retain the original period and target after the live widget changes.
Date context survives accessible tables, CSV/XLSX rows, notification tables and
PNG chart export. The PNG includes the actual visible target/percentage caption.
Mobile accessibility checks found and corrected caption contrast and editor heading
hierarchy. A SQL-backed model exposed an existing catalog issue: fields without a
table alias or display label now have a stable query group and searchable fallback
names, without React key warnings.

Verification: the complete backend suite passed **2,481 tests (7 skipped)** and
the complete frontend suite passed **1,770 tests in 196 files**. Later focused
frontend checks passed **221 tests**, including the new SQL-catalog regression,
and **nine final component tests** after the accessibility corrections. **28 backend
checks** cover documentation, period goals and row access. Real database tests
verify final-day fractional timestamps, parameter filtering, cache changes, invalid
input, empty/zero results, canonical blocks and notification tables. The row-access
journey changes the current person's grants after warming the result cache and
verifies the new bounded total.

The browser goal journey uses its own deterministic SQL-model fixture: August
returns **200 of 250**, September returns **500 of 600**, and public/embed snapshots
keep August's result after that edit. It also edits the target to 650 on a
390-pixel viewport, removes/saves the goal, generates a real PNG and verifies the
period in the reader's data table. The final automated accessibility checks report
zero violations without exclusions in the reader and editor, including the visible
mobile form. The three existing SQL/model/editor-reader browser journeys pass.
Reader, editor, form and export screenshots were visually inspected. Production
build/typecheck, lint, translation parity (3,406 keys), Pint and whitespace checks
pass; existing Hook Form and chart-bundle advisories remain.

See [period goals](analysis-editor.md#period-goals) for usage and the saved format.
The browser used the separate temporary SQLite installation. No migration was
needed, no real notification was sent and nothing was deployed. Broader delivery
operations, remaining access/partner work, distribution and real-user comparison
remain open; the overall goal stays active.


### Scheduled-report delivery status (September 9)

Dashboard subscriptions now show their latest attempt, its time, published version,
report completeness and real destination outcomes. The UI distinguishes accepted,
partial, failed, skipped and an attempt with no recorded completion. Report counts
separate generated analyses, unavailable analyses and widgets beyond the configured
cap; attachment warnings are counted without storing file content or error text.
Channel results count accepted/failed/skipped routes, plus completed inline emails.
Transport acceptance is explicitly distinguished from inbox delivery and reading.

The existing `last_sent_at` scheduler watermark remains unchanged: completed fan-out
can advance it even when all channels fail or are disabled. The UI now calls it
**Last completed attempt**, and presents the actual failure separately. Paused
schedules display a paused label instead of a future delivery time. The next time
is a calendar calculation, not worker/scheduler health. The open, foreground list
refreshes every 30 seconds and never triggers a send.

A report/attachment problem can produce a partial report even when every destination
accepts it. Interrupted inline mail keeps its existing retry path and unknown
partial acceptance. A failed watermark write after successful fan-out retains the
known acceptance counts with its own completion reason. Status writes are best
effort and cannot themselves retry a delivery. No query values, recipient addresses,
credentials or transport responses are stored in the latest-status record.

Saving the subscription clears its old status. A run identity/configuration hash
protects against late attempts and edits during delivery. Current scope checks hide
results from other people or after row grants change in governed organizations.
A shared 360-second cache lock serializes overlapping subscription jobs. This is
latest-attempt visibility, not a historical delivery log, live scheduler heartbeat
or exactly-once transport guarantee.

The mobile subscription list places action controls below the diagnostic content.
Selected disabled channels remain visible in both alert and subscription forms so
an author can remove them; disabled channels are not offered for new selections.
This closes the recovery gap where the status explained a paused destination but
the editor hid the selected channel.

Migration `2026_09_09_130000_add_subscription_delivery_status` adds nullable JSON
`last_delivery`. A rollback/reapply test verifies that every other subscription
field, execution binding and scheduler watermark survives. Apply it before running
the updated application and workers. During this work it was applied only to the
separate temporary SQLite installation used by the browser tests.

Verification: the complete backend suite passed **2,489 tests (7 skipped)** and
the complete frontend suite passed **1,775 tests in 198 files**. Focused backend
checks cover destination outcomes, partial report/attachment generation, revoked
access, unpublished dashboards, old/new run races, queue locking, interrupted mail,
completion writes and migration rollback. The scoped-delivery test confirms status
is unavailable to another person and after grants change. The notification
components pass **43 tests**, including unknown-vs-zero acceptance and actionable
report/channel links. Build/typecheck, lint, translation parity (3,432 keys), Pint
and whitespace checks pass; existing chart-bundle and Hook Form advisories remain.

Two browser journeys passed: subscription recovery and the existing alert-health
flow. The new journey runs the real queued job through a guarded fixture-only CLI
helper with Mail/HTTP faked, then reads status through the normal API. It verifies
all-channel failure, disabling a channel, removing that selected channel through
the mobile form, adding an inline recipient, save-clears-status behavior, accepted
sending and schedule pausing. The 390-pixel failure/accepted screenshots were
visually inspected; the automated accessibility scan reports zero violations
without exclusions. No real message was sent and nothing was deployed.

See [latest subscription attempt](notifications.md#latest-subscription-attempt).
The overall objective remains active. The remaining scope must be checked against
the original proposal; this delivery does not establish comparative usability or
close the partner, distribution and observed-user validation work.


### Small-business sample and direct first result (September 9)

The onboarding sample action now installs and opens an ordinary published dashboard
with six analyses: August sales KPIs, a June–August sales trend, an August goal,
overdue receivables KPIs and seller/customer breakdowns. The previous UI asked the
person to generate another dashboard after the installer had already created one;
the response now navigates directly to that ready result. Existing examples reopen
under the same URL and preserve renamed content and unpublished edits.

The sample is an explicit fictional BRL snapshot. August has 10 paid orders,
BRL 5,060 sales and BRL 506 average order; the illustrative target is BRL 6,000.
Receivables on September 1 have three overdue positive balances totaling BRL 1,350.
Pending/cancelled sales, zero/negative balances, and invoices due on/after the
reference date are excluded. The trend totals BRL 14,130 across three months.
Saved labels and indicator definitions support Portuguese, English and Spanish.
The installer uses the existing business-kit planner and normal model/widget writers;
all cards run real database queries and remain editable.

A locked organization row protects installation identity; the registry records exact
IDs instead of matching user-editable names. Each installation has its own SQLite
file. Schema, models, widgets, publication and registry writes are transactional,
and a failed installation removes its newly created file. Existing user content is
never deleted to repair a missing sample. Current resource access is checked on
reopening and hidden examples are omitted from onboarding sample links. Governed
editors cannot bypass connection-administration rules through this endpoint.

Browser verification exposed an installation-path issue: managed samples now use the
configured SQLite root, like uploads, instead of assuming the application storage
path is allowed. It also caught insufficient contrast in Sonner's default success
text; the toaster now uses the existing accessible positive-color token.

Verification: the final full backend suite passed **2,498 tests (7 skipped)**;
the full frontend suite passed **1,776 tests in 198 files**. Nine new backend tests
exercise real values, publication, indexing, idempotence after edits, transaction
rollback/file cleanup, tenant-separated files, name collisions, configured roots,
current resource permissions and governed-editor restrictions. The 23 onboarding
component tests include direct navigation, reopening and recovery after an API error.
The new browser journey registers its own isolated test account, loads the example
through the UI, reads all sections at 390 pixels and reopens an edited dashboard.
The existing CSV-to-dashboard/business-kit browser journey also passes. Accessibility
reports zero violations without exclusions, including the visible success message.
Desktop, mobile, goal and receivables screenshots were visually inspected. Build,
typecheck, lint, translation parity (3,432 keys), Pint and whitespace checks pass;
existing non-blocking Hook Form and chart-bundle advisories remain.

See [sample definitions and lifecycle](onboarding.md#the-sample-data-is-a-real-database).
The legacy DemoSeeder and no-profile API keep their original developer fixtures.
No migration was needed. Browser runs used the separate temporary SQLite installation;
no notification was sent and nothing was deployed. This completes the authenticated
small-business example, not the planned anonymous hosted sandbox with expiration and
reset. Public distribution, remaining plan acceptance and observed-user comparisons
still require work, and the overall goal remains active.


### Anonymous Studio demonstration with bounded sessions (September 9)

The public `/demo` entry now provisions a separate temporary editor, organization and
SQLite sample for each visitor. The ready small-business dashboard is editable in the
actual Studio. The session banner explains expiration, restart and installation;
restart asks before discarding changes, rotates the identity and revokes the previous
token. A failed replacement leaves the original usable, including when capacity is
full. Expired/revoked sessions return to the demo. The principal/URL transition unmounts
the previous workspace before loading the new one, preventing stale-resource requests.

The dedicated mode denies ordinary login, account changes, customer connections,
uploads, invitations, distribution, AI and alternate MCP/SCIM/embed/public channels.
An explicit route allowlist, transactional object budgets, request size limits,
per-IP provisioning limits and session capacity bound the temporary workspace.
Queries execute in a Linux child with CPU/memory/output/wall-time limits; recursive
queries and huge allocations terminate without harming the next normal read. Ordinary
installations retain their existing behavior with demo mode disabled.

Expiration applies before cleanup. The scheduler and provisioning sweep remove expired
registry-owned files, tokens, content, query traffic and result-cache indexes, while
preserving active visitors and ordinary organizations. Reversing the migration refuses
to remove the temporary-user marker while any demo identity remains; empty rollback
and reapply preserve ordinary accounts. This avoids inadvertently promoting visitors.

A separate compose stack now includes fresh SQLite/application storage, migration,
web, scheduler and a small HTTP gateway. Only the loopback gateway joins the ingress
network; the PHP app and scheduler have no external egress. The stack runs unprivileged
with read-only roots, dropped capabilities, explicit writable mounts and per-service
resource/log limits. The bootstrap creates a private key without printing/replacing
it. The gateway redirects the root/login/register to `/demo` and caps request bodies.

Building this deployment exposed existing monorepo Docker gaps: the frontend build
needed the SDK source and downloadable portal starter at their actual relative paths.
The image now excludes local environment files and stored SQLite samples. The upstream
server binary's bind capability is removed because port 8080 does not require it and
it prevented execution in a container with all capabilities dropped.

Verification: **2,501 backend tests passed (18 skipped on native macOS)**, including
all documentation contracts; the 11 new Linux-dependent skips were exercised in the
**14-test Linux demo suite (140 assertions)** alongside migration/proxy checks.
The full frontend suite passed **1,784 tests in 200 files**. Lint, CSS boundaries,
translation parity (3,459 keys), Pint, whitespace checks and the Docker production
build pass. Existing Hook Form/chart bundle advisories remain.

The browser journey passed against the compiled Studio and production PHP container:
two visitors, a 390-pixel touch viewport, real rendered KPIs, persistent goal edits,
cancel/confirm reset, cross-workspace denial and token revocation. Accessibility scans
report zero violations without exclusions; entry and mobile screenshots were inspected.
The live stack also rejects an oversized body with 413, blocks external TCP egress
from PHP, runs without application restarts and successfully prunes an expired session.
The bootstrap was checked in a temporary directory for fresh creation, mode 600 and
repeat preservation. Only the isolated review database was migrated; the default local
application database and pre-existing EnterpriseSeeder edits remain untouched.

See [public demo operations](public-demo.md). This completes the local anonymous-demo
implementation and reproducible hosting configuration. It does not publish a public
demo, establish comparative usability or close the remaining partner, tutorial,
distribution and observed-user validation requirements. The overall goal remains active.


### Guided adoption, actual tutorial videos and the Studio entry (September 9)

Four shared Markdown guides now cover the first sales dashboard and a two-customer
React/backend integration in Portuguese and English. The local site renders those
same sources with language switching, working fixture/reference links, video controls,
selectable captions and explicit installation/next-guide actions. Repository readers
can use the Markdown, MP4 and VTT files directly. No private environment files or
credentials are included in the exported media.

The first recording imports the repository's 36-order CSV through onboarding,
continues to Business kits, maps the fields, includes only paid orders, selects BRL
and publishes an editable dashboard. The rendered values are 30 orders, 14,130 sales
and 471 average order. The second begins with a reviewed published fixture, compares
customer-a=200 and customer-b=100, downloads the actual configured starter and then
shows its running React portal. The six-row customer fixture retains cancelled and
pending orders to make the inclusion rule checkable.

The downloaded starter was extracted outside the repository, installed, tested and
built. Its real portal was exercised for both customers, absence of foreign rows,
request-body spoofing, locked query-parameter overrides, reload/cache behavior and
refusal to mint new tokens after sign-out. The videos are 41.52 and 52.36 seconds,
approximately 2.24 MB combined, with no audio and descriptive Portuguese/English
caption tracks. Footage plays at 80% speed for reading. These authored demonstrations
are not observed-user timing or evidence of comparative ease.

The site's optional build-time Studio demo address now controls the home, header,
software-house and final trial CTAs. Without configuration, the browser-only sales
example remains accurately described. Configured URLs reject embedded credentials,
query/fragment payloads and insecure non-local destinations. Local review connects
the site directly to the separate temporary Studio deployment; no public hostname
or service availability is implied.

That end-to-end check exposed a language-entry friction: the demo initially opened
in Portuguese with no language control until inside the workspace. It now offers
Portuguese, English and Spanish before creating a session, and the selected locale
is sent to the example installer. The configured-site test follows the actual link,
chooses English and reaches the start action. The demo's existing two-visitor editing,
reset and revocation journey still passes against the rebuilt production image.

Verification: **18 site browser checks passed**, covering existing pages, all four
guides at a 390-pixel viewport, keyboard navigation, automated accessibility without
exclusions, media playback, loaded captions, fixture totals, internal links and the
configured Studio CTA. The unconfigured site's earlier 18-check run also passed.
Astro checks report zero errors/warnings and the static build succeeds. A repeated
landmark label in code examples was fixed; video captions were resized after visual
inspection to keep field values readable. Desktop/mobile guide captures and sampled
frames from both finished videos were inspected.

The full frontend suite passed **1,785 tests in 200 files**; the focused demo tests,
TypeScript, lint, CSS/i18n guards and Docker production build pass. Documentation
contracts pass; no backend behavior changed in this delivery. Recording used a new
isolated local SQLite application database and fresh evaluation organization. The
pre-existing EnterpriseSeeder change remains preserved. No customer was contacted,
no live participant was recorded, and nothing was published externally.

See [tutorial recordings and reproduction](tutorial-recordings.md). Site sources remain
intentionally Git-ignored. Public release, remaining task-specific distribution and
operational acceptance, and real pilot/comparison evidence still require work. The
overall goal remains active.

### Reproducible single-host recovery and worker shutdown (September 9)

The previous Compose backup recipe copied local databases while writers could be
active, omitted `/app/storage` and assumed a `docker_app-data` volume name. It also
suggested running `pg_dump` from an application image that does not contain that
binary. The revised self-hosting chapter links the new [guided recovery
procedure](recovery.md) and distinguishes the bundled single-host path from
provider-specific Kubernetes/database recovery.

`deploy/recovery.py` now provides three operations: a maintenance-window backup,
offline checksum/archive verification, and an isolated restore rehearsal. Backup
discovers actual containers/volumes, rejects unsupported layouts and additional
Docker writers, stops the application's writers, captures PostgreSQL plus both
persistent volumes and the effective encryption configuration, then restarts only
containers that were running. Files are private; the bundle contains unencrypted
secrets and requires private encrypted storage/off-host custody. Host-local locking
prevents concurrent backups by the same operator, but does not coordinate remote
operators or external database writers.

The rehearsal creates disposable PostgreSQL/storage resources on an internal
network, with no published ports or delivery processes. It checks application
boot, stored encrypted values, SQLite integrity, saved local connection paths and
migration state. It can then apply a candidate image's migrations to that copy and
repeat the checks. Reports contain counts and stages rather than data or secrets;
failed rehearsals record failure/cleanup state. No in-place production restore or
release deployment is performed by this tool.

An actual production-Compose fixture exposed two runtime defects. The image lacked
`pcntl`, preventing the expected Laravel worker signal/timeout behavior. The image
now includes it. Database/Redis/Beanstalkd reservation defaults were also 90 seconds
against 300-second production jobs; they now default to 360 seconds, and Compose
workers get a 360-second shutdown grace. Explicit older deployment values still
need review. Separately, the demo scheduler inherited the image's HTTP healthcheck;
it now uses the same process check as the production scheduler. The existing local
demo scheduler was recreated with that check and reports healthy.

Verified evidence:

- The real Docker integration restored one organization/user/connection, six
  widgets, one published dashboard/version, one encrypted credential and two
  SQLite files (three tables, 45 rows). Idle fixture backup/resume took 1.01 seconds;
  this is fixture timing, not a customer recovery estimate.
- A changed `APP_KEY` was rejected even with recomputed archive checksums.
- A synthetic candidate migration succeeded; an intentionally failing migration
  failed at `candidate_migrations`. A third migration completed but deleted the dashboard; the preservation check
  rejected it at `candidate_application_checks`. All rehearsals removed their
  resources, and the source schema stayed unchanged. These are migration-mechanism checks, not an
  upgrade certification between two published releases.
- Ten offline guard/failure tests passed, including archive traversal/link rejection,
  tampering, environment preservation and service restart after a failed dump.
- Forty-eight notification/subscription/scoped-delivery tests passed (322 assertions).
  Documentation contracts passed (7 tests, 347 assertions); PHP style/syntax and `git diff --check` pass.
- The production image builds, the runtime exposes `pcntl`, and its database queue
  reservation exceeds the default worker timeout. All test containers, networks,
  volumes and synthetic candidate-image tags were removed. Unrelated Docker stacks,
  the existing local site/demo and the EnterpriseSeeder edit were preserved.

The durable [integration report](verification/recovery-2026-09-09.json) records the
original/candidate image IDs and the exact checks. External databases, customer
recovery targets, real release rollback/cutover, operational UI and delegated
partner monitoring remain outside this completed verification. The overall goal
remains active.


### Delegated partner portfolio and customer switching per tab (September 9)

The new **Acompanhamento → Saúde dos ambientes** page aggregates recorded
connection checks, local table materializations and enabled alert/report attempts
across explicitly authorized organizations. Search and pagination restrict the
portfolio to active memberships with a monitoring grant. Cards prioritize issue
counts within each alphabetical page of 25 organizations; category actions open
the existing library in the selected organization under ordinary permissions.

An active administrator grants or revokes monitoring in Settings → Team. Grants
start disabled, including for owners. The UI explicitly discloses that counts
include restricted resources across the organization. This grant does not expose
resource names, SQL, credentials, results or recipients and does not override
existing data permissions. It is attached to an existing membership, not a new
monitor-only role. Deprovisioning clears it; reactivation does not restore it.

The toolbar now switches organizations within a tab. It validates the selected
membership before changing scope, clears previous customer queries/drafts/scratch
history and assistant state, and cancels outstanding JSON, download and assistant
stream requests using the existing session-generation boundary. Requests carry
`X-Organization`; the server validates the scope without mutating the account's
default. Selection survives reload. An already open second tab keeps its own
scope. Rejected or late selections cannot replace the active workspace or a newer
login. The current customer stays visible on a phone below the icon toolbar.

The overview deliberately distinguishes recorded failures, missing verification
and no recorded failures. A successful old connection check is not shown as live
health. An accepted delivery is not proof of recipient receipt. A failed refresh
hides cached cards and offers retry. The UI provides one expandable explanation
and compact two-column mobile cards. Review caught and fixed both a missing
mobile header landmark and a Portuguese zero-pluralization error that incorrectly
rendered a configured count as one.

Validation:

- The backend regression suite passed **2,511 tests**, with **18 environment-dependent
  skips**, and **14,390 assertions**. The ten focused monitoring tests passed
  75 assertions: explicit authorization, roles, membership removal/deactivation,
  aggregate privacy, tenant scope, search escaping, pagination and signal states.
- The frontend regression suite passed **1,795 tests in 202 files**. After the
  header adjustment, 13 focused toolbar/monitoring/session tests passed; the four
  monitoring UI tests passed again with the zero-count regression assertion.
- TypeScript, lint, CSS separation and translation consistency pass. The existing
  React Hook Form compiler warning remains. PHP formatting and `git diff --check`
  pass. Documentation contracts passed **7 tests / 348 assertions** after this
  tracker addition. Translation consistency covers **3,505 keys** in all three locales.
- The isolated compiled-image browser journey grants owner/viewer monitoring,
  keeps two tabs in different organizations through reload, verifies actual scoped
  data requests, denies restricted data to the viewer, and removes the viewer's
  card after administrator revocation. Desktop and phone Axe checks pass; the
  final compiled run also asserts zero configured categories render as zero.

The durable [verification report](verification/operational-monitoring-2026-09-09.json)
records the compiled image ID, check coverage and screenshot hashes. A local review
instance is available at `http://127.0.0.1:18773/operations` with the disposable
fixture owner `monitor-owner@example.test` / `local-monitoring-demo`. This loopback
instance is for local review only. The earlier native fixture server was stopped;
the compiled review container retains its separate fictional database/storage.

See [operational monitoring](operational-monitoring.md) for authorization,
signal rules, migration and reproduction. The browser fixture uses only two
fictional organizations in new isolated SQLite application/storage volumes. The
workspace's ordinary application database and pre-existing EnterpriseSeeder edit
remain preserved. No external publication or customer contact was performed.

This delivers the aggregate portfolio and selection flow. It does not yet supply
per-resource diagnostics, dashboard freshness independent of materialization,
scheduler heartbeat or backup-age monitoring, multi-installation discovery,
real partner acceptance, or a comparative usability result. The overall goal
remains active.

### Permission-aware resource diagnosis (September 9)

Portfolio category actions now lead to a filtered diagnosis in the selected
organization instead of a generic library. A category with failures selects
**Needs attention**; otherwise unverified counts select **Verification pending**,
and remaining categories select **All statuses**. The detail page supports
category/status/name filters, URL-preserved filter state and 25-row pagination.
Each visible row provides the resource name, a fixed explanation, the latest
valid recorded timestamp and a direct resource link. Editable alert/report rows
also open their existing review dialogs. Multiple routines on one resource have
separate task references.

The new endpoint runs under normal authenticated organization middleware and
additionally requires the active monitoring grant. It applies ordinary source
and collection visibility before returning names. Under row security it uses the
existing delivery presentation policy, so another execution scope's state/time
is not disclosed even to a monitoring member. Aggregate counts remain whole-org;
the UI explicitly explains why a visible filtered list can be smaller. A revoked
grant returns 404 and failed refreshes hide cached names. Resource editing still
uses its existing server permissions.

A shared signal classifier now drives both totals and diagnosis. It emits fixed
codes and valid timestamps, not raw exceptions, SQL, credentials, readings,
materialized row counts or recipients. The page reads application metadata and
does not run connection tests or send notifications. The service scans accessible
records in batches and retains only one result page; computational work still
scales with the size of the selected category. Connections/models use name/ID
ordering and routines use ID ordering.

Verification:

- Backend: **2,514 passed / 18 environment-dependent skipped**, **14,440 assertions**.
  The 13 monitoring/diagnostic tests pass 124 assertions. New cases exercise
  independent monitoring/resource grants, restricted collections and connections,
  revoked access, tenant rejection, search/pagination, raw-data exclusion and
  row-security delivery suppression.
- Frontend: **1,799 tests / 203 files passed**. Eight focused UI tests passed again
  after mobile refinement. They verify named next steps, correct zero counts,
  filter reset, direct links, read-only actions and cached-name removal on failure.
- Two browser journeys pass against the final Linux production image: portfolio
  authorization and tab isolation continue to work; a failed connection opens a
  named diagnosis and its actual resource. A restricted viewer sees no diagnostic
  name/link. Real API-created alert and report fixtures open their review dialogs,
  retain null evaluation/delivery afterward, and are removed by test cleanup.
- Desktop (1440×1000) and phone (390×844) Axe checks report zero violations.
  Screenshots were inspected. The final phone layout keeps the first diagnostic,
  explanation, timestamp and resource action visible without scrolling in this
  one-resource fixture; filters use two columns and refresh retains an accessible
  label when displayed as an icon.
- TypeScript, compiled image build, PHP style, translation consistency (3,546 keys),
  CSS separation and diff checks pass. Lint retains the existing React Hook Form
  compiler warning. Documentation checks pass (7 tests, 348 assertions).

The [durable report](verification/operational-diagnostics-2026-09-09.json) records
coverage, the final image ID and screenshot hashes. The existing isolated local
review at `http://127.0.0.1:18773/operations` now runs this image with the same
fictional owner credentials documented above. It reuses only its own test volumes;
no new migration or change to the ordinary workspace database was required. The
EnterpriseSeeder change remains preserved, and no external publication or
customer contact took place.

Per-resource diagnosis is now delivered. Dashboard freshness beyond local
materializations, scheduler/backup health, broader acceptance, public distribution
and observed-user comparison remain open. The overall goal stays active.

### Guided questions and UI/UX acceptance review (September 9)

Exploration now offers three reviewed question patterns: an overall indicator,
a trend over time and a top-ten group ranking. Users explicitly select the metric
and required grouping/date field before generating an analysis. The confirmation
describes the question, including the date bucket and retained filters. Existing
filters remain in place, and one undo restores the previous question. No preview
request is issued while choosing the pattern. The current question has a plain
language summary, and the save action now consistently says “Save analysis”.

Verification:

- Full frontend suite: 1,803 tests across 204 files passed before the final contrast
  and save-label refinement; 71 exploration tests across 10 files passed afterward.
- One compiled-image browser journey verifies all three patterns against the
  fictional sales CSV: 36 records, monthly totals of 5,980 / 6,400 / 6,820 and seller
  totals of Ana 6,450 / Bruno 6,390 / Carla 6,360. It also checks undo/redo, exact
  equality of the reviewed and saved query, reopening and fixture cleanup.
- Automated Axe checks report zero violations at 1440×1000 and 390×844 in the
  reviewed confirmation dialog. This is bounded coverage, not complete accessibility
  certification. Desktop and phone screenshots were inspected.
- Focused ESLint, TypeScript and translation consistency checks passed with 3,585
  keys across Portuguese, English and Spanish. No backend behavior changed here.

The [verification report](verification/guided-questions-2026-09-09.json) records the
compiled image, assertions and screenshot hashes. The isolated local review at
`http://127.0.0.1:18773/explore` runs that image with fictional data. The ordinary
workspace database and the pre-existing EnterpriseSeeder changes remain preserved.

The [UI/UX acceptance matrix](product-acceptance-ui-ux.md) maps the original plan
to evidence and remaining gaps. Next gaps include onboarding intent for business
owners versus software houses, stable category colors across charts, consistent
metric definition/unit/source explanations and broader assistive-technology checks.
Real-user comparison with Metabase and public distribution remain open; the overall
goal stays active.


### Personal onboarding intent (September 9)

The optional “Track my business” / “Deliver inside my product” choice now adapts
suggestions to the existing business kits or integration assistant. Both paths
retain spreadsheet, database and sample entry points. The preference persists
per authenticated member and active organization, survives replaying the tour,
and can be cleared with “Decide later”. It neither creates content nor changes
roles, resource access or completion. Viewers may choose an intent but receive an
access explanation in place of editor-only suggestion links.

The nullable `onboarding_states.intent` migration leaves existing users undecided.
A failed save restores the last persisted selection. Choice is disabled until the
initial start response settles, so a delayed response cannot overwrite a newer
preference in the client cache. Changes while saving are disabled as well.

Verification:

- Onboarding, business sample and documentation: **36 backend tests / 550 assertions**.
  New assertions cover validation, persistence, clearing, replay, member and
  organization isolation, unauthorized organization rejection and unchanged viewer
  permissions.
- Full frontend suite: **1,806 tests / 204 files passed** before the final pending
  selection and start-response refinements. **27 onboarding tests / two files**
  passed afterward, including delayed start, failure/retry and viewer suggestions.
- The compiled-image browser journey opens both existing destinations, reloads the
  selected intent, verifies unchanged progress, clears and reloads, then restores
  the previous fictional fixture preference. No page errors were observed.
- Desktop and phone screenshots were inspected. Axe reports zero violations in the
  new intent section at 1440×1000 and 390×844; the page has no horizontal overflow
  at the latter width. This fixture already contains dashboards; fresh empty state
  is covered in component and API tests.
- Compiled TypeScript/build, focused ESLint, PHP style, CSS separation and three-way
  translation consistency (3,602 keys) passed.

The [verification report](verification/onboarding-intent-2026-09-09.json) records
image and screenshot hashes. The local review at
`http://127.0.0.1:18773/primeiros-passos` now runs this image. Only the isolated
fictional review database was migrated; the ordinary workspace database and the
pre-existing EnterpriseSeeder edit remain preserved.

This closes the implementation gap for optional onboarding intent in the
[UI/UX matrix](product-acceptance-ui-ux.md). Category-color consistency, explanation
coverage, wider accessibility and observed-user comparison remain open. No public
publication or external outreach occurred, and the overall goal remains active.


### Stable automatic categorical colors (September 9)

Automatic color now depends on a category label or series name instead of its
position in the current result. Reordering sellers, retaining one seller after a
filter, or changing between categorical charts preserves the palette slot. The
server's line/area/grouped/combo series and scatter category colors use the same
UTF-8 mapping as the shared client renderer. Existing six theme tokens supply
the actual colors, including theme changes and fallback rendering without host
CSS variables.

Explicit point/series colors and authored `style.colors` palettes retain their
existing behavior. Status tones, sequential stage shades and continuous heatmaps
keep their own meaning. Six slots permit collisions; renaming or translating a
label may select a different slot. Labels remain necessary, and this does not
introduce a semantic category registry. Existing automatic colors may change once
on upgrade. The render-cache contract is versioned so old positional payloads are
bypassed without rewriting saved analyses or clearing unrelated cache state.

Verification:

- Full backend: **2,518 passed / 18 environment-dependent skipped**, **14,495
  assertions**. The earlier full run identified one expectation for the old cache
  key; it now verifies legacy-cache bypass as well as row-scope separation. The
  final full run is green.
- Full frontend: **1,810 tests / 205 files passed**. Shared-block coverage includes
  **233 tests / 17 files**, with cross-language UTF-8 vectors, reordered/subset
  categories, named series across chart types and explicit overrides.
- A compiled-image browser journey reads real SQL results in Studio, embed and
  public readers. Actual SVG bar fills match Ana→6, Bruno→2 and Carla→3; a reverse
  donut and a Bruno-only bar retain those slots. Theme re-resolution preserves
  the slot. Screenshots in all three channels were inspected; no page errors were
  observed. Temporary analyses, dashboard and public link were removed afterward.
- TypeScript, image build, focused ESLint, PHP style, CSS separation and diff
  checks passed. No migration or ordinary workspace database change was required.
  The existing EnterpriseSeeder edit remains preserved.

See [automatic color rules](analysis-editor.md#automatic-category-colors) and the
[durable verification report](verification/category-colors-2026-09-09.json).
The isolated loopback review now runs the image identified in that report. The
[acceptance matrix](product-acceptance-ui-ux.md) records this implementation;
metric explanations, wider accessibility and observed-user comparison remain
open. No public distribution or external outreach was performed. The goal remains
active.


### Reader definitions, source notes and units (September 9)

Authors can now document an analysis in Visual preferences, including pivot
preferences, using optional definition and reader-facing source text. The fields
use the existing saved display spec and undo behavior. The editor states that the
text is visible to readers, including embeds and public links. Definitions are
limited to 2,000 characters and source notes to 300.

A shared, collapsible “About this analysis” panel is available in the saved analysis
reader, dashboard data-information dialog, Studio fullscreen and external
fullscreen readers. It lists the author text and rendered units/formats, keeping
separate entries for multiple measures and columns. Missing information is stated
explicitly. Text is rendered as text; the client does not infer business meaning,
convert currencies or claim verified lineage from an author's description.

Render endpoints append only allowlisted notes from the actual resolved widget
spec after cache lookup. Published readers retain published notes after a draft
edit. No connection secrets, SQL, file paths or schema metadata are added to this
presentation channel. Existing access checks run before the reader text is exposed.

Verification:

- Full backend: **2,520 passed / 18 environment-dependent skipped**, **14,533
  assertions**. The 60 focused tests cover rendering, text limits, omission of
  undeclared fields, cache hits, frozen text and source access denial.
- Full frontend: **1,814 tests / 207 files passed**. The 125 focused tests include
  mixed currency/percentage formats, missing information, safe plain text,
  locale-key parity and editor undo. Three shared panel tests passed again after
  replacing their Studio i18n dependency with an isolated instance.
- The compiled browser journey saves both fields through the editor, reads the
  real result and BRL format, then publishes a dashboard and changes only the
  draft definition. Embed and public fullscreen still show the published text.
  Temporary widgets, dashboard and public link were removed by cleanup.
- The new section reports zero Axe violations at 1440×1000 and 390×844 in the
  standalone reader; the mobile panel has no horizontal overflow. Mobile,
  embedded and public screenshots were inspected. This does not certify every
  page or every assistive-technology interaction.
- TypeScript, compiled image build, focused ESLint, PHP style, CSS separation and
  diff checks pass. No migration or ordinary workspace database change was needed;
  the pre-existing EnterpriseSeeder edit remains preserved.

The [verification report](verification/reader-info-2026-09-09.json) records image
and screenshot hashes. See [reader information](analysis-editor.md#reader-definitions-source-notes-and-units)
for storage and publication behavior. The isolated loopback review runs the image
identified there. Existing analyses still need their authors to document and
review their definitions. Wider accessibility checks, observed-user comparison
and distribution remain open; the overall goal remains active.


### Generated kit and sample reader definitions (September 9)

New sales, receivables and operations kits now explain their actual generated
calculations on each card: filtered row counts, non-null sums/averages, exact status
and positive-balance filters, date/category grouping and ranking/daily limits.
The kit review displays the text before creation, alongside an optional source
label entered by the author. Changes to that label invalidate the review. The
same text is saved and rendered through the existing reader-information contract.
The system does not read connection credentials, paths or SQL to populate it.

New fictional business samples generate their notes after their final filters and
goal are applied. All six cards identify the fictional source; August-only cards,
the inclusive August goal with an illustrative 6,000 target, and the overdue
receivables cutoff describe their own scope. Reopening preserves edited notes and
does not republish. Existing kits and samples are not rewritten, and changing a
calculation later still requires the author to review its saved explanation.

Verification:

- **29 backend tests / 699 assertions passed**, including documentation checks.
  Real SQLite results cover paid sales, positive-only balances, null durations,
  exact preview/saved/rendered text, three sample languages, and idempotent reopen.
- **8 frontend tests / 3 files passed**, covering literal reader text, review
  invalidation after changing source, editor notes and the shared reader panel.
- The compiled browser journey created a draft sales kit from the isolated
  fictional fixture, verified the exact notes and **BRL 14,130** paid-sales total,
  and read the generated definition/source/BRL unit on a phone viewport. It removed
  its temporary dashboard, four widgets and model afterward.
- Axe reported no violations in the kit page's main content at 1440×1000 and
  390×844; the phone page had no horizontal overflow. This is a scoped automated
  check, not a claim about all accessibility requirements.
- TypeScript, image build, focused ESLint, PHP style, CSS separation, diff checks
  and translation parity (**3,606 keys**) passed. No migration or ordinary
  workspace database change was required. The pre-existing EnterpriseSeeder
  edit remains preserved.

See the [verification report](verification/kit-reader-notes-2026-09-09.json),
[business-kit contract](business-kits.md#reader-explanations) and
[sample behavior](onboarding.md#the-sample-data-is-a-real-database). The isolated
loopback review runs the compiled image recorded in the report. Wider
accessibility, observed-user comparison and distribution remain open; the overall
goal remains active. No external outreach or public publication occurred.


### Reflow, reduced motion and guided-question focus (September 9)

The seven core pages checked at 640×512 and 320×256 CSS pixels keep main content
within its horizontal bounds and header controls within the viewport. These are
layout equivalents of 200%/400% from 1280×1024, not native browser zoom or a
text-only resizing audit. The browser test measures the actual main scroll
container rather than relying only on the document width.

The audit identified two implementation gaps. Shared ECharts rendering and several
CSS animations did not follow reduced motion; all three entrypoints now respect
the preference, including live changes, with the chart's ordinary behavior restored
when the preference is cleared. CSS completion events remain available so modal
presence components can unmount. Guided-question buttons also lacked an associated
Radix trigger, so Escape lost the opener focus. Closing now returns to the exact
button; when the first applied question replaces it, focus remains within main.

Verification:

- **1,816 frontend tests / 208 files passed** after the motion changes. The final
  focus fix was subsequently verified by **6 guided-question tests** and the
  compiled browser journey; the full suite was not repeated after that small fix.
- Shared renderer/layout coverage: **310 tests / 20 files passed**, including
  motion preference at mount, updates, live toggling and listener disposal.
- **3 compiled browser journeys passed**: 14 page/viewport combinations; a
  320×256 keyboard journey that generates the real monthly totals 5,980 / 6,400 /
  6,820 and verifies focus; and live motion preference in embed and public readers
  while render requests are pending, followed by successful rendering.
- Native select options were chosen with real keyboard type-ahead. Headless macOS
  Chromium's arrow-driven popup failed even in a plain HTML reproduction, so that
  native popup behavior is not claimed as verified.
- TypeScript, focused ESLint, CSS separation, compiled image and diff checks pass.
  No backend change or migration was needed. Temporary review sharing objects
  were removed; the existing sample and pre-existing EnterpriseSeeder edit remain
  preserved.

The [verification report](verification/reflow-motion-2026-09-09.json) identifies the
image, logs and durable screenshots. The keyboard confirmation, narrow analysis
reader and 640 px exploration screenshots were visually inspected. See
[accessibility coverage](accessibility.md#reflow-and-reduced-motion) for remaining
native zoom, text resizing, screen-reader, forced-colors and observed-user checks.
The isolated loopback review runs the recorded image; no public deployment or
outreach occurred. The full goal remains active.


### ERP task guides and Laravel integration files (September 9)

The local site now offers ERP-dashboard and Laravel/React tasks in Portuguese and
English. The ERP guide connects indicator definitions, row granularity, known
sales totals, receivables cutoffs, customer boundaries and repeated deployment.
The Laravel guide uses the host's existing authenticated session and a current
reporting membership to choose the customer; browser fields cannot choose the
scope or permissions. The software-house page links both tasks and the delegated
operations guide. New text guides do not advertise nonexistent tutorial videos.

A nine-file ZIP includes the actual Laravel controller/service/configuration,
route, React component, feature tests, README, license and empty credential template.
It contains no real environment file. The host must implement its authorized
account relation and account selection, retain web session/auth/CSRF middleware,
and remount the SDK on scope changes. These are integration files for an existing
Laravel application, not a standalone login system. The original Node/React portal
remains available as the self-contained running example.

Verification:

- **25 site browser checks passed**, including all four new guide routes,
  language metadata, single primary heading, working local links, mobile
  navigation/focus, no horizontal overflow and zero Axe violations in the
  rendered phone states. The downloaded ZIP matches all nine source files byte
  for byte. Existing videos and the sales demo still pass their journeys.
- Astro checked **45 files with zero errors, warnings or hints** and built
  **28 pages**. The Laravel React component bundles successfully with the SDK
  and React supplied by its host.
- **12 Laravel/documentation tests / 385 assertions passed**. Five tests execute
  the exact downloadable controller/service with isolated Eloquent memberships
  and fake upstream HTTP: A/B scopes, forged body fields, foreign/revoked access,
  no authentication, upstream errors, connection failures and invalid configuration.
- The exact Laravel broker also called the running isolated mad-dash API. Ana's
  paid-sales total stayed **3,825**, Bruno's **3,945**, including a forged parameter
  and cached repeat for each. Those are the sales fixture's seller scopes, not
  the guide's separate six-row customer fixture (200/100). Temporary analyses,
  dashboards and verification PATs were removed. A full Laravel host's browser
  login/CSRF/logout behavior was not exercised in this change.
- PHP style and diff checks pass. Ordinary workspace data and the pre-existing
  EnterpriseSeeder edit are preserved. The site remains intentionally Git-ignored;
  the guide sources and integration example are in the workspace repository.

The [verification report](verification/erp-laravel-guides-2026-09-09.json) records
archive/screenshot hashes and exact coverage. The Portuguese Laravel first screen
and software-house task cards were visually reviewed. The new local site preview
is `http://127.0.0.1:18754/guides/laravel-embed/pt-BR`; no public deployment or
external outreach occurred.

The dependency audit found five package alerts (one critical, three high, one low),
including the current Astro 5.18.2 dependency tree. Its suggested Astro correction
crosses major versions. These alerts require update/triage before publication;
they are not evidence that a particular static page is exploitable. The build
runtime also predates one transitive package's declared Node minimum. This is the
next concrete local distribution-readiness task. Observed-user validation and
public distribution remain open, and the full goal remains active.


### Static site dependency migration (September 9)

The local site now locks Astro 7.3.2 and its explicit remark processor, with Node
24.19.0 documented and pinned for reproducible site installs. A clean `npm ci`
and dependency audit report zero known advisories, replacing the five-alert
baseline above. This is a point-in-time dependency check, not a security guarantee.

The migration preserved the custom guide transforms. A browser regression found
that the new glob handling omitted the hidden Laravel credential template; an
explicit raw import restores its exact bytes, and missing archive sources now
fail the build. Playwright explicitly keeps Astro's preview in the foreground
and separate from the local review servers; its port is released after the run.

Verification: 45 files checked with zero errors/warnings/hints, 28 pages built,
and **25 browser tests passed** (18.6 seconds), including the nine-file ZIP, both
video tutorials, bilingual guides, CSV example, navigation, accessibility and
default trial CTA. The English Laravel mobile screenshot was visually inspected.
The [verification report](verification/site-dependencies-2026-09-09.json) records
manifest hashes, audit counts and durable screenshots. The site remains
intentionally Git-ignored. Ordinary application data and the existing seeder edit
are preserved. No public deployment or outreach occurred. Comparative usability,
remaining acceptance checks, pilots and distribution keep the full goal active.


### Page navigation focus and phone analysis library (September 9)

The browser reproduced focus remaining outside the destination content after
opening Analyses. Studio now transfers focus to main after a pathname change and
after closing navigation overlays settle. Initial tab order, query-only changes
and destination autofocus are preserved. New keyboard/pointer input cancels a
pending transfer. Mobile Escape explicitly restores the menu opener.

Visual review also found clipped library cards on phones. Analysis titles now
wrap within a shrinking card, while source metadata and actions can use separate
lines. The loaded library fits its main container at 1440, 390 and 320 CSS pixels.
The 320 px screenshot was visually inspected after the correction.

Verification: **9 component tests** pass; **3 browser journeys against the actual
production build** pass (5.3 seconds), covering sidebar navigation, next Tab, Back,
mobile Escape, collapsed Data navigation and Help. TypeScript/build and targeted
ESLint pass. The build retains the existing optimizer deprecation and large
ECharts-chunk warnings. The review serves compiled assets locally on port 18775
and proxies only to the isolated fictional API on port 18773. Verification tokens
were cleaned up; ordinary data and the pre-existing seeder edit are preserved.

The [verification report](verification/navigation-focus-2026-09-09.json) records
source/build hashes and durable screenshots. See [accessibility](accessibility.md)
for the precise contract and remaining query-subview, asynchronous announcement,
other-overlay, redraw and actual assistive-software checks. This delivery does not
prove comparative usability or finish the full goal. No public deployment or
outreach occurred.


### Missed alert/report repeats in operational monitoring (September 9)

An old accepted or quiet result could remain recorded as healthy indefinitely.
The portfolio and authorized resource diagnosis now consider the next expected
repeat. Alerts allow 30 minutes after the latest evaluation or the end of their
configured cooldown, whichever is later. Reports reuse their dispatcher's
daily/weekly/monthly occurrence, timezone and successful-send/creation watermark,
with 30 minutes of grace and an allowance after configuration edits.

The implementation preserves known failure and running/stalled diagnoses. Missing
or future success timestamps and invalid schedules remain unverified. Row-security
presentation is checked before deriving named overdue details; aggregate counts
remain within the explicit whole-organization monitoring grant. The new copy in
Portuguese, English and Spanish recommends checking scheduler/queue/configuration
without asserting which process failed. Reading the page does not run a task.

Verification: **38 backend tests / 223 assertions**, **9 frontend tests** and
**7 documentation tests / 353 assertions** pass. Coverage includes exact grace
boundaries, cooldown, daily/weekly/monthly schedules, timezone/DST, no retroactive
creation run, invalid metadata, disabled tasks, restricted status redaction and no
queued jobs. One compiled mobile browser journey passes, including both overdue
messages, unchanged attempt timestamps after diagnosis reads and recovery after
simulated fresh records. Axe findings and screenshots are retained in the
[verification report](verification/overdue-routines-2026-09-09.json); the report
card screenshot was visually inspected.

The loopback review now serves the recorded Docker image with the existing
isolated data/storage volumes. Local builds and the site's 28-page build were
refreshed; targeted style/lint and locale checks pass. Temporary routine fixtures
and verification sessions were removed; ordinary data and the pre-existing
EnterpriseSeeder edit remain untouched. These are simulated stored-run scenarios,
not an experiment stopping an actual worker. Scheduler heartbeat, backup health,
remaining acceptance work, observed pilots and authorized distribution stay open.
The full goal remains active; no public deployment or outreach occurred.


### Scheduler, background-task and idle-worker signals (September 9)

The existing scheduler last-run gauge advanced on background launch, and the
background completion listener did not count nonzero exit codes. Installation
metrics now separate scheduler entry, background dispatch and terminal outcomes.
Background failures increment the existing counter. A worker-loop gauge covers
idle as well as busy workers, restricted to configured monitored queues on the
default connection and throttled to one update per queue/minute/process.

These signals use the existing opt-in metrics store and endpoint authorization.
No tenant-monitoring grant was broadened. The synchronous queue driver does not
claim worker activity. The documentation distinguishes invocation/launch from
completion/delivery, explains long-job and queue-priority limits, and includes
scoped missing-series checks instead of relying on a global last-run maximum.
No Prometheus rules were installed or external metrics enabled.

Verification: **22 tests / 411 assertions** pass (six process tests, nine endpoint
tests and seven documentation tests). They cover an empty scheduler invocation,
background dispatch/completion/failure, foreground timing, queue filtering, disabled
metrics, cache failure isolation, endpoint access/privacy and no extra render
queries. In the compiled candidate image, a real worker consumed a private empty
queue and an empty scheduler invocation emitted fresh activity timestamps; both
exited successfully and no product jobs executed. The guarded fixture restores
the observed metric values. The [verification report](verification/process-metrics-2026-09-09.json)
records the image, source hashes, live output and exact limits.

The loopback review runs the recorded image with its existing isolated volumes;
health returns 200 and the still-disabled metrics endpoint returns 404. The site's
28-page build was refreshed. Ordinary application data and the pre-existing
EnterpriseSeeder change were preserved. A human-facing process-health panel,
backup-age monitoring, remaining acceptance checks, observed pilots and authorized
distribution remain open. The full goal stays active.


### Operator process activity screen (September 9)

Operators can now open `/operations/runtime` and read scheduler and worker activity
without interpreting Prometheus text. The new JSON endpoint uses exactly the
existing opt-in installation metrics authorization; ordinary Studio owner tokens
do not authorize access. Operations links administrators to this separate screen.
The page distinguishes recent, delayed and unknown timestamps, explains the
synchronous driver and exposes its observation time with manual refresh.

The metrics key stays in page memory, never in URLs or browser storage. Requests
omit session cookies, reject redirects and time out after 15 seconds. Clear/leave
aborts pending requests; late responses cannot restore cleared data. Errors remove
the key and prior results. The endpoint reads cached metrics and configuration,
without querying customer connections or dispatching product jobs. Empty or failed
metric stores do not generate a healthy result. Recency does not prove delivery.

Verification: **29 backend tests / 464 assertions**, **10 frontend tests** and
**one actual compiled browser journey** pass. The browser checked incorrect and
valid keys, the three signal states, refresh, temporary key handling, clearing,
focus return and reload at 1440, 390 and 320 CSS pixels. No horizontal overflow or
Axe violations were detected. The retained 1440 and 320 reports each have one
incomplete contrast check; those are not counted as automated passes. Full-page
1440 and 320 screenshots were inspected. The browser's two synthetic metric values
were restored; no product jobs ran. Real empty-worker/scheduler evidence remains
in the preceding process-metrics delivery.

TypeScript/build, targeted style checks and locale parity pass; the existing
ECharts chunk and optimizer warnings remain. The 28-page documentation site and
loopback compiled application were refreshed. The temporary metrics-enabled review
container was removed. The normal isolated review keeps metrics disabled (404),
serves the screen (200) and is healthy (200). Ordinary data and the pre-existing
EnterpriseSeeder edit remain untouched. The
[verification report](verification/process-activity-ui-2026-09-09.json) records
hashes, screenshots, tests and exact evidence limits.

Backup freshness, remaining acceptance checks, observed usability pilots and
authorized distribution remain open. The full goal is active; this delivery does
not establish comparative ease of use or market adoption.


### Backup evidence in installation health (September 9)

The operator screen now combines process activity with recorded backup age and a
linked restore rehearsal. Its name is **Installation health**. A new offline
`deploy/recovery.py status` command verifies an existing held backup and publishes
only timestamps, manifest identity and optional rehearsal outcome to a separate
private JSON file. Reports must match the copy; unrelated or incomplete approval
cannot be attached. Atomic publication preserves the previous status on failure.
The final directory-symlink guard is covered by the Python tests.

The web application reads only that bounded operator-configured file behind the
existing installation metrics authorization. It shows independent copy and
rehearsal age limits, distinguishes absent configuration from invalid evidence,
and does not equate a recent copy with a tested restore. It exposes no backup
path, environment or raw report. The setup guide covers directory-only read-only
mounting, runtime ownership after private atomic replacement, publication after
backup/rehearsal and the limits of operator-published evidence. No scheduler or
external storage monitor was installed. Deletion of a copy after publication is
not detected; this limit is explicit in the screen and guide.

Verification: **13 Python tests**, **26 backend tests / 153 assertions**,
**9 frontend tests** and **7 documentation tests / 356 assertions** pass. The real
isolated PostgreSQL/Compose integration created a backup, restored saved data and
credentials, published its linked status through the CLI and read it in the
compiled PHP application. It also retained wrong-key and candidate migration
failure/loss checks. Its owned containers, volumes, networks and images were
removed; the source schema stayed unchanged. The final UI wording and directory
symlink guard were validated separately after that integration run.

Two journeys against the final compiled browser/API build pass at 1440, 390 and
320 CSS pixels. They cover access and clearing, recent/old copy, absent/passed/old/
failed rehearsal and invalid-file recovery. No horizontal overflow or Axe
violations were detected. Two incomplete contrast items across the retained
reports remain explicitly unproven. Mobile recovery and failure screenshots were
inspected. Synthetic process samples were restored and the temporary status file
and metrics-enabled review container removed. The normal isolated preview stays
healthy with metrics disabled; ordinary data and the pre-existing seeder edit are
preserved. TypeScript/build and targeted style/locale checks pass, with the prior
bundle/optimizer warnings. See the
[verification report](verification/recovery-status-2026-09-09.json) for immutable
image IDs, source hashes, exact test scope and screenshots.

Remaining accessibility acceptance, observed comparative usability and partner
pilots, real-release upgrade evidence and authorized distribution keep the full
goal active. This implementation does not establish market adoption or superiority
to Metabase.
