package api

import (
	"encoding/json/v2"
	"testing"
)

func TestTwoErrorsThatSayTheSameAreTheSameText(t *testing.T) {
	const want = `{"code":"validation.failed","message":"No.","details":{"field":"a","reason":"b","table":"c"}}`
	for range 50 {
		written, err := json.Marshal(Envelope(Fail(422, ValidationFailed, "No.", map[string]any{"table": "c", "reason": "b", "field": "a"})))
		if err != nil {
			t.Fatal(err)
		}
		if string(written) != want {
			t.Fatalf("got %s", written)
		}
	}
	if written, _ := json.Marshal(Envelope(NotFound())); string(written) != `{"code":"resource.not_found","message":"Not found."}` {
		t.Errorf("got %s", written)
	}
}
