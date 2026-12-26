# Accounts: sessions, passwords and sign-ins

What a person does with their own account is in **Settings › Account and sign-in**, whatever their
role. What an administrator sees of the team is in **Settings › Team** and
**Settings › Security**.

This is about the studio. Embeds and public links have credentials of their own, which
expire by themselves ([embedding](embedding.md)), and so have [API keys](api-keys.md) and
the tokens of agents ([MCP](mcp.md)): neither a new password nor ending a session touches them.

The language that somebody picks in the studio is also the one of the emails and of the texts that the
server writes to them (`PUT /api/v1/me/language`). When the organization has a language of its own, what is
made for everybody, like a ready dashboard, is in that one.

An invitation is in the language of its reader when the address has an account already, else in the one of the
organization, else in the one of who invites. An account that a directory (SCIM) creates begins with the one of
the organization.

## Sessions

Every way of signing in makes a session with the same two limits:

- it ends when nobody uses it for `MD_SESSION_IDLE_MINUTES`, seven days by default. A
  dashboard that is open on a screen and refreshes is in use;
- it ends `MD_SESSION_MAX_HOURS` after signing in, thirty days by default.

The limits are read at each request, so a change applies to the sessions that are open. The
last use, the address and the browser of a session are written at most once a minute.

A person sees where their account is open (browser, address, last use) and ends one session
or all the others.

### What an administrator may end

An administrator sees the sessions of a member that reach **their organization**, and ending
one closes that organization only. When the person also works in another one, the same
session goes on there: an administrator of one customer must not interrupt the work of
another. Signing in again opens both, so to keep somebody out, remove them from the members.

When the session reaches nothing else, it is deleted. That is the case for people of one
organization, and for sessions that came from the SAML provider of the organization.

Only an owner sees and ends the sessions of an owner.

### Sessions of your own system

A person who entered [on the word of a system of the organization](host-login.md) has a session that
only works in it. Inside a page it lasts for `MD_HOST_SESSION_TTL` and only reads. In the studio it
is as any other, but nobody asks for a second step: that system answers for who they are.

### Sessions of a SAML provider

The provider of an organization says who anybody is, but only there. A session that it opened
works in that organization, sees the sessions and sign-ins of that organization, and cannot
change the password of the account, which opens the others too.

## Passwords

A new password has at least `MD_PASSWORD_MIN` characters and is not one of the most common,
nor a sequence or a repetition (`MD_PASSWORD_REFUSE_COMMON`). The rule is the same in the
sign-up, in an invitation, when changing it, in the link of an email and in
`mad-dash:password`. The API answers `422` with the rule on the field: `min:8` or `common`.
Changing the rule does not touch the passwords that already exist.

Changing a password asks for the current one, ends the other sessions and tells the person by
email.

### Passwords that expire

`MD_PASSWORD_MAX_DAYS` makes a password that is older only open the page to choose another
one, after the code of the second step if there is one. The new one cannot be the same. It
counts from the last change, and sessions that are open go on until their own limits.

It is **off by default**. People who have to change a password often choose worse ones and
write them down. A second step and the limit of wrong passwords protect more, with less
trouble. Turn it on when an auditor asks for it.

### A forgotten password

The sign-in page sends a link that works once, for one hour. Using it ends every session of
the account. The answer is the same, and takes the same time, whether or not the address has
an account. No link goes to:

- people who only sign in at a provider: they have no password here;
- people who were deactivated.

A server without email (`MAIL_MAILER=log`) cannot send the link, and the page says to talk to
the administrator. Somebody with access to the server runs `mad-dash:password EMAIL`.

## Wrong passwords

After 5 wrong passwords in five minutes the next attempts wait, then after 10 in one hour,
then after 30 in one day. The API answers `429 auth.too_many_attempts` with
`details.retryAfterSeconds`.

They are counted **by address and network together**, so nobody locks somebody else out:
whoever tries from another network only stops that network. A browser where the person already
signed in has a count of its own, which is how they still get in when the attempts come from
the same office. It is recognized by an encrypted cookie that scripts cannot read and that
opens nothing by itself.

`MD_AUTH_PER_MINUTE` also limits each network, whatever the addresses. Behind a proxy, set
`MD_TRUSTED_PROXIES`, or every person has the address of the proxy.

### A captcha

`MD_CAPTCHA_PROVIDER` asks for one in the sign-in, the sign-up and the forgotten password. The
browser of the person then loads a program of that company (Cloudflare or hCaptcha), and the
server confirms each answer with it, without sending the address of the person. When the
service does not answer, nobody signs in with a password until it does, or until it is turned
off.

It is **off by default**: the limits above already stop who guesses, and it is one more thing
between people and their work. It helps an installation that is open to sign-ups and gets
many false ones.

## Two-step sign-in

A person turns it on in **Settings › Account and sign-in**: they scan a QR code with an authenticator
app (any that follows RFC 6238) and type the first code. From then on, signing in with the
password also asks for the code of the moment, and the other sessions of the account end,
because they entered without one.

- The secret is stored encrypted with `APP_KEY`. It is shown only while it is being turned on.
- A code works once, and for 30 seconds more or less than its own, for a phone whose clock is
  a little off. A server with the wrong time refuses every code.
- There are ten **recovery codes** for when the phone is gone. Each one works once and is
  stored as a hash. Asking for new ones ends the old ones.
- Turning it off, or asking for new recovery codes, takes the password and a code.
- After choosing a new password with the link of an email, the code is still asked for: who
  reads the emails is not enough.

Over the API, `POST /api/v1/auth/login` answers `{"data": {"challenge": "..."}}` instead of a
session. `POST /api/v1/auth/login/code` takes it with the `code`, for ten minutes.

Wrong codes have the same limits as wrong passwords, but **for the whole account**: six digits
would not last if each network had a count of its own. Only somebody who knows the password
can use up the attempts. When they do, a browser where the person already signed in with a
code still works.

### Asking everybody for it

An administrator turns on **Require two-step sign-in** in **Settings › Security**, where the
number of members without it is shown. From that moment, whoever signed in with a password and
has none only reaches the page to turn it on. The same goes for the agents (MCP) that they
connected. In another organization that does not ask for it, they work as before.

Whoever signs in at the provider of a company (OIDC or SAML) is not asked for a code here: ask
for it in the provider. With Google, Microsoft, GitHub or LDAP it is asked for here. Whoever has
no password turns it on in the ten minutes after signing in. Embeds, public links, subscriptions and [API keys](api-keys.md) do not go through
sign-in, so nothing changes for them.

### When somebody loses the phone and the codes

An administrator resets it in **Settings › Team**, in the sessions of the member.
The person gets an email, and the history says who did it. It is refused:

- for an owner, unless another owner asks;
- for oneself: that takes the password and a code;
- when the person is also in another organization, whose administrators were not asked.

In those cases, somebody with access to the server runs `mad-dash:reset-second-factor EMAIL`.

## Passkeys

A passkey opens the account with the fingerprint, the face or the code that unlocks a phone,
a computer or a security key, in place of the password. People add theirs in **Settings › Account
and sign-in**, up to 20, and the button shows up on the sign-in page once anybody has one.

- **It is both steps.** Somebody needs the device and what unlocks it, and the device has to
  say that it checked. So no code is asked for, and it is enough where a second step is
  required. An agent of a person with a passkey also works there.
- **It cannot be given to a false page.** The browser only uses it at the address of the studio.
- Adding one takes the password, and the code when two-step sign-in is on. Removing one takes
  nothing, because a lost phone is urgent. Both send an email and stay in the history.
- The password still works. To make it not enough, ask for the second step.
- Changing the password does not remove passkeys. Remove the ones that you do not know. They
  are removed when somebody proves that the address is theirs, and nobody had proved it before.
- People that a directory put here (SCIM, SAML or LDAP) have none, as their company decides how
  they sign in. An organization that is [only entered through the company](#only-through-the-company)
  does not take them either, except from owners.

They need `MD_STUDIO_URL` with a name and `https` (`http://localhost` also works), since browsers
refuse an IP address. **They belong to that name**: when it changes, everybody adds theirs again,
and enters with the password until then.

## The app and its notices

The studio installs as an app from the browser: **Install the app** in **Settings › My account** where
the browser offers it (Chrome and Edge, on Android and on computers), and **Share › Add to Home Screen**
in Safari on an iPhone or iPad. It is the same studio in a window of its own. Nothing is kept in the
device to read without a connection, and opening it again asks for the sign-in when the browser
closed it.

**Notify this device** shows in it, even with the studio closed, the alerts and the digests that the
same person [receives by email](notifications.md#on-the-phone).

- The server needs `https`, and has to reach the service of each browser: `fcm.googleapis.com`,
  `*.push.services.mozilla.com`, `*.push.apple.com` and `*.notify.windows.com`. There is no key to
  configure: it comes from `APP_KEY`. The service carries an encrypted text that it cannot read.
- Signing out, ending the session of the device, and changing the password end its notices. A session
  that is only too old does not: the notices are for whoever does not open the studio every day.
- A person has up to 10 devices, and sees and removes only their own. A browser where somebody else
  signs in stops showing the notices of whoever was there.
- On an iPhone they only work after the studio is on the home screen.
- A public demo and the users of agents have none.

`GET /api/v1/me/devices` lists them, with the key that the browser asks for. `POST` adds the browser of
the session, `PUT /me/devices/{id}` renews it, `POST /me/devices/{id}/test` sends one to try, and
`DELETE /me/devices/{id}` ends it.

## Who may enter an organization

An administrator sets these in **Settings › Security**. They apply at each request, so also to
sessions that are already open. Somebody who is kept out reads why, and still enters their
other organizations.

None of them reaches embeds, public links and subscriptions, which are for people without an
account, nor the directory that comes by SCIM.

### Networks

The organization only opens from the addresses and networks in the list, such as
`203.0.113.7` or `2001:db8::/64`. It goes for everybody, owners too, and for
[API keys](api-keys.md) and agents ([MCP](mcp.md)): add the address of the server that uses a key.

- **You cannot leave yourself out.** A list without the address you are at is refused.
- When the office moves and nobody can enter, somebody with access to the server runs
  `mad-dash:allow-any-address --org acme`.
- **Behind a proxy**, set `MD_TRUSTED_PROXIES` first. Without it everybody has the address of
  the proxy, and allowing it would allow anybody. A header that says another address only
  counts when it comes from a proxy in that list. The screen warns when the address looks like
  one of a proxy.

### Hours

Up to seven periods, each with its days of the week, in the time zone of the organization. One
that ends before it starts ends on the next day. Outside of them the organization is closed,
except for owners, who can correct the hours, and for API keys, which work for a system.

### Only through the company

Turns off the password, passkeys, Google, Microsoft and GitHub for the members of the organization. They
enter with its SAML provider, or with the OIDC provider or the LDAP directory of the installation.

- It needs one of those to be working. If SAML is turned off later, also with
  `mad-dash:sso-disable`, passwords open the organization again.
- **Owners still enter with a password**, or nobody could correct a provider that stopped. Ask
  for the second step, and have few owners.
- An administrator who came with a password cannot turn it on: they would be the first one out.

API keys go on, and so do the agents that members connected. Revoke the ones that should not.

## Who signed in

`Settings › Account and sign-in` shows the sign-ins and the refused attempts of the person, and
`Settings › Security` those of every member, with the browser and the address. An
administrator does not see what a member did before joining, nor the sign-ins at the SAML
provider of another organization. They are kept for `MD_SIGN_IN_RETENTION_DAYS`.
Turning the second step on, off or resetting it is in the same list.

An attempt with an address that nobody has is stored without the address: people type
passwords in the wrong field.

When somebody signs in with a password in a browser and a network that the account had not
used, the person gets an email. The first sign-in of an account does not send one.
