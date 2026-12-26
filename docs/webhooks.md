# Webhooks

A webhook tells another system when something happens in the organization: a dashboard was
published, a file is ready, an alert went off. Administrators make them in **Settings ›
Webhooks**, and so may an [API key](api-keys.md) with the role of administrator.

This is not the webhook of a [notification channel](notifications.md), which receives the
numbers of an alert or of a subscription. For Zapier, Make and n8n there are
[connectors](automation.md), which make the webhook by themselves. The messages
here have names and never a value of the data.

## Events

| Event | When |
|---|---|
| `dashboard.created` | somebody made a dashboard |
| `dashboard.published` | a version was published |
| `dashboard.viewed` | somebody saw it, once a minute for each person (`MD_USAGE_VIEW_DEDUPE_S`). Visitors count too |
| `dashboard.deleted` | it went to the trash |
| `dashboard.link_opened`, `dashboard.link_closed` | a public link began or ended |
| `file.ready`, `file.failed` | a file that a member or a key asked for is there, or could not be made |
| `file.downloaded` | somebody took a file |
| `subscription.sent` | a subscription was sent |
| `alert.triggered` | an alert went off |
| `post.created`, `post.changed`, `post.deleted` | somebody wrote, changed or deleted a [post for social networks](social-posts.md) |
| `post.approved` | somebody approved what a post says |
| `post.scheduled` | a person confirmed that it goes out. `details.at` is null when it goes at once |
| `post.published` | it is out in one network, with its `url` |
| `post.failed` | it did not go out in one network, or nobody knows whether it did: `details.status` is then `unknown` |
| `account.connected` | an account of another service began to be read. `details` has `connector` and `externalId` |
| `member.added`, `member.removed` | a person joined or left |

## The message

```json
{
  "id": "01jg…",
  "event": "dashboard.published",
  "createdAt": "2026-12-26T12:00:00Z",
  "organization": { "ulid": "01jf…", "name": "Acme" },
  "by": { "kind": "person", "ulid": "01jf…", "name": "Ana" },
  "subject": { "kind": "dashboard", "ulid": "01jf…", "name": "Sales", "url": "https://…/dashboards/01jf…" },
  "customer": null,
  "details": { "version": 3, "source": "publish" }
}
```

`customer` is the [customer](customers.md) that the dashboard, the card or the file is of, with its
`ulid` and `name`, and null for what is of the organization itself. A webhook hears of all of them:
only administrators make one, and it is for a system of the organization. One that passes messages
on to a customer has to look at this field first. For `member.added`, `details.customer` has the
name of the customer that the person is of.

`by` is null for a visitor and for what the server does by itself, and its kind is `key` for an
API key. More fields may appear, and the ones that are here do not change.

It is a `POST` with these headers:

| Header | Value |
|---|---|
| `X-MadDash-Event` | the event |
| `X-MadDash-Delivery` | the `id` of the message. It is the same each time that one is tried, so keep it to ignore the repeated ones |
| `X-MadDash-Timestamp` | when this attempt was made, in seconds |
| `X-MadDash-Signature` | `sha256=` and the HMAC-SHA256 of the body with the secret of the webhook |

Check the signature on the bytes that arrived, before reading them as JSON:

```js
import { createHmac, timingSafeEqual } from 'node:crypto';

export function isOurs(body, header, secret) {
  const right = Buffer.from('sha256=' + createHmac('sha256', secret).update(body).digest('hex'));
  return header.split(', ').some((one) => {
    const given = Buffer.from(one);
    return given.length === right.length && timingSafeEqual(given, right);
  });
}
```

The secret is shown once. After making another, both sign for 24 hours: the header has two
signatures, with a comma between them, and one of the two is right for whichever secret your
system has.

## When it does not arrive

Any answer that is 2xx, in the time of `MD_NOTIFY_TIMEOUT`, is enough. After another answer the
message is tried again after 1 minute, 5 minutes, 30 minutes, 2 hours, 8 hours and 24 hours, and
then given up. Messages may arrive out of order.

- `410 Gone` turns the webhook off at once.
- Ten messages in a row that were given up turn it off too.

**History** has what was sent, what came back, and a button to send a message again. It is kept
for `MD_WEBHOOK_RETENTION_DAYS`, 30 by default. What the other system wrote in its answer is
never kept.

## What a key may hear

A key with [limits](api-keys.md#limits-of-a-key) only makes, reads, tests and changes webhooks
whose events it could read by itself. Otherwise a key for webhooks alone would hear of
everything.

| Events | The key also needs |
|---|---|
| `dashboard.*`, except the ones of links | `dashboards:read` |
| `dashboard.link_*` | `sharing:read` |
| `file.*` | `files:read` |
| `subscription.sent`, `alert.triggered` | `deliveries:read` |
| `account.connected` | `sources:read` |
| `member.*` | `organization:read` |

The webhooks that a key made end when it is revoked.

## Over the API

| Route | What it does |
|---|---|
| `GET /api/v1/webhooks` | the webhooks, and the events to choose from |
| `POST /api/v1/webhooks` | makes one from `name`, `url` and `events`. The answer has the `secret` |
| `GET`, `PATCH`, `DELETE /api/v1/webhooks/{ulid}` | reads, changes or deletes one |
| `POST /api/v1/webhooks/{ulid}/secret` | makes another secret |
| `POST /api/v1/webhooks/{ulid}/test` | sends `webhook.test` now, and says how it went |
| `GET /api/v1/webhooks/{ulid}/deliveries` | the history |
| `POST /api/v1/webhooks/{ulid}/deliveries/{delivery}/resend` | sends a message again |

An organization has up to 20. With `MD_BLOCK_PRIVATE_NETWORKS`, an address has to be `https` and
outside of the private network.
