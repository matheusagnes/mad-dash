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
