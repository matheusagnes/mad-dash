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
| Name, logo and color | On its public links and emails, and in the studio of its people, over the [brand](brand-and-themes.md) of the organization |

A dashboard, a card or a model is of the customer that its collection is of. An editor creates a
collection or a connection for a customer that they work for; only administrators move one from a
customer to another, or to none. What stops being of a customer stays restricted, until somebody
[opens it](access-groups.md).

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
- in a dashboard, they may change the filters that it shows, as a visitor of a
  [public link](public-links.md) does. They do not get the columns that the author left out;
- of the whole product, they have the first page, search, collections, dashboards, downloads and
  their own account. Everything else answers `404`, and so does a new route, until somebody adds it
  to the list in `backend/access/customer.go`;
- nothing says the name of the organization, of its members, of its connections or of another
  customer. The product has the name of the brand, or the one of the customer when there is none.

Somebody can be of more than one customer. They choose which one is open, and the lists, the logo and
the color are the ones of it. Nobody is of the team and of the customer in the same organization.

### A connection that everybody shares

When one database has the rows of all the customers:

1. Leave the connection out of any customer, and give it to the group of the people of each one.
2. In its [data access rules](studio-row-security.md), say which rows each group reads.

Without the second step, whoever is of the customer sees all that the cards show.

## Archive

Archiving closes everything at once, for everybody but administrators: who is only of that customer does not
enter any more, its public links and the embed tokens that were already issued stop working, and what is
in the queue, a file or an email, is not made nor sent. Nothing is deleted.

Its alerts and subscriptions are turned off. Opening the customer again gives everything back but
those: the page lists them, and somebody chooses which ones go on.

A customer is deleted only when it has no connection and no collection, not even in the trash.

## Outside

A dashboard of a customer that has a card of another one cannot have a public link nor an
embed token, and its subscriptions are not sent.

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
