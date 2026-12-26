# Notifications

mad-dash pushes data out four ways: **scheduled dashboard digests**, **threshold
alerts on a widget**, **PDF exports**, and the **CSV/XLSX download** on a single
widget. The first two share one concept — a *notification channel*, the destination a
message is delivered to; the last two are for who is looking at the dashboard.

| | Where you create it | What it sends |
|---|---|---|
| Channels | Settings › Delivery channels | — (destinations, reused everywhere) |
| Subscriptions | a dashboard → **Assinaturas** | the published dashboard, on a schedule |
| Alerts | a widget → **Alertas** | a message when one number crosses a threshold |
| PDF export | a dashboard → **Exportar PDF** | the whole dashboard on pages, made by the server |
| Excel export | a dashboard → **Exportar Excel** | the whole dashboard in one workbook, made by the server: the filters in the first sheet, and one sheet for each card. Each table is in the order that the person gave to it on the screen |
| CSV / XLSX | a widget → fullscreen → **Exportar** | that widget's table, right now, in your browser |
| Every row of a table | a widget → fullscreen → **Exportar todas as linhas** | a file that the queue makes, see [reading a table](analysis-editor.md#all-the-rows-in-a-file) |

The **CSV/XLSX widget download is available in Studio and the embed iframe**. The
public expanded reader has no CSV/XLSX actions. Downloads write the block
that the viewer is already looking at, and nothing that they could not see. In an embed, a
table of many pages asks for its other rows, up to `MD_RENDER_ROWS`. It is the same writer
the digest attachments use (`src/shared/export/`), which is why it can live in the
Tailwind-free shared bundle.

Delivery for the first two happens on the **queue**, dispatched by the **scheduler** —
both must be running. `mad-dash:check-alerts` and `mad-dash:send-subscriptions` do by
hand what the scheduler does, and `--dry-run` only lists what they would queue. See [self-hosting](self-hosting.md#scheduled-tasks).

## Execution access

Saving an alert or subscription binds future runs to the authenticated person who
saved it most recently, including a change to its destinations or enabled state.
The original creator remains attribution only. The API does not accept a client-
selected execution identity. Each run requires that person to remain an active
owner, administrator or editor with current access to the relevant resources.

The list shows a notice when that person is deleted, deactivated, removed from the
organization or loses their editor role: somebody who may edit it has to check it and save
it again. A missing notice is not a
delivery-health guarantee: unavailable sources, resource permissions and other
execution failures are checked by the job and reported through existing job errors.

Runs recheck configuration and access after rendering and before dispatch. Changes
to destinations, publication, connection settings or resolved row access invalidate
an in-progress run. When a delivery stops because the access is gone, or because the
dashboard lost a filter that the subscription uses, the person who saved it is told by email,
once; when they are not in the organization any more, its owners are. The delivery goes on by
itself when the access is back. Dashboard digests use the published widget definitions and
include widgets from tabbed layouts. Attachments reuse those rendered results;
insight drill queries carry the same identity, with another access check before
narration. Permission checks cannot recall a message already handed to a destination.

Where [each customer has its own database](customers.md#one-database-for-each-customer), `customerUlid` says
whose numbers an alert or a subscription uses. Without it they are the ones of the base connection.

While the [data access rules](studio-row-security.md) are on, the readings of an alert and
when it fired are only shown to whoever it runs as, while what they may read is still what
it was. Nobody else receives an old value.

---

## Channels

A channel is an organization-level destination with a name, a type and an encrypted
configuration. Any member can see the list (subscription and alert forms need the
picker); creating, editing, deleting and test-sending are for **administrators** and for who has
their part of [deliveries](access-groups.md#parts-of-the-administration).

| Type | Configuration | Delivers |
|---|---|---|
| `email` | a recipient list (max `MD_MAIL_MAX_RECIPIENTS`) | the same HTML email a plain subscription sends, plus attachments |
| `slack` | an incoming-webhook URL (`https://hooks.slack.com/services/…`) | a Block Kit message |
| `slack_app` | the token of the bot of an app (`xoxb-…`) and a channel | the same message, the charts and the attachments |
| `telegram` | the token of a bot and the chat where it writes | a formatted message, the charts and the attachments |
| `discord` | the URL of a webhook of the channel (`https://discord.com/api/webhooks/…`) | the same |
| `whatsapp` | the IDs of a number and of its account, a token, the secret of the app, an approved template and who agreed | the template, with its variables filled in |
| `webhook` | a target URL + a signing secret | a signed JSON POST |

Three rules worth knowing before you configure one:

1. **The configuration is a credential and is never shown back.** An incoming-webhook
   URL is a bearer token: whoever holds it can post to that Slack channel. mad-dash
   stores the whole config encrypted with `APP_KEY` and the API only ever returns a
   redacted summary — the mailbox list for `email`, the chat (never the token) for
   `telegram`, the name of the template for `whatsapp`, the *host* (never the path) for the others. If you lose the URL, paste a new one.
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

### Slack: webhook or app

An incoming webhook is one URL to paste, and takes no files: a chart is a picture that Slack brings
[from this server](#charts-in-the-message). An app uploads the charts and the attachments itself, so
the installation may be inside of a company and nothing is at a public address.

1. At `api.slack.com/apps`, create an app, and under **OAuth & Permissions** give the bot the scopes
   `chat:write` and `files:write`.
2. Install it in the workspace and copy the **Bot User OAuth Token**.
3. In the channel, write `/invite @app`. Then create the channel here with the token and the `#name`
   or the ID.

The charts go right after the text, and the attachments in its thread. What Slack answers when it
refuses is shown by its name, such as `not_in_channel`. The server has to reach `slack.com` and
`files.slack.com`.

### Telegram

1. On Telegram, write `/newbot` to `@BotFather`, and copy the token that it gives.
2. Put the bot in the group, or make it an administrator of the channel.
3. Create the channel with the token and the chat: its number, which in groups begins with `-`,
   or the `@name` of a public channel. **Send a test** shows at once whether they are right.

The text goes first, then the charts as an album and then the attachments as files, up to ten in
each. A message has room for 4096 letters: what does not fit is left out from the end, and the link
to the dashboard stays. If a picture or a file is refused after the text arrived, the delivery
counts as partial, says why, and the text is not sent again. When Telegram asks for a pause, the
next try waits for it, unless it is too long for a delivery.

The server has to reach `api.telegram.org`. Nothing that people write in the chat is read.

### Discord

On Discord, open **Edit Channel → Integrations → Webhooks**, create one and paste its URL. The text,
the charts and the attachments go as in Telegram. A message never calls anybody: `@everyone` in a
name or in a summary is only text. The server has to reach `discord.com`.


### On the phone

Whoever receives a message by email also sees it in the [devices](accounts.md#the-app-and-its-notices)
where they asked for notices. There is no list to keep: the address has to be in the recipients of the
alert or of the subscription, or in an enabled `email` channel of it, and to belong to an active member
of the organization. A notice has the name, the number and the limit of an alert, or the first three
numbers of a digest, and opens the page in the studio, which asks for access like always.

A lock screen shows the notice to whoever looks at it. A notice that fails is not tried again and does
not count in the health of the delivery: the email is the one that counts. The device shows the failure
in the account of the person, and one that does not want notices any more is removed.

### WhatsApp

Messages leave through the official API (Cloud API, `v27.0`), from a number of your own WhatsApp Business
account. **Meta charges that account for each message**; mad-dash charges nothing and sends at most
`MD_WHATSAPP_DAILY` (200) in a day for each organization.

1. At Meta, make a business app with the WhatsApp product, and a number for it. Under **WhatsApp ›
   API Setup** are the ID of the number and the ID of the account.
2. Make a system user with a token that has `whatsapp_business_messaging` and
   `whatsapp_business_management`. The secret of the app is under **App settings › Basic**.
3. In WhatsApp Manager, make a message template in the category *utility* and wait for the approval. Its body
   or its footer **has to tell people how to stop**, as “Reply STOP to get no more”. It may have variables,
   and no picture, file or button with a variable.
4. Create the channel. **Get templates** reads the ones of the account, and each variable gets one of these:
   the name of the dashboard, the main numbers (or the condition of the alert, or the text that opens the
   message), the date, the organization or the link.
5. The channel then shows a callback URL and a verify token. Paste both under **WhatsApp › Configuration ›
   Webhook**, and subscribe to the fields `messages` and `user_preferences`.
6. **Send a test**, which goes to the first person of the list. Until WhatsApp tells this server something,
   signed with the secret of the app, no report and no alert leaves: nobody could ask to stop.

**Who gets it.** Only the people of the list, each one with a sentence that says how they agreed. The date
and who wrote it are kept with it. The numbers are encrypted, and only who looks after the channels sees them.

**Stopping.** Whoever writes SAIR, STOP, BAJA or another of the usual words, or stops the messages in
WhatsApp itself, gets nothing more at once, from any channel of the organization. Taking the number out and
putting it back changes nothing: only that person can come back, by writing VOLTAR, START or VOLVER. For
this, a digest of the number stays after the person leaves the list. A channel in the trash still hears.

An app has one callback URL for each account. Several channels of the same number hear through the one that
was pasted, so change it before you erase that channel for good.

A message that WhatsApp took and could not deliver shows on the channel, with the number of the error. A
request that got no answer is not made again, because the message may have arrived and each one is paid.
How each message went is forgotten with the events of webhooks, after `MD_WEBHOOK_RETENTION_DAYS`.

---

## Emails of the organization

**Settings → Email** is for administrators. It is about the reports, the alerts and the
warnings. The emails about accounts, such as the ones to choose another password, always leave by
the server of the installation, so a mistake here locks nobody out.

- **Name of the sender** and **address for answers**.
- **How each one receives**: one email each (the default, and nobody knows of the others), everybody
  in copy (Cc), or everybody in hidden copy (Bcc), which is one email addressed to the sender.
- **Approved domains**: with any, an email only goes to members and to addresses of those domains.
  Saving another address is refused with `domain_not_approved`, and one that was saved before stops
  receiving: the delivery says which ones.
- **Server of its own**: SMTP with TLS from the start (`tls`), with STARTTLS, which is then required
  (`starttls`), or open (`none`), for a relay that asks for no password. The password is encrypted
  and never shown again. It is typed again when the address, the port, the protection or the user
  changes, so that nobody sends it to a server of theirs. An address of the private network is
  refused, as in every connection (`MD_BLOCK_PRIVATE_NETWORKS`).

**Send a test** uses what is in the form, before it is saved, and sends one email to who asks.

| Endpoint | What it does |
|---|---|
| `GET /api/v1/organizations/current/mail` | the settings, without the password |
| `PUT /api/v1/organizations/current/mail` | replaces them: `senderName`, `replyTo`, `style` (`separate`, `cc`, `bcc`), `domains` and `server`, or `null` for the one of the installation |
| `POST /api/v1/organizations/current/mail/test` | the same body, sent to who asks |

## Subscriptions

A subscription sends the **published** version of a dashboard on a cadence: every hour, or
daily, weekly or monthly at an hour, in an IANA timezone. `hour` is only needed when it is not
`hourly`. It can target:

- **email recipients** typed inline — unchanged from before channels existed, and still
  the fastest path; and/or
- **channels** — any mix of email/Slack/Telegram/Discord/webhook.

At least one destination is required (`notification.no_destination` otherwise). The
message has one part per widget, up to `MD_MAIL_MAX_WIDGETS`: the [picture of a
chart](#charts-in-the-message), or a table of up to `MD_MAIL_MAX_ROWS` rows for what is not one.
Slack additionally receives the headline numbers as fields; a webhook receives the full JSON
payload below.

These belong to one subscription, and are fields of
`POST`/`PATCH /api/v1/dashboards/{ulid}/subscriptions` too:

| Field | What it does |
|---|---|
| `filters` | Values of filters of the dashboard, by their keys, in place of its own: one subscription for each branch. `""` is for all of them. A period such as `last-30-days` is counted from the day of each delivery |
| `onlyWithRows` | Nothing is sent while no card has rows (reason `empty`). A card with one number always has a row, even when it is zero |
| `charts` | Charts go as pictures. It starts on |
| `subject` | Of the email, in place of the name of the dashboard |
| `replyTo` | Where the answers to the email go |

A filter only narrows what the person who saved the subscription may see: rows that their
access hides stay hidden, whatever the value. When the published dashboard does not have one of
the filters any more, nothing is sent (reason `filters`), because without it more rows than
intended would leave. The filters in effect are written in the email and on Slack, and a webhook
gets the ones of the subscription in `filters`.

**Send now**, in the list, sends one with the same data, format and access as the schedule would,
even while it is paused (`POST /api/v1/dashboards/{ulid}/subscriptions/{ulid}/send`, for who may
edit it, answers `202`). How it went is in the list like any other, and the next one of the
schedule still goes out.

### Groups of people

A subscription or an alert can go to [groups](access-groups.md), next to addresses and channels: whoever
is in the group **when it is sent** gets it by email. Nobody has to save it again when somebody comes in
or goes out. A person who is in two groups, or whose address was typed too, gets one message. Somebody
who may not download gets it without the files.

`GET /api/v1/recipient-groups` lists the groups, for who may edit. The ones of a
[customer](customers.md) are not in it. What is sent is still drawn with the access of the person who
saved it, so choose a group as you would choose the addresses of its people.

### The text of the summary

`summary` is a text of up to 1,500 characters that opens the message, the same in every channel. A name
between double braces becomes the number of that moment:

```text
Sales of {{date}}: {{Revenue}}, with {{Orders · Open}} orders still open.
```

The names are the ones of the cards, with the metric after a dot when there is more than one, and
`{{dashboard}}`, `{{date}}` and `{{filters}}`. In an alert they are `{{card}}`, `{{date}}`, `{{value}}`
and `{{condition}}`, and the numbers of the card. **See how it looks** in the form, or
`POST /api/v1/dashboards/{ulid}/subscriptions/summary`, writes it with the numbers of now and gives all
the names, as `tokens`. The preview of an alert does the same with its own `summary`.

The numbers are the ones that the person who saved it sees. A name that nothing has, because a card was
taken out or is hidden, becomes `—`, and the delivery is marked as incomplete. What is written is always
text: nothing in it becomes HTML or a mention.

### Charts in the message

The same code that draws a chart on the screen draws it here, on white and with the colors of the
organization. In an email the picture is inside of the message, so nothing is loaded from
elsewhere. An incoming webhook of Slack takes no files, so Slack brings each picture from this
server: `APP_URL` has to be reachable from the internet. The address,
`/api/public/v1/pictures/{token}`, cannot be guessed, asks for no account, and stops working
after a day, or after `MD_PICTURE_HOURS`: Slack brings it at once and keeps its own copy. Turn `charts` off when no
picture may be at such an address. When Slack refuses the message because it could not read one,
it is sent again without them.

What is not a chart, such as a table or a number, stays as text. So does a chart that cannot be
drawn, everything after the first 4 MB of pictures of a message, and every chart of an
installation without [Typst](configuration.md) or the compiled frontend. A webhook gets
no pictures.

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
| Sending skipped | The dashboard was unavailable/unpublished, no destination remained, all selected channels were disabled, or every card hides when it has no results and none had any. |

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
tries again, for up to two hours after the scheduled time, or half an hour for one of every
hour; after that the subscription
waits for its next date. When at least one destination received it, the others are not
tried again: the status says `partial`. Alerts work the same way with their cooldown.

A digest is not sent when none of its analyses could be drawn (reason `report`), when
the dashboard is not published (`unpublished`) or when the person who saved it no
longer has the access it needs (`access`), or when a filter of the subscription is gone
(`filters`). Those do not advance the watermark either.
Access is checked again before each destination. **Next scheduled time** is a calendar
calculation, not proof that a scheduler or worker is healthy.

A card that [hides without results](dashboard-filters.md#cards-that-hide-without-results) is
left out of a digest while it has none. When no card is left there is nothing to say, and
the digest is skipped (reason `empty`). The same happens with `onlyWithRows` when no card has
rows. An error is never taken for an empty result.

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
  "pdfFailed": true,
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

A subscription may attach any of `pdf`, `csv` and `xlsx`:

| Format | Shape | Filename |
|---|---|---|
| `pdf` | the **whole dashboard** on pages, as in [the PDF export](#pdf-export), with the filters of the subscription and every card, even the ones that the body has no room for | `{dashboard}-{YYYY-MM-DD}.pdf` |
| `csv` | one file **per widget** (a CSV holds one table) | `{dashboard}-{widget}-{YYYY-MM-DD}.csv` |
| `xlsx` | **one workbook**, one sheet per widget | `{dashboard}-{YYYY-MM-DD}.xlsx` |

The PDF needs [Typst](configuration.md) and the compiled frontend, which the image has: without
them saving answers `export.no_pdf`. When it cannot be made at the hour of a delivery, or takes
more than two minutes, the rest is sent, the email says so and links to the dashboard, and the
status has `pdfFailed`.

The other two are generated server-side from the same tabulation the digest shows, but at
attachment depth (`MD_MAIL_ATTACHMENT_ROWS`, default 5000 rows — in practice bounded by
the render limit `MD_RENDER_ROWS`) rather than the twenty rows an email body carries. Numeric columns become real numeric cells in the workbook,
so Excel sums and filters them directly. CSV is UTF-8 with a BOM and CRLF endings, so
Excel stops mangling accents.

**Attachments travel by email, Telegram, Discord and the Slack app.** Webhooks, the ones of Slack too, get the data inline —
posting a spreadsheet into a chat message is not a thing incoming webhooks do, and a
webhook receiver would rather have JSON.

If a file exceeds `MD_MAIL_MAX_ATTACHMENT_KB` (or the running total does), it is
**dropped** and the message says so, with a link to the dashboard instead. That is
deliberate: an oversized email is rejected by the receiving MTA, which costs the entire
digest, not just the file.

---

### What a reader asks for

Whoever reads a dashboard may ask to be told by themselves, in **Notify me**: the dashboard by email
every day, week or month, with the filters that they chose, and a number that crosses a value, at
most once an hour. It goes only to the address of their account, with what they see and nobody else
in the message. When they lose the access, it stops. The number is looked at every 15 minutes. A notice
of theirs has no channel, group or words of their own, and a file only goes with the dashboard, when they
may download it.

These are apart from the subscriptions and alerts of the editors, who neither see nor change them.
The people of a [customer](customers.md) may ask too, and inside
[a page of your system](host-login.md) when it lets them. The routes are under
`/api/v1/dashboards/{ulid}/notices`.

## Alerts

An alert watches a numeric series or the age of a date column in a **live** widget render (`metricPath` — a result
column, a chart series or a KPI label), folds it with an aggregation, and fires when
`operator`/`threshold` is crossed. `cooldownMinutes` keeps a persistently true condition
from shouting every tick.

Alerts target recipients and/or channels exactly like subscriptions. A Slack alert
carries the crossed value as a field, the widget name in the header, the **threshold
that fired** in the context line, and a button back to the widget.

### When the number is looked at

`schedule` says it, and `nextCheckAt` in the answer is the next time:

| `kind` | When | Fields |
|---|---|---|
| `minutes` | every 1, 2, 5, 10, 15, 20 or 30 minutes. 15 is the default | `every` |
| `hourly` | when the clocks show a new hour | |
| `daily`, `weekly`, `monthly` | at an hour, as a subscription | `hour`, and `weekday` or `monthday` |
| `cron` | as an expression of five fields says: `0 9 * * 1-5` is 9 am on workdays | `cron` |

A cron expression takes numbers, lists, ranges and steps (`0 8-18/2 * * 1-5`), and 0 and 7 are both
Sunday. With a day of the month and a day of the week, either of them will do. A day that never comes
is refused. All but `minutes` follow the clocks of `timezone`.

The time only says when the number is **looked at**. After telling somebody, the alert still rests for
`cooldownMinutes`. A check that failed waits 15 minutes, however often the alert is looked at, and one
that nobody received is tried again for up to two hours. Each check asks the database or takes an
answer that was [kept](governance.md), so an alert of every minute over a card whose answers are kept
for an hour sees a new number once in an hour.

With `once`, the alert turns itself off after somebody receives it. Turn it on again to wait for the
next time.

### The rows in the message

`attachments` takes `csv` and `xlsx`, with the rows that the widget showed when the alert was sent.
The [limits of the attachments](#attachments) are the same, and so is who may send them: when the person
who saved the alert may not download, the message goes without files.

### When there are results

Choose **number of rows** in Aggregation (`"aggregation": "rows"`) to be told by how many rows the
analysis has, whatever is in them: with **greater than 0**, whenever there is any result. It asks
for no metric, and the threshold cannot be negative. When rows were left out of the result, only
a rule that already has enough of them can be met; any other is unavailable (`result_truncated`).

### When a goal changes

Over a gauge with a [goal](goals.md), choose **state of the goal** in Aggregation
(`"aggregation": "goal"`). There is no threshold: `metricPath`, `operator` and `threshold` are sent
and not used. The message says the state, the number, what was expected by now and where the pace
leads.

It is sent once for each change of state. When a period begins, or the alert is new, only bad news
are sent: behind the pace, about to pass a limit, over it, missed or below the minimum. A state that
nobody could be told of, because the delivery failed, is tried again in the next check. Without a
goal in the period, the check is unavailable (`goal_unavailable`).

### When a number is below its goal

Choose **part of the goal** in Aggregation (`"aggregation": "of_goal"`): 100 is all of the goal, so *less than
100* is below it and *less than 80* is far from it. The goal is the one that the card has when the alert
looks, wherever it comes from: typed, of a column, of the organization or of [another
card](charts.md#goals-and-trend-lines). It works over a scorecard, a trend, a gauge and a progress bar, whose end is
their goal; for `value` of many bars it is the one that is the farthest from its own. A table has the same
number in its column **%**. When whoever made the alert does not see the other card any more, the check is
unavailable (`goal_unavailable`).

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
a `reason`: `metric_unavailable`, `percent_change_unavailable`, `numeric_unavailable`, `result_truncated`,
`sum_unavailable` (averages and ratios do not add up), `data_age_unavailable`, `data_age_future`, `data_age_truncated` or `goal_unavailable`. Access, query and validation errors retain their ordinary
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
`result_truncated`, `sum_unavailable`, `data_age_unavailable`, `data_age_future` or `data_age_truncated`. No SQL,
parameters, exception text, webhook response body, address list, run identifier or
scope/configuration fingerprint is exposed in this object. Governed organizations
only expose it to the bound execution person when its current scope still matches;
otherwise it is null, as with protected stored readings. Clients cannot submit or
replace this status through the alert CRUD API.

The browser tests run the real job of one alert at once with `backend/tests/browser`,
which writes the emails in the log, and read its status through the API. It is not a
command of the installation.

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
    "summary": "Sales of Aug 17: 1,234.50", // the text of the author; absent when there is none
    "metrics": [
      { "label": "revenue", "value": 1234.5, "display": "1,234.50", "aggregate": "sum" }
    ],
    "condition": {                      // alerts only; null otherwise
      "metric": "revenue",
      "operator": "gt",                 // gt | gte | lt | lte | eq
      "threshold": 1000,
      "value": 1234.5,
      "display": "1,234.5",             // in the language of the organization, as every text here
      "aggregation": "max",             // first | max | min | sum | percent_change | age_hours | rows | goal | of_goal
      "text": "1,234.5 > 1,000"
    },
    "filters": { "regiao": "sul" },     // only when the subscription has values of its own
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

**Exportar PDF** on a dashboard, in the studio and on a public link, gives the whole dashboard
on A4 pages, with the filters as they are on the screen. The server makes it in the queue, and
the page tells how many cards are done and may stop it.

- The first page has the name, from when the data is and the filters in effect. Each tab starts
  on a new page, and every page has its number.
- The cards keep their places and say what the screen says: the same charts, colors, goals,
  marks, totals and notices, because the same code draws them (`frontend/src/server`). Texts,
  headings and callouts are there too. A card that hides without rows is hidden here.
- A table is in the order that its reader gave to it on the screen. The conditions of its header stay
  out: exporting the table has them.
- The text can be searched and copied. A table goes on over the next pages with its header, up
  to 250 rows and 30 columns; what stays out is written under it, and
  [exporting the table](analysis-editor.md#all-the-rows-in-a-file) gives everything.
- A card that cannot be drawn, or that the reader may not see, has a warning in its place and
  does not keep the others from the file. Without a single card there is no file, and the
  reason is told.

The file has what its reader may see when it is made: a member their rows and cards, a visitor
what the public link shows, with the locks of the author. It is only of who asked, or of who has
the link or the token of the [embed](embedding.md), and it is not handed over any more after the
access is lost, what the person may read changes, the link or the token stops working, or
[downloads](access-groups.md#downloads) are turned off. The one of a member stays for a day and is
in the list of files; the one of a visitor for an hour. Visitors who ask for the same at the same
time get the same file. One link or token has at most ten in the making, and one network, or one
token, asks for at most six in a minute.

The language is the one of the page, `pt-BR`, `en`, `es` or `fr`.

Members and API keys may ask for `"format":"xlsx"` too: a workbook with a sheet for each card, and
one before them that says the filters in effect. It has the rows that the cards draw, up to
`MD_RENDER_ROWS`, and `truncated` tells when a card has more. It needs neither Typst nor the compiled frontend.
Visitors only have the PDF.

`sorts` is the order of some of the tables, by the ULIDs of their widgets, over all of their rows. A
column that the card does not show leaves the card with a warning, as any other failure.

```text
POST /api/v1/dashboards/{dashboard}/exports        {"format":"pdf","locale":"pt-BR","filters":{"country":"BR"},
                                                    "sorts":{"01K…":{"column":"total","dir":"desc"}}}
GET  /api/v1/exports/{export}                      {"status":"running","rows":4,"total":9,…}
GET  /api/v1/exports/{export}/file

POST /api/public/v1/dashboards/{token}/exports     {"locale":"pt-BR","filters":{…},"sorts":{…}}
GET  /api/public/v1/dashboards/{token}/exports/{export}
GET  /api/public/v1/dashboards/{token}/exports/{export}/file

POST /api/embed/v1/exports                         {"locale":"pt-BR","filters":{…},"sorts":{…}}
GET  /api/embed/v1/exports/{export}
GET  /api/embed/v1/exports/{export}/file
```

`rows` and `total` count cards here. An editor may send `"mode":"draft"` for the draft. The
programs and limits are in [configuration](configuration.md#files-with-all-the-rows-of-a-table).

---

## Error codes

| Code | When |
|---|---|
| `notification.channel_invalid` | the channel config cannot work for its type; `details.field` names the offending key |
| `notification.no_destination` | a subscription/alert with neither recipients nor channels |
| `subscription.schedule_invalid` | incomplete cadence (weekly without a weekday, bad timezone…) |
| `alert.metric_unavailable` | the render exposes no numeric metric under `metricPath`; `details.available` lists the ones it does |

Full catalog: [api-errors.md](api-errors.md).
