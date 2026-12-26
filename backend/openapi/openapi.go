// Package openapi has the description of the public API, for people and for generators of
// clients. It is made of the source by the tests in tests/openapi, which fail when a route or
// a field is not in it.
package openapi

import _ "embed"

//go:embed openapi.json
var Document []byte
