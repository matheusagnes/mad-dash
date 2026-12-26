# Content files

The content of an organization as YAML, one file for each thing. Files name each other by slug,
never by an id, and never have a password or a token.

| File | Begins with | Has |
|---|---|---|
| `collections/<slug>.yaml` | `collection: <slug>` | `name`, `description`, `color`, `restricted` |
| `themes/<slug>.yaml` | `name` | `look`: `mode`, `light`, `dark`, `palette`, `radius`, `spacing` |
| `models/<slug>.yaml` | `model: <slug>` | `name`, `source`, `collection`, then the definition |
| `snippets/<slug>.yaml` | `name` | `description`, `sql` |
| `glossary/terms.yaml` | `terms` | a list of `term` and `definition` |
| `timelines/<slug>.yaml` | `timeline: <slug>` | `name`, `dashboard`, `model`, `events` |
| `cards/<slug>.yaml` | `card: <slug>` | `name`, `collection`, `kind`, `model` or `source`, `spec` |
| `dashboards/<slug>.yaml` | `dashboard: <slug>` | `name`, `collection`, `theme`, `published`, `refresh`, `filters`, `layout` |

Every file has `version: 1` first. A slug has small letters, digits and hyphens. The name of the
file is not what counts: the slug inside is, and another slug is another thing.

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

```yaml
version: 1
dashboard: sales
name: Sales
collection: sales
filters: []
layout:
  version: 2
  tabs:
    - id: main
      name: Main
      items:
        - id: revenue
          type: widget
          widget: revenue-by-month
          x: 0
          y: 0
          w: 12
          h: 6
```

How to work:

1. `read_content_files` without paths, then the files near the one you want. Copy the shape of one
   that exists. `spec` is what `mad-dash://reference/widget-spec` says, and `layout` and `filters`
   are what `mad-dash://reference/dashboard-layout` says, with slugs where those have a ulid.
2. Change as little as you can: keep the order and the names that are there.
3. `plan_content_files` with only the files that you changed. Mend what it refuses.
4. Tell the person what changes, then `apply_content_files` with the `review` of the plan.

Connections are not in files. `source` is the name of one that already exists here. Who may see
each thing, the rules about rows, alerts and subscriptions are not in files either.
