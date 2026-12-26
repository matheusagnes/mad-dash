package models

import (
	"net/netip"
	"strings"
)

// Network reads an address or a network that an organization may allow. It says no to what
// would allow everybody.
func Network(text string) (netip.Prefix, bool) {
	text = strings.TrimSpace(text)
	network, err := netip.ParsePrefix(text)
	if err != nil {
		address, err := netip.ParseAddr(text)
		if err != nil || address.Zone() != "" {
			return netip.Prefix{}, false
		}
		address = address.Unmap()

		return netip.PrefixFrom(address, address.BitLen()), true
	}

	return network.Masked(), network.Bits() > 0 && !network.Addr().Is4In6()
}

// Networks are the ones that the organization opens from. None means any.
func (o *Organization) Networks() []string {
	if o.AllowedIPs == nil {
		return []string{}
	}

	return o.AllowedIPs.V
}

// OpensFrom tells whether somebody at this address may enter. An address that cannot be read
// is in no list.
func (o *Organization) OpensFrom(ip string) bool {
	networks := o.Networks()

	return len(networks) == 0 || Reaches(networks, ip)
}

// Reaches tells whether an address is in one of the networks.
func Reaches(networks []string, ip string) bool {
	address, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	for _, text := range networks {
		if network, ok := Network(text); ok && network.Contains(address.Unmap()) {
			return true
		}
	}

	return false
}
