# API error codes

Every mad-dash API error uses one envelope:

```json
{ "error": { "code": "dataset.unknown_field", "message": "…", "details": { } } }
```

`code` is a **stable, machine-readable, dot-namespaced identifier** — it doubles as
the frontend's i18n key (`errors` namespace), so renaming one is a breaking API
change. `message` is minimal English for logs; localize by `code`, not by `message`. A test
asks for words in every language of the studio for every code (`error-text.test.ts`). Who writes a query also gets `details.driverMessage` below
our words, when the server sends it.
`details` carries structured extras per code (field maps, `line`/`col`, `hint`, …);
raw driver errors appear only for owner/admin users in `details.driverMessage`.

| Code | HTTP | Description |
|---|---|---|
| `request.malformed` | 400 | The request could not be understood: unparseable body, or an HTTP method the endpoint does not support (e.g. anything but GET on the embed channel). |
| `auth.unauthenticated` | 401 | No valid authentication — the bearer token is missing, expired or revoked. Log in again. |
| `auth.sign_in_again` | 403 | The person has no password here to prove who they are, and signed in more than ten minutes ago. Sign out and in again to change the second factor. |
| `embed.invalid_token` | 401 | The embed token was rejected. Expired, forged, revoked and unknown tokens are deliberately indistinguishable from outside. The same for what [an own system signed](host-login.md) for a page. |
| `link.password_required` | 401 | The [public link](public-links.md) has a password, and the request has no key for it, or has one that is over. |
| `sso.failed` | 401 | The OIDC single sign-on handshake failed: unusable `state`, mismatched `nonce`, an id_token that failed signature/issuer/audience validation, or no verified email claim. The identity provider is never told which check failed. Also what [an own system signed](host-login.md) and was refused for the studio. |
| `ai.embed_disabled` | 403 | The embedded assistant is switched off for this credential. It is off by default and is enabled per embed token (`ai: true` when minting) or per public link, and can also be disabled install-wide with `MD_AI_EMBED_ENABLED=false`. |
| `auth.forbidden` | 403 | The authenticated user's role in the current organization does not allow this action. |
| `auth.registration_closed` | 403 | Public registration is disabled on this instance. An administrator can still invite users to an existing organization. |
| `auth.reset_unavailable` | 403 | This server has no email configured, so it cannot send a link to choose another password. An administrator of the server gives one with `mad-dash:password`. |
| `embed.site_not_allowed` | 403 | The site that shows the embed is not in the list of [allowed sites](embedding.md#3-allow-your-site) of the dashboard, or of the server. |
| `embed.widget_out_of_scope` | 403 | The requested widget is not part of the published dashboard snapshot this embed token is pinned to. |
| `plan.upgrade_required` | 403 | The organization's plan does not include this feature (only issued when entitlements mode is `enforce`; self-hosted installs default to `off`). |
| `ai.conversation_not_found` | 404 | No such assistant conversation for this user. Conversations belonging to another user or organization are reported as not found. |
| `invitation.invalid` | 404 | The invitation link is unusable — unknown, revoked, already accepted or past its expiry. All four are reported identically so the token cannot be probed. |
| `resource.not_found` | 404 | No such resource in the current organization. Cross-tenant access is reported as not found — never as forbidden. |
| `sso.disabled` | 404 | Single sign-on is not configured on this instance (`MD_OIDC_ISSUER`, `MD_OIDC_CLIENT_ID` and `MD_OIDC_CLIENT_SECRET` must all be set). |
| `access.opens` | 409 | More people will see this where it is going. `details.everybody` says that the place has no rule, and `details.people` how many of the organization will have access that do not have it now. `details.customers` counts the people of customers, and `details.shared` has the connections that they would read every row of. Nothing moved. Send the same request with `confirmAccess: true` to go on. |
| `dashboard.not_published` | 409 | The operation requires a published dashboard (e.g. minting embed tokens). Publish first. |
| `trash.purge_blocked` | 409 | The object cannot be erased while something still depends on it: a widget that a published dashboard shows, or a restricted collection with content inside, which would open to everybody. `details.reason` says which, and `details.count` how many. |
| `trash.restore_blocked` | 409 | The object cannot be restored while the object it belongs to is still in the trash: a widget alert needs its widget back first, a dashboard subscription needs its dashboard. Restore the parent, then retry. |
| `uploads.table_exists` | 409 | A CSV upload with `mode=create` targets a table that already exists in the organization's Uploads database. Pick another name, or resend with `mode=replace` to drop and rebuild that one table, or with `mode=append` to add the rows to it. |
| `uploads.table_in_use` | 409 | A model, a widget or a copy in the lake reads the table that you are deleting, and would stop working. `details.usedBy` has them in `items`, and in `hidden` the number of the ones that you may not see. Send `anyway=1` to delete it all the same. |
| `version.breaks` | 409 | Widgets would lose something or have other numbers, when a model goes back to a version or is saved with `anyway: false`. `details.consequences` lists each part with `kind` (`field`, `metric`, `segment`, or `dataset` for all of the model), `name`, `change` (`removed` or `changed`), `usedBy`, and `hidden`, the number of widgets that you may not see. Send `anyway: true` to go on. |
| `version.conflict` | 409 | The dashboard changed since it was read — reload the latest state and retry the operation. |
| `connector.in_use` | 409 | Accounts are still read through the connection (`details.accounts`), or [tables are sent](sending-tables.md) through it (`details.outlets`). Remove them first. |
| `connector.duplicate` | 409 | The account is already read into this data source. |
| `connector.currency` | 409 | The data source already has accounts of this service in another currency, and the amounts would be added. `details.currencies` has them. |
| `connector.dashboard_hidden` | 409 | The accounts of this service in the data source have a dashboard already, and whoever asked has no access to it. |
| `connector.link_over` | 404 | A [link to connect accounts](accounts-api.md) expired, was closed, or whoever made it cannot make it any more. |
| `connector.link_full` | 409 | Too many accounts were connected with one link. |
| `connector.table_taken` | 409 | The data source has a table with this name, of another account. |
| `connector.paused` | 409 | The account is paused. |
| `connector.running` | 409 | The account is being read already, or nothing of it can be read again. |
| `connector.no_source` | 409 | The data source of the account was deleted. |
| `auth.reset_invalid` | 422 | The link to choose a new password was already used, is older than one hour, or never existed. Ask for another. |
| `ai.key_required` | 422 | The signed-in user has no AI account ready to use, and the organization does not share its own. Add one under the assistant settings. |
| `ai.provider_invalid` | 422 | The requested AI provider is not one mad-dash supports; `details.supported` lists the valid names. |
| `alert.metric_unavailable` | 422 | The widget render exposes no numeric metric under the alert's `metricPath`; `details.available` lists the names it does expose (the columns of a table, and the labels of the series or KPIs of a chart, where the name of the column works too). |
| `cache.policy_invalid` | 422 | The cache policy payload is unusable: `mode` must be `off`, `ttl` or `scheduled`, a `scheduled` policy needs a complete cadence, and `ttlS` must be a non-negative number of seconds. `details.field` names the offending path. |
| `dashboard.invalid_draft` | 422 | The dashboard draft has problems that block publishing. All issues are reported at once in `details`, not just the first. |
| `dataset.invalid_expression` | 422 | A calculated-field expression failed to parse or breaks a grammar rule (unknown function, aggregate outside a metric, over the size caps); `details` carries `line`, `col`, the offending `token` and a `reason`, in a word. |
| `dataset.unknown_field` | 422 | An expression, metric, filter or query references a field or metric the dataset does not define; `details.suggestion` may carry a "did you mean" candidate. |
| `datasource.invalid` | 422 | The data source configuration is unusable: unsupported engine, blocked network target, SQLite path outside the allowed root, or a broken saved connection. |
| `invitation.email_mismatch` | 422 | The signed-in account does not own the address the invitation was issued to. Sign in as that address (or accept it while signed out) — invitations are never transferable. |
| `link.password_wrong` | 422 | This is not the password of the public link. |
| `lake.other_customer` | 422 | It reads something that was [copied to the lake](lake.md#customers) from a customer, and only goes out in a dashboard of that customer. |
| `customer.no_database` | 422 | [Each customer has its own database](customers.md#one-database-for-each-customer) here, and there is none for who asks: no customer was chosen, or the one of theirs has no connection. Nothing of another customer is given in its place. |
| `write.unavailable` | 422 | Nothing is [written](writing.md) there. `details.reason` is `login` (the connection has no login that writes), `engine` (it is only read), `same_login` (the one that writes cannot be the one that reads), or `undo_kind`, `undo_status` and `undo_columns` for what cannot be undone. |
| `write.refused` | 422 | The database did not accept the changes, and nothing changed. `details.reason` may say why: `unique`, `value_missing`, `reference`, `check`, `value_invalid`, `busy`, `refused`, `outside` (the row would not be one that this person sees) or `key`. Whoever does not see every row is not always told. |
| `write.conflict` | 409 | The row is not as it was read: `details.reason` is `changed` or `gone`, and `details.change` the place of the change in the request. Nothing changed. Read the row again. |
| `write.repeated` | 409 | A change with this `request` was already sent. `details.status` says how it ended. |
| `write.failed` | 422 | The procedure failed, and may have changed something before that, by a `COMMIT` of its own. It is in the history as `failed`. `details` are the ones of `write.refused`, when the database gave a reason. Look at the rows before running it again. |
| `write.unknown` | 502 | The connection was lost while the database was saving. Look at the rows before sending anything again. |
| `customer.not_empty` | 409 | The [customer](customers.md#archive) still has collections or connections, maybe in the trash. Move them or erase them, or archive the customer. |
| `theme.unreadable` | 422 | People could not read what is written with the colors of a [theme](brand-and-themes.md#themes) or of the brand. `details.problems` has each one: `mode`, `what` (`text` or `accent`), `on` (`card` or `page`), its `ratio` and the one that it `needs`. |
| `materialization.disabled` | 422 | Dataset materialization is switched off on this instance (`MD_MATERIALIZE_ENABLED=false`). |
| `materialization.params_required` | 422 | The dataset declares a REQUIRED parameter, so it cannot be materialized: a required parameter is per-request by definition, and a single stored table could only ever hold one of its answers. Give the parameter a default (making it optional) or leave the dataset live. |
| `materialization.too_large` | 422 | The materialization run exceeded a guard rail — more rows than `MD_MATERIALIZE_MAX_ROWS` or more data than `MD_MATERIALIZE_MAX_KB`. The model is answered by its source; narrow the dataset or raise the cap. |
| `notification.channel_invalid` | 422 | The notification channel configuration is unusable for its type: an email channel with no valid recipient, a Slack channel whose URL is not a `https://hooks.slack.com/…` incoming webhook, a Telegram channel or a Slack app whose token or chat is not one, a Discord channel whose URL is not a webhook of Discord, a WhatsApp channel without a template that says how to stop or with somebody who has no consent, or a webhook channel whose target is not a valid http(s) URL (https and a public host are required when `MD_BLOCK_PRIVATE_NETWORKS` is on). `details.field` names the offending key. |
| `notification.service_failed` | 502 | The service of a channel (today, WhatsApp) refused what was asked while somebody set the channel up. The message says what to look at there, with the number of its error. |
| `notification.no_destination` | 422 | The subscription or alert would have nowhere to deliver: it lists neither email recipients nor notification channels. Add at least one of the two. |
| `params.invalid` | 422 | A supplied parameter value is undeclared, has the wrong type, or is otherwise unusable; `details.param` names it. |
| `pivot.too_large` | 422 | The pivot result exceeds the configured cell/column/row caps — add filters or reduce granularity. |
| `query.cost_limit` | 422 | The query would scan more data than the connection's cost cap allows and was refused BEFORE running, so nothing was billed. Only the pay-per-scan warehouses can raise it — today that is BigQuery, whose `maximumBytesBilled` is set from `options.max_bytes_billed` on the connection or `MD_BIGQUERY_MAX_BYTES_BILLED` on the instance. Narrow the query (a partition filter is usually what is missing) or raise the cap. |
| `query.engine_too_old` | 422 | The calculation needs a newer version of the database than the one of the connection. `details` has the `engine`, its `version` and the one that it `needs`. |
| `query.failed` | 422 | The data source rejected the query. `details.hint` suggests a likely cause (`answer_too_large`: more than 64 MiB, so ask for fewer columns or rows; `too_many_documents`: a collection of MongoDB with more of them than `MD_MONGODB_MAX_DOCUMENTS`); the raw driver message appears only for owners/admins (`MD_EXPOSE_DRIVER_ERRORS`). |
| `rollup.invalid` | 422 | The pre-aggregation cannot be built as described: an unknown field or metric, a time dimension that is not a date, a metric whose value at one grain says nothing about its value at another (`countDistinct`), or a dimension taken from the to-many side of a join, whose stored groups repeat rows other aggregates deduplicate. `details.reason` names which, and `details.field` the offending key. |
| `semantic.fanout_key_missing` | 422 | A model declares a to-many join (`joins[].cardinality: "many"`) that repeats the rows of a table, but that table declares no `tables[].key`, so the compiler cannot aggregate over deduplicated rows without double counting; `details.alias` names the table alias that needs the key and `details.fannedBy` the joins that multiply it. |
| `semantic.invalid_calculation` | 422 | A calculation over the answer of a question cannot be made: `details.reason` is `shape`, `name`, `needs_date`, `not_additive`, `unit`, `within` or `date`, explained in [Calculations over time](semantic-layer.md#calculations-over-the-answer), or `summarized_twice`, `not_last` or `nothing_together`, explained in [Questions in steps](semantic-layer.md#questions-in-steps). |
| `semantic.too_many_groups` | 422 | A calculation needs every group of the question, and there are more than `MD_PIVOT_CELLS`. Add a filter or group by something larger. |
| `sql.forbidden` | 422 | The SQL statement was rejected by the guard: only a single read-only SELECT (or WITH … SELECT) statement is allowed. |
| `sql.parameter_list` | 422 | A parameter that takes several values is not between parentheses, as in `IN (:name)`; `details.param` names it. |
| `sql.optional_piece` | 422 | A `[[ … ]]` of the SQL has no end, or is inside another one. |
| `sso.cancelled` | — | The person gave up at the provider. This and the next three come in the address of the sign-in page of the studio, not in an answer of the API. |
| `sso.no_account` | — | Google, Microsoft or GitHub vouched for an address that nobody here has and nobody invited. See [sign-in providers](sign-in-providers.md#who-enters). |
| `sso.email_unverified` | — | The provider does not say that it checked the address. |
| `sso.use_organization` | 403 | A directory put this person here, so they sign in through their company. Only this one is also an answer of the API, to a passkey. |
| `sso.provider_refused` | — | The person [turned this provider off](sign-in-providers.md#turning-one-off) in their account. |
| `sso.metadata_invalid` | 422 | An uploaded SAML identity-provider metadata document could not be read: it is not well-formed XML, it carries a DOCTYPE (never accepted), or it describes no `IDPSSODescriptor`. `message` names the specific problem — this endpoint is admin-only, unlike the login path, which never says which check failed. |
| `subscription.schedule_invalid` | 422 | The email subscription cadence is incomplete or inconsistent: a weekly schedule needs a weekday, a monthly one needs a day of month, and the timezone must be a valid IANA identifier. |
| `timeline.import_invalid` | 422 | The timeline CSV import could not be read: the file is empty, it carries no recognizable date and title columns (`details.header` lists the header row that was found), or it holds more rows than `MD_TIMELINES_IMPORT_MAX_ROWS`. Rows whose DATE is unreadable are not an error — they come back in the response `skipped` list with their line numbers. |
| `uploads.disabled` | 422 | CSV upload is unavailable because SQLite data sources are switched off on this instance (`MD_ALLOW_SQLITE=false`) — uploads are stored as a managed per-organization SQLite file. |
| `uploads.too_large` | 422 | The CSV exceeds an upload cap: more than 200,000 data rows, or a column count above the per-table limit. Split the file or load it through a real data source. |
| `validation.failed` | 422 | One or more request fields failed validation; `details` maps each field to its messages. |
| `widget.invalid_spec` | 422 | The widget spec is structurally invalid for its kind (model / sql / pivot) — e.g. SQL placeholders that do not match the declared params. |
| `widget.param_not_bindable` | 422 | A dashboard filter is bound to a widget parameter that does not exist or cannot accept the binding. |
| `auth.second_factor_required` | 403 | The organization asks for a second factor and this person signed in with only a password. They turn theirs on in their account, and then everything opens. See [accounts](accounts.md#two-step-sign-in). |
| `auth.network_refused` | 403 | The organization does not open from the address of this request, for a person, an agent or an API key. See [accounts](accounts.md#networks). |
| `auth.outside_hours` | 403 | The organization is closed at this hour for whoever is not an owner. See [accounts](accounts.md#hours). |
| `auth.sso_required` | 403 | The organization only takes people who signed in through the company. See [accounts](accounts.md#only-through-the-company). |
| `auth.captcha_refused` | 422 | The installation asks for a captcha, and `captcha` is missing, was already used or is wrong. |
| `auth.passkey_refused` | 422 | The passkey is not one of here, or its answer was late, used before, or from a device that did not check the person. With 404, the address of the studio has no name, so browsers offer no passkeys. |
| `live.off` | 404 | The installation does not bring quotes nor the weather (`MD_LIVE_DATA=false`). |
| `live.unavailable` | 502 | The source of the quotes or of the weather did not answer, and there is no earlier answer to show. |
| `account.device_unknown` | 422 | What the browser gave is not of a service of notices that is known here: Chrome, Edge, Firefox or Safari. |
| `account.devices_full` | 409 | The person already has 10 devices with notices. |
| `account.device_silent` | 502 | The notice to try did not get to the device. Its service did not answer, or the browser does not want notices any more, and then the device leaves the list. |
| `auth.captcha_unavailable` | 503 | The service of the captcha did not answer, or refused the keys of the installation. The log of the server says which. |
| `auth.directory_unavailable` | 503 | The password is not one of here, and the LDAP directory could not be asked. The log of the server says why. |
| `auth.too_many_attempts` | 429 | Too many wrong passwords for this address from this network, or too many wrong codes of its second factor. `details.retryAfterSeconds` says how long to wait. See [accounts](accounts.md#wrong-passwords). |
| `mcp.connection_invalid` | 422 | A program asked to be [connected](mcp.md#how-it-works) in a way that is not accepted. `details.reason` has the name of OAuth for it. The addresses that programs call answer with the errors of OAuth instead, as `{"error": "invalid_grant"}`. |
| `ai.limit_reached` | 429 | The questions that the account of the organization pays for this month are used; `details` has `limit`, `period` and `whose` (`person`, or `origin` for everybody in the studio). It clears when the month ends, when an administrator raises the limit, or when the person adds an account of their own. |
| `ai.study_too_many` | 429 | The person already has two researches or presentations being made. Wait for one, or stop it. |
| `ai.study_not_planned` | 409 | The research has no plan that waits for a person: it already started. |
| `ai.study_unplanned` | 422 | The model answered without a plan that can be followed. Nothing was made: ask again, or say more about what you want to know. |
| `ai.study_empty` | — | The research or the presentation ended with nothing to show. It is not the answer of a request: it is in the `error` of the research. |
| `ai.not_verified` | 403 | The assistant of this organization only uses what is verified, and this is not. |
| `ai.embed_limit_reached` | 429 | The organization has spent its monthly allowance of embedded-assistant questions: the limit that an administrator chose for embedded dashboards or public links, or `MD_AI_EMBED_MONTHLY`; `details.limit` and `details.period` say how many and for which month. Unlike a burst rate limit this does not clear on its own — it resets at the start of the next month, or when the cap is raised. The embedded UI renders it as a dedicated "limite atingido" state. |
| `download.forbidden` | 403 | Taking results out in a file is turned off: for a [group](access-groups.md#downloads) of the person, or in the [embed token or public link](embedding.md) of the visitor. |
| `export.outdated` | 403 | What the person may read changed after the file was made. Ask for the file again. |
| `export.too_many` | 429 | The person already has three files waiting or being made, or the public link or the token of the embed has ten. Wait for one, or delete it. |
| `report.borrows` | 422 | The table shows the number of another card as its goal, and not everybody who sees the table sees that card. Take the goal out, or type it, to keep the report. |
| `report.closed_full` | 422 | The organization has no more room for closed reports; `details.maxMegabytes` is how much it has. Delete some, or raise `MD_CLOSED_REPORTS_MAX_MB`. |
| `export.no_pdf` | 422 | A PDF was asked for, and the server does not have Typst, the program that makes them, or for a dashboard the compiled code of the charts. The image has both. See [configuration](configuration.md#files-with-all-the-rows-of-a-table). |
| `export.too_large` | - | The `error` of a PDF that would have too many pages or bytes, or take too long. Use filters, or ask for the tables in another format. |
| `export.empty` | - | The `error` of a document made of a [template](document-templates.md) when the table has no rows with these filters. |
| `export.template` | - | The `error` of a document whose template asks for columns that the table does not have, or that are hidden from who asked. |
| `export.no_converter` | 422 | A PDF of a file of Word was asked for, and this installation has [no converter](document-templates.md#a-pdf-of-a-file-of-word). |
| `export.converter_failed` | - | The `error` when the converter did not answer or refused the document. The file of Word can still be made. |
| `export.too_wide` | - | The `error` of a file in RTF, which may have 63 columns, or in the format of Excel 97, which may have 256. Ask for the table in another format. |
| `repository.invalid` | 422 | The git repository of the [content](content-as-code.md#a-git-repository) cannot be used like this, or there is nothing to propose. `details.field` or `details.reason` says why. |
| `connector.unknown` | 422 | There is no service with this name. |
| `connector.unauthorized` | 422 | The service refused the credential. Connect again, or check the key. `details.reason` is `host_key` when an SFTP server is not the one of the first time, and `private_key` for a key that cannot be read. |
| `connector.forbidden` | 422 | The credential works, and may not read what was asked for. |
| `connector.limited` | 422 | The service asked to wait. A reading goes on later by itself. |
| `connector.unavailable` | 422 | The service did not answer. A reading tries again by itself. |
| `connector.address` | 422 | The address cannot be called. `details.reason` is `private` for one of the internal network, `insecure` for a key that would go without encryption, and `certificate` for a server of files whose certificate is not valid. |
| `connector.rejected` | 422 | The service did not accept the request. `details.reason` is the code that it gives. |
| `connector.missing` | 422 | The service does not have what was asked for, or the connection does not reach it. |
| `connector.unexpected` | 422 | The answer of the service is not as its documentation says. |
| `connector.too_large` | 422 | The file or the answer of the service is above the limit. |
| `connector.values` | 422 | A value does not fit in the type of its column, which is in `details.reason`. |
| `connector.columns` | 422 | The file does not have a column that is read from it, which is in `details.reason`. The table stays as it was until somebody confirms the columns. |
| `connector.no_app` | 422 | Nobody [registered an app](connected-accounts.md#connect-one) at the service. `details.app` says which. |
| `post.needs_person` | 403 | Only a person who signed in to the studio [publishes](social-posts.md#who-publishes): not a key, a program, or the assistant. |
| `post.changed` | 409 | The post is not the one that was on the screen of who confirms or approves it. Read it again. |
| `post.is_out` | 409 | What was asked cannot be done with a post that is out, is going out, or may be out. |
| `post.not_ready` | 422 | The network would not take the post. `details.problems` has what is wrong, by field. |
| `post.profile_in_use` | 409 | Posts still wait to go out through the profile or its account. Cancel them first. |
| `ad.needs_person` | 403 | Only a person who signed in to the studio [changes the ads](ad-changes.md#who-changes-them): not a key, a program, or the assistant. |
| `ad.changed` | 409 | The network, or the account here, is not as it was on the screen of who confirms. Read the change again. |
| `ad.is_out` | 409 | The change was confirmed before, or another one of the same campaign or ad is on its way. |
| `ad.not_ready` | 422 | The change cannot be made now. `details.problems` says why: `off`, `already`, `no_cap`, `over_cap` or `no_budget`. |
| `ad.account_in_use` | 409 | Changes are on their way in the ad account, or somebody has to say what became of them. |
| `post.no_space` | 422 | There is no space left for the files of the posts. `details.bytes` is the limit. |
| `connector.needs_login` | 422 | The service is connected through its own page, and not with a key. |
| `connector.needs_key` | 422 | The service is connected with a key, and not through a page. |
| `connector.login_expired` | 422 | The `state` of a sign-in is unknown, was used, is older than fifteen minutes, or is of another person or organization. All are reported identically. |
| `connector.login_refused` | 422 | The service did not give the access, or the person said no. |
| `connector.other_person` | 422 | A connection was made again with another account of the service. |
| `connector.not_shelf` | 422 | The data source does not keep connected accounts. |
| `connector.not_source` | 422 | The service takes rows and gives none, so it has no accounts to read. |
| `connector.no_space` | 422 | The tables of the data source reached `MD_CONNECTORS_MAX_MB`. It is the reason of a reading that failed. |
| `rate_limit.exceeded` | 429 | Too many requests against a rate-limited operation; retry after the window resets (`Retry-After` header). |
| `internal.error` | 500 | Unexpected server-side failure — nothing actionable in the request itself. Check the server logs. |
| `internal.unexpected` | 500 | An exception no endpoint anticipated. Unlike `internal.error` (which a service raised deliberately) this one means a bug: the API answers the standard envelope with no detail, and the real exception is in the server log under the request's `X-Request-Id`. Raw driver text is added as `details.driverMessage` only for an owner/admin caller while `MD_EXPOSE_DRIVER_ERRORS` is on. |
| `materialization.failed` | 500 | The materialization run could not complete — the source query failed, or the managed store could not be written. The dataset falls back to querying the source; `details.reason` carries the stage that failed. |
| `ai.slack_refused` | 422 | Slack did not take the token of the app. `details.reason` is its own code, or `not_a_bot`. |
| `ai.unavailable` | 502 | The AI provider did not answer, or refused the key; `details.provider` says which. In `POST /ai/ask`, `details.reason` says why. |
| `ai.no_sql` | 422 | No SELECT that only reads came out of what was asked. Nothing was changed. |
| `ai.no_formula` | 422 | No formula that the language takes came out of what was asked. Nothing was changed. |
| `ai.catalog_unavailable` | 502 | The AI provider could not be reached (or rejected the key) while listing its models; `details.reason` carries the upstream status. |
| `repository.unavailable` | 502 | The git repository did not answer as one. `details.reason` is `unreachable`, `refused` (the token), `not_found`, `empty`, `no_branch` or `timeout`. |
| `datasource.unreachable` | 502 | mad-dash could not reach the data source: connection refused, DNS failure, or SSH tunnel down. |
| `ai.embed_unavailable` | 503 | The embedded assistant is enabled but cannot answer: the organization has no LLM key configured (embedded assistants spend the ORGANIZATION's key, never the viewer's), or the provider call failed. Deliberately undifferentiated — the viewer is the host's customer and must not learn anything about the host's AI configuration. |
| `service.not_ready` | 503 | Returned by `GET /api/v1/ready` when a required dependency (the app database, the cache store or the queue connection) is unavailable. Load balancers and Kubernetes readiness probes should take the instance out of rotation; `/api/v1/health` stays 200 because the process itself is alive. The per-check breakdown appears in `details.checks` only for loopback callers or a request carrying `MD_PROBE_TOKEN`. |
| `lake.off` | 503 | The installation has no [lake](lake.md): `MD_LAKE_SOCKET` is empty. |
| `lake.invalid` | 422 | A table cannot be copied as it was asked. `details.field` says what to change. |
| `lake.running` | 409 | The table is being copied, or the copy is past the moment when that could be done to it. |
| `lake.many_plans` | 409 | There are 10 plans of copies, or 10 of generated tables, waiting for a person. |
| `lake.plan_over` | 409 | The plan was decided, its 24 hours are over, or the table that it changes is gone. Also of the plans of generated tables, as the next one. |
| `lake.plan_changed` | 409 | The plan is not the one that was read, because something changed since. It was written again: read it and approve that one. |
| `lake.no_source` | — | In a copy: its data source is in the trash. |
| `lake.source_changed` | — | In a copy: a column that is copied, or that tells the rows apart, is not in the database any more. Somebody [decides](lake.md#when-your-table-changes) on the page of the table. |
| `lake.version_gone` | 409 | The lake does not have a table as that copy left it any more. In a copy: the engine did not find it. |
| `lake.table_gone` | — | In a copy: the table is not in the database any more, or its connection may not read it. |
| `lake.no_key` | — | In a copy: the table has more than a million rows and no key to read it in parts. |
| `lake.too_many_rows` | — | In a copy: more rows than `MD_LAKE_MAX_ROWS`. |
| `lake.too_long` | — | In a copy: it read for longer than `MD_LAKE_MAX_MINUTES`. Copy only what changed. |
| `lake.no_space` | — | In a copy: the organization has `MD_LAKE_MAX_GB` in the lake. |
| `lake.out_of_order` | — | In a copy: the database gave rows that are not after the last ones, because it does not order the key of the table as it compares it. |
| `lake.too_alike` | — | In a copy: too many rows have the same values in the columns that ClickHouse sorts the table by, so it cannot be read in parts. Choose a key. |
| `lake.key_repeated` | — | In a copy: two rows have the same key, or a row has none, in a database that does not enforce it. Choose another key. |
| `lake.too_costly` | — | In a copy: the database would charge for more bytes than the limit. Nothing was read. |
| `lake.answer_expired` | — | In a copy: BigQuery or Snowflake did not keep the answer until it was read. |
| `lake.types_changed` | — | In a copy: the type of a column changed to one that does not fit in what was published. Somebody [decides](lake.md#when-your-table-changes) on the page of the table. |
| `lake.engine_off` | — | In a copy: the program that keeps the lake does not answer. |
| `lake.files_lost` | — | In a copy: files of the table are not in the lake any more, as after an old [backup](lake.md#backup). All of its rows are copied again. |
| `lake.store_off` | — | In a copy: the bucket with the files of the lake does not answer, or refuses its key. |
| `lake.engine_memory` | — | In a copy: the program needed more memory or temporary disk than it may use. |
| `lake.something_left` | — | In the erasure of a person: something of them was still found afterwards. Ask for it again. |
| `lake.key_unknown` | 409 | In a copy, or when looking for a person: the codes were made with an `APP_KEY` that the server does not have. Put it in `APP_PREVIOUS_KEYS`. When only the codes of a table are of that key, copying the table again is enough. |
| `lake.key_changed` | — | In a copy: `APP_KEY` changed in the middle of it. Another run, of the whole table, began by itself. |
| `lake.engine_failed` | — | In a copy: the program could not publish it. Its log says why. |
| `transform.invalid` | 422 | A [generated table](lake.md#tables-made-of-others) cannot be made as it was asked. `details.reason` says why: `name`, `taken`, `room`, `params`, `columns`, `missing`, `mark`, `cycle`, `checks`, `dataset`, `calculated`, `engine` or `per_customer`; and by [Python](python.md) `python_missing`, `python_off`, `python_whole`, `reads`, `table` or `nothing`. Of the blocks of a drawing, `details.block` says which one, and the reason can also be `shape`, `from`, `repeated`, `result`, `many`, `long`, `condition`, `calculation`, `on`, `by`, `summary`, `sql` or `kind`. It is a 409 when somebody opens a table that has no rows yet (`empty`), or that changed since they looked (`changed`). |
| `transform.running` | 409 | The table is being made. |
| `transform.in_use` | 409 | Another generated table is made of it: `details.label`. |
| `transform.origin_failed` | — | When making a table: one that it is made of was not made in the same round, so it stayed as it was. |
| `transform.no_source` | — | When making a table: its data source is in the trash, or got rules for its rows. |
| `transform.too_many_rows` | — | When making a table: more rows than `MD_LAKE_MAX_ROWS`. Make only what changed. |
| `transform.column_missing` | — | When making a table: the key or the date of change is not in the answer, or two columns have the same name. |
| `transform.column_mark` | — | When making a table: what tells the new rows is neither a date nor a whole number. |
| `transform.column_type` | — | When making a table: a column has a type that is not kept. Turn it into text. |
| `transform.check_failed` | — | When making a table: a check that keeps the rows from before was not true. `lastRun.checks` says what was found. |
| `transform.no_space` | — | When making a table: the organization has `MD_LAKE_MAX_GB` in the lake. |
| `transform.code_failed` | — | When making a table by [Python](python.md): the code has an error. The run has its text and its line in `output`. |
| `transform.code_shape` | — | What the code gave back is not a table, or a column has values of more than one kind. |
| `transform.code_memory` | — | The code needed more memory than it may use. |
| `transform.code_timeout` | — | The code took too long. |
| `transform.code_large` | — | The code made more rows than it may. |
| `transform.code_off` | — | An administrator turned Python off after the table was made. |
| `transform.runner_off` | — | What runs the code did not answer, after trying again. |
| `data_test.invalid` | 422 | A [test of a model](semantic-layer.md#tests-of-a-model) cannot be as it was asked. `details.field` says what of it, and `details.reason` why: `metric`, `segment`, `limits`, `params`, `schedule`, `room`, `no_source` or `per_customer`. |
| `data_test.no_source` | — | In the `error` of a test: the connection is in the trash, or its rows have rules now. |
| `data_test.no_number` | — | In the `error` of a test: the answer is not a number. |
| `query.timeout` | 504 | The query exceeded the configured statement timeout (`MD_STATEMENT_TIMEOUT_MS`). |

The codes are in `backend/api/codes.go`, and a test fails when one of them is not here.
