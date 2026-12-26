# Python in the tables of the lake

A [table made of others](lake.md#tables-made-of-others) can be made by Python, where SQL is not enough: a forecast,
a text to clean, a rule of the business with many cases. It is off until somebody who runs the installation
installs it **and** an administrator of the organization turns it on.

## Turning it on

The code runs in a program of its own, `../runner`, in a container without network. With
`docker/compose.prod.yml` or `docker/compose.small.yml`, set in `docker/.env.prod`:

```
COMPOSE_PROFILES=lake,runner
MD_LAKE_SOCKET=/data/lake/engine.sock
MD_RUNNER_SOCKET=/run/mad-runner/runner.sock
```

Then an administrator turns on **Settings › Security › Python in generated tables**. Turned off again, no code runs,
not even on its schedule: those tables keep the rows that they had, and their next run fails saying why.

The Helm chart does not have it. The containers of a pod share their network, and what keeps a code in is that
its container has none.

## Writing one

In **Data › Generated tables › New**, choose **Python** and the tables that the code reads.

```python
def transform(orders, customers):
    joined = orders.merge(customers, on="customer_id")
    return joined.groupby("region", as_index=False).agg(total=("total", "sum"))
```

- The parameters of `transform` are the names of the tables. Each one is a `DataFrame`, and so is what it gives
  back. `pandas` (`pd`), `numpy` (`np`) and the standard library are there; nothing else can be installed.
- The code gets **only the tables that were chosen**, up to 20. Hidden columns, and the ones with personal data, are
  not in them, so what it makes has none.
- `types = {"day": "DATE"}`, outside of the function, says the type of a column that would be of another one.
- The table is made whole each time. A code cannot make only what changed.
- **Try** runs it with up to a thousand rows of each table, for at most 20 seconds. It shows the first 100 rows that
  it gave, and keeps nothing.

## Looking into a run

The history of the table has what the code printed in each run. When one fails, the error and its line are there too,
and what was published before stays. **Inspect** tells what went in and how each column came out, as for
[any other table](lake.md#tables-made-of-others); only of joins it says nothing, because they are in the code.

A check of a column that the code did not make fails the run, and says that the column is missing.

What a code prints and the text of its errors may have values of your rows. Only who may see the generated table reads them:
they are not in the audit, in the logs nor in the emails about what failed. All of them are deleted when somebody is
[erased](lake.md#erasing-a-person).

## Who may

- To make, change or start one: a person, in the studio, with the permission to make generated tables. An API key
  cannot, nor can an agent or the assistant: they neither write Python, nor start a table or a schedule that has it, nor go back to
  a version of it.
- When the time of a [schedule](lake.md#tables-made-of-others) comes, it runs by itself, as somebody left it.
- To see one: whoever sees everything that it is made of, as in any generated table.
- A table that is made by Python is read like any other: in dashboards, in an embed, in a public link, in a
  subscription and by an agent.

## What the code can do

Compute, and nothing else. It has no network, no password, no file of the server and nothing of another run. It
may use 1 GB of memory, 5 minutes, and make as many rows as a copy (`MD_LAKE_MAX_ROWS`). Two run at the
same time in the installation, and the others wait for their turn.
[How that is kept, and the tests that try to get out](../runner/README.md#what-keeps-a-code-in).
