package notify

import (
	"crypto/ecdh"
	"encoding/base64"
	"testing"
)

// The example of RFC 8291, section 5.
func TestANoticeIsSealedAsTheBrowsersOpenIt(t *testing.T) {
	bytes := func(text string) []byte {
		t.Helper()
		decoded, err := base64.RawURLEncoding.DecodeString(text)
		if err != nil {
			t.Fatal(err)
		}

		return decoded
	}
	once, err := ecdh.P256().NewPrivateKey(bytes("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	device := Device{
		Key:  "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		Auth: "BTBZMqHH6r4Tts7J_aSIgg",
	}
	sealed, err := device.seal([]byte("When I grow up, I want to be a watermelon"), once, bytes("DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := base64.RawURLEncoding.EncodeToString(sealed); got != want {
		t.Errorf("sealed as\n%s\nand not\n%s", got, want)
	}
}

func TestOnlyTheServicesOfTheBrowsersAreCalled(t *testing.T) {
	const key, auth = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", "BTBZMqHH6r4Tts7J_aSIgg"
	for address, isKnown := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                    true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":     true,
		"https://web.push.apple.com/abc":                             true,
		"https://wns2-par02p.notify.windows.com/w/?token=abc":        true,
		"http://fcm.googleapis.com/fcm/send/abc":                     false,
		"https://fcm.googleapis.com:8443/fcm/send/abc":               false,
		"https://fcm.googleapis.com.example.com/abc":                 false,
		"https://evilfcm.googleapis.com/abc":                         false,
		"https://fcm.googleapis.com@169.254.169.254/latest":          false,
		"https://169.254.169.254/latest/meta-data":                   false,
		"https://example.com/?https://updates.push.services.mozilla": false,
	} {
		if err := (Device{address, key, auth}).Validate(); (err == nil) != isKnown {
			t.Errorf("%s: %v", address, err)
		}
	}
	for _, broken := range []Device{{"https://web.push.apple.com/a", "AAAA", auth}, {"https://web.push.apple.com/a", key, "AAAA"}} {
		if broken.Validate() == nil {
			t.Errorf("%+v is taken", broken)
		}
	}
}
