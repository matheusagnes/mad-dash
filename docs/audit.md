# Audit trail

**Settings → Audit** has what people did in the organization: who signed in, saw, downloaded,
published, opened something to the outside, and changed what others may do. Administrators and
owners read it, and nobody changes it: there is no address in the API that edits or deletes a
line, and the application refuses to do either.

## What is in it

| `action` | When |
| --- | --- |
| `signed_in` | somebody entered, by any method. The refused attempts are under [accounts](accounts.md) |
| `viewed` | somebody opened a dashboard, a widget by itself, a model in **Explore**, or ran SQL on a connection. With `records` in its details, somebody opened the rows behind a number of a card |
| `downloaded` | a file of results left: a CSV, a spreadsheet, a PDF, an image, a file made in the queue, or this trail |
| `sent` | a [subscription](notifications.md) went out, with how many recipients and in which formats |
| `published` | a dashboard was published, or an old version put back |
| `link_opened`, `link_changed`, `link_closed` | the public link of a dashboard or of a timeline |
| `sharing_changed` | the sharing of a dashboard: the organization, and the sites that may embed it |
| `embed_token_issued`, `embed_token_revoked` | a token for an embed |
| `member_invited`, `invitation_cancelled`, `member_added`, `member_role_changed`, `member_removed` | the people, also when a directory or a provider decides it |
| `member_attributes_changed`, `member_monitoring_changed`, `sessions_ended`, `second_factor_reset` | one person |
| `group_created`, `group_changed`, `group_deleted`, `access_changed` | [groups and access](access-groups.md) |
| `data_rules_changed`, `data_protection_changed` | [data access rules](studio-row-security.md) |
| `sign_in_rules_changed`, `sign_on_changed` | how people enter |
| `content_applied`, `content_proposed`, `repository_changed`, `source_replaced` | the [content as files](content-as-code.md): how many things changed, the branch of a proposal, the server of the repository, and the connection that took the place of another |
| `customer_created`, `customer_changed`, `customer_archived`, `customer_reopened`, `customer_deliveries_resumed`, `customer_deleted` | a [customer](customers.md), what changed of it, and how many deliveries went on |
| `customer_team_changed`, `customer_person_added`, `customer_person_removed` | who works for a customer, and who is of it |
| `customer_databases_changed` | which database [each customer reads](customers.md#one-database-for-each-customer) in place of a connection, and how many read the base again |
| `template_chosen` | whether a dashboard is a [template](templates.md) |
| `translations_changed` | the language and how many texts it has in the [dictionary](embedding.md#in-the-language-of-your-page) |
| `comment_shared` | a conversation about a [dashboard](comments.md) that the customer reads now, or does not any more. Not what it says |
| `customer_overview_changed` | the names of the indicators of the [overview](customers.md#side-by-side) |
| `template_applied` | the customer, the template, and whether the copy was made or updated |
| `customer_content_changed` | a collection or a connection is of another customer now, or of none |
| `brand_changed`, `theme_created`, `theme_changed`, `theme_deleted` | how the organization [looks](brand-and-themes.md) to others: which parts changed, and not what is in the files |
| `own_code_changed`, `card_code_allowed` | [code in the cards](own-code.md): whether it is on, and that somebody let one run, with the start of its SHA-256 and not the code |
| `space_created`, `space_brought`, `space_erased` | [development spaces](spaces.md): which one, where the changes went and how many files |
| `outlet_created`, `outlet_changed`, `outlet_deleted` | the rows of a card that are [kept at another service](sending-tables.md): which service, whether it is on, and which parts changed, such as the destination or whose access it reads with. Not the address of the spreadsheet, nor the name of the account |
| `writing_changed`, `write_target_changed` | [writing in the databases](writing.md): whether the login that writes is on, and what it may write, by how many people |
| `rows_written`, `procedure_called`, `writing_undone` | somebody wrote in a database: where, and how many rows were created, changed and deleted. The values are in the history of the table, and not here |
| `lake_table_added`, `lake_table_changed`, `lake_table_removed` | a table that is copied to the [lake](lake.md): how many columns, and how many of them are personal and go as they are. After a [change in the database](lake.md#when-your-table-changes), which column and what was decided |
| `lake_copy_published`, `lake_copy_discarded` | what a person decided about a copy that a check held |
| `lake_table_went_back` | a table of the lake is as a previous copy left it, with when that was |
| `lake_plan_proposed`, `lake_plan_approved`, `lake_plan_refused` | a plan that an assistant or an agent wrote, and what a person decided |
| `lake_person_erased` | a person was erased from the lake: in how many columns, and not who |
| `transform_added`, `transform_changed`, `transform_removed` | a [generated table](lake.md#tables-made-of-others), by its name in the lake and whether [Python](python.md) makes it, and not its query nor its code |
| `python_changed` | [Python](python.md) in the tables of the lake was turned on or off |
| `transform_plan_proposed`, `transform_plan_approved`, `transform_plan_refused` | a plan of a generated table that an assistant or an agent wrote, and what a person decided |
| `transform_opened`, `transform_closed` | who may see a generated table: the connections that its rows came from, and whether it was closed because its query changed |
| `transform_schedule_changed` | a schedule of the generated tables was made, changed or deleted |
| `uploaded_table_deleted` | a table that came from a [spreadsheet](spreadsheet-imports.md#see-and-delete-the-tables): its name and how many rows it had |
| `assistant_changed`, `conversation_read` | how the [assistant](assistant.md#what-an-administrator-decides) works: which parts changed, and not the text; and each conversation of somebody else that an administrator opened |
| `key_created`, `key_changed`, `key_revoked` | keys of the API, of agents, of directories and of the language models; programs that a person [connected](mcp.md#1-connect-a-program), with what they may do; and who may connect them |
| `agent_acted` | what a program changed, published, sent or deleted through [MCP](mcp.md): the tool and what it was about, beside the line of what happened when there is one |

Each line has the moment, the person, the address on the network, and the way in (`channel`):
`studio`, `api` (a key), `mcp` (an agent), `assistant` (the chat), `embed`, `public`, `scim` or
`server`. The names are the ones of that moment: they stay when the person or the dashboard is
gone. A visitor of a public link or of an embed has no name.

Opening the same thing again within `MD_USAGE_VIEW_DEDUPE_S` is one line. The cards of a dashboard are
part of it, and have no line of their own.

**What never is in it:** values of your data, passwords, tokens, keys and SQL. For an attribute of a
member there is the name and not the value, for a rule how many there are and not for which values, and
for an embed token its id and not who it is for or what it locks.

A change of access and its line are saved together: when one cannot be, neither is. That somebody
looked at something is different. When that line cannot be written the person still sees what they
asked for, and the log of the server has an error.

Not in it: writing and deleting content, whose [history](governance.md) is another matter, and what
is done with a command on the server.

## API

`GET /api/v1/organizations/current/audit` answers page by page, the last line first:

| Parameter | |
| --- | --- |
| `person` | the `ulid` of a member |
| `action` | one of the above |
| `subject` | the `ulid` of what it was done to, for "who saw this dashboard?" |
| `from`, `to` | days as `2027-01-31`, both included, in the time zone of the organization |
| `page`, `perPage` | 50 lines at a time, 100 at most |

`GET /api/v1/organizations/current/audit/file` takes the same filters and `format`, `csv` or `json`,
and gives every line, the oldest first. Both work with an [API key](api-keys.md) of an administrator,
so that another system can keep a copy.

## How long

Lines older than `MD_AUDIT_RETENTION_DAYS`, 365 by default, are deleted every day by
`mad-dash:prune-audit`. The whole installation has one number. To keep them for longer than the
database should, take the file with an API key before.
