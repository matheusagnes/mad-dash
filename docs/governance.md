# Organizing & trusting content

After a year, a workspace has three hundred dashboards and four of them are called
"Vendas". This page describes the four features that answer *where is it* and *which
one is the real one*: **collections**, **favorites**, **pinned items**, **recents** and
the **verified** badge.

## Collections (folders)

A collection groups dashboards, widgets and models. Membership lives on the item
(`collection_id`), so a collection never owns its content: **deleting a folder
uncollects its items, it never deletes them**.

- There is no `/collections` route — a folder *is* a filter, so it lives as a chip row
  on the three lists it files (`/dashboards`, `/widgets`, `/models`).
- `color` is a token name from a fixed palette (`blue`, `teal`, `amber`, `violet`,
  `pink`, `green`, `red`, `slate`), never a hex value: the studio maps the token onto a
  theme colour so a folder stays readable in light and dark mode.
- A collection can be **restricted** (Settings → the folder's *Acesso* dialog): only the
  granted members — plus admins and owners — see the folder *and everything filed in
  it*. Hidden means absent, not forbidden: an inaccessible dashboard 404s exactly like
  one from another organization.
- Creating and renaming needs editor+, deleting needs admin+.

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
(`usage_events`, written after the response by `UsageRecorder`). There is no second
write path, and nothing is added to the render hot path.

- Deduplicated (a hundred views of one dashboard are one card), capped, and limited to a
  30-day window so the query cannot grow with the age of the workspace.
- **Permission-filtered at read time.** The events are historical facts and survive a
  revoked grant, so the subjects are re-loaded through the access policy: losing access
  to something removes even its *name* from your history.
- Studio channel only — an embed viewer is not a studio user.

## Verified content — and why it expires

An admin (or owner) can mark a **dashboard** or a **model** as verified: "this is the
number the company stands behind". A widget cannot be verified — it is a cell of a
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
always returns all three keys — an empty section is an empty list, never a missing key.

## API summary

| method | path | role |
| --- | --- | --- |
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
