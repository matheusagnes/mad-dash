# Public links

A public link opens what was published of a dashboard, or of one of its cards, to anybody who
has the address. They need no account. To put a dashboard inside your own product, with what
each customer may see, use an [embed](embedding.md).

A [timeline](timelines.md#a-public-link) has one too, with its events.

**Share → Public link** makes it. Editors make them of dashboards where they can open every
card.

## What it opens

- **The whole dashboard**, with its filters.
- **One card**, which says nothing of the dashboard: not its name, not the other cards, not the
  filters that do not reach the card.

There is one link for each, and each has its own choices. It always shows the published
version. When a card leaves the published version, its link stops until it comes back.

## Password

Whoever opens the link types the password before seeing anything, even the name. It is kept as
a hash, so nobody can read it again, only change it or take it away. Changing it closes the
pages that are open. The browser remembers it until the tab is closed, and for 12 hours at most.

Attempts are limited for each address (5 in a minute and 30 in an hour for each link, 30 in a
minute for all links) and for each link (200 wrong ones in an hour, from anywhere).

## Last day

The link works until the end of that day, in the time zone of the organization. After it, it
answers exactly as a link that never existed. Choosing another day opens it again at the same
address.

## Visits

The studio counts the visits and tells when the last one was. A browser counts once a
minute at most (`MD_USAGE_VIEW_DEDUPE_S`), and only when the dashboard got to the screen. The
visits of your own team do not count: a browser where somebody used the studio of the
organization says so to the page. Neither the address nor the browser of a visitor is kept.

## How it looks

The page has the logo, the color and the font of the [brand](brand-and-themes.md), and the theme of
the dashboard. The page that asks for the password has none of them, and is in the font of the product. An
embedded dashboard goes on with the font of the page around it, unless the brand has one.

## What visitors may do

They change filters, sort and read. A click on a number opens what the author marked in the
card, and [nothing else](clicks.md#visitors). **Visitors may download** and the **assistant** are
switches of the link: the second one spends the AI key of the organization. Nobody lets others
download what they may not download themselves.

**Goals of the organization** is another switch, off in a new link. While it is off, a chart that
[uses a goal](goals.md) comes without it, and nothing says that there is one.

No answer has SQL, columns that the dashboard does not show, or the names of connections. While
the [data access rules](studio-row-security.md) are on, a link to data with rules opens nothing.

Making, changing and ending a link goes to the [audit trail](audit.md), without the password.

## API

| Request | |
|---|---|
| `GET /api/v1/dashboards/{ulid}/public-links` | The link of the dashboard and the ones of its cards. `closed` is one that opens nothing now, and comes without its address |
| `POST /api/v1/dashboards/{ulid}/public-link` | Makes one or changes it. `widget`, `password`, `lastDay` (`YYYY-MM-DD`), `downloads`, `goals`, `ai`. What is left out stays as it is, and `null` takes the password or the day away |
| `DELETE /api/v1/dashboards/{ulid}/public-link?widget=` | Ends it for good |

The page of the visitors uses these, without an account:

| Request | |
|---|---|
| `GET /api/public/v1/dashboards/{token}` | What was published. `401 link.password_required` when there is a password |
| `POST /api/public/v1/dashboards/{token}/unlock` | `{"password": "…"}` gives a `key`, for the header `X-Link-Key` of the other requests |
| `POST /api/public/v1/dashboards/{token}/visits` | Counts a visit |
