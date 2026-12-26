package factors

import (
	"testing"
	"time"
)

// The values of RFC 6238, appendix B, with the six digits that the apps show.
func TestCodesAreTheOnesOfTheStandard(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := Code(secret, Step(time.Unix(at, 0))); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}

func TestACodeWorksOnePeriodAroundItsOwn(t *testing.T) {
	secret, now := []byte("12345678901234567890"), time.Unix(1234567890, 0)
	for off := int64(-2); off <= 2; off++ {
		_, ok := step(secret, Code(secret, Step(now)+off), now, 0)
		if want := off >= -1 && off <= 1; ok != want {
			t.Errorf("%d periods off: %t", off, ok)
		}
	}
	if _, ok := step(secret, Code(secret, Step(now)), now, Step(now)); ok {
		t.Error("a code of a period that was used works again")
	}
}
