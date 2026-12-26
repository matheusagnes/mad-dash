# Portable solution packages

Software houses can configure a solution once and install it in another customer
workspace from **Settings → Solution packages**. The package contains
model, analysis and dashboard definitions. Each destination chooses its own existing
connections. Installation creates ordinary editable content, and later imports can
update the same content without duplicating it.

## Workflow

1. Expand **Export a solution**, search for a dashboard and download its package.
   Search is paginated. Export follows the dashboard's **draft**, its widgets,
   their semantic models, filter option models and dashboard drill destinations.
   Shared dependencies appear once; cyclic dashboard navigation is supported.
2. Open the destination workspace's Integrations settings and select the file.
   The inspector shows the package name, counts and required connection engines.
3. Associate every source with an accessible destination connection. The engine
   must match. Table and field structure must match too: the dry run validates
   definitions and references without executing queries against the customer database.
4. Choose an installation identifier. Reuse it to update that installation; use a
   different identifier for an independent copy. The first import never takes over
   existing content just because it has the same name.
5. Review created, updated, unchanged, conflicting and unmanaged objects. Updated
   entries name changed sections, such as fields, metrics, query, visual, layout or
   filters. Definition values and SQL are not returned in review responses.
6. An administrator applies the reviewed changes. Open the imported dashboards,
   check actual results and publish when ready. Existing published versions remain
   unchanged by a package update; new dashboards start as drafts.

Changing the file, mapping or installation identifier invalidates the browser's
review. The server also binds the review token to the organization, package contents,
mapping, current installation, current resources and to where each connection goes.
Changes after review require another review.

## Scope and access

| Included | Destination-specific configuration |
|---|---|
| Semantic model definitions and status | Connection settings and credentials |
| SQL, model and pivot analysis specifications | Database rows, query results and caches |
| Dashboard draft tabs, text cards, layout and placement styles | Published versions and publication history |
| Dashboard filters, bindings and model-backed option sources | Public links, embed tokens and access grants |
| Dashboard drill destinations and mappings | Alerts, subscriptions and notification channels |
| Dashboard refresh interval | Materializations, rollups, cache policies and timelines |

The file is an **authoring artifact** and may contain SQL, parameter defaults and
text authored by your team. Store and share it accordingly. Export never includes
connection hosts, database paths, passwords, warehouse credentials or SSH keys.
URL drill templates and free text remain literal; they are not rewritten by guessing
which text looks like a reference. Review those when adapting a solution.

The [goals of the organization](goals.md) stay behind, and a card comes without the ones that it
used: a gauge that followed one shows only its number. Goals written in the card go with it.

A card over a [map of the organization](charts.md#maps-of-the-organization) brings the map: its name
and its outlines. When the destination has a map with that name, the card uses that one, and nothing of it
changes. A map that nobody has there is created, up to the 50 of an organization.

A card that opens another dashboard brings that dashboard, with its analyses, in the file.

Export, inspect and plan require **editor or above**. Apply requires **admin or
owner**. Tenant scopes and the existing collection/data-source access policy apply
to every exported dependency and mapped connection. If an editor cannot access a
dependency, export fails instead of producing an incomplete graph. A foreign or
inaccessible source receives the ordinary not-found response.

## Updates and conflicts

An installation records logical package keys, destination resource identities and
the configuration fingerprints from the last successful apply. These records belong
to one organization; another organization's identical installation key is unrelated.

- Reimporting the same package with the same mapping reports **unchanged** and does
  not create duplicate resources.
- A changed package entry updates its installed resource when its saved baseline
  still matches the destination. Model connection changes require a separate installation.
- Local changes to what the package writes produce a **conflict**. Import does not
  overwrite them or offer a blanket force switch. Restore the previous installed
  configuration before updating, or choose a new installation identifier for an
  independent copy and reconcile the customer's customization there.
- What the package does not write is no conflict: the collection of a dashboard, its
  timelines, the schedule of the copy of a model.
- Content that the reviewer may only read conflicts too (`read_only`).
- Deleted, trashed or inaccessible installed resources conflict. Import never
  silently restores them. Restore them through the existing resource workflow first.
- Entries absent from a newer package are **unmanaged** and stay in the workspace. The
  plan lists the ones that the reviewer may see, by their current names.
  There is no implicit prune. Unrelated content remains outside the installation.

Apply revalidates the document and review token inside a transaction, locks the
organization, mapped sources and installed resource rows, then uses the normal
model/widget/dashboard writers. A failure rolls back everything, the installation
record included.

The plan is read-only and needs no staging table for uploaded files. The browser
uploads the file again to apply. `solution_installations` stores only installation
keys, destination resource identities and fingerprints, not package files or results.

## File format and API

The download is deterministic canonical JSON, named `*.mad-dash.json`:

```json
{
  "format": "mad-dash.solution",
  "version": 1,
  "key": "sales",
  "name": "Sales",
  "sources": [],
  "models": [],
  "widgets": [],
  "dashboards": []
}
```

Each entry has a logical `key` and display `name`. Models and dashboards use their
stable slugs; analyses and connections use stable opaque keys because their names
can change. Renaming source content therefore updates an installation instead of
creating another copy. Models and widgets name their
`source` key. A widget optionally names a `model`; it carries its ordinary `kind`
and `spec`. A model carries its ordinary `definition` and `status`. A dashboard
carries `layout`, `filters` and optional `refreshIntervalS`. Description is optional.

References in `layout.items[].widget`, `filters[].optionsSource.dataset` and
`spec.display.drill.target.dashboard` are logical package keys. Import explicitly
remaps those fields to destination IDs. It never performs search-and-replace in SQL.
The file contains no resource ULIDs generated by export, except any such text the
author explicitly wrote inside a query, URL template or description.

Unknown format versions, extra top-level/entry properties, duplicate keys, dangling
references and malformed layouts are refused. Ordinary semantic/spec validators
check model and widget definitions, including the read-only SQL guard. Limits are
8 MB, 30 sources, 100 models, 200 widgets and 30 dashboards. A card that joins or asks other
sources is refused (`question_sources`): the file has no place for them yet. The export traversal
also stops at 360 total dependencies. Large solutions should be split into packages.

| Endpoint | Payload / result |
|---|---|
| `GET /api/v1/solution-packages/export?dashboard={ulid}` | Author-only file attachment for a dashboard's draft dependency graph |
| `POST /api/v1/solution-packages/inspect` | Multipart `file`; returns name, key, counts and source requirements |
| `POST /api/v1/solution-packages/plan` | Multipart `file`, `mapping` (JSON object: source key → destination ULID), `installationKey`; returns entries, `canApply`, `reviewToken` |
| `POST /api/v1/solution-packages/apply` | Same input plus `reviewToken`; returns the reviewed entries and destination dashboard links |

Package validation uses the existing `validation.failed` envelope and a
`details.reason`, including `unknown_reference`, `engine_mismatch`, `review_stale`
and `package_conflicts`. Plan conflicts retain the validator's error code without
returning SQL or raw definition values.

The existing [models-as-code](models-as-code.md) workflow remains available for
offline YAML validation and semantic-layer CI. Solution packages add dependency
transport and destination installation tracking; they do not replace that format.

## Verification

Tests cover deterministic export without credentials, cross-organization remapping,
real SQL/model/pivot rendering, dynamic filter and drill references, read-only planning,
idempotence, upgrades, local-edit and stale-review conflicts, transaction rollback,
role boundaries and inaccessible dependencies. Component tests check mapping/review
gates, file/configuration invalidation and stale-review recovery. The browser journey
downloads a real package, registers another customer workspace, maps a separate
connection, imports and renders its analyses, and checks mobile containment.
