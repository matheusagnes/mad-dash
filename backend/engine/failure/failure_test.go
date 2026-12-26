package failure

import (
	"encoding/json/v2"
	"testing"
)

func TestDetailsLeaveOutWhatIsEmpty(t *testing.T) {
	if details := Details("field", ""); details != nil {
		t.Errorf("got %v, want none", details)
	}
	err := New(UnknownField, "Unknown field 'x'.", Details("field", "x", "suggestion", "", "token", nil, "line", 1))
	got, marshalErr := json.Marshal(err.Details)
	if want := `{"field":"x","token":null,"line":1}`; string(got) != want || marshalErr != nil {
		t.Errorf("got %s, want %s (%v)", got, want, marshalErr)
	}
	if err.Status != 422 || err.Error() != "dataset.unknown_field: Unknown field 'x'." {
		t.Errorf("got %d %v", err.Status, err)
	}
}
