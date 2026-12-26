# Cards of a dashboard

What a card can do that its analysis does not know about. All of it is kept in the layout of the
dashboard, so it goes through draft, publishing and versions like the rest, and works the same in the
studio, in [public links](public-links.md) and in [embeds](embedding.md).

## Another look in one dashboard

The palette on a card changes the title, the chart, the legend, the written values, stacks,
horizontal bars and [one chart for each series](charts.md#one-chart-for-each-series), only there. The
analysis stays as it is in the other dashboards, and an empty choice means "as in the analysis". The
panel offers only what that chart understands: a donut becomes bars, a pie or a funnel, and bars by
series become lines or areas. No other query runs.

## Several analyses in one card

**⋯ › Combine analyses** draws up to four other analyses in the same chart. Numbers go side by side, and
bars and lines share the same labels or dates; when their formats differ, the second one gets an
axis on the right. They may come from different sources. The columns that one
of them has [only in the tooltip](charts.md#columns-only-in-the-tooltip) are there too, with its name.

Each analysis keeps its own permission, its own row and column rules and its own link to the
filters. When somebody may not read one of them, a notice says so and the others stay. When it is the first one, the card says it. A combined card cannot be clicked, because a point would not say of which analysis
it is.

An analysis is in a dashboard once, whether as a card, inside of another one or over a picture.

## Numbers over a picture

In **Add › Picture**, choose analyses that show a number, and click on the picture to place each one.
The position is a share of the picture, so it holds on a phone. A picture with numbers is not a link.
A number that could not be read is a dash.

## Text with tables, code and pictures

The Markdown of a text card has headings, bold, italics, lists, quotes, links, tables, blocks of code,
and [pictures](brand-and-themes.md#pictures-in-a-dashboard) of the organization, written as
`![what it is]` followed by `(picture:<ulid>)`. Pictures of other addresses are not loaded. HTML is never read as
HTML: it is shown as it was typed.

## A page of another site

**Add › Page of another site** shows an `https://` page inside of a card. Only the sites in
[`MD_ALLOWED_SITES`](configuration.md) are accepted, and never the ones of mad-dash itself. The page
runs in a frame with `sandbox`, cannot change the address of the dashboard and is not told where it is.
When a site leaves the list, its cards say that the page cannot be shown, without its address, and
visitors do not have them at all. The
other site also has to accept being in a frame.

## In packages, templates and files

The analyses that are combined in a card go along with it. A [template](templates.md) keeps the pictures too, with
their numbers; [packages](solution-packages.md) and [files](content-as-code.md) have no pictures.

## Scenarios

In the filters of the dashboard, a scenario is a name for values of some filters that go together, such
as "Best case" with a growth of 10 and a margin of 30. The reader chooses it in the filter bar, and all of
those filters change at once; the others stay. Changing one of them by hand leaves the scenario.

Whoever comes by a link or a token is only told about the values of filters that they may change. A
scenario with none of them is not in the list, and a locked filter stays locked.

## In a file

The PDF and the pictures in messages have the look of the card, combined analyses, numbers over
pictures, tables, code and pictures in texts. A page of another site is its title and its address.
The columns that are [only in the tooltip](charts.md#columns-only-in-the-tooltip) are not in the drawing.
