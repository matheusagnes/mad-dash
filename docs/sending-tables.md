# Tables in a spreadsheet or in BigQuery

All the rows of a table can be kept in a Google spreadsheet or in a table of BigQuery. At the hour that
somebody chooses, the rows of that moment take the place of the ones from before. Looker Studio, and
whatever else reads one of the two, reads them there.

Only a card that is a table can be sent. Open it on the dashboard and choose *Send to a spreadsheet* in
the menu, or use the button with the same name in the editor of the analysis.

## Google Sheets

The person signs in at Google, which needs the [app of the installation](connected-accounts.md#connect-one)
there, with the Google Sheets API turned on. The permission asked for is `drive.file`: it only reaches
the files that the app makes. That is why the first time makes a spreadsheet, in the Google Drive of
whoever connected, and none that already exists can be chosen.

- The rows are in the sheet that was first named `mad-dash`. It may be renamed or moved: it is found by its number.
- The new rows are written in a hidden sheet, and change places with the old ones in one step. Whoever
  reads the spreadsheet never sees half of them, and when something fails the rows from before are still there.
- Other sheets, and what is to the right of the rows, stay as they are. Formulas and charts may be there.
- Text stays text: a cell that begins with `=` does not become a formula.
- There is room for 4 million cells. A cell keeps 50,000 letters.
- When somebody deletes the spreadsheet, nothing else is sent until the option to make another one is chosen.

## BigQuery

1. In Google Cloud, create a dataset for the tables.
2. Create a service account. Give it *BigQuery Data Editor* on the dataset and *BigQuery Job User* on the project.
3. Create a key of the account in JSON, and paste the file in the studio with the name of the dataset.

The table is made the first time and carries the label `mad_dash`. **A table without the label of what is
being sent is never written over**: it answers `table_taken`, and another name has to be chosen. Rows go in
a load job, which replaces all of the table at once and is free in BigQuery; what is stored there is not.
BigQuery takes 1,500 of them a day for each table.

Columns are `STRING`, `INT64`, `FLOAT64`, `DATE` and `DATETIME`, by the values in them. A column that has
none today keeps the type of the last time. A time is written as the card shows it, without a time zone.

## What is sent, and with whose access

- The rows are read with the access of who saved it last, as in [alerts and subscriptions](notifications.md#execution-access).
  When they lose it, or can no longer [download files](access-groups.md), nothing is sent.
- That person needs the connection too: one that they made, or any for an administrator. Other editors see
  that the table is sent and may pause it or delete it, and are not told through which account.
- Whoever opens the spreadsheet or the dataset sees every row that was sent. The [rules about rows](studio-row-security.md)
  of who reads there are not applied, because mad-dash does not know who they are.
- All of the rows go, or none: a table with more than `MD_EXPORT_MAX_ROWS` rows, or `MD_EXPORT_MAX_MB`, is not sent.
- Filters of the dashboard are not applied, only the ones of the card.
- Deleting it here leaves what is at the service as it is.
- Creating one, changing it, pausing it and deleting it are in the [audit trail](audit.md), with who did it.

Something that may pass, as a service that is out, is tried again every 15 minutes for a while. How the last
time went is in the same window, and in the [operation center](operation-center.md).

This is only in the studio. Who opens an embedded dashboard or a public link has no account to send with. The
assistant and the MCP server do not have it either: it takes data out of the organization at every hour from
then on, so a person decides it on the screen. An API key reads the list and changes nothing.

## API

| Method | Path | Who |
|---|---|---|
| `GET` | `/api/v1/widgets/{widget}/outlets` | editors |
| `POST` | `/api/v1/widgets/{widget}/outlets` | editors, in person |
| `PATCH` | `/api/v1/widgets/{widget}/outlets/{outlet}` | the same |
| `POST` | `/api/v1/widgets/{widget}/outlets/{outlet}/send` | the same. It answers 202, and sends in the queue |
| `DELETE` | `/api/v1/widgets/{widget}/outlets/{outlet}` | the same |

`connection`, `name` and `scheduleKind` are required, `hour` too unless it is `hourly`, and `table` for
BigQuery. The other fields of the schedule are the ones of a subscription. `startOver: true` makes another
spreadsheet the next time.

`delivery.reason` says why the last time failed:

| Reason | What happened |
|---|---|
| `access` | who saved it can no longer have it sent |
| `query` | the card could not be read |
| `too_many` | there are more rows than the limit |
| `cells` | they do not fit in a spreadsheet |
| `spreadsheet` | the spreadsheet was deleted, or the access to it was taken away |
| `dataset` | the dataset does not exist, or the service account does not reach it |
| `table_taken` | there is a table with the name that did not come from here |
| `unauthorized`, `forbidden`, `limited`, `unavailable`, `rejected`, `missing`, `unexpected`, `too_large` | the ones of a [connected account](api-errors.md) |
