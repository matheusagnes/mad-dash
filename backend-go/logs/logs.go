// Package logs keeps out of the log what is not ours to write there.
package logs

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"go.laravel.com/config"
)

const hidden = "[redacted]"

// Private hides secrets and addresses in every line. Most of them come inside the errors of
// drivers, mail servers and HTTP clients, so looking at each place that logs would not be
// enough. Hosts, codes and statements stay, which have marks where the values were.
func Private(next slog.Handler, _ *config.Env) (slog.Handler, error) { return private{next}, nil }

type private struct{ slog.Handler }

func (p private) Handle(ctx context.Context, record slog.Record) error {
	clean := slog.NewRecord(record.Time, record.Level, text(record.Message), record.PC)
	record.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(attribute(a))

		return true
	})

	return p.Handler.Handle(ctx, clean)
}

func (p private) WithAttrs(attributes []slog.Attr) slog.Handler {
	return private{p.Handler.WithAttrs(all(attributes))}
}

func (p private) WithGroup(name string) slog.Handler { return private{p.Handler.WithGroup(name)} }

var secretName = regexp.MustCompile(`(?i)(^|_)(pass|passwd|password|secret|token|credentials?|authorization|cookie|api_?key|private_?key|ssh_?key|dsn|bindings)($|_)`)

func attribute(a slog.Attr) slog.Attr {
	if secretName.MatchString(a.Key) {
		return slog.String(a.Key, hidden)
	}
	switch value := a.Value.Resolve(); value.Kind() {
	case slog.KindString:
		a.Value = slog.StringValue(text(value.String()))
	case slog.KindGroup:
		a.Value = slog.GroupValue(all(value.Group())...)
	case slog.KindAny:
		a.Value = slog.StringValue(text(fmt.Sprint(value.Any())))
	default:
		a.Value = value
	}

	return a
}

func all(attributes []slog.Attr) []slog.Attr {
	clean := make([]slog.Attr, len(attributes))
	for i, a := range attributes {
		clean[i] = attribute(a)
	}

	return clean
}

var secrets = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/@\s]+@`), "${1}" + hidden + "@"},
	// Parameters of ClickHouse, signed addresses and webhooks have theirs after the mark.
	{regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://[^\s?#"]+)\?[^\s"]*`), "${1}?" + hidden},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[a-z0-9._~+/=-]{8,}`), "${1} " + hidden},
	{regexp.MustCompile(`(?i)\b(pass(?:word|wd)?|secret|token|api[_-]?key|authorization)\b["']?\s*[:=]\s*["']?[^\s,;"'&)]+`), "${1}=" + hidden},
	{regexp.MustCompile(`\beyJ[\w-]{6,}\.[\w-]{6,}\.[\w-]{6,}`), hidden},
	{regexp.MustCompile(`[\p{L}\p{N}._%+-]+@[\p{L}\p{N}.-]+\.\p{L}{2,}`), "[email]"},
}

var long = regexp.MustCompile(`\b[\w-]{40,}\b`)

func text(value string) string {
	for _, secret := range secrets {
		value = secret.pattern.ReplaceAllString(value, secret.replacement)
	}

	return long.ReplaceAllStringFunc(value, func(word string) string {
		if !strings.ContainsAny(word, "0123456789") {
			return word // the name of a function
		}

		return hidden
	})
}
