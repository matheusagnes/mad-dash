# Accounts: sessions, passwords and sign-ins

What a person does with their own account is in **Settings › My account**, whatever their
role. What an administrator sees of the team is in **Settings › Team and access** and
**Settings › Security**.

This is about the studio. Embeds and public links have credentials of their own, which
expire by themselves ([embedding](embedding.md)), and so have [API keys](api-keys.md) and
the tokens of agents ([MCP](mcp.md)): neither a new password nor ending a session touches them.

## Sessions

Every way of signing in (password, OIDC, SAML) makes a session with the same two limits:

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

## Who signed in

`Settings › My account` shows the sign-ins and the refused attempts of the person, and
`Settings › Security` those of every member, with the browser and the address. An
administrator does not see what a member did before joining, nor the sign-ins at the SAML
provider of another organization. They are kept for `MD_SIGN_IN_RETENTION_DAYS`.

An attempt with an address that nobody has is stored without the address: people type
passwords in the wrong field.

When somebody signs in with a password in a browser and a network that the account had not
used, the person gets an email. The first sign-in of an account does not send one.
