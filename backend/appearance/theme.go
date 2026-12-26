package appearance

import (
	"fmt"

	"app/engine/look"
	"app/input"
)

// ThemeFields are the rules of a theme that somebody sent, under the name theme.
func ThemeFields() []input.Field {
	fields := []input.Field{
		input.F("theme", "required|array"),
		input.F("theme.mode", "sometimes", input.In(look.Modes...)),
		input.F("theme.radius", fmt.Sprintf("sometimes|nullable|integer|min:0|max:%d", look.MaxRadius)),
		input.F("theme.spacing", "sometimes|nullable", input.In(look.Spacings...)),
		input.F("theme.palette", fmt.Sprintf("sometimes|nullable|array|max:%d", look.MaxPalette)),
		input.F("theme.palette.*", "string", input.Matching(look.IsColor)),
	}
	for _, mode := range []string{"theme.light", "theme.dark"} {
		fields = append(fields, input.F(mode, "sometimes|nullable|array"))
		for _, name := range []string{".accent", ".page", ".card", ".text"} {
			fields = append(fields, input.F(mode+name, "sometimes|nullable|string", input.Matching(ColorOrNone)))
		}
	}

	return fields
}

// ThemeIn reads what ThemeFields allowed.
func ThemeIn(data input.Data) look.Theme {
	colors := func(mode string) look.Colors {
		return look.Colors{
			Accent: data.String(mode + ".accent"), Page: data.String(mode + ".page"),
			Card: data.String(mode + ".card"), Text: data.String(mode + ".text"),
		}
	}
	theme := look.Theme{
		Mode: data.String("theme.mode"), Light: colors("theme.light"), Dark: colors("theme.dark"),
		Spacing: data.String("theme.spacing"), Palette: data.Strings("theme.palette"),
	}
	if theme.Mode == "" {
		theme.Mode = look.Auto
	}
	if radius := data.IntOrNil("theme.radius"); radius != nil {
		theme.Radius = new(int(*radius))
	}

	return theme
}

func ColorOrNone(text string) bool { return text == "" || look.IsColor(text) }
