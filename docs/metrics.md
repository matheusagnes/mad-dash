# Metrics, the library and the dictionary

What a number means, who answers for it, and where the data of the organization is explained.
Everything here is about models and tables that already exist: a metric is still written in its
[model](semantic-layer.md), and a table is still curated in its [metadata](table-metadata.md).

## The page of a metric

**Data → Metrics** (`/metrics`) lists the metrics of all the models that you may open, the ones
of the library first, then the verified ones. Each has a page of its own, with:

- what it means, how it is calculated, and the model that it is of;
- its number in a period, and a chart of it by day, week, month, quarter or year, or by a field;
- its **owner**, the date and the fields that it makes sense by, and its **badge**.

| What | Who changes it | Without it |
|---|---|---|
| Owner | who edits the model | the owner of the model |
| Date | who edits the model | the first date of the model |
| Fields to see it by | who edits the model | the texts and the yes-or-no fields of the model |
| In the library | administrators and [analysts](access-groups.md#parts-of-the-administration) | not in it |
| Verified | administrators and analysts | the badge of the model does not count as one of its own |

The badge of a metric expires like [the one of its model](governance.md#verified-content--and-why-it-expires):
when the definition of the model changes, whatever the change was.

Nobody sees a metric that reads a column [hidden](studio-row-security.md) from them: it is not in the
list, its page does not exist, and neither do the hidden fields that somebody chose for it.

## Comparing metrics

Choose up to six in the list, or press **Compare** on the page of one. They can be of different
models. All of them are shown in the same period and by the same thing: a stretch of time, each
in its own date, or a field that all of the models have with the same name. The ones that write
their numbers the same way, like two in money, can share one chart.

The address of the page has the metrics, the period and the field, so it can be sent to
somebody. Who opens it sees the numbers with their own access rules.

A metric that has no date is not shown in a period, instead of showing all the days as if they
were of that period. To calculate with several metrics, write
[a metric made of others](semantic-layer.md#metrics-made-of-others) in one model.

## The library

**Data → Library** (`/library`) has what the organization recommends: metrics, which an
administrator or an analyst puts there in **Set up**, on the page of the metric, and tables, in **Settings →
Metadata**. It opens nothing to anybody: each person finds in it only what they may see.

## The dictionary of a table

**Browse data → Dictionary** says what each column of a table is: its name, meaning and type,
the key, the table that it points to, and whether adding it up means nothing. Below is what uses
the table. Who creates content also finds ready questions there, made from the types of the
columns, which open in [the explorer](explore.md). Readers do not explore tables: they go on
from the models that read it.

## One place for the data

**Data → Overview** (`/data`) leads to all of the above and to the models, relations, glossary,
goals and connections. It lists each model with its owner, when it changed, what it is related
to, and its history.

## Records in the search

The general search finds dashboards, analyses, models and tables, and never looks into the rows
unless somebody asks for it: in the header of a model, **Find records in the search** chooses
one text field. From then on, who types three letters or more also finds the values of that
field that have them, and opens the model with that filter.

- Each person finds only what their [row rules](studio-row-security.md) let them read, and nothing of a
  field that is hidden from them.
- At most ten models are asked, five values of each, and the search waits three seconds for
  them. When one did not answer, the search says that something was left out.
- People of a [customer](customers.md) do not search records.

## API

| Method | Path | Role |
|---|---|---|
| `GET` | `/api/v1/datasets/metrics` | member: `search`, `dataset`, `library`, `verified` |
| `GET` | `/api/v1/datasets/{ulid}/metrics/{metric}` | member |
| `PATCH` | `/api/v1/datasets/{ulid}/metrics/{metric}` | who edits the model: `ownerUlid`, `dateField`, `dimensions`; `library` is for an admin or `data` |
| `PUT`, `DELETE` | `/api/v1/datasets/{ulid}/metrics/{metric}/verification` | admin or `data` |
| `GET` | `/api/v1/browse/tables/dictionary` | member: `datasource`, `table` |
| `GET` | `/api/v1/search/records` | member: `q` |

Agents and the assistant have `list_metrics` and `search_records`, with the same rules.
Dashboards in an embed or in a public link have none of this: they show answers, not the catalog.
