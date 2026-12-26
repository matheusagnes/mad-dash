# API keys

A key lets a server use the API of mad-dash, such as the backend of a portal that shows
dashboards to its customers. Administrators create and revoke them in **Settings ›
Integrations › API keys**.

```bash
curl https://your-mad-dash.example.com/api/v1/dashboards \
  -H "Authorization: Bearer $MAD_DASH_API_KEY"
```

A key works in one organization, so no other header is needed. It is shown once, when it is
created. The server keeps its hash, and the list shows its first characters, who created it
and when it was last used (written at most once a minute).

## Role

| Role | What it is for |
|---|---|
| Read only | reading what is there. Every request that changes something gets `403`, also the ones that a person with this role may make for themselves, such as a star |
| Editor | creating and editing content, and issuing [embed tokens](embedding.md). A customer portal needs this one |
| Administrator | also the settings of the organization, and deleting content |

Give the smallest one that works, and an expiry. An expired or revoked key answers `401`.
To change a key without stopping what uses it, create another one, put it in the server and
then revoke the first.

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
