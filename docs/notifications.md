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

The **widget download is available in all three channels** — the studio, the embed
iframe and a public link — because it writes out exactly the block the viewer is
already looking at: whatever rows were loaded, no extra query, and nothing the render
did not already return. It is the same writer the digest attachments use
(`src/shared/export/`), which is why it can live in the Tailwind-free shared bundle.

Delivery for the first two happens on the **queue**, dispatched by the **scheduler** —
both must be running. See [self-hosting](self-hosting.md#scheduled-tasks).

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

An alert watches one numeric series of a **live** widget render (`metricPath` — a result
column, a chart series or a KPI label), folds it with an aggregation, and fires when
`operator`/`threshold` is crossed. `cooldownMinutes` keeps a persistently true condition
from shouting every tick.

Alerts target recipients and/or channels exactly like subscriptions. A Slack alert
carries the crossed value as a field, the widget name in the header, the **threshold
that fired** in the context line, and a button back to the widget.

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
      { "label": "revenue", "value": 1234.5, "display": "1234.5", "aggregate": "sum" }
    ],
    "condition": {                      // alerts only; null otherwise
      "metric": "revenue",
      "operator": "gt",                 // gt | gte | lt | lte | eq
      "threshold": 1000,
      "value": 1234.5,
      "display": "1234.5",
      "aggregation": "max",             // first | max | min | sum
      "text": "1234.5 > 1000"
    },
    "tables": [
      {
        "name": "Receita por país",
        "headers": ["País", "Receita"],
        "rows": [["BR", "1234.5"]],
        "total": 12,                    // rows BEFORE the cap
        "truncated": true,
        "error": null                   // set when that widget failed to render
      }
    ],
    "notes": ["…"],                     // e.g. an attachment that did not fit
    "insights": {                       // insight.delivered only; null otherwise
      "summary": "2 anomalias encontradas.",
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
every object is addressed by ULID so you can call back, all cell values are strings
(numbers live in `metrics`), and **no SQL, credentials or connection details ever appear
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
  mad-dash's own reference implementation
  (`App\Services\Notifications\WebhookPayload::verify`) does exactly this, and a test
  asserts an old body with a fresh header is rejected.

Respond `2xx` as soon as you have accepted the delivery. Anything else is treated as a
failure: `429` and `5xx` are retried with backoff, other `4xx` are not.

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
