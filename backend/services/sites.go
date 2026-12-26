package services

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// site has nothing that means something else in the policy of a page.
var site = regexp.MustCompile(`\A(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]([a-z0-9-]*[a-z0-9])?(:\d+)?\z`)

// MayShow tells whether a dashboard may have the page of an address in it. Our own pages would
// be able to read what is around them.
func (s *Settings) MayShow(address string) bool {
	at, err := url.Parse(address)
	if err != nil || at.Scheme != "https" || at.User != nil {
		return false
	}
	for _, own := range []string{s.URL, s.StudioURL, s.AgentsURL} {
		if ours, err := url.Parse(own); err != nil || strings.EqualFold(ours.Hostname(), at.Hostname()) {
			return false
		}
	}
	host := strings.ToLower(at.Host)

	return slices.ContainsFunc(s.Sites, func(site string) bool {
		name := strings.TrimPrefix(site, "https://")
		if part, isAll := strings.CutPrefix(name, "*"); isAll {
			return strings.HasSuffix(host, part)
		}

		return host == name
	})
}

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
