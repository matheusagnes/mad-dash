# Brand and themes

What an organization shows to others can have its own name, logo, icon, colors and font.

## The brand

**Settings › Appearance**, for owners and admins.

| | Where it is |
|---|---|
| Name | In place of mad-dash: the page to sign in, the studio, the title of the browser and the emails |
| Logo, and one for dark pages | The page to sign in, the studio, public links, emails, dashboards, researches and presentations in PDF, and the [letterheads](reports.md#letterheads) without a logo of their own |
| Icon | The tab of the browser |
| Color | Buttons and highlights in the studio, dashboards, public links, embeds, emails and dashboards, researches and presentations in PDF |
| Font | The studio, dashboards, public links, embeds, everything in PDF, and the pictures of charts in messages |
| Usual theme | Dashboards, public links and embeds that say no other |

What is left empty is the one of the product.

**Emails** have the logo inside, and only a PNG or a JPEG of up to 100 KB: mail programs do not
draw SVG. With any other, the email starts with the name. Invitations, subscriptions and alerts
have the brand of the organization; what is about an account (passwords, codes, sign-ins) has the
one of the page to sign in.

**The page to sign in** opens before anybody says which organization they are of. It has the brand
of the only organization of the installation. When there are more, it has the one named in
[`MD_BRAND_ORGANIZATION`](configuration.md#brand), or none, so that it does not tell a stranger who
uses the installation. The page that asks for the password of a [public link](public-links.md)
has no brand either.

**Embeds** have the colors and the font, and not the logo: the page around them is of the customer.
The same goes for the PDF that somebody takes from an embed.

The file of a presentation looks like the dashboard that it is about, with the theme and the customer of
that dashboard, and the one of a research like the organization.

**A PDF** is always a white page. It takes the highlight of the light mode, or the one of the dark
mode from a theme that is only dark, makes it darker for a text when it could not be read, and
leaves the colors of the page and of the cards behind. The font of the brand has one weight, so there
is no bold, and a letter that it does not have comes in Inter. A font that cannot be used leaves the
file in Manrope, the font of the product, and a warning in the log. So does a brand without a font. The
pictures of the dashboard are in the PDF as large as on the screen, with their texts for who cannot see
them.

A [customer](customers.md) has a logo and a color of its own, which go over these on what is of it.

## Files

Pictures are PNG, JPEG or SVG, and fonts are TTF or OTF, of up to `MD_PICTURE_MAX_KB`. What a file
is comes from its content, and not from its name.

- A PNG or a JPEG is drawn again, which leaves out what cameras write in it, like the place.
- An SVG is written again with only the elements and attributes that draw. Scripts, events,
  addresses of other sites, `foreignObject` and anything that is not known stay out.

Everybody who has the address of a file of the brand can open it, as the page to sign in needs.

## Themes

A theme has a name, and a look for dashboards: colors for light and dark pages (highlight, page,
card and text), round corners, spacing and the colors of the charts. **Settings › Appearance** has them, for owners and admins. The rest of the colors is computed from these.

A theme that people could not read is not saved: texts need a contrast of 4.5 over the card and the
page, and the highlight needs 3. The screen shows the problem while you choose.

The first of these decides how a dashboard looks:

1. the `theme` of the [embed token](embedding.md#1-mint-a-token-server-side), by its name;
2. the theme of the dashboard, chosen in its settings;
3. the usual theme of the organization;
4. the color of the brand.

In an embed token, a name that does not exist is ignored, so a page of a customer never breaks
because somebody renamed a theme. In a dashboard it is refused, and an empty name takes the theme away. The page around an embed still has the last word on light or dark, and on the
highlight (`host:theme`). In the studio, light or dark is the choice of each person, and the theme
gives the colors of that mode. A theme is live: changing it, or choosing another, needs no new version.

## Pictures in a dashboard

**Add › Picture** places one in a dashboard, with a text for who cannot see it and, if you want,
somewhere to go: another dashboard or an `https://` address. Only who sees the dashboard, in what
was published for them, can open the picture. A link to a dashboard that the reader cannot open is
only a picture.

[Solution packages](solution-packages.md) do not carry pictures nor themes.

## API

| Request | Who | |
|---|---|---|
| `GET`, `PUT /api/v1/organizations/current/brand` | admin | `name`, `accent`, `logo`, `logoDark`, `icon`, `font` and `theme`. The files and the theme are ULIDs. What is left out stays, and `null` goes back to the product |
| `POST /api/v1/organizations/current/brand/files` | admin | multipart: `file`, and `kind` `picture` or `font` |
| `GET /api/v1/organizations/current/themes` | editor | |
| `POST …/themes`, `PUT`, `DELETE …/themes/{ulid}` | admin | `name` and `theme` `{mode, light, dark, radius, spacing, palette}` |
| `POST …/themes/check` | admin | the colors that `theme` gives, and what nobody could read |
| `POST /api/v1/organizations/current/pictures` | editor | multipart: `file` |
| `GET /api/v1/dashboards/{ulid}/pictures/{picture}` | who opens it | the twins of visitors are under `/api/public/v1` and `/api/embed/v1` |

An organization has up to 100 themes and 1,000 files. A picture that no dashboard has, not in its
draft, nor in an old version, nor in the trash, is deleted after a day.

Changing the brand or a theme goes to the [audit trail](audit.md), with which parts changed.
