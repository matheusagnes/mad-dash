package conversations

import (
	"embed"
	"slices"
)

// Channels are the subjects of marketing that the assistant knows more of. A conversation keeps
// the one it began with.
var Channels = []string{"traffic", "social", "email"}

//go:embed channels
var guides embed.FS

// about is what to know of a channel, after the instructions.
func about(channel string) string {
	if !slices.Contains(Channels, channel) {
		return ""
	}
	text, err := guides.ReadFile("channels/" + channel + ".md")
	if err != nil {
		panic(err) // each one is in the program, and a test reads them all
	}

	return "\n\n" + string(text)
}
