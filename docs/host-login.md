# Entering with the login of your own system

Your system already knows who each person is. It signs that in a few lines of JSON, and the
person enters here without another password:

- **inside a page of yours**, in an iframe with the dashboards that the person sees here, their
  folders, files and notices;
- **in the studio**, when you let the system open it.

An [embed token](embedding.md) is for a visitor who is nobody here, and shows one dashboard with
the values that you locked. This is for a **person**: what they see is what the
[groups](access-groups.md), the [data access rules](studio-row-security.md) and their
[customer](customers.md) give them, and nothing in your page changes it.

## 1. Connect the system

An administrator connects it in **Settings › People of your system** and chooses:

| What                              | It lets the people of this system                                                                                  |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| Go through the folders (`browse`) | see the list of dashboards, search and mark favorites. Without it, only the dashboard that the page asks for opens |
| Download files (`downloads`)      | make PDF and spreadsheets of what they see, if they may already download here                                      |
| Get notices (`notices`)           | ask for [a dashboard or a number by email](notifications.md#what-a-reader-asks-for), only to their own address     |
| Ask their own questions (`ask`)   | choose a model and make a table or a chart of it, and keep nothing. Never for the people of a customer             |
| Change dashboards (`edit`)        | [change, publish and create dashboards](#editing-in-your-page), only for who is already an editor here             |
| Adds whoever has no account yet   | enter the first time. A new person only reads                                                                      |
| Opens the studio                  | enter the studio too, with the role that they have here                                                            |

Everything starts turned off, and the server refuses what is not on. The secret is shown once.

> **Keep the secret in your server, never in the page.** Whoever has it says who they are. With
> _Opens the studio_ on, that is anybody of the organization but its owners, **administrators
> too, and without a second step here**. The [security center](operation-center.md#security-center)
> lists the systems that open the studio.
>
> To change a secret, connect the system again, use the new code and secret in your server, and
> delete the old one. Deleting or turning off a system ends the sessions that it opened.

## 2. Sign who the person is

In your server, with the person that **your** session has, and never with what the browser sent.
It is a JWT signed with HS256. In Node, with nothing to install:

```js
import { createHmac, randomUUID } from "node:crypto";

const part = (value) =>
  Buffer.from(JSON.stringify(value)).toString("base64url");

export function signIn(person, audience = "embed") {
  const now = Math.floor(Date.now() / 1000);
  const head = part({
    alg: "HS256",
    typ: "JWT",
    kid: process.env.MAD_DASH_SYSTEM,
  });
  const body = part({
    aud: audience,
    jti: randomUUID(),
    iat: now,
    exp: now + 60,
    email: person.email,
    name: person.name,
    customer: person.company, // only for the people of a customer
    can: ["browse", "downloads"],
  });
  const signature = createHmac("sha256", process.env.MAD_DASH_SECRET)
    .update(`${head}.${body}`)
    .digest("base64url");
  return `${head}.${body}.${signature}`;
}
```

A whole site that does it is in [`examples/own-login`](../examples/own-login/README.md).

In PHP, with `firebase/php-jwt`:

```php
$jwt = JWT::encode([
    'aud' => 'embed', 'jti' => bin2hex(random_bytes(16)), 'iat' => time(), 'exp' => time() + 60,
    'email' => $user->email, 'name' => $user->name, 'can' => ['browse', 'downloads'],
], config('services.mad_dash.secret'), 'HS256', config('services.mad_dash.system'));
```

| Part                 |                                                                                                                                                                         |
| -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `kid`, in the header | the code of the system, that the settings show                                                                                                                          |
| `aud`                | `embed` for a page, `studio` for the studio. One does not work for the other                                                                                            |
| `jti`                | anything that is new each time. A second use is refused                                                                                                                 |
| `iat`, `exp`         | in seconds. At most 5 minutes apart, and the two clocks may differ by 30 seconds                                                                                        |
| `email`              | who it is                                                                                                                                                               |
| `name`               | only used for a new person                                                                                                                                              |
| `customer`           | which [customer](customers.md) the person came for: its `ulid`, or the code that you gave it. The people of a customer need it, and whoever works here may not have it  |
| `can`                | what this session may do, of what the system may. Without it, nothing. For a page only                                                                                  |
| `attributes`         | [what is known about the person](studio-row-security.md) for the data access rules, as `{"region": ["south"]}`. What an administrator or a directory wrote wins over it |

## 3. Inside your page

With the element, and a route of yours that answers `{"jwt": "…"}` for whoever is signed in:

```html
<script src="https://dash.example.com/embed.js" async></script>
<mad-dash-pages
  base-url="https://dash.example.com"
  sign-in-url="/analytics/sign-in"
></mad-dash-pages>
```

The route is asked by `POST`, with the cookies of the page and its CSRF token. The element also
takes `dashboard` (what opens first), `mode` (`light` or `dark`), `locale` and `height`, and
sends the events `load` and `error`.

With the [React SDK](../packages/mad-dash-react/README.md#the-pages-of-a-person):

```tsx
<MadDashPages
  baseUrl="https://dash.example.com"
  signIn={async () =>
    (await fetch("/analytics/sign-in", { method: "POST" })).json()
  }
/>
```

- The page asks again before the session ends (`MD_HOST_SESSION_TTL`, one hour), so that route is
  called many times. Answer with an error when the person is not signed in any more.
- **Allow your site**: `MD_EMBED_ALLOWED_ORIGINS`, or the sites of any dashboard
  ([how](embedding.md#3-allow-your-site)). The list of one dashboard is for its embeds: here the
  person decides what is seen, and not the site.
- Everybody only reads there, administrators and editors too, unless the session has `edit`. The
  assistant and the settings are never in it.
- The colors and the logo are the ones of the [brand](brand-and-themes.md), or of the customer.
  Your page only chooses between light and dark.
- The token of the session stays in the memory of the iframe. Your page never has it.

### Editing in your page

With `ask`, there is a button for a new question. When a session has `ask` and not `browse`, and
you name no dashboard, the page is only the question builder. With `edit`, a dashboard has _Edit_,
and the folders have _New dashboard_. With both, a question goes to a dashboard, and the question
of a card may be changed.

- `edit` gives nobody more than they have: whoever only reads here, and the people of a customer,
  get a session without it. The `can` of the answer and of `GET /api/v1/auth/me` says what is
  really on. Whoever stops being an editor here stops there at the next request.
- An administrator is at most an editor there.
- **There is no SQL there.** Questions are asked of the models and of the saved questions, and not
  of the tables of a database. A card written in SQL is shown on the dashboard, and only changed in
  the studio. A model says its fields and metrics, without its tables, columns, conditions or SQL.
- Whatever decides who sees something is only in the studio: sharing, public links, embed tokens,
  subscriptions of others, moving to another collection, the owner, and deleting. So are the
  connections, the people, the groups and the keys. The server answers 404 to those routes.
- Pictures, small spreadsheets and the cards of [quotes and weather](live-cards.md) are shown there,
  moved and removed, and only made or changed in the studio. So are comments, and a new
  [document](documents.md): one that exists may be edited there.
- Publishing is part of editing: what is published there is what everybody who has the dashboard
  sees, with its public links too, as in the studio.

## 4. In the studio

Sign with `aud: "studio"` and send it as a form, so that it is not in an address:

```html
<form method="post" action="https://dash.example.com/api/v1/auth/host">
  <input type="hidden" name="jwt" value="…" />
  <button>Open the dashboards</button>
</form>
```

The person arrives at the studio already in. The [networks and the hours](accounts.md#networks) of
the organization still hold. An owner never enters this way.

## Who does not enter

The answer is always the same, `401 embed.invalid_token` in a page and `sso.failed` in the studio:
whoever sent it is told nothing. The administrators see the reason of the last refusal in
**Settings › People of your system**:

| Reason                         |                                                                                                                                                |
| ------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `unsigned`                     | the signature is not of the secret. When not even the system is known, nothing is written                                                      |
| `expired`, `too_long`, `clock` | the times of the JWT                                                                                                                           |
| `used`                         | the same `jti` came before                                                                                                                     |
| `incomplete`                   | `jti`, `iat`, `exp` or a valid `email` is missing                                                                                              |
| `not_allowed`                  | another `aud`, something in `can` that the system may not do, or the studio when it does not open it                                           |
| `customer`                     | there is no such customer, it is archived, or the person is not of it                                                                          |
| `unknown`                      | nobody has this address here, and the system does not add people                                                                               |
| `elsewhere`                    | the address already has an account that is not of this organization. Your system does not decide for it: [invite the person](access-groups.md) |
| `refused`                      | an owner, a deactivated person, or somebody who works here sent with a customer                                                                |

A person who was deactivated, or a customer who was archived, is out at once, also in the sessions
that are open.

## API

For administrators, `/api/v1/sso/host-logins`: `GET`, `POST`, and `PUT` and `DELETE` on
`/{ulid}`. The fields are `name`, `enabled`, `addsPeople`, `opensStudio` and `can`. Only the
answer of `POST` has the `secret`. It is not open to [API keys](api-keys.md).

`POST /api/embed/v1/session` with `{"jwt": "…"}` answers `{"token", "expiresAt", "can"}`, for
those who make their own page of it.
