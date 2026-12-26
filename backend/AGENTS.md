# mad-dash backend in Laravel for Go

The first version was in PHP, and is deleted. Plan and reasons of the rewrite:
`../docs/plans/2026-12-25-laravel-go.md`.

## Rules

- **Nobody runs this product yet.** Write no code for upgrades, old data or old names.
- **The answers recorded from PHP are the safety net**, down to error codes and `{}`
  against `[]`: the studio reads them. Where PHP is wrong, do it right, list the case
  with its reason in the test, and change the studio in the same PR if it reads it.
  `../docs/api-contract.md` and `../docs/engine-reference.md` describe the recording.
- **`engine/` is plain Go.** Nothing below it imports the framework or the
  application; a test fails if it does.
- **The organization comes from the context**, never from a package variable: every
  request shares one process here. Rows that belong to one are read with `tenant.Query`
  and stored with `tenant.Create`, which panic without it. `tenant.Unscoped` needs a
  reason. A test reads the source and fails on any other way in.
- **Settings have the names of the framework** (`DATABASE_URL`, `OTEL_*`), or `MD_*` for what
  is ours. Each one has its row in `../docs/configuration.md`: `tests/docs` fails without it.
- Registering a route makes its recorded cases run (`tests/contract`): answer, headers and
  rows.
- **Input goes through `input`**, not the framework's validation: clients read the rules
  that failed, by the names of Laravel in PHP. Errors are `api.Fail`.

## Layout

- `bootstrap/`: application options and database settings.
- `routes/`: the routes of the API (`api.go`), and the ones with rules of their own
  (`bare.go`).
- `handlers/`, `models/`, `actions/`, `jobs/`, `commands/`: as in the framework's guides.
- `studio/`: serves the files of the frontend. `release/`: which version this is.
- `access/`: middleware that decides who enters a route.
- `tenant/`: the only door to the rows of an organization. `tenant.People` are the members
  who are not the account of an API key.
- `permissions/`: what a member may do with each data source and collection.
  `rowaccess/`: whether they may read all of its rows.
- `catalog/`: the tables of the customers as people should see them: names, what is hidden,
  what each column means.
- `boards/`: widgets and dashboards: saving, publishing and drawing them. What a reader gets
  comes from the published version, layout, filters and widgets alike.
- `customers/`: the clients of the organization: what is of each one, its team, its people, archiving.
  Who sees what is still decided in `permissions/`, and `access/customer.go` has the only routes that
  the people of a customer have.
- `overview/`: the customers side by side: which model has the numbers of each one, and what adds up in
  the total. What it cannot tell whose it is, it leaves out.
- `dictionary/`: what the organization wrote in other languages, for who reads an embed.
- `comments/`: what people write to each other about a dashboard, who reads each conversation, and the
  emails to who was mentioned.
- `content/`: what every kind of content has: lists, collections, stars, pins and badges.
- `versions/`: each model and widget as it was every time it was saved. `semantic.Save` and
  `boards.SaveWidget` write them: nothing else changes the content of one.
- `trash/`: what was deleted, bringing it back and erasing it. Something that may be deleted
  goes in its list of kinds, and what it would break when erased in its notes.
- `tools/`: what an agent may do, through the handlers of the API as the person. The ones
  that delete, show something to others or touch a connection are marked, and the chat
  asks a person before it runs them.
- `oauth/`: programs that people connect to their account through MCP.
- `conversations/`: the chat of the studio: turns, history and approvals.
- `studies/`: what the assistant does by itself: researches and presentations. Every number in
  them comes from a query, and `engine/insight` puts it in the text.
- `explainer/`: the assistant of visitors, who only read the dashboard that they see.
- `aikeys/`: the keys of the language models, of people and organizations, and what the
  ones of an organization are spent on.
- `exports/`: the files with all the rows of a table, the documents that templates make of them, or with a whole dashboard, made in the
  queue for one person or one public link, and the closed reports: the ones that were kept as
  they were. `prints/`: a dashboard on pages, as its reader
  sees it.
- `background/`: remembers how the work that nobody waits for went. `monitoring/`: what an
  administrator should look at: content, deliveries, what comes next, what is open.
- `usage/`: counts what people look at.
- `logs/`: hides secrets and addresses in every line of the log.
- `timelines/`: the events that explain a chart, and who may see them.
- `attributes/`: what the organization knows about each member for the rules about rows, and
  which origin wins.
- `audit/`: the trail of who did what, which is only added to. What changes who may do
  something calls `audit.Change`, and `tests/feature` fails on a route that is in no list.
- `signins/`: who signed in and who tried, and how many wrong passwords are too many.
- `factors/`: the second step of signing in: codes of an app and recovery codes.
- `passkeys/`: keys that a device of the person keeps, in place of the password.
- `passwords/`: what a password may be, and the links to choose another.
- `oidc/`: signing in at the provider of the whole installation. `ldap/`: checking a password in
  its directory. `captcha/`: asking whether a person filled in a form.
- `hostlogins/`: letting in who an own system of the organization signs that somebody is.
- `saml/`: checking what the provider of an organization signed.
- `scim/`: the protocol of the identity providers. `directory/`: what one of them may do to
  the people of an organization, and the only way it changes them.
- `sources/`: the only door to the databases of the customers. It applies the limits, the
  SQL and network guards, and the history.
- `writes/`: changes rows in the databases of the customers, and is the only thing that does. It takes no SQL:
  `engine/writing` makes the few statements, of what an administrator opened, and `sources.Write` sends them
  with a login of its own. No key and no agent gets there.
- `owncode/`: which code that people wrote for the cards may run in the browser of a reader. A person lets each
  text run, once; no key, no agent and no file does.
- `prepared/`: the copies and rollups of a model: when each one is made, and which one
  answers a question. `copies/`: the file they are in, which no data source may reach.
- `recovery/`: whether a restored copy of an installation can be read.
- `lakes/`: which tables of the customers are copied whole, when, and how each copy goes.
  `../lake` is the program that keeps them, with a module of its own.
- `transforms/`: the tables that are made of a query. `lakes/generated.go` puts them in the lake, and `engine/transform`
  knows what a query reads and in which order they are made. `engine/flow` shows a query as blocks and writes
  the blocks as that query: nothing else is kept of a drawing. Whoever may see one is in `rowaccess/lake.go`.
- `deliveries/`: alerts, subscriptions and the tables kept at other services: who is due, with whose access each one is drawn,
  and that nothing is sent twice. `notify/`: what a message says in each channel.
- `mailroom/`: from whom, through which server and to which addresses an organization sends its
  reports and alerts. The emails about accounts do not go through it.
- `webhooks/`: tells other systems what happens, with names and never a value: signed, tried
  again, with a history. `audit.Record` is what calls it for most events.
- `openapi/`: the description of the public API, which `go test ./tests/openapi -update` writes
  from the handlers. A new route has its scope in `access/scopes.go`.
- `phones/`: who may get a message on WhatsApp: who asked to stop, how many left today and what the
  service tells. `engine/whatsapp` talks to it.
- `mails/`, `resources/views/mails/`: the emails. `smtp/` delivers them.
- `appearance/`: how what an organization shows looks: its brand, themes, logos and the pictures
  of the cards. `engine/look` makes all the colors from a few, and `engine/media` cleans files.
- `input/`, `api/`: what comes in and what goes out, in the shapes that the studio and the customers read.
- `contentcode/`: the content of an organization as files: writing them, planning and applying.
  What a file has of each kind is written in `state.go` and read in `read.go`.
- `spaces/`: a copy of the content of an organization, in another one that only its administrators enter, and
  what changed in each side going to the other. It uses the files of `contentcode/`.
- `repository/`: reads and proposes those files in git, without running anything of it.
- `setup/`: the first organizations of an installation, from a file.
- `moving/`: makes the content of one connection read another one.
- `solutions/`: dashboards in a file, with everything they need, for another organization.
- `database/seeders/`: the content to develop and test with, as solution packages.
- `templates/`: a dashboard copied for each customer, with `solutions/`, and brought up to date while nobody
  changed the copy.
- `demos/`: the organizations of the public demonstration, one for each visitor.
- `onboarding/`: the first steps of a member. `samples/`: the example of a small business.
- `handlers/goals/`: the goals of the organization. `boards/goals.go` puts them in the cards, and
  only for who may read all the rows.
- `uploads/`: tables made of the spreadsheets that people send, which `engine/intake` reads.
- `connectors/`: the accounts of other services: the credentials, and the readings that put rows in
  tables of `uploads/`. `engine/connector` has one file for each service and never sees the database.
  The services that take rows are its `Destinations`.
- `adchanges/`: pausing campaigns and ads, turning them on, changing their creative and boosting posts. As in `posting/`, only
  a person confirms one, and what spends is checked against the most of the month. `engine/advertising` has the networks.
- `posting/`: the posts for the social networks. Only `Confirm` lets one go out, and only a person in the
  studio may call it; only `publish.go` sends one, once. A lost answer is asked about, never sent again.
  `links.go` lets a customer review some of them without an account.
  `engine/social` has one file for each network, and its logins are not the ones of `connectors/`.
- `ready/`: the dashboard that each service has, as a package of `solutions/`. `engine/connector/guides.go`
  is what the assistants know of how each one counts.
- `engine/`: SQL, semantic layer, transports, guards, charts.
  - `transport/`: queries on the databases of the customers. One pool and one SSH tunnel
    for each source, shared by every request.
  - `cloud/`: enters a database as the machine that the product runs on, with a token of its cloud.
  - `llm/`: talks to language models. Its errors have its own words, because a provider may
    repeat the key.
  - `outline/`: the rows of a table in groups, with the total of each one.
  - `document/`: fills files of Word and sheets of labels. The file comes from outside: what is not in a
    list of parts is refused.
  - `chart/`: the charts of the studio as SVG, from the code of the frontend itself
    (`frontend/src/server`). `paper/`: PDF files, with Typst. `font/`: the letters of both.
  - `adhealth/`: the score of an ad account, by fixed rules. `connectors/health.go` gives it the days.
  - `lake/`: reads a table in parts, hides what is personal and talks to the engine of `../lake`.
  - `runner/`: gives rows to the Python that somebody wrote, in the program of `../runner`, and takes its table.
  - `target/`: how a number is doing against what is wanted of it in a period.
  - `dbtest/`: the real databases of the tests that compare answers.
- `third_party/`: libraries that we had to change, each with the reason in its README. The notices
  of the drivers are in `DRIVER-LICENSES.txt`, which goes in the image.
- `tests/contract/`: the cases recorded from PHP. `tests/feature/`: tests through HTTP.
  `tests/docs/`: what the documents promise. `tests/browser/`: does what the browser
  tests cannot wait for, like the hour of an alert.

## Commands

- `nice go test -p 2 ./engine/<package>`, `go vet ./...`, `gofmt -w .`: while working, test
  only what changed. CI runs everything with `-race` and on the real databases; fuzzing is
  for when a parser changes, and briefly.
- `MD_TEST_POSTGRES=postgres://… go test ./tests/...`: the same tests on PostgreSQL. Use
  a throwaway server: each run leaves a template database behind.
- `MD_TEST_POSTGRES`, `MD_TEST_MYSQL`, `MD_TEST_MARIADB`, `MD_TEST_CLICKHOUSE` and
  `MD_TEST_SQLSERVER`, or `MD_TEST_ORACLE`, `MD_TEST_ORACLE23`, `MD_TEST_FIREBIRD25`,
  `MD_TEST_FIREBIRD`, `MD_TEST_FIREBIRD5`, `MD_TEST_REDSHIFT`, `MD_TEST_TRINO`,
  `MD_TEST_DRUID`, `MD_TEST_VERTICA`, `MD_TEST_SYBASE`, `MD_TEST_SPARK` and `MD_TEST_MONGODB`, each `scheme://user:password@host:port/database`, make
  `go test ./engine/transport ./engine/sqltext ./engine/sqlgen` try those databases too.
  SQLite needs none. CI has all of them, SQL Server only in the copies of the lake. BigQuery, Snowflake, Athena, Databricks and
  MotherDuck are servers inside the test.
- `./typst.sh DIRECTORY` brings Typst, and `npm run build:charts` in `../frontend` the code of
  the charts. Without them their tests are skipped. `MD_TEST_TYPST=DIRECTORY/typst` and
  `MD_TEST_CHARTS=1` make them fail instead, as in CI.
- `../dev.sh`: the whole product, from the source.
- `./app.sh <command>`: a command of the application, with the settings of `.env`, which it
  makes from `.env.example` the first time.
  `db:seed demo` makes what the browser tests expect, `db:seed monitoring` what the isolated
  ones do, `db:seed showcase` the dashboard to
  show the product with, and `db:seed enterprise` the ones of the images in the
  documentation. Their password is public.
- `docker build -t mad-dash ..`: the image that people install. `docker/compose.small.yml` runs
  it in one container, and `mad-dash:start` is its command.

## Conventions

- Check the installed framework's documentation before using an API. Do not guess from
  Laravel PHP. The `writing-laravel-go-apps` skill finds the right version of it.
- The skills in `.agents/skills/` are the official ones. Where they disagree with the
  rules above, the rules above win.
- Write direct, idiomatic Go. Comments explain a non-obvious why, never what the code does.
