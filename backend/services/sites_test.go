package services

import (
	"slices"
	"testing"
)

func TestOnlyNamesOfSitesAreAllowed(t *testing.T) {
	want := []string{"https://cdn.example.com", "https://*.example.org", "https://media.example.net:8443"}
	if got := sites("cdn.example.com, https://*.Example.org/ ,media.example.net:8443"); !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if got := sites("*, http://example.com, *.com;script-src *, data:, 'unsafe-inline', example.com/path, localhost"); got != nil {
		t.Errorf("got %v", got)
	}
}

func TestOnlyPagesOfTheSitesAreShown(t *testing.T) {
	settings := &Settings{URL: "https://api.example.com", StudioURL: "https://studio.example.com:8443", Sites: sites("maps.example.org, *.example.com, media.example.net:8443")}
	for address, want := range map[string]bool{
		"https://maps.example.org/a?b={{c}}": true, "https://MAPS.example.org": true, "https://a.b.example.com": true, "https://media.example.net:8443/x": true,
		"http://maps.example.org": false, "https://maps.example.org.evil.test": false, "https://a.maps.example.org": false, "https://example.com": false,
		"https://media.example.net": false, "https://ana@maps.example.org": false, "javascript:alert(1)": false,
		// Ours could read what is around it.
		"https://api.example.com": false, "https://studio.example.com": false,
	} {
		if got := settings.MayShow(address); got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}
