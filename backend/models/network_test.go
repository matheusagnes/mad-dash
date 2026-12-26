package models

import "testing"

func TestAnOrganizationOpensFromItsNetworks(t *testing.T) {
	for _, c := range []struct {
		network, ip string
		opens       bool
	}{
		{"203.0.113.7", "203.0.113.7", true},
		{"203.0.113.7", "203.0.113.8", false},
		{"203.0.113.7", "::ffff:203.0.113.7", true},
		{"203.0.113.77/24", "203.0.113.200", true},
		{"203.0.113.0/24", "203.0.114.1", false},
		{"2001:db8:1:2::/64", "2001:db8:1:2:aaaa::1", true},
		{"2001:db8:1:2::/64", "2001:db8:1:3::1", false},
		{"203.0.113.7", "", false},
		{"203.0.113.7", "203.0.113.7:80", false},
	} {
		if opens := Reaches([]string{"192.0.2.1", c.network}, c.ip); opens != c.opens {
			t.Errorf("%s from %q: %v", c.network, c.ip, opens)
		}
	}
	for _, text := range []string{"", "office", "0.0.0.0/0", "::/0", "203.0.113.0/33", "203.0.113", "fe80::1%eth0", "::ffff:203.0.113.0/120"} {
		if network, ok := Network(text); ok {
			t.Errorf("%q was taken as %s", text, network)
		}
	}
}
