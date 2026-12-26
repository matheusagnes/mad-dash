package transport

import "testing"

// What a server says is never more than what it sends.
func FuzzTheMessagesOfVertica(f *testing.F) {
	f.Add([]byte("\x00\x01\x00\x00\x00\x00a\x00"))
	f.Add([]byte("\x00\x01\x00\x00\x00\x01\x00\x00\x00\x09box\x00\x01\x00\x00\x00\x07"))
	f.Fuzz(func(t *testing.T, sent []byte) {
		verticaColumns(sent)
		verticaParameters(sent)
		verticaError(sent)
	})
}
