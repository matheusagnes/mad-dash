package network

import "net/netip"

func prefixes(texts ...string) []netip.Prefix {
	list := make([]netip.Prefix, len(texts))
	for i, text := range texts {
		list[i] = netip.MustParsePrefix(text)
	}

	return list
}

var (
	// metadata answers with the credentials of the machine to whoever asks from it.
	metadata = prefixes(
		"169.254.169.254/32", "fd00:ec2::254/128", "fd20:ce::254/128", // most clouds
		"169.254.170.2/32", "169.254.170.23/32", "fd00:ec2::23/128", // AWS containers
		"168.63.129.16/32",   // Azure
		"100.100.100.200/32", // Alibaba
		"192.0.0.192/32",     // Oracle
	)

	// reserved is what netip does not already tell apart.
	reserved = prefixes(
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
	)

	// global is all of IPv6 that is given out.
	global = netip.MustParsePrefix("2000::/3")

	// translated carries an IPv4 address in its last four bytes, for networks that only
	// have IPv6.
	translated = netip.MustParsePrefix("64:ff9b::/96")
)

// actual is the address the packets go to.
func actual(ip netip.Addr) netip.Addr {
	ip = ip.Unmap().WithZone("")
	if translated.Contains(ip) {
		bytes := ip.As16()
		ip = netip.AddrFrom4([4]byte(bytes[12:]))
	}

	return ip
}

func isMetadata(ip netip.Addr) bool { return within(metadata, actual(ip)) }

func isPrivate(ip netip.Addr) bool {
	ip = actual(ip)

	return !ip.IsGlobalUnicast() || ip.IsPrivate() || within(reserved, ip) || ip.Is6() && !global.Contains(ip)
}

func within(list []netip.Prefix, ip netip.Addr) bool {
	for _, prefix := range list {
		if prefix.Contains(ip) {
			return true
		}
	}

	return false
}
