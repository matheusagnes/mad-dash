# SAML 2.0 single sign-on and SCIM 2.0 provisioning

For Google, Microsoft, GitHub and LDAP, see [sign-in providers](sign-in-providers.md).

mad-dash speaks three identity protocols:

| Protocol | Scope | Configured in | What it does |
|---|---|---|---|
| **OIDC** | the whole instance | env (`MD_OIDC_*`) | one identity provider, one login button |
| **SAML 2.0** | per organization | Settings › SSO | enterprise login, including IdP-initiated |
| **SCIM 2.0** | per organization | Settings › SSO | the directory creates, updates and **removes** accounts |

SAML answers "can this person sign in". SCIM answers "does this person still
work here". Above roughly 200 seats you want both, and you want the second one
more: an account that keeps working after somebody leaves is the finding an
auditor writes down.

> **You can never be locked out.** Owners sign in with a password whatever state
> a SAML connection is in, so a mistyped certificate cannot lock you out of the
> screen that holds the certificate field. That stays true when an organization
> [only takes members through the company](accounts.md#only-through-the-company). See [Escape hatches](#9-escape-hatches).

### OIDC: what an address gives

The provider in `MD_OIDC_ISSUER` answers for the whole installation: whoever it says owns
an address signs in to the account of that address. So use a provider where people cannot
choose any address they like. An `email_verified` that is not true is refused; a provider
that does not send it is trusted to have checked.

Signing up with a password does not check the address. For that reason, the first time the
provider confirms the address of an existing account, its password and its sessions stop
working: somebody else could have created it. The person signs in through the provider from
then on. An administrator of the server can give them a password again
([Escape hatches](#9-escape-hatches)), and that one stays.

---

## 1. What you paste where

Open **Settings › SSO** as an organization admin. The panel shows four values;
they are also in the SP metadata document, which every major provider can
import instead.

| Field in your IdP | Value |
|---|---|
| Entity ID / Audience URI / Identifier | `{APP_URL}/api/v1/auth/saml/{connection}/metadata` |
| ACS URL / Reply URL / Single sign-on URL | `{APP_URL}/api/v1/auth/saml/{connection}/acs` |
| Metadata file | `{APP_URL}/api/v1/auth/saml/{connection}/metadata` |
| Single logout URL (optional) | `{APP_URL}/api/v1/auth/saml/{connection}/logout` |
| Sign-in URL (for a bookmark or a portal tile) | `{APP_URL}/api/v1/auth/saml/{connection}/login` |
| SCIM base URL | `{APP_URL}/scim/v2` |

`{connection}` is the connection's ULID — it is what lets an IdP-initiated POST,
which carries no session and no header, resolve to exactly one organization.

`APP_URL` **must be your https address.** Every real identity provider refuses a
plain-http reply URL, and the "test connection" panel flags it.

### Attributes mad-dash reads

| Purpose | Default attribute name | Required |
|---|---|---|
| Email | `http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress` | yes — falls back to the `NameID` when it is an email address |
| Display name | `http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name` | no |
| Groups | `http://schemas.microsoft.com/ws/2008/06/identity/claims/groups` | only if you map groups to roles |

All three are editable in the panel, and the short form of a claim URI is
accepted too (`emailaddress` matches the full URI and vice versa).

### Attributes for the data access rules

The [rules about rows](studio-row-security.md) can use what the directory knows about
somebody, such as the code of a seller.

- **SAML**: in **Attributes for the data access rules** of the panel, write the name here
  (`seller_code`) and the name of the attribute in the assertion. They are read at each
  sign-in.
- **SCIM**: the ones of the Enterprise User extension are kept as they come, with these
  names: `employeenumber`, `costcenter`, `organization`, `division`, `department`. Any other
  goes in `urn:ietf:params:scim:schemas:extension:maddash:2.0:User`, by the name that the
  rules use:

  ```json
  "urn:ietf:params:scim:schemas:extension:maddash:2.0:User": { "seller_code": ["17", "24"] }
  ```

  A `PUT` replaces the person, so an attribute that it does not have is forgotten. A `PATCH`
  changes only what it names.

When both have the same attribute, the one of SCIM is used. A value that an administrator
wrote on the member comes before either.

---

## 2. Okta

### SAML

1. **Applications → Create App Integration → SAML 2.0.**
2. *General Settings*: name it "mad-dash".
3. *Configure SAML*:
   - **Single sign-on URL** → the ACS URL above. Leave "Use this for Recipient
     URL and Destination URL" checked.
   - **Audience URI (SP Entity ID)** → the Entity ID above.
   - **Name ID format** → `EmailAddress`.
   - **Application username** → `Email`.
4. *Attribute Statements* — add these three:

   | Name | Name format | Value |
   |---|---|---|
   | `email` | Unspecified | `user.email` |
   | `name` | Unspecified | `user.displayName` |

5. *Group Attribute Statements* (only if you map roles):

   | Name | Name format | Filter |
   |---|---|---|
   | `groups` | Unspecified | Matches regex `.*` (or "Starts with `BI-`") |

6. Finish, then open **Sign On → SAML Setup Instructions** and copy the
   **IdP metadata**.
7. In mad-dash, paste it into *Identity-provider metadata* → **Read metadata**
   → set the attribute names to `email` / `name` / `groups` → **Save
   connection**.
8. **Test connection**, then flip **Enable SAML sign-on**.

### SCIM

1. In the app, **General → App Settings → Provisioning → SCIM**, then
   **Provisioning → Integration → Configure API Integration**.
2. **SCIM connector base URL** → `{APP_URL}/scim/v2`
   **Unique identifier field for users** → `userName`
   **Supported provisioning actions** → Push New Users, Push Profile Updates,
   Push Groups, Deactivate Users (Import is not supported — see
   [Supported vs skipped](#7-supported-vs-skipped)).
   **Authentication Mode** → HTTP Header, with the token you mint in
   Settings › SSO.
3. **To App** → enable Create Users, Update User Attributes, Deactivate Users.
4. **Push Groups** → push the groups you named in the role map.

---

## 3. Microsoft Entra ID (Azure AD)

### SAML

1. **Enterprise applications → New application → Create your own application →
   Integrate any other application you don't find in the gallery.**
2. **Single sign-on → SAML.**
3. *Basic SAML Configuration*:
   - **Identifier (Entity ID)** → the Entity ID above.
   - **Reply URL (Assertion Consumer Service URL)** → the ACS URL above.
   - **Sign on URL** → the Sign-in URL above (needed for SP-initiated login).
4. *Attributes & Claims*: the default `emailaddress` and `name` claims already
   match mad-dash's defaults, so leave them. For roles, **Add a group claim** →
   *Groups assigned to the application*, source attribute **Cloud-only group
   display names** (otherwise Entra sends object GUIDs and your role map has to
   list GUIDs).
5. *SAML Certificates* → download **Federation Metadata XML**.
6. In mad-dash, paste it → **Read metadata** → **Save connection** → **Test
   connection** → **Enable**.

> Entra sends `http://schemas.microsoft.com/ws/2008/06/identity/claims/groups`,
> which is already mad-dash's default groups attribute.

### SCIM

1. **Provisioning → Get started → Mode: Automatic.**
2. **Tenant URL** → `{APP_URL}/scim/v2`
   **Secret Token** → the token from Settings › SSO.
3. **Test Connection**, then **Save**.
4. Under *Mappings*, keep `userName → userPrincipalName` (or `mail` if that is
   the address people use) and keep the `active` mapping — it is what performs
   the deprovisioning.
5. Turn *Provisioning Status* **On**.

---

## 4. Google Workspace

### SAML

1. **Admin console → Apps → Web and mobile apps → Add app → Add custom SAML
   app.**
2. Copy the **SSO URL**, **Entity ID** and **Certificate** from step 2, or
   download the metadata.
3. *Service provider details*:
   - **ACS URL** → the ACS URL above.
   - **Entity ID** → the Entity ID above.
   - **Name ID format** → `EMAIL`, **Name ID** → *Basic Information > Primary
     email*.
4. *Attribute mapping*:

   | Google directory attribute | App attribute |
   |---|---|
   | Primary email | `email` |
   | First name + Last name (or "Display name") | `name` |
   | Department / a custom attribute | `groups` (optional) |

5. Paste the metadata into mad-dash → **Read metadata** → set the attribute
   names → **Save** → **Test** → **Enable**.
6. Grant the app to the right organizational units — Google will not send an
   assertion for users the app is off for.

> Google Workspace does **not** send group memberships in a SAML assertion.
> Use SCIM group push (below) if you want groups to drive roles, or map
> everyone to a default role and adjust individuals in Settings › Team.

### SCIM

Google's built-in "auto-provisioning" targets its own gallery apps. For a
custom app, drive `/scim/v2` from your own directory tooling (the Admin SDK
plus a small script, or an IGA product such as Okta, Entra, JumpCloud or
Rippling that can point at an arbitrary SCIM base URL). The endpoints are the
same either way.

---

## 5. Roles

A role is **derived**, never pushed. SCIM's `roles` attribute is read-only and
a `PATCH` on it is refused with `400 mutability` — a provisioning token must
not be one request away from making an account an admin.

The rules, in order:

1. **`owner` is never assignable.** No group mapping can grant it, and an
   owner's membership is never re-roled by a sync (a mis-mapped group would
   otherwise demote the one person who can fix the mapping).
2. **Conflicts resolve upward, deterministically.** Somebody in both
   `BI-Viewers` (viewer) and `BI-Admins` (admin) gets **admin**. Group names
   are matched case-insensitively, and the answer does not depend on JSON key
   order or on which group synced first.
3. **A membership an admin granted by hand stays theirs.** Memberships carry a
   source — `local`, `saml` or `scim` — and SSO only manages the roles of the
   ones it created. This is what stops a broken group map from silently
   rewriting your team.
4. No matching group → the connection's **default role**.

The Settings › SSO member table shows the source of every membership, which is
how you answer "why does this person have editor?".

### Which accounts a directory may change

An account is one for the whole installation, and a directory answers for one
organization. So:

- `POST /Users` with the address of somebody who already has an account in another
  organization is refused with `409 uniqueness`. Whoever made that account knows its
  password, and may not be the owner of the address. Invite the person: once they
  accept, the directory can put them in groups and take their access away.
- The name and the address of an account only follow the directory that created it, and
  only while no other organization has the person. Otherwise a new name is ignored and a
  new address is refused with `400 mutability`.

The same goes for SAML: signing in creates an account only for an address that no other
organization uses.

### What a SAML session opens

The provider of one organization answers for that organization only. A person who is also
in others does not reach them in a session that came from SAML: the other ones need the
password, the provider of the installation or their own SAML connection.

### Signing out of both

Write the **single logout URL** of the provider in the panel, and the one of mad-dash in the
provider. It is optional, and it goes both ways:

- Who signs out here goes to the provider, which ends its session and those of the other programs.
  Only the sessions that came from that provider do it.
- Who signs out in the provider, or in another program, has the sessions of that sign-in ended here.
  When the provider says which one it was (`SessionIndex`), the others of the person go on. The
  sessions that came from a password go on too.

A request that ends a session has to be signed by the certificate of the connection, and to be
recent. What does not work, and why:

| What | Why |
|---|---|
| An encrypted `NameID` in a request of the provider | refused: turn off its encryption for the logout |
| `ResponseLocation` in the metadata | not read: the answer goes to the same URL |

---

## 6. Deprovisioning

`PATCH {"active": false}` or `DELETE /scim/v2/Users/{id}` both:

- stamp the **membership** as deprovisioned, so `roleIn()` answers null and
  every organization-scoped route stops resolving;
- take away the permissions given to the person and their place in access groups, which
  do not come back with a reactivation;
- set the account-wide deactivation flag once no live membership is left
  anywhere, so password login and any SSO callback refuse them too, and **delete every
  API token** they hold. A person who still works in another organization stays signed in
  there, and only there.

They **never** touch what the person created. Dashboards, models, collections,
subscriptions and saved questions belong to the ORGANIZATION and survive
untouched — HR closing a payroll record is not a reason for a quarterly report
to disappear. `backend/tests/feature/scim_test.go` pins exactly that.

Reactivating (`PATCH {"active": true}`) restores the membership. A `PUT` without `active`
does not. The revoked credentials are not restored — the person signs in again.

**The one refusal:** the last live **owner** of an organization cannot be
deprovisioned (`400 mutability`). A directory that deactivates every account
would otherwise leave a workspace nobody can administer.

---

## 7. Supported vs skipped

### SCIM endpoints

| Endpoint | Methods | Notes |
|---|---|---|
| `/scim/v2/Users` | `GET`, `POST` | filter + pagination |
| `/scim/v2/Users/{id}` | `GET`, `PUT`, `PATCH`, `DELETE` | `id` is the user's ULID |
| `/scim/v2/Groups` | `GET`, `POST` | |
| `/scim/v2/Groups/{id}` | `GET`, `PUT`, `PATCH`, `DELETE` | |
| `/scim/v2/ServiceProviderConfig` | `GET` | |
| `/scim/v2/ResourceTypes`, `/ResourceTypes/{id}` | `GET` | |
| `/scim/v2/Schemas`, `/Schemas/{id}` | `GET` | |

### Implemented

- `ETag` / `meta.version` on every resource, `If-Match` (→ `412`) on writes and
  `If-None-Match` (→ `304`) on reads.
- Pagination: `startIndex` (1-based) and `count`, capped at 200; `count=0`
  returns the total with no resources.
- Filtering: **one** comparison over an allowlisted attribute —
  `userName`, `emails.value`, `externalId`, `displayName`, `id`, `active` for
  Users; `displayName`, `externalId`, `id` for Groups. Operators `eq`, `ne`,
  `co`, `sw`, `ew`, `pr`.
- `PATCH` in all three shapes real clients send: `{op, path, value}`,
  `{op, value: {...}}` (Entra sends no path), and
  `members[value eq "…"]` value paths for group membership. The paths Entra sends by
  default, such as `emails[type eq "work"].value`, work too.
- Bearer-token auth, per organization, hashed at rest, revocable.

### Deliberately not implemented

| Thing | Why |
|---|---|
| `/Bulk` | Advertised as unsupported. Every provisioning client works without it, and it would add a second request-fan-out surface for no behaviour. |
| Sorting (`sortBy`/`sortOrder`) | Advertised as unsupported. No provisioning client depends on ordering. |
| Complex filters (`and`, `or`, `not`, grouping, value paths in `filter`) | Answered with `400 invalidFilter`. A filter evaluated *wrongly* during a deprovisioning sync deactivates the wrong people; refusing is the safe failure. |
| `changePassword` | mad-dash never holds a password for a federated identity. |
| `/Me` | Not part of a provisioning flow. |
| The manager in the Enterprise User extension | Accepted and ignored: nothing here uses it. |
| SCIM **import** (reading users out of mad-dash into the IdP) | The endpoints exist and work; Okta's "Import Users" flow additionally expects sorting and complex filters, so leave import off. |

### Documented deviation

`DELETE /Users/{id}` is a **soft** delete: the membership is deprovisioned and
the resource stays readable with `"active": false`, rather than answering `404`
afterwards. RFC 7644 §3.6 permits a server to remove the resource; we keep it
because the person's dashboards must keep a valid owner, and because an HR
mistake is then one `PATCH` away from being undone. The directory gets what it
asked for either way — the access is gone immediately.

---

## 8. Security model

Everything below is covered by a test named after the attack in
`backend/saml/saml_test.go` or `backend/tests/feature/saml_test.go`, built from a **really signed**
assertion — a self-signed RSA keypair, a real XML-DSig signature — with exactly
one thing broken per test.

| Check | What it stops |
|---|---|
| Assertion (or response) signature verified against the **configured** certificate | A response signed with any key at all. The `KeyInfo` inside the message is never trusted. |
| Unsigned assertion refused | The simplest forgery: a POST anybody can write. |
| Signature located as a **direct child** of the element being verified | Picking up a different element's signature. |
| Exactly one assertion in the document; reference URI must name the verified element's own `ID`; only the bytes that were digested are then read | **Signature wrapping**, in its eight known variants. |
| Algorithm allowlist (RSA-SHA256/384/512, SHA-256/384/512 digests, exclusive c14n and the enveloped-signature transform only) | SHA-1 downgrades, and an **XSLT transform** smuggled into the signature's transform chain. |
| `Destination` must equal the ACS URL | Replaying an assertion minted for another endpoint. |
| `Recipient` on the bearer `SubjectConfirmationData` must be there and equal the ACS URL | Same, at the subject level. |
| `Audience` must include our entity id | Replaying an assertion the same IdP issued to a **different** service provider. |
| `InResponseTo` must match the request that **this browser** made, kept in an encrypted cookie, and must be **absent** for IdP-initiated | Signing somebody in to the account of who sent them the answer; unsolicited responses when they are not allowed. |
| `NotBefore` / `NotOnOrAfter` on both `Conditions` and `SubjectConfirmationData`, with a skew clamped to 300 s | Expired assertions, and a mistyped skew turning a 10-minute assertion into a day-long one. |
| Assertion `ID` remembered single-use for as long as it would be accepted | **Replay** of a captured POST. |
| `Issuer` must equal the configured IdP entity id | An assertion from a different IdP entirely. |
| `Status` must be `Success` | Treating an error response as a login. |
| **No DOCTYPE, no DTD, no external entities, no XSLT**, 1 MiB cap | XXE, parameter-entity XXE, billion-laughs, external DTD fetches. |
| Encrypted assertions are decrypted with the SP private key and the plaintext is **read by the same strict parser** | XXE hidden behind the encryption — anyone can encrypt to our public key, so the plaintext is hostile input. |

Every rejection reaches the browser as the same `sso.failed`. The specific
reason is written to the server log, and shown to an **admin** in the "test
connection" panel — telling an attacker which check refused their assertion is
how a validator gets taken apart.

### Dependency

XML-DSig verification is **not** hand-rolled. It runs on
[`goxmldsig`](https://github.com/russellhaering/goxmldsig), which returns what was signed,
read again from the bytes whose digest was checked. mad-dash reads nothing else of the
answer. `crewjam/saml` was considered and rejected: its clock and its tolerance are global,
and here each organization has its own.

What mad-dash writes itself is policy: which element has to be signed, which certificate
is trusted, which algorithms are accepted, which dates are enforced.

---

## 9. Escape hatches

1. **Password sign-in is never disabled for owners**, whatever state SSO is in. An
   organization may [turn it off](accounts.md#only-through-the-company) for its other
   members, and that stops as soon as it has no provider that works.
2. **From a shell**, when the studio itself is unreachable:

   ```bash
   laravel mad-dash:sso-disable                 # every organization
   laravel mad-dash:sso-disable --org=acme-bi   # one, by its slug
   laravel mad-dash:sso-disable --list          # only show which ones are on
   ```

   The command only ever **removes** a way in — it cannot create a login or
   change a role.

   Whoever has no password that works, because they lost it or because they always
   came through the provider, gets a new one there too:

   ```bash
   laravel mad-dash:password ana@example.com
   ```
3. **The last owner cannot be deprovisioned**, by SCIM or by anything else.

`tests/feature/saml_test.go` pins 1 and 2; `tests/feature/scim_test.go` pins 3.

---

## 10. Troubleshooting

Settings › SSO → **Test connection** runs every static check and names the fix
for each failure. If a real sign-in still fails, copy the base64
`SAMLResponse` your browser posted (network tab, the request to `/acs`) and
paste it into the same dialog — the real validator runs on it and reports the
exact check that refused it.

| Symptom | Usual cause |
|---|---|
| "audience does not include this service provider" | The Audience/Entity ID in your IdP does not match ours byte for byte. |
| "the Response is for another address" | `APP_URL` differs from the host the IdP posts to (often http vs https, or a trailing slash). |
| "is not of the identity provider" | The IdP rotated its signing certificate. Add the new one — both work at once. The end of the message says "Cert is not valid at this time" when the certificate here has expired: import the metadata again. |
| "has expired" | Clock drift beyond the tolerance, or a very short assertion lifetime. |
| "this browser did not start signing in" | Somebody clicked the app tile in the IdP portal. Turn on *Allow provider-initiated sign-in*, or send them to the sign-in URL. |
| "signing in does not add anybody" | SCIM has not created them yet, or their address differs between the two systems. |
| "this address already has an account here" | The person uses mad-dash in another organization, or signed up alone. Invite them once; after they accept, SAML works. |
| The account is deactivated | They were deprovisioned. Reactivate in the directory. |

Configuration reference: [configuration.md](configuration.md#single-sign-on-oidc-saml-scim).
