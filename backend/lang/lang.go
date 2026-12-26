// Package lang holds the translations of what the server writes: emails and messages. The
// English text is the key.
package lang

import "embed"

//go:embed *.json
var Files embed.FS
