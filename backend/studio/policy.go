package studio

import (
	"net/http"
	"net/url"
	"strings"

	"app/outside"
	"app/services"
)

// policyOf is what the browser lets a page do. Only our own files run, so that a text of a
// customer that ends up in the page as HTML does nothing. Styles may be in the page, because
// the charts and the SQL editor write theirs in it.
func policyOf(r *http.Request, name string) (string, error) {
	const own = "'self'"
	scripts, styles, frames, connections := own, own+" 'unsafe-inline'", own, own
	ancestors := own
	sites := services.From(r.Context()).Settings.Sites
	pictures := strings.Join(append([]string{own, "data:", "blob:"}, sites...), " ")
	frames = strings.Join(append([]string{frames}, sites...), " ")
	if name == home {
		// Whoever signs in may have to answer a captcha, which is of another company.
		for _, origin := range services.From(r.Context()).Settings.Captcha.Origins() {
			scripts, styles, frames, connections = scripts+" "+origin, styles+" "+origin, frames+" "+origin, connections+" "+origin
		}
	} else {
		hosts, err := outside.Hosts(r.Context(), host(r))
		if err != nil {
			return "", err
		}
		for _, origin := range hosts {
			ancestors += " " + origin
		}
	}

	return strings.Join([]string{
		"default-src 'none'",
		"script-src " + scripts,
		"style-src " + styles,
		"img-src " + pictures,
		"media-src blob:", // the videos of the posts, which only open with the session
		"font-src 'self'",
		"connect-src " + connections,
		"worker-src 'self'",
		"manifest-src 'self'",
		"frame-src " + frames,
		"base-uri 'none'",
		"form-action 'self'",
		"frame-ancestors " + ancestors,
	}, "; "), nil
}

// host is the site that shows the page, as its address says or, without it, as the browser does.
func host(r *http.Request) string {
	if named := r.URL.Query().Get("host"); named != "" {
		return named
	}
	from, err := url.Parse(r.Referer())
	if err != nil {
		return ""
	}

	return from.Scheme + "://" + from.Host
}
