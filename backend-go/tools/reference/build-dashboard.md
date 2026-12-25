Build a mad-dash dashboard for this:

> {{.Brief}}

{{if .Source}}Use the connection {{.Source}}.{{else}}Choose the connection with list_data_sources, and ask when it is not clear.{{end}}

Work in this order, and do not skip the preview:

1. Read `mad-dash://reference/widget-spec`.
2. `get_data_source_schema` to see what there is, then `run_sql` to look at real rows.
   Design from the data you saw, not from the names.
3. For each widget: `preview_widget` until it is right, then `create_widget`. A few good
   widgets are better than many.
4. `create_dashboard`, then `update_dashboard` to place them. Separate the parts with notes
   of variant `heading`.
5. `publish_dashboard`, and tell me its name and ulid. Make a public link only if I ask.

Tell me what you found in the data on the way: the numbers matter more than having built it.
