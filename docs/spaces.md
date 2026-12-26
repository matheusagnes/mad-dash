# Development spaces

A space is a copy of the content of an organization: its dashboards, cards, models and connections.
Change it as much as you want, look at it with real data, and bring the changes when they are ready.
Until then, nobody else sees them.

They are in **Settings › Content as code**, for administrators. An organization has up to 10 at a
time, and a space has no spaces of its own.

## Making one

A new space gets everything that [content as code](content-as-code.md) writes in files, already
published there, and a copy of each connection with the same database, user and password. To develop
over another database, open the connection inside the space and point it there: connections do not
come back with the changes.

It does not get:

- the login that [writes](writing.md) in a database: nothing is written from a space until an
  administrator gives it one;
- the spreadsheets that people sent, the accounts of [other services](connectors.md) and the
  [lake](lake.md), which are files of the organization, and the content that reads them;
- people, groups, permissions, rules about rows, alerts, subscriptions, public links, embeds and keys.

What was left out is listed next to the space. Alerts and subscriptions that somebody makes inside a
space are never sent on their own.

## Who enters

Only an administrator of the organization, because the connections of a space read everything that
the ones of the organization read. This is looked at in every request: whoever stops being an
administrator leaves the spaces too, even if they were invited to one. The sign-in rules of the
organization (single sign-on, second factor, networks and hours) are asked in its spaces as well.

An API key works in one organization, so a key of the organization does not open its spaces, and no
key and no agent makes, brings or erases one. A person does, in the studio.

## Bringing the changes

- **Bring changes** takes what changed in the space to the organization.
- **Update the space** takes what changed in the organization to the space.

Both show what would be created, changed and moved to the trash before anything is stored, and
apply exactly that. If something changes in the meantime, nothing is stored and you look again.

mad-dash remembers how each file was when both sides were last the same, so what changed in one side
only just goes. A file that changed in **both** is a conflict: it stays as it is on the side that
receives, unless you check it. Then the other side replaces it. Files are not mixed line by line.

Changes arrive in the organization as drafts, unless you ask to publish the dashboards. In the space
they are always published.

Erasing a space deletes everything in it, also what was not brought. What was brought stays.

## Limits

- Two people in the same space see the changes of each other. Make one for each piece of work.
- A space reads the database that its connections point to, and the queries count for that server.
- Pictures and goals are not in the files, so they are not in a space.
- For a review by other people before the changes go in, use a [git repository](content-as-code.md).
