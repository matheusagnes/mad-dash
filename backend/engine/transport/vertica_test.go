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

func TestAValueThatIsOnlyAskedForHasAType(t *testing.T) {
	for query, want := range map[string]string{
		"SELECT 1 WHERE (? IS NULL OR a = ?) AND ? is not null":  "SELECT 1 WHERE (cast(? as varchar(65000)) IS NULL OR a = ?) AND cast(? as varchar(65000)) is not null",
		"SELECT '? is null', a -- ? is null\nFROM t WHERE b = ?": "SELECT '? is null', a -- ? is null\nFROM t WHERE b = ?",
	} {
		if got, err := verticaTyped(query); err != nil || got != want {
			t.Errorf("%s, %v\nwant %s", got, err, want)
		}
	}
}
