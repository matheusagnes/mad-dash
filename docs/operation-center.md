# Operation center

What the administrators of an organization look at to keep it healthy: what fails, what
nobody uses, what was sent and by whom, what ran in the background, and what is open. All
of it reads the application database. Opening a page asks nothing of the databases of the
customers.

It is about one organization, and for its administrators. The
[operational monitoring](operational-monitoring.md) of partners is about many, only has
totals, and may be given to anybody.

| Page | What is there | API |
| --- | --- | --- |
| **Operations › Content that needs a hand** (`/operations/content`) | cards that fail, broken and repeated content, alerts and reports | `GET /api/v1/operations/content`, `GET /api/v1/operations/deliveries` |
| **Operations › Background work** (`/operations/work`) | what was done with nobody waiting, and what comes next | `GET /api/v1/operations/runs`, `GET /api/v1/operations/scheduled` |
| **Settings › Security** | the security center | `GET /api/v1/operations/security` |
| **Settings › Usage** | what people open, and a file with it | `GET /api/v1/usage/summary`, `GET /api/v1/usage/file` |
| `/operations/runtime` | the scheduler, the workers and the work that failed for good, for who runs the server | `GET /api/v1/metrics/processes`, with the [key of the metrics](self-hosting.md#process-activity-and-task-completion) |

## Content that needs a hand

`problem` says which list:

- **`failing`**: cards whose last question to the database went wrong, in the last `days` (7).
  One that works again leaves the list. It says how many times it failed, for how many people,
  and why, with the code of the error and never the words of the database.
- **`broken`**: what names a table, a column, a field, a model or a connection that is not
  there any more. The tables are the ones that were last read from each connection, so a
  connection that was never read has nothing broken.
- **`duplicated`**: cards and models with the same question drawn in the same way. The equal
  ones have the same `group`.

What nobody uses is in a list of its own, which editors have too: `/colecoes?unused`, or
`GET /api/v1/collections/unused?days=`. Something is used when somebody opens it, by a link or
an embed too, when a program reads it, when a report or an alert needs it, and when a card or a
dashboard names it. It needs `MD_USAGE_ENABLED`, and says since when there is a count.

What is chosen in the page goes to the trash, one by one, by the same routes as in the rest
of the studio.

**Alerts and reports** has every one of them, whoever made it. Each is sent with the access of
its owner, who is the last person that saved it. When the owner leaves, it stops and shows up
as *without an owner*: **Take over** saves it as it is with the access of who asked, so its
readers see the numbers that this person may see.

## Background work

Each time that an alert is looked at, a report is sent, a file is made, a copy or a rollup is
prepared, a dashboard is warmed or the tables of a connection are read, a line is kept: what it
was about, how long it took and how it ended. `quiet` is an alert with nothing to tell. A file
that somebody asked for has no name here, because it is of that person.

The lines are kept for `MD_TASK_RETENTION_DAYS` (14) and erased by `mad-dash:prune-tasks`, with
the ones of the commands that the scheduler ran, which only `/operations/runtime` shows.

## Security center

Each check is `open` (something is exposed now, with its names), `off` (a protection that
nobody turned on) or `guarded`. It decides nothing: whoever reads it closes the link, removes
the member or turns on the rule in the page of each one.

It looks at administrators without a second step, members who stopped coming, a single owner,
public links without a password, without an end or without visits, alerts and reports for
addresses that are of no member, API keys that may do everything, that do not end or that
nobody uses, [systems that open the studio](host-login.md), connections that may write or that are not encrypted, the rules for signing in,
and three settings of the server.

## What people open

The summary may be of one `dashboard`, one `user` or one `channel` (`studio`, `embed`,
`public`). It also has the cards that are drawn the most, and the members who opened nothing in
those days. The file has a line for each time, with who it was: saving it is written in the
[audit trail](audit.md).

## Searching

`GET /api/v1/search` finds content by name and description. With any of these it also answers
when each one changed, and gives up to 100 of each kind: `types` (separated by commas),
`author`, `from` and `to` (days, in the time zone of the organization), `verified=1`, `limit`.

`in=sql` looks for the words in the SQL of cards and models, for editors. Whoever has rules
about the rows of a connection does not find its content by its SQL: that a word is there would
already tell them something.
