# API keys

A key lets a server use the API of mad-dash, such as the backend of a portal that shows
dashboards to its customers. Administrators create and revoke them in **Settings ›
API keys**.

```bash
curl https://your-mad-dash.example.com/api/v1/dashboards \
  -H "Authorization: Bearer $MAD_DASH_API_KEY"
```

[The public API](api.md) describes every route that a key may call.

A key works in one organization, so no other header is needed. It is shown once, when it is
created. The server keeps its hash, and the list shows its first characters, who created it
and when it was last used (written at most once a minute).

## Role

| Role | What it is for |
|---|---|
| Read only | reading what is there. Every request that changes something gets `403`, also the ones that a person with this role may make for themselves, such as a star. It may ask for [files](api.md#a-report-ready-to-send) |
| Editor | creating and editing content, and issuing [embed tokens](embedding.md). A customer portal needs this one |
| Administrator | also the settings of the organization, and deleting content |

Give the smallest one that works, and an expiry. An expired or revoked key answers `401`.

## Changing the secret

**Replace** gives the same key another secret, which is shown once. Its role, limits, groups and
what it created stay. The secret before it goes on working for 24 hours, for one, or stops at once:

- **24 hours or one** are to put the new one in the server without stopping anything. The old
  secret never lasts longer than it would have, and only the last one before the new one works.
- **At once** is for a secret that may be in the wrong hands. What the key already opened to
  people outside goes on: [see below](#what-stays-after-revoking-one).

The end of the key stays unless another one is chosen. A key that expired needs another end. The
[audit trail](audit.md) says who did it and for how long the old secret was kept.

Over the API it is `POST /api/v1/organizations/current/api-keys/{id}/secret` with `keepHours`, from 0
(when it is left out) to 24, and `ttlDays`, which counts from now; `null` never ends. The answer has
the new secret in `key`, and `previousUntil`.

## Limits of a key

A key may also be limited to some parts of the API, each one to read or to read and change:

| Part | What it has |
|---|---|
| `dashboards` | dashboards and timelines |
| `widgets` | cards |
| `models` | models, metrics, glossary, snippets and lineage |
| `sources` | connections, spreadsheets and the data browser. **Reading includes asking a connection with SQL**, when the role is editor |
| `content` | collections, search, stars, the trash and solution packages |
| `code` | the [content as files](content-as-code.md): all of every kind, whatever the other limits are |
| `sharing` | public links, embed tokens and who a dashboard is shared with |
| `files` | exports, reports, letterheads and downloads |
| `deliveries` | channels, alerts and subscriptions |
| `webhooks` | [webhooks](webhooks.md), only of events that the key could read by itself |
| `organization` | settings, members (to read), first steps |
| `assistant` | the chat |
| `posts` | the drafts of the posts for social networks. No key publishes one |
| `campaigns` | proposing [changes of ads](ad-changes.md), and reading the campaigns. No key makes one |
| `operation` | cache, query history, usage and the audit trail |

Over the API they are `scopes`, such as `["sharing:write", "files:read"]`; `write` includes
`read`. A request outside of them answers `403 auth.forbidden` with `details.reason` `scope` and
the one that is missing. The role is still the most that a key may do: `dashboards:write` with the
role of editor does not delete a dashboard, which takes an administrator. A portal that only shows
dashboards needs the role of editor and `sharing:write`.

## What each key asks for

**Usage** has the requests of the last 30 days, by day and by part of the API: how many there
were, how many were refused and how many failed. The ones of the
[command line](../packages/mad-dash-cli/README.md) are also counted by command. A key that nobody uses is one to revoke, and
many refused requests are a server that needs something it was not given.

Servers count in memory and write every 5 seconds and when they stop. One that dies takes those
seconds with it: these numbers are to look at, and not to charge for. They follow
`MD_USAGE_ENABLED` and `MD_USAGE_RETENTION_DAYS`.

## Whose access it has

Each key has an account of its own, which is a member of the organization with the role of
the key. There is no special case for keys in what may be seen:

- to limit it to some data sources or collections, put it in a [group](access-groups.md);
- [row rules](studio-row-security.md) apply to it. Without a rule, it reads no protected row;
- the query history and the author of what it creates have the name of the key. That stays
  after it is revoked;
- it goes on working when whoever created it leaves the organization.

The account is not a person. Nobody signs in to it, and it is not in the list of members, in
the directory (SCIM), in invitations nor in the number of members.

## What a key may not do

These answer `403 auth.forbidden` with `details.reason` `api_key`, whatever the role:

- create or revoke keys, tokens of agents (MCP) and of the directory, and keys of language
  models;
- sessions, passwords, sign-in history and anything under `/api/v1/me`;
- members, invitations and groups;
- single sign-on;
- creating or changing alerts and subscriptions: they go on being sent with the access of
  whoever saved them, and that has to be somebody.

So whoever steals a key cannot give themselves an account or another key.

## What stays after revoking one

The key stops at once, but not what it opened to people outside while it worked:

- a **public link** that it created stays on the air until somebody ends it;
- an **embed token** that it issued works until it expires;
- its **webhooks** are the exception: they end with it;
- the content and the settings that it changed stay as it left them.

The confirmation to revoke lists the public links that the key created and counts its embed
tokens. **End them too** closes all of them together. Choose it when the key may be in the
wrong hands. Leave it out when only replacing a key, or the dashboards open in the portal
stop until the page asks for another token.

The list has what the key created. It could also read the address of a link that was already
there: if that matters, end the link in the dashboard and create another.

Over the API, `GET /api/v1/organizations/current/api-keys/{id}/opened` lists it, and
`DELETE /api/v1/organizations/current/api-keys/{id}?withdraw=1` ends it with the key.

## Limits

A key counts its requests apart from people and from other keys. It may issue 1,200 embed
tokens a minute; the other limits are the ones of a person.
