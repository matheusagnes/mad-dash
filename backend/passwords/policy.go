// Package passwords decides what a password may be, and lets people choose a new one.
package passwords

import (
	"context"
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"app/input"
	"app/services"
)

// Rules are what a field with a new password takes.
func Rules(ctx context.Context) []any {
	policy := services.From(ctx).Settings.Passwords
	rules := []any{"required|string|min:" + strconv.Itoa(policy.Min)}
	if policy.RefuseCommon {
		rules = append(rules, input.Rule{Name: "common", Check: func(_ context.Context, value any) (bool, error) {
			text, _ := value.(string)

			return !common(text), nil
		}})
	}

	return rules
}

// Problem says why a password is refused, or "", for who is not filling in a form.
func Problem(ctx context.Context, password string) string {
	policy := services.From(ctx).Settings.Passwords
	switch {
	case utf8.RuneCountInString(password) < policy.Min:
		return "a password has at least " + strconv.Itoa(policy.Min) + " characters"
	case policy.RefuseCommon && common(password):
		return "this password is one of the first that somebody would try"
	}

	return ""
}

//go:embed common.txt
var list string

var words = func() map[string]bool {
	known := map[string]bool{}
	for word := range strings.Lines(list) {
		known[strings.TrimSpace(word)] = true
	}

	return known
}()

// rows are what fingers do without thinking.
var rows = []string{"01234567890", "09876543210", "abcdefghijklmnopqrstuvwxyz", "qwertyuiopasdfghjklzxcvbnm", "1q2w3e4r5t6y7u8i9o0p", "1qaz2wsx3edc4rfv5tgb", "qazwsxedcrfvtgb"}

var plain = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")

// most is how many digits and signs around a common word do not make it another one:
// "Senha@2026".
const most = 6

// common tells whether a password is one of the first that somebody would try: a word of
// the list with what people add to it, one thing repeated, or a row of the keyboard.
func common(password string) bool {
	text := strings.ToLower(password)
	for _, row := range rows {
		if strings.Contains(row, once(text)) {
			return true
		}
	}
	word := strings.TrimFunc(text, func(r rune) bool { return !unicode.IsLetter(r) })
	if utf8.RuneCountInString(text)-utf8.RuneCountInString(word) > most {
		return word == ""
	}
	// Written with numbers, the edges of the word may be the ones that were cut.
	for _, one := range []string{word, plain.Replace(word), plain.Replace(text), plain.Replace(strings.TrimRight(text, "0123456789!@#$%&*._-"))} {
		if words[once(one)] {
			return true
		}
	}

	return false
}

// once gives "abc" for "abcabcabc".
func once(text string) string {
	letters := []rune(text)
	for size := 1; size <= len(letters)/2; size++ {
		if len(letters)%size == 0 && slices.Equal(letters[size:], letters[:len(letters)-size]) {
			return string(letters[:size])
		}
	}

	return text
}
