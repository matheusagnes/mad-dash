package services

import (
	"regexp"
	"strings"
)

// site has nothing that means something else in the policy of a page.
var site = regexp.MustCompile(`\A(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]([a-z0-9-]*[a-z0-9])?(:\d+)?\z`)

// sites reads names such as cdn.example.com, or *.example.com for all of its own. What is not
// one is left out, because a wrong word could open the page to more than was meant.
func sites(written string) []string {
	var allowed []string
	for _, name := range list(written) {
		name = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(name), "https://"), "/")
		if site.MatchString(name) {
			allowed = append(allowed, "https://"+name)
		}
	}

	return allowed
}
