# Signing in with Google, Microsoft, GitHub or LDAP

These are of the whole installation, and are set in the environment of the server. For the
identity provider of a company, prefer OIDC or SAML ([sso-saml-scim.md](sso-saml-scim.md)):
there the company decides who enters and what is asked of them.

## Google, Microsoft and GitHub

Register an application at the provider, with this callback:

| Provider | Where | Callback |
|---|---|---|
| Google | Google Cloud, APIs & Services, Credentials, OAuth client of the type *Web application* | `{APP_URL}/api/v1/auth/social/google/callback` |
| Microsoft | Microsoft Entra ID, App registrations | `{APP_URL}/api/v1/auth/social/microsoft/callback` |
| GitHub | Settings, Developer settings, OAuth Apps | `{APP_URL}/api/v1/auth/social/github/callback` |

Set the id and the secret, and the button shows up on the sign-in page:

```ini
GOOGLE_CLIENT_ID=...
GOOGLE_CLIENT_SECRET=...
MICROSOFT_CLIENT_ID=...
MICROSOFT_CLIENT_SECRET=...
MICROSOFT_TENANT=common
GITHUB_CLIENT_ID=...
GITHUB_CLIENT_SECRET=...
```

### Who enters

The first time, the person is found by their email address, which only counts when the
provider says that it checked it. From then on they are found by their id at the provider, so
a new address there changes nothing here.

- **A stranger gets no account.** Whoever is not here and was not invited reads that they need
  an invitation. `MD_SOCIAL_SIGN_UP=true` gives them an account and an organization of their
  own, never a place in yours.
- **An invitation** that is waiting for the address is accepted by signing in.
- **People that a directory put here** (SCIM, SAML or LDAP) are refused: their company decides
  how they sign in, and a personal account would go around it.
- An account whose address nobody had checked loses its password and its sessions, as with
  [OIDC](sso-saml-scim.md#oidc-what-an-address-gives).
- [Two-step sign-in](accounts.md#two-step-sign-in) is asked for as after a password, since
  nobody here knows what the account at the provider asks.

### Turning one off

**Settings › My account › Sign in with another account** shows which of them open the account, and
with which address there. Whoever unlinks one:

- cannot enter with it any more, neither with the same account there nor with another of the same
  address, until they allow it again, which asks for the password and the code as adding a
  [passkey](accounts.md#passkeys) does;
- ends the sessions that it opened, but for the one they are in;
- cannot unlink the last way in: without a password, a passkey or another linked account it is
  refused.

The person gets an email when an account is linked to theirs, unlinked or allowed again, and each
one is in the [sign-in history](accounts.md#who-signed-in).

Microsoft only says that an address was checked when the application has the optional claim
`xms_edov`. Add it to the ID token in *Token configuration*, or everybody reads that their
address is not confirmed.

## LDAP and Active Directory

People type the email address and the password of the directory in the usual form. Nothing is
copied: the directory is asked each time, and the password is not stored.

```ini
MD_LDAP_URL=ldaps://directory.example.com
MD_LDAP_BIND_DN=cn=mad-dash,ou=services,dc=example,dc=com
MD_LDAP_BIND_PASSWORD=...
MD_LDAP_BASE_DN=dc=example,dc=com
MD_LDAP_ORGANIZATION=acme
MD_LDAP_GROUP_ROLES=BI Admins=admin; Analysts=editor; Sales=viewer
```

`MD_LDAP_BIND_DN` is an account that may only read. The server does not start with settings
that cannot work, such as a map without any role.

- **The connection is encrypted.** With `ldap://`, turn on `MD_LDAP_STARTTLS`. Without either,
  the server refuses to start, because the passwords would travel in the clear.
- **One organization.** The people enter the one whose slug is in `MD_LDAP_ORGANIZATION`, and
  are added to it the first time.
- **Groups give the role**, and the highest one wins. Write the name, or the whole DN when two
  groups have the same name. No group gives the ownership. The role is read again at each
  sign-in. Somebody without any of the groups does not enter, unless `MD_LDAP_DEFAULT_ROLE`
  says what they are.
- **Members that somebody invited** keep the role they have here, and may use either password.
- **An account of another organization** has to be invited, as with SAML.
- **The address must not be up to the person.** Whoever can write another address in their own
  entry becomes that person here.
- Wrong passwords are [counted here](accounts.md#wrong-passwords) before the directory is
  asked: five in five minutes from each network. If the directory locks accounts, let it take
  more than that, or somebody could lock a person out from here.
- When the directory does not answer, passwords of here still work. Keep an owner with one.

### Who leaves the company

Every hour the directory is asked again about the people that it put here:

- Whoever is not in it any more, was turned off (`userAccountControl` of Active Directory,
  `nsAccountLock` of 389 and FreeIPA) or is in none of the groups with access **loses the
  access**: their sessions, groups and permissions here end. What they made stays, since it is of
  the organization.
- The role and the [attributes](studio-row-security.md) of the others follow the directory.
- Whoever comes back has the access again, at the next hour or sign-in, without the permissions of
  before. An access that somebody of here took away does not come back like this.

Owners, and members that somebody invited, are not touched: their access is given and taken away
here. A person whose address changes in the directory is somebody new here.

**When the directory does not answer, nobody loses anything.** Nothing changes either when more
than 5 people, and more than one in five of those who came from the directory, would lose the access
at once: that looks like a moved branch or a renamed group. Owners and administrators get an email,
at most once a day. If those people did leave, whoever takes care of the server runs:

```bash
mad-dash mad-dash:check-directory --all
```

It needs the [scheduler](self-hosting.md#scheduled-tasks). An hour is too long for somebody who has
to be out now: [end their sessions](accounts.md#what-an-administrator-may-end) and remove them.

### Active Directory

The defaults work for people that have the `mail` attribute. To also accept the
`userPrincipalName`:

```ini
MD_LDAP_USER_FILTER=(&(objectClass=user)(|(mail={login})(userPrincipalName={login})))
```

`memberOf` only has the groups that the person is directly in. For groups inside of groups,
search for them:

```ini
MD_LDAP_GROUP_BASE_DN=dc=example,dc=com
MD_LDAP_GROUP_FILTER=(member:1.2.840.113556.1.4.1941:={dn})
```

### OpenLDAP

Many servers do not have `memberOf`. Set `MD_LDAP_GROUP_BASE_DN` to where the groups are: those
with the person in `member` or `uniqueMember` are found.
