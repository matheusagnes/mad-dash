# Integration center

**Settings → Integrations → Integrate into your product** guides editors and
administrators through embedding a published dashboard in a customer portal.

1. Search the paginated dashboard list and select a published dashboard.
2. Select the text parameter identifying the customer. The coverage report
   reads the published widget specifications and frozen model base parameters,
   rather than the current drafts. It names analyses missing that declaration.
3. Enter two distinct customer identifiers that exist in your data. Select the
   theme, accent color and language.
4. Compare the two actual embed sessions. Check every result against data you
   expect for that customer. Theme changes update the existing iframe; language
   changes restart the iframe with the same short-lived session.
5. Download the complete Node + React starter. It contains configuration,
   backend broker, local demo login, frontend, SDK source, lockfile, tests and
   license. Its `.env.example` contains only a placeholder for the API key. No Studio
   credential is copied into the archive.

The example runs on loopback at `http://127.0.0.1:4000`, with a backend on port
4001. Follow its README to configure allowed origins and the server-only API key.
The repository version is in
[`examples/customer-portal`](../examples/customer-portal/README.md).

## What the comparison establishes

`GET /api/v1/dashboards/{ulid}/integration` returns publication number, analysis
names and text-parameter declaration coverage. It returns no SQL, credentials
or results. Both the report and token issuance require access to the published
dashboard, widgets, models and their frozen connection bindings.

`POST /api/v1/dashboards/{ulid}/integration-preview` accepts `parameter`, two
distinct string `values` and the reviewed `version`. It refuses stale versions
and incomplete declaration coverage. It creates two independent, pinned tokens
with locked customer values, empty adjustable-parameter lists and AI disabled.
Their TTL is at most 300 seconds, subject to the installation's configured cap.
The ordinary embed render path merges locked parameters last, overriding
browser-supplied values, and includes resolved parameters in cache keys.

The Studio preview delivers credentials via the SDK's origin-checked
`postMessage` handshake. Tokens stay in memory. Closing or changing customer
configuration removes the iframes and attempts to revoke their tokens. If the
browser closes or the network fails, expiry is the fallback. The comparison
does not renew tokens automatically; start another comparison after expiry.

**Declaration coverage is not proof of row isolation.** Every SQL/model query
must actually use the customer parameter to restrict rows. An unused declared
parameter does not protect anything. The guided flow currently supports text
identifiers; other parameter types remain available through the regular token
API. Automated fixture tests verify actual results for two customer scopes,
request-parameter tampering and repeated cached renders, but cannot prove the
semantics of an arbitrary user query.

## Production integration

The starter's A/B buttons demonstrate local sessions. Replace that login with
your product's authentication and verified customer membership. Reuse the broker
with a server-configured dashboard and customer identifier derived from the
authenticated session; never accept these identifiers or locked parameters from
the request body. The React provider sends an empty POST and the SDK handles
refresh. Remount it when changing authenticated customers.

The local example's logout terminates its broker session and clears the iframe;
already-issued tokens expire within five minutes. Production logout can also
record and revoke token JTIs. Likewise, changing a Studio access grant does not
automatically revoke previous delegations. For origin configuration, token
management and the protocol, see [embedding](embedding.md).
