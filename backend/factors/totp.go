package factors

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

// What every authenticator app takes for granted, so none of it can be chosen.
const (
	period = 30
	digits = 6
	// The clock of a phone may be this many periods off.
	drift = 1
)

var alphabet = base32.StdEncoding.WithPadding(base32.NoPadding)

// Code is the one of RFC 6238 for a period.
func Code(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(step)))
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	number := binary.BigEndian.Uint32(sum[at:]) & 0x7fffffff

	return fmt.Sprintf("%0*d", digits, number%1_000_000)
}

// Step is the period of a moment.
func Step(at time.Time) int64 { return at.Unix() / period }

// step finds the period that a code is of, among the ones after last.
func step(secret []byte, code string, now time.Time, last int64) (int64, bool) {
	found, ok := int64(0), false
	for one := Step(now) - drift; one <= Step(now)+drift; one++ {
		if subtle.ConstantTimeCompare([]byte(Code(secret, one)), []byte(code)) == 1 && one > last {
			found, ok = one, true
		}
	}

	return found, ok
}

// address is what the QR code says to the app.
func address(email, secret string) string {
	return "otpauth://totp/" + url.PathEscape("mad-dash:"+email) + "?" + url.Values{
		"secret": {secret}, "issuer": {"mad-dash"},
	}.Encode()
}
