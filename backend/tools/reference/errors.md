# Errors

A tool that fails answers `{"error": {"code", "message", "details"}}`. The code never
changes, and `details` names what is wrong. Read it and fix the call: most of these fail
again when nothing changes.

| code | what to do |
|---|---|
| `widget.invalid_spec` | `details.field` says which key is wrong. See mad-dash://reference/widget-spec. |
| `dataset.unknown_field` | A field or metric that the model does not have. `get_dataset` has the names. |
| `dataset.invalid_expression` | A calculated field cannot be read. |
| `sql.forbidden` | It is not a single read-only SELECT. |
| `sql.parameter_list` | A param with `multiple` goes between parentheses: `IN (:name)`. `details.param` names it. |
| `sql.optional_piece` | A `[[ … ]]` has no end, or is inside another one. |
| `params.invalid` | A value does not fit the type its param was declared with. |
| `validation.failed` | `details` says which argument, or which rule each field broke. |
| `resource.not_found` | A wrong ulid, OR something this person may not see. What is restricted does not say that it exists. |
| `auth.forbidden` | `details.requiredRole` is the role it takes. `details.reason: tool_not_allowed` means that the token does not allow the tool, `insufficient_scope` that the person has to connect the program again and allow more, and `not_for_group` that an administrator does not let their group use it. Trying again does not help: tell the person. |
| `notification.no_destination` | Nobody to send it to. Ask the person for an address, or for a channel of `list_notification_channels`. |
| `dashboard.not_published` | Publish first. `share_dashboard` does it for you. |
| `dashboard.invalid_draft` | The layout has a widget that does not exist. |
| `rate_limit.exceeded` | Wait a minute. |
| `datasource.unreachable`, `query.timeout` | The database of the customer, not your call. Tell the person. |
