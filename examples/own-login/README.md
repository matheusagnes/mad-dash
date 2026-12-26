# Entering with the login of your own site

A site with people of its own. Whoever is signed in there sees their dashboards in a page of it,
with folders, and may open the studio, without another password. It has no dependencies: Node 22.12+.

1. In mad-dash, **Settings › People of your system**, connect a system. Turn on *Go through the
   folders*, and *Opens the studio* only to try that button.
2. Allow the site `http://127.0.0.1:4010` in `MD_EMBED_ALLOWED_ORIGINS`.
3. Start it, with people that your organization has:

```bash
export MAD_DASH_URL=http://localhost:8080
export MAD_DASH_SYSTEM=…   # the code
export MAD_DASH_SECRET=…   # the secret, which stays in this server
export PEOPLE='[{"name":"Pia","email":"pia@example.com","can":["browse"]}]'
node server.mjs
```

For a person of a customer, add `"customer"` with the code that it has in mad-dash.

`sign-in.mjs` is what you take to your server. The rest is a demonstration: its buttons sign in
without a password, and it listens only on this computer. `node --test` tests the signature.

Everything that the signature may say is in [the guide](../../docs/host-login.md).
