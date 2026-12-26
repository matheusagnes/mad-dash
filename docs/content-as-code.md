# Content as code

Dashboards, cards, models and the rest of what people make in mad-dash, as YAML files. Keep them
in git, review a change before it is live, and take them from one installation to another.

There are five ways to work with the same files:

- **Settings › Content as code**, in the studio;
- a [development space](spaces.md), where the changes are made apart and brought when they are ready;
- a **git repository** that mad-dash reads and proposes to;
- the **command line**, [`@mad-dash/cli`](../packages/mad-dash-cli/README.md), or the
  [API](api.md) that it uses;
- an **agent**, through [MCP](mcp.md) or in a checkout of the repository.

All of them are for administrators, because the files have everything. A key of the API needs the
limit `code`, or no limit at all.

## The files

| File | What it has |
|---|---|
| `collections/<slug>.yaml` | a collection |
| `themes/<slug>.yaml` | the colors of a [theme](brand-and-themes.md#themes) |
| `maps/<slug>.yaml` | a [map of the organization](charts.md#maps-of-the-organization): its name and its outlines |
| `models/<slug>.yaml` | a model. Its format has [a page of its own](models-as-code.md) |
| `snippets/<slug>.yaml` | a piece of SQL to reuse |
| `glossary/terms.yaml` | every term of the glossary |
| `timelines/<slug>.yaml` | a timeline with its events |
| `cards/<slug>.yaml` | a card |
| `dashboards/<slug>.yaml` | a dashboard: its filters and its layout |

The same content always gives the same bytes: one change in the studio is one small change in one
file. Files name each other by slug, and never by an id. The comments at the top of a file stay.

The [goals](goals.md) of the organization are not in the files, because their numbers are its own
business. A card that is drawn against one says its name, as `sales/Revenue of the year`, and is
only accepted where that goal exists.

The numbers that some [events](timelines.md#numbers) keep are not in the files either. Applying a file
leaves them in the events that did not change. The events that goals write are not in the files, and stay
as they are.

A card over a map of the organization says `region: maps/Sales areas`, with the name of the map, so it
is not taken for a state.

A card that is only for one dashboard says it with `dashboard`, and has no `collection`: it goes
where the dashboard goes. In the `source` of a question, `model` and `widget` are slugs too, so a
card and the ones that it reads arrive together, in whatever order the files are.

The team and the people of a [customer](customers.md) are not in the files either, nor whose a
collection is: a new collection is of the organization until somebody gives it to a customer.

A card looks like this:

```yaml
version: 1
card: revenue-by-month
name: Revenue by month
collection: sales
kind: model
model: orders
spec:
  query:
    dimensions:
      - field: ordered_at
        grain: month
    metrics:
      - revenue
  display:
    type: line
```

**What is not in the files:** connections and their passwords, people, groups, permissions, rules
about rows, public links, alerts, subscriptions, pictures and the cards that [write](writing.md). The
[code of a card](own-code.md) is in them, and waits for a person to let it run. `source` is the name of a connection
that has to exist where the files are applied.

## Applying files

First comes a plan: what is new, what changes in each thing, what is wrong. Then the same files
are applied, all of them or none.

- What is not in the files stays as it is. With *move to the trash what is not in the files*
  (`--prune`), it goes to the [trash](governance.md), from where it comes back. Collections
  and themes never go.
- Dashboards change in their **drafts**. With *publish* (`--publish`), the ones whose files say
  `published: true` are published too.
- The files win over what is here. When something changed after the plan was made, nothing is
  applied and you are asked to look again.
- A file opens a collection to nobody: `restricted` and `parent`, the slug of the collection
  around it, only count when the collection is made. The folder that is only of one person goes
  as a restricted one.
- The [first page](governance.md#home-page-of-the-organization) is a choice of each organization,
  and is not in the files.
- When a file takes something to a collection where more people see it, the plan says so, and the
  [audit trail](audit.md) has it once it is applied.

## A git repository

An administrator connects one repository, over HTTPS, with a token that only opens that
repository. mad-dash then does two things:

- **brings in** the last commit of the branch that you chose, after showing the plan. Exactly the
  commit that you saw is applied;
- **proposes** what there is here: a new branch, `mad-dash/<date>`, with one commit. Whoever
  reviews it merges it there.

It never writes to the branch that it reads, never forces a push, and never runs anything of the
repository: hooks, filters, submodules and links to other files mean nothing to it. The token is
encrypted, is never shown again, and is not used with another server. With
[`MD_BLOCK_PRIVATE_NETWORKS`](configuration.md), a repository of the internal network is refused.

A repository is for content: one that arrives with more than 64 MB, that opens to more than 512 MB,
or that has a file of more than 32 MB or more than 250,000 objects is refused. Each organization
reads one at a time.

Nothing is brought in by itself. For that, use the pipeline of the repository:

```bash
mad-dash init          # writes an example for GitHub Actions, and a guide for agents
```

## From the server

The commands of the server do the same without a key:

```bash
./mad-dash mad-dash:export-content --org=acme --out=content/
./mad-dash mad-dash:import-content content/ --org=acme --dry-run
./mad-dash mad-dash:import-content content/ --org=acme --publish
```

## A new installation from a file

`mad-dash:setup setup.yaml` makes organizations with their people, connections and content.
`mad-dash:start` runs it by itself when [`MD_SETUP_FILE`](configuration.md) has the path of the file.

```yaml
version: 1
organizations:
  - slug: acme
    name: Acme
    content: content            # a folder of files like the ones above, beside this one
    people:
      - {email: owner@example.com, name: Owner, role: owner, password: "${OWNER_PASSWORD}"}
      - {email: analyst@example.com, name: Analyst, role: editor, password: "${ANALYST_PASSWORD}"}
    connections:
      - name: Sales
        engine: pgsql
        host: db.internal
        port: 5432
        database: sales
        username: reader
        password: "${SALES_PASSWORD}"
```

- `${NAME}` is an environment variable. Keep every password in one. When one is missing, nothing
  is made.
- It only makes organizations that do not exist. One that exists is left as it is, so what you
  delete later does not come back when the server starts.
- A person who already has an account keeps it, with their password, and joins the organization.
- A connection has the fields of the [API](api.md) with `_`: `ssh_host`, `read_only`, `options`.

## Reading from another connection

When a database moves to a new server, open the old connection and choose **Replace**. Every model
and card that reads it begins to read the other one, and the published dashboards are published
again with it. Before that, you see what would stop working: tables and columns that are not there,
and SQL that is not written for the other kind of database.

A connection with [rules about rows](studio-row-security.md) is not replaced by one that shows
more. The rules of both are compared table by table:

| In the other connection | What happens |
|---|---|
| The table has no rule | Only administrators read it there. The plan says so, and you may go on |
| Somebody would see more rows, or a column that a rule keeps from them | Nothing moves until you change the rules of the other connection |
| It has no rules at all | The same |

Tables and columns that somebody hid here and that show there are among the problems. The names
of tables and columns stay with the old connection.

What people save while the content moves is kept: everything waits for its turn.
