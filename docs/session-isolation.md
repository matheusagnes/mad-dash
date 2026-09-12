# Browser session isolation

Signing out, accepting a new password/registration session or adopting an SSO token
starts a new browser authentication generation. Before the new person can use the
Studio, the application clears query and mutation caches, dashboard filters/drafts,
analysis/model drafts and undo histories, exploration state and assistant state.
The protected route subtree remounts so component-local forms do not carry over.

The tab's exploration question, builder handoff, assistant conversation pointer and
SQL scratch history are removed. Theme, language and other interface preferences
remain. Current query history stays on the server under its existing permissions.
Old SQL history in unowned localStorage is not imported and is removed on a session
transition. Any tab scratch SQL history uses sessionStorage instead.

JSON requests, binary downloads and Studio assistant streams capture the current
generation and receive its cancellation signal. The response/body is checked again
before use. Late successful writes cannot refill a new session's cache; late 401/419
responses cannot sign its user out. Current-session authentication failures still
end that session. An older bootstrap/SSO resolution cannot replace a newer login.
The assistant also checks the generation when applying events, replaying history
and finishing a turn, so old cleanup cannot stop a new person's conversation.

An anonymous deep link can resume after authentication. If an active session ends,
its private route/query string is not forwarded as the next login's destination.
This does not erase URLs from browser history, copied links, previously downloaded
files, other tabs or data already sent to the server. Cancellation is a client
boundary, not proof that a server-side mutation was undone. Embed and public-link
credentials keep their separate transports and authorization scopes.

## Organization selection in one tab

Choosing an organization validates an active membership with `GET /api/v1/auth/me`
and its `X-Organization` header before changing the Studio. The response must
acknowledge that organization as current. A successful change advances the same
generation boundary described above, clears drafts/cache/scratch work and remounts
the protected route subtree. Re-selecting an explicitly selected organization
does not clear its drafts. A rejected selection preserves the existing workspace;
a response from an older login cannot install a selection into a newer session.

The selected ULID is mirrored to `sessionStorage['md.session.organization']`.
JSON requests, binary downloads and Studio assistant streams send it alongside
the session's bearer token. The selection survives a tab reload, while a new login,
logout or SSO token adoption clears it. Existing tabs do not change each other's
selection. Before explicit selection, the account's default supplies the initial
scope. The Studio switcher does not mutate that server-wide default.

Save unfinished edits before switching. Cancellation cannot undo a mutation
already accepted by the server. This browser boundary complements, rather than
replaces, authorization of each request. See [operational monitoring](operational-monitoring.md)
for the partner portfolio, explicit grants and aggregate-data boundary.

## Verification

Regression cases cover cache/store/storage cleanup, delayed JSON success and auth
errors, download completion, bootstrap/SSO races, mutation callbacks, chat errors and
late conversation events. Route tests cover direct links, ended-session redirects
and remounting local form state. A real-browser journey signs two different people
in sequentially without reloading the SPA. It delays the second person's real
list response and verifies that the first person's dashboard cards never appear.

These checks support this browser-session boundary. They do not activate Studio
row restrictions or replace the separate server enforcement/release audit in
[Studio row security](studio-row-security.md).
