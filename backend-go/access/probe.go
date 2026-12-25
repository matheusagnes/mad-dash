package access

import (
	"cmp"
	"crypto/subtle"
	"net/netip"
	"strings"

	"go.laravel.com/web"

	"app/services"
)

// MaySeeDetail is for whoever watches the installation: from a trusted address, or with
// the token of the probes. Details name hosts and drivers.
func MaySeeDetail(r *web.Request) bool {
	settings := services.From(r).Settings

	return trusted(r.IP(), settings.TrustedIPs) || presents(r, settings.ProbeToken)
}

// MayReadMetrics is stricter: with a token, being in a trusted network is not enough.
func MayReadMetrics(r *web.Request) bool {
	settings := services.From(r).Settings
	if settings.MetricsToken != "" {
		return presents(r, settings.MetricsToken)
	}

	return trusted(r.IP(), settings.TrustedIPs)
}

func trusted(ip string, ranges []string) bool {
	address, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	address = address.Unmap()
	for _, text := range ranges {
		text = strings.TrimSpace(text)
		if network, err := netip.ParsePrefix(text); err == nil && network.Contains(address) {
			return true
		}
		if one, err := netip.ParseAddr(text); err == nil && one.Unmap() == address {
			return true
		}
	}

	return false
}

func presents(r *web.Request, token string) bool {
	presented := cmp.Or(r.BearerToken(), r.Header.Get("X-Md-Probe-Token"))

	return token != "" && subtle.ConstantTimeCompare([]byte(presented), []byte(token)) == 1
}
