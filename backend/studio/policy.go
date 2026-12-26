package studio

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"app/outside"
	"app/services"
)

// policyOf is what the browser lets a page do. Only our own files run, so that a text of a
// customer that ends up in the page as HTML does nothing. Styles may be in the page, because
// the charts and the SQL editor write theirs in it.
func policyOf(r *http.Request, name string) (string, error) {
	const own = "'self'"
	scripts, styles, frames, connections := own, own+" 'unsafe-inline'", ownPage(r, framed), own
	ancestors := own
	sites := services.From(r.Context()).Settings.Sites
	pictures := strings.Join(append([]string{own, "data:", "blob:"}, sites...), " ")
	if name == home || name == tried {
		frames += " " + ownPage(r, embedded) // the studio shows how it looks in another site
	}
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

	frames = strings.Join(append([]string{frames}, sites...), " ")

	return strings.Join([]string{
		"default-src 'none'",
		"script-src " + scripts,
		"style-src " + styles,
		"img-src " + pictures,
		"media-src 'self' blob:", // the videos of the posts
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

// codePolicy is of the page where the code of a card runs, and of the one that holds it. They have no
// network, and the sandbox gives them an origin of their own, also when somebody opens the address: no
// cookie, no storage and no answer of ours is for them.
func codePolicy(r *http.Request, name string) string {
	policy := []string{
		"sandbox allow-scripts",
		"default-src 'none'",
		"script-src 'unsafe-inline'",
		"style-src 'unsafe-inline'",
		"base-uri 'none'",
		"form-action 'none'",
	}
	if name == framed {
		// The code could take its frame somewhere else, with what it read in the address.
		return strings.Join(append(policy, "frame-src "+ownPage(r, coded)), "; ")
	}

	return strings.Join(append(policy,
		"img-src data: blob:",
		"font-src data:",
		"media-src data: blob:",
		"webrtc 'block'", // not every browser knows it
		// The page itself decides what may become HTML: see createHTML in frontend/public/code.html.
		"require-trusted-types-for 'script'",
		"trusted-types default",
	), "; ")
}

func closed(header http.Header, policy string) {
	header.Set("Content-Security-Policy", policy)
	header.Set("X-DNS-Prefetch-Control", "off")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Permissions-Policy", "accelerometer=(), autoplay=(), camera=(), clipboard-read=(), clipboard-write=(), display-capture=(), "+
		"fullscreen=(), geolocation=(), gyroscope=(), hid=(), identity-credentials-get=(), microphone=(), midi=(), payment=(), "+
		"publickey-credentials-get=(), screen-wake-lock=(), serial=(), usb=(), web-share=(), xr-spatial-tracking=(), "+
		// These send what a page did to others.
		"attribution-reporting=(), browsing-topics=(), join-ad-interest-group=(), private-aggregation=(), run-ad-auction=(), "+
		"shared-storage=(), unload=()")
	header.Set("Cache-Control", "no-cache")
}

// ownPage names one page of ours and no other.
func ownPage(r *http.Request, name string) string {
	var places []string
	hosts := []string{r.Host} // which a proxy in front may have changed
	if address, err := url.Parse(services.From(r.Context()).Settings.StudioURL); err == nil && address.Host != r.Host {
		hosts = append(hosts, address.Host)
	}
	for _, host := range hosts {
		if ownHost.MatchString(host) {
			places = append(places, host+"/"+name)
		}
	}

	return strings.Join(places, " ")
}

var ownHost = regexp.MustCompile(`\A[A-Za-z0-9.-]+(:[0-9]+)?\z`)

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
