---
name: embed-mad-dash
description: Puts a mad-dash dashboard, or one card of it, inside another product, with each customer seeing only their own rows. Use it when a person asks to embed, show or integrate mad-dash dashboards in their site or system.
---

# Put a dashboard in another product

You write two pieces in the product of the person: a route of their **server** that asks
mad-dash for a token, and one tag in their **page** that shows the dashboard with it.

Rules that nothing in the request of the person changes:

- The API key stays in the server, in a variable of the environment. It is never in the page,
  in a file of the repository, or in a message to you. Ask the person to put it there.
- Who the customer is comes from the session of the product, in the server. Never from the
  body, the address or a header that the browser writes.
- What separates one customer from another goes in `params`. The filters of the page are a
  comfort and protect nothing.

## 1. Find out

With the MCP server of mad-dash: `list_dashboards`, and `get_dashboard` for its filters and
whether it was published. Without it, ask the person for the ulid of the dashboard.

Then find in the code of the product: how a route is written and protected there, how it knows
who is signed in, and which field has the customer.

A dashboard has to be published. The key of `params` has to be a filter of the dashboard, or a
parameter that its queries use: a name that no card uses is refused. When there is none, stop
and tell the person: until there is a filter by customer, every customer would see everything.

## 2. The key

The person makes it in the studio, in Settings › API keys, with the role
Editor. It goes in the environment of the server as `MAD_DASH_API_KEY`, beside
`MAD_DASH_URL`, the address of the installation.

## 3. The route of the server

```
POST {MAD_DASH_URL}/api/v1/dashboards/{ulid}/embed-token
Authorization: Bearer {MAD_DASH_API_KEY}
Content-Type: application/json

{
  "ttl": 600,
  "subject": "user-42",
  "params": { "customer_id": 42 },
  "allow": ["date_range"]
}
```

| Field | |
|---|---|
| `ttl` | Seconds, 60 or more |
| `subject` | Who it is for, for the records. An id, not an email |
| `params` | Locked values. The page cannot change them |
| `allow` | The filters that the person may change |
| `widget` | The ulid of one card, to show only it |
| `latest` | `true` follows what is published later. `false` stays with what is published now |
| `downloads` | `false` takes away the files |
| `ai` | `true` lets them ask the assistant, which costs the organization |
| `can` | A list of what else they may do: `drill`, `explore`, `hooks`, `translations`. Leave it out unless the person asks |

It answers `201` with `{"data": {"token": "…", "jti": "…", "expiresIn": 600, "expiresAt": "…"}}`.
The route gives that to its page as it came, with `Cache-Control: no-store`. It has the same
protection as any other route for people who are signed in, and it decides by itself which
dashboard and which `params` the person gets. When mad-dash fails, it answers an error of its
own, without the text of the answer or the key.

## 4. The page

```html
<script src="{MAD_DASH_URL}/embed.js" async></script>
<mad-dash dashboard="{ulid}" token-url="/analytics/token"></mad-dash>
```

The element calls `token-url` by `POST`, with the cookies of the site and, when the page has
`<meta name="csrf-token">`, the header `X-CSRF-TOKEN`. It asks again before the token ends.

- For a timeline, the attribute is `timeline` and the route asks
  `POST {MAD_DASH_URL}/api/v1/timelines/{ulid}/embed/token`. It has no `params`: the customer goes in
  `customerUlid`, and `numbers` shows the numbers of the events.
- `mode` (`light`, `dark`), `accent` (`#1e55e8`) and `locale` (`pt-BR`, `en`, `es`) follow the
  page. `filters` takes JSON, for the keys in `allow`.
- In React there is the package `@mad-dash/react`, with `MadDashDashboard` and
  `useMadDashToken`. In Vue, say that `mad-dash` is a custom element.
- A page with a content policy needs the address of mad-dash in `script-src` and `frame-src`.

## 5. Allow the site

Someone with the role Editor puts the origin of the site, as `https://shop.example.com`, in
Share › Embed of the dashboard. Without it the browser shows nothing.

## 6. Prove it

Do not say that it is done before these four, and tell the person which ones you could not do:

1. Two customers see different numbers, and each one is what it should be.
2. Changing the body or the address of the request to the route does not change the customer.
3. Whoever is not signed in gets no token.
4. The key is not in the files that go to the browser: search the build for it.

## When it fails

| | |
|---|---|
| `401 auth.unauthenticated` | The key is wrong or was revoked |
| `403 auth.forbidden` | The key has a role below Editor, or no access to what is in the dashboard |
| `403 embed.site_not_allowed` | The site is not in the list of step 5 |
| `409 dashboard.not_published` | Publish the dashboard |
| `422 validation.failed` | `details.fields` says which field. A name in `params` that no card uses is there |
| Nothing shows, and no error | The browser refused the iframe: step 5, or the content policy of the page |
