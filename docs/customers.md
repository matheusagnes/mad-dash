# Customers

A customer is a client of the organization, or a branch, a unit, a project: something with its own
connections, dashboards and people, that the others must not see. Software houses and agencies
keep each of their clients as one.

**Customers** in the side bar. Administrators see and change all of them. Who works for a customer
sees that one, and nobody else sees that it exists.

## What a customer has

| | |
|---|---|
| Connections and collections | Each is of one customer, or of none. What is of a customer is never open to the whole organization |
| Team | Members of the organization who work for it. Editors change what is of the customer |
| People | The customer's own people. They come in by invitation, and only read |
| Name, logo and color | On its public links, emails and files, and in the studio of its people, over the [brand](brand-and-themes.md) of the organization. A [letterhead](reports.md) that somebody chose for a report goes over both |

A dashboard, a card or a model is of the customer that its collection is of. An editor creates a
collection or a connection for a customer that they work for; only administrators move one from a
customer to another, or to none. What stops being of a customer stays restricted, until somebody
[opens it](access-groups.md).

A collection inside of another is always of the same customer, and says nothing else about it. To move
one into a collection of another customer, or of none, takes an administrator, and changes all that is
in it. One that is taken out to the first level stays of its customer.

## Who sees what

There is one rule for all the access, the one of [groups and grants](access-groups.md). A customer has
two groups in it, that change with the customer and are not in the page of the groups:

- **team**, which may edit everything of the customer;
- **people**, which may see it.

Each is chosen by itself in the [data access rules](studio-row-security.md), so that a rule about the
people of a customer does not narrow its team, nor the other way around.

Members who are in neither do not see what is of the customer, and do not get its name. An
administrator can still give one collection to somebody else, as always.

The **people of a customer** see less than any member:

- only what is of their customers, and only when it was published. What is of no customer, or of no
  collection, does not exist for them, unless its collection is given to their group;
- a grant never opens what is of another customer;
- in a dashboard, they may change the filters that it shows, and take it out in PDF, as a visitor of a
  [public link](public-links.md) does. They do not get the columns that the author left out, and a click
  opens only what the author lets [visitors](clicks.md) open;
- a card with something of another customer is closed to them, also when only a question or a model that it reads is;
- the [goals](goals.md) of the organization are not on their cards, and the [closed reports](reports.md), the connected
  accounts and the tables of the [lake](lake.md) are only for the team;
- no program reads for them through [MCP](mcp.md), also when the organization lets everybody connect one;
- of the whole product, they have the first page, search, collections, dashboards, downloads and
  their own account. Everything else answers `404`, and so does a new route, until somebody adds it
  to the list in `backend/access/customer.go`;
- nothing in the product says the name of the organization, of its members, of its connections or of
  another customer. Only the email of an invitation has the name of who sent it. The product has the
  name of the brand, or the one of the customer when there is none.

Somebody can be of more than one customer. They choose which one is open, and the lists, the logo and
the color are the ones of it. Nobody is of the team and of the customer in the same organization.

### The lake

The [lake](lake.md#customers) is one data source for the whole organization, and each table of it is of
the customer of the connection that it was copied from: only its team and its people see it, and it
only goes out in a dashboard of that customer.

### A connection that everybody shares

When one database has the rows of all the customers:

1. Leave the connection out of any customer, and give it to the group of the people of each one.
2. In its [data access rules](studio-row-security.md), say which rows each group reads.

Write the rules first. While no rule narrows a table for the people of a customer, they would read the
rows of every other one, so the product refuses to give them the connection, or a collection with cards
of it, with `422` and `reason: shared_rows`. The answer has what would be open and to whom, and the same
request with `confirmShared: true` goes on. The same happens when somebody opens a connection that they
already have, or changes its rules to give them a whole table. What was confirmed is in the
[audit trail](audit.md), as `shared`.

What is of one customer is never given to another. Something that goes to a customer, or stops being of one,
loses what it had given to the others.

### Signing in

The people of a customer have no account at the company that the organization signs in through. So its
[demand to use it](accounts.md) is not for them, its directory neither sees nor changes them, and its provider does not let
them in. The second factor, the networks, the hours and how long a session lasts are for everybody.

## Archive

Archiving closes everything at once, for everybody but administrators, who still read it: who is only of that customer does not
enter any more, its public links and the embed tokens that were already issued stop working, and what is
in the queue, a file or an email, is not made nor sent. Its connections are not read by themselves any more, neither for
a copy, a rollup, the lake nor a connected account. Nothing is deleted.

Its alerts and subscriptions are turned off. Opening the customer again gives everything back, and those readings go on, but not
the alerts and subscriptions: the page lists them, and somebody chooses which ones go on.

A customer is deleted only when it has no connection and no collection, not even in the trash.

## Outside

A dashboard of a customer that has something of another one cannot have a public link nor an
embed token, and its subscriptions and alerts are not sent. It is so for its cards, for the models and questions
that they read, however far, and for the options of its filters. A link that exists stops when one of those
becomes of another customer.

A dashboard or a card of the house may have something of a customer, because it is for the team. When a part of it
becomes of a customer after somebody chose who receives a subscription or an alert, it is not sent any more, and
that person is told by email. Saving it again says that the recipients may have it.

The events of [timelines](timelines.md) that are about the whole organization are not drawn on the charts
of a customer, unless the dashboard chooses them.

## API

`X-Customer` with the `ulid` of a customer narrows the lists of dashboards, collections, search and
the first page to it, for its people.

| Method | Address | |
|---|---|---|
| GET | `/api/v1/customers`, `/api/v1/customers/{ulid}` | The ones that you may see |
| POST | `/api/v1/customers` | `name`, and optionally `accent`, `logo` and `logoDark`, the `ulid` of files of the brand |
| PATCH | `/api/v1/customers/{ulid}` | The same, and `downloads`: whether its people may take results out in files |
| DELETE | `/api/v1/customers/{ulid}` | `409 customer.not_empty` while it has something |
| PUT | `/api/v1/customers/{ulid}/team` | `userIds`, all of them |
| POST | `/api/v1/customers/{ulid}/people` | `email`. `201` with the invitation, or `204` when they were already of another customer |
| DELETE | `/api/v1/customers/{ulid}/people/{userUlid}` | |
| POST | `/api/v1/customers/{ulid}/archive`, `/reopen` | |
| POST | `/api/v1/customers/{ulid}/resume` | `chosen`: the `ulid` of the alerts and subscriptions that go on. The others are forgotten |

`customerUlid` says whose a collection or a connection is, when it is created or changed. All but the
reading is for administrators, and is in the [audit trail](audit.md). [Agents](mcp.md) have `list_customers`.
