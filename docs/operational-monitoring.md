# Operational monitoring for partners

**Acompanhamento → Saúde dos ambientes** (`/operations`) brings explicitly
authorized organizations into one portfolio. A software house can see recorded
connection failures, stale local copies and alert/report attempts that need review
without opening every customer's workspace. Search is by organization name.

This overview belongs to one mad-dash installation. It does not discover or join
separate self-hosted instances.

## Authorize an existing member

1. Choose the customer's organization in the Studio toolbar.
2. Open **Settings → Team** (`/settings/team`) as an active owner or administrator.
3. Enable **Acompanhamento operacional** for an existing active member. The
   adjacent explanation describes the aggregate information this reveals.
4. Repeat only for the organizations that member should monitor. Their portfolio
   contains those authorizations, independently of the currently selected workspace.

Every membership starts with monitoring disabled, including owner memberships.
An ordinary editor/viewer cannot grant it. Turning the switch off removes that
organization from the member's next portfolio response. Deactivating a membership
also removes its authorization; reactivation does not restore it. Removing the
membership removes its grant. The server verifies active membership on every
portfolio request.

The grant exposes **whole-organization aggregate counts**, including counts for
restricted resources. It does not include connection names, credentials, SQL,
resource names, query results or recipient details. It does not grant ordinary
resource access. The person still has their existing organization role and resource
permissions: enabling monitoring alone does not create a special monitor-only
account. Configure restricted resource/group access separately when a partner
must not read business data; see [access groups](access-groups.md).

Previously displayed information cannot be recalled from a person's memory or a
screenshot. The page refreshes every 30 seconds while active and offers a manual
refresh. A failed refresh hides cached cards and presents a retry, rather than
continuing to present the last successful authorization response as current.

## Read the signals

The service reads metadata in the **application database**. Opening or refreshing
this page does not connect to customer databases or trigger alert/report delivery.

| Category | Needs review | Pending verification |
| --- | --- | --- |
| Connections | Recorded `offline` or `error` status | No successful `online`/`ok` check in the last 24 hours, missing/future timestamp or unknown status |
| Local updates | Table materialization in `error`, or its successful run older than the model's configured `max_age_s` | Missing/future run, unknown/malformed state or no successful result |
| Alerts and reports | Latest attempt `failed`, `partial`, `skipped` or `unavailable`; `started` older than 15 minutes or with an invalid timestamp; an expected repeat is more than 30 minutes overdue | No recognized latest result, invalid success timestamp or invalid report schedule; a recent `started` attempt is shown separately as running |

Only active resources are counted. Local updates count table materializations;
alerts/subscriptions count enabled tasks whose parent resource is still active in
the same organization. `accepted` and `quiet` attempts do not increase the review
count while the next expected run is not overdue. An accepted delivery means the configured transport accepted the attempt,
not proof that the recipient received or read it.

**Precisa de atenção** means at least one recorded issue. **Verificação pendente**
means there are unknown/running checks, or no resources to evaluate. **Sem falhas
registradas** means none of these recorded signals currently requires attention;
it is not a live availability or end-to-end delivery guarantee. This page does
not detect a stopped scheduler from a heartbeat or validate backup age. It now
flags an expected repeat without a corresponding record; that delay does not
identify whether the scheduler, queue, worker, configuration or status recording
caused it.

An installation operator with metrics access can investigate
[scheduler ticks, background dispatch/completion and worker-loop activity](self-hosting.md#process-activity-and-task-completion).
Those installation-level signals retain the metrics endpoint's existing
authorization; a delegated organization-monitoring grant does not expose them.
The **Installation health** link is shown to organization administrators in
Operations, and operators can also open `/operations/runtime` directly. Access to
that separate screen's data still requires installation metrics authorization.
It displays recent, delayed or unknown activity with an explicit observation time
and manual refresh; it does not assert task completion or delivery. See the linked
self-hosting guide for setup, temporary key handling and interpretation.
That installation screen can also display the age of an operator-published backup
record and its linked restore rehearsal. This is separate from organization-level
signals; see [recovery](recovery.md) for setup and the limits of recorded evidence.

Organizations are paginated alphabetically in groups of 25. Within each page,
cards with more recorded issues appear first. This is not a severity ranking of
the entire portfolio. Category buttons select the organization and open its
filtered resource diagnosis. A category with recorded issues opens **Needs
attention**; otherwise pending checks open **Verification pending**, and categories
without either open **All statuses**.

### Expected repeat and grace period

The bundled dispatcher evaluates eligible alerts every 15 minutes. The overview
allows 30 minutes after the latest completed evaluation before flagging a missing
repeat. When an alert has triggered, its configured cooldown postpones the next
eligible evaluation: the grace period starts after the later of the last result
and `last_triggered_at + cooldown_minutes`. A configured quiet interval therefore
does not become a false overdue warning. Without a result, the latest configuration
update starts the initial grace period. These checks assume the bundled dispatch
cadence; changing the host's scheduler cadence can produce an overdue warning.

Reports use the same daily/weekly/monthly occurrence calculation, timezone and
`last_sent_at ?? created_at` watermark as their dispatcher. An occurrence after
that watermark must be more than 30 minutes old to become overdue. A recent
configuration edit also receives 30 minutes to run. A newly created report does
not owe an occurrence that preceded its creation. Invalid schedules, future
watermarks and missing timestamps remain unverified. A valid old monthly result
does not become late merely because it is older than 30 minutes.

Known failure, partial, skipped, unavailable and running/stalled results keep
their more specific diagnosis. Overdue rows keep the timestamp of the last actual
record, or show no timestamp when no result exists; the expected time is not
presented as an execution. A new valid result/watermark clears the overdue signal
on the next refresh. No report is retried or alert evaluated by opening this page.

## Diagnose an individual resource

`/operations/details` shows the current organization's resources by category,
status and name. Each row includes its resource name, a fixed explanation of the
recorded condition, a timestamp when valid, and a direct resource link. Alert and
report rows also show a short task reference to distinguish routines attached to
the same resource. Editors with effective edit permission can open the existing
alert/subscription review dialog directly; read-only members get the resource
reading link. Opening the page or a review dialog does not test a connection,
evaluate an alert or send a report.

Both the explicit monitoring grant and ordinary resource visibility are required.
Hidden connections and collections also hide their downstream diagnostic names.
Delivery status uses the existing notification presentation policy: under row
security a result that cannot be exposed to this person becomes unverified, with
no timestamp. The aggregate portfolio intentionally remains whole-organization,
so its count can exceed the visible diagnosis. An empty diagnosis is never labeled
as proof that the entire organization is healthy.

The response includes no connection credentials/host, raw exception text, SQL,
materialized row counts, notification destinations, metric readings or result
values. The fixed diagnostic messages explain next steps; detailed authorized
configuration is available only through the existing resource APIs/dialogs.

Filters persist in the URL, and changing a filter resets pagination. Pages contain
up to 25 matching visible records. Connections/models use name then ID ordering;
alert/report tasks use stable ID ordering. Filtering interprets the same recorded
signals as the portfolio. The service scans the accessible category in database
batches and retains only the requested page, so response size is bounded but work
still grows with the number of resources. Failed requests hide cached rows and
offer retry. A revoked monitoring grant returns 404 even if ordinary resource
access remains. Normal resource endpoints continue to enforce their own access.

## Switch customers without changing another tab

The toolbar names the selected organization and provides a switcher. The name
also stays visible below the controls on a phone when the toolbar uses icons.
The selection is kept in this tab's session storage and survives a reload.
Opening a category in another customer's card selects that organization in the
same tab. Other existing tabs retain their selection.

Save unfinished edits before switching. A successful change clears the previous
organization's query cache, authoring drafts, scratch history and assistant state,
and aborts outstanding requests before remounting the protected Studio. A rejected
selection preserves the current workspace. JSON requests, downloads and Studio
assistant streams send the selected `X-Organization` header; the server still
authorizes it. See [browser session isolation](session-isolation.md).

The Studio does not use the legacy server-wide switch endpoint for this flow.
Before a tab explicitly selects an organization, its account default supplies the
initial scope. New authentication clears the old tab selection. Embed/public-link
authorization remains separate. Anonymous demo sessions do not show the switcher
or the portfolio navigation.

## Installation and API

Apply migration `2026_09_09_150000_add_operational_monitoring_to_memberships.php`
with the matching application release using the deployment's normal migration
procedure. It adds an opt-in boolean plus grant actor/time metadata to existing
memberships. It does not automatically authorize existing users. Run recovery and
upgrade rehearsals as described in [self-hosting](self-hosting.md) and
[recovery](recovery.md).

- `GET /api/v1/operations/organizations?search=...&page=1` returns authorized
  organization IDs/names, aggregate counts and pagination metadata, including
  `observedAt` (time of aggregation, not the time of each underlying check).
- `PUT /api/v1/organizations/members/{userUlid}/operational-monitoring` accepts
  `{ "enabled": true }` or `false` within the administrator's authorized scope.
- `GET /api/v1/organizations/current/operational-diagnostics` requires a `category`
  of `connections`, `localUpdates`, `alerts` or `reports`. Optional `state` is
  `attention` (default), `unverified`, `running`, `recorded_ok` or `all`;
  `search` and `page` filter/paginate the visible resources. Metadata names the
  current organization and counts only visible matches. It uses the ordinary
  authenticated organization middleware and additionally checks the monitoring grant.
- `GET /api/v1/auth/me` acknowledges a valid `X-Organization` selection through
  the membership's `current` field without changing the account default. An
  invalid/inactive selected membership returns 404.

Grant actor/time fields record the current grant, not a historical audit trail.

## Verification and reproduction

`backend/tests/Feature/OperationalMonitoringTest.php` covers explicit grants,
roles, restricted aggregate boundaries, cross-organization denial, search escaping,
pagination, deactivation and signal classification. Frontend tests cover refresh
failure/retry and selection cleanup, rejection and late-response isolation.

The browser fixture is `backend/tests/fixtures/operational-monitoring.php`. It
requires `APP_ENV=testing` and an isolated SQLite application database whose path
contains `mad-dash-monitoring-`; never point it at an existing development or
customer database. After migrating a fresh installation, execute the fixture from
the backend working directory with that isolated environment. It creates two
fictional organizations, an owner, a restricted viewer and sample business data.
Its fixed credentials are disposable test credentials only.

`npm run test:e2e:isolated` (from `frontend/`) does all of this on its own and is
what CI runs. To review a specific running instance instead, serve the compiled
Studio and API from it and run from `frontend/`:

```sh
PLAYWRIGHT_BASE_URL=http://127.0.0.1:18773 \
PLAYWRIGHT_API_URL=http://127.0.0.1:18773 \
PLAYWRIGHT_OPERATIONS_EXTERNAL_SERVER=1 \
npx playwright test --config playwright.operations.config.ts
```

The first journey resets only its fixture memberships' monitoring flags, grants
access through the UI, verifies two independent tabs, opens a named connection
diagnostic, follows its resource link, checks restricted-data denial, revokes
authorization and audits desktop/mobile accessibility. A second journey creates
disposable alert/report configurations through the real API, opens their review
dialogs and confirms no evaluation or delivery was triggered. Its configurations
are removed in cleanup. This is a separate configuration so it does not reseed
the project's ordinary demo fixture.

The separate `playwright.overdue.config.ts` journey requires the explicitly selected
Docker fixture `PLAYWRIGHT_OVERDUE_FIXTURE_CONTAINER=mad-dash-operations-review`
and both API/Studio URLs on loopback port 18773. It creates two temporary routines,
stamps past/fresh metadata only in the guarded testing database, verifies the
compiled mobile diagnosis and recovery, and removes the routines and its session.
It does not execute or stop a real notification worker. Unit/API tests cover
cooldown, grace boundaries, daily/weekly/monthly schedules, timezones/DST, creation,
invalid metadata, disabled tasks, restricted status redaction and no queued jobs.
