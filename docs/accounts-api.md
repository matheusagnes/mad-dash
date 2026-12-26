# The accounts of the customers of another system

A system of yours, such as a CRM, may use mad-dash to connect the accounts of its customers (Meta Ads,
Google Analytics, Shopify and the [others](connected-accounts.md)) and to read their rows. It does not
have to know the API of each service, nor keep any of their credentials.

It needs an [API key](api-keys.md) with the role of administrator and `sources:write`.

## 1. Give the customer a link

```bash
curl -s "$API/connectors/links" -H "$KEY" -H 'Content-Type: application/json' -d '{
  "name": "Bakery of Rui",
  "externalId": "customer-7",
  "connectors": ["meta_ads", "google_analytics"],
  "returnUrl": "https://crm.example.com/customers/7"
}'
```

The answer has the `url`, which is not kept and cannot be read again. Whoever opens it sees the name of
your organization and what will be read, signs in at the service, and chooses the accounts. They need no
account here.

| Field | What it is |
|---|---|
| `externalId` | what your system calls the customer |
| `connectors` | from 1 to 50, by the names of `GET /connectors`. The ones where somebody says what the tables are, such as Google Sheets and an API (JSON), are only connected in the studio |
| `hours` | how often the accounts are read: 1, 3, 6, 12 or 24, which is the usual. A service that is slower goes at its own pace |
| `expiresInHours` | for how long the link works: 24, and up to 168 |
| `returnUrl` | where the button at the end goes, with https |
| `customerUlid` | the [customer](customers.md) here, when there is one |

A link works until it expires, for up to 20 sign-ins, and with the access of who made it: it ends when
the key is revoked. `DELETE /connectors/links/{ulid}` closes it. The accounts that were connected stay.

Whoever signs in at a service and leaves without choosing an account does not leave a credential behind:
when the link is closed, or in the first night after it expires, the connections that no account uses
are deleted and the service is told.

**A link opens from any network**, also in an organization that only opens from its own: it is for people
outside of it. It gives nothing to read but the names of the accounts that they connected with it.

A new account goes to a data source that only administrators see. When the same customer connects the same account again,
nothing is duplicated: the account goes on with the new access. That is how one that says
`reconnect` is mended.

## 2. Know when it is there

The [webhook](webhooks.md) `account.connected` has the `externalId`. Or ask:

```bash
curl -s "$API/connectors/accounts?externalId=customer-7" -H "$KEY"
```

Each account has its tables, when each was read (`syncedAt`), and the state of its connection.

## 3. Read the rows

```bash
curl -s "$API/connectors/accounts/$ACCOUNT/tables/performance/rows?from=2026-12-01&to=2026-12-26" -H "$KEY"
```

The table is the `stream` of one of the tables of the account. The answer is the same for every service:

```json
{
  "data": { "columns": [{ "name": "date", "type": "date" }], "rows": [["2026-12-01"]] },
  "meta": { "next": "1000", "syncedAt": "2026-12-26T09:00:00Z" }
}
```

- `limit` goes up to 5000, and is 1000 without it. Send `next` as `after` for the next part. It is
  `null` at the end.
- When `syncedAt` is not the one of the first part, a reading ended in between. Begin again, or a row may
  be missing or come twice.
- `from` and `to` are for tables with days.
- Personal columns are not read, unless a person turned them on in the studio.

This installation does not count nor charge for connections.
