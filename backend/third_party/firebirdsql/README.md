# firebirdsql, without its tables of errors

A copy of [github.com/nakagami/firebirdsql](https://github.com/nakagami/firebirdsql) v0.9.26, which
is MIT. Four of its files are not: `errmsgs.go`, `fberrcode.go`, `sqlcode_map.go` and
`sqlstate_map.go` come from the sources of Firebird, under the InterBase Public License 1.0. That
one is made from the Mozilla Public License 1.1, and does not go together with the AGPL of mad-dash.

What is different here:

- those four files are not in it, and `codes.go`, which is ours, has the little that the rest needs;
- `wireprotocol.go` writes what the server says about an error after the number of the error, when
  `codes.go` has no text for it;
- `go.mod` has no libraries for tests, and the tests and examples are left out.

To update it, copy the new version, leave out every file with another license in its first lines,
and make the change in `wireprotocol.go` again.
