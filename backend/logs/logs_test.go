package logs

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestTheLogHasNoSecrets(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.c2lnbmF0dXJlLW9m"
	for _, line := range []struct{ said, secret, stays string }{
		{`duplicate key (SQLSTATE 23505): Key (email)=(ana@acme.com) already exists.`, "ana@acme", "SQLSTATE 23505"},
		{`Post "http://ch.internal:8123/?param_who=ana%40acme.com&x=1": connection refused`, "param_who", "ch.internal:8123"},
		{`cannot reach postgres://analytics:s3cr3t@db.internal:5432/sales`, "s3cr3t", "db.internal:5432/sales"},
		{`refused with Authorization: Bearer abcdef123456`, "abcdef123456", "refused with"},
		{`{"password":"hunter2","host":"db"}`, "hunter2", `"host":"db"`},
		{"the token " + jwt + " has expired", jwt[:20], "has expired"},
		{"md_" + strings.Repeat("a1", 24) + " was not found", "a1a1", "was not found"},
		{"550 no mailbox for joão@exemplo.com.br", "joão", "550 no mailbox"},
	} {
		var out bytes.Buffer
		handler, _ := Private(slog.NewTextHandler(&out, nil), nil)
		log := slog.New(handler)
		log.Error(line.said)
		log.Error("x", "error", errors.New(line.said))
		log.With("error", line.said).Error("x", slog.Group("of", "error", line.said))
		if strings.Contains(out.String(), line.secret) {
			t.Errorf("%s has %q", out.String(), line.secret)
		}
		if got := strings.Count(strings.ReplaceAll(out.String(), `\"`, `"`), line.stays); got != 4 {
			t.Errorf("%s has %q %d times", out.String(), line.stays, got)
		}
	}
}

func TestWhatHasTheNameOfASecretIsNotWritten(t *testing.T) {
	var out bytes.Buffer
	handler, _ := Private(slog.NewTextHandler(&out, nil), nil)
	slog.New(handler).Info("saved", "ssh_password", "hunter2", "api_key", 42, "tokens", 7, "id", 3,
		"function", "handlers.TestAFunctionWithAVeryLongNameThatNobodyWouldEverWrite")
	want := "ssh_password=[redacted] api_key=[redacted] tokens=7 id=3 function=handlers.TestAFunctionWithAVeryLongNameThatNobodyWouldEverWrite\n"
	if !strings.HasSuffix(out.String(), want) {
		t.Error(out.String())
	}
}
