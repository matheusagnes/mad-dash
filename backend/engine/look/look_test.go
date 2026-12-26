package look

import (
	"math"
	"testing"
)

func TestContrastIsTheOneOfTheNorm(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want float64
	}{{"#000000", "#ffffff", 21}, {"#ffffff", "#ffffff", 1}, {"#777777", "#ffffff", 4.48}, {"#ff0000", "#ffffff", 4.0}} {
		if got := Contrast(c.a, c.b); math.Abs(got-c.want) > 0.01 {
			t.Errorf("%s on %s: got %.3f, want %.2f", c.a, c.b, got, c.want)
		}
		if Contrast(c.a, c.b) != Contrast(c.b, c.a) {
			t.Errorf("%s and %s depend on the order", c.a, c.b)
		}
	}
}

func TestAThemeWithNothingIsTheProduct(t *testing.T) {
	look, problems := Theme{}.Resolve()
	if len(problems) != 0 || look.Mode != Auto {
		t.Fatalf("got %+v and %v", look, problems)
	}
	want := ours[Light]
	want.Strong, want.OnAccent = "#1e55e8", "#ffffff"
	if look.Light != want {
		t.Errorf("got %+v, want %+v", look.Light, want)
	}
	if look.Dark.Muted != ours[Dark].Muted || look.Dark.OnAccent != "#000000" {
		t.Errorf("got %+v", look.Dark)
	}
}

func TestEverythingIsReadableWhateverWasChosen(t *testing.T) {
	for name, theme := range map[string]Theme{
		"yellow":        {Light: Colors{Accent: "#8a6d00"}},
		"black cards":   {Light: Colors{Card: "#101010", Text: "#f5f5f5", Accent: "#ff9900"}},
		"sand":          {Light: Colors{Page: "#f4ead5", Card: "#fffaf0", Text: "#3b2f1e", Accent: "#8c3b1f"}},
		"barely there":  {Light: Colors{Card: "#ffffff", Text: "#767676", Accent: "#1e55e8"}},
		"only the page": {Light: Colors{Page: "#e8eef9"}, Dark: Colors{Page: "#0b0f17"}},
	} {
		look, problems := theme.Resolve()
		if len(problems) != 0 {
			t.Errorf("%s: %v", name, problems)
		}
		for mode, s := range map[string]Shades{Light: look.Light, Dark: look.Dark} {
			for what, color := range map[string]string{"ink": s.Ink, "ink2": s.Ink2, "muted": s.Muted, "strong": s.Strong, "pos": s.Positive, "warn": s.Warning, "neg": s.Negative} {
				if got := Contrast(color, s.Surface); got < text {
					t.Errorf("%s: %s in %s has %.2f", name, what, mode, got)
				}
			}
			if got := Contrast(s.OnAccent, s.Accent); got < text {
				t.Errorf("%s: a text on the accent in %s has %.2f", name, mode, got)
			}
		}
	}
}

func TestWhatNobodyCouldReadIsTold(t *testing.T) {
	_, problems := Theme{Light: Colors{Accent: "#ffff00", Text: "#999999"}, Dark: Colors{Page: "#ffffff"}}.Resolve()
	told := map[string]bool{}
	for _, p := range problems {
		told[p.Mode+" "+p.What+" on "+p.On] = true
		if p.Ratio >= p.Needs {
			t.Errorf("%+v is no problem", p)
		}
	}
	for _, want := range []string{"light text on card", "light text on page", "light accent on card", "light accent on page", "dark text on page"} {
		if !told[want] {
			t.Errorf("nothing says %q: %v", want, problems)
		}
	}
	if told["dark text on card"] {
		t.Error("the cards were fine")
	}
}

func TestAPageIsWhiteWhateverTheThemeIs(t *testing.T) {
	for name, theme := range map[string]Theme{
		"a light accent":  {Mode: Light, Light: Colors{Accent: "#ffee00"}},
		"on a dark card":  {Mode: Light, Light: Colors{Accent: "#ffee00", Card: "#101010", Text: "#ffffff"}},
		"of the dark one": {Mode: Dark, Dark: Colors{Accent: "#ffee00"}},
	} {
		all, _ := theme.Resolve()
		accent, text := all.OnPaper()
		if accent != "#ffee00" || Contrast(text, "#ffffff") < 4.5 {
			t.Errorf("%s: got %s, and %s for a text", name, accent, text)
		}
	}
}

func TestOnlyColorsAreColors(t *testing.T) {
	for _, wrong := range []string{"", "#fff", "red", "#12345g", "#1234567", "#123456;", "#123456\n", "url(#a)"} {
		if IsColor(wrong) {
			t.Errorf("%q is taken as a color", wrong)
		}
		if look, _ := (Theme{Light: Colors{Card: wrong}}).Resolve(); look.Light.Surface != "#ffffff" {
			t.Errorf("%q is in the page", wrong)
		}
	}
}
