# Notifications

mad-dash pushes data out four ways: **scheduled dashboard digests**, **threshold
alerts on a widget**, **PDF exports**, and the **CSV/XLSX download** on a single
widget. The first two share one concept — a *notification channel*, the destination a
message is delivered to; the last two are client-side and instant.

| | Where you create it | What it sends |
|---|---|---|
| Channels | Settings › Notificações | — (destinations, reused everywhere) |
| Subscriptions | a dashboard → **Assinaturas** | the published dashboard, on a schedule |
| Alerts | a widget → **Alertas** | a message when one number crosses a threshold |
| PDF export | a dashboard → **Exportar PDF** | a multi-page PDF, right now, in your browser |
| CSV / XLSX | a widget → fullscreen → **Exportar** | that widget's table, right now, in your browser |

The **CSV/XLSX widget download is available in Studio and the embed iframe**. The
public expanded reader has no CSV/XLSX actions. Downloads write exactly the block
the viewer is already looking at: whatever rows were loaded, no extra query, and nothing the render
did not already return. It is the same writer the digest attachments use
(`src/shared/export/`), which is why it can live in the Tailwind-free shared bundle.

Delivery for the first two happens on the **queue**, dispatched by the **scheduler** —
both must be running. `mad-dash:check-alerts` and `mad-dash:send-subscriptions` do by
hand what the scheduler does, and `--dry-run` only lists what they would queue. See [self-hosting](self-hosting.md#scheduled-tasks).

## Execution access and upgrades

Saving an alert or subscription binds future runs to the authenticated person who
saved it most recently, including a change to its destinations or enabled state.
The original creator remains attribution only. The API does not accept a client-
selected execution identity. Each run requires that person to remain an active
owner, administrator or editor with current access to the relevant resources.

After applying migration `2026_09_09_090000_bind_notification_execution_principals`,
existing alerts and subscriptions require a new save before they can execute.
This applies to every installation, including those without row security. The
migration preserves configurations and schedules but deliberately does not infer
authorization from the original creator. Open **Alertas** or **Assinaturas**, edit
each configuration, check recipients and channels, and save as the person whose
data access should govern subsequent runs. Saving a disabled configuration leaves
it disabled. The list's access-review notice clears after the new binding is saved.

The notice also appears when the bound person is deleted, deactivated, removed
from the organization or loses their editor role. A missing notice is not a
delivery-health guarantee: unavailable sources, resource permissions and other
execution failures are checked by the job and reported through existing job errors.

Runs recheck configuration and access after rendering and before dispatch. Changes
to destinations, publication, connection settings or resolved row access invalidate
an in-progress run. Dashboard digests use the published widget definitions and
include widgets from tabbed layouts. Attachments reuse those rendered results;
insight drill queries carry the same identity, with another access check before
narration. Permission checks cannot recall a message already handed to a destination.

In the internal row-security mode, alert readings and trigger timestamps are only
returned to the bound person while their current execution scope still matches
the stored reading. Another editor or a changed scope receives no historical value.
See [Studio row security](studio-row-security.md) for the mode's remaining release
requirements; this delivery integration does not enable it.

---

## Channels

A channel is an organization-level destination with a name, a type and an encrypted
configuration. Any member can see the list (subscription and alert forms need the
picker); creating, editing, deleting and test-sending are **admin** actions.

| Type | Configuration | Delivers |
|---|---|---|
| `email` | a recipient list (max `MD_MAIL_MAX_RECIPIENTS`) | the same HTML email a plain subscription sends, plus attachments |
| `slack` | an incoming-webhook URL (`https://hooks.slack.com/services/…`) | a Block Kit message |
| `webhook` | a target URL + a signing secret | a signed JSON POST |

Three rules worth knowing before you configure one:

1. **The configuration is a credential and is never shown back.** An incoming-webhook
   URL is a bearer token: whoever holds it can post to that Slack channel. mad-dash
   stores the whole config encrypted with `APP_KEY` and the API only ever returns a
   redacted summary — the mailbox list for `email`, the *host* (never the path) for
   the other two. If you lose the URL, paste a new one.
2. **A generated webhook secret is displayed exactly once**, in the response that
   created (or rotated) it. Copy it into your receiver there and then. Rotation is an
   explicit action and issues a new value.
3. **Test before you trust.** Every channel has an **Enviar teste** button that
   performs a real delivery — one attempt, no retry — and reports success or the exact
   failure inline. The channel row also keeps its own health: last successful delivery,
   and the last error with its timestamp.

Delivery is retried **only when retrying can help**: a connection reset, an HTTP 429 or
an HTTP 5xx gets `MD_NOTIFY_ATTEMPTS` tries with exponential backoff
(`MD_NOTIFY_BACKOFF_MS`, doubling). Any other 4xx fails immediately — the receiver has
said the request is wrong, and repeating it just triples the load. A failing channel
never affects the others: each delivery is isolated, and one dead Slack webhook cannot
stop a scheduler tick, block the email recipients, or cause a duplicate digest
tomorrow.

Secrets never reach the logs. Stored errors and log lines pass through a redactor that
strips URL paths and opaque tokens, so a log file (the file people paste into issues)
keeps `https://hooks.slack.com/[redacted]`.

---

## Subscriptions

A subscription mails the **published** version of a dashboard on a cadence (daily,
weekly, monthly, at an hour, in an IANA timezone). It can target:

- **email recipients** typed inline — unchanged from before channels existed, and still
  the fastest path; and/or
- **channels** — any mix of email/Slack/webhook.

At least one destination is required (`notification.no_destination` otherwise). The
message body is the same everywhere: one table per widget, capped at
`MD_MAIL_MAX_ROWS` rows and `MD_MAIL_MAX_WIDGETS` widgets. Slack additionally receives
the headline numbers as fields; a webhook receives the full JSON payload below.

### Latest subscription attempt

Open a dashboard's **More actions → Subscriptions**, then **View details** on a
schedule. The list shows the latest attempt and distinguishes transport acceptance
from a complete report. In an active browser tab it refreshes every 30 seconds;
opening the dialog never sends a report.

| Outcome | Meaning |
| --- | --- |
| Attempt started, completion not recorded | A worker recorded the start but has no recorded result. This is not a live worker heartbeat. |
| Sending accepted by destinations | All processed destinations accepted the message and no report/attachment omission was recorded. |
| Partial sending or report | Some destinations failed or were disabled, or the accepted report has unavailable analyses, items beyond its widget cap or attachment warnings. |
| Delivery attempt failed | Preparation/access failed, all attempted destinations failed, inline mail was interrupted, or the completion watermark could not be saved. Details distinguish these reasons. |
| Sending skipped | The dashboard was unavailable/unpublished, no destination remained, or all selected channels were disabled. |

Details include the published version, analysis counts and actual accepted/failed/
skipped destination counts when known. A destination is one inline address or one
channel; an email channel may itself have several recipients. Acceptance does not
confirm inbox delivery or reading. Report counts do not include query values or
widget names. **Review dashboard** helps investigate content issues, and **Review
delivery channels** opens the destination settings. Selected disabled channels stay
visible in the edit form so they can be removed; they are not offered as new choices.

**Last completed attempt** is `last_sent_at` (`lastSentAt` in the API), the watermark
of the schedule. It is written *before* the first message leaves, in the transaction
that also checks that no other worker took the same subscription, so two runs at the
same time never send twice and a server that stops in the middle does not start over.
When **nobody** received the message, the watermark is taken back and the next tick
tries again, for up to two hours after the scheduled time; after that the subscription
waits for its next date. When at least one destination received it, the others are not
tried again: the status says `partial`. Alerts work the same way with their cooldown.

A digest is not sent when none of its analyses could be drawn (reason `report`), when
the dashboard is not published (`unpublished`) or when the person who saved it no
longer has the access it needs (`access`). Those do not advance the watermark either.
Access is checked again before each destination. **Next scheduled time** is a calendar
calculation, not proof that a scheduler or worker is healthy.

A monthly subscription can be on the 29th, 30th or 31st: in a shorter month it goes out
on the last day.

Saving a subscription clears its last delivery status. Run identifiers and
configuration fingerprints prevent an older job or a job with changed destinations
from overwriting a newer attempt or freshly saved configuration. In governed
organizations, status is available only to the saved execution person while their
current access fingerprint still matches the attempt. Revoked/changed access hides
the record. Internal hashes, query text, addresses, secrets and transport responses
never enter the public status. A status-storage failure is logged without exception
text and does not itself interrupt or retry a delivery.

Apply migration `2026_09_09_130000_add_subscription_delivery_status` before running
the updated application and workers. It adds nullable JSON `last_delivery`; old
subscriptions start without a status. Rollback removes that status column while
preserving schedules, destinations, execution binding and the watermark.
The optional `delivery` API field is null or a record such as:

```json
{
  "status": "partial",
  "startedAt": "2026-09-09T12:00:00+00:00",
  "finishedAt": "2026-09-09T12:00:02+00:00",
  "reason": "content",
  "version": 3,
  "renderedWidgets": 8,
  "unavailableWidgets": 1,
  "omittedWidgets": 0,
  "attachmentWarnings": 0,
  "accepted": 1,
  "failed": 0,
  "skipped": 0
}
```

### Insight digests (`mode: "insight"`)

A subscription delivers one of two things, chosen with `mode` on
`POST`/`PATCH /api/v1/dashboards/{ulid}/subscriptions`:

| `mode` | What lands in the inbox |
|---|---|
| `digest` (default) | The tables, exactly as described above. Every existing subscription is this |
| `insight` | The same render, plus an **anomaly report**: what moved, by how much, and which segment caused it |

An insight digest is built in four steps, and only the last one involves a model:

1. **Detect — deterministically, always.** No LLM. Three rules over the named series
   the rendered blocks already expose:
   - **Period over period** — the last reading against its natural predecessor,
     flagged past ±`MD_AI_DIGEST_POP_THRESHOLD` (25%). "Natural" is
     seasonality-aware: on a daily series with two or more full weeks of history the
     predecessor is the **same weekday a week ago**, because comparing Sunday to
     Saturday is how a retail dashboard invents a crisis every Monday.
   - **Robust z-score** — the last reading against the **median and MAD** of its own
     history (median/MAD, not mean/stddev, so one past spike does not widen the band
     until the next one goes unnoticed), flagged past `MD_AI_DIGEST_Z_THRESHOLD`
     (3.5). With enough same-weekday history the band is built from *that* history
     instead, which is what stops "Saturdays are quiet" being reported every Saturday.
   - **Threshold breaches** — not invented here: the widget **alerts you already
     configured** on this dashboard's widgets, evaluated with the same evaluator the
     alert scheduler uses, so the digest and your alerts can never disagree about the
     same number.

   Plus one data-quality check: **cadence gaps**. A dated series that skips periods is
   reported as *missing data*, never as a drop — "there was no data on Tuesday" and
   "sales were zero on Tuesday" are different facts.

   KPI strips, gauges, donuts, funnels and pivots produce no findings: they are a
   snapshot of one instant, so "did it move?" cannot be answered from the block, and
   inventing an ordering over them would produce confident nonsense.

2. **Drill — bounded.** Only for what step 1 flagged. If the flagged widget already
   draws several named series (revenue per region, per plan), the movement is
   attributed across them for free. Otherwise the widget is re-rendered once per
   published filter value — through the *existing* render path, so no new SQL surface
   exists — and each segment reports its own before/after and its **share of the total
   movement**. Capped by `MD_AI_DIGEST_MAX_DRILLS` extra renders (4) and
   `MD_AI_DIGEST_DRILL_BUDGET` seconds (20), shared across the whole digest; a metric
   is drilled at most once. Set `insight: {"drill": false}` on the subscription, or
   `MD_AI_DIGEST_MAX_DRILLS=0`, to switch it off.

3. **Narrate — optional.** The findings and drills are handed to a tool-less agent as
   JSON, which writes a short pt-BR paragraph over them. It has no database access, so
   a hallucinated query is not a failure mode it has.

4. **Deliver** through the channels you already have — email, Slack, webhook — on the
   same cadence and the same `last_sent_at` watermark as a plain digest.

**Every claim carries its numbers.** The findings are printed next to the narrative in
all three transports, so a sentence can be checked against the figures in the same
message. And when the detector finds nothing, the digest says so — *"Nenhuma anomalia
relevante nas séries analisadas."*, in the subject line as well as the body — instead
of filling the silence with a story about normal fluctuation.

> **The AI is an enhancement, never a dependency.** Steps 1–2 never call a provider.
> If your organization has no LLM key configured, the digest still goes out with its
> findings and its drills; only the paragraph is missing, and the email says which of
> the two it is. A provider outage is logged and skipped, never a failed delivery.

**Cost.** Narration spends the **organization's** key (`PUT /api/v1/ai/org-keys/{provider}`,
admin only) — the same key the [embedded assistant](embedding.md#the-embedded-assistant)
uses, and never a user's personal BYOK key, because a queue worker has no user. Usage
lands on the `digest` surface of `ai_usage_counters` so it is visible separately from
what your customers' questions cost. Nothing is spent when the detector finds nothing.

The insight section is written in Brazilian Portuguese (the product's default UI
language), while the surrounding email chrome stays English like every other
server-rendered string.

### Attachments

A subscription may attach `csv`, `xlsx`, or both:

| Format | Shape | Filename |
|---|---|---|
| `csv` | one file **per widget** (a CSV holds one table) | `{dashboard}-{widget}-{YYYY-MM-DD}.csv` |
| `xlsx` | **one workbook**, one sheet per widget | `{dashboard}-{YYYY-MM-DD}.xlsx` |

Both are generated server-side from the same tabulation the digest shows, but at
attachment depth (`MD_MAIL_ATTACHMENT_ROWS`, default 5000 rows — in practice bounded by
the render limit `MD_RENDER_ROWS`) rather than the twenty rows an email body carries. Numeric columns become real numeric cells in the workbook,
so Excel sums and filters them directly. CSV is UTF-8 with a BOM and CRLF endings, so
Excel stops mangling accents.

**Attachments travel by email only.** Slack and webhook deliveries get the data inline —
posting a spreadsheet into a chat message is not a thing incoming webhooks do, and a
webhook receiver would rather have JSON.

If a file exceeds `MD_MAIL_MAX_ATTACHMENT_KB` (or the running total does), it is
**dropped** and the message says so, with a link to the dashboard instead. That is
deliberate: an oversized email is rejected by the receiving MTA, which costs the entire
digest, not just the spreadsheet.

---

## Alerts

An alert watches a numeric series or the age of a date column in a **live** widget render (`metricPath` — a result
column, a chart series or a KPI label), folds it with an aggregation, and fires when
`operator`/`threshold` is crossed. `cooldownMinutes` keeps a persistently true condition
from shouting every tick.

Alerts target recipients and/or channels exactly like subscriptions. A Slack alert
carries the crossed value as a field, the widget name in the header, the **threshold
that fired** in the context line, and a button back to the widget.

### Test a condition before saving

Opening an alert form discovers numeric metrics and date columns from the **saved
live analysis**. A renamed chart series is offered by its rendered name. Numeric
conditions omit date columns; **Time since latest date (hours)** offers date columns
from table analyses. If an existing alert names a removed metric, that name stays
selected with a warning until the author explicitly chooses a replacement.

**Test condition** uses the same renderer and evaluator as scheduled alerts, under
the current editor's access. It shows the calculated value, whether the condition
is met, and the two dated values for a percentage change. An invalid comparison is
reported as unavailable; it is never displayed as a condition that simply did not
fire. Changing a condition hides the earlier outcome, including an in-flight
response for the old condition. A failed request can be retried.

The test uses default parameters and the latest saved widget definition, without
dashboard filters, unsaved editor changes or a published snapshot. It refreshes
the result cache, but an eligible materialized data copy can still be used; the
interface displays its update time when present and warns about truncated results.
The evaluated time is the time of this check, not proof of fresh source ingestion.
No notification is sent, no alert is created or updated, and no cooldown or last
reading is changed. Normal render auditing/caching still applies. This is a
condition check, not a test of the configured delivery destination or scheduler.
Saving remains independent, so a temporarily unavailable source does not prevent
maintaining an alert. A successful check does not guarantee future data/access.

`POST /api/v1/widgets/{widget}/alerts/preview` is authenticated, tenant-scoped,
editor-only, requires edit access to the widget and uses the render rate limit.
An empty object discovers metrics. Supplying a condition requires all four fields:

```json
{"metricPath":"Sales revenue","aggregation":"percent_change","operator":"lt","threshold":-10}
```

The response `data` includes numeric `metrics`, table `dateMetrics`, `status` (`metrics`, `ready` or
`unavailable`), `evaluatedAt`, `generatedAt`, `materializedAt` and `truncated`.
A ready condition includes `value`, `conditionMet` and, for percentage change,
`comparison: {from, to, previous, current}`. Date age adds
`freshness: {latestAt, evaluatedAt, unit: "hours"}`. An unavailable condition includes
a `reason`: `metric_unavailable`, `percent_change_unavailable`, `numeric_unavailable`,
`data_age_unavailable`, `data_age_future` or `data_age_truncated`. Access, query and validation errors retain their ordinary
HTTP error responses. Client-supplied parameters, result blocks, identities and
recipients cannot change the evaluation scope and are not consumed by this route.

### Alert when records stop arriving or updating

In a **table analysis**, include the column that records when a row arrived or
last changed. Open **Alerts**, choose **Time since latest date (hours)** under
Aggregation and select that date column. Presets offer **More than 24 hours**,
**48 hours** or **168 hours**; the operator and nonnegative threshold remain
editable. **Test condition** shows the actual latest date, elapsed hours and
whether the rule would fire. Add recipients or channels and save to schedule it.

```json
{"metricPath":"updated_at","aggregation":"age_hours","operator":"gt","threshold":24}
```

The reading is `(evaluation time - maximum selected date) / 3600`, in hours.
It is independent of row order and numeric measures. A 30-hour-old latest record
crosses `> 24`; exactly 24 hours does not. The selected column is essential: an
order creation date monitors new orders, while an update date monitors changes.
An old order date does not prove a failed import. The rule measures the saved
analysis's result, including its default filters and the execution person's row
permissions; it does not infer whole-database ingestion health, holidays or
expected opening hours. Chart buckets and monthly labels are not source dates.

Accepted values are full `YYYY-MM-DD` dates and `YYYY-MM-DD[T or space]HH:mm:ss`
timestamps, with optional fractional seconds (up to six digits) and `Z` or an
explicit offset such as `-03:00`. Unzoned timestamps use UTC and date-only values
start at midnight UTC. Null and empty-string values are ignored. An empty result,
a missing column, invalid dates or a latest date in the future produce an
unavailable evaluation, never zero hours or a notification. Numeric epochs and
ambiguous local date formats are not inferred. Fix or normalize those values in
the analysis before configuring the alert.

Both row truncation and cell truncation refuse evaluation because the latest
instant may be missing or incomplete. Return the maximum date across the intended
records in the analysis when the underlying result exceeds the render limit.
A manually limited or filtered analysis watches only that selection, as configured.
Preview and scheduled checks refresh the result cache. Materialized models can
still return an eligible stored copy; the preview shows its copy timestamp. This
mode does not trigger an import or a materialization refresh.

Scheduled evaluation uses the same date parser and calculation as preview,
rechecks execution access, and preserves the existing cooldown. Email/Slack
condition text includes hours and the latest observed timestamp; webhook
`condition.freshness` carries `latestAt`, `evaluatedAt` and `unit`. Invalid or
unavailable scheduled checks fail without sending or replacing the previous
reading/trigger timestamp; their errors are recorded by the existing job failure
path. The alert list shows the latest evaluation status and an actionable reason.

This uses the existing widened aggregation column from migration
`2026_09_09_110000_expand_alert_aggregation`; no additional migration is required.

### Understand the latest alert attempt

The alert list now displays the time and outcome of the latest scheduled attempt.
Open **View details** for a cause and a next step. A condition preview does not
modify this record. While the dialog is open in an active tab, its list refreshes
every 30 seconds; this polling reads status and does not evaluate or send alerts.

| Outcome | Meaning |
| --- | --- |
| Check started; no completion recorded | An attempt started but has no recorded result. This is not proof that a worker is still running; inspect the scheduler/worker if it persists. |
| Condition not met | The query and calculation completed without crossing the threshold. |
| Sending accepted | All configured targets in that attempt accepted the message through their sending service. |
| Partially sent | Some targets accepted it; other targets failed or were disabled. |
| Check or sending failed | Access/query checks failed, channels failed, or inline email delivery was interrupted. The details distinguish these cases. |
| Condition could not be evaluated | The selected metric, comparison or date-age input could not produce a valid reading. |
| Nothing sent | No usable destination was present, or all channels were disabled. |

Counts refer to one target per inline email address and one per notification
channel, regardless of how many recipients an email channel contains. Acceptance
is not an inbox-delivery or read receipt. An interrupted inline-email send has
unknown partial acceptance, so it does **not** invent per-target success counts.
It retains the existing job retry behavior, which may repeat a message accepted
before the interruption. Channel fan-out records the dispatcher's real accepted,
failed and skipped results. A matching condition still uses the existing cooldown,
including when all configured channels fail; **last triggered** is not proof of
successful delivery.

Saving an alert clears its prior evaluation. A run identifier prevents a late
attempt from overwriting a newer attempt or a freshly saved configuration. A
configuration fingerprint also rejects completion stamps after destination or
rule changes during execution. Queued checks for the same alert use a shared
cache lock with a 360-second expiry (job timeout plus one minute); configure a
shared lock-capable cache across workers. This serializes overlapping attempts
and does not promise exactly-once transport delivery.

Only the latest attempt is retained. If recording status fails, the failure is
logged without query bindings and does not itself retry or interrupt a delivery.
A terminated worker may leave an unfinished attempt. The current implementation
is not a historical delivery log or scheduler heartbeat; those operational
improvements remain separate work. Dashboard subscriptions have their own
[latest-attempt status](#latest-subscription-attempt).

The optional response field `evaluation` is either null or:

```json
{
  "status": "partial",
  "startedAt": "2026-09-09T12:00:00+00:00",
  "finishedAt": "2026-09-09T12:00:02+00:00",
  "accepted": 1,
  "failed": 1,
  "skipped": 0
}
```

`reason`, when present, is a fixed code: `query`, `access`, `transport`,
`metric_unavailable`, `numeric_unavailable`, `percent_change_unavailable`,
`data_age_unavailable`, `data_age_future` or `data_age_truncated`. No SQL,
parameters, exception text, webhook response body, address list, run identifier or
scope/configuration fingerprint is exposed in this object. Governed organizations
only expose it to the bound execution person when its current scope still matches;
otherwise it is null, as with protected stored readings. Clients cannot submit or
replace this status through the alert CRUD API.

Apply migration `2026_09_09_120000_add_alert_evaluation_status` before running the
updated application and queue workers. Existing rules start with no evaluation;
rollback removes this operational record and preserves alert configuration.

The browser regression uses `tests/Browser/check-alert.php`, a CLI-only helper
restricted to its exact demo widget fixture, with mail and HTTP faked. It executes
the real queued job and reads status through the normal HTTP API. Run the browser
suite against an isolated test installation. For a custom local backend, set
`PLAYWRIGHT_WORKER_ENV` to a JSON object of environment overrides matching that
server; `PLAYWRIGHT_PHP` may specify the PHP binary. CI uses its disposable
checkout's backend `.env`. The helper is not a production endpoint or run-now API.

### Percentage-change alerts

Choose **Percentage change** in Aggregation. The drop/rise presets set a starting
condition that remains editable: **Drop greater than 10%** means `< -10`; **Rise
greater than 10%** means `> 10`. `<= -10` includes a drop of exactly 10%.
Thresholds and last readings use percentage units in the interface and delivery.

The evaluator compares the final two consecutive daily or monthly buckets in the
returned result: `(current - previous) / abs(previous) * 100`. For example, revenue
of 100 in July and 75 in August produces -25%. It preserves the compared dates and
values in the alert condition and webhook `condition.comparison`; insight findings
use the same evaluator and retain that evidence too.

Supported inputs are line/area/bars, bar (`value`), trend (`value`, using `xLabels`)
and tables (the numeric column key, with exactly one dated column). Labels must
be valid `YYYY-MM-DD` or `YYYY-MM`, have one precision and be strictly ascending.
The final two dates must be consecutive at that precision. Missing/invalid numbers in the returned block,
ambiguous date axes, duplicate dates, missing final periods and a zero baseline
prevent evaluation rather than inventing a percentage. The change must fit the
existing stored numeric reading. Snapshot KPIs, pivots and categorical rankings
are not time comparisons. Numeric strings from database drivers are accepted. The
comparison uses the rendered result, not raw source records: a conversion of null
to zero in the query or rendering pipeline is already part of those values.

These are the **last two returned buckets**, which may be incomplete periods.
Configure the analysis to exclude unfinished periods when comparing complete days
or months. The mode does not automatically compare the same weekday last week,
apply seasonal adjustment, or wait until a period closes. Cooldown retains its
existing behavior: a condition that remains true can notify again after the
configured interval; there is no once-per-bucket delivery guarantee.

Changing a metric, aggregation, operator or threshold clears its old reading and
trigger time, so a percentage cannot be relabeled as revenue and a new condition
does not inherit an old condition's cooldown. Destinations, execution identity and
access checks retain the behavior above. An invalid comparison uses
`alert.metric_unavailable` with `reason: percent_change_unavailable` in job errors.

Upgrade with migration `2026_09_09_110000_expand_alert_aggregation` before using this
mode. It widens the existing column to 20 characters and preserves old settings.
Rollback refuses to narrow the column while any percentage-change or date-age configurations
remain, including soft-deleted rows; convert or remove them through the appropriate
administrative process before rolling back. It never silently changes their meaning.

---

## Webhook payload

`POST` to the channel's target URL, `Content-Type: application/json`.

### Headers

| Header | Example | Meaning |
|---|---|---|
| `X-MadDash-Event` | `alert.triggered` | the routing key, also in the body |
| `X-MadDash-Delivery` | `01j…` | unique per delivery, **stable across retries** — use it to deduplicate |
| `X-MadDash-Timestamp` | `1776000000` | unix seconds, mirrors `sentAt` in the body |
| `X-MadDash-Signature` | `sha256=<hex>` | HMAC-SHA256 of the raw body (absent when the channel has no secret) |
| `User-Agent` | `mad-dash-webhook/1` | — |

### Body

```jsonc
{
  "version": 1,
  "event": "alert.triggered",          // subscription.delivered | insight.delivered | alert.triggered | channel.test
  "deliveryId": "01j8x…",
  "timestamp": "2026-08-17T09:00:00+00:00",
  "sentAt": 1776000000,                 // unix seconds — the value the header mirrors
  "channel": { "ulid": "01j…", "name": "Ops" },
  "data": {
    "title": "Receita por país",        // dashboard or widget name
    "url": "https://studio.example.com/widgets/01j…",
    "generatedAt": "2026-08-17T09:00:00+00:00",
    "metrics": [
      { "label": "revenue", "value": 1234.5, "display": "1,234.50", "aggregate": "sum" }
    ],
    "condition": {                      // alerts only; null otherwise
      "metric": "revenue",
      "operator": "gt",                 // gt | gte | lt | lte | eq
      "threshold": 1000,
      "value": 1234.5,
      "display": "1,234.5",             // in the language of the organization, as every text here
      "aggregation": "max",             // first | max | min | sum | percent_change | age_hours
      "text": "1,234.5 > 1,000"
    },
    "tables": [
      {
        "name": "Receita por país",
        "headers": ["País", "Receita"],
        "rows": [["BR", 1234.5]],       // null where there is nothing
        "total": 12,                    // rows BEFORE the cap
        "truncated": true,
        "error": null                   // set when that widget failed to render
      }
    ],
    "insights": {                       // insight.delivered only; null otherwise
      "summary": "2 mudanças encontradas.",
      "narrative": "A receita caiu 31%…", // "" when no LLM key is configured
      "aiUsed": true,
      "seriesInspected": 4,
      "findings": [
        {
          "widget": "Receita diária",
          "metric": "receita",
          "kind": "pop",                // pop | zscore | seasonal | threshold | gap
          "direction": "down",          // up | down | flat
          "at": "2026-07-21",
          "value": 205,
          "baseline": 300,
          "comparedTo": "2026-07-14",   // the label (or weekday) it was measured against
          "delta": -95,
          "deltaPct": -31.67,
          "severity": 0.3167            // ranking only — thresholds outrank inferences
        }
      ],
      "drills": [
        {
          "widget": "Receita diária",
          "metric": "receita",
          "dimension": "Região",
          "leader": "sul",
          "segments": [
            { "label": "sul", "current": 5, "baseline": 100, "delta": -95, "deltaPct": -95, "share": 100 }
          ]
        }
      ]
    },
    // …plus the objects this event is about:
    "dashboard":    { "ulid": "01j…", "name": "Vendas" },   // subscription events
    "subscription": { "ulid": "01j…" },                     // subscription events
    "widget":       { "ulid": "01j…", "name": "Receita" },  // alert events
    "alert":        { "ulid": "01j…" },                     // alert events
    "organization": { "ulid": "01j…", "name": "Acme" }
  }
}
```

Contract guarantees: `event` never changes meaning (new event types are new strings),
every object is addressed by ULID so you can call back, a number in a cell is a JSON
number (or a string when it is an integer over 2^53, which many parsers round), and **no SQL, credentials or connection details ever appear
in a payload** — blocks are already-rendered results.

### Verifying the signature

Verify **before parsing**, over the **raw** request body — a re-serialized body differs
in key order and escaping and will not match.

```php
// PHP
$raw       = file_get_contents('php://input');
$signature = $_SERVER['HTTP_X_MADDASH_SIGNATURE'] ?? '';
$expected  = 'sha256='.hash_hmac('sha256', $raw, $secret);

if (! hash_equals($expected, $signature)) {
    http_response_code(401);
    exit;
}

// Replay protection: read the timestamp from the SIGNED body, not the header.
$body = json_decode($raw, true);
if (abs(time() - (int) $body['sentAt']) > 300) {
    http_response_code(401);
    exit;
}
```

```js
// Node (express, with express.raw({ type: 'application/json' }))
import { createHmac, timingSafeEqual } from 'node:crypto';

const expected = 'sha256=' + createHmac('sha256', secret).update(req.body).digest('hex');
const given = req.get('X-MadDash-Signature') ?? '';
const ok =
  given.length === expected.length &&
  timingSafeEqual(Buffer.from(given), Buffer.from(expected));
if (!ok) return res.sendStatus(401);

const body = JSON.parse(req.body.toString('utf8'));
if (Math.abs(Date.now() / 1000 - body.sentAt) > 300) return res.sendStatus(401);
```

Two details that are easy to get wrong and matter:

- **Compare in constant time** (`hash_equals` / `timingSafeEqual`). A `===` on the hex
  string leaks the comparison position through timing.
- **Take the freshness timestamp from the signed body, not from the header.** The header
  is a convenience mirror and is *not* covered by the signature, so a replayer can
  rewrite it. `sentAt` inside the body cannot be changed without breaking the HMAC.

Respond `2xx` as soon as you have accepted the delivery. Anything else is treated as a
failure: `429` and `5xx` are retried with backoff, other `4xx` are not. A redirect is not
followed: save the final address.

---

## PDF export

**Exportar PDF** on a dashboard (studio and public `/p/{token}` pages) builds a
multi-page PDF in the browser — nothing is sent to the server, and no headless browser
is needed on the host.

What is in it:

- a cover header with the dashboard name, the generation timestamp in **your** timezone,
  and the **active filter values**, so a PDF that circulates by email still says what it
  was filtered to;
- one section per tab, each starting on a new page;
- charts rasterized from what is on screen;
- tables as **real vector text** — so the PDF is searchable and selectable, not a stack
  of screenshots.

Two honest limits. Only the tab you are looking at has mounted charts, so widgets on
other tabs export as their (searchable) table rather than as a picture — the same rule
the XLSX export already follows: whatever is loaded, no extra queries. And text cards
are not drawn; the PDF carries widgets.

The export runs with a progress indicator and can be cancelled. If one chart cannot be
rasterized it is skipped with a placeholder rather than failing the whole document. The
PDF machinery is lazy-loaded: the code is downloaded the first time someone exports, and
never ships in the embed bundle.

Scheduled PDF delivery by email is **not** implemented: rendering a dashboard
server-side would require a headless browser on every self-hosted install, which is a
dependency this project deliberately does not take. Subscriptions attach CSV/XLSX
instead.

---

## Error codes

| Code | When |
|---|---|
| `notification.channel_invalid` | the channel config cannot work for its type; `details.field` names the offending key |
| `notification.no_destination` | a subscription/alert with neither recipients nor channels |
| `subscription.schedule_invalid` | incomplete cadence (weekly without a weekday, bad timezone…) |
| `alert.metric_unavailable` | the render exposes no numeric metric under `metricPath`; `details.available` lists the ones it does |

Full catalog: [api-errors.md](api-errors.md).
