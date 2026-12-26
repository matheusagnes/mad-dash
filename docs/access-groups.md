# Access groups

Administrators and owners can manage groups under **Settings → Access groups**.
Create a group such as Finance, select existing organization members, then select
that group in the **Access** section of a connection or collection. The same group
can be assigned to several resources; membership changes apply to all of them on
the next authorized request.

## Effective access

An unrestricted resource is visible to the organization. A restricted connection
or collection is visible to people with a direct grant **or** membership in any
of its granted groups. Administrators and owners always retain access. A group
never raises an organization role: viewers remain viewers. Resource permissions
narrow what an editor can do, while administrators and owners retain full access.

Select a level beside each granted person or group:

| Level | Connection | Collection |
| --- | --- | --- |
| View | Read schema and query data; editors can use it in their own analyses | Read the collection and its contents |
| Edit | Change connection configuration, cache settings and uploads | Change the collection and its contents, move items, publish, configure alerts and deliveries |
| Manage access | Edit plus grant or revoke resource access | Edit plus grant or revoke resource access |

The highest applicable direct/group level wins. Both source visibility and collection
access still apply. A connection's View grant does not make analyses read-only;
collection permissions govern editing those analyses. Resource managers can choose
existing groups in the resource panel; creating or changing organization groups
remains administrator-only. Deletion retains each type's existing organization-role
requirement. A manage grant does not turn an editor into an organization administrator.

## What somebody may ask a connection

Each person and group with access to a restricted connection also has a level for what they may
ask it by themselves:

| Level | May do |
| --- | --- |
| Asks with SQL (default) | What their role allows |
| Only with the builder | Ask tables and models, make analyses and models of tables, see the rows of a table and make an X-ray. No SQL, in the studio, in the API, in the assistant or in MCP |
| Makes no queries | See the analyses, dashboards and models that others made. Nothing new, not even a preview |

The highest level that some grant gives wins, and the role is still the limit: a viewer with *Asks with SQL*
still writes no SQL. An open connection has no grants, so the role decides. Administrators may always ask
with SQL, and the people of a customer never ask anything by themselves, whatever is chosen here.

The level is about writing a question, and not about reading its answer. What was saved with SQL is still
shown to whoever may open it, and somebody with *Only with the builder* may rename it, move it and put it on a
dashboard, but not change its question. A refusal is `403 auth.forbidden` with
`requiredPermission`: `builder` or `sql`.

Which tables they may ask is in the [data access rules](studio-row-security.md).

Unrestricted resources remain editable by organization editors, preserving the
existing behavior. Managing access still needs an explicit manage grant or the
administrator/owner role, even when a resource is open.

Both restrictions apply to downstream content. An analysis filed in a restricted
collection and using a restricted connection requires access to **both**. Missing
access produces the same 404 as an absent resource; an inaccessible cell inside a
visible dashboard retains the existing per-cell 403 behavior. All existing users
of the package `permissions`, including readers, authoring APIs and AI tools, use the same
combined direct/group decision.

Saving an unrestricted resource from Studio retains the selected people and
groups for a future restriction. While unrestricted, that selection has no effect.
Deleting a group revokes that group's grants without deleting content or removing
other direct/group grants. Removing a person from the organization cascades to
its group memberships and individual resource grants; SSO deactivation also removes
them. Rejoining or SSO reactivation does not silently restore these permissions. Administrators must add
the person to the intended groups again.

Which rows and columns somebody reads is another matter: see
[data access rules](studio-row-security.md). There are no grants for a single model.
Public links, queued deliveries and embed
parameter policies retain their existing authorization contracts; editing group
membership does not revoke already issued publication credentials. See
[embedding](embedding.md) and [self-hosting](self-hosting.md).

## Customers

The team and the people of a [customer](customers.md) are two groups that change with it, and are not in this page.
They can be chosen in the access of a collection or a connection, and in the data access rules.

## Downloads

A group may keep its people from taking results out in a file: turn off **May download results** in
the group. One group that says no is enough, whatever the others say, and administrators and owners
are above it. Deleting that group lifts it.

Without it a person does not get, in the studio or in the API:

- the file with every row of a table, also when it was asked for before, or is already made;
- the CSV, the spreadsheet and the image that the browser makes of what is on the screen;
- the files attached to a subscription of theirs, which then goes without them;
- a public link or an embed token that lets visitors download.

They still see the numbers on the screen, and could copy them from there. To keep somebody from a
number, hide the column: see [data access rules](studio-row-security.md).

For the files that the browser makes, the studio asks first: `POST /api/v1/downloads` with `format`
(`csv`, `xlsx` or `png`) and the `widget`, the `dashboard` or both. The answer is `204`, and a
line in the [audit trail](audit.md), or `403` with `download.forbidden`.

A group may also say how many questions the [assistant](assistant.md#what-an-administrator-decides)
answers for each of its people every month with the account of the organization.

A group may choose which tools the programs of its people use through
[MCP](mcp.md#what-each-group-may-use).

## Who takes care of a group

An administrator marks some people of a group as the ones who take care of it. In **Settings →
Access groups** they see that group and choose who else is in it, and nothing more: the name, the
access and the rest are still of administrators. They are in the group themselves, so nobody gets
from them what they do not have.

- They do not take out somebody else who takes care of it.
- When the group keeps something from its people, such as downloads, a hidden column, the
  questions of a month or the tools of an agent, only
  administrators take somebody out of it: outside, the person would have more than before.
- The groups of a [customer](customers.md) change with the customer, and not here.

## Parts of the administration

A group may lend its people a part of the work of administrators:

| Part | What they do |
| --- | --- |
| `settings` | the name, the time zone, the formats, the look and the cache of the organization |
| `monitoring` | see how the content goes, the background work, the queries and who uses what. The names of what is closed to them are not shown |
| `deliveries` | the channels of notifications |
| `data` | the group of analysts: describe the tables of the connections that they see, and verify content |

The role is the ceiling: an editor gets it, and somebody who only reads does not. None of the
parts decides who enters, what somebody may do or which rows they read, so nobody can use one to
have more. Those stay with administrators, and so does the [server of emails](notifications.md#emails-of-the-organization),
which has a password.

To give somebody **one connection to take care of**, choose *Manage access* for it: that person
describes its tables and gives access to it, and has nothing of the others.

## API

Most of the group endpoints require organization administrator or owner privileges:

| Method | Endpoint | Behavior |
| --- | --- | --- |
| GET | `/api/v1/organizations/current/groups` | List current organization groups and participants |
| POST | `/api/v1/organizations/current/groups` | Create a group |
| PUT | `/api/v1/organizations/current/groups/{ulid}` | Replace its name, description and membership |
| DELETE | `/api/v1/organizations/current/groups/{ulid}` | Delete the group and its grants |
| PUT | `/api/v1/organizations/current/groups/{ulid}/members` | Replace who is in it, with `userIds`. Also for who takes care of the group |

Create/update accepts `downloads` (true when left out of a new group), `name` (unique within the organization, up to 160 characters),
optional nullable `description` (up to 1,000 characters), optional nullable `assistantMonthly`, optional `managerIds` (the ones in `userIds` who take care of it), optional `abilities` (`settings`, `monitoring`, `deliveries`, `data`, `transforms`), optional nullable `agentTools` (names of tools; `[]` is none and `null` does not choose), and `userIds` (an explicit
array of active organization-member ULIDs, including an empty array). Responses
include `ulid`, `name`, `description`, and `members: [{ulid, name, email, manages}]`.
Unknown or inactive members fail with `validation.failed` before any group changes.
A foreign group's URL returns 404. Membership and group references are additionally
protected by composite organization foreign keys.

The connection/collection `/access` endpoints require an administrator/owner or an
editor with a manage grant on that resource. GET and PUT return
`members: [{ulid, name, email, permission}]`, `groups: [{ulid, name, permission}]`,
and `availableGroups` (the groups that this authorized manager can select).
PUT accepts optional `groupIds: [ulid]` alongside
`restricted` and `userIds`. Supplying `groupIds` replaces the group selection;
omitting it preserves existing group grants for older API clients. Supplying an
empty array clears the group selection. Unknown or foreign group IDs fail the
entire update with `validation.failed`.

For a connection, `userQueries` and `groupQueries` map the same ULIDs to `none`, `builder` or `sql`,
and the answers have `queries` in each member and group. What is not sent stays as it is, and a new
grant starts with `sql`. The connection itself says `permissions.queries` to whoever may ask
less than SQL.

Optional `userPermissions` and `groupPermissions` map selected ULIDs to `view`,
`edit` or `manage`. An entry for an unselected identity or an unsupported level
fails the whole update. Omitting these maps preserves existing levels; new grants
from older clients default to `edit` for compatibility. The permission migration
also gives existing grants `edit`; it does not broaden organization roles.

Ordinary resource responses expose `permissions.canEdit` and
`permissions.canManageAccess`. These guide Studio readers, editors, menus and
access panels. Capabilities are batched within a response, so list query counts
stay independent of card count. They are never an authorization cache: every
write checks the current server policy. HTTP writes and agent tools share that
policy. Moving an item checks both its current collection and its destination
before any partial update, and asks for a yes when
[more people would see it there](governance.md#moving). A collection inside of others needs
access to [all of them](governance.md#who-sees-a-folder). Deleting a widget that would modify an inaccessible or
read-only dashboard draft is refused atomically. Trash restoration respects the
current collection permission as well.

The additive migration creates `access_groups`, `access_group_members` and
`group_access_grants`; the subsequent additive migration introduces grant levels. Run the normal application migration command during an
upgrade. No existing access state is changed by the migration.

## Verification

Backend tests exercise tenant isolation, inactive-member rejection, database
constraints, role ceilings, downstream intersection, direct/group union, legacy
API compatibility, immediate revocation, deletion and SSO reactivation. Component
tests cover participant search, retained selections, rejected saves, query failures,
role gating and deletion review. The browser journey creates a group on a phone,
grants a real connection to a viewer, removes the viewer from the group and checks
that the same live API changes from 404 to 200 and back to 404. A second browser
journey switches one group's collection permission from View to Edit to Manage
access: the same editor first reads without authoring controls, then saves a real
chart change, then manages resource access without gaining group administration.
Backend coverage also protects query counts, export/import compatibility, agent
tool role checks, destination-before-write checks and atomic dependent-draft refusal.
