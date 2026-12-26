# Organizing & trusting content

After a year, a workspace has three hundred dashboards and four of them are called
"Vendas". This page describes the four features that answer *where is it* and *which
one is the real one*: **collections**, **favorites**, **pinned items**, **recents** and
the **verified** badge.

## Collections (folders)

A collection groups dashboards, widgets and models, and other collections. Each thing is in
one collection, or in none. The page **Collections** (`/collections`) shows the tree, with
everything that is in each folder; the chips on the lists of dashboards, analyses and models
filter by one.

- Creating, renaming and moving needs editor+, deleting needs admin+.
- `color` is a token name from a fixed palette (`blue`, `teal`, `amber`, `violet`,
  `pink`, `green`, `red`, `slate`), never a hex value: the studio maps the token onto a
  theme colour so a folder stays readable in light and dark mode.
- **Official** says to everybody that the numbers of a folder are the ones the organization
  goes by. Only administrators turn it on or off.

### Who sees a folder

A collection can be **restricted** (the *Access* section of its dialog): only the granted
members, plus admins and owners, see the folder and everything filed in it. Hidden means
absent, not forbidden: an inaccessible dashboard is a 404, exactly like one from another
organization.

**A folder is as closed as the ones around it.** To open what is in it, somebody needs
access to it *and* to every folder that it is in, and has the lowest of these levels. A rule
of a folder inside can only close more. Whoever manages the one around manages the ones in it.

Folders go eight deep, and one cannot be inside itself (`details.reason` is `depth` or
`circle`).

### Moving

Choose one thing or several, of any kind, and move them together: all of them go, or none.
You need to be able to edit what moves, and the folder where it goes.

When more people will see it there, nothing moves until you say yes. The API answers `409`
with [`access.opens`](api-errors.md) and says who: `details.everybody`, for a place without a
rule, and `details.people`, how many will have access that do not have it now. The same request
with `confirmAccess: true` goes on, and the [audit trail](audit.md) has it. This is the same for
one item, for many, for a folder with all that is in it, and for a copy.

The people of [customers](customers.md) are counted apart, in `details.customers`, and
`details.shared` has the connections that they would read every row of. Only who may know of a
customer gets its name.

### Personal folder

Each member who creates content has one, made the first time they open **My collection**. Only
the person and the administrators see it. Nobody shares, moves or deletes it; to show something
that is in it, move that to another folder. When the person leaves, it stays closed, for an
administrator to file what is there.

### Deleting

**Deleting a folder never deletes what is in it.** The content goes to the folder around it, or
to none. What was in a restricted one stays in it, seen only by administrators, until one of
them files it somewhere else: it never opens by itself.

## What nobody uses

**Collections → What nobody uses** lists what had no use for 30 to 365 days: dashboards that
nobody opened, in the studio or outside, and that are sent to nobody, analyses that are on no dashboard and have no alert,
and models without analyses. What changed in that time is not in it. Move or delete several at
once; they go to the trash first.

It depends on the record of use. Where `MD_USAGE_ENABLED` is off, the page says that it cannot
tell. When the record is kept for less time than the one that somebody chose, it counts what
there is, and says so.

## Home page of the organization

An administrator chooses the dashboard that opens when somebody signs in, in **Settings →
Organization**. Who may not open it, or finds it still a draft, begins at the usual home page.

## Copies of dashboards and tabs

**Duplicate** makes a new draft with the tabs, the filters and the looks of a dashboard. The
cards can be the same ones, and then a change shows on both, or copies that change by
themselves. Public links, embed tokens, subscriptions, alerts, versions, stars and the verified
badge stay with the first one. Who only reads the folder of a dashboard can duplicate it too,
into another folder, with what they see of it.

Duplicating a **tab** always copies its cards, because a dashboard shows each card once. To
take a card to another tab, open its position dialog and choose the tab: it keeps its filters.

## Favorites — private

A star on a dashboard, widget, model or collection. It is **per user** and nobody else
ever sees it.

- The star appears on hover and on keyboard focus, is always visible on touch devices,
  and is always visible once it is on.
- It is **optimistic**: the star fills before the request leaves, and navigating away
  mid-request is fine. A failed request reverts the star and says so.
- Every list has a **Favoritos** filter, and the home page opens with a *Favoritos*
  section. The palette (⌘K) has a *Favoritos* group that works with an empty input.
- Any member may star anything they can see — a star changes nothing for anyone else.

`PUT`/`DELETE /api/v1/governance/favorites/{type}/{ulid}` state the *desired* state
rather than toggling, so a retried request is a no-op instead of an undo.

## Pinned items — shared

A pin promotes a card to the top of the home page, or of a collection, for **everyone**
in the organization, in an order the team drags.

- **Editors pin, viewers see.** Reads are open to every member; writes need editor+.
- Scope is the collection (or the home page). An item is pinned in exactly one place:
  pinning it somewhere else *moves* it, so the same dashboard never shouts from three
  pages at once.
- Order is an explicit position. Drag a card to reorder it, or focus its handle and use
  the arrow keys — a drag-only reorder is not a reorder for a keyboard.
- Twelve pins per page, on purpose: a wall of pins is the same as no pins.

## Recents — derived

*Vistos recentemente* is **derived from the usage instrumentation that already exists**
(`usage_events`, written after the response by `usage`). There is no second
write path, and nothing is added to the render hot path.

- Deduplicated (a hundred views of one dashboard are one card), capped, and limited to a
  30-day window so the query cannot grow with the age of the workspace.
- **Permission-filtered at read time.** The events are historical facts and survive a
  revoked grant, so the subjects are re-loaded through the access policy: losing access
  to something removes even its *name* from your history.
- Studio channel only — an embed viewer is not a studio user.

## Verified content — and why it expires

An admin, an owner or an [analyst](access-groups.md#parts-of-the-administration) can mark a **dashboard**, a **model** or
[one metric](metrics.md) of it as verified: "this is the number the company stands behind". A widget cannot be verified — it is a cell of a
dashboard, and the dashboard is what makes the claim.

The badge has three states:

| state | what it means | what you see |
| --- | --- | --- |
| none | never reviewed | no badge |
| verified | reviewed, and nothing has changed since | green *Verificado* |
| **stale** | reviewed, then the content moved | amber *Verificação vencida* |

**Expiry is the whole point.** A verified badge stops asserting anything the moment the
content changes:

- publishing a **new dashboard version** expires the dashboard's badge
  (`dashboard_published`) — republishing identical content dedups into no new version,
  so it does not;
- editing a **model's definition** expires the model's badge (`model_changed`). A
  rename, or a key-order-only edit, does not: the trigger is the definition hash, not
  the timestamp.

Expiry **revokes** the verification, it does not erase it: the UI keeps saying
*"verificado em 12/03, alterado desde então"*, because a badge that silently vanishes
teaches the reader nothing while a stale badge lies. Re-verifying is the same action and
clears the staleness.

Every transition is audited in `verification_events` — who verified what, when, and each
automatic expiry (with no actor, because no human did it). Any member can open the badge
and read the trail; a badge you cannot interrogate is a badge you cannot trust.

Verified items also **rank first** in `/search` and in the ⌘K palette, and every list has
a **Verificados** filter. A stale badge does not win the ranking.

## Where the state comes from

Star, pin and verification state ships **with the list payload** — `favorite`, `pinned`
and `verification` are fields of every dashboard / widget / model / collection response.
Two correlated existence subqueries decorate the whole page at once, so the query count
of a list page does not grow with the number of cards (asserted by a test).

The three home sections come from one request, `GET /api/v1/governance/home`, which
always returns all three keys — an empty section is an empty list, never a missing key. It
also has `dashboard`, the home page of the organization, for who may open it.

## API summary

| method | path | role |
| --- | --- | --- |
| `GET`/`POST` | `/api/v1/collections` | member / editor+ |
| `GET`/`PATCH`/`DELETE` | `/api/v1/collections/{ulid}` | member / editor+ / admin+ |
| `POST` | `/api/v1/collections/mine` | editor+ |
| `POST` | `/api/v1/collections/move`, `/api/v1/collections/trash` | editor+ (deleting asks for the role of each kind) |
| `GET` | `/api/v1/collections/unused?days=` | editor+ |
| `POST` | `/api/v1/dashboards/{ulid}/copies`, `/api/v1/widgets/copies` | editor+ |
| `GET` | `/api/v1/governance/home?collection=` | member |
| `GET` | `/api/v1/governance/favorites?type=` | member |
| `PUT`/`DELETE` | `/api/v1/governance/favorites/{type}/{ulid}` | member |
| `GET` | `/api/v1/governance/recents?limit=` | member |
| `GET` | `/api/v1/governance/pins?collection=` | member |
| `PUT`/`DELETE` | `/api/v1/governance/pins/{type}/{ulid}` | editor+ |
| `POST` | `/api/v1/governance/pins/order` | editor+ |
| `GET` | `/api/v1/governance/verifications/{type}/{ulid}` | member |
| `PUT`/`DELETE` | `/api/v1/governance/verifications/{type}/{ulid}` | admin+ |

`{type}` is one of `dashboard`, `widget`, `dataset`, `collection` (only `dashboard` and
`dataset` can be verified). List endpoints accept `?favorite=1` and — where applicable —
`?verified=1`.

## Related docs

[Architecture](architecture.md) · [Semantic layer](semantic-layer.md) ·
[Self-hosting](self-hosting.md) · [API error codes](api-errors.md)
